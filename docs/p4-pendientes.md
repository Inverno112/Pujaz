# Prototipo 4: estado y pendientes

Estado de cada requisito del enunciado del Prototipo 4 a la fecha (13-dic-2026), qué falta y cómo se propone resolverlo. Lo que está hecho está en la rama `fix/replicas-eventos`.

## 1. Resumen

| Requisito del enunciado | Estado | Qué falta |
|---|---|---|
| Load Balancer | A medias | Funciona y está probado ante caídas. Falta la prueba de rendimiento (k6). |
| Segundo patrón de rendimiento (HPA) | Falta | Solo está en las vistas: en el clúster no hay HPA ni metrics-server. |
| Replicación (Hot/Warm/Cold spare) | A medias | La capa de aplicación ya es activa-activa (Hot spare). Falta la réplica de las bases. |
| Service Discovery | Hecho | — |
| Cluster | Hecho en local | Falta el despliegue en GCP. |
| Health Endpoint Monitoring | Hecho | — |
| Escenario de interoperabilidad | Hecho (falta la prueba de punta a punta en el sistema) | Recarga de la billetera con una pasarela de pagos detrás de un puerto: Rapyd por defecto (sandbox probado), Wompi opcional. Ver [interoperabilidad-pagos.md](interoperabilidad-pagos.md). |
| Mantener la seguridad del P3 | Hecho | — |
| Documento con las 4 vistas | A medias | Elegir la opción A o B de C&C y despliegue y ajustarla a lo construido. |

## 2. Lo que ya está hecho

### 2.1 Componentes nuevos (tier Distribución)

| Componente | Qué hace | Carpeta |
|---|---|---|
| `Pz_balanceador_lb` | Balanceador propio. Reparte por turnos entre las réplicas de cada módulo, aparta 10 s una réplica que no conecta, reintenta solo las funciones que no hacen daño al repetirse y deja pasar solo las rutas declaradas. Es un monolito modular: un módulo por módulo de la descomposición, cada uno con sus layers. | `Pz_balanceador_lb/` |
| `Pz_registro_sd` | Registro de servicios. Lista en memoria de las réplicas vivas de cada módulo; retira una réplica tras 15 s sin latido. Dos copias activas. | `Pz_registro_sd/` |
| `Pz_latido_sc` | Health Endpoint Monitoring. Va en el mismo Pod de cada microservicio: revisa su `/health` cada 5 s y, si responde, avisa a las dos copias del registro. Al apagarse pide la baja. | `Pz_latido_sc/` |

Los tres están en Go sin librerías externas, con pruebas (`go test -race`) que corren en el CI.

Documentación: vista de capas en `docs/vistas/propuesta-2/capas/` (tier Distribución, piezas de cada componente y carpetas del código).

### 2.2 Clúster local

- `infra/terraform/local`: clúster kind con 1 nodo de control y 4 nodos (`app-1`, `app-2`, `data-1`, `data-2`), más un HAProxy de entrada que reparte entre `app-1` y `app-2` y descarta el nodo caído en unos 2 s. Hace el papel del balanceador de la nube.
- `infra/k8s`: manifiestos de todo el sistema.
  - Dos copias de cada componente de aplicación, una por nodo `app`.
  - Los microservicios no tienen Service: se llega a ellos por `Pz_balanceador_lb`.
  - El gateway y el cierre llaman al balanceador (`http://pz-balanceador-lb:8090/<módulo>`).
  - Cada cadena usa primero las copias de su propio nodo (`trafficDistribution: PreferSameNode`).
- `infra/local.sh`:

| Comando | Qué hace |
|---|---|
| `infra/local.sh arriba` | Construye las imágenes, crea el clúster y despliega todo |
| `infra/local.sh imagenes` | Reconstruye y recarga las imágenes después de cambiar código |
| `infra/local.sh estado` | Nodos y Pods |
| `infra/local.sh registro` | Lo que ve cada balanceador: réplicas por módulo, apartadas y peticiones atendidas |
| `infra/local.sh abajo` | Borra el clúster |

### 2.3 Pruebas en el clúster

Con tráfico de lectura continuo por la entrada (HAProxy → WAF → proxy → gateway → balanceador → catálogo):

