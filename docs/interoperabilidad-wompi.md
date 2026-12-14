# Escenario de interoperabilidad: recarga de la billetera con Wompi

Un postor recarga su billetera con dinero real, a través de la pasarela de pagos externa Wompi, para poder pujar. Se usa el ambiente **sandbox** de Wompi, que no mueve dinero real.

## Cómo funciona

```
Navegador ── startTopup(amount) ──▶ Pz_api_ag ──▶ Pz_billetera_cl: crea la recarga PENDING y la firma
Navegador ── Web Checkout ────────▶ checkout.wompi.co (el usuario paga)
Wompi ───── redirige ─────────────▶ /billetera/recarga?id=<transacción>
Pz_web_fe (servidor) ── confirmTopup(id) ──▶ Pz_api_ag ──▶ Pz_billetera_cl ── GET /v1/transactions/{id} ──▶ Wompi
                                                           └─ acredita solo si APPROVED, la referencia es suya,
                                                              el monto y la moneda coinciden y no estaba acreditada
```

| Pieza | Dónde | Qué hace |
|---|---|---|
| Adaptador (Anti-Corruption Layer) | `Pz_billetera_cl/src/integrations/wompi/` | Único código que conoce el API de Wompi. Calcula la firma de integridad y traduce la transacción de Wompi a un `Transaction` propio. |
| Reglas de la recarga | `Pz_billetera_cl/src/services/topup_service.go` | Decide si acredita, rechaza o espera. Es idempotente. |
| Persistencia | `Pz_billetera_cl/src/repositories/topup_repository.go`, migración `000003_topups` | Tabla `topups`. Acreditar y marcar la recarga pasan en una sola transacción de la base, con la recarga bloqueada: dos confirmaciones al mismo tiempo acreditan una sola vez. |
| Contrato | `docs/contrato/rest.md` §2 y `schema.graphql` (v3.1) | `startTopup` y `confirmTopup`. |
| Gateway | `Pz_api_ag/src/modules/wallet/` | Expone las dos mutaciones con el usuario del JWT. |
| Balanceador | `Pz_balanceador_lb/src/billetera/interfaz/funciones.go` | Iniciar recarga **sin** reintento; confirmar **con** reintento (es idempotente). |
| Web | `Pz_web_fe/src/components/RecargaWompi.tsx`, `src/app/billetera/recarga/` | Botón «Pagar con Wompi» en Mi billetera y página de regreso que muestra el resultado. |

**Por qué se consulta a Wompi y no se usa el webhook:** el webhook `transaction.updated` necesita una URL pública, y en local no la hay. El id que trae el navegador solo sirve para preguntarle a Wompi; la billetera no le cree al navegador. En GCP se puede agregar el webhook, verificando su firma con el secreto de eventos.

**Seguridad:** el secreto de integridad y la llave privada solo los tiene la billetera. El navegador recibe la llave pública y la firma ya calculada. La billetera es el único servicio con salida a internet (red `salida-wompi` en Compose).

## Qué pasa en cada caso

| Caso | Resultado |
|---|---|
| Pago aprobado | La recarga queda `APPROVED`, el saldo sube una vez y aparece un movimiento `DEPOSIT`. Volver a confirmar no cambia nada. |
| Pago declinado, anulado o con error | La recarga queda `REJECTED` con el motivo; el saldo no cambia. Si el usuario reintenta en el checkout y el nuevo pago sale aprobado, se acredita. |
| Monto o moneda alterados | `REJECTED`: «el monto o la moneda fueron alterados». El saldo no cambia. |
| Transacción de otro usuario o desconocida | `NOT_FOUND`. No se revela si la recarga existe. |
| Wompi no responde | Error `INTERNAL`; la recarga sigue `PENDING` y se puede confirmar después. |
| Faltan las llaves | Las recargas responden «pasarela no configurada»; el resto de la billetera funciona igual. |

## Cómo ponerlo a funcionar

1. Crear una cuenta de comercio en <https://comercios.wompi.co> y, en **Desarrolladores**, copiar las llaves del **sandbox**.
2. Ponerlas en `.env` (nunca en el repositorio):
   ```env
   WOMPI_PUBLIC_KEY=pub_test_...
   WOMPI_PRIVATE_KEY=prv_test_...
   WOMPI_INTEGRITY_SECRET=test_integrity_...
   ```
   En el clúster local, `infra/local.sh arriba` las copia al Secret `pujaz-secretos`. Si el clúster ya estaba arriba: `infra/local.sh imagenes` después de actualizar el Secret.
3. Levantar el sistema (`docker compose up --build`). La billetera crea la tabla `topups` al arrancar si no existe, así que sirve también con una base que ya tenía datos.

## Cómo demostrarlo

**En la web:** entrar como `ana@correo.com` / `12345678`, ir a **Mi billetera**, escribir un monto en «Recargar con tarjeta» y pulsar **Pagar con Wompi**. En el checkout, pagar con la tarjeta `4242 4242 4242 4242` (aprobada) o `4111 1111 1111 1111` (declinada), cualquier fecha futura y CVC de 3 dígitos. Wompi devuelve a `/billetera/recarga`, que muestra el resultado y el saldo.

**Sin navegador:** el script paga con los números Nequi de prueba del sandbox y verifica el saldo:

```bash
WOMPI_PUBLIC_KEY=pub_test_... python3 infra/pruebas/recarga_wompi.py aprobada
WOMPI_PUBLIC_KEY=pub_test_... python3 infra/pruebas/recarga_wompi.py declinada
```

## Cómo se mide

- El 100 % de los pagos aprobados suma el saldo exactamente una vez, aunque se confirmen varias veces o al mismo tiempo (prueba con 8 confirmaciones simultáneas).
- El 100 % de los pagos rechazados, alterados o ajenos deja el saldo igual y devuelve el motivo.
- 0 secretos de Wompi llegan al navegador.

Pruebas automáticas: `Pz_billetera_cl/src/integrations/wompi/wompi_test.go` (firma con el ejemplo de la documentación de Wompi y traducción de respuestas), `src/services/topup_service_test.go` (reglas), `src/controllers/topup_test.go` (endpoints con PostgreSQL y un Wompi simulado), `Pz_api_ag/test/integration/topups.test.ts` y `Pz_web_fe/src/components/RecargaWompi.test.tsx`.
