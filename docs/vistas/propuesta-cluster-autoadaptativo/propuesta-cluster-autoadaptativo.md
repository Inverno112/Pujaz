# Propuesta: cluster y capacidad autoadaptativa · Pujaz

Esta propuesta lleva Pujaz de Docker Compose a un cluster k3s de cuatro nodos y le agrega un ciclo propio (MAPE-K) que ajusta las réplicas de los servicios según la carga. No reemplaza las vistas oficiales.

## Vista de Componentes y Conectores

![Vista C&C](vista-cc-cluster-autoadaptativo.png)

*Editable: [vista-cc-cluster-autoadaptativo.drawio](vista-cc-cluster-autoadaptativo.drawio).*

Se conservan los 20 componentes actuales y se agregan cinco, todos propios:

| Componente | Responsabilidad |
|---|---|
| `Pz_entrada_lb` | Balanceador de entrada. Recibe el tráfico cifrado y lo pasa al WAF del nodo activo sin abrir el TLS. |
| `Pz_balanceador_lb` | Balanceador interno. Consulta el registro y reparte HTTP, GraphQL y WebSocket entre las réplicas vivas. |
| `Pz_registro_sd` | Registro de servicios. Sabe qué réplicas están vivas: si una deja de enviar latidos, la retira. |
| `Pz_metricas_sc` | Sidecar de cada servicio lógico y del Gateway. Recibe la petición, la pasa por localhost y mide latencia p95, peticiones en curso y errores. Envía latidos al registro. |
| `Pz_autoescalador_as` | Ciclo MAPE-K que decide y aplica el número de réplicas. |

Llevan sidecar `Pz_api_ag` y los seis servicios lógicos. `Pz_cierre_cl` no lo lleva, porque no recibe peticiones.

### Ciclo MAPE-K

1. **Monitor:** pide al registro las réplicas vivas, lee `/metrics` de cada sidecar y obtiene la CPU de la API de Kubernetes.
2. **Analizador:** hay saturación si la latencia p95 supera el umbral **y** además son altas las peticiones en curso o la CPU. La latencia sola no basta: puede venir de la base de datos.
3. **Planificador:** calcula las réplicas objetivo, mínimo 2 en total (una en el nodo activo y una en el pasivo) y hasta el máximo del componente; las adicionales van al nodo activo, con una espera entre decisiones para no oscilar.
4. **Ejecutor:** cambia `replicas` con el subrecurso `scale` del Deployment.
5. **Conocimiento:** umbrales, máximos, esperas e historial de decisiones.

### Conectores nuevos o modificados

| Origen | Destino | Conector |
|---|---|---|
| Navegador web, `Pz_movil_fe` | `Pz_entrada_lb` | HTTPS / WSS |
| `Pz_entrada_lb` | `Pz_waf_fw` | TCP (HTTPS / WSS sin descifrar) |
| `Pz_web_rp`, `Pz_movil_rp` | `Pz_balanceador_lb` | GraphQL · HTTP / WS |
| `Pz_web_fe` | `Pz_balanceador_lb` | GraphQL · HTTP |
| `Pz_api_ag`, `Pz_cierre_cl` | `Pz_balanceador_lb` | HTTP / REST |
| `Pz_balanceador_lb` | Sidecar de `Pz_api_ag` | GraphQL · HTTP / WS |
| `Pz_balanceador_lb` | Sidecar de cada servicio lógico | HTTP / REST |
| `Pz_metricas_sc` | Su componente | HTTP por localhost (WS en `Pz_api_ag`) |
| `Pz_metricas_sc` | `Pz_registro_sd` | HTTP · latido |
| `Pz_balanceador_lb`, Monitor | `Pz_registro_sd` | HTTP / REST · consulta de réplicas |
| Monitor | `Pz_metricas_sc` | HTTP · `GET /metrics` |
| Monitor | API de Kubernetes (externo) | HTTPS · `GET metrics.k8s.io` |
| Ejecutor | API de Kubernetes (externo) | HTTPS / REST · `PATCH` sobre `scale` |

Los conectores AMQP y db_connector no cambian.

## Vista de Despliegue

![Vista de despliegue](vista-despliegue-cluster-autoadaptativo.png)

*Editable: [vista-despliegue-cluster-autoadaptativo.drawio](vista-despliegue-cluster-autoadaptativo.drawio).*

El patrón es *Cluster in pairs* activo-pasivo. En el centro de la vista están los elementos de software; `deployed_in` los une con su entorno de ejecución en el nodo activo y en el pasivo. Cada pod contiene sus contenedores: los que llevan sidecar tienen dos.

