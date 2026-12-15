# Vista de capas, propuesta 2: balanceador, registro y latido

## Descripción

Esta vista es la [vista de capas actual](../anteriores/capas/vista-capas.md) completa, con los tres componentes nuevos del Prototipo 4 agregados:
- **`Pz_balanceador_lb`:** balanceador de carga.
- **`Pz_registro_sd`:** registro de servicios (Service Discovery).
- **`Pz_latido_sc`:** latido de cada réplica (Health Endpoint Monitoring).

La vista actual no se modifica; esta es una copia aparte.

**Qué cambia frente a la vista actual:**
- **Tier nuevo, Distribución,** entre Orquestación y Lógica de negocio, con los tres componentes nuevos.
- **Pz_cierre_cl sube a Orquestación,** junto a Pz_api_ag (ver la sección 1).
- **Pz_api_ag y Pz_cierre_cl ya no llaman directo a los microservicios:** llaman al balanceador.
- **El cuadro "Layers por tipo de componente"** suma los tipos Balanceador, Registro de servicios, Latido y Worker sin lógica propia.
- **Pz_billetera_cl suma las piezas de la recarga con pasarela de pagos** (escenario de interoperabilidad), y el tier Datos suma la **pasarela de pagos externa**, que esas piezas usan por HTTPS (ver la sección 4.5).

Los tiers Cliente, Perímetro y Presentación web, y el interior de los demás microservicios, quedan igual. Los elementos, las relaciones (*allowed-to-use* y *allowed-to-use-below*) y las restricciones también son los de la vista actual.

**La [descomposición funcional](../anteriores/descomposicion/vista-descomposicion-funcional.md) sigue con sus 7 módulos.** Solo cambia por dentro Billetera, que suma el submódulo *Recargas con pasarela de pagos*. Ver la sección 3.

## Diagrama

![Vista de capas, propuesta 2](vista-capas-propuesta-2.png)

El fuente editable está en [vista-capas-propuesta-2.drawio](vista-capas-propuesta-2.drawio).

Las convenciones de carpetas y flechas son las mismas de la vista actual. También están en los dos cuadros de arriba del diagrama.

**Cómo leerlo** (solo lo nuevo; lo demás se lee como en la vista actual)
- **Las salidas del gateway y del cierre se juntan en un bus** justo encima del balanceador y entran a su *Receptor HTTP*.
- **Disposición del tier Distribución:** el balanceador arriba a la izquierda, el latido arriba a la derecha y el registro debajo del latido. Así las dos flechas que llegan al registro bajan desde arriba, sin cruzarse: la del balanceador entra a *Consulta de módulos* y la del latido a *Recepción de latidos y bajas*.
- **Las flechas hacia los microservicios llegan al tier Lógica de negocio completo,** no a un servicio en particular: el balanceador y el latido sirven a los 6 por igual. La del balanceador baja por el carril izquierdo; la del latido, por el derecho.
- **La flecha roja del gateway al broker** sigue bajando por el borde derecho y ahora cruza también el tier Distribución.
- **Las piezas de una misma layer también se usan entre sí.** Por ejemplo, *Política de reintento* actualiza *Contadores*, y *Recepción de latidos y bajas* usa *Validación de la entrada*. Como en la vista actual, esas flechas no se dibujan; están en las tablas.

## 1. Tiers

| Tier | Qué agrupa | Dónde corre |
|---|---|---|
| Orquestación | Pz_api_ag, **Pz_cierre_cl** | Un Pod por copia, en los nodos app |
| **Distribución (nuevo)** | Pz_balanceador_lb, Pz_registro_sd, Pz_latido_sc | Balanceador y registro: dos copias, una en cada nodo app. Latido: un contenedor dentro del Pod de cada réplica de un microservicio. |
| Lógica de negocio | Pz_usuarios_cl, Pz_billetera_cl, Pz_subastas_cl, Pz_catalogo_cl, Pz_postpuja_cl, Pz_notificaciones_cl | Un Pod por réplica, en los nodos app |

