package services

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"net/url"
	"regexp"
	"strconv"

	"Pz_billetera_cl/src/models"
	"Pz_billetera_cl/src/repositories"
)

const (
	TopupCurrency = "COP"
	// Límites de una recarga, en pesos.
	MinTopupAmount = 1500.0
	MaxTopupAmount = 20000000.0
)

var (
	ErrTopupInvalidAmount = errors.New("monto de recarga inválido")
	ErrTopupNotFound      = errors.New("recarga no encontrada")
	ErrPaymentsDisabled   = errors.New("pasarela de pagos no configurada")
	ErrPaymentsDown       = errors.New("pasarela de pagos no disponible")
)

// TopupStore guarda las recargas. ResolveTopup acredita o rechaza en una transacción de la base,
// con la recarga bloqueada: si dos confirmaciones llegan a la vez, solo una acredita.
type TopupStore interface {
	CreateTopup(ctx context.Context, userID int, reference string, amountInCents int64, currency string) (*models.Topup, error)
	SetTopupCheckout(ctx context.Context, reference, gateway, checkoutID string) error
	GetTopupByReference(ctx context.Context, reference string) (*models.Topup, error)
	ResolveTopup(ctx context.Context, reference, transactionID string, approve bool, reason string) (*models.Topup, error)
	GetWalletByUserID(ctx context.Context, userID int) (*models.WalletResponse, error)
}

type TopupService struct {
	store      TopupStore
	pasarela   PasarelaPagos
	urlRegreso string
}

// NewTopupService recibe el adaptador de la pasarela elegida y la página de Pujaz a la que
// vuelve el usuario después de pagar.
func NewTopupService(store TopupStore, pasarela PasarelaPagos, urlRegreso string) *TopupService {
	return &TopupService{store: store, pasarela: pasarela, urlRegreso: urlRegreso}
}

// StartTopup crea una recarga pendiente, abre el pago en la pasarela y devuelve a dónde ir.
func (s *TopupService) StartTopup(ctx context.Context, userID int, amount float64) (*models.TopupCheckout, error) {
	if !s.pasarela.Habilitada() {
		return nil, ErrPaymentsDisabled
	}
	if math.IsNaN(amount) || amount < MinTopupAmount || amount > MaxTopupAmount {
		return nil, ErrTopupInvalidAmount
	}
	cents := int64(math.Round(amount * 100))
	// Se cobra en pesos enteros: las pasarelas en Colombia no cobran centavos.
	if cents%100 != 0 {
		return nil, ErrTopupInvalidAmount
	}
	if _, err := s.store.GetWalletByUserID(ctx, userID); err != nil {
		return nil, err
	}
	reference, err := newReference(userID)
	if err != nil {
		return nil, err
	}
	topup, err := s.store.CreateTopup(ctx, userID, reference, cents, TopupCurrency)
	if err != nil {
		return nil, err
	}
	iniciado, err := s.pasarela.IniciarPago(ctx, topup.Reference, topup.AmountInCents, topup.Currency, s.regreso(topup.Reference))
	if err != nil {
		// La recarga queda pendiente y nunca se paga: no mueve saldo.
		return nil, gatewayError(err)
	}
	if err := s.store.SetTopupCheckout(ctx, topup.Reference, s.pasarela.Nombre(), iniciado.IDExterno); err != nil {
		return nil, err
	}
	return &models.TopupCheckout{Reference: topup.Reference, CheckoutURL: iniciado.URL}, nil
}

func (s *TopupService) regreso(reference string) string {
	u, err := url.Parse(s.urlRegreso)
	if err != nil {
		return s.urlRegreso
	}
	q := u.Query()
	q.Set("ref", reference)
	u.RawQuery = q.Encode()
	return u.String()
}