| Prueba | Resultado |
|---|---|
| Apagar `app-1` (ordenado y de golpe) | 3 fallos de ~555 peticiones, en menos de 1 s |
| Apagar `app-2` (ordenado y de golpe) | 3 fallos de ~555 peticiones, en menos de 1 s |
| Antes de estos cambios | ~50 s sin respuesta al apagar un nodo |
| Matar una réplica, un registro, los dos registros o un balanceador | 0 fallos |
| Reparto de 104 lecturas | Exacto: 26 por réplica de catálogo desde cada balanceador |

Prueba de caída: `python3 infra/pruebas/caida_nodo.py app-1 normal` (o `golpe`).

Nota: la prueba manda unas 8 peticiones/s porque el WAF limita `/graphql` a 10 peticiones/s por IP. Con más tráfico, al caer un nodo, solo queda un WAF y la prueba mide ese límite (respuestas 429), no la caída.

### 2.4 Otros arreglos en la rama

- Subastas y billetera se reconectan a RabbitMQ si se cae.
- El cierre de subastas vencidas anuncia cada subasta una sola vez, aunque corran varias copias.
- Crear la billetera es idempotente.
- `Pz_usuarios_cl` usa imágenes Temurin multiarquitectura: las variantes `alpine` solo existen para amd64.

## 3. Pendientes y cómo resolverlos

### 3.1 HPA (segundo patrón de rendimiento)

Lo que dicen las vistas (sección "Autoescalado"): HPA en los 6 servicios de lógica, mínimo 2, máximo 4, CPU al 70 %.

1. Instalar metrics-server. En kind necesita el argumento `--kubelet-insecure-tls`; en k3s ya viene instalado.
2. Un `HorizontalPodAutoscaler` (`autoscaling/v2`) por servicio: usuarios, subastas, billetera, catálogo, postpuja y notificaciones, con `minReplicas: 2`, `maxReplicas: 4` y CPU al 70 %. Los Deployments ya tienen `resources.requests.cpu`, que el HPA necesita para calcular el porcentaje.
3. Quitar `replicas: 2` de esos Deployments, para que el HPA mande.
4. Probarlo con la carga de k6 (3.3) y registrar con `kubectl get hpa -w` cómo sube y baja.

**Por decidir:** el HPA en `Pz_api_ag`. Todo el tráfico pasa por él y Node.js usa un solo núcleo por proceso, así que es candidato. Se decide con la prueba de carga: si `kubectl top pods` muestra el gateway cerca de 1 núcleo, se agrega y se actualizan las vistas. Si se agrega, tener en cuenta que al reducir copias se cortan los WebSockets del precio en vivo y los clientes deben reconectarse.

### 3.2 Réplica de las bases (Hot spare)

Hoy cada base tiene una sola copia, en `data-1` (`infra/k8s/base/datos.yaml`). Si cae `data-1`, cae el sistema. Las vistas dicen que `data-1` es la activa y `data-2` la pasiva.

**PostgreSQL (usuarios, subastas, billetera), con el operador CloudNativePG:**
1. Instalar el operador.
2. Reemplazar cada StatefulSet por un recurso `Cluster` de 2 instancias, una en `data-1` y otra en `data-2` (por la etiqueta `pujaz/rol: datos`, como los StatefulSets de hoy).
3. Bootstrap `initdb`: crea la base y corre los mismos scripts de semilla de hoy (`postInitApplicationSQLRefs` con los ConfigMaps de las migraciones). Como solo hay datos de semilla, no hay migración de datos.
4. La contraseña sale del Secret `pujaz-secretos`.
5. CloudNativePG crea el Service `<nombre>-rw`, que siempre apunta a la activa. Hay dos opciones: cambiar los `DATABASE_URL` a `pz-usuarios-db-rw`, etc., o mantener un Service con el nombre de hoy que seleccione la instancia activa (`cnpg.io/instanceRole: primary`).
6. Las vistas indican réplica síncrona preferida: confirma en los dos nodos y, si falta la copia, la activa sigue sola.

