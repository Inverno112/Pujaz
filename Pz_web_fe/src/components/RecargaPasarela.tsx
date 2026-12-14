'use client'
// Recarga con tarjeta por la pasarela de pagos (Rapyd por defecto, Wompi opcional). Pide a la
// billetera una recarga, que abre el pago en la pasarela, y manda al usuario a esa página; la
// pasarela lo devuelve a /billetera/recarga?ref=<referencia>.
import { useState, type FormEvent } from 'react'
import { useMutation } from '@apollo/client/react'
import { START_TOPUP, destinoCheckout } from '../api/billetera'
import { codigoError } from '../api/errores'

export const MONTO_MINIMO = 1500
export const MONTO_MAXIMO = 20_000_000

// Separado para poder simularlo en las pruebas.
export const navegador = {
  ir: (url: string) => window.location.assign(url),
}

export function RecargaPasarela() {
  const [monto, setMonto] = useState('')
  const [error, setError] = useState<string | null>(null)
  const [iniciar, { loading }] = useMutation(START_TOPUP)

  async function enviar(evento: FormEvent<HTMLFormElement>) {
    evento.preventDefault()
    setError(null)
    const cantidad = Number(monto)
    if (!Number.isInteger(cantidad) || cantidad < MONTO_MINIMO || cantidad > MONTO_MAXIMO) {
      setError('El monto debe ser un valor en pesos, sin centavos, entre $ 1.500 y $ 20.000.000.')
      return
    }
    try {
      const { data } = await iniciar({ variables: { amount: cantidad } })
      if (!data) throw new Error('Sin respuesta')
      navegador.ir(destinoCheckout(data.startTopup))
    } catch (e) {
      setError(
        codigoError(e) === 'BAD_USER_INPUT'
          ? 'El monto no es válido.'
          : 'No se pudo iniciar el pago. Intenta de nuevo en un momento.',
      )
    }
  }

  return (
    <form className="formulario pagina-angosta" onSubmit={enviar} aria-label="Recargar con tarjeta">
      <label htmlFor="monto-pasarela">Monto a recargar con tarjeta (COP)</label>
      <input
        id="monto-pasarela"
        type="number"
        inputMode="numeric"
        min={MONTO_MINIMO}
        max={MONTO_MAXIMO}
        step={1}
        required
        value={monto}
        onChange={(evento) => setMonto(evento.target.value)}
      />
      <button type="submit" disabled={loading}>
        {loading ? 'Abriendo la pasarela…' : 'Pagar con tarjeta'}
      </button>
      <p className="categoria">Pagas en la página segura de la pasarela de pagos y vuelves a Pujaz con el resultado.</p>
      {error && (
        <p role="alert" className="mensaje-error">
          {error}
        </p>
      )}
    </form>
  )
}
