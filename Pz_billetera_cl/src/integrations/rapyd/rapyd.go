// Package rapyd es el adaptador (Anti-Corruption Layer) hacia la pasarela de pagos Rapyd. Cumple
// el puerto services.PasarelaPagos con su Hosted Checkout: abre una página de pago con la
// referencia de Pujaz (merchant_reference_id) y después la consulta por su id. No usa webhook.
//
// API: https://docs.rapyd.net (sandbox: https://sandboxapi.rapyd.net).
package rapyd

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"Pz_billetera_cl/src/services"
)

const DefaultAPIURL = "https://sandboxapi.rapyd.net"

// País de la cuenta: las recargas son en pesos colombianos.
const country = "CO"

// Config sale de variables de entorno. Las llaves van en .env o en el Secret pujaz-secretos,
// nunca en el repositorio.
type Config struct {
	APIURL    string // RAPYD_API_URL
	AccessKey string // RAPYD_ACCESS_KEY
	SecretKey string // RAPYD_SECRET_KEY
}

func ConfigFromEnv() Config {
	api := strings.TrimSpace(os.Getenv("RAPYD_API_URL"))
	if api == "" {
		api = DefaultAPIURL
	}
	return Config{
		APIURL:    api,
		AccessKey: strings.TrimSpace(os.Getenv("RAPYD_ACCESS_KEY")),
		SecretKey: strings.TrimSpace(os.Getenv("RAPYD_SECRET_KEY")),
	}
}

type Client struct {
	cfg  Config
	http *http.Client
	now  func() time.Time
}

func NewClient(cfg Config, httpClient *http.Client) *Client {
	if httpClient == nil {
		// Menos que los 4 s del balanceador: si Rapyd tarda, el error llega a tiempo.
		httpClient = &http.Client{Timeout: 3 * time.Second}
	}
	cfg.APIURL = strings.TrimRight(cfg.APIURL, "/")
	return &Client{cfg: cfg, http: httpClient, now: time.Now}
}

func (c *Client) Nombre() string   { return "rapyd" }
func (c *Client) Habilitada() bool { return c.cfg.AccessKey != "" && c.cfg.SecretKey != "" }

// Firma de cada petición: BASE64(HEX(HMAC-SHA256(método + ruta + salt + timestamp + access_key +
// secret_key + cuerpo))). El método va en minúsculas y el cuerpo sin espacios.
func Firma(metodo, ruta, salt, timestamp, accessKey, secretKey, cuerpo string) string {
	h := hmac.New(sha256.New, []byte(secretKey))
	h.Write([]byte(metodo + ruta + salt + timestamp + accessKey + secretKey + cuerpo))
	return base64.URLEncoding.EncodeToString([]byte(hex.EncodeToString(h.Sum(nil))))
}

// respuesta común de Rapyd; solo los campos que se usan.
type respuesta struct {
	Status struct {
		Status    string `json:"status"`
		ErrorCode string `json:"error_code"`
		Message   string `json:"message"`
	} `json:"status"`
	Data *checkout `json:"data"`
}

type checkout struct {
	ID                  string   `json:"id"`
	Status              string   `json:"status"`
	RedirectURL         string   `json:"redirect_url"`
	Currency            string   `json:"currency"`
	Amount              *float64 `json:"amount"`
	MerchantReferenceID string   `json:"merchant_reference_id"`
	PageExpiration      int64    `json:"page_expiration"`
	Payment             *struct {
		ID                  *string  `json:"id"`
		Status              *string  `json:"status"`
		Paid                bool     `json:"paid"`
		Amount              *float64 `json:"amount"`
		CurrencyCode        string   `json:"currency_code"`
		MerchantReferenceID string   `json:"merchant_reference_id"`
		FailureMessage      *string  `json:"failure_message"`
	} `json:"payment"`
}

