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

// ---------- Recargas con tarjeta (pasarela de pagos: Rapyd o Wompi) ----------

// A dónde mandar al usuario para pagar. Las llaves y firmas se quedan en la billetera.
export interface DatosCheckout {
  reference: string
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
      checkoutUrl
    }
  }
`

export const CONFIRM_TOPUP: TypedDocumentNode<
  { confirmTopup: ResultadoRecarga },
  { reference: string; transactionId?: string | null }
> = gql`
  mutation ConfirmTopup($reference: String!, $transactionId: String) {
    confirmTopup(reference: $reference, transactionId: $transactionId) {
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

// Solo se manda al usuario a las páginas de pago oficiales de las pasarelas que usa la billetera.
const CHECKOUTS_PERMITIDOS = ['sandboxcheckout.rapyd.net', 'checkout.rapyd.net', 'checkout.wompi.co']

// Devuelve la URL de pago si es de una pasarela conocida y por https; si no, lanza un error.
export function destinoCheckout(datos: DatosCheckout): string {
  let url: URL
  try {
    url = new URL(datos.checkoutUrl)
  } catch {
    throw new Error('Dirección de checkout inválida.')
  }
  if (url.protocol !== 'https:' || !CHECKOUTS_PERMITIDOS.includes(url.hostname)) {
    throw new Error('Dirección de checkout inesperada.')
  }
  return url.toString()
}
