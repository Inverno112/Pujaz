package services

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"strconv"

	"Pz_billetera_cl/src/integrations/wompi"
	"Pz_billetera_cl/src/models"
	"Pz_billetera_cl/src/repositories"
)

const (
	TopupCurrency = "COP"
	// Límites de una recarga, en pesos. El mínimo es el que acepta Wompi.
	MinTopupAmount = 1500.0
	MaxTopupAmount = 20000000.0
)

var (
	ErrTopupInvalidAmount = errors.New("monto de recarga inválido")
	ErrTopupNotFound      = errors.New("recarga no encontrada")
	ErrPaymentsDisabled   = errors.New("pasarela de pagos no configurada")
	ErrPaymentsDown       = errors.New("pasarela de pagos no disponible")
)

// PaymentGateway es el puerto hacia la pasarela de pagos. El adaptador de Wompi lo cumple.
type PaymentGateway interface {
	Enabled() bool
	PublicKey() string
	CheckoutURL() string
	Signature(reference string, amountInCents int64, currency string) string
	GetTransaction(ctx context.Context, id string) (wompi.Transaction, error)
}

// TopupStore guarda las recargas. ResolveTopup acredita o rechaza en una transacción de la base,
// con la recarga bloqueada: si dos confirmaciones llegan a la vez, solo una acredita.
type TopupStore interface {
	CreateTopup(ctx context.Context, userID int, reference string, amountInCents int64, currency string) (*models.Topup, error)
	GetTopupByReference(ctx context.Context, reference string) (*models.Topup, error)
	ResolveTopup(ctx context.Context, reference, transactionID string, approve bool, reason string) (*models.Topup, error)
	GetWalletByUserID(ctx context.Context, userID int) (*models.WalletResponse, error)
}

type TopupService struct {
	store   TopupStore
	gateway PaymentGateway
}

func NewTopupService(store TopupStore, gateway PaymentGateway) *TopupService {
	return &TopupService{store: store, gateway: gateway}
}

// StartTopup crea una recarga pendiente y devuelve los datos firmados para el Web Checkout.
func (s *TopupService) StartTopup(ctx context.Context, userID int, amount float64) (*models.TopupCheckout, error) {
	if !s.gateway.Enabled() {
		return nil, ErrPaymentsDisabled
	}
	if math.IsNaN(amount) || amount < MinTopupAmount || amount > MaxTopupAmount {
		return nil, ErrTopupInvalidAmount
	}
	cents := int64(math.Round(amount * 100))
	// Wompi cobra en pesos con centavos en cero: se exige un monto en pesos enteros.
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
	return &models.TopupCheckout{
		Reference:     topup.Reference,
		AmountInCents: topup.AmountInCents,
		Currency:      topup.Currency,
		PublicKey:     s.gateway.PublicKey(),
		Signature:     s.gateway.Signature(topup.Reference, topup.AmountInCents, topup.Currency),
		CheckoutURL:   s.gateway.CheckoutURL(),
	}, nil
}

// ConfirmTopup le pregunta a Wompi por la transacción y decide. Solo acredita si:
// la transacción está APPROVED, su referencia es una recarga de este usuario, el monto y la
// moneda coinciden y la recarga sigue pendiente. Es idempotente: confirmar dos veces no acredita dos veces.
func (s *TopupService) ConfirmTopup(ctx context.Context, userID int, transactionID string) (*models.TopupResult, error) {
	if !s.gateway.Enabled() {
		return nil, ErrPaymentsDisabled
	}
	tx, err := s.gateway.GetTransaction(ctx, transactionID)
	switch {
	case errors.Is(err, wompi.ErrTransactionNotFound):
		return nil, ErrTopupNotFound
	case errors.Is(err, wompi.ErrNotConfigured):
		return nil, ErrPaymentsDisabled
	case err != nil:
		return nil, fmt.Errorf("%w: %v", ErrPaymentsDown, err)
	}

	topup, err := s.store.GetTopupByReference(ctx, tx.Reference)
	if errors.Is(err, repositories.ErrNotFound) {
		return nil, ErrTopupNotFound // la transacción no es de una recarga de Pujaz
	}
	if err != nil {
		return nil, err
	}
	// La recarga de otro usuario no se confirma ni se revela que existe.
	if topup.UserID != strconv.Itoa(userID) {
		return nil, ErrTopupNotFound
	}

	// Pendiente: se decide. Rechazada: solo se revisa si llega otra transacción (un reintento
	// del pago con la misma referencia). Aprobada: es final.
	retried := topup.Status == models.TopupRejected && (topup.TransactionID == nil || *topup.TransactionID != tx.ID)
	if topup.Status == models.TopupPending || retried {
		switch decision, reason := decide(topup, tx); decision {
		case approve:
			topup, err = s.store.ResolveTopup(ctx, topup.Reference, tx.ID, true, "")
		case reject:
			if !retried { // un reintento fallido no cambia el motivo del rechazo anterior
				topup, err = s.store.ResolveTopup(ctx, topup.Reference, tx.ID, false, reason)
			}
		case wait:
			// Wompi todavía no termina: no cambia nada; se puede volver a confirmar después.
		}
		if err != nil {
			return nil, err
		}
	}

	wallet, err := s.store.GetWalletByUserID(ctx, userID)
	if err != nil {
		return nil, err
	}
	return &models.TopupResult{Topup: *topup, Wallet: *wallet}, nil
}

type decision int

const (
	wait decision = iota
	approve
	reject
)

func decide(topup *models.Topup, tx wompi.Transaction) (decision, string) {
	if tx.AmountInCents != topup.AmountInCents || tx.Currency != topup.Currency {
		return reject, "El pago no coincide con la recarga: el monto o la moneda fueron alterados."
	}
	switch tx.Status {
	case wompi.StatusApproved:
		return approve, ""
	case wompi.StatusPending:
		return wait, ""
	case wompi.StatusDeclined:
		return reject, withDetail("El banco o la pasarela rechazaron el pago.", tx.StatusMessage)
	case wompi.StatusVoided:
		return reject, "El pago fue anulado."
	default: // ERROR u otro estado desconocido
		return reject, withDetail("El pago no se pudo procesar.", tx.StatusMessage)
	}
}

func withDetail(message, detail string) string {
	if detail == "" {
		return message
	}
	return message + " Detalle de Wompi: " + detail
}

// newReference: única y no adivinable, con el formato que acepta Wompi (letras, números y guiones).
func newReference(userID int) (string, error) {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return fmt.Sprintf("pz-%d-%s", userID, hex.EncodeToString(b)), nil
}
