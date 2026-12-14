-- Recargas con cualquier pasarela de pagos (puerto PasarelaPagos): con qué pasarela se abrió el
-- pago y su id allá, para consultarlo después sin depender de lo que traiga el navegador.
ALTER TABLE topups ADD COLUMN IF NOT EXISTS gateway VARCHAR(16);
ALTER TABLE topups ADD COLUMN IF NOT EXISTS checkout_id VARCHAR(64);
