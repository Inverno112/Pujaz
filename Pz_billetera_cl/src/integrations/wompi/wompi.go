// Package wompi es el adaptador (Anti-Corruption Layer) hacia la pasarela de pagos Wompi.
// Es el único lugar de Pujaz que conoce el formato del API de Wompi: lo traduce a Transaction,
// que solo tiene lo que la billetera necesita para decidir si acredita una recarga.
//
// API: https://docs.wompi.co (sandbox: https://sandbox.wompi.co/v1).
package wompi

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	DefaultAPIURL      = "https://sandbox.wompi.co/v1"
	DefaultCheckoutURL = "https://checkout.wompi.co/p/"
)

var (
	// ErrNotConfigured: faltan las llaves de Wompi en el entorno.
	ErrNotConfigured = errors.New("pasarela de pagos no configurada")
	// ErrTransactionNotFound: Wompi no conoce esa transacción.
	ErrTransactionNotFound = errors.New("transacción no encontrada en Wompi")
	// ErrUnavailable: Wompi no respondió o respondió algo que no se puede usar.
	ErrUnavailable = errors.New("la pasarela de pagos no está disponible")
)

// Estados finales y no finales de una transacción de Wompi.
const (
	StatusApproved = "APPROVED"
	StatusPending  = "PENDING"
	StatusDeclined = "DECLINED"
	StatusVoided   = "VOIDED"
	StatusError    = "ERROR"
)

// Config sale de variables de entorno. Las llaves van en .env o en el Secret pujaz-secretos,
// nunca en el repositorio.
type Config struct {
	APIURL          string // WOMPI_API_URL
	CheckoutURL     string // WOMPI_CHECKOUT_URL
	PublicKey       string // WOMPI_PUBLIC_KEY (pub_test_...)
	PrivateKey      string // WOMPI_PRIVATE_KEY (prv_test_...)
	IntegritySecret string // WOMPI_INTEGRITY_SECRET (test_integrity_...)
}

func ConfigFromEnv() Config {
	return Config{
		APIURL:          envOr("WOMPI_API_URL", DefaultAPIURL),
		CheckoutURL:     envOr("WOMPI_CHECKOUT_URL", DefaultCheckoutURL),
		PublicKey:       strings.TrimSpace(os.Getenv("WOMPI_PUBLIC_KEY")),
		PrivateKey:      strings.TrimSpace(os.Getenv("WOMPI_PRIVATE_KEY")),
		IntegritySecret: strings.TrimSpace(os.Getenv("WOMPI_INTEGRITY_SECRET")),
	}
}

func envOr(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

// Transaction es la transacción de Wompi traducida al modelo de Pujaz.
type Transaction struct {
	ID            string
	Status        string
	StatusMessage string
	Reference     string
	AmountInCents int64
	Currency      string
}

// Client habla con el API de Wompi.
type Client struct {
	cfg  Config
	http *http.Client
}

func NewClient(cfg Config, httpClient *http.Client) *Client {
	if httpClient == nil {
		// Wompi está en internet: no se espera más de 10 s por una consulta.
		httpClient = &http.Client{Timeout: 10 * time.Second}
	}
	cfg.APIURL = strings.TrimRight(cfg.APIURL, "/")
	return &Client{cfg: cfg, http: httpClient}
}

// Enabled dice si están las tres llaves que usa la billetera.
func (c *Client) Enabled() bool {
	return c.cfg.PublicKey != "" && c.cfg.PrivateKey != "" && c.cfg.IntegritySecret != ""
}

func (c *Client) PublicKey() string   { return c.cfg.PublicKey }
func (c *Client) CheckoutURL() string { return c.cfg.CheckoutURL }

// Signature es la firma de integridad del Web Checkout:
// SHA-256 de <referencia><monto en centavos><moneda><secreto de integridad>, en hexadecimal.
func (c *Client) Signature(reference string, amountInCents int64, currency string) string {
	return IntegritySignature(reference, amountInCents, currency, c.cfg.IntegritySecret)
}

func IntegritySignature(reference string, amountInCents int64, currency, secret string) string {
	sum := sha256.Sum256([]byte(reference + strconv.FormatInt(amountInCents, 10) + currency + secret))
	return hex.EncodeToString(sum[:])
}

// Los ids de Wompi tienen la forma 11004-1718123303-80111. Se valida antes de armar la URL.
var transactionIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

func ValidTransactionID(id string) bool { return transactionIDPattern.MatchString(id) }

// respuesta de GET /v1/transactions/{id}; solo los campos que se usan.
type transactionResponse struct {
	Data *struct {
		ID            string  `json:"id"`
		Status        string  `json:"status"`
		StatusMessage *string `json:"status_message"`
		Reference     string  `json:"reference"`
		AmountInCents *int64  `json:"amount_in_cents"`
		Currency      string  `json:"currency"`
	} `json:"data"`
}

// GetTransaction consulta a Wompi el estado real de una transacción. La billetera no le cree al
// navegador: el id que trae el usuario solo sirve para preguntarle a Wompi.
func (c *Client) GetTransaction(ctx context.Context, id string) (Transaction, error) {
	if !c.Enabled() {
		return Transaction{}, ErrNotConfigured
	}
	if !ValidTransactionID(id) {
		return Transaction{}, ErrTransactionNotFound
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.cfg.APIURL+"/transactions/"+url.PathEscape(id), nil)
	if err != nil {
		return Transaction{}, fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.cfg.PrivateKey)

	res, err := c.http.Do(req)
	if err != nil {
		return Transaction{}, fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	defer res.Body.Close()
	body, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return Transaction{}, fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	if res.StatusCode == http.StatusNotFound {
		return Transaction{}, ErrTransactionNotFound
	}
	if res.StatusCode != http.StatusOK {
		return Transaction{}, fmt.Errorf("%w: Wompi respondió %d", ErrUnavailable, res.StatusCode)
	}
	return parseTransaction(body)
}

func parseTransaction(body []byte) (Transaction, error) {
	var parsed transactionResponse
	if err := json.Unmarshal(body, &parsed); err != nil {
		return Transaction{}, fmt.Errorf("%w: respuesta que no es JSON", ErrUnavailable)
	}
	d := parsed.Data
	if d == nil || d.ID == "" || d.Status == "" || d.Reference == "" || d.AmountInCents == nil || d.Currency == "" {
		return Transaction{}, fmt.Errorf("%w: a la transacción le faltan campos", ErrUnavailable)
	}
	t := Transaction{
		ID:            d.ID,
		Status:        d.Status,
		Reference:     d.Reference,
		AmountInCents: *d.AmountInCents,
		Currency:      d.Currency,
	}
	if d.StatusMessage != nil {
		t.StatusMessage = *d.StatusMessage
	}
	return t, nil
}
