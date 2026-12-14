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
	"Pz_billetera_cl/src/integrations/rapyd"
	"Pz_billetera_cl/src/models"
	"Pz_billetera_cl/src/repositories"
	"Pz_billetera_cl/src/routes"
	"Pz_billetera_cl/src/services"
)

// fakeRapydAPI imita POST /v1/checkout y GET /v1/checkout/{id} del sandbox de Rapyd.
type fakeRapydAPI struct {
	mu        sync.Mutex
	checkouts map[string]map[string]any // id -> checkout
	porRef    map[string]string
	n         int
}

func (f *fakeRapydAPI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if r.Header.Get("access_key") != "acceso" || r.Header.Get("signature") == "" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	switch {
	case r.Method == http.MethodPost && r.URL.Path == "/v1/checkout":
		var b map[string]any
		json.NewDecoder(r.Body).Decode(&b)
		f.n++
		id := fmt.Sprintf("checkout_%d", f.n)
		ref := b["merchant_reference_id"].(string)
		f.porRef[ref] = id
		f.checkouts[id] = map[string]any{"id": id, "currency": b["currency"], "amount": b["amount"], "merchant_reference_id": ref,
			"redirect_url": "https://sandboxcheckout.rapyd.net/?token=" + id,
			"payment": map[string]any{"id": nil, "status": nil, "paid": false, "amount": b["amount"], "currency_code": b["currency"], "merchant_reference_id": ref}}
		json.NewEncoder(w).Encode(map[string]any{"status": map[string]any{"status": "SUCCESS"}, "data": f.checkouts[id]})
	case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/v1/checkout/"):
		c, ok := f.checkouts[strings.TrimPrefix(r.URL.Path, "/v1/checkout/")]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			w.Write([]byte(`{"status":{"status":"ERROR","error_code":"ERROR_GET_CHECKOUT_PAGE"}}`))
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"status": map[string]any{"status": "SUCCESS"}, "data": c})
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

// pay simula que el usuario pagó en la página: status CLO y paid=true si se aprueba, ERR si no.
func (f *fakeRapydAPI) pay(ref, paymentID string, pesos float64, aprobado bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	status := "ERR"
	if aprobado {
		status = "CLO"
	}
	f.checkouts[f.porRef[ref]]["payment"] = map[string]any{"id": paymentID, "status": status, "paid": aprobado, "amount": pesos, "currency_code": "COP", "merchant_reference_id": ref}
}

func TestTopupEndpointsWithDatabase(t *testing.T) {
	db := setupTestDB(t)
	defer db.Close()

	api := &fakeRapydAPI{checkouts: map[string]map[string]any{}, porRef: map[string]string{}}
	apiServer := httptest.NewServer(api)
	defer apiServer.Close()

	repo := repositories.NewWalletRepository(db)
	client := rapyd.NewClient(rapyd.Config{APIURL: apiServer.URL, AccessKey: "acceso", SecretKey: "secreto"}, nil)
	ctrl := controllers.NewWalletController(services.NewWalletService(repo))
	ctrl.Topups = controllers.NewTopupController(services.NewTopupService(repo, client, "https://pujaz.test/billetera/recarga"))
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
	confirm := func(user int, ref string) (int, models.TopupResult) {
		res, body := post(fmt.Sprintf("/users/%d/wallet/topups/confirm", user), map[string]any{"reference": ref})
		var r models.TopupResult
		json.Unmarshal(body, &r)
		return res.StatusCode, r
	}

	t.Run("pago aprobado: acredita una sola vez aunque se confirme varias veces a la vez", func(t *testing.T) {
		c := startTopup(1, 75000)
		if !strings.HasPrefix(c.CheckoutURL, "https://sandboxcheckout.rapyd.net/?token=checkout_") {
			t.Fatalf("checkout = %+v", c)
		}
		api.pay(c.Reference, "payment_aprobado", 75000, true)

		var wg sync.WaitGroup
		for i := 0; i < 8; i++ {
			wg.Add(1)
			go func() { defer wg.Done(); confirm(1, c.Reference) }()
		}
		wg.Wait()

		code, r := confirm(1, c.Reference)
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
		api.pay(c.Reference, "payment_rechazado", 30000, false)
		code, r := confirm(2, c.Reference)
		if code != 200 || r.Topup.Status != models.TopupRejected || r.Topup.Reason == nil {
			t.Fatalf("confirmar: %d %+v", code, r.Topup)
		}
		if r.Wallet.Available != 500000 {
			t.Fatalf("saldo = %v", r.Wallet.Available)
		}
	})

	t.Run("pago con el monto alterado: se rechaza", func(t *testing.T) {
		c := startTopup(3, 100000)
		api.pay(c.Reference, "payment_alterado", 1500, true) // pagó 1500 en vez de 100000
		_, r := confirm(3, c.Reference)
		if r.Topup.Status != models.TopupRejected || r.Wallet.Available != 500000 {
			t.Fatalf("recarga = %+v, saldo = %v", r.Topup, r.Wallet.Available)
		}
	})

	t.Run("la recarga de otro usuario o desconocida responde 404", func(t *testing.T) {
		c := startTopup(1, 20000)
		api.pay(c.Reference, "payment_de_1", 20000, true)
		if code, _ := confirm(2, c.Reference); code != http.StatusNotFound {
			t.Fatalf("otro usuario: %d", code)
		}
		if code, _ := confirm(1, "pz-1-0000000000000000"); code != http.StatusNotFound {
			t.Fatalf("desconocida: %d", code)
		}
	})

	t.Run("validaciones", func(t *testing.T) {
		if res, _ := post("/users/1/wallet/topups", map[string]any{"amount": 100}); res.StatusCode != http.StatusBadRequest {
			t.Fatalf("monto menor al mínimo: %d", res.StatusCode)
		}
		if res, _ := post("/users/1/wallet/topups/confirm", map[string]any{"reference": "../merchants"}); res.StatusCode != http.StatusBadRequest {
			t.Fatalf("referencia inválida: %d", res.StatusCode)
		}
		if res, _ := post("/users/1/wallet/topups/confirm", map[string]any{"reference": "pz-1-0000000000000000", "transactionId": "a/b"}); res.StatusCode != http.StatusBadRequest {
			t.Fatalf("id inválido: %d", res.StatusCode)
		}
	})
}

func TestTopupsWithoutGatewayKeysRespond503(t *testing.T) {
	db := setupTestDB(t)
	defer db.Close()
	repo := repositories.NewWalletRepository(db)
	ctrl := controllers.NewWalletController(services.NewWalletService(repo))
	ctrl.Topups = controllers.NewTopupController(services.NewTopupService(repo, rapyd.NewClient(rapyd.Config{}, nil), "https://pujaz.test/billetera/recarga"))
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
