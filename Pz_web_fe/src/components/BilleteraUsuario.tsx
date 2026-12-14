'use client'
import { useState, type FormEvent } from 'react'
import Link from 'next/link'
import { useMutation } from '@apollo/client/react'
import { DEPOSIT, type Billetera, type TipoMovimiento } from '../api/billetera'
import { codigoError } from '../api/errores'
import { RecargaPasarela } from './RecargaPasarela'
import { formatearFecha, formatearPrecio } from '../utils/formato'

const NOMBRE_MOVIMIENTO: Record<TipoMovimiento, string> = {
  DEPOSIT: 'Recarga',
  RESERVE: 'Reserva por puja',
  REFUND: 'Reintegro',
  CHARGE: 'Subasta ganada',
}

// Reservar y cobrar sacan plata; recargar y reintegrar la devuelven.
function esSalida(tipo: TipoMovimiento): boolean {
  return tipo === 'RESERVE' || tipo === 'CHARGE'
}

function signo(tipo: TipoMovimiento): string {
  return esSalida(tipo) ? '−' : '+'
}

export function BilleteraUsuario({ wallet }: { wallet: Billetera }) {
  const [monto, setMonto] = useState('')
  const [promoCode, setPromoCode] = useState('')
  const [errorRecarga, setErrorRecarga] = useState<string | null>(null)
  const [recargado, setRecargado] = useState<number | null>(null)
  // Empieza con lo que trajo el servidor y se reemplaza con la billetera que devuelve cada recarga.
  const [billetera, setBilletera] = useState(wallet)

  const [recargar, { loading: recargando }] = useMutation(DEPOSIT)

  async function enviar(evento: FormEvent<HTMLFormElement>) {
    evento.preventDefault()
    setErrorRecarga(null)
    setRecargado(null)
    const cantidad = Number(monto)
    if (!(cantidad > 0)) {
      setErrorRecarga('El monto debe ser mayor que cero.')
      return
    }
    try {
      const { data } = await recargar({ variables: { amount: cantidad, promoCode: promoCode.trim() } })
      if (data) setBilletera(data.deposit)
      setRecargado(cantidad)
      setMonto('')
      setPromoCode('')
    } catch (e) {
      setErrorRecarga(
        codigoError(e) === 'BAD_USER_INPUT'
          ? 'Monto o código promocional inválidos.'
          : 'No se pudo hacer la recarga. Intenta de nuevo en un momento.',
      )
    }
  }

  const { available, reserved, movements } = billetera

  const auctionIdsCobrados = new Set(
    movements.filter((m) => m.type === 'CHARGE' && m.auction).map((m) => m.auction!.id)
  )
  const movimientosVisibles = movements.filter((m) => {
    if (m.type === 'RESERVE' && m.auction && auctionIdsCobrados.has(m.auction.id)) {
      return false
    }
    return true
  })

  return (
    <section>
      <h1>Mi billetera</h1>

      <div className="saldos">
        <div className="saldo">
          <p className="categoria">Disponible para pujar</p>
          <p className="saldo-valor" aria-label="Saldo disponible">
            {formatearPrecio(available)}
          </p>
        </div>
        <div className="saldo">
          <p className="categoria">Reservado en pujas que vas ganando</p>
          <p className="saldo-valor" aria-label="Saldo reservado">
            {formatearPrecio(reserved)}
          </p>
        </div>
      </div>

      <h2>Recargar</h2>
      <form className="formulario pagina-angosta" onSubmit={enviar}>
        <label htmlFor="monto-recarga">Monto a recargar (COP)</label>
        <input
          id="monto-recarga"
          type="number"
          inputMode="numeric"
          min={1}
          step="any"
          required
          value={monto}
          onChange={(evento) => setMonto(evento.target.value)}
        />
        <label htmlFor="promo-code">Código promocional</label>
        <input
          id="promo-code"
          type="text"
          required
          placeholder="Ej: PROMO2026"
          value={promoCode}
          onChange={(evento) => setPromoCode(evento.target.value)}
        />
        <button type="submit" disabled={recargando}>
          {recargando ? 'Recargando…' : 'Recargar'}
        </button>
        {recargado !== null && (
          <p role="status" className="mensaje-ok">
            Recargaste {formatearPrecio(recargado)}.
          </p>
        )}
        {errorRecarga && (
          <p role="alert" className="mensaje-error">
            {errorRecarga}
          </p>
        )}
      </form>

      <h2>Recargar con tarjeta</h2>
      <RecargaPasarela />

      <h2>Movimientos</h2>
      {movimientosVisibles.length === 0 ? (
        <p>Todavía no tienes movimientos.</p>
      ) : (
        <table className="tabla-movimientos">
          <thead>
            <tr>
              <th scope="col">Fecha</th>
              <th scope="col">Tipo</th>
              <th scope="col">Monto</th>
              <th scope="col">Subasta</th>
            </tr>
          </thead>
          <tbody>
            {movimientosVisibles.map((m) => (
              <tr key={m.id}>
                <td>{formatearFecha(m.createdAt)}</td>
                <td>{NOMBRE_MOVIMIENTO[m.type]}</td>
                <td className={esSalida(m.type) ? 'monto-negativo' : 'monto-positivo'}>
                  {signo(m.type)} {formatearPrecio(m.amount)}
                </td>
                <td>
                  {m.auction ? (
                    <Link href={`/items/${m.auction.item.id}`}>{m.auction.item.name}</Link>
                  ) : (
                    '—'
                  )}
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
    </section>
  )
}
