package rapyd

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"Pz_billetera_cl/src/services"
)

func testConfig(api string) Config { return Config{APIURL: api, AccessKey: "acceso", SecretKey: "secreto"} }

// Firma calculada a mano con la fórmula de la documentación de Rapyd.
func TestFirmaSigueLaFormulaDeRapyd(t *testing.T) {
	h := hmac.New(sha256.New, []byte("secreto"))
	h.Write([]byte("get/v1/checkout/checkout_1abcdef1234567890acceso" + "secreto"))
	want := base64.URLEncoding.EncodeToString([]byte(hex.EncodeToString(h.Sum(nil))))
	if got := Firma("get", "/v1/checkout/checkout_1", "abcdef12", "34567890", "acceso", "secreto", ""); got != want {
		t.Fatalf("firma = %s, se esperaba %s", got, want)
	}
}

// fakeRapyd verifica la firma de cada petición como lo haría Rapyd.
func fakeRapyd(t *testing.T, handler func(w http.ResponseWriter, r *http.Request, body string)) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		want := Firma(strings.ToLower(r.Method), r.URL.RequestURI(), r.Header.Get("salt"), r.Header.Get("timestamp"), "acceso", "secreto", string(b))
		if r.Header.Get("access_key") != "acceso" || r.Header.Get("signature") != want {
			w.WriteHeader(http.StatusUnauthorized)
			w.Write([]byte(`{"status":{"status":"ERROR","error_code":"UNAUTHENTICATED_API_CALL"}}`))
			return
		}
		handler(w, r, string(b))
	}))
}

func TestIniciarPagoCreaElCheckoutFirmado(t *testing.T) {
	srv := fakeRapyd(t, func(w http.ResponseWriter, r *http.Request, body string) {
		if r.Method != http.MethodPost || r.URL.Path != "/v1/checkout" {
			t.Errorf("%s %s", r.Method, r.URL.Path)
		}
		var b map[string]any
		json.Unmarshal([]byte(body), &b)
		if b["amount"] != 50000.0 || b["currency"] != "COP" || b["country"] != "CO" || b["merchant_reference_id"] != "pz-7-abc" ||
			b["complete_checkout_url"] != "https://pujaz.test/billetera/recarga?ref=pz-7-abc&x=1" {
			t.Errorf("cuerpo = %s", body)
		}
		if strings.Contains(body, `\u0026`) {
			t.Errorf("el cuerpo no debe escapar &: %s", body)
		}
		w.Write([]byte(`{"status":{"status":"SUCCESS"},"data":{"id":"checkout_abc123","redirect_url":"https://sandboxcheckout.rapyd.net/?token=checkout_abc123"}}`))
	})
	defer srv.Close()
	ini, err := NewClient(testConfig(srv.URL), nil).IniciarPago(context.Background(), "pz-7-abc", 5000000, "COP", "https://pujaz.test/billetera/recarga?ref=pz-7-abc&x=1")
	if err != nil {
		t.Fatal(err)
	}
	if ini.IDExterno != "checkout_abc123" || ini.URL != "https://sandboxcheckout.rapyd.net/?token=checkout_abc123" {
		t.Fatalf("iniciado = %+v", ini)
	}
}

// Respuesta real del sandbox (recortada) de un pago aprobado con tarjeta Visa en Colombia.
const checkoutPagado = `{"status":{"status":"SUCCESS"},"data":{"id":"checkout_abc123","status":"DON","currency":"COP","amount":20000,
"merchant_reference_id":"pz-7-abc","page_expiration":1797300000,"payment":{"id":"payment_0d2a","status":"CLO","paid":true,"amount":20000,
"currency_code":"COP","merchant_reference_id":"pz-7-abc","payment_method_type":"co_visa_c_card","failure_message":null}}}`

