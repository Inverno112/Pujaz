import type { TopupCheckout, TopupResult, Wallet, WalletClient } from './wallet.client.js';

export class WalletService {
  constructor(private readonly walletClient: WalletClient) {}

  getWallet(userId: string): Promise<Wallet> {
    return this.walletClient.getWallet(userId);
  }

  // El MS valida que amount sea positivo y el promoCode válido (BAD_USER_INPUT); el Gateway no repite la regla.
  deposit(userId: string, amount: number, promoCode?: string): Promise<Wallet> {
    return this.walletClient.deposit(userId, amount, promoCode);
  }

  // Recargas con la pasarela de pagos: el MS valida el monto, consulta a la pasarela y acredita una sola vez.
  startTopup(userId: string, amount: number): Promise<TopupCheckout> {
    return this.walletClient.startTopup(userId, amount);
  }

  confirmTopup(userId: string, reference: string, transactionId?: string | null): Promise<TopupResult> {
    return this.walletClient.confirmTopup(userId, reference, transactionId);
  }
}
