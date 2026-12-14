# 4. Vista de despliegue (GKE)

![Vista de despliegue](vista-despliegue-propuesta-2.png)

*Editable: [vista-despliegue-propuesta-2.drawio](vista-despliegue-propuesta-2.drawio).*

## Infraestructura

- **«región» Google Cloud** → cluster GKE Standard zonal con 4 nodos «device» `e2-standard-2` (2 vCPU, 8 GB), en 2 pares (*cluster in pairs*). Namespace `pujaz`.
- **Par de aplicación, activo-activo:** `app-1` y `app-2` (`role=app`). Los dos nodos corren copias de los componentes de aplicación y los dos atienden tráfico. La excepción es `Pz_cierre_cl`, que tiene una sola réplica.
- **Par de datos, activo-pasivo:** `data-1` (activo: lee y escribe) y `data-2` (pasivo: copia y atiende solo lecturas), con `role=data` y taint `role=data:NoSchedule` para que no reciban componentes de aplicación. Si cae el activo, el pasivo toma su lugar.
- **Tercer miembro:** `app-1` aloja un miembro de RabbitMQ, los árbitros de MongoDB y un Sentinel de Redis. Con tres votos, la caída de un nodo no hace perder la mayoría.
- **Entrada:** Service tipo LoadBalancer con IP externa → Pods de `Pz_waf_fw` en `app-1` y `app-2`.

## Qué corre y cuántas copias

| Elemento | Tipo Kubernetes | Réplicas y nodo | Entorno de ejecución |
|---|---|---|---|
| `Pz_waf_fw` | Deployment | 2 (`app-1` y `app-2`) | Nginx + ModSecurity |
| `Pz_web_rp`, `Pz_movil_rp` | Deployment | 2 cada uno (`app-1` y `app-2`) | Nginx (stable-alpine) |
| `Pz_web_fe` | Deployment | 2 (`app-1` y `app-2`) | Node.js 22 (Next.js) |
| `Pz_api_ag` | Deployment | 2 (`app-1` y `app-2`) | Node.js 22 |
| `Pz_balanceador_lb` | Deployment | 2 (`app-1` y `app-2`) | Alpine Linux (binario Go) |
| `Pz_registro_sd` | Deployment | 2, ambas activas (`app-1` y `app-2`) | Alpine Linux (binario Go) |
| `Pz_usuarios_cl` + `Pz_latido_sc` | Deployment + HPA | 2..4 entre `app-1` y `app-2` | Java 17 (Temurin) + binario Go |
| `Pz_subastas_cl`, `Pz_billetera_cl` + `Pz_latido_sc` | Deployment + HPA | 2..4 entre `app-1` y `app-2` | Alpine Linux (binario Go) + binario Go |
| `Pz_catalogo_cl`, `Pz_postpuja_cl`, `Pz_notificaciones_cl` + `Pz_latido_sc` | Deployment + HPA | 2..4 entre `app-1` y `app-2` | Python 3.11 + Uvicorn + binario Go |
| `Pz_cierre_cl` | Deployment | 1 (en `app-2`; si cae, se recrea en `app-1`) | Alpine Linux (binario Go) |
| `Pz_usuarios_db`, `Pz_subastas_db`, `Pz_billetera_db` | CloudNativePG | Activa en `data-1`, pasiva en `data-2` | PostgreSQL 15 |
| `Pz_catalogo_db`, `Pz_postpuja_db` | StatefulSet (replica set) | Activa en `data-1`, pasiva en `data-2`, árbitro en `app-1` | MongoDB 6 |
| `Pz_notificaciones_db` | StatefulSet + Deployment (Sentinel) | Principal en `data-1`, copia en `data-2`; Sentinel en `data-1`, `data-2` y `app-1` | Redis + Redis Sentinel |
| `Pz_eventos_mq` | StatefulSet | 3 (`data-1`, `data-2` y `app-1`), con colas de quórum | RabbitMQ 3 |

## Configuración

