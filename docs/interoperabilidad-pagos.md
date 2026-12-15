# Escenario de interoperabilidad: recarga de la billetera con una pasarela de pagos

Un postor recarga su billetera con una pasarela de pagos externa para poder pujar. La pasarela por defecto es **Rapyd**, y se usa su ambiente **sandbox**, que no mueve dinero real.

## La situación

Laura sigue la subasta de un reloj antiguo. Faltan diez minutos para el cierre, alguien acaba de superar su puja y en su billetera de Pujaz no tiene saldo suficiente para volver a pujar. Hasta el P3, el saldo solo entraba con códigos promocionales: Laura no tenía cómo meter dinero real y perdía la subasta.

Con este escenario, Laura pulsa **Pagar con tarjeta**, Pujaz la lleva a la página de pago de la pasarela, ella paga y vuelve a Pujaz con el saldo ya acreditado, a tiempo para pujar. Para lograrlo, Pujaz tiene que entenderse con un sistema que no controla: la pasarela tiene su propio API, sus propios estados de pago, su propia forma de firmar las peticiones y puede tardar o no responder. Y en el medio hay dinero: el saldo no puede subir dos veces por el mismo pago, ni subir por un pago que no se hizo.

## Escenario de calidad (interoperabilidad)

| Elemento | Descripción |
|---|---|
| **Fuente** | Un postor autenticado que quiere recargar su billetera con dinero real para pujar |
| **Estímulo** | El postor pide una recarga por un monto; Pujaz tiene que abrir un pago en la pasarela externa y, cuando el postor vuelve, saber si ese pago se aprobó para acreditarlo |
| **Artefacto** | `Pz_billetera_cl` y su intercambio con la pasarela de pagos (Rapyd, sandbox) por el API HTTPS firmado de la pasarela |
| **Ambiente** | Operación normal, en el clúster de AWS, con la pasarela respondiendo con normalidad o con demoras, y con usuarios que pueden repetir la confirmación, cerrar la pestaña o alterar los datos de regreso |
| **Respuesta** | Pujaz traduce su pedido al formato de la pasarela, guarda la recarga como pendiente y, al volver el postor, **pregunta a la pasarela** el estado real del pago. Acredita solo si el pago está aprobado, corresponde a esa recarga y el monto y la moneda coinciden. Si no, la rechaza con el motivo. Los estados propios de la pasarela nunca salen del adaptador |
| **Medida de la respuesta** | • El 100 % de los pagos aprobados se acredita **exactamente una vez**, aunque la confirmación llegue varias veces o al mismo tiempo. <br>• El 100 % de los pagos rechazados, vencidos, alterados o ajenos deja el saldo igual y devuelve el motivo. <br>• Ninguna llave de la pasarela llega al navegador. <br>• Una pasarela que no responde no deja la recarga en un estado inválido: queda pendiente y se puede confirmar después. <br>• Cambiar de pasarela es cambiar una variable (`PASARELA`) y un adaptador: las reglas de la recarga, el contrato GraphQL y el front no cambian |

**Táctica:** interoperabilidad → *orquestar* (la billetera dirige el intercambio de principio a fin) y *adaptar interfaces* (el adaptador traduce el API de la pasarela al modelo de Pujaz).
**Patrones:** Puertos y Adaptadores (puerto `PasarelaPagos`) y Anti-Corruption Layer (cada adaptador aísla el modelo de su pasarela).

La billetera habla con la pasarela a través de un **puerto** (arquitectura hexagonal). Cada pasarela es un **adaptador**: hoy hay dos, Rapyd y Wompi, y se elige una con la variable `PASARELA`. Cambiar de pasarela no toca las reglas de la recarga, el contrato ni el front.

## Cómo funciona

