# Vista de Despliegue — Pujaz

## 1. Introducción

Pujaz tiene **20 componentes**, los mismos de la [vista de componentes y conectores](../../cc/vista-cc-broker.md):

- **19 se ejecutan como contenedores Docker** en el host, coordinados por el archivo raíz `docker-compose.yml`. Compose define sus imágenes o contextos de construcción, variables de entorno, subredes, volúmenes y dependencias de arranque.
- **`Pz_movil_fe` se ejecuta en el dispositivo Android** del usuario, como APK de Flutter.

El modelo describe un despliegue sobre un solo host Docker; no configura un clúster ni alta disponibilidad.

La vista se compone de dos diagramas complementarios:

| Diagrama | Qué muestra |
| --- | --- |
| [vista-despliegue-subredes.png](vista-despliegue-subredes.png) ([.drawio](vista-despliegue-subredes.drawio)) | Dónde se ejecuta cada componente: dispositivo, subred, contenedor, entorno de ejecución y puertos. |
| [red-segmentacion.png](red-segmentacion.png) ([.drawio](red-segmentacion.drawio)) | Las zonas de red y los únicos caminos permitidos entre ellas, con protocolo y puerto. |

## 2. Diagrama de despliegue

![Vista de despliegue de Pujaz por subredes](vista-despliegue-subredes.png)

A la izquierda están los componentes de software y a la derecha los nodos donde se ejecutan. Cada componente apunta a su entorno de ejecución con una flecha punteada `deployed_in`.

### Elementos

- **«device» Host · Docker Engine:** máquina física o virtual donde corren los 19 componentes contenerizados.
- **«network»:** cada recuadro punteado es una subred de Docker y agrupa los contenedores que pertenecen a ella. Cada componente pertenece a una sola subred.
- **«container»:** cada servicio de Compose. El color indica la zona:
  - Rojo: firewall de aplicaciones (`pz-waf-fw`).
  - Gris: proxies inversos (`pz-web-rp`, `pz-movil-rp`).
  - Azul: borde (`pz-web-fe`, `pz-api-ag`).
  - Verde: servicios lógicos y el worker de cierre.
  - Naranja: broker de eventos (`pz-eventos-mq`).
  - Amarillo: bases de datos.
- **«exec env»:** runtime o servidor que ejecuta el componente dentro del contenedor.
- **«device» Portátil externo:** equipo del usuario final; su entorno de ejecución es el navegador web. Ahí corre el bundle JavaScript que entrega `Pz_web_fe` (`Pz_web_fe (cliente)`); es parte de ese mismo componente, no uno adicional.
- **«device» Dispositivo móvil Android:** teléfono donde se instala la app (`Pz_movil_fe`), el componente número 20. Su entorno de ejecución es **Android (ART) + Flutter Engine**: el código Dart está compilado por adelantado (AOT) a código ARM nativo, el motor de Flutter (`libflutter.so`) lo ejecuta y dibuja la interfaz, y Android lanza la app como un proceso ART que da acceso a las APIs del sistema mediante platform channels.

### Puertos

- Una etiqueta sobre el borde del contenedor indica el puerto **externo**, publicado en el host.
- Una etiqueta junto al entorno de ejecución indica el puerto **interno** del contenedor.
- Si solo aparece un número, el puerto es interno y no se publica al host.

El único contenedor con puertos publicados es `pz-waf-fw` (`8080` web y `8081` móvil). Ningún otro servicio, incluidos RabbitMQ y las bases de datos, es alcanzable desde fuera del host. `pz-cierre-cl` no tiene puerto porque es un worker sin servidor HTTP.

## 3. Segmentación de red por zonas

![Segmentación de red de Pujaz por zonas](red-segmentacion.png)

Todas las subredes internas se declaran con `internal: true`, así que ninguna tiene salida a Internet por sí misma; la exposición se limita a los puertos publicados del WAF.