func (c *Client) llamar(ctx context.Context, metodo, ruta string, cuerpo any) (int, respuesta, error) {
	var texto []byte
	if cuerpo != nil {
		// Sin escapar &, < y >: la firma se calcula sobre el texto tal como lo lee Rapyd.
		var buf bytes.Buffer
		enc := json.NewEncoder(&buf)
		enc.SetEscapeHTML(false)
		if err := enc.Encode(cuerpo); err != nil {
			return 0, respuesta{}, err
		}
		texto = bytes.TrimRight(buf.Bytes(), "\n")
	}
	salt, err := nuevoSalt()
	if err != nil {
		return 0, respuesta{}, err
	}
	ts := strconv.FormatInt(c.now().Unix(), 10)
	req, err := http.NewRequestWithContext(ctx, strings.ToUpper(metodo), c.cfg.APIURL+ruta, bytes.NewReader(texto))
	if err != nil {
		return 0, respuesta{}, fmt.Errorf("%w: %v", services.ErrPasarelaCaida, err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("access_key", c.cfg.AccessKey)
	req.Header.Set("salt", salt)
	req.Header.Set("timestamp", ts)
	req.Header.Set("signature", Firma(strings.ToLower(metodo), ruta, salt, ts, c.cfg.AccessKey, c.cfg.SecretKey, string(texto)))
	if cuerpo != nil {
		req.Header.Set("idempotency", ts+salt)
	}

	res, err := c.http.Do(req)
	if err != nil {
		return 0, respuesta{}, fmt.Errorf("%w: %v", services.ErrPasarelaCaida, err)
	}
	defer res.Body.Close()
	body, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return 0, respuesta{}, fmt.Errorf("%w: %v", services.ErrPasarelaCaida, err)
	}
	var r respuesta
	if err := json.Unmarshal(body, &r); err != nil {
		return res.StatusCode, r, fmt.Errorf("%w: Rapyd respondió %d sin JSON", services.ErrPasarelaCaida, res.StatusCode)
	}
	return res.StatusCode, r, nil
}

// IniciarPago crea la página de pago (POST /v1/checkout) con la referencia de Pujaz.
func (c *Client) IniciarPago(ctx context.Context, referencia string, montoCentavos int64, moneda, urlRegreso string) (services.PagoIniciado, error) {
	if !c.Habilitada() {
		return services.PagoIniciado{}, services.ErrPasarelaNoConfigurada
	}
	code, r, err := c.llamar(ctx, "post", "/v1/checkout", map[string]any{
		"amount":                montoCentavos / 100, // Rapyd cobra en pesos
		"country":               country,
		"currency":              moneda,
		"merchant_reference_id": referencia,
		"complete_checkout_url": urlRegreso,
	})
	if err != nil {
		return services.PagoIniciado{}, err
	}
	if code != http.StatusOK || r.Status.Status != "SUCCESS" || r.Data == nil || r.Data.ID == "" || r.Data.RedirectURL == "" {
		return services.PagoIniciado{}, fmt.Errorf("%w: Rapyd respondió %d %s %s", services.ErrPasarelaCaida, code, r.Status.ErrorCode, r.Status.Message)
	}
	return services.PagoIniciado{IDExterno: r.Data.ID, URL: r.Data.RedirectURL}, nil
}

var checkoutIDPattern = regexp.MustCompile(`^checkout_[A-Za-z0-9]{1,64}$`)

// ConsultarPago lee la página de pago (GET /v1/checkout/{id}) y traduce su pago.
func (c *Client) ConsultarPago(ctx context.Context, idExterno string) (services.Pago, error) {
	if !c.Habilitada() {
		return services.Pago{}, services.ErrPasarelaNoConfigurada
	}
	if !checkoutIDPattern.MatchString(idExterno) {
		return services.Pago{}, services.ErrPagoNoEncontrado
	}
	code, r, err := c.llamar(ctx, "get", "/v1/checkout/"+idExterno, nil)
	if err != nil {
		return services.Pago{}, err
	}
	if code == http.StatusNotFound || (code == http.StatusBadRequest && strings.Contains(r.Status.ErrorCode, "NOT_FOUND")) {
		return services.Pago{}, services.ErrPagoNoEncontrado
	}
	if code != http.StatusOK || r.Status.Status != "SUCCESS" || r.Data == nil {
		return services.Pago{}, fmt.Errorf("%w: Rapyd respondió %d %s", services.ErrPasarelaCaida, code, r.Status.ErrorCode)
	}
	return traducir(r.Data, c.now()), nil
}

// Estados de un pago de Rapyd: CLO = cerrado (cobrado), ACT = activo (en curso),
// ERR = error, CAN = cancelado, EXP = expirado, REV = reversado.
func traducir(d *checkout, ahora time.Time) services.Pago {
	p := services.Pago{Referencia: d.MerchantReferenceID, Moneda: d.Currency, Estado: services.PagoPendiente}
	if d.Amount != nil {
		p.MontoCentavos = int64(math.Round(*d.Amount * 100))
	}
	if pay := d.Payment; pay != nil {
		if pay.MerchantReferenceID != "" {
			p.Referencia = pay.MerchantReferenceID
		}
		if pay.CurrencyCode != "" {
			p.Moneda = pay.CurrencyCode
		}
		if pay.Amount != nil && *pay.Amount > 0 {
			p.MontoCentavos = int64(math.Round(*pay.Amount * 100))
		}
		if pay.ID != nil {
			p.IDTransaccion = *pay.ID
		}
		if pay.FailureMessage != nil {
			p.Detalle = *pay.FailureMessage
		}
		estado := ""
		if pay.Status != nil {
			estado = *pay.Status
		}
		switch {
		case pay.Paid && estado == "CLO":
			p.Estado = services.PagoAprobado
		case estado == "ERR" || estado == "CAN" || estado == "EXP" || estado == "REV":
			p.Estado = services.PagoRechazado
		}
	}
	// Página vencida sin pago: ya no se puede pagar.
	if p.Estado == services.PagoPendiente && p.IDTransaccion == "" && d.PageExpiration > 0 && ahora.Unix() > d.PageExpiration {
		p.Estado = services.PagoRechazado
		p.Detalle = "La página de pago expiró sin que se pagara."
	}
	return p
}

func nuevoSalt() (string, error) {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}
