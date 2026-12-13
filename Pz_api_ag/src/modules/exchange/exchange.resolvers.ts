import type { Auction } from '../auctions/index.js';
import type { ExchangeService } from './exchange.service.js';

export function createExchangeResolvers(exchangeService: ExchangeService) {
  return {
    Query: {
      // null si el proveedor nunca respondió.
      exchangeRate: () => exchangeService.getCopToUsd(),
    },
    Auction: {
      // También llega en auctionUpdated: el precio en vivo trae su valor en dólares.
      currentPriceUsd: (auction: Auction) => exchangeService.copToUsd(auction.currentPrice),
    },
  };
}
