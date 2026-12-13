# Gateway (BFF) · Pujaz

El Gateway es **el único punto de entrada de la SPA**. Recibe consultas GraphQL y suscripciones por WebSocket, valida el JWT y traduce cada operación a llamadas REST al **MS transaccional** y al **MS catálogo**. No tiene base de datos: todo lo que se guarda vive en los MS.

```
SPA  --GraphQL / WebSocket-->  Gateway  --REST-->  MS transaccional (PostgreSQL)
                                        --REST-->  MS catálogo (MongoDB)
```

Este README es para **quien usa el Gateway** (la SPA, los MS o quien levanta el proyecto). Los contratos están en [docs/contrato/](../docs/contrato/). Para probarlo (pruebas automáticas, casos a mano y escenarios e2e), ver [PRUEBAS.md](PRUEBAS.md).

---

## Estado actual

El Gateway se construye por etapas. Esta tabla dice qué funciona hoy con los **clientes falsos**. Con los MS reales (lo que levanta `docker-compose.yml`), ver [Con los MS reales](#con-los-ms-reales).

| Etapa | Operaciones | Estado |
|---|---|---|
| 0 · Base | Servidor, schema, errores, Docker | ✅ Lista |
| 1 · Autenticación | `register`, `login`, `me` | ✅ Lista |
| 2 · Lecturas | `items`, `item`, `auction`, `Item.auction` | ✅ Lista |
| 3 · Pujas y tiempo real | `placeBid`, `auctionUpdated` | ✅ Lista |
| 4 · Billetera | `wallet`, `deposit` | ✅ Lista |
| 5a · Perfil | `updateUser`, `deleteUser` | ✅ Lista |
| 5b · Crear ítem | `createItem` | ✅ Lista |
| 6 · MS reales | Clientes HTTP hacia los MS | ✅ Conectado por defecto en `docker-compose.yml`; todas las operaciones funcionan con los MS ([ver abajo](#con-los-ms-reales)) |

> Con **clientes falsos** (`USE_MOCKS=true`, solo para desarrollar el Gateway aislado), el Gateway usa datos en memoria que imitan a los MS y que se reinician cada vez que arranca. Datos de prueba:
>
> | Usuario | Contraseña |
> |---|---|
> | `ana@correo.com` | `secreto123` |
>
> Billetera de Ana: `available` 380000 y `reserved` 120000, con una recarga de 500000 y una reserva de 120000 en la subasta del reloj. Cada usuario nuevo (`register`) empieza con la billetera vacía. Las pujas mueven la billetera como el MS: reservan el monto a quien puja y le devuelven el suyo a quien iba ganando.
>
> | Ítem | id | Subasta |
> |---|---|---|
> | Reloj de bolsillo 1920 | `64f1c0aa9b1e8a0012ab34cd` | Abierta (termina 3 días después de arrancar el Gateway), va ganando Ana con 120000 |
> | Lámpara de bronce art déco | `64f1c0aa9b1e8a0012ab34ce` | Cerrada, sin pujas |
> | Pintura al óleo de paisaje | `64f1c0aa9b1e8a0012ab34cf` | Sin subasta (`auction` es `null`) |

---

## Con los MS reales

Con `USE_MOCKS=false`, el Gateway llama a los MS (`MS_TRANSACCIONAL_URL` y `MS_CATALOGO_URL`) siguiendo [rest.md](../docs/contrato/rest.md) **al pie de la letra** y valida cada respuesta:

- Si el MS responde con todo lo que pide el contrato, la operación funciona.
- Si falta algo obligatorio o el endpoint no existe, la operación responde `INTERNAL` y el log del Gateway dice qué falta, por ejemplo: `[gateway] MS transaccional GET /users/1: falta User.createdAt (contrato rest.md)`. El Gateway **no inventa** datos ni rutas alternativas: cuando el MS se complete, la operación funciona sin cambiar el Gateway.
- Lo que el MS envíe de más (por ejemplo `role` y `status` del usuario) no llega a la SPA.
- Los errores de los MS conservan su código. Los del MS catálogo, que vienen en formato de FastAPI (`{ "detail": ... }`), se traducen: 404 → `NOT_FOUND`, 400/422 → `BAD_USER_INPUT`.
- Un usuario que el MS marca con `status: "inactiva"` (borrado) se trata como `NOT_FOUND`.
- `createItem` envía `description` tal cual. El schema la deja opcional, pero el MS catálogo la exige: sin descripción, el MS responde `BAD_USER_INPUT`.
- Una lista vacía puede llegar como `[]` o como `null` (así serializa Go un slice vacío); las dos se leen como lista vacía.
- Si un MS no responde en 5 segundos o está caído, la SPA recibe `INTERNAL`.

### Qué funciona hoy (12 de octubre)

| Operación | Con los MS reales |
|---|---|
| `items`, `item`, `auction`, `Item.auction`, `Auction.item` | ✅ |
| `placeBid`, `auctionUpdated` | ✅ La puja reserva y reintegra saldo en el MS; el evento llega a quienes siguen esa subasta |
| `wallet`, `deposit`, `WalletMovement.auction` | ✅ Recarga (con `promoCode`), reserva al pujar y reintegro al ser superado, cada movimiento con su subasta |
| `register`, `login`, `me`, `updateUser`, `deleteUser` | ✅ También con los usuarios de la semilla (`ana@correo.com`, `heider@correo.com`, `cata@correo.com`, contraseña `12345678`) |
| `createItem` | ✅ Crea el ítem en el MS catálogo y su subasta en el MS transaccional (14 días si no llega `endsAt`) |

Verificado el 12 de octubre con `docker compose up --build` y volúmenes nuevos, a través de Nginx (`http://localhost:8080/graphql`): 35 de 35 casos pasan (catálogo, registro, login, perfil, billetera, pujas con sus errores, reintegro, `auctionUpdated` con dos usuarios y `createItem`).

**Limitación conocida:** si el MS catálogo crea el ítem pero el MS transaccional rechaza su subasta (por ejemplo, `basePrice: 0` o `endsAt` en el pasado), `createItem` devuelve `BAD_USER_INPUT` y el ítem queda en el catálogo sin subasta. En el listado aparece con `auction: null`. No hay compensación automática en el prototipo; el log del Gateway lo registra.

`docker-compose.yml` usa los MS reales (`USE_MOCKS=false`). Para volver a los clientes falsos, se pone `USE_MOCKS=true` en `.env`.

---

## Bloqueos resueltos

Los dos bloqueos del contrato se resolvieron en `schema.graphql` (PR #9):

- **B1:** `Bid.bidder` y `Auction.participants` son ahora del tipo `Bidder { id, name }`, sin correo. Desbloquea la etapa 3.
- **B2:** `CreateItemInput` tiene `endsAt` opcional. Si la SPA no lo envía, la subasta dura **14 días**. El Gateway no pone tope ni valida la fecha: esas reglas son del MS (por ejemplo, `endsAt` en el pasado → `BAD_USER_INPUT`).

Si aparece otro bloqueo, se resuelve igual: el equipo acuerda la solución, se cambia el contrato en un Pull Request propio (rama `docs/...`) y se actualiza este README.

---

## Para la SPA

### Dónde conectarse

| Qué | Dirección |
|---|---|
| Consultas y mutaciones | `POST http://localhost:4000/graphql` |
| Suscripciones | `ws://localhost:4000/graphql` (o `ws://localhost:8080/graphql` a través de Nginx), protocolo `graphql-ws`, sin token |
| Tipos y operaciones | [schema.graphql](../docs/contrato/schema.graphql) (el contrato) |

CORS: por defecto se acepta el origen `http://localhost:5173` (Vite). Si la SPA corre en otro origen, se cambia con `CORS_ORIGIN`.

```bash
curl -s http://localhost:4000/graphql \
  -H 'content-type: application/json' \
  -d '{"query":"{ __typename }"}'
# {"data":{"__typename":"Query"}}
```

### Autenticación

1. `login` o `register` devuelven `{ token, user }`.
2. En cada operación protegida, la SPA envía el encabezado `Authorization: Bearer <token>`.
3. El token dura **24 horas**. Cuando vence, las operaciones protegidas responden `UNAUTHENTICATED` y hay que iniciar sesión de nuevo.
4. En cada petición con token, el Gateway confirma con el MS transaccional que el usuario siga existiendo. Si la cuenta se borró, su token deja de servir (`UNAUTHENTICATED`).

| Públicas (sin token) | Protegidas (con token) |
|---|---|
| `register`, `login` | `me`, `updateUser`, `deleteUser` |
| `items`, `item`, `auction` | `wallet`, `deposit` |
| Suscripción `auctionUpdated` | `placeBid`, `createItem` |

- El usuario sale **siempre del token**. Ninguna operación recibe un `userId` como argumento.
- Si una operación pública recibe un token inválido, se ejecuta igual, como si no hubiera token.

### Errores

Todos los errores llegan en `errors[].extensions.code` con **uno de estos 9 valores**. Usa el `code` para armar los mensajes de la interfaz, no el `message`.

| Código | Cuándo aparece |
|---|---|
| `UNAUTHENTICATED` | Operación protegida sin token, o con un token inválido, vencido o de una cuenta borrada |
| `INVALID_CREDENTIALS` | `login` con un correo o una contraseña incorrectos (mismo mensaje en los dos casos) |
| `EMAIL_TAKEN` | `register` o `updateUser` con un correo que ya existe |
| `BAD_USER_INPUT` | Datos inválidos (por ejemplo, `register` con un campo vacío, un correo inválido o una contraseña de menos de 8 caracteres, o `deposit` con monto <= 0 o con un `promoCode` inválido) o una consulta GraphQL mal escrita |
| `NOT_FOUND` | El recurso no existe (`item(id)` inexistente devuelve `null`, no este error) |
| `BID_TOO_LOW` | La puja no supera el precio actual en al menos 100 |
| `AUCTION_CLOSED` | La subasta ya terminó |
| `INSUFFICIENT_FUNDS` | No hay saldo disponible suficiente para pujar |
| `INTERNAL` | Fallo inesperado. El mensaje siempre es genérico y nunca trae detalles internos |

```json
{
  "errors": [
    { "message": "La puja debe superar el precio actual.", "path": ["placeBid"], "extensions": { "code": "BID_TOO_LOW" } }
  ],
  "data": null
}
```

---

## Para los MS

- **Solo el Gateway llama a los MS.** El navegador nunca los ve.
- Los MS **no validan el JWT**: el Gateway ya lo hizo y les pasa el `userId` en la ruta o en el cuerpo.
- El contrato completo (endpoints, cuerpos y códigos HTTP) está en [rest.md](../docs/contrato/rest.md). El Gateway lo sigue al pie de la letra.
- Cuando algo falla, el MS responde en este formato, con un `code` de la tabla de errores (todos menos `UNAUTHENTICATED`, que solo lo genera el Gateway):

  ```json
  { "code": "BID_TOO_LOW", "message": "La puja debe superar el precio actual (120000.00)" }
  ```

  El Gateway reenvía ese `code` a la SPA tal cual. Si el MS responde en otro formato, no responde o se cae, la SPA recibe `INTERNAL`.
- Las consultas en lote (`GET /auctions?itemIds=`, `GET /auctions?ids=`, `GET /items?ids=`) devuelven `[]` cuando no encuentran nada, no un 404 (el Gateway también acepta `null`). El Gateway hace **una sola** llamada por listado, no una por elemento.
- El Gateway encuentra a los MS con `MS_TRANSACCIONAL_URL` y `MS_CATALOGO_URL`, que se definen en `docker-compose.yml`.

---

## Servicio externo: tasas de cambio (escenario de interoperabilidad)

El Gateway muestra el precio de cada subasta también en dólares (`Auction.currentPriceUsd`), con la tasa de un proveedor externo: [ExchangeRate-API](https://www.exchangerate-api.com), en su endpoint libre y sin clave `GET https://open.er-api.com/v6/latest/COP`.

La integración sigue el patrón **Adapter / Anti-Corruption Layer**, igual que los clientes de los MS:

| Pieza | Archivo | Qué hace |
|---|---|---|
| Puerto | `src/modules/exchange/exchange.client.ts` | Interfaz en términos de Pujaz: `getRate('COP', 'USD') → { base, quote, rate, updatedAt, source }`. |
| Adaptador (ACL) | `src/infrastructure/clients/http/exchange.http.ts` | Único archivo que conoce el JSON del proveedor (`result`, `base_code`, `rates`, `time_last_update_unix`). Lo valida y lo traduce; si no sirve, no inventa una tasa. |
| Mock | `src/infrastructure/clients/mock/exchange.mock.ts` | 1 USD = 4.000 COP, para las pruebas y `USE_MOCKS=true`. |
| Servicio | `src/modules/exchange/exchange.service.ts` | Convierte y redondea a centavos. Guarda la tasa 10 minutos y hace una sola llamada aunque lleguen muchas consultas a la vez. |
| Lenguaje publicado | `docs/contrato/schema.graphql` | `Auction.currentPriceUsd` y `Query.exchangeRate`. Es lo único que ven los front-ends. |

**Si el proveedor falla** (caído, sin internet, respuesta mal formada o más de 3 s sin responder), la subasta responde igual: se usa la última tasa conocida y, si nunca hubo una, `currentPriceUsd` y `exchangeRate` llegan en `null`. El Gateway espera 1 minuto antes de volver a intentar y deja el motivo en el log (`tasas de cambio no disponibles`).

**Red.** El Gateway es el único servicio con salida a internet, por la red `salida-externa` de `docker-compose.yml`. Esa red no publica puertos: desde afuera no se puede entrar por ahí.

**Cambiar de proveedor** es escribir otro adaptador que cumpla `ExchangeRateClient` y cambiar una línea en `src/app.ts`. Ni el contrato, ni los front-ends, ni el resto del Gateway cambian.

### Cómo demostrarlo

1. Con el sistema levantado (`docker compose up --build`), consulta la tasa y una subasta desde afuera, como lo haría cualquier cliente:

   ```bash
   curl -sk https://localhost:8080/graphql -H 'content-type: application/json' \
     -d '{"query":"{ exchangeRate { rate updatedAt source } items { name auction { currentPrice currentPriceUsd } } }"}'
   ```

   Respuesta esperada: la tasa de ExchangeRate-API y cada subasta con su precio en pesos y en dólares.
2. En la app móvil, abre una subasta: debajo del precio aparece «≈ US$ …» y «Tasa de cambio: ExchangeRate-API». Al pujar, el precio en dólares se actualiza en vivo.
3. Corta la salida a internet del Gateway y reinícialo. La app sigue funcionando y solo desaparece el precio en dólares:

   ```bash
   RED=$(docker network ls -q --filter name=salida-externa)
   GATEWAY=$(docker compose ps -q pz-api-ag)
   docker network disconnect "$RED" "$GATEWAY" && docker compose restart pz-api-ag
   # Para volver a conectarla:
   docker network connect "$RED" "$GATEWAY" && docker compose restart pz-api-ag
   ```

Las pruebas están en `test/unit/exchange.test.ts` (traducción del adaptador, respuestas mal formadas, caché y respaldo) y `test/integration/exchange.test.ts` (GraphQL de punta a punta, proveedor caído y precio en vivo por WebSocket).

---

## Cómo correrlo

### Con Docker Compose (la forma oficial)

Desde la raíz del repositorio:

```bash
cp .env.example .env
# Pon en .env un JWT_SECRET de al menos 32 caracteres, por ejemplo el que genera:
openssl rand -hex 32
docker compose up --build
```

La SPA queda en `http://localhost:8080` y el Gateway responde en `http://localhost:8080/graphql` a través de Nginx. El `docker-compose.yml` lo deja con `USE_MOCKS=false`: arranca después de que los dos MS estén sanos y usa sus bases de datos. Para levantar solo el Gateway con clientes falsos: `USE_MOCKS=true docker compose up --build pz-api-ag --no-deps`.

El Gateway **no arranca**, y explica por qué en `docker compose logs pz-api-ag`, si:
- falta `JWT_SECRET` o tiene menos de 32 caracteres;
- `USE_MOCKS=false` y falta `MS_TRANSACCIONAL_URL` o `MS_CATALOGO_URL`.

El schema vive en `docs/contrato/` de la raíz, fuera de `Pz_api_ag/`. Por eso el servicio lo recibe como contexto adicional:

```yaml
pz-api-ag:
  build:
    context: ./Pz_api_ag
    additional_contexts:
      contrato: ./docs/contrato
```

Para construir solo la imagen, sin Compose (desde la raíz): `docker build --build-context contrato=docs/contrato -t pujaz-gateway Pz_api_ag`.

### Para desarrollar (sin Docker)

```bash
cd Pz_api_ag
npm install
cp .env.example .env   # y pon un JWT_SECRET
npm run dev
```

`npm run dev` y `npm start` leen `Pz_api_ag/.env` automáticamente. Con `USE_MOCKS=true` (el valor que trae `.env.example`) no hace falta levantar los MS. Ojo: fuera de Docker, `false` es el valor por defecto si la variable no está definida.

### Variables de entorno

| Variable | Para qué | Obligatoria | Por defecto |
|---|---|---|---|
| `JWT_SECRET` | Firmar y verificar el JWT (mínimo 32 caracteres) | Sí | — |
| `JWT_EXPIRES_IN` | Duración del token | No | `24h` |
| `USE_MOCKS` | `true`: clientes falsos; `false`: MS reales | No | `false` |
| `MS_TRANSACCIONAL_URL` | Dirección del MS transaccional | Si `USE_MOCKS=false` | — |
| `MS_CATALOGO_URL` | Dirección del MS catálogo | Si `USE_MOCKS=false` | — |
| `EXCHANGE_API_URL` | Proveedor externo de tasas de cambio (solo con `USE_MOCKS=false`) | No | `https://open.er-api.com` |
| `PORT` | Puerto del Gateway | No | `4000` |
| `CORS_ORIGIN` | Origen permitido de la SPA | No | `http://localhost:5173` |

### Comandos

| Comando | Qué hace |
|---|---|
| `npm run dev` | Arranca en modo desarrollo y se reinicia con cada cambio |
| `npm run build` | Compila TypeScript a `dist/` |
| `npm start` | Arranca la versión compilada |
| `npm test` | Corre las pruebas (Vitest) |
| `npm run typecheck` | Revisa los tipos sin compilar |

---

## Cosas a tener en cuenta

- **Una sola copia del Gateway.** Los eventos en vivo (`auctionUpdated`) se publican en memoria. Con dos copias, un suscriptor no vería las pujas hechas en la otra.
- **El contrato manda.** [schema.graphql](../docs/contrato/schema.graphql) (SPA ↔ Gateway) y [rest.md](../docs/contrato/rest.md) (Gateway ↔ MS) son la fuente de verdad. Para cambiarlos se abre un Pull Request propio que aprueban los dueños de ambos lados.
- **Preguntas abiertas** ([rest.md §4](../docs/contrato/rest.md#4-preguntas-abiertas-para-el-equipo)):
  - Al cerrar una subasta, el dinero del ganador se queda en `reserved`: no hay un movimiento que lo cobre. Es una limitación conocida que queda fuera del prototipo, no un bloqueo.
- **Flujo de Git:** la rama de integración del equipo es `developcito` en heider88/Pujaz. Las ramas de trabajo salen de `develop` del fork, vuelven ahí y de ahí se abre el PR a `upstream/developcito`.
