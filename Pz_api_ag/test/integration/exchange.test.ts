import { createServer, type Server } from 'node:http';
import type { AddressInfo } from 'node:net';
import { createClient } from 'graphql-ws';
import { afterEach, describe, expect, it, vi } from 'vitest';
import WebSocket from 'ws';
import { buildGateway, createMockClients, type Clients } from '../../src/app.js';
import { loadConfig } from '../../src/config.js';
import { MOCK_ITEM_IDS } from '../../src/infrastructure/clients/mock/item.mock.js';
import { attachWebSocket } from '../../src/server.js';

const config = loadConfig({ JWT_SECRET: 'x'.repeat(32), USE_MOCKS: 'true' });

// Mock de tasas: 1 USD = 4.000 COP. El reloj (subasta 12) va en 120.000 COP = US$ 30.
const OPEN_AUCTION = '12';
const ANA = '7';

const cleanup: Array<() => Promise<void> | void> = [];
afterEach(async () => {
  vi.restoreAllMocks();
  while (cleanup.length > 0) await cleanup.pop()!();
});

function setup(clients: Clients = createMockClients()) {
  const { yoga, tokenService } = buildGateway(config, clients);
  async function graphql(query: string, variables?: Record<string, unknown>, token?: string) {
    const headers: Record<string, string> = { 'content-type': 'application/json' };
    if (token) headers.authorization = `Bearer ${token}`;
    const response = await yoga.fetch('http://localhost/graphql', {
      method: 'POST',
      headers,
      body: JSON.stringify({ query, variables }),
    });
    return response.json() as Promise<any>;
  }
  return { graphql, yoga, tokenService };
}

describe('adaptador de tasas de cambio en el contrato GraphQL', () => {
  it('auction trae el precio actual también en dólares', async () => {
    const { graphql } = setup();
    const { data, errors } = await graphql(
      'query ($itemId: ID!) { auction(itemId: $itemId) { currentPrice currentPriceUsd } }',
      { itemId: MOCK_ITEM_IDS.watch },
    );
    expect(errors).toBeUndefined();
    expect(data.auction).toEqual({ currentPrice: 120000, currentPriceUsd: 30 });
  });

  it('el listado trae el precio en dólares de cada subasta', async () => {
    const { graphql } = setup();
    const { data, errors } = await graphql('{ items { auction { currentPrice currentPriceUsd } } }');
    expect(errors).toBeUndefined();
    for (const { auction } of data.items.filter((item: any) => item.auction !== null)) {
      expect(auction.currentPriceUsd).toBe(Math.round(auction.currentPrice * 0.00025 * 100) / 100);
    }
  });

  it('exchangeRate expone la tasa en el lenguaje de Pujaz, sin pedir JWT', async () => {
    const { graphql } = setup();
    const { data, errors } = await graphql('{ exchangeRate { base quote rate updatedAt source } }');
    expect(errors).toBeUndefined();
    expect(data.exchangeRate).toEqual({
      base: 'COP',
      quote: 'USD',
      rate: 0.00025,
      updatedAt: '2026-11-23T00:00:00.000Z',
      source: 'Mock',
    });
  });

  it('si el proveedor está caído, la subasta responde igual y el precio en dólares queda en null', async () => {
    vi.spyOn(console, 'warn').mockImplementation(() => {});
    const clients = createMockClients();
    clients.exchangeRateClient = { getRate: () => Promise.reject(new Error('ENOTFOUND open.er-api.com')) };
    const { graphql } = setup(clients);

    const { data, errors } = await graphql(
      'query ($itemId: ID!) { auction(itemId: $itemId) { currentPrice currentPriceUsd } exchangeRate { rate } }',
      { itemId: MOCK_ITEM_IDS.watch },
    );
    expect(errors).toBeUndefined();
    expect(data).toEqual({ auction: { currentPrice: 120000, currentPriceUsd: null }, exchangeRate: null });
  });

  it('el precio en vivo (auctionUpdated) trae el nuevo precio en dólares', async () => {
    const { yoga, tokenService, graphql } = setup();
    const server: Server = createServer(yoga);
    const wsServer = attachWebSocket(server, yoga);
    await new Promise<void>((resolve) => server.listen(0, '127.0.0.1', resolve));
    cleanup.push(
      () =>
        new Promise<void>((resolve) => {
          wsServer.close();
          server.closeAllConnections();
          server.close(() => resolve());
        }),
    );
    const { port } = server.address() as AddressInfo;

    const client = createClient({ url: `ws://127.0.0.1:${port}/graphql`, webSocketImpl: WebSocket, lazy: false });
    cleanup.push(() => client.dispose());
    await new Promise<void>((resolve) => client.on('connected', () => resolve()));
    const events: any[] = [];
    client.subscribe(
      { query: 'subscription ($id: ID!) { auctionUpdated(auctionId: $id) { currentPrice currentPriceUsd } }', variables: { id: OPEN_AUCTION } },
      { next: (value) => events.push(value), error: () => {}, complete: () => {} },
    );
    await new Promise((resolve) => setTimeout(resolve, 100));

    // Ana ya va ganando: sube su propia puja de 120.000 a 200.000 COP (US$ 50).
    const token = await tokenService.sign(ANA, 'comprador');
    await graphql('mutation { deposit(amount: 500000, promoCode: "PROMO2026") { available } }', undefined, token);
    const bid = await graphql(
      'mutation ($id: ID!) { placeBid(auctionId: $id, amount: 200000) { amount } }',
      { id: OPEN_AUCTION },
      token,
    );
    expect(bid.errors).toBeUndefined();

    await vi.waitFor(() => expect(events.length).toBeGreaterThan(0));
    expect(events.at(-1).data.auctionUpdated).toEqual({ currentPrice: 200000, currentPriceUsd: 50 });
  });
});