| Zona | Subred | Componentes | Responsabilidad |
| --- | --- | --- | --- |
| Perímetro | `perimetro` | `pz-waf-fw`, `pz-web-rp`, `pz-movil-rp` | Lo único expuesto. El WAF es la única entrada desde Internet; los proxies solo reciben del WAF. |
| Borde | `edge` | `pz-web-fe`, `pz-api-ag` | Front web (SSR) y gateway. Es la única puerta hacia la lógica. |
| Lógica | `backend` | `pz-usuarios-cl`, `pz-subastas-cl`, `pz-billetera-cl`, `pz-catalogo-cl`, `pz-postpuja-cl`, `pz-notificaciones-cl`, `pz-cierre-cl` | Microservicios. Solo el gateway entra; cada uno sale únicamente a su base y al broker. |
| Eventos | `eventos` | `pz-eventos-mq` | Broker. Solo llegan quienes publican o consumen eventos. |
| Datos | `datos-usuarios`, `datos-subastas`, `datos-billetera`, `datos-catalogo`, `datos-postpuja`, `datos-notificaciones` | Una base por subred | Cada base solo es alcanzable por su microservicio (database per service). |

### Caminos permitidos

Las flechas van de quien inicia la conexión a quien la recibe. Cualquier otra comunicación entre subredes queda bloqueada.

| Origen | Destino | Protocolo y puerto |
| --- | --- | --- |
| Internet (navegador y APK) | `pz-waf-fw` | HTTPS / WSS `:8080` web, `:8081` móvil |
| `pz-waf-fw` | `pz-web-rp`, `pz-movil-rp` | HTTP / WS `:80` (misma subred) |
| `pz-web-rp` | `pz-web-fe` | Páginas, HTTP `:3000` |
| `pz-web-rp`, `pz-movil-rp` | `pz-api-ag` | `/graphql`, HTTP / WS `:4000` |
| `pz-web-fe` | `pz-api-ag` | GraphQL SSR `:4000` (misma subred) |
| `pz-api-ag` | Servicios de `backend` | REST: usuarios `:8080`, subastas `:8081`, billetera `:8082`, catálogo, postpuja y notificaciones `:8000` |
| `pz-api-ag` | `pz-eventos-mq` | AMQP `:5672` (precio en vivo) |
| `pz-cierre-cl` | `pz-subastas-cl` | HTTP `:8081` (misma subred) |
| Usuarios, subastas, billetera, postpuja y notificaciones | `pz-eventos-mq` | AMQP `:5672` |
| Cada servicio `-cl` | Su base `-db` | PostgreSQL `:5432`, MongoDB `:27017` o Redis `:6379` |

**Implementación en Docker:** Docker no enruta entre redes por sí solo. Para que un camino cruce de una subred a otra, el contenedor que inicia la conexión se conecta también a la red de destino; así está definido hoy el `docker-compose.yml`.

## 4. Componentes y despliegue

| Contenedor | Subred | Puertos | Entorno de ejecución | Volumen persistente | Descripción |
| --- | --- | --- | --- | --- | --- |
| `pz-waf-fw` | `perimetro` | Host `8080 → 8080`, `8081 → 8081` (TLS) | Nginx (stable-alpine) | Ninguno; listas de IP y certificados montados en solo lectura | Firewall de aplicaciones: termina TLS y filtra el tráfico antes de los proxies. |
| `pz-web-rp` | `perimetro` | Interno `80` | Nginx (stable-alpine) | Ninguno; plantilla montada en solo lectura | Proxy inverso web: `/` al front y `/graphql` al gateway. |
| `pz-movil-rp` | `perimetro` | Interno `80` | Nginx (stable-alpine) | Ninguno; plantilla montada en solo lectura | Proxy inverso móvil: `/graphql` al gateway. |
| `pz-web-fe` | `edge` | Interno `3000` | Node.js 22 (Next.js) | Ninguno | Frontend web con renderizado en servidor. |
| `pz-api-ag` | `edge` | Interno `4000` | Node.js 22 | Ninguno | API Gateway GraphQL: consultas, mutaciones y suscripciones del precio en vivo. |
| `pz-usuarios-cl` | `backend` | Interno `8080` | Java 17 JRE (Eclipse Temurin) | Ninguno | Servicio de usuarios (Spring Boot). |
| `pz-subastas-cl` | `backend` | Interno `8081` | Alpine Linux (binario Go) | Ninguno | Servicio de subastas y pujas. |
| `pz-billetera-cl` | `backend` | Interno `8082` | Alpine Linux (binario Go) | Ninguno | Servicio de billetera. |
| `pz-catalogo-cl` | `backend` | Interno `8000` | Python 3.11 + Uvicorn | Ninguno | Servicio de catálogo de lotes. |
| `pz-postpuja-cl` | `backend` | Interno `8000` | Python 3.11 + Uvicorn | Ninguno | Servicio de procesamiento posterior a la puja. |
| `pz-notificaciones-cl` | `backend` | Interno `8000` | Python 3.11 + Uvicorn | Ninguno | Consume eventos, guarda avisos por usuario y los ofrece por REST. |
| `pz-cierre-cl` | `backend` | Ninguno | Alpine Linux (binario Go) | Ninguno | Worker que solicita periódicamente el cierre de subastas vencidas. |
| `pz-eventos-mq` | `eventos` | Interno `5672` | RabbitMQ Server 3 (management) | `eventos_data` | Broker de eventos. |
| `pz-usuarios-db` | `datos-usuarios` | Interno `5432` | PostgreSQL Server 15 | `usuarios_data` | Base de usuarios. |
| `pz-subastas-db` | `datos-subastas` | Interno `5432` | PostgreSQL Server 15 | `subastas_data` | Base de subastas. |
| `pz-billetera-db` | `datos-billetera` | Interno `5432` | PostgreSQL Server 15 | `billetera_data` | Base de billetera. |
| `pz-catalogo-db` | `datos-catalogo` | Interno `27017` | MongoDB Server 6 | `mongo_data` | Base de catálogo. |
| `pz-postpuja-db` | `datos-postpuja` | Interno `27017` | MongoDB Server 6 | `postpuja_data` | Base de postpuja. |
| `pz-notificaciones-db` | `datos-notificaciones` | Interno `6379` | Redis Server | `notificaciones_data` | Avisos de notificaciones (persistencia AOF). |