| Datos | Las bases y el broker, como en la vista actual, más la **pasarela de pagos («externo»)**: Rapyd (sandbox) por defecto, o Wompi | Las bases y el broker, en los nodos de datos. La pasarela es un sistema externo: no corre en el clúster. |

Solo se listan los tiers que cambian. Cliente, Perímetro y Presentación web siguen como en la vista actual.

### Por qué la pasarela va en el tier Datos
Para Pz_billetera_cl, la pasarela es un recurso que solo consume, igual que su base: le pide abrir una página de pago y le pregunta el estado de un pago. La pasarela nunca llama a Pujaz (no hay webhook). Por eso queda en el tier más bajo, al lado de Pz_billetera_db, y la flecha baja desde *Adaptadores de pasarela* con *allowed-to-use*. Se dibuja punteada porque no es parte de Pujaz.

### Por qué un tier nuevo
Los tres componentes no son de negocio ni orquestan casos de uso. Su trabajo es **llevar cada petición a una réplica viva**. Por eso no caben en Orquestación ni en Lógica de negocio.

Distribución queda entre los dos: lo usa quien llama a los servicios, y él usa los servicios.

### Por qué Pz_cierre_cl sube a Orquestación
En la vista actual, Pz_cierre_cl está en Lógica de negocio, al lado de Pz_subastas_cl. Ahora llama a subastas a través del balanceador. Si se quedara abajo, usaría un tier que está encima: esa relación iría hacia arriba y rompería la regla de capas.

Pz_cierre_cl no tiene lógica propia. Igual que el gateway, solo invoca a un servicio cada cierto tiempo. Por eso sube a Orquestación, junto a Pz_api_ag.

**Es una propuesta.** Si Pz_cierre_cl se queda en Lógica de negocio, su flecha al balanceador subiría de tier, y eso la regla no lo permite.

### Por qué Pz_latido_sc va en Distribución
Pz_latido_sc corre en el mismo Pod que su microservicio, pero no hace nada del negocio: su papel es mantener el registro al día. Por eso se dibuja en Distribución y no dentro de cada microservicio.

El tier describe el papel del componente. El Pod en el que corre está en la [vista de despliegue](../despliegue/vista-despliegue-p4-aws.png).

### Relaciones entre tiers y componentes

| Desde | Hacia | Relación | Por qué |
|---|---|---|---|
| Orquestación | Distribución | *allowed-to-use* | Reemplaza a la flecha Orquestación → Lógica de negocio de la vista actual. |
| Distribución | Lógica de negocio | *allowed-to-use* | Flecha nueva entre tiers. |
| Pz_api_ag | Pz_balanceador_lb | *allowed-to-use* | El gateway pide cada función a `http://pz-balanceador-lb:8090/{módulo}/…` en vez de llamar a un servicio. |
| Pz_cierre_cl | Pz_balanceador_lb | *allowed-to-use* | Pide "Cerrar subastas vencidas" al módulo Subastas del balanceador. |
| Pz_balanceador_lb | Pz_registro_sd | *allowed-to-use* (vecinos) | Cada 2 s pide la lista de réplicas vivas. |
| Pz_latido_sc | Pz_registro_sd | *allowed-to-use* (vecinos) | Cada 5 s avisa que su réplica sigue viva; al apagarse, pide la baja. |
| Pz_balanceador_lb | Lógica de negocio | *allowed-to-use* | Reenvía cada petición a una réplica del servicio que corresponde. |
| Pz_latido_sc | Lógica de negocio | *allowed-to-use* | Revisa la salud (`/health`) del microservicio de su Pod. |
| Pz_billetera_cl | Pasarela de pagos («externo») | *allowed-to-use* | Sus *Adaptadores de pasarela* abren la página de pago y consultan el pago por HTTPS. |

Pz_registro_sd no usa a nadie: solo recibe.

## 2. Layers según el tipo de componente

