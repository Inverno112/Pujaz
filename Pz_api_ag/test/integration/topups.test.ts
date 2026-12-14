import { describe, expect, it } from 'vitest';
import { buildGateway, createMockClients } from '../../src/app.js';
import { loadConfig } from '../../src/config.js';
import { MOCK_TOPUP_APPROVED, MOCK_TOPUP_DECLINED } from '../../src/infrastructure/clients/mock/wallet.mock.js';

const config = loadConfig({ JWT_SECRET: 'x'.repeat(32), USE_MOCKS: 'true' });
const ANA = '7';
const LUIS = '9';

function setup() {
  const { yoga, tokenService } = buildGateway(config, createMockClients());
  async function graphql(query: string, variables?: Record<string, unknown>, token?: string) {
    const headers: Record<string, string> = { 'content-type': 'application/json' };
    if (token) headers.authorization = `Bearer ${token}`;
    const response = await yoga.fetch('http://localhost/graphql', { method: 'POST', headers, body: JSON.stringify({ query, variables }) });
    return response.json() as Promise<any>;
  }
  return { graphql, tokenFor: (userId: string) => tokenService.sign(userId, 'comprador') };
}

const START = `mutation ($amount: Float!) {
  startTopup(amount: $amount) { reference amountInCents currency publicKey signature checkoutUrl }
}`;
const CONFIRM = `mutation ($tx: String!) {
  confirmTopup(transactionId: $tx) { topup { reference amount status reason transactionId } wallet { available } }
}`;

describe('recargas con Wompi (contrato GraphQL)', () => {
  it('startTopup y confirmTopup piden sesión', async () => {
    const { graphql } = setup();
    expect((await graphql(START, { amount: 50000 })).errors[0].extensions.code).toBe('UNAUTHENTICATED');
    expect((await graphql(CONFIRM, { tx: 'x' })).errors[0].extensions.code).toBe('UNAUTHENTICATED');
  });

  it('un pago aprobado suma el saldo una sola vez aunque se confirme dos veces', async () => {
    const { graphql, tokenFor } = setup();
    const token = await tokenFor(ANA);
    const { data } = await graphql(START, { amount: 50000 }, token);
    expect(data.startTopup).toMatchObject({ amountInCents: 5000000, currency: 'COP' });

    const tx = MOCK_TOPUP_APPROVED + data.startTopup.reference;
    const first = await graphql(CONFIRM, { tx }, token);
    const second = await graphql(CONFIRM, { tx }, token);
    expect(first.data.confirmTopup.topup).toMatchObject({ status: 'APPROVED', amount: 50000, reason: null });
    expect(second.data.confirmTopup.wallet.available).toBe(380000 + 50000);
  });

  it('un pago rechazado no cambia el saldo y dice por qué', async () => {
    const { graphql, tokenFor } = setup();
    const token = await tokenFor(ANA);
    const { data } = await graphql(START, { amount: 50000 }, token);
    const result = await graphql(CONFIRM, { tx: MOCK_TOPUP_DECLINED + data.startTopup.reference }, token);
    expect(result.errors).toBeUndefined();
    expect(result.data.confirmTopup.topup.status).toBe('REJECTED');
    expect(result.data.confirmTopup.topup.reason).toEqual(expect.any(String));
    expect(result.data.confirmTopup.wallet.available).toBe(380000);
  });

  it('nadie confirma la recarga de otro usuario', async () => {
    const { graphql, tokenFor } = setup();
    const { data } = await graphql(START, { amount: 50000 }, await tokenFor(ANA));
    const result = await graphql(CONFIRM, { tx: MOCK_TOPUP_APPROVED + data.startTopup.reference }, await tokenFor(LUIS));
    expect(result.errors[0].extensions.code).toBe('NOT_FOUND');
  });

  it('un monto fuera de los límites es BAD_USER_INPUT', async () => {
    const { graphql, tokenFor } = setup();
    const result = await graphql(START, { amount: 100 }, await tokenFor(ANA));
    expect(result.errors[0].extensions.code).toBe('BAD_USER_INPUT');
  });
});
