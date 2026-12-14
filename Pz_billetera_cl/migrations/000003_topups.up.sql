-- Recargas con la pasarela de pagos Wompi (escenario de interoperabilidad).
-- Una fila por intento de recarga. La referencia es la que viaja a Wompi y vuelve en la transacción.
CREATE TABLE IF NOT EXISTS topups (
    id SERIAL PRIMARY KEY,
    reference VARCHAR(64) NOT NULL UNIQUE,
    user_id INT NOT NULL,
    amount_in_cents BIGINT NOT NULL CHECK (amount_in_cents > 0),
    currency VARCHAR(3) NOT NULL DEFAULT 'COP',
    status VARCHAR(10) NOT NULL DEFAULT 'PENDING' CHECK (status IN ('PENDING', 'APPROVED', 'REJECTED')),
    -- Transacción de Wompi que resolvió la recarga. UNIQUE: una transacción acredita a lo sumo una recarga.
    transaction_id VARCHAR(64) UNIQUE,
    reason TEXT,
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    resolved_at TIMESTAMP
);

CREATE INDEX IF NOT EXISTS topups_user_id_idx ON topups (user_id);
