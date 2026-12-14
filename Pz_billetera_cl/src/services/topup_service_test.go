package services

import (
	"context"
	"errors"
	"strconv"
	"sync"
	"testing"
	"time"

	"Pz_billetera_cl/src/integrations/wompi"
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

// fakeWompi devuelve las transacciones que el test registre.
type fakeWompi struct {
	mu           sync.Mutex
	enabled      bool
	transactions map[string]wompi.Transaction
	err          error
}

func (f *fakeWompi) Enabled() bool       { return f.enabled }
func (f *fakeWompi) PublicKey() string   { return "pub_test_x" }
func (f *fakeWompi) CheckoutURL() string { return wompi.DefaultCheckoutURL }
func (f *fakeWompi) Signature(r string, c int64, cur string) string {
	return wompi.IntegritySignature(r, c, cur, "test_integrity_x")
}
func (f *fakeWompi) GetTransaction(_ context.Context, id string) (wompi.Transaction, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return wompi.Transaction{}, f.err
	}
	t, ok := f.transactions[id]
	if !ok {
		return wompi.Transaction{}, wompi.ErrTransactionNotFound
	}
	return t, nil
}
func (f *fakeWompi) pay(id, ref string, cents int64, status string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.transactions[id] = wompi.Transaction{ID: id, Reference: ref, AmountInCents: cents, Currency: "COP", Status: status}
}

func setup() (*TopupService, *memoryStore, *fakeWompi) {
	store := newMemoryStore()
	gw := &fakeWompi{enabled: true, transactions: map[string]wompi.Transaction{}}
	return NewTopupService(store, gw), store, gw
}

func start(t *testing.T, s *TopupService, userID int, amount float64) *models.TopupCheckout {
	t.Helper()
	c, err := s.StartTopup(context.Background(), userID, amount)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestStartTopupSignsTheCheckout(t *testing.T) {
	s, store, _ := setup()
	c := start(t, s, 7, 50000)
	if c.AmountInCents != 5000000 || c.Currency != "COP" || c.PublicKey != "pub_test_x" {
		t.Fatalf("checkout = %+v", c)
	}
	if c.Signature != wompi.IntegritySignature(c.Reference, 5000000, "COP", "test_integrity_x") {
		t.Fatal("la firma no corresponde a referencia + monto + moneda + secreto")
	}
	if store.topups[c.Reference].Status != models.TopupPending {
		t.Fatal("la recarga debe quedar pendiente")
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
	gw.enabled = false
	if _, err := s.StartTopup(context.Background(), 7, 50000); !errors.Is(err, ErrPaymentsDisabled) {
		t.Errorf("sin llaves: error = %v", err)
	}
}

func TestApprovedPaymentCreditsOnce(t *testing.T) {
	s, _, gw := setup()
	c := start(t, s, 7, 50000)
	gw.pay("tx-1", c.Reference, 5000000, wompi.StatusApproved)

	var wg sync.WaitGroup
	results := make([]*models.TopupResult, 10)
	for i := range results {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			r, err := s.ConfirmTopup(context.Background(), 7, "tx-1")
			if err != nil {
				t.Error(err)
			}
			results[i] = r
		}(i)
	}
	wg.Wait()

	final := results[0]
	if final.Topup.Status != models.TopupApproved {
		t.Fatalf("estado = %s", final.Topup.Status)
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
		status string
	}{
		{"declinado", 5000000, wompi.StatusDeclined},
		{"error", 5000000, wompi.StatusError},
		{"anulado", 5000000, wompi.StatusVoided},
		{"monto alterado", 100000, wompi.StatusApproved},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s, _, gw := setup()
			co := start(t, s, 7, 50000)
			gw.pay("tx-"+c.name, co.Reference, c.cents, c.status)
			r, err := s.ConfirmTopup(context.Background(), 7, "tx-"+c.name)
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
	gw.pay("tx-1", c.Reference, 5000000, wompi.StatusPending)
	r, err := s.ConfirmTopup(context.Background(), 7, "tx-1")
	if err != nil || r.Topup.Status != models.TopupPending || r.Wallet.Available != 1000 {
		t.Fatalf("resultado = %+v, %v", r, err)
	}
	gw.pay("tx-1", c.Reference, 5000000, wompi.StatusApproved)
	r, _ = s.ConfirmTopup(context.Background(), 7, "tx-1")
	if r.Topup.Status != models.TopupApproved || r.Wallet.Available != 51000 {
		t.Fatalf("después de aprobarse: %+v", r)
	}
}

func TestRetryAfterDeclineCanStillBeCredited(t *testing.T) {
	s, _, gw := setup()
	c := start(t, s, 7, 50000)
	gw.pay("tx-1", c.Reference, 5000000, wompi.StatusDeclined)
	s.ConfirmTopup(context.Background(), 7, "tx-1")
	gw.pay("tx-2", c.Reference, 5000000, wompi.StatusApproved)
	r, err := s.ConfirmTopup(context.Background(), 7, "tx-2")
	if err != nil || r.Topup.Status != models.TopupApproved || r.Wallet.Available != 51000 {
		t.Fatalf("reintento aprobado: %+v, %v", r, err)
	}
	// Volver a confirmar la transacción declinada no deshace la aprobación.
	r, _ = s.ConfirmTopup(context.Background(), 7, "tx-1")
	if r.Topup.Status != models.TopupApproved || r.Wallet.Available != 51000 {
		t.Fatalf("después de reconfirmar la declinada: %+v", r)
	}
}

func TestConfirmCannotUseSomeoneElsesOrUnknownPayment(t *testing.T) {
	s, _, gw := setup()
	c := start(t, s, 7, 50000)
	gw.pay("tx-ana", c.Reference, 5000000, wompi.StatusApproved)
	gw.pay("tx-ajena", "referencia-de-otro-comercio", 5000000, wompi.StatusApproved)

	for _, tc := range []struct {
		user int
		tx   string
	}{{9, "tx-ana"}, {7, "tx-ajena"}, {7, "tx-inexistente"}} {
		if _, err := s.ConfirmTopup(context.Background(), tc.user, tc.tx); !errors.Is(err, ErrTopupNotFound) {
			t.Errorf("usuario %d, %s: error = %v", tc.user, tc.tx, err)
		}
	}
	w9, _ := s.store.GetWalletByUserID(context.Background(), 9)
	if w9.Available != 0 {
		t.Fatal("otro usuario no puede cobrar el pago de Ana")
	}
}

func TestConfirmWhenWompiIsDown(t *testing.T) {
	s, store, gw := setup()
	c := start(t, s, 7, 50000)
	gw.err = wompi.ErrUnavailable
	if _, err := s.ConfirmTopup(context.Background(), 7, "tx-1"); !errors.Is(err, ErrPaymentsDown) {
		t.Fatalf("error = %v", err)
	}
	if store.topups[c.Reference].Status != models.TopupPending {
		t.Fatal("si Wompi no responde, la recarga sigue pendiente para reintentar")
	}
}
