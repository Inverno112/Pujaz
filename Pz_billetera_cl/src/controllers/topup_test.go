package controllers_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"Pz_billetera_cl/src/controllers"
	"Pz_billetera_cl/src/integrations/wompi"
	"Pz_billetera_cl/src/models"
	"Pz_billetera_cl/src/repositories"
	"Pz_billetera_cl/src/routes"
	"Pz_billetera_cl/src/services"
)

// fakeWompiAPI imita GET /v1/transactions/{id} del sandbox de Wompi.
type fakeWompiAPI struct {
	mu           sync.Mutex
	transactions map[string]string // id -> JSON de "data"
	calls        int
}

func (f *fakeWompiAPI) pay(id, reference string, cents int64, status string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.transactions[id] = fmt.Sprintf(`{"id":%q,"status":%q,"status_message":null,"reference":%q,"amount_in_cents":%d,"currency":"COP"}`, id, status, reference, cents)
}

func (f *fakeWompiAPI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	if r.Header.Get("Authorization") != "Bearer prv_test_pujaz" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	data, ok := f.transactions[strings.TrimPrefix(r.URL.Path, "/v1/transactions/")]
	if !ok {
		w.WriteHeader(http.StatusNotFound)
		w.Write([]byte(`{"error":{"type":"NOT_FOUND_ERROR"}}`))
		return
	}
	w.Write([]byte(`{"data":` + data + `}`))
}

