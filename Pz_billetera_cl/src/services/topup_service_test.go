package services

import (
	"context"
	"errors"
	"strconv"
	"sync"
	"testing"
	"time"

	"Pz_billetera_cl/src/models"
	"Pz_billetera_cl/src/repositories"
)

// memoryStore imita al repositorio, con el mismo bloqueo: una recarga se resuelve una sola vez.
type memoryStore struct {
	mu      sync.Mutex
	topups  map[string]*models.Topup
	wallets map[int]*models.WalletResponse
}

func newMemoryStore() *memoryStore {
	return &memoryStore{
		topups:  map[string]*models.Topup{},
		wallets: map[int]*models.WalletResponse{7: {UserID: "7", Available: 1000}, 9: {UserID: "9", Available: 0}},
	}
}

func (m *memoryStore) CreateTopup(_ context.Context, userID int, ref string, cents int64, cur string) (*models.Topup, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	t := &models.Topup{Reference: ref, UserID: strconv.Itoa(userID), AmountInCents: cents, Amount: float64(cents) / 100, Currency: cur, Status: models.TopupPending, CreatedAt: time.Now()}
	m.topups[ref] = t
	c := *t
	return &c, nil
}

func (m *memoryStore) SetTopupCheckout(_ context.Context, ref, gateway, checkoutID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	t := m.topups[ref]
	t.Gateway = &gateway
	if checkoutID != "" {
		t.CheckoutID = &checkoutID
	}
	return nil
}

func (m *memoryStore) GetTopupByReference(_ context.Context, ref string) (*models.Topup, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	t, ok := m.topups[ref]
	if !ok {
		return nil, repositories.ErrNotFound
	}
	c := *t
	return &c, nil
}

func (m *memoryStore) ResolveTopup(_ context.Context, ref, txID string, approve bool, reason string) (*models.Topup, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	t := m.topups[ref]
	retry := t.Status == models.TopupRejected && approve && (t.TransactionID == nil || *t.TransactionID != txID)
	if t.Status == models.TopupPending || retry {
		t.TransactionID = &txID
		if approve {
			t.Status = models.TopupApproved
			t.Reason = nil
			uid, _ := strconv.Atoi(t.UserID)
			w := m.wallets[uid]
			w.Available += t.Amount
			w.Movements = append([]models.WalletMovement{{Type: "DEPOSIT", Amount: t.Amount}}, w.Movements...)
		} else {
			t.Status = models.TopupRejected
			t.Reason = &reason
		}
	}
	c := *t
	return &c, nil
}

func (m *memoryStore) GetWalletByUserID(_ context.Context, userID int) (*models.WalletResponse, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	w, ok := m.wallets[userID]
	if !ok {
		return nil, repositories.ErrNotFound
	}
	c := *w
	return &c, nil
}

// fakePasarela imita una pasarela que da el id del pago al iniciarlo (como Rapyd): guarda los
// pagos que el test registre por ese id.
type fakePasarela struct {
	mu        sync.Mutex
	enabled   bool
	pagos     map[string]Pago // id externo -> pago
	porRef    map[string]string
	err       error
	errInicio error
}

func (f *fakePasarela) Nombre() string   { return "falsa" }
func (f *fakePasarela) Habilitada() bool { return f.enabled }
func (f *fakePasarela) IniciarPago(_ context.Context, ref string, _ int64, _ string, urlRegreso string) (PagoIniciado, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.errInicio != nil {
		return PagoIniciado{}, f.errInicio
	}
	id := "checkout_" + ref[len(ref)-16:]
	f.porRef[ref] = id
	return PagoIniciado{IDExterno: id, URL: "https://pasarela.test/pagar/" + id + "?vuelve=" + urlRegreso}, nil
}
func (f *fakePasarela) ConsultarPago(_ context.Context, id string) (Pago, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return Pago{}, f.err
	}
	p, ok := f.pagos[id]
	if !ok {
		return Pago{}, ErrPagoNoEncontrado
	}
	return p, nil
}

// pay registra el intento de pago txID de la recarga ref.
func (f *fakePasarela) pay(ref, txID string, cents int64, estado EstadoPago) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.pagos[f.porRef[ref]] = Pago{IDTransaccion: txID, Referencia: ref, MontoCentavos: cents, Moneda: "COP", Estado: estado}
}

func setup() (*TopupService, *memoryStore, *fakePasarela) {
	store := newMemoryStore()
	gw := &fakePasarela{enabled: true, pagos: map[string]Pago{}, porRef: map[string]string{}}
	return NewTopupService(store, gw, "https://pujaz.test/billetera/recarga"), store, gw
}

