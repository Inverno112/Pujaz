// Recarga con tarjeta: pide la recarga y manda a la página de pago de la pasarela.
import { fireEvent, screen, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { START_TOPUP, destinoCheckout } from '../api/billetera'
import { ana, renderConSesion } from '../test/render'
import { RecargaPasarela, navegador } from './RecargaPasarela'

const datos = {
  __typename: 'TopupCheckout',
  reference: 'pz-7-1a2b3c4d5e6f7a8b',
  checkoutUrl: 'https://sandboxcheckout.rapyd.net/?token=checkout_5769002d6ec2c73a9bf4798cd032a6df',
}

afterEach(() => vi.restoreAllMocks())

describe('RecargaPasarela', () => {
  it('pide la recarga y abre la página de pago de la pasarela', async () => {
    const ir = vi.spyOn(navegador, 'ir').mockImplementation(() => {})
    renderConSesion(<RecargaPasarela />, {
      ruta: '/billetera',
      conSesion: ana,
      mocks: [{ request: { query: START_TOPUP, variables: { amount: 50000 } }, result: { data: { startTopup: datos } } }],
    })
    fireEvent.change(screen.getByLabelText('Monto a recargar con tarjeta (COP)'), { target: { value: '50000' } })
    fireEvent.click(screen.getByRole('button', { name: 'Pagar con tarjeta' }))

    await waitFor(() => expect(ir).toHaveBeenCalledTimes(1))
    expect(ir).toHaveBeenCalledWith(datos.checkoutUrl)
  })

  it('no pide la recarga si el monto está fuera de los límites', async () => {
    const ir = vi.spyOn(navegador, 'ir').mockImplementation(() => {})
    renderConSesion(<RecargaPasarela />, { ruta: '/billetera', conSesion: ana })
    fireEvent.change(screen.getByLabelText('Monto a recargar con tarjeta (COP)'), { target: { value: '500' } })
    fireEvent.submit(screen.getByRole('form', { name: 'Recargar con tarjeta' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('entre $ 1.500 y $ 20.000.000')
    expect(ir).not.toHaveBeenCalled()
  })

  it('solo manda a las páginas de pago oficiales, por https', () => {
    expect(destinoCheckout({ ...datos, checkoutUrl: 'https://checkout.wompi.co/p/?reference=x' })).toBe(
      'https://checkout.wompi.co/p/?reference=x',
    )
    for (const malo of [
      'https://otro-sitio.com/p/',
      'http://sandboxcheckout.rapyd.net/?token=x',
      'https://sandboxcheckout.rapyd.net.evil.com/',
      'javascript:alert(1)',
      'no es url',
    ]) {
      expect(() => destinoCheckout({ ...datos, checkoutUrl: malo })).toThrow()
    }
  })
})