```
Navegador ── startTopup(amount) ──▶ Pz_api_ag ──▶ Pz_billetera_cl: crea la recarga PENDING
                                                   └─ IniciarPago ──▶ pasarela: abre la página de pago
Navegador ◀── checkoutUrl ─────────────────────────┘
Navegador ── paga en la página de la pasarela (Rapyd: sandboxcheckout.rapyd.net)
Pasarela ── redirige ─────────────▶ /billetera/recarga?ref=<referencia de Pujaz>
Pz_web_fe (servidor) ── confirmTopup(ref) ──▶ Pz_api_ag ──▶ Pz_billetera_cl
                                                   └─ ConsultarPago ──▶ pasarela: estado real del pago
                                                      acredita solo si está aprobado, el pago es de esa
                                                      recarga, el monto y la moneda coinciden y no estaba acreditada
```

### El puerto y los adaptadores

```go
// Pz_billetera_cl/src/services/pasarela.go
type PasarelaPagos interface {
    Nombre() string
    Habilitada() bool
    IniciarPago(ctx, referencia, montoCentavos, moneda, urlRegreso) (PagoIniciado, error)
    ConsultarPago(ctx, idExterno) (Pago, error)   // estado neutro: pendiente, aprobado o rechazado
}
```

| Adaptador | Iniciar | Consultar | Id para consultar |
|---|---|---|---|
| **Rapyd** (`src/integrations/rapyd/`, por defecto) | `POST /v1/checkout` con `merchant_reference_id` = referencia de Pujaz | `GET /v1/checkout/{id}`: `paid` y `CLO` → aprobado; `ERR`, `CAN`, `EXP` o `REV` → rechazado | El id del checkout, guardado al iniciar (`topups.checkout_id`) |
| **Wompi** (`src/integrations/wompi/`, opcional) | URL del Web Checkout con la firma de integridad | `GET /v1/transactions/{id}` | El `?id=` con el que Wompi devuelve al usuario |

Cada adaptador es una **Anti-Corruption Layer**: es el único código que conoce el API y las llamadas firmadas de su pasarela, y traduce sus estados al modelo de la billetera.

| Pieza | Dónde | Qué hace |
|---|---|---|
| Puerto | `Pz_billetera_cl/src/services/pasarela.go` | Contrato neutro con la pasarela. |
| Reglas de la recarga | `Pz_billetera_cl/src/services/topup_service.go` | Decide si acredita, rechaza o espera. Es idempotente. |
| Persistencia | `topup_repository.go`, migraciones `000003_topups` y `000004_topups_pasarela` | Tabla `topups`, con la pasarela y el id del pago. Acreditar y marcar la recarga pasan en una sola transacción de la base, con la recarga bloqueada. |
| Selección | `Pz_billetera_cl/main.go` | `PASARELA=rapyd` (por defecto) o `wompi`. |
| Contrato | `docs/contrato/rest.md` §2 y `schema.graphql` (v3.2) | `startTopup` devuelve `{reference, checkoutUrl}`; `confirmTopup(reference, transactionId?)`. |
| Gateway | `Pz_api_ag/src/modules/wallet/` | Expone las dos mutaciones con el usuario del JWT. |
| Balanceador | `Pz_balanceador_lb/src/billetera/interfaz/funciones.go` | Iniciar **sin** reintento; confirmar **con** reintento (es idempotente). |
| Web | `Pz_web_fe/src/components/RecargaPasarela.tsx`, `src/app/billetera/recarga/` | Botón «Pagar con tarjeta» y página de regreso con el resultado. Solo redirige a páginas de pago oficiales por https. |

**Sin webhook:** el webhook necesita una URL pública, y en local no la hay. La billetera consulta el pago a la pasarela cuando el usuario vuelve (o cuando se recarga la página de resultado). No le cree al navegador: lo que trae el usuario solo sirve para saber qué preguntar.

**Seguridad:** las llaves (Rapyd: `access_key` y `secret_key`; Wompi: llave privada y secreto de integridad) solo las tiene la billetera y van en `.env` o en el Secret `pujaz-secretos`, nunca en el repositorio. El navegador solo recibe la URL de la página de pago. En Compose, la billetera es el único servicio con salida a internet (red `salida-pagos`). Las llamadas a la pasarela esperan como máximo 3 s, menos que los 4 s del balanceador.

