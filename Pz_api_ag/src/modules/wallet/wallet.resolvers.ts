import { requireUser, type GatewayContext } from '../../core/context.js';
import type { WalletService } from './wallet.service.js';

export function createWalletResolvers(walletService: WalletService) {
  return {
    Query: {
      wallet: (_parent: unknown, _args: unknown, ctx: GatewayContext) => walletService.getWallet(requireUser(ctx).id),
    },
    Mutation: {
      deposit: (_parent: unknown, args: { amount: number; promoCode?: string }, ctx: GatewayContext) =>
        walletService.deposit(requireUser(ctx).id, args.amount, args.promoCode),
      // El usuario sale del token: nadie puede iniciar ni confirmar recargas de otro.
      startTopup: (_parent: unknown, args: { amount: number }, ctx: GatewayContext) =>
        walletService.startTopup(requireUser(ctx).id, args.amount),
      confirmTopup: (_parent: unknown, args: { reference: string; transactionId?: string | null }, ctx: GatewayContext) =>
        walletService.confirmTopup(requireUser(ctx).id, args.reference, args.transactionId),
    },
  };
}
