package repositories

import (
	"context"
	"database/sql"
	"strconv"
	"time"

	"Pz_billetera_cl/src/models"
)

const topupColumns = "reference, user_id, amount_in_cents, currency, status, transaction_id, reason, created_at, resolved_at, gateway, checkout_id"

type rowScanner interface{ Scan(dest ...any) error }

func scanTopup(row rowScanner) (*models.Topup, error) {
	var t models.Topup
	var userID int
	var txID, reason, gateway, checkoutID sql.NullString
	var resolved sql.NullTime
	if err := row.Scan(&t.Reference, &userID, &t.AmountInCents, &t.Currency, &t.Status, &txID, &reason, &t.CreatedAt, &resolved, &gateway, &checkoutID); err != nil {
		if err == sql.ErrNoRows {
			return nil, ErrNotFound
		}
		return nil, err
	}
	t.UserID = strconv.Itoa(userID)
	t.Amount = float64(t.AmountInCents) / 100
	if txID.Valid {
		t.TransactionID = &txID.String
	}
	if reason.Valid {
		t.Reason = &reason.String
	}
	if gateway.Valid {
		t.Gateway = &gateway.String
	}
	if checkoutID.Valid && checkoutID.String != "" {
		t.CheckoutID = &checkoutID.String
	}
	if resolved.Valid {
		r := resolved.Time
		t.ResolvedAt = &r
	}
	return &t, nil
}

// CreateTopup crea una recarga pendiente.
func (r *WalletRepository) CreateTopup(ctx context.Context, userID int, reference string, amountInCents int64, currency string) (*models.Topup, error) {
	row := r.db.QueryRowContext(ctx,
		"INSERT INTO topups (reference, user_id, amount_in_cents, currency) VALUES ($1, $2, $3, $4) RETURNING "+topupColumns,
		reference, userID, amountInCents, currency)
	return scanTopup(row)
}

// SetTopupCheckout guarda con qué pasarela se abrió el pago y su id allá (vacío si no lo dio).
func (r *WalletRepository) SetTopupCheckout(ctx context.Context, reference, gateway, checkoutID string) error {
	_, err := r.db.ExecContext(ctx,
		"UPDATE topups SET gateway = $1, checkout_id = NULLIF($2, '') WHERE reference = $3",
		gateway, checkoutID, reference)
	return err
}

func (r *WalletRepository) GetTopupByReference(ctx context.Context, reference string) (*models.Topup, error) {
	return scanTopup(r.db.QueryRowContext(ctx, "SELECT "+topupColumns+" FROM topups WHERE reference = $1", reference))
}

// ResolveTopup deja la recarga APPROVED (y acredita el saldo) o REJECTED, en una sola transacción.
// La recarga queda bloqueada (FOR UPDATE): si ya no está pendiente, la devuelve sin tocar nada.
// Así una recarga se acredita una sola vez aunque lleguen varias confirmaciones al mismo tiempo.
func (r *WalletRepository) ResolveTopup(ctx context.Context, reference, transactionID string, approve bool, reason string) (*models.Topup, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	topup, err := scanTopup(tx.QueryRowContext(ctx, "SELECT "+topupColumns+" FROM topups WHERE reference = $1 FOR UPDATE", reference))
	if err != nil {
		return nil, err
	}
	// Una recarga aprobada no se vuelve a tocar. Una rechazada solo cambia si llega otra
	// transacción aprobada de la misma referencia (el usuario reintentó el pago en el checkout).
	retry := topup.Status == models.TopupRejected && approve &&
		(topup.TransactionID == nil || *topup.TransactionID != transactionID)
	if topup.Status != models.TopupPending && !retry {
		return topup, tx.Commit()
	}

	now := time.Now().UTC()
	if approve {
		userID, _ := strconv.Atoi(topup.UserID)
		var walletID int
		var available float64
		err = tx.QueryRowContext(ctx, "SELECT id, balance_available FROM wallets WHERE user_id = $1 FOR UPDATE", userID).Scan(&walletID, &available)
		if err == sql.ErrNoRows {
			return nil, ErrNotFound
		}
		if err != nil {
			return nil, err
		}
		if _, err = tx.ExecContext(ctx, "UPDATE wallets SET balance_available = $1 WHERE id = $2", available+topup.Amount, walletID); err != nil {
			return nil, err
		}
		if _, err = tx.ExecContext(ctx, "INSERT INTO wallet_movements (wallet_id, amount, type) VALUES ($1, $2, 'recarga')", walletID, topup.Amount); err != nil {
			return nil, err
		}
		_, err = tx.ExecContext(ctx,
			"UPDATE topups SET status = 'APPROVED', transaction_id = $1, reason = NULL, resolved_at = $2 WHERE reference = $3",
			transactionID, now, reference)
	} else {
		_, err = tx.ExecContext(ctx,
			"UPDATE topups SET status = 'REJECTED', transaction_id = $1, reason = $2, resolved_at = $3 WHERE reference = $4",
			transactionID, reason, now, reference)
	}
	if err != nil {
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	return r.GetTopupByReference(ctx, reference)
}