func start(t *testing.T, s *TopupService, userID int, amount float64) *models.TopupCheckout {
	t.Helper()
	c, err := s.StartTopup(context.Background(), userID, amount)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func confirm(s *TopupService, user int, ref string) (*models.TopupResult, error) {
	return s.ConfirmTopup(context.Background(), user, ref, "")
}

func TestStartTopupOpensThePaymentInTheGateway(t *testing.T) {
	s, store, _ := setup()
	c := start(t, s, 7, 50000)
	if !ValidReference(c.Reference) {
		t.Fatalf("referencia = %q", c.Reference)
	}
	want := "https://pasarela.test/pagar/checkout_" + c.Reference[len(c.Reference)-16:] + "?vuelve=https://pujaz.test/billetera/recarga?ref=" + c.Reference
	if c.CheckoutURL != want {
		t.Fatalf("checkoutUrl = %s\nse esperaba   %s", c.CheckoutURL, want)
	}
	tp := store.topups[c.Reference]
	if tp.Status != models.TopupPending || tp.AmountInCents != 5000000 || tp.CheckoutID == nil || *tp.Gateway != "falsa" {
		t.Fatalf("recarga guardada = %+v", tp)
	}
	if other := start(t, s, 7, 50000); other.Reference == c.Reference {
		t.Fatal("cada recarga debe tener una referencia distinta")
	}
}

func TestStartTopupValidations(t *testing.T) {
	s, _, gw := setup()
	for _, amount := range []float64{0, -10, 1499, 1500.5, 20000001} {
		if _, err := s.StartTopup(context.Background(), 7, amount); !errors.Is(err, ErrTopupInvalidAmount) {
			t.Errorf("monto %v: error = %v", amount, err)
		}
	}
	if _, err := s.StartTopup(context.Background(), 404, 50000); !errors.Is(err, repositories.ErrNotFound) {
		t.Errorf("usuario sin billetera: error = %v", err)
	}
	gw.errInicio = ErrPasarelaCaida
	if _, err := s.StartTopup(context.Background(), 7, 50000); !errors.Is(err, ErrPaymentsDown) {
		t.Errorf("pasarela caída al iniciar: error = %v", err)
	}
	gw.enabled = false
	if _, err := s.StartTopup(context.Background(), 7, 50000); !errors.Is(err, ErrPaymentsDisabled) {
		t.Errorf("sin llaves: error = %v", err)
	}
}

func TestApprovedPaymentCreditsOnce(t *testing.T) {
	s, _, gw := setup()
	c := start(t, s, 7, 50000)
	gw.pay(c.Reference, "payment_1", 5000000, PagoAprobado)

	var wg sync.WaitGroup
	results := make([]*models.TopupResult, 10)
	for i := range results {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			r, err := confirm(s, 7, c.Reference)
			if err != nil {
				t.Error(err)
			}
			results[i] = r
		}(i)
	}
	wg.Wait()

	if results[0].Topup.Status != models.TopupApproved {
		t.Fatalf("estado = %s", results[0].Topup.Status)
	}
	w, _ := s.store.GetWalletByUserID(context.Background(), 7)
	if w.Available != 51000 || len(w.Movements) != 1 {
		t.Fatalf("saldo = %v con %d movimientos; se esperaba 51000 con 1 (acreditar una sola vez)", w.Available, len(w.Movements))
	}
}

func TestRejectedPayments(t *testing.T) {
	cases := []struct {
		name   string
		cents  int64
		estado EstadoPago
	}{
		{"rechazado", 5000000, PagoRechazado},
		{"monto alterado", 100000, PagoAprobado},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s, _, gw := setup()
			co := start(t, s, 7, 50000)
			gw.pay(co.Reference, "payment_x", c.cents, c.estado)
			r, err := confirm(s, 7, co.Reference)
			if err != nil {
				t.Fatal(err)
			}
			if r.Topup.Status != models.TopupRejected || r.Topup.Reason == nil || *r.Topup.Reason == "" {
				t.Fatalf("recarga = %+v; se esperaba REJECTED con motivo", r.Topup)
			}
			if r.Wallet.Available != 1000 {
				t.Fatalf("el saldo cambió: %v", r.Wallet.Available)
			}
		})
	}
}

