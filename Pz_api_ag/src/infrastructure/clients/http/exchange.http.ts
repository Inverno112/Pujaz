import type { CurrencyCode, ExchangeRate, ExchangeRateClient } from '../../../modules/exchange/index.js';
import type { HttpClient } from '../../http/http-client.js';

export const EXCHANGE_SOURCE = 'ExchangeRate-API';

// La respuesta del proveedor no sirve: no se usa ni se inventa una tasa.
export class ExchangeProviderError extends Error {
  override name = 'ExchangeProviderError';
}

// Adaptador (Anti-Corruption Layer) hacia ExchangeRate-API, endpoint libre sin clave:
//   GET https://open.er-api.com/v6/latest/COP
//   { "result": "success", "base_code": "COP", "time_last_update_unix": 1797120152,
//     "rates": { "COP": 1, "USD": 0.000285, ... } }
// Este es el único archivo que conoce ese formato. Lo traduce a ExchangeRate y descarta el resto.
// Términos del proveedor: https://www.exchangerate-api.com/terms (pide mostrar la atribución).
export class HttpExchangeRateClient implements ExchangeRateClient {
  constructor(private readonly http: HttpClient) {}

  getRate(base: CurrencyCode, quote: CurrencyCode): Promise<ExchangeRate> {
    return this.http.get(`/v6/latest/${encodeURIComponent(base)}`, (body) => parseLatestRates(body, base, quote));
  }
}

export function parseLatestRates(body: unknown, base: CurrencyCode, quote: CurrencyCode): ExchangeRate {
  if (!isObject(body)) throw new ExchangeProviderError('la respuesta no es un objeto');
  if (body.result !== 'success') {
    throw new ExchangeProviderError(`el proveedor respondió result=${JSON.stringify(body.result)}`);
  }
  if (body.base_code !== base) {
    throw new ExchangeProviderError(`base_code=${JSON.stringify(body.base_code)}, se esperaba ${base}`);
  }
  if (!isObject(body.rates)) throw new ExchangeProviderError('falta rates');
  const rate = body.rates[quote];
  if (typeof rate !== 'number' || !Number.isFinite(rate) || rate <= 0) {
    throw new ExchangeProviderError(`rates.${quote} no es un número positivo`);
  }
  const updatedUnix = body.time_last_update_unix;
  if (typeof updatedUnix !== 'number' || !Number.isFinite(updatedUnix)) {
    throw new ExchangeProviderError('time_last_update_unix no es un número');
  }
  return {
    base,
    quote,
    rate,
    updatedAt: new Date(updatedUnix * 1000).toISOString(),
    source: EXCHANGE_SOURCE,
  };
}

function isObject(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null && !Array.isArray(value);
}