## Qué pasa en cada caso

| Caso | Resultado |
|---|---|
| Pago aprobado | La recarga queda `APPROVED`, el saldo sube una vez y aparece un movimiento `DEPOSIT`. Volver a confirmar no cambia nada. |
| Pago rechazado o con error | La recarga queda `REJECTED` con el motivo; el saldo no cambia. Si el usuario reintenta en la misma página y el nuevo pago se aprueba, se acredita. |
| Página de pago vencida sin pagar | `REJECTED`: «la página de pago expiró». |
| Monto o moneda alterados | `REJECTED`: «el monto o la moneda fueron alterados». |
| Recarga de otro usuario o desconocida | `NOT_FOUND`. No se revela si la recarga existe. |
| La pasarela no responde | Error `INTERNAL`; la recarga sigue `PENDING` y se puede confirmar después. |
| Faltan las llaves | Las recargas responden «pasarela no configurada»; el resto de la billetera funciona igual. |

## Cómo ponerlo a funcionar

1. Crear una cuenta en <https://dashboard.rapyd.net> y, en **Developers**, copiar las llaves del **sandbox**.
2. Ponerlas en `.env` (nunca en el repositorio):
   ```env
   PASARELA=rapyd
   RAPYD_ACCESS_KEY=...
   RAPYD_SECRET_KEY=...
   ```
   En el clúster local, `infra/local.sh arriba` las copia al Secret `pujaz-secretos`.
3. Levantar el sistema (`docker compose up --build`). La billetera aplica las migraciones de recargas al arrancar.

Para usar Wompi: `PASARELA=wompi` y sus tres llaves (`WOMPI_PUBLIC_KEY`, `WOMPI_PRIVATE_KEY`, `WOMPI_INTEGRITY_SECRET`).

## Cómo demostrarlo

**En la web:** entrar como `ana@correo.com` / `12345678`, ir a **Mi billetera**, escribir un monto en «Recargar con tarjeta» y pulsar **Pagar con tarjeta**. En la página de Rapyd, pagar con una tarjeta de prueba del sandbox. Rapyd devuelve a `/billetera/recarga?ref=…`, que muestra el resultado y el saldo. Si la redirección no llega (por ejemplo, porque la pasarela no acepta `localhost`), basta con abrir esa misma URL: la confirmación usa la referencia, no la redirección.

**Con el script:** pide la recarga, abre la página de pago y, después de pagar, confirma dos veces y revisa el saldo:

```bash
python3 infra/pruebas/recarga_pagos.py aprobada
```

## Cómo se mide

- El 100 % de los pagos aprobados suma el saldo exactamente una vez, aunque se confirmen varias veces o al mismo tiempo (prueba con 8 confirmaciones simultáneas).
- El 100 % de los pagos rechazados, alterados o ajenos deja el saldo igual y devuelve el motivo.
- 0 llaves de la pasarela llegan al navegador.
- Cambiar de pasarela es cambiar una variable: las reglas, el contrato y el front no cambian.

Pruebas automáticas: `Pz_billetera_cl/src/integrations/rapyd/rapyd_test.go` (firma, traducción de estados con una respuesta real del sandbox, errores y tiempo de espera), `src/integrations/wompi/wompi_test.go`, `src/services/topup_service_test.go` (reglas con una pasarela falsa), `src/controllers/topup_test.go` (endpoints con PostgreSQL y un Rapyd simulado), `Pz_api_ag/test/integration/topups.test.ts` y `Pz_web_fe/src/components/RecargaPasarela.test.tsx`.

**Pendiente:** un proceso que revise solo las recargas que quedaron `PENDING` (el usuario pagó y no volvió). Con el id del pago guardado, es una tarea periódica que llama a `ConsultarPago`.