| Tipo | Componente | Layers (de arriba hacia abajo) |
|---|---|---|
| Balanceador | Pz_balanceador_lb | **Interfaz** → **Reparto** → **Integración** |
| Registro | Pz_registro_sd | **Interfaz** → **Lógica del registro** → **Almacenamiento** |
| Latido | Pz_latido_sc | **Planificación** → **Monitoreo** → **Integración** |
| Worker sin lógica propia | Pz_cierre_cl | **Interfaz** → **Acceso a datos e integración** (sin cambios) |

## 3. Relación con la descomposición funcional

La descomposición sigue con sus 7 módulos, y no se dibuja dentro de esta vista. El único cambio es el submódulo *Recargas con pasarela de pagos* dentro de Billetera, con *Iniciar recarga con tarjeta* y *Confirmar recarga con tarjeta*. En esta vista esas dos funciones son las piezas nuevas de Pz_billetera_cl (sección 4.5) y dos filas más en la tabla del balanceador (4.1.2). Los componentes nuevos solo conocen los nombres de los módulos para saber a qué servicio va cada cosa.

| Componente | ¿Qué sabe de los módulos? | Detalle |
|---|---|---|
| Pz_balanceador_lb | **Sí: en el código es un monolito modular** | Cada petición que atiende es una función de un módulo (pujar, recargar, ver la ficha…). En el código hay una carpeta por módulo, cada una con sus tres layers (ver *Carpetas* en 4.1). En esta vista se dibuja una sola pieza, *Enrutamiento por prefijo*, porque las capas no se parten por módulo. |
| Pz_registro_sd | **Solo en los datos** | No conoce funciones, solo qué réplicas tiene cada módulo. Guarda una lista por módulo y solo acepta nombres de módulos. |
| Pz_latido_sc | **No** | Cada copia acompaña a una sola réplica de un solo módulo. Solo necesita saber cuál (`MODULO=subastas`). |

**Fuera del balanceador quedan:**
- **Las funciones que llegan por eventos:** crear la billetera, devolver al postor superado, cobrar al ganador, crear la entrega y enviar los avisos. Van por Pz_eventos_mq.
- **El módulo Cierre:** no se le enruta nada. Él mismo, desde Pz_cierre_cl, llama a "Cerrar subastas vencidas" del módulo Subastas.

## 4. Piezas de cada componente

### 4.1 Pz_balanceador_lb · balanceador de carga (tier Distribución)

#### 4.1.1 Layers y piezas

| Layer | Pieza | Qué hace | Usa a |
|---|---|---|---|
| Interfaz | Receptor HTTP | Recibe las peticiones y toma el módulo del primer tramo de la ruta: `/subastas/auctions/1` → módulo Subastas, ruta `/auctions/1`. Un módulo que no exista responde 404. | Enrutamiento por prefijo |
| Interfaz | Enrutamiento por prefijo | Tabla de rutas indexada por el prefijo del módulo (`/subastas`, `/billetera`…): busca método y ruta entre las funciones declaradas de ese módulo (tabla 4.1.2) y la pasa al reparto con su política de reintento. Una ruta fuera de la tabla responde 404 (lista blanca). | Política de reintento |
| Interfaz | Salud y estado | `GET /health`: 200 solo cuando ya cargó la primera lista. `GET /estado`: por módulo, las réplicas, las apartadas y las peticiones que atendió cada una. | Contadores; Copia local de la lista (*below*) |
| Reparto | Política de reintento | Hace hasta 2 intentos en réplicas distintas, según la columna "Reintento" de la función. Anota cada intento en los contadores. | Selección por turnos; Contadores; Reenvío HTTP; Respuestas de error |
| Reparto | Selección por turnos | Cada módulo tiene su propio turno. Salta las réplicas apartadas; si todas lo están, prueba igual. | Cuarentena de réplicas; Copia local de la lista |
| Reparto | Cuarentena de réplicas | Aparta 10 s la réplica que no aceptó la conexión. Sale antes si deja de estar en la lista. | — |
| Reparto | Contadores | Peticiones y fallos por módulo, función y réplica. | — |
| Integración | Reenvío HTTP | Copia el método, las cabeceras y el cuerpo (máx. 1 MB, guardado por si hay que reintentar) y agrega `X-Forwarded-For`. Conecta en máx. 0,5 s y espera la respuesta máx. 4 s. **Abre una conexión nueva por petición,** para no reutilizar una que murió con su nodo. | **Sale a los microservicios** |
| Integración | Respuestas de error | 502 si ninguna réplica respondió, 503 si el módulo no tiene réplicas y 504 si se agotó el tiempo. El gateway las convierte en `INTERNAL`. | — |
| Integración | Consulta al registro | Cada 2 s pide la lista a una copia del registro; si no responde, a la otra. Si fallan las dos, mantiene la última lista. | Copia local de la lista; **sale a Pz_registro_sd** |
| Integración | Copia local de la lista | La última lista buena, por módulo. Se reemplaza entera, así una petición en curso nunca ve una lista a medias. | — |