- **Par de aplicación:** app-1 es el activo y atiende todo el tráfico. app-2 es el pasivo: tiene los mismos pods iniciados, pero no recibe peticiones hasta que app-1 cae.
- **Entrada:** una IP pública reservada apunta al `Pz_entrada_lb` del nodo activo. Si app-1 cae, la toma app-2.
- **Par de datos:** data-1 tiene la principal de cada base y data-2 su réplica *warm spare*, que recibe los cambios, no atiende peticiones y se promueve si falla la principal. El taint impide que el par reciba componentes de aplicación.
- **PostgreSQL:** replicación sincrónica (RPO = 0) con CloudNativePG. Los servicios usan el servicio `-rw` de su base.
- **MongoDB:** un replica set por base, con árbitro en app-1. La replicación es asíncrona, igual que la de Redis.
- **RabbitMQ:** tres miembros con colas de quórum, en data-1, data-2 y app-1. Si cae uno, los otros dos conservan la mayoría y los mensajes.
- **Plano de control:** k3s servidor con etcd en app-1, app-2 y data-1. Si cae cualquier nodo, queda mayoría.

## Trazabilidad: componente → nodo

| Componente | Activo | Pasivo |
|---|---|---|
| `Pz_movil_fe` | Dispositivo Android (fuera del cluster) | — |
| `Pz_entrada_lb` | app-1 | app-2 |
| `Pz_waf_fw` | app-1 | app-2 |
| `Pz_web_rp` | app-1 | app-2 |
| `Pz_movil_rp` | app-1 | app-2 |
| `Pz_web_fe` | app-1 | app-2 |
| `Pz_balanceador_lb` | app-1 | app-2 |
| `Pz_registro_sd` | app-1 | app-2 |
| `Pz_api_ag` | app-1 (1..N) | app-2 |
| `Pz_usuarios_cl` | app-1 (1..N) | app-2 |
| `Pz_subastas_cl` | app-1 (1..N) | app-2 |
| `Pz_billetera_cl` | app-1 (1..N) | app-2 |
| `Pz_catalogo_cl` | app-1 (1..N) | app-2 |
| `Pz_postpuja_cl` | app-1 (1..N) | app-2 |
| `Pz_notificaciones_cl` | app-1 (1..N) | app-2 |
| `Pz_metricas_sc` | app-1 (uno por réplica) | app-2 |
| `Pz_cierre_cl` | app-1 | app-2 |
| `Pz_autoescalador_as` | app-1 (con sus cinco partes) | app-2 |
| `Pz_usuarios_db` | data-1 (principal) | data-2 (warm spare) |
| `Pz_subastas_db` | data-1 (principal) | data-2 (warm spare) |
| `Pz_billetera_db` | data-1 (principal) | data-2 (warm spare) |
| `Pz_catalogo_db` | data-1 (principal) · árbitro en app-1 | data-2 (warm spare) |
| `Pz_postpuja_db` | data-1 (principal) · árbitro en app-1 | data-2 (warm spare) |
| `Pz_notificaciones_db` | data-1 (principal) | data-2 (warm spare) |
| `Pz_eventos_mq` | data-1 · data-2 · app-1 (quórum, los tres activos) | — |

## Cambios frente a la especificación inicial

- **Balanceadores y descubrimiento propios:** `Pz_entrada_lb` reemplaza al balanceador de Oracle. Se agregan `Pz_balanceador_lb` y `Pz_registro_sd`.
- **Par de aplicación activo-pasivo,** en lugar de activo-activo.
- **Bases como warm spare,** cada una con su propia réplica.
- **RabbitMQ con tres miembros,** para no perder el broker si cae un nodo.
- **Sidecar en todos los servicios lógicos,** no solo en los críticos.
- **Sin Prometheus:** el Monitor lee los sidecars directamente, con la lista de réplicas del registro.
- **Sin Redis pub/sub:** cada réplica de `Pz_api_ag` ya recibe todos los `PrecioActualizado` por su propia cola de RabbitMQ.

## Supuestos

1. El nodo pasivo toma la IP pública reservada con una llamada a la API de Oracle.
2. Las instancias pasivas de `Pz_cierre_cl`, `Pz_autoescalador_as` y los consumidores de eventos no actúan hasta activarse. Hoy el código no distingue activo de pasivo: hay que agregarlo.
3. El balanceador interno y el registro se ubican por un Service de Kubernetes. El registro guarda su lista en memoria.
4. `Pz_entrada_lb` informa al WAF la IP del cliente (protocolo PROXY), que el WAF usa para limitar la frecuencia.
5. Los componentes nuevos se escriben en Go. Sus puertos están por definir.
6. La latencia p95 no incluye las conexiones WebSocket, que duran minutos.
7. La CPU se lee del metrics-server de k3s. El historial del autoescalador está en memoria y se pierde si se reinicia.
8. La réplica de Redis se promueve manualmente.
9. Las colas durables se vuelven a declarar como colas de quórum, lo que exige un cambio en cada consumidor. La cola temporal de `Pz_api_ag` no cambia.

## Riesgos conocidos

- **El código aún puede perder eventos.** `Pz_subastas_cl` no reintenta una publicación fallida, y ni este servicio ni `Pz_billetera_cl` se reconectan al broker. Además de los tres miembros, hacen falta un *outbox* y reconexión automática.
- **Si cae data-2, se detienen las pujas.** Con una sola réplica, RPO = 0 obliga a PostgreSQL a rechazar escrituras hasta que vuelva.
- **La capacidad es ajustada.** app-1 atiende todo el tráfico, las réplicas adicionales y k3s con un solo núcleo. Los máximos deben fijarse con pruebas de carga.
