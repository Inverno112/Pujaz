// Operaciones GraphQL de la billetera (contrato: wallet, deposit). Requieren sesión.
import { gql, type TypedDocumentNode } from '@apollo/client'

export type TipoMovimiento = 'DEPOSIT' | 'RESERVE' | 'REFUND' | 'CHARGE'

export interface Movimiento {
  id: string
  type: TipoMovimiento
  amount: number
  createdAt: string
  auction: { id: string; item: { id: string; name: string } } | null
}

export interface Billetera {
  userId: string
  available: number
  reserved: number
  movements: Movimiento[]
}

export const WALLET: TypedDocumentNode<{ wallet: Billetera }, Record<string, never>> = gql`
  query Wallet {
    wallet {
      userId
      available
      reserved
      movements {
        id
        type
        amount
        createdAt
        auction {
          id
          item {
            id
            name
          }
        }
      }
    }
  }
`

export const DEPOSIT: TypedDocumentNode<{ deposit: Billetera }, { amount: number; promoCode: string }> = gql`
  mutation Deposit($amount: Float!, $promoCode: String!) {
    deposit(amount: $amount, promoCode: $promoCode) {
      userId
      available
      reserved
      movements {
        id
        type
        amount
        createdAt
        auction {
          id
          item {
            id
            name
          }
        }
      }
    }
  }
`

// ---------- Recargas con tarjeta (pasarela de pagos Wompi) ----------

export interface DatosCheckout {
  reference: string
  amountInCents: number
  currency: string
  publicKey: string
  signature: string
  checkoutUrl: string
}

export type EstadoRecarga = 'PENDING' | 'APPROVED' | 'REJECTED'

export interface ResultadoRecarga {
  topup: { reference: string; amount: number; status: EstadoRecarga; reason: string | null }
  wallet: { available: number }
}

export const START_TOPUP: TypedDocumentNode<{ startTopup: DatosCheckout }, { amount: number }> = gql`
  mutation StartTopup($amount: Float!) {
    startTopup(amount: $amount) {
      reference
      amountInCents
      currency
      publicKey
      signature
      checkoutUrl
    }
  }
`

export const CONFIRM_TOPUP: TypedDocumentNode<{ confirmTopup: ResultadoRecarga }, { transactionId: string }> = gql`
  mutation ConfirmTopup($transactionId: String!) {
    confirmTopup(transactionId: $transactionId) {
      topup {
        reference
        amount
        status
        reason
      }
      wallet {
        available
      }
    }
  }
`

// Solo se envía al checkout oficial de Wompi.
const CHECKOUT_WOMPI = 'https://checkout.wompi.co/'

// URL del Web Checkout de Wompi (formulario GET con los parámetros firmados por la billetera).
// Wompi vuelve a `redirectUrl` con ?id=<transacción>.
export function urlCheckout(datos: DatosCheckout, redirectUrl: string): string {
  if (!datos.checkoutUrl.startsWith(CHECKOUT_WOMPI)) {
    throw new Error('Dirección de checkout inesperada.')
  }
  const parametros = new URLSearchParams({
    'public-key': datos.publicKey,
    currency: datos.currency,
    'amount-in-cents': String(datos.amountInCents),
    reference: datos.reference,
    'signature:integrity': datos.signature,
    'redirect-url': redirectUrl,
  })
  return `${datos.checkoutUrl}?${parametros.toString()}`
}
