package models

import "time"

// Estados de una recarga con la pasarela de pagos.
const (
	TopupPending  = "PENDING"  // creada; el usuario todavía no paga o la pasarela no ha terminado
	TopupApproved = "APPROVED" // la pasarela aprobó el pago y el saldo ya se acreditó (una sola vez)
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

	AmountInCents int64   `json:"-"`
	Gateway       *string `json:"-"` // pasarela con la que se abrió el pago
	CheckoutID    *string `json:"-"` // id del pago en la pasarela, si lo dio al iniciarlo
}

// TopupStartRequest es el cuerpo de POST /users/{id}/wallet/topups.
type TopupStartRequest struct {
	Amount float64 `json:"amount"`
}

// TopupCheckout dice a dónde mandar al usuario para pagar. Las llaves y firmas se quedan en la
// billetera: el front solo recibe la URL de la pasarela.
type TopupCheckout struct {
	Reference   string `json:"reference"`
	CheckoutURL string `json:"checkoutUrl"`
}

// TopupConfirmRequest es el cuerpo de POST /users/{id}/wallet/topups/confirm.
// reference es la de Pujaz (vuelve en ?ref=); transactionId es opcional y solo lo usa la pasarela
// que entrega el id del pago al volver (Wompi, ?id=).
type TopupConfirmRequest struct {
	Reference     string `json:"reference"`
	TransactionID string `json:"transactionId"`
}

// TopupResult es la respuesta de confirmar: la recarga y la billetera después de confirmarla.
type TopupResult struct {
	Topup  Topup          `json:"topup"`
	Wallet WalletResponse `json:"wallet"`
}
