import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { HttpWalletClient } from '../../src/infrastructure/clients/http/wallet.http.js';
import { HttpClient } from '../../src/infrastructure/http/http-client.js';

// Respuestas de Pz_billetera_cl (rest.md §2, recargas con Wompi).
const CHECKOUT = {
  reference: 'pz-7-1a2b3c4d5e6f7a8b',
  amountInCents: 5000000,
  currency: 'COP',
  publicKey: 'pub_test_x',
  signature: 'a'.repeat(64),
  checkoutUrl: 'https://checkout.wompi.co/p/',
};
const WALLET = { userId: '7', available: 550000, reserved: 0, movements: [] };
const TOPUP = {
  reference: CHECKOUT.reference,
  userId: '7',
  amount: 50000,
  currency: 'COP',
  status: 'APPROVED',
  transactionId: '11004-1718123303-80111',
  reason: null,
  createdAt: '2026-12-13T20:00:00Z',
  resolvedAt: '2026-12-13T20:01:00Z',
};

let fetchFn: ReturnType<typeof vi.fn<typeof fetch>>;
const client = () => new HttpWalletClient(new HttpClient('MS billetera', 'http://ms', { fetchFn }));
const willRespond = (status: number, body: unknown) =>
  fetchFn.mockResolvedValueOnce(new Response(JSON.stringify(body), { status }));

beforeEach(() => {
  fetchFn = vi.fn<typeof fetch>();
  vi.spyOn(console, 'error').mockImplementation(() => {});
});
afterEach(() => vi.restoreAllMocks());

describe('HttpWalletClient · recargas con Wompi', () => {
  it('startTopup envía el monto y devuelve los datos del checkout', async () => {
    willRespond(201, CHECKOUT);
    await expect(client().startTopup('7', 50000)).resolves.toEqual(CHECKOUT);
    expect(String(fetchFn.mock.calls[0]![0])).toBe('http://ms/users/7/wallet/topups');
    expect(fetchFn.mock.calls[0]![1]).toMatchObject({ method: 'POST', body: '{"amount":50000}' });
  });

  it('confirmTopup envía el id de la transacción y valida la recarga y la billetera', async () => {
    willRespond(200, { topup: TOPUP, wallet: WALLET });
    await expect(client().confirmTopup('7', TOPUP.transactionId)).resolves.toEqual({ topup: TOPUP, wallet: WALLET });
    expect(String(fetchFn.mock.calls[0]![0])).toBe('http://ms/users/7/wallet/topups/confirm');
    expect(fetchFn.mock.calls[0]![1]).toMatchObject({ body: JSON.stringify({ transactionId: TOPUP.transactionId }) });
  });

  it('un estado de recarga desconocido no cumple el contrato: INTERNAL', async () => {
    willRespond(200, { topup: { ...TOPUP, status: 'PAGADA' }, wallet: WALLET });
    await expect(client().confirmTopup('7', 'x')).rejects.toMatchObject({ code: 'INTERNAL' });
  });

  it('los errores del MS conservan su código', async () => {
    willRespond(404, { code: 'NOT_FOUND', message: 'Recarga no encontrada' });
    await expect(client().confirmTopup('7', 'x')).rejects.toMatchObject({ code: 'NOT_FOUND' });
    willRespond(503, { code: 'INTERNAL', message: 'La pasarela de pagos no está configurada' });
    await expect(client().startTopup('7', 50000)).rejects.toMatchObject({ code: 'INTERNAL' });
  });
});
