# Propuesta 2

Las dos opciones describen el mismo sistema. Solo cambia dónde se dibujan los elementos de Kubernetes (HPA, metrics-server, kubelet, API y operador CloudNativePG).

| Carpeta | Vista C&C | Vista de despliegue |
|---|---|---|
| [opcion-A-kubernetes-en-cc](opcion-A-kubernetes-en-cc/) | Con Kubernetes, como externo | Kubernetes solo en notas |
| [opcion-B-kubernetes-en-despliegue](opcion-B-kubernetes-en-despliegue/) | Solo el sistema | Con Kubernetes dibujado |
| [anterior](anterior/) | Versiones iniciales | Versiones iniciales |

Cada opción tiene dos C&C: `vista-cc-propuesta-2`, con las copias de las bases dibujadas, y `vista-cc-propuesta-2-replicas`, con las réplicas solapadas detrás.

La carpeta [capas](capas/) tiene la vista de capas completa con los componentes nuevos del Prototipo 4 (balanceador, registro y latido) en el tier nuevo Distribución: [vista-capas-propuesta-2.md](capas/vista-capas-propuesta-2.md).