**MongoDB (catálogo, postpuja):** replica set. Con 2 miembros no hay cambio automático si cae uno, porque no queda mayoría: hace falta un árbitro en un tercer nodo.

**Redis (notificaciones):** principal en `data-1`, copia en `data-2` y Redis Sentinel (3 copias) para el cambio automático, como en las vistas.

**Prueba:** apagar `data-1` con tráfico (igual que `caida_nodo.py`, cambiando el nodo) y medir cuánto tarda la copia en quedar como activa y cuántas peticiones fallan.

Si no alcanza el tiempo, priorizar las PostgreSQL, que guardan el dinero y las pujas, y documentar Mongo y Redis como límite conocido.

### 3.3 Prueba de rendimiento del balanceador (k6)

1. Script base: `docs/lab6/performance_test.js`, con el mismo método de `docs/rendimiento/analisis.md`.
2. Eximir la IP de k6 en el WAF durante la prueba, como se hizo en ese análisis. Si no, se mide el límite del WAF y no el sistema.
3. Usar una ruta que pase por el balanceador: la query GraphQL `items` (gateway → balanceador → catálogo).
4. Comparar el tiempo de respuesta, el throughput y la rodilla, por ejemplo con 1 y con 2 réplicas por módulo, y luego con el HPA activo.
5. Repetirla en GCP una vez desplegado: esa es la medición que cuenta.

### 3.4 Escenario de interoperabilidad: recarga con una pasarela de pagos (sandbox)

**Estado:** implementado. La billetera habla con la pasarela por un puerto (`PasarelaPagos`) con dos adaptadores: **Rapyd** (por defecto) y **Wompi** (opcional, `PASARELA=wompi`). Wompi se dejó como secundario porque no se logró conectar con su sandbox, y PayU porque sus credenciales públicas de prueba ya no funcionan. El sandbox de Rapyd sí se probó: crear la página de pago, pagar con tarjeta y consultar el pago por su id, que devuelve `paid: true`, `CLO` y la referencia de Pujaz. Detalle en [interoperabilidad-pagos.md](interoperabilidad-pagos.md).

**Flujo:**
1. El usuario pide recargar un monto.
2. `Pz_billetera_cl` crea una recarga pendiente con una referencia única y abre el pago en la pasarela (`IniciarPago`). Devuelve solo la URL de la página de pago.
3. El usuario paga en la página de la pasarela y vuelve a `/billetera/recarga?ref=<referencia>`.
4. La billetera consulta el pago (`ConsultarPago`). Solo acredita si está aprobado, el pago es de esa recarga, el monto y la moneda coinciden y no se había acreditado. Si no, la rechaza con el motivo.
5. El gateway y el balanceador exponen las dos funciones: iniciar sin reintento y confirmar con reintento, porque es idempotente.

**Por qué consultar y no esperar el webhook:** el webhook necesita una URL pública. En local no la hay. En GCP se puede agregar.

**Falta:**
- Probarlo de punta a punta con el sistema arriba y las llaves de Rapyd en `.env` (`python3 infra/pruebas/recarga_pagos.py aprobada`).
- Confirmar si Rapyd acepta `localhost` como URL de regreso. Si no, se abre a mano `/billetera/recarga?ref=…`.
- Un proceso que revise solo las recargas que quedaron `PENDING` porque el usuario pagó y no volvió.

**Redacción del escenario (por hacer):** debe contarse desde una situación concreta del negocio, no como un intercambio genérico entre sistemas. La idea es esta: un postor quiere recargar su billetera con dinero real, a través de una pasarela de pagos externa, para poder pujar. El escenario tiene que dejar claro:
- Qué pasa cuando el pago se aprueba: el saldo aparece en la billetera una sola vez y el postor puede pujar con él.
- Qué pasa cuando el pago se rechaza o llega alterado: el saldo no cambia y el postor sabe por qué.
- Cómo se mide que se cumple.

#### Otras opciones de escenario

Si el equipo prefiere otro escenario, estas opciones también son intercambios con un sistema externo a partir de un momento real de la subasta. Ninguna está implementada. Antes de elegir, hay que confirmar que el proveedor ofrece un ambiente de pruebas gratuito.

