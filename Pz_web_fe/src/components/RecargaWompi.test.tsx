// Recarga con tarjeta: pide la recarga firmada y manda al Web Checkout de Wompi.
import { fireEvent, screen, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { START_TOPUP, urlCheckout } from '../api/billetera'
import { ana, renderConSesion } from '../test/render'
import { RecargaWompi, navegador } from './RecargaWompi'

const datos = {
  __typename: 'TopupCheckout',
  reference: 'pz-7-1a2b3c4d5e6f7a8b',
  amountInCents: 5000000,
  currency: 'COP',
  publicKey: 'pub_test_x',
  signature: 'f'.repeat(64),
  checkoutUrl: 'https://checkout.wompi.co/p/',
}

afterEach(() => vi.restoreAllMocks())

describe('RecargaWompi', () => {
  it('pide la recarga y abre el checkout de Wompi con los datos firmados', async () => {
    const ir = vi.spyOn(navegador, 'ir').mockImplementation(() => {})
    renderConSesion(<RecargaWompi />, {
      ruta: '/billetera',
      conSesion: ana,
      mocks: [{ request: { query: START_TOPUP, variables: { amount: 50000 } }, result: { data: { startTopup: datos } } }],
    })
    fireEvent.change(screen.getByLabelText('Monto a recargar con tarjeta (COP)'), { target: { value: '50000' } })
    fireEvent.click(screen.getByRole('button', { name: 'Pagar con Wompi' }))

    await waitFor(() => expect(ir).toHaveBeenCalledTimes(1))
    const url = new URL(ir.mock.calls[0]![0])
    expect(url.origin + url.pathname).toBe('https://checkout.wompi.co/p/')
    expect(url.searchParams.get('public-key')).toBe('pub_test_x')
    expect(url.searchParams.get('amount-in-cents')).toBe('5000000')
    expect(url.searchParams.get('reference')).toBe(datos.reference)
    expect(url.searchParams.get('signature:integrity')).toBe(datos.signature)
    expect(url.searchParams.get('redirect-url')).toBe(`${window.location.origin}/billetera/recarga`)
  })

  it('no pide la recarga si el monto está fuera de los límites', async () => {
    const ir = vi.spyOn(navegador, 'ir').mockImplementation(() => {})
    renderConSesion(<RecargaWompi />, { ruta: '/billetera', conSesion: ana })
    fireEvent.change(screen.getByLabelText('Monto a recargar con tarjeta (COP)'), { target: { value: '500' } })
    fireEvent.submit(screen.getByRole('form', { name: 'Recargar con tarjeta' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('entre $ 1.500 y $ 20.000.000')
    expect(ir).not.toHaveBeenCalled()
  })

  it('solo arma URLs del checkout oficial de Wompi', () => {
    expect(() => urlCheckout({ ...datos, checkoutUrl: 'https://otro-sitio.com/p/' }, 'https://localhost:8080/billetera/recarga')).toThrow()
  })
})