**Por qué Enrutamiento por prefijo solo usa la Política de reintento.** La política decide cuántas veces intentar y, en cada intento, pide una réplica a *Selección por turnos* y la llama con *Reenvío HTTP*. Así, *Enrutamiento por prefijo* solo dice *qué* función es; el *cómo* queda en Reparto.

**Solo pasan las funciones declaradas.** El balanceador también es la lista de funciones expuestas: un endpoint nuevo en un servicio debe declararse también en *Enrutamiento por prefijo*.

#### 4.1.2 Funciones de cada módulo

La columna **Reintento** dice qué pasa si la petición llegó a la réplica y no hubo respuesta:
- **Sí:** repetirla no hace daño, porque es una lectura o es idempotente. Se prueba en otra réplica.
- **No:** podría repetirse un cobro o una puja. Se devuelve el error.

Si la conexión ni siquiera se abrió, la petición nunca llegó, y se reintenta siempre.

| Módulo | Submódulo | Función | Ruta | Reintento |
|---|---|---|---|---|
| Usuarios | Registro y sesión | Registrarse | `POST /users` | No |
| | | Iniciar sesión | `POST /users/verify-credentials` | Sí (solo verifica) |
| | Perfil | Ver perfil | `GET /users/{id}` | Sí |
| | | Actualizar nombre, correo o contraseña | `PATCH /users/{id}` | No |
| | | Eliminar cuenta | `DELETE /users/{id}` | No |
| Billetera | Saldo | Ver saldo e historial | `GET /users/{id}/wallet` | Sí |
| | | Recargar con código promocional | `POST /users/{id}/wallet/deposits` | No |
| | Reservas | Reservar monto al pujar | `POST /users/{id}/wallet/reservations` | No |
| | | Liberar reserva | `POST /users/{id}/wallet/reservations/{r}/release` | Sí (idempotente) |
| | Movimientos automáticos | Crear billetera, devolver, cobrar | Por eventos | — |
| | Recargas con pasarela de pagos | Iniciar recarga con tarjeta | `POST /users/{id}/wallet/topups` | **No** (crea una recarga) |
| | | Confirmar recarga con tarjeta | `POST /users/{id}/wallet/topups/confirm` | Sí (idempotente) |
| Subastas | Publicación | Crear subasta | `POST /auctions` | No |
| | | Consultar subastas | `GET /auctions`, `GET /auctions/{id}` | Sí |
| | Pujas | Pujar | `POST /auctions/{id}/bids` | **No** |
| | | Ver precio en vivo | Por eventos; la relectura usa "Consultar subastas" | — |
| | (suelta) | Cerrar subastas vencidas | `POST /auctions/close-expired` | Sí (cada subasta se cierra una sola vez) |
| Catálogo | Consulta | Listar, buscar y ver la ficha de una pieza | `GET /items`, `GET /items/{id}` | Sí |
| | (suelta) | Publicar pieza | `POST /items` | No |
| Postpuja | Entregas | Ver mis entregas | `GET /deliveries` | Sí |
| | | Confirmar recepción | `POST /deliveries/{id}/confirm` | No |
| | | Crear entrega | Por eventos | — |
| Notificaciones | Avisos | Ver mis notificaciones | `GET /notificaciones/{userId}` | Sí |
| | | Bienvenida, puja superada, ganada o perdida | Por eventos | — |

