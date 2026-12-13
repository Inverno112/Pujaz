import type { CurrencyCode, ExchangeRate, ExchangeRateClient } from '../../../modules/exchange/index.js';

// 1 USD = 4.000 COP: números redondos para las pruebas y para USE_MOCKS=true.
export const MOCK_COP_TO_USD = 0.00025;

export class MockExchangeRateClient implements ExchangeRateClient {
  getRate(base: CurrencyCode, quote: CurrencyCode): Promise<ExchangeRate> {
    if (base !== 'COP' || quote !== 'USD') {
      return Promise.reject(new Error(`el mock solo conoce COP → USD, no ${base} → ${quote}`));
    }
    return Promise.resolve({
      base,
      quote,
      rate: MOCK_COP_TO_USD,
      updatedAt: '2026-11-23T00:00:00.000Z',
      source: 'Mock',
    });
  }
}
