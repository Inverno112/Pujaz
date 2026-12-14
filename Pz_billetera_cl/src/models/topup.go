package models

import "time"

// Estados de una recarga con la pasarela de pagos.
const (
	TopupPending  = "PENDING"  // creada; el usuario todavía no paga o Wompi no ha terminado
	TopupApproved = "APPROVED" // Wompi aprobó el pago y el saldo ya se acreditó (una sola vez)
	TopupRejected = "REJECTED" // el pago fue rechazado o llegó alterado; el saldo no cambió
)

// Topup es una recarga con la pasarela de pagos (rest.md §2).
type Topup struct {
	Reference     string     `json:"reference"`
	UserID        string     `json:"userId"`
	Amount        float64    `json:"amount"` // en pesos
	Currency      string     `json:"currency"`
	Status        string     `json:"status"`
	TransactionID *string    `json:"transactionId"`
	Reason        *string    `json:"reason"` // por qué se rechazó; null si no se rechazó
	CreatedAt     time.Time  `json:"createdAt"`
	ResolvedAt    *time.Time `json:"resolvedAt"`

	AmountInCents int64 `json:"-"`
}

// TopupStartRequest es el cuerpo de POST /users/{id}/wallet/topups.
type TopupStartRequest struct {
	Amount float64 `json:"amount"`
}

// TopupCheckout tiene lo que el front necesita para abrir el Web Checkout de Wompi.
// La firma de integridad se calcula aquí: el secreto nunca sale de la billetera.
type TopupCheckout struct {
	Reference     string `json:"reference"`
	AmountInCents int64  `json:"amountInCents"`
	Currency      string `json:"currency"`
	PublicKey     string `json:"publicKey"`
	Signature     string `json:"signature"`
	CheckoutURL   string `json:"checkoutUrl"`
}

// TopupConfirmRequest es el cuerpo de POST /users/{id}/wallet/topups/confirm.
type TopupConfirmRequest struct {
	TransactionID string `json:"transactionId"`
}

// TopupResult es la respuesta de confirmar: la recarga y la billetera después de confirmarla.
type TopupResult struct {
	Topup  Topup          `json:"topup"`
	Wallet WalletResponse `json:"wallet"`
}