Las rutas son las de [rest.md](../../contrato/rest.md) §7, que ya usa el gateway. Las filas "Por eventos" no pasan por el balanceador; están para que se vea el módulo completo.

#### 4.1.3 Recorridos

**Una puja:** Pz_api_ag → *Receptor HTTP* → *Enrutamiento por prefijo*: módulo Subastas, función "Pujar" (sin reintento) → *Política de reintento* → *Selección por turnos* en las réplicas de Subastas → *Reenvío HTTP* → sale a **Pz_subastas_cl**.

**El cierre:** Pz_cierre_cl → *Receptor HTTP* → *Enrutamiento por prefijo*: módulo Subastas, función "Cerrar subastas vencidas" (con reintento) → *Política de reintento* → *Selección por turnos* → *Reenvío HTTP* → sale a **Pz_subastas_cl**.

**La lista de réplicas:** cada 2 s, *Consulta al registro* → sale a **Pz_registro_sd** → reemplaza la *Copia local de la lista*.

#### 4.1.4 Qué pasa en cada falla

| Falla | Qué hace el balanceador | Qué nota el usuario |
|---|---|---|
| La réplica se apaga normalmente | La quita enseguida, por la baja que pide el latido | Nada |
| La réplica o su nodo mueren de golpe | No conecta en 0,5 s → prueba otra réplica del mismo módulo y aparta la muerta | Unos 0,5 s más de espera |
| Muere mientras atendía una función sin reintento (pujar, recargar) | No la repite | Error en esa operación. En la puja, la Saga del gateway revisa si quedó guardada. |
| Muere mientras atendía una función con reintento | La repite en otra réplica | Nada |
| Fallan todas las réplicas de un módulo | Solo ese módulo responde 502 o 503 | Las demás funciones siguen andando |
| Cae una copia del registro | Pregunta a la otra | Nada |
| Caen las dos copias del registro | Usa la última lista | Nada, mientras las réplicas no cambien |

#### 4.1.5 Carpetas: un monolito modular

El código sigue la descomposición: **un módulo por cada módulo al que se le enruta**, y cada módulo lleva sus tres layers. Lo que es igual para todos queda una sola vez en `src/comun`.

```
Pz_balanceador_lb/
  main.go                 arma los 6 módulos y la parte común
  src/comun/
    interfaz/             Receptor HTTP, Salud y estado, búsqueda de funciones
    reparto/              mecánica de Política, Selección, Cuarentena y Contadores
    integracion/          Consulta al registro, Copia local de la lista,
                          Reenvío HTTP, Respuestas de error
  src/usuarios/  src/billetera/  src/subastas/
  src/catalogo/  src/postpuja/   src/notificaciones/
    interfaz/             sus submódulos y funciones (tabla 4.1.2)
    reparto/              su política: su turno, su cuarentena, sus contadores
    integracion/          su Copia local de la lista y su Reenvío HTTP
    modulo.go             junta sus tres layers
```

| Pieza de la vista | Dónde está en el código |
|---|---|
| Receptor HTTP; Salud y estado | `src/comun/interfaz` |
| Enrutamiento por prefijo | El Receptor corta el prefijo y entrega la ruta al módulo; cada `src/<módulo>/interfaz` busca la función entre las suyas |
| Política, Selección, Cuarentena y Contadores | Cada `src/<módulo>/reparto` crea los suyos, con la mecánica de `src/comun/reparto` |
| Reenvío HTTP; Copia local de la lista | Cada `src/<módulo>/integracion` tiene los suyos, hechos con `src/comun/integracion` |
| Consulta al registro; Respuestas de error | `src/comun/integracion`: una sola consulta llena la lista de cada módulo |