- **Autoescalado:** HPA en los 6 servicios de lógica: mín. 2, máx. 4, CPU al 70 %.
- **Reparto:** `topologySpreadConstraints` separa las réplicas entre `app-1` y `app-2`, para que apagar un nodo no tumbe todas las copias de un componente.
- **Salud:** `livenessProbe` y `readinessProbe` en todos los contenedores.
- **Registro de servicios:** cada `Pz_latido_sc` manda su latido a las dos réplicas de `Pz_registro_sd`, así que ambas tienen la misma lista. `Pz_balanceador_lb` consulta una y, si no responde, la otra. Al arrancar, un registro espera 15 s de latidos antes de responder consultas.
- **Reubicación:** `tolerationSeconds: 30` en los Pods de `app-1` que deben recrearse en `app-2`.

## Plataforma de Kubernetes

Estos elementos no son componentes de Pujaz: son de la plataforma o se instalan en ella.

| Elemento | Qué hace |
|---|---|
| HPA | Pide más réplicas de los 6 servicios de lógica si la CPU pasa del 70 % |
| metrics-server | Mide la CPU que consulta el HPA |
| API de Kubernetes | Crea o borra las réplicas |
| kubelet | Uno por nodo: revisa la salud de los contenedores y reinicia el que falla |
| Operador CloudNativePG | Vigila las bases PostgreSQL y activa la copia si cae la activa |

## Replicación y cambio de activo

| Base | Copia | Lecturas en el pasivo | Quién hace el cambio |
|---|---|---|---|
| PostgreSQL | Streaming síncrono preferido: confirma en ambos nodos; si falta la copia, el activo sigue solo | Sí | Operador CloudNativePG |
| MongoDB | Asíncrona | Sí | Votación del replica set |
| Redis | Asíncrona | No | Redis Sentinel |

Los nodos se turnan el papel de activo:

| Momento | `data-1` | `data-2` |
|---|---|---|
| Normal | Lee y escribe | Copia, solo lectura |
| Cae `data-1` | Caído | Lee y escribe |
| Vuelve `data-1` | Copia, solo lectura | Lee y escribe |
| Cae `data-2` | Lee y escribe | Caído |

La copia puede ir un poco atrasada. Por eso los listados y el historial se leen del pasivo, y el saldo y el precio al pujar, del activo.

## Redes

Cada componente pertenece a una sola red, aplicada con NetworkPolicies de Kubernetes. Todo el tráfico entre Pods está bloqueado, salvo los caminos del diagrama y las consultas DNS.

| Zona | Red | Componentes | Quién puede entrar |
|---|---|---|---|
| Perímetro | `perimetro` | `Pz_waf_fw`, `Pz_web_rp`, `Pz_movil_rp` | El Load Balancer, solo al WAF; el WAF, a los proxies |
| Borde | `edge` | `Pz_web_fe`, `Pz_api_ag` | Los proxies; `Pz_web_fe` a `Pz_api_ag` |
| Lógica | `backend` | `Pz_balanceador_lb`, `Pz_registro_sd`, los 6 servicios con su `Pz_latido_sc`, `Pz_cierre_cl` | `Pz_api_ag`, solo al balanceador |
| Eventos | `eventos` | `Pz_eventos_mq` | `Pz_api_ag` y los servicios, menos `Pz_catalogo_cl`; sus propios miembros entre sí |
| Datos | `datos-*` (una por base) | Cada base, su copia y su árbitro o Sentinel | Su servicio, los miembros de la misma base y, en PostgreSQL, el operador CloudNativePG |

El cluster se crea con GKE Dataplane V2 (`--enable-dataplane-v2`) para que las NetworkPolicies se apliquen.

## Alcance ante fallos

El sistema está diseñado para tolerar la caída de cualquier nodo, uno a la vez.

| Cae | Efecto esperado | Recuperación |
|---|---|---|
| `app-1` o `app-2` | El otro nodo atiende todo | Automática |
| `data-2` (pasivo) | El activo sigue solo | Automática |
| `data-1` (activo) | Corte corto de escrituras | Automática: `data-2` pasa a activo |
| `app-1` y un nodo de datos | Se pierde la mayoría: RabbitMQ se detiene y MongoDB queda en solo lectura | Al recrearse el tercer miembro en `app-2` |
| `app-1` y `app-2` | Cae la página; los datos se conservan | Al volver un nodo |
| `data-1` y `data-2` | Caen todas las bases; los discos se conservan | Al volver los nodos, con revisión manual |