| Escenario | Situación | Módulo | Sistema externo (ejemplos) | Dificultad |
|---|---|---|---|---|
| Envío de la pieza ganada | Al confirmarse la venta, Pujaz pide a una transportadora la guía de envío y luego consulta su estado. El ganador ve en sus entregas el número de guía y en qué va el paquete. | Postpuja | API de una transportadora o agregador de envíos | Media. Si no hay sandbox, se usa un simulador con el mismo contrato |
| Aviso al postor superado fuera de la app | Cuando a alguien le superan la puja, además del aviso en la app le llega un correo o un WhatsApp, para que pueda volver a pujar a tiempo aunque no tenga la app abierta. | Notificaciones | Servicio de correo o de mensajería con sandbox | Baja: ya existe el evento de puja superada; solo se agrega el envío |
| Factura electrónica del cobro | Al cobrar al ganador, Pujaz pide a un proveedor de facturación la factura electrónica del cobro y la guarda en el historial de la billetera. | Billetera | Proveedor de facturación electrónica | Alta: el formato de la factura tiene reglas legales (DIAN) |
| Iniciar sesión con una cuenta externa | El usuario entra a Pujaz con su cuenta de Google en lugar de crear una contraseña. Pujaz recibe y valida la identidad que envía Google. | Usuarios | Proveedor de identidad con OpenID Connect | Media: toca el gateway y la sesión del front |
| Casa de subastas aliada | Un sistema aliado consulta las subastas activas de Pujaz por una API pública con un formato acordado, para mostrarlas en su propio sitio. | Subastas (vía gateway) | Un cliente externo, simulado con un script | Baja, pero es el más débil: el sistema externo sería inventado |

**Criterio para elegir:** que el sistema externo sea real y tenga ambiente de pruebas, que se pueda demostrar en vivo, y que el resultado se vea en Pujaz (saldo, guía o aviso). La recarga con pasarela de pagos sigue siendo la que mejor cumple las tres condiciones. Le siguen el aviso fuera de la app, por lo poco que hay que cambiar, y el envío de la pieza, por lo cercano al negocio.

### 3.5 Despliegue en GCP

El Terraform de hoy (`infra/terraform/local`) crea el clúster en kind. Para GCP hace falta otro módulo (por ejemplo `infra/terraform/gcp`) con:
- La cuenta de servicio y el IAM para que Terraform cree los recursos.
- La red, las subredes y el firewall según la vista de despliegue.
- Las VMs con k3s.
- Artifact Registry y el push de las imágenes: en la nube no hay `kind load`.
- El balanceador de Google en lugar de HAProxy, revisando los dos nodos `app`.
- El estado de Terraform en un bucket de GCS, no en el repo.

Los manifiestos de `infra/k8s/base` se reutilizan tal cual; solo cambia la capa `local` por una de GCP (imágenes y Service de entrada).

**Seguridad:** `infra/.gitignore` ya ignora `*.tfvars`, las llaves JSON de cuentas de servicio y el estado. Ninguna llave ni contraseña va al repo.

**Por confirmar:** la cuota del proyecto en GCP, y si la versión de k3s que se instale soporta `trafficDistribution: PreferSameNode` (en local se probó con Kubernetes 1.37; en versiones anteriores puede no estar habilitado).

### 3.6 Vistas

1. Elegir la opción A o B de `docs/vistas/propuesta-2` para C&C y despliegue.
2. Ajustarla a lo construido:
   - Los microservicios no tienen Service: se llega a ellos por el balanceador.
   - La entrada local es HAProxy; en GCP, el balanceador de Google.
   - El HPA según lo que se decida en 3.1.
3. Descomposición: agregar la nota de que el balanceador se organiza por sus módulos (ver la vista de capas, sección 4.1.5).

## 4. Límites conocidos

- Una petición que ya iba en camino cuando cae un nodo puede fallar; el usuario la repite.
- El registro acepta latidos de cualquier Pod de la red interna. Faltan NetworkPolicies que lo limiten.
- Si los dos registros caen, el balanceador sigue con la última lista conocida; no ve réplicas nuevas hasta que un registro vuelva.
- Mientras no exista la réplica de las bases (3.2), la caída de `data-1` tumba el sistema.