func TestPendingPaymentWaits(t *testing.T) {
	s, _, gw := setup()
	c := start(t, s, 7, 50000)
	// Todavía no paga: la pasarela no tiene pago para ese checkout.
	gw.pay(c.Reference, "", 5000000, PagoPendiente)
	r, err := confirm(s, 7, c.Reference)
	if err != nil || r.Topup.Status != models.TopupPending || r.Wallet.Available != 1000 {
		t.Fatalf("resultado = %+v, %v", r, err)
	}
	gw.pay(c.Reference, "payment_1", 5000000, PagoAprobado)
	r, _ = confirm(s, 7, c.Reference)
	if r.Topup.Status != models.TopupApproved || r.Wallet.Available != 51000 {
		t.Fatalf("después de aprobarse: %+v", r)
	}
}

func TestRetryAfterDeclineCanStillBeCredited(t *testing.T) {
	s, _, gw := setup()
	c := start(t, s, 7, 50000)
	gw.pay(c.Reference, "payment_1", 5000000, PagoRechazado)
	confirm(s, 7, c.Reference)
	// El usuario reintenta en la misma página de pago: otro intento, aprobado.
	gw.pay(c.Reference, "payment_2", 5000000, PagoAprobado)
	r, err := confirm(s, 7, c.Reference)
	if err != nil || r.Topup.Status != models.TopupApproved || r.Wallet.Available != 51000 {
		t.Fatalf("reintento aprobado: %+v, %v", r, err)
	}
	r, _ = confirm(s, 7, c.Reference)
	if r.Topup.Status != models.TopupApproved || r.Wallet.Available != 51000 {
		t.Fatalf("confirmar otra vez no acredita de nuevo: %+v", r)
	}
}

func TestConfirmCannotUseSomeoneElsesOrUnknownPayment(t *testing.T) {
	s, _, gw := setup()
	c := start(t, s, 7, 50000)
	gw.pay(c.Reference, "payment_1", 5000000, PagoAprobado)
	if _, err := confirm(s, 9, c.Reference); !errors.Is(err, ErrTopupNotFound) {
		t.Errorf("otro usuario: error = %v", err)
	}
	if _, err := confirm(s, 7, "pz-7-0000000000000000"); !errors.Is(err, ErrTopupNotFound) {
		t.Errorf("referencia desconocida: error = %v", err)
	}
	// La pasarela devuelve un pago de otra referencia: no se acredita.
	c2 := start(t, s, 7, 50000)
	gw.mu.Lock()
	gw.pagos[gw.porRef[c2.Reference]] = Pago{IDTransaccion: "payment_9", Referencia: "otra", MontoCentavos: 5000000, Moneda: "COP", Estado: PagoAprobado}
	gw.mu.Unlock()
	if _, err := confirm(s, 7, c2.Reference); !errors.Is(err, ErrTopupNotFound) {
		t.Errorf("pago de otra referencia: error = %v", err)
	}
	w9, _ := s.store.GetWalletByUserID(context.Background(), 9)
	if w9.Available != 0 {
		t.Fatal("otro usuario no puede cobrar el pago de Ana")
	}
}

func TestConfirmWhenGatewayIsDown(t *testing.T) {
	s, store, gw := setup()
	c := start(t, s, 7, 50000)
	gw.err = ErrPasarelaCaida
	if _, err := confirm(s, 7, c.Reference); !errors.Is(err, ErrPaymentsDown) {
		t.Fatalf("error = %v", err)
	}
	if store.topups[c.Reference].Status != models.TopupPending {
		t.Fatal("si la pasarela no responde, la recarga sigue pendiente para reintentar")
	}
}

// Una pasarela que da el id del pago solo al volver (Wompi): se usa el que trae el usuario.
func TestGatewayThatGivesTheIDOnReturn(t *testing.T) {
	s, store, gw := setup()
	c := start(t, s, 7, 50000)
	store.topups[c.Reference].CheckoutID = nil
	gw.pagos["11004-1718123303-80111"] = Pago{IDTransaccion: "11004-1718123303-80111", Referencia: c.Reference, MontoCentavos: 5000000, Moneda: "COP", Estado: PagoAprobado}
	r, err := confirm(s, 7, c.Reference) // sin id: se devuelve como está
	if err != nil || r.Topup.Status != models.TopupPending {
		t.Fatalf("sin id: %+v, %v", r, err)
	}
	r, err = s.ConfirmTopup(context.Background(), 7, c.Reference, "11004-1718123303-80111")
	if err != nil || r.Topup.Status != models.TopupApproved || r.Wallet.Available != 51000 {
		t.Fatalf("con id: %+v, %v", r, err)
	}
}