**Reglas, revisadas por una prueba** (`TestReglasDelMonolitoModular`):
- **Ningún módulo usa a otro:** subastas no sabe que existe billetera.
- **Lo común no conoce los módulos.** `main.go` es quien los junta.
- **Dentro de cada módulo, y en lo común, cada layer solo usa las de abajo:** interfaz → reparto → integracion.

Así, si las réplicas de subastas fallan, solo se apartan en el reparto de subastas: billetera no se entera.

### 4.2 Pz_registro_sd · registro de servicios (tier Distribución)

| Layer | Pieza | Qué hace | Usa a |
|---|---|---|---|
| Interfaz | Recepción de latidos y bajas | `POST /latidos`: agrega o renueva una réplica y responde 204. `DELETE /latidos/{modulo}/{id}`: la retira y responde 204, aunque no estuviera. | Validación de la entrada; Registro de latidos |
| Interfaz | Validación de la entrada | Revisa que `modulo` sea uno de los 6 módulos enrutables, que `url` tenga la forma `http://IP:puerto` y que el cuerpo no pase de 4 KB. Si no cumple, 400. | — |
| Interfaz | Enrutador | Lleva cada petición a su manejador. | Recepción de latidos y bajas; Consulta de módulos; Salud |
| Interfaz | Consulta de módulos | `GET /modulos`: la lista de réplicas vivas, por módulo. Durante la espera de arranque responde 503. | Control de arranque; Armado de la lista |
| Interfaz | Salud | `GET /health`: 200 si el proceso responde. | — |
| Lógica del registro | Registro de latidos | Agrega la réplica o renueva la hora de su último latido. Con una baja, la quita. | Tabla de réplicas |
| Lógica del registro | Vencimiento | Cada segundo retira las réplicas con más de 15 s sin latido y lo deja en el log. | Tabla de réplicas |
| Lógica del registro | Control de arranque | Bloquea las consultas los primeros 15 s, para que un registro recién arrancado no entregue una lista incompleta. | — |
| Lógica del registro | Armado de la lista | Copia la tabla, quita las vencidas y ordena por id. | Tabla de réplicas |
| Almacenamiento | Tabla de réplicas | En memoria: módulo → id → (url, último latido). Protegida para accesos simultáneos. | — |

**Sin base de datos, a propósito.** La lista se rehace sola con los latidos: un registro reiniciado se pone al día en 15 s. Las dos copias no se hablan entre sí; quedan iguales porque cada latido llega a ambas.

**Hora actual.** Las piezas de Lógica del registro leen la hora a través de una función que las pruebas reemplazan por un reloj simulado. No es una pieza aparte.

**Mensajes:**
```json
POST /latidos     {"modulo":"subastas","id":"pz-subastas-cl-7f9c-abcde","url":"http://10.244.3.9:8081"}
GET  /modulos  →  {"modulos":{"subastas":[{"id":"pz-subastas-cl-7f9c-abcde","url":"http://10.244.3.9:8081","ultimoLatido":"2026-12-11T18:00:05Z"}]}}
```

**Recorrido de un latido:** Pz_latido_sc → *Enrutador* → *Recepción de latidos y bajas* → *Validación de la entrada* → *Registro de latidos* → *Tabla de réplicas*.

**Recorrido de una consulta:** Pz_balanceador_lb → *Enrutador* → *Consulta de módulos* → *Control de arranque* → *Armado de la lista* → *Tabla de réplicas*.

**Carpetas:** `main.go`, `src/controllers` (Interfaz), `src/services` (Lógica del registro), `src/store` (Almacenamiento). Siguen el orden de `Pz_subastas_cl`.

### 4.3 Pz_latido_sc · latido (tier Distribución)

