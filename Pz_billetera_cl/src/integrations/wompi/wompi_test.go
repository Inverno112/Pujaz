package wompi

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"Pz_billetera_cl/src/services"
)

func testConfig(apiURL string) Config {
	return Config{APIURL: apiURL, CheckoutURL: DefaultCheckoutURL, PublicKey: "pub_test_x", PrivateKey: "prv_test_x", IntegritySecret: "test_integrity_x"}
}

// Ejemplo de la documentación de Wompi (Widget & Checkout Web, paso 3).
func TestIntegritySignatureMatchesWompiDocs(t *testing.T) {
	got := IntegritySignature("sk8-438k4-xmxm392-sn2m", 2490000, "COP", "prod_integrity_Z5mMke9x0k8gpErbDqwrJXMqsI6SFli6")
	want := "37c8407747e595535433ef8f6a811d853cd943046624a0ec04662b17bbf33bf5"
	if got != want {
		t.Fatalf("firma = %s, se esperaba %s", got, want)
	}
}

func TestGetTransactionTranslatesWompiResponse(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/transactions/11004-1718123303-80111" {
			t.Errorf("ruta = %s", r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer prv_test_x" {
			t.Errorf("Authorization = %q", r.Header.Get("Authorization"))
		}
		w.Write([]byte(`{"data":{"id":"11004-1718123303-80111","status":"APPROVED","status_message":null,
			"reference":"pz-7-abc","amount_in_cents":5000000,"currency":"COP","payment_method_type":"CARD",
			"customer_email":"ana@correo.com","redirect_url":"https://x"}}`))
	}))
	defer srv.Close()

	tx, err := NewClient(testConfig(srv.URL+"/v1/"), nil).GetTransaction(context.Background(), "11004-1718123303-80111")
	if err != nil {
		t.Fatal(err)
	}
	want := Transaction{ID: "11004-1718123303-80111", Status: "APPROVED", Reference: "pz-7-abc", AmountInCents: 5000000, Currency: "COP"}
	if tx != want {
		t.Fatalf("transacción = %+v, se esperaba %+v", tx, want)
	}
}

func TestGetTransactionErrors(t *testing.T) {
	cases := []struct {
		name   string
		status int
		body   string
		want   error
	}{
		{"no existe", 404, `{"error":{"type":"NOT_FOUND_ERROR"}}`, ErrTransactionNotFound},
		{"error del servidor", 503, `Service Unavailable`, ErrUnavailable},
		{"no es JSON", 200, `<html>`, ErrUnavailable},
		{"sin monto", 200, `{"data":{"id":"1","status":"APPROVED","reference":"r","currency":"COP"}}`, ErrUnavailable},
		{"sin data", 200, `{}`, ErrUnavailable},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(c.status)
				w.Write([]byte(c.body))
			}))
			defer srv.Close()
			_, err := NewClient(testConfig(srv.URL), nil).GetTransaction(context.Background(), "1")
			if !errors.Is(err, c.want) {
				t.Fatalf("error = %v, se esperaba %v", err, c.want)
			}
		})
	}
}

func TestGetTransactionRejectsBadIDWithoutCallingWompi(t *testing.T) {
	called := false
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { called = true }))
	defer srv.Close()
	for _, id := range []string{"", "../merchants/x", "a/b", "id?x=1"} {
		if _, err := NewClient(testConfig(srv.URL), nil).GetTransaction(context.Background(), id); !errors.Is(err, ErrTransactionNotFound) {
			t.Errorf("id %q: error = %v", id, err)
		}
	}
	if called {
		t.Fatal("no debió llamar a Wompi con un id inválido")
	}
}

func TestNotConfigured(t *testing.T) {
	c := NewClient(Config{APIURL: DefaultAPIURL}, nil)
	if c.Enabled() {
		t.Fatal("sin llaves no debe quedar habilitado")
	}
	if _, err := c.GetTransaction(context.Background(), "1"); !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("error = %v", err)
	}
}

func TestIniciarPagoArmaLaURLFirmadaDelCheckout(t *testing.T) {
	ini, err := NewClient(testConfig(DefaultAPIURL), nil).IniciarPago(context.Background(), "pz-7-abc", 5000000, "COP", "https://pujaz.test/billetera/recarga?ref=pz-7-abc")
	if err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(ini.URL)
	if err != nil || u.Scheme+"://"+u.Host+u.Path != DefaultCheckoutURL {
		t.Fatalf("url = %s", ini.URL)
	}
	q := u.Query()
	if q.Get("public-key") != "pub_test_x" || q.Get("amount-in-cents") != "5000000" || q.Get("reference") != "pz-7-abc" ||
		q.Get("redirect-url") != "https://pujaz.test/billetera/recarga?ref=pz-7-abc" ||
		q.Get("signature:integrity") != IntegritySignature("pz-7-abc", 5000000, "COP", "test_integrity_x") {
		t.Fatalf("parámetros = %v", q)
	}
	if ini.IDExterno != "" {
		t.Fatal("Wompi da el id al volver, no al iniciar")
	}
}

func TestConsultarPagoTraduceLosEstados(t *testing.T) {
	for estado, want := range map[string]services.EstadoPago{
		StatusApproved: services.PagoAprobado, StatusPending: services.PagoPendiente,
		StatusDeclined: services.PagoRechazado, StatusVoided: services.PagoRechazado, StatusError: services.PagoRechazado,
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Write([]byte(`{"data":{"id":"1-2-3","status":"` + estado + `","reference":"pz-7-abc","amount_in_cents":5000000,"currency":"COP"}}`))
		}))
		p, err := NewClient(testConfig(srv.URL), nil).ConsultarPago(context.Background(), "1-2-3")
		srv.Close()
		if err != nil || p.Estado != want || p.Referencia != "pz-7-abc" || p.IDTransaccion != "1-2-3" || p.MontoCentavos != 5000000 {
			t.Errorf("%s: pago = %+v, %v", estado, p, err)
		}
	}
}
