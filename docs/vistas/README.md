# Vistas de arquitectura de Pujaz

## Vistas finales (Prototipo 4)

| Vista | Archivos | Autora | Qué muestra |
| --- | --- | --- | --- |
| Componentes y conectores | [cc/vista-cc-broker.md](cc/vista-cc-broker.md) | dasayo | Los 20 componentes y sus conectores, con el broker de eventos. |
| Despliegue (EKS) | [despliegue/](despliegue/) | Catalina | Pujaz en AWS: región us-east-1, VPC con una subred y una zona, NLB con IP elástica y el nombre `pujaz.duckdns.org` (puertos 443/8080 para la web y 8443/8081 para la app), clúster Amazon EKS con 4 nodos (par de aplicación activo-activo y par de datos activo-pasivo), discos EBS gp3 y Amazon ECR. |
| Descomposición funcional | [descomposicion/vista-descomposicion-funcional.md](descomposicion/vista-descomposicion-funcional.md) | Catalina | Módulos, submódulos y funciones. Billetera suma el submódulo de recargas con pasarela de pagos. |
| Capas | [capas/vista-capas-propuesta-2.md](capas/vista-capas-propuesta-2.md) | Catalina | Capas con balanceador, registro y latido. `Pz_billetera_cl` suma el flujo de recarga con la pasarela (puerto y adaptadores Rapyd / Wompi). |

Cada vista tiene su `.drawio` editable y su `.png` en la misma carpeta. Los PNG de despliegue, descomposición y capas están exportados al doble de resolución (escala 2) para que se lean sin perder nitidez al hacer zoom.

La fuente del escenario de interoperabilidad es [interoperabilidad-pagos.md](../entrega-p4/interoperabilidad-pagos.md), y la de la vista de despliegue, [orientacion-vista-despliegue-aws.md](../entrega-p4/orientacion-vista-despliegue-aws.md).

## Vistas anteriores

Quedan en [anteriores/](anteriores/) como historia del proyecto. Las finales las reemplazan.

| Vista | Archivos | Autor |
| --- | --- | --- |
| Capas (P3) | [anteriores/capas/vista-capas.md](anteriores/capas/vista-capas.md) | dasayo |
| Descomposición funcional (P3) | [anteriores/descomposicion/vista-descomposicion-funcional.md](anteriores/descomposicion/vista-descomposicion-funcional.md) | dasayo |
| Despliegue por subredes y segmentación (P3) | [anteriores/despliegue/vista-despliegue-dasayo.md](anteriores/despliegue/vista-despliegue-dasayo.md) | dasayo |
| Despliegue (borrador del 21-nov) | [anteriores/despliegue/vista-despliegue-yeiner-2026-11-21.png](anteriores/despliegue/vista-despliegue-yeiner-2026-11-21.png) | Yeiner |
| Propuesta 2 (opciones A y B con Kubernetes) | [anteriores/propuesta-2/README.md](anteriores/propuesta-2/README.md) | — |
| Clúster autoadaptativo | [anteriores/propuesta-cluster-autoadaptativo/propuesta-cluster-autoadaptativo.md](anteriores/propuesta-cluster-autoadaptativo/propuesta-cluster-autoadaptativo.md) | — |

La vista C&C anterior (Heider) está en [historico/](../historico/README.md).