func TestConsultarPagoTraduceElCheckout(t *testing.T) {
	cases := []struct {
		name string
		body string
		want services.Pago
	}{
		{"pagado", checkoutPagado, services.Pago{IDTransaccion: "payment_0d2a", Referencia: "pz-7-abc", Estado: services.PagoAprobado, MontoCentavos: 2000000, Moneda: "COP"}},
		{"sin pagar", `{"status":{"status":"SUCCESS"},"data":{"id":"checkout_abc123","status":"NEW","currency":"COP","amount":20000,"page_expiration":1797300000,
			"payment":{"id":null,"status":null,"paid":false,"amount":20000,"currency_code":"COP","merchant_reference_id":"pz-7-abc"}}}`,
			services.Pago{Referencia: "pz-7-abc", Estado: services.PagoPendiente, MontoCentavos: 2000000, Moneda: "COP"}},
		{"con error", `{"status":{"status":"SUCCESS"},"data":{"id":"checkout_abc123","currency":"COP","amount":20000,
			"payment":{"id":"payment_9","status":"ERR","paid":false,"amount":20000,"currency_code":"COP","merchant_reference_id":"pz-7-abc","failure_message":"Tarjeta rechazada"}}}`,
			services.Pago{IDTransaccion: "payment_9", Referencia: "pz-7-abc", Estado: services.PagoRechazado, MontoCentavos: 2000000, Moneda: "COP", Detalle: "Tarjeta rechazada"}},
		{"página vencida sin pago", `{"status":{"status":"SUCCESS"},"data":{"id":"checkout_abc123","status":"NEW","currency":"COP","amount":20000,"page_expiration":1000,
			"payment":{"id":null,"status":null,"paid":false,"amount":20000,"currency_code":"COP","merchant_reference_id":"pz-7-abc"}}}`,
			services.Pago{Referencia: "pz-7-abc", Estado: services.PagoRechazado, MontoCentavos: 2000000, Moneda: "COP", Detalle: "La página de pago expiró sin que se pagara."}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			srv := fakeRapyd(t, func(w http.ResponseWriter, r *http.Request, _ string) {
				if r.Method != http.MethodGet || r.URL.Path != "/v1/checkout/checkout_abc123" {
					t.Errorf("%s %s", r.Method, r.URL.Path)
				}
				w.Write([]byte(c.body))
			})
			defer srv.Close()
			cl := NewClient(testConfig(srv.URL), nil)
			cl.now = func() time.Time { return time.Unix(1797282600, 0) }
			p, err := cl.ConsultarPago(context.Background(), "checkout_abc123")
			if err != nil || p != c.want {
				t.Fatalf("pago = %+v, %v\nse esperaba %+v", p, err, c.want)
			}
		})
	}
}

func TestConsultarPagoErrores(t *testing.T) {
	cases := []struct {
		name   string
		status int
		body   string
		want   error
	}{
		{"no existe", 404, `{"status":{"status":"ERROR","error_code":"ERROR_GET_CHECKOUT_PAGE"}}`, services.ErrPagoNoEncontrado},
		{"no existe (400)", 400, `{"status":{"status":"ERROR","error_code":"CHECKOUT_NOT_FOUND"}}`, services.ErrPagoNoEncontrado},
		{"error del servidor", 503, `Service Unavailable`, services.ErrPasarelaCaida},
		{"llaves inválidas", 401, `{"status":{"status":"ERROR","error_code":"UNAUTHENTICATED_API_CALL"}}`, services.ErrPasarelaCaida},
		{"sin data", 200, `{"status":{"status":"SUCCESS"}}`, services.ErrPasarelaCaida},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(c.status)
				w.Write([]byte(c.body))
			}))
			defer srv.Close()
			if _, err := NewClient(testConfig(srv.URL), nil).ConsultarPago(context.Background(), "checkout_abc123"); !errors.Is(err, c.want) {
				t.Fatalf("error = %v, se esperaba %v", err, c.want)
			}
		})
	}
}

func TestConsultarPagoRechazaIDsInvalidosSinLlamar(t *testing.T) {
	called := false
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { called = true }))
	defer srv.Close()
	for _, id := range []string{"", "../v1/payments", "checkout_a/b", "payment_123", "checkout_x?y=1"} {
		if _, err := NewClient(testConfig(srv.URL), nil).ConsultarPago(context.Background(), id); !errors.Is(err, services.ErrPagoNoEncontrado) {
			t.Errorf("id %q: error = %v", id, err)
		}
	}
	if called {
		t.Fatal("no debió llamar a Rapyd con un id inválido")
	}
}

func TestSinLlavesOLenta(t *testing.T) {
	c := NewClient(Config{APIURL: DefaultAPIURL}, nil)
	if c.Habilitada() {
		t.Fatal("sin llaves no debe quedar habilitada")
	}
	if _, err := c.IniciarPago(context.Background(), "r", 100, "COP", "u"); !errors.Is(err, services.ErrPasarelaNoConfigurada) {
		t.Fatalf("iniciar sin llaves: %v", err)
	}
	if _, err := c.ConsultarPago(context.Background(), "checkout_1"); !errors.Is(err, services.ErrPasarelaNoConfigurada) {
		t.Fatalf("consultar sin llaves: %v", err)
	}

	lenta := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { time.Sleep(300 * time.Millisecond) }))
	defer lenta.Close()
	cl := NewClient(testConfig(lenta.URL), &http.Client{Timeout: 50 * time.Millisecond})
	if _, err := cl.ConsultarPago(context.Background(), "checkout_1"); !errors.Is(err, services.ErrPasarelaCaida) {
		t.Fatalf("Rapyd lenta: %v", err)
	}
}