| Layer | Pieza | Qué hace | Usa a |
|---|---|---|---|
| Planificación | Temporizador | Cada 5 s inicia una ronda. El primer latido sale al arrancar, sin esperar. | Comprobación de salud |
| Planificación | Apagado | Al recibir SIGTERM corta el ciclo y pide la baja antes de salir. | Aviso a los registros (*below*) |
| Monitoreo | Comprobación de salud | `GET http://localhost:{puerto}{ruta}`, con máx. 2 s. Solo un 2xx cuenta como sano; si está sano, pide el latido. | Aviso a los registros; **sale al microservicio** |
| Integración | Configuración | Lee `MODULO`, `PUERTO`, `RUTA_SALUD`, `REGISTRO`, `INTERVALO`, `POD_NAME` y `POD_IP`. Con `POD_NAME` arma el id; con `POD_IP` y `PUERTO`, la url. | — |
| Integración | Descubrimiento de registros | En cada ronda resuelve en el DNS las direcciones de **todas** las copias del registro. Así encuentra también una copia que acaba de reiniciarse. | — |
| Integración | Aviso a los registros | Envía el latido, o la baja al apagarse, a cada copia en paralelo, con máx. 2 s. Una copia caída no frena a la otra. | Configuración; Descubrimiento de registros; **sale a Pz_registro_sd** |

**Si el servicio está enfermo, el latido calla.** No hay un mensaje de "estoy mal": sin latido, el registro retira la réplica a los 15 s. Esto incluye una base caída, si la salud del servicio la revisa (Postpuja y Notificaciones sí; Subastas y Billetera no).

**Ruta de salud de cada servicio:**

| Servicio | Puerto | Ruta |
|---|---|---|
| Pz_usuarios_cl | 8080 | `/health` |
| Pz_subastas_cl | 8081 | `/health` |
| Pz_billetera_cl | 8082 | `/health` |
| Pz_catalogo_cl | 8000 | `/health` |
| Pz_postpuja_cl | 8000 | `/health` |
| Pz_notificaciones_cl | 8000 | `/healthz` |

**Recorrido de una ronda:** *Temporizador* → *Comprobación de salud* (sale al microservicio) → *Aviso a los registros* → *Descubrimiento de registros* → sale a las dos copias de **Pz_registro_sd**.

**Recorrido del apagado:** SIGTERM → *Apagado* → *Aviso a los registros* (baja) → sale a **Pz_registro_sd**. Se salta Monitoreo: al apagarse no importa si el servicio está sano.

**Carpetas:** `main.go`, `src/scheduler` (Planificación), `src/health` (Monitoreo), `src/registry` y `src/config` (Integración).

### 4.4 Pz_api_ag y Pz_cierre_cl

No cambian por dentro. Solo cambia a dónde apuntan:
- **Pz_api_ag:** la pieza *Clientes de los microservicios* usa `MS_SUBASTAS_URL=http://pz-balanceador-lb:8090/subastas`, y lo mismo para cada módulo. El cliente HTTP ya concatena el prefijo.
- **Pz_cierre_cl:** la pieza *Llamada de cierre a subastas* usa `SUBASTAS_SERVICE_URL=http://pz-balanceador-lb:8090/subastas`.

### 4.5 Pz_billetera_cl · recargas con la pasarela de pagos (tier Lógica de negocio)

Es el escenario de interoperabilidad (ver [interoperabilidad-pagos.md](../../entrega-p4/interoperabilidad-pagos.md)). Las piezas de antes siguen igual; se suman cinco, una o dos por layer. La billetera habla con la pasarela a través de un **puerto**, y cada pasarela es un **adaptador** (arquitectura hexagonal). Cambiar de pasarela es cambiar la variable `PASARELA`: no toca las reglas, el contrato ni el front.

