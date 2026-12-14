// Regreso desde la pasarela de pagos: /billetera/recarga?ref=<referencia> (Wompi agrega &id=<transacción>).
// El servidor confirma la recarga con el gateway, que le pregunta a la pasarela por el pago (no se le
// cree al navegador). Confirmar es idempotente: recargar esta página no acredita dos veces.
import type { Metadata } from 'next'
import Link from 'next/link'
import { cookies } from 'next/headers'
import { redirect } from 'next/navigation'
import { Suspense } from 'react'
import { CONFIRM_TOPUP, type ResultadoRecarga } from '@/api/billetera'
import { ErrorGateway, consultarGateway } from '@/lib/gateway'
import { formatearPrecio } from '@/utils/formato'

export const metadata: Metadata = { title: 'Resultado de la recarga · Pujaz' }

type Busqueda = PageProps<'/billetera/recarga'>['searchParams']

async function Resultado({ searchParams }: { searchParams: Busqueda }) {
  const { ref, id } = await searchParams
  const referencia = typeof ref === 'string' ? ref.trim() : ''
  const transaccion = typeof id === 'string' && id.trim() ? id.trim() : null
  const token = (await cookies()).get('pujaz_token')?.value
  if (!token) redirect('/login?desde=%2Fbilletera')

  if (!referencia) {
    return <Aviso tipo="error" titulo="No llegó el pago">La pasarela no devolvió la referencia de la recarga.</Aviso>
  }

  let resultado: ResultadoRecarga | null = null
  let codigo: string | null = null
  try {
    resultado = (await consultarGateway(CONFIRM_TOPUP, { reference: referencia, transactionId: transaccion }, token)).confirmTopup
  } catch (e) {
    codigo = e instanceof ErrorGateway ? e.codigo : null
  }
  if (codigo === 'UNAUTHENTICATED') redirect('/login?desde=%2Fbilletera')

  if (!resultado) {
    return codigo === 'NOT_FOUND' || codigo === 'BAD_USER_INPUT' ? (
      <Aviso tipo="error" titulo="Recarga no encontrada">
        Ese pago no corresponde a una recarga de tu cuenta. Tu saldo no cambió.
      </Aviso>
    ) : (
      <Aviso tipo="error" titulo="No pudimos confirmar el pago">
        La pasarela no respondió. Tu saldo no cambió todavía; recarga esta página en un momento.
      </Aviso>
    )
  }

  const { topup, wallet } = resultado
  if (topup.status === 'APPROVED') {
    return (
      <Aviso tipo="ok" titulo="Recarga aprobada">
        Se acreditaron {formatearPrecio(topup.amount)}. Saldo disponible: {formatearPrecio(wallet.available)}.
      </Aviso>
    )
  }
  if (topup.status === 'REJECTED') {
    return (
      <Aviso tipo="error" titulo="Pago rechazado">
        Tu saldo no cambió. {topup.reason}
      </Aviso>
    )
  }
  return (
    <Aviso tipo="error" titulo="Pago en proceso">
      La pasarela todavía está procesando el pago de {formatearPrecio(topup.amount)}. Recarga esta página en un momento.
    </Aviso>
  )
}

function Aviso({ tipo, titulo, children }: { tipo: 'ok' | 'error'; titulo: string; children: React.ReactNode }) {
  return (
    <div className={`aviso aviso--${tipo}`} role={tipo === 'ok' ? 'status' : 'alert'}>
      <h2>{titulo}</h2>
      <p>{children}</p>
    </div>
  )
}

export default function RecargaPage({ searchParams }: PageProps<'/billetera/recarga'>) {
  return (
    <section className="pagina-angosta">
      <h1>Recarga con tarjeta</h1>
      <Suspense fallback={<p className="nota">Confirmando el pago con la pasarela…</p>}>
        <Resultado searchParams={searchParams} />
      </Suspense>
      <p>
        <Link href="/billetera">Volver a mi billetera</Link>
      </p>
    </section>
  )
}