// ConfirmTopup consulta el pago en la pasarela y decide. Solo acredita si: la recarga es de este
// usuario, el pago es de esa recarga, está aprobado, el monto y la moneda coinciden y la recarga
// sigue pendiente. Es idempotente: confirmar dos veces no acredita dos veces.
//
// El pago se busca con el id que dio la pasarela al iniciarlo (Rapyd) o, si no lo dio, con el
// que trae el usuario al volver (Wompi, ?id=).
func (s *TopupService) ConfirmTopup(ctx context.Context, userID int, reference, transactionID string) (*models.TopupResult, error) {
	if !s.pasarela.Habilitada() {
		return nil, ErrPaymentsDisabled
	}
	topup, err := s.store.GetTopupByReference(ctx, reference)
	if errors.Is(err, repositories.ErrNotFound) {
		return nil, ErrTopupNotFound
	}
	if err != nil {
		return nil, err
	}
	// La recarga de otro usuario no se confirma ni se revela que existe.
	if topup.UserID != strconv.Itoa(userID) {
		return nil, ErrTopupNotFound
	}

	idExterno := transactionID
	if topup.CheckoutID != nil && *topup.CheckoutID != "" {
		idExterno = *topup.CheckoutID
	}
	if idExterno != "" && topup.Status != models.TopupApproved {
		if topup, err = s.resolver(ctx, topup, idExterno); err != nil {
			return nil, err
		}
	}
	// Sin id para consultar (Wompi sin ?id=), la recarga se devuelve como está.

	wallet, err := s.store.GetWalletByUserID(ctx, userID)
	if err != nil {
		return nil, err
	}
	return &models.TopupResult{Topup: *topup, Wallet: *wallet}, nil
}

func (s *TopupService) resolver(ctx context.Context, topup *models.Topup, idExterno string) (*models.Topup, error) {
	pago, err := s.pasarela.ConsultarPago(ctx, idExterno)
	switch {
	case errors.Is(err, ErrPagoNoEncontrado):
		return nil, ErrTopupNotFound
	case err != nil:
		return nil, gatewayError(err)
	}
	if pago.Referencia != topup.Reference {
		return nil, ErrTopupNotFound // el pago es de otra recarga u otro comercio
	}
	idTx := pago.IDTransaccion
	if idTx == "" {
		idTx = idExterno
	}

	// Pendiente: se decide. Rechazada: solo se revisa si llega otro intento de pago (el usuario
	// reintentó en la pasarela). Aprobada: es final.
	retried := topup.Status == models.TopupRejected && (topup.TransactionID == nil || *topup.TransactionID != idTx)
	if topup.Status != models.TopupPending && !retried {
		return topup, nil
	}
	switch d, reason := decide(topup, pago); d {
	case approve:
		return s.store.ResolveTopup(ctx, topup.Reference, idTx, true, "")
	case reject:
		if !retried { // un reintento fallido no cambia el motivo del rechazo anterior
			return s.store.ResolveTopup(ctx, topup.Reference, idTx, false, reason)
		}
	}
	return topup, nil // la pasarela todavía no termina: se puede volver a confirmar después
}

func gatewayError(err error) error {
	switch {
	case errors.Is(err, ErrPasarelaNoConfigurada):
		return ErrPaymentsDisabled
	default:
		return fmt.Errorf("%w: %v", ErrPaymentsDown, err)
	}
}

type decision int

const (
	wait decision = iota
	approve
	reject
)

func decide(topup *models.Topup, pago Pago) (decision, string) {
	if pago.MontoCentavos != topup.AmountInCents || pago.Moneda != topup.Currency {
		return reject, "El pago no coincide con la recarga: el monto o la moneda fueron alterados."
	}
	switch pago.Estado {
	case PagoAprobado:
		return approve, ""
	case PagoRechazado:
		return reject, withDetail("El banco o la pasarela rechazaron el pago.", pago.Detalle)
	default:
		return wait, ""
	}
}

func withDetail(message, detail string) string {
	if detail == "" {
		return message
	}
	return message + " Detalle de la pasarela: " + detail
}

var referencePattern = regexp.MustCompile(`^pz-[0-9]+-[0-9a-f]{16}$`)

// ValidReference dice si el texto tiene la forma de una referencia de Pujaz.
func ValidReference(ref string) bool { return referencePattern.MatchString(ref) }

// newReference: única y no adivinable, con letras, números y guiones (lo que aceptan las pasarelas).
func newReference(userID int) (string, error) {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return fmt.Sprintf("pz-%d-%s", userID, hex.EncodeToString(b)), nil
}
