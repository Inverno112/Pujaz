import { afterEach, describe, expect, it, vi } from 'vitest';
import { HttpExchangeRateClient, parseLatestRates } from '../../src/infrastructure/clients/http/exchange.http.js';
import { HttpClient } from '../../src/infrastructure/http/http-client.js';
import { ExchangeService, type ExchangeRate, type ExchangeRateClient } from '../../src/modules/exchange/index.js';

// Recorte de una respuesta real de https://open.er-api.com/v6/latest/COP (13 de diciembre de 2026).
const PROVIDER_RESPONSE = {
  result: 'success',
  provider: 'https://www.exchangerate-api.com',
  documentation: 'https://www.exchangerate-api.com/docs/free',
  terms_of_use: 'https://www.exchangerate-api.com/terms',
  time_last_update_unix: 1797120152,
  time_last_update_utc: 'Sun, 13 Dec 2026 00:02:32 +0000',
  time_next_update_unix: 1797208382,
  base_code: 'COP',
  rates: { COP: 1, EUR: 0.000264, USD: 0.000285 },
};

function fakeFetch(status: number, body: unknown) {
  return vi.fn(async (_url: string | URL | Request, _init?: RequestInit) =>
    new Response(typeof body === 'string' ? body : JSON.stringify(body), {
      status,
      headers: { 'content-type': 'application/json' },
    }),
  );
}

function adapterWith(fetchFn: ReturnType<typeof fakeFetch>) {
  const http = new HttpClient('Tasas de cambio', 'https://open.er-api.com/', { fetchFn: fetchFn as typeof fetch });
  return new HttpExchangeRateClient(http);
}

afterEach(() => vi.restoreAllMocks());

describe('adaptador de ExchangeRate-API (traducción al modelo de Pujaz)', () => {
  it('pide la tasa a /v6/latest/{base} y la traduce a ExchangeRate', async () => {
    const fetchFn = fakeFetch(200, PROVIDER_RESPONSE);
    const rate = await adapterWith(fetchFn).getRate('COP', 'USD');

    expect(fetchFn.mock.calls[0]![0]).toBe('https://open.er-api.com/v6/latest/COP');
    expect(rate).toEqual({
      base: 'COP',
      quote: 'USD',
      rate: 0.000285,
      updatedAt: '2026-12-13T00:02:32.000Z',
      source: 'ExchangeRate-API',
    });
  });

  it('no deja pasar los campos propios del proveedor', () => {
    const rate = parseLatestRates(PROVIDER_RESPONSE, 'COP', 'USD');
    expect(Object.keys(rate).sort()).toEqual(['base', 'quote', 'rate', 'source', 'updatedAt']);
  });

  it.each([
    ['no es un objeto', [1, 2, 3]],
    ['result de error', { ...PROVIDER_RESPONSE, result: 'error', 'error-type': 'unsupported-code' }],
    ['otra moneda base', { ...PROVIDER_RESPONSE, base_code: 'EUR' }],
    ['sin rates', { ...PROVIDER_RESPONSE, rates: undefined }],
    ['sin la moneda pedida', { ...PROVIDER_RESPONSE, rates: { COP: 1, EUR: 0.000264 } }],
    ['tasa en texto', { ...PROVIDER_RESPONSE, rates: { USD: '0.000285' } }],
    ['tasa cero', { ...PROVIDER_RESPONSE, rates: { USD: 0 } }],
    ['tasa negativa', { ...PROVIDER_RESPONSE, rates: { USD: -0.0003 } }],
    ['sin fecha', { ...PROVIDER_RESPONSE, time_last_update_unix: undefined }],
  ])('rechaza una respuesta mal formada: %s', (_case, body) => {
    expect(() => parseLatestRates(body, 'COP', 'USD')).toThrow();
  });

  it('un error HTTP del proveedor llega como error, no como una tasa', async () => {
    vi.spyOn(console, 'error').mockImplementation(() => {});
    await expect(adapterWith(fakeFetch(503, 'Service Unavailable')).getRate('COP', 'USD')).rejects.toThrow();
  });
});

const RATE: ExchangeRate = { base: 'COP', quote: 'USD', rate: 0.00025, updatedAt: '2026-11-23T00:00:00.000Z', source: 'Prueba' };

// Proveedor controlable: cada llamada devuelve la siguiente respuesta (una tasa o un error).
function scriptedClient(...answers: Array<ExchangeRate | Error>): ExchangeRateClient & { calls: number } {
  const client = {
    calls: 0,
    getRate: vi.fn(async () => {
      const answer = answers[Math.min(client.calls, answers.length - 1)]!;
      client.calls += 1;
      if (answer instanceof Error) throw answer;
      return answer;
    }),
  };
  return client;
}

describe('ExchangeService (caché y respaldo)', () => {
  it('convierte COP a USD y redondea a centavos', async () => {
    const service = new ExchangeService(scriptedClient(RATE));
    expect(await service.copToUsd(120000)).toBe(30);
    expect(await service.copToUsd(123457)).toBe(30.86);
  });

  it('reutiliza la tasa mientras la caché está vigente', async () => {
    let now = 0;
    const client = scriptedClient(RATE, { ...RATE, rate: 0.0003 });
    const service = new ExchangeService(client, { cacheMs: 1000, now: () => now });

    await service.copToUsd(1000);
    now = 999;
    expect(await service.copToUsd(100000)).toBe(25);
    expect(client.calls).toBe(1);

    now = 1000;
    expect(await service.copToUsd(100000)).toBe(30);
    expect(client.calls).toBe(2);
  });

  it('muchas consultas a la vez hacen una sola llamada al proveedor', async () => {
    const client = scriptedClient(RATE);
    const service = new ExchangeService(client);
    const prices = await Promise.all([1, 2, 3, 4, 5].map((n) => service.copToUsd(n * 4000)));
    expect(prices).toEqual([1, 2, 3, 4, 5]);
    expect(client.calls).toBe(1);
  });

  it('si el proveedor falla, usa la última tasa conocida', async () => {
    vi.spyOn(console, 'warn').mockImplementation(() => {});
    let now = 0;
    const client = scriptedClient(RATE, new Error('sin conexión'));
    const service = new ExchangeService(client, { cacheMs: 1000, now: () => now });

    await service.getCopToUsd();
    now = 5000;
    expect(await service.getCopToUsd()).toEqual(RATE);
    expect(client.calls).toBe(2);
  });

  it('si el proveedor nunca respondió, el precio en dólares es null y no hay error', async () => {
    vi.spyOn(console, 'warn').mockImplementation(() => {});
    const service = new ExchangeService(scriptedClient(new Error('sin conexión')));
    expect(await service.getCopToUsd()).toBeNull();
    expect(await service.copToUsd(120000)).toBeNull();
  });

  it('después de un fallo espera antes de volver a llamar al proveedor', async () => {
    vi.spyOn(console, 'warn').mockImplementation(() => {});
    let now = 0;
    const client = scriptedClient(new Error('sin conexión'), RATE);
    const service = new ExchangeService(client, { retryMs: 60000, now: () => now });

    await service.getCopToUsd();
    now = 59999;
    expect(await service.getCopToUsd()).toBeNull();
    expect(client.calls).toBe(1);

    now = 60000;
    expect(await service.getCopToUsd()).toEqual(RATE);
    expect(client.calls).toBe(2);
  });
});