| Layer | Pieza | Qué hace | Usa a |
|---|---|---|---|
| Interfaz | **Endpoints de recargas** | `POST /users/{id}/wallet/topups` (iniciar) y `…/topups/confirm` (confirmar). | Reglas de la recarga |
| Lógica de negocio | **Reglas de la recarga** | Crea la recarga `PENDING`. Al confirmar, acredita solo si el pago está aprobado, es de esa recarga, el monto y la moneda coinciden y no estaba acreditada; si no, la rechaza con el motivo. Es idempotente. | Puerto de la pasarela; Repositorio de recargas |
| Lógica de negocio | **Puerto de la pasarela** | Contrato neutro con cualquier pasarela (`PasarelaPagos`): `IniciarPago` y `ConsultarPago`, con estados pendiente, aprobado o rechazado. | Adaptadores de pasarela |
| Acceso a datos e integración | **Repositorio de recargas** | Tabla `topups`, con la pasarela y el id del pago. Abonar el saldo y marcar la recarga pasan en una sola transacción, con la recarga bloqueada. | **sale a Pz_billetera_db** |
| Acceso a datos e integración | **Adaptadores de pasarela (Rapyd / Wompi)** | Uno por pasarela. Es el único código que conoce el API y las firmas de su pasarela, y traduce sus estados al modelo de la billetera (Anti-Corruption Layer). Espera máximo 3 s. | **sale a la pasarela de pagos (HTTPS)** |

**Recorrido de iniciar:** *Endpoints de recargas* → *Reglas de la recarga* (crea la recarga en *Repositorio de recargas*) → *Puerto de la pasarela* → *Adaptadores de pasarela* → sale a la **pasarela**, que devuelve la URL de la página de pago.

**Recorrido de confirmar:** *Endpoints de recargas* → *Reglas de la recarga* → *Puerto de la pasarela* → *Adaptadores de pasarela* → sale a la **pasarela** (estado real del pago). Con la decisión, *Repositorio de recargas* abona el saldo (si está aprobado) y marca la recarga en una sola transacción → sale a **Pz_billetera_db**.

**Antes de llegar a la billetera,** la recarga pasa por las piezas que ya existen: en Pz_web_fe, *Componentes interactivos* (botón «Pagar con tarjeta») y *Páginas renderizadas en el servidor* (la página de regreso, que confirma); en Pz_api_ag, *Delegación directa* (las mutaciones `startTopup` y `confirmTopup`, con el usuario del JWT); y en Pz_balanceador_lb, *Enrutamiento por prefijo*, con las dos funciones de la tabla 4.1.2. Por eso esos componentes no cambian en el diagrama.

**El puerto en el código.** En el diagrama, *Puerto de la pasarela* usa a *Adaptadores de pasarela*, de arriba hacia abajo, que es el sentido en que viaja la llamada. En el código la dependencia va al revés: cada adaptador implementa la interfaz que define el puerto, y `main.go` elige cuál usar. Así la lógica de negocio no depende de ninguna pasarela en particular.

**Las llaves** de la pasarela solo las tiene Pz_billetera_cl (Secret `pujaz-secretos`); el navegador solo recibe la URL de la página de pago.

**Carpetas:** `src/controllers/topup_controller.go` (Interfaz), `src/services/topup_service.go` y `src/services/pasarela.go` (Lógica de negocio), `src/repositories/topup_repository.go` y `src/integrations/rapyd/`, `src/integrations/wompi/` (Acceso a datos e integración).

## 5. Tiempos

| Parámetro | Valor | Para qué |
|---|---|---|
| Latido | cada 5 s | Avisar que la réplica sigue viva |
| Vencimiento | 15 s sin latido | El registro retira la réplica (3 latidos perdidos) |
| Espera al arrancar el registro | 15 s | No responder hasta haber recibido los latidos de todos |
| Consulta del balanceador | cada 2 s | Mantener su copia de la lista |
| Conexión a una réplica | máx. 0,5 s | Detectar rápido una réplica muerta |
| Cuarentena | 10 s | No insistir con una réplica mientras el registro la retira |
| Espera de respuesta | máx. 4 s | Menor que los 5 s del gateway, para que el error le llegue a tiempo |
| Llamada a la pasarela | máx. 3 s | Menor que los 4 s del balanceador |