Los siete volúmenes nombrados conservan los datos al recrear los contenedores, mientras no se eliminen explícitamente; no sustituyen una política de copias de seguridad. Las bases PostgreSQL montan scripts de esquema y datos iniciales que solo se ejecutan al inicializar un volumen vacío.

### Salud y orden de arranque

Compose usa `depends_on` con `condition: service_healthy`, de modo que cada servicio arranca cuando sus dependencias pasan su healthcheck. El orden va de adentro hacia afuera:

1. Bases de datos y RabbitMQ.
2. Servicios lógicos (cada uno espera su base y, si aplica, el broker; subastas espera además billetera y notificaciones).
3. Worker de cierre (espera subastas) y gateway (espera usuarios, subastas, billetera, catálogo, postpuja y el broker).
4. Front web (espera el gateway).
5. Proxies inversos (esperan front y gateway).
6. WAF (espera los dos proxies).

Todos los servicios tienen healthcheck salvo `pz-cierre-cl`, que no expone servidor. El healthcheck del WAF solo escucha en loopback (`127.0.0.1:8090`), sin abrir una entrada alternativa. `pz-waf-fw`, `pz-notificaciones-cl` y `pz-cierre-cl` usan `restart: unless-stopped`.

## 5. Patrones aplicados

### Firewall de aplicaciones en el perímetro

`pz-waf-fw` es el único punto expuesto. Termina TLS (1.2 y 1.3) con el certificado montado y reenvía en HTTP interno a los proxies. Antes de reenviar aplica:

- Listas de IP bloqueadas y confiables, recargables sin reconstruir la imagen.
- Límites de frecuencia por IP (API GraphQL y páginas por separado) y de conexiones simultáneas, con respuesta `429`.
- Filtros por método HTTP, herramientas de escaneo conocidas, firmas de ataque en la URL (recorrido de directorios, inyección SQL, XSS) y archivos ocultos.

### Proxy inverso por canal

Cada canal tiene su propio proxy: `pz-web-rp` para el navegador y `pz-movil-rp` para la app. El WAF los separa por puerto (`8080` y `8081`), así que las reglas de enrutamiento de un canal no afectan al otro.

### Gateway Routing / Aggregation

`pz-api-ag` ofrece una única interfaz GraphQL a los clientes y es la única puerta hacia la zona lógica. Traduce las operaciones a llamadas REST a los microservicios y usa el broker para el precio en vivo.

### Pub/Sub asíncrono

RabbitMQ desacopla productores y consumidores. Solo los componentes que publican o consumen eventos llegan a la subred `eventos`.

### Database per service y segmentación por zonas

Cada base vive en su propia subred y solo la alcanza su microservicio. Las zonas se ordenan de afuera hacia adentro (perímetro → borde → lógica → datos), y cada una solo recibe conexiones de la zona anterior por los caminos de la sección 3. La segmentación reduce la superficie de ataque, pero no reemplaza la autenticación ni la autorización entre servicios.
