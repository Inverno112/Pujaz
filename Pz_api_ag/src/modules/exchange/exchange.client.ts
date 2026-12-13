// Puerto hacia un proveedor externo de tasas de cambio.
// Está escrito en los términos de Pujaz: el resto del Gateway no conoce el formato del proveedor.
// Cambiar de proveedor es escribir otro adaptador que cumpla esta interfaz (Anti-Corruption Layer).

export type CurrencyCode = 'COP' | 'USD';

export interface ExchangeRate {
  base: CurrencyCode;
  quote: CurrencyCode;
  // Cuántas unidades de `quote` vale 1 unidad de `base`. Ejemplo: 1 COP = 0.000285 USD.
  rate: number;
  // Cuándo publicó el proveedor esta tasa (ISO 8601).
  updatedAt: string;
  // Nombre del proveedor, para mostrar la atribución.
  source: string;
}

export interface ExchangeRateClient {
  /** Tasa vigente de base a quote. Lanza un error si el proveedor no responde o su respuesta no sirve. */
  getRate(base: CurrencyCode, quote: CurrencyCode): Promise<ExchangeRate>;
}
