# Vista de despliegue: de GCP (GKE) a AWS (EKS)

Orientación para actualizar la vista de despliegue de la propuesta 2 (`docs/vistas/propuesta-2/opcion-*/vista-despliegue-propuesta-2.md`) a lo que quedó construido en AWS.

## Por qué el cambio

En GCP no se pudo pagar con créditos: los de prueba ya estaban vencidos, Google rechazó crear una cuenta de facturación nueva y los créditos de la compañera no aparecieron en ninguna cuenta de facturación. En AWS sí había créditos. El detalle está en `docs/despliegue.md`, sección "Por qué AWS y no GCP" (PR #66).

**Lo de adentro del clúster no cambia:** los 4 nodos en pares, qué corre en cada uno, las réplicas, el HPA, la copia de las bases, el cambio de activo y el alcance ante fallos. Solo cambia la parte de la nube.

## Qué cambiar en el diagrama y en el texto

| En la vista dice (GCP) | Debe decir (AWS) |
|---|---|
| Título "Vista de despliegue (GKE)" | "Vista de despliegue (EKS)" |
| «región» Google Cloud | «región» AWS `us-east-1` (Virginia del Norte) |
| Clúster GKE Standard zonal | Clúster **Amazon EKS** (Kubernetes 1.37). El plano de control lo administra AWS. |
| Nodos `e2-standard-2` (2 vCPU, 8 GB) | Nodos EC2 **`m7i-flex.large`** (2 vCPU, 8 GB, el mismo tamaño). Un grupo de nodos por cada nodo: `app-1`, `app-2`, `data-1`, `data-2`. |
| Service LoadBalancer con IP externa | **Network Load Balancer (NLB) de AWS** con una **IP elástica fija** (`44.194.227.233`), puertos 8080 (web) y 8081 (API de la app móvil), hacia los Pods de `Pz_waf_fw` en `app-1` y `app-2`. |
| (no aparecía) | **VPC** `10.20.0.0/16`. Los 4 nodos van en **una sola subred pública** `10.20.0.0/20`, en **una sola zona de disponibilidad**, porque los discos de las bases (EBS) quedan atados a una zona. |
| (no aparecía) | **Discos EBS gp3** como volúmenes persistentes de las bases y de RabbitMQ. |
| (no aparecía) | **Amazon ECR**: registro de donde los nodos bajan las 13 imágenes de Pujaz. Va como un nodo externo con una flecha a los nodos. |
| "GKE Dataplane V2 para que las NetworkPolicies se apliquen" | Ver la sección "NetworkPolicies" más abajo. |

## Lo que se queda igual

- El namespace `pujaz`.
- `app-1` y `app-2` con rol `app`, activo-activo.
- `data-1` y `data-2` con rol `data` y el taint `role=data:NoSchedule`, activo-pasivo.
- `app-1` como tercer miembro: RabbitMQ, los árbitros de MongoDB y un Sentinel de Redis.
- Las tablas "Qué corre y cuántas copias", "Replicación y cambio de activo" y "Alcance ante fallos".
- La tabla "Plataforma de Kubernetes". Allí solo se aclara que metrics-server y el driver de discos EBS son complementos de EKS.

## Lo que no va en la vista

- **El nodo `carga`.** Es una máquina que solo se prende durante la prueba de rendimiento para correr k6, y después se apaga. No es parte del sistema. Si se quiere, se menciona en una nota de pruebas, no en el diagrama.
- Las cuentas, los identificadores de AWS y los costos.

## NetworkPolicies

La segmentación por zonas del P3 se mantiene en el P4 con NetworkPolicies (`infra/k8s/base/redes.yaml`), aplicadas en EKS con el agente de políticas del complemento VPC CNI (`enableNetworkPolicy`):

- Una regla base bloquea toda conexión de entrada a los Pods de `pujaz`.
- Una regla por cada camino permitido: los del P3 más los del P4 (balanceador, registro y copias de las bases).
- Solo se filtra la entrada, así que el DNS y la salida de la billetera a Rapyd siguen libres.

En la vista, cambiar "GKE Dataplane V2 (`--enable-dataplane-v2`)" por "agente de políticas de red del VPC CNI de EKS". La tabla de redes queda como está, con estos ajustes del P4:

| Destino | Quién puede entrar |
|---|---|
| `Pz_balanceador_lb` | `Pz_api_ag` y `Pz_cierre_cl` |
| Los 6 microservicios | Solo `Pz_balanceador_lb` (el gateway ya no llega directo) |
| `Pz_registro_sd` | Los latidos de los microservicios y `Pz_balanceador_lb` |
| Cada base | Su servicio, los otros miembros de esa base (copia, árbitro o Sentinel) y, en PostgreSQL, el operador CloudNativePG |

Comprobado en EKS: desde un Pod cualquiera del namespace, las bases, RabbitMQ, el balanceador, el registro y el gateway quedan bloqueados; la web, el inicio de sesión y las copias de las bases siguen funcionando.

## Agregar en "Alcance ante fallos"

| Cae | Efecto esperado | Recuperación |
|---|---|---|
| La zona de disponibilidad completa de AWS | Cae todo el sistema, porque los 4 nodos están en la misma zona | Al volver la zona; los discos se conservan |

Lo que se tolera sigue siendo la caída de un nodo, uno a la vez.