func TestTopupEndpointsWithDatabase(t *testing.T) {
	db := setupTestDB(t)
	defer db.Close()

	api := &fakeWompiAPI{transactions: map[string]string{}}
	apiServer := httptest.NewServer(api)
	defer apiServer.Close()

	repo := repositories.NewWalletRepository(db)
	client := wompi.NewClient(wompi.Config{
		APIURL: apiServer.URL + "/v1", CheckoutURL: wompi.DefaultCheckoutURL,
		PublicKey: "pub_test_pujaz", PrivateKey: "prv_test_pujaz", IntegritySecret: "test_integrity_pujaz",
	}, nil)
	ctrl := controllers.NewWalletController(services.NewWalletService(repo))
	ctrl.Topups = controllers.NewTopupController(services.NewTopupService(repo, client))
	mux := http.NewServeMux()
	routes.SetupWalletRoutes(mux, ctrl)
	server := httptest.NewServer(mux)
	defer server.Close()

	post := func(path string, body any) (*http.Response, []byte) {
		b, _ := json.Marshal(body)
		res, err := http.Post(server.URL+path, "application/json", bytes.NewReader(b))
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var buf bytes.Buffer
		buf.ReadFrom(res.Body)
		return res, buf.Bytes()
	}
	startTopup := func(user int, amount float64) models.TopupCheckout {
		res, body := post(fmt.Sprintf("/users/%d/wallet/topups", user), map[string]any{"amount": amount})
		if res.StatusCode != http.StatusCreated {
			t.Fatalf("iniciar recarga: %d %s", res.StatusCode, body)
		}
		var c models.TopupCheckout
		json.Unmarshal(body, &c)
		return c
	}
	confirm := func(user int, tx string) (int, models.TopupResult) {
		res, body := post(fmt.Sprintf("/users/%d/wallet/topups/confirm", user), map[string]any{"transactionId": tx})
		var r models.TopupResult
		json.Unmarshal(body, &r)
		return res.StatusCode, r
	}

	t.Run("pago aprobado: acredita una sola vez aunque se confirme varias veces a la vez", func(t *testing.T) {
		c := startTopup(1, 75000)
		if c.AmountInCents != 7500000 || c.Signature != wompi.IntegritySignature(c.Reference, 7500000, "COP", "test_integrity_pujaz") {
			t.Fatalf("checkout = %+v", c)
		}
		api.pay("tx-aprobada", c.Reference, 7500000, wompi.StatusApproved)

		var wg sync.WaitGroup
		for i := 0; i < 8; i++ {
			wg.Add(1)
			go func() { defer wg.Done(); confirm(1, "tx-aprobada") }()
		}
		wg.Wait()

		code, r := confirm(1, "tx-aprobada")
		if code != 200 || r.Topup.Status != models.TopupApproved {
			t.Fatalf("confirmar: %d %+v", code, r.Topup)
		}
		if r.Wallet.Available != 575000 {
			t.Fatalf("saldo = %v; se esperaba 500000 + 75000 una sola vez", r.Wallet.Available)
		}
		var deposits int
		db.QueryRow("SELECT COUNT(*) FROM wallet_movements m JOIN wallets w ON w.id = m.wallet_id WHERE w.user_id = 1 AND m.type = 'recarga' AND m.amount = 75000").Scan(&deposits)
		if deposits != 1 {
			t.Fatalf("movimientos de recarga = %d; se esperaba 1", deposits)
		}
	})

	t.Run("pago declinado: el saldo no cambia y queda el motivo", func(t *testing.T) {
		c := startTopup(2, 30000)
		api.pay("tx-declinada", c.Reference, 3000000, wompi.StatusDeclined)
		code, r := confirm(2, "tx-declinada")
		if code != 200 || r.Topup.Status != models.TopupRejected || r.Topup.Reason == nil {
			t.Fatalf("confirmar: %d %+v", code, r.Topup)
		}
		if r.Wallet.Available != 500000 {
			t.Fatalf("saldo = %v", r.Wallet.Available)
		}
	})

	t.Run("pago con el monto alterado: se rechaza", func(t *testing.T) {
		c := startTopup(3, 100000)
		api.pay("tx-alterada", c.Reference, 150000, wompi.StatusApproved) // pagó 1500 en vez de 100000
		_, r := confirm(3, "tx-alterada")
		if r.Topup.Status != models.TopupRejected || r.Wallet.Available != 500000 {
			t.Fatalf("recarga = %+v, saldo = %v", r.Topup, r.Wallet.Available)
		}
	})

	t.Run("la transacción de otro usuario o desconocida responde 404", func(t *testing.T) {
		c := startTopup(1, 20000)
		api.pay("tx-de-1", c.Reference, 2000000, wompi.StatusApproved)
		if code, _ := confirm(2, "tx-de-1"); code != http.StatusNotFound {
			t.Fatalf("otro usuario: %d", code)
		}
		if code, _ := confirm(1, "tx-que-no-existe"); code != http.StatusNotFound {
			t.Fatalf("desconocida: %d", code)
		}
	})

	t.Run("validaciones", func(t *testing.T) {
		if res, _ := post("/users/1/wallet/topups", map[string]any{"amount": 100}); res.StatusCode != http.StatusBadRequest {
			t.Fatalf("monto menor al mínimo: %d", res.StatusCode)
		}
		if res, _ := post("/users/1/wallet/topups/confirm", map[string]any{"transactionId": "../merchants"}); res.StatusCode != http.StatusBadRequest {
			t.Fatalf("id inválido: %d", res.StatusCode)
		}
	})
}

func TestTopupsWithoutWompiKeysRespond503(t *testing.T) {
	db := setupTestDB(t)
	defer db.Close()
	repo := repositories.NewWalletRepository(db)
	ctrl := controllers.NewWalletController(services.NewWalletService(repo))
	ctrl.Topups = controllers.NewTopupController(services.NewTopupService(repo, wompi.NewClient(wompi.Config{}, nil)))
	mux := http.NewServeMux()
	routes.SetupWalletRoutes(mux, ctrl)
	server := httptest.NewServer(mux)
	defer server.Close()

	res, err := http.Post(server.URL+"/users/1/wallet/topups", "application/json", strings.NewReader(`{"amount":50000}`))
	if err != nil {
		t.Fatal(err)
	}
	if res.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("status = %d", res.StatusCode)
	}
	// El resto de la billetera sigue funcionando.
	if res, _ := http.Get(server.URL + "/users/1/wallet"); res.StatusCode != 200 {
		t.Fatalf("GET wallet = %d", res.StatusCode)
	}
}
