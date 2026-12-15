# Vistas del Prototipo 4 (propuesta de Catalina)

Copia aparte para que el equipo las revise. **No reemplaza** las vistas de `docs/vistas/descomposicion/`, `docs/vistas/propuesta-2/` ni ninguna otra.

| Vista | Archivos | Qué cambia frente a lo que ya está en el repo |
|---|---|---|
| Despliegue (EKS) | [`despliegue/`](despliegue/) | Versión condensada de la vista de despliegue de la propuesta 2, pasada a AWS según la orientación de Alejo: región us-east-1, VPC 10.20.0.0/16 con una subred y una zona, clúster Amazon EKS (Kubernetes 1.37), NLB con IP elástica, nodos EC2 m7i-flex.large (un grupo de nodos por nodo), discos EBS gp3 y Amazon ECR. Lo de adentro del clúster no cambia. |
| Descomposición | [`descomposicion/`](descomposicion/) | Billetera suma el submódulo **Recargas con pasarela de pagos**: *Iniciar recarga con tarjeta* y *Confirmar recarga con tarjeta* (los mismos nombres que usa `Pz_balanceador_lb`). Nota de que el balanceador se organiza por estos módulos. |
| Capas | [`capas/`](capas/) | Sobre la vista de capas de la propuesta 2: `Pz_billetera_cl` suma el flujo de la recarga con pasarela (Endpoints de recargas → Reglas de la recarga → Puerto de la pasarela → Adaptadores Rapyd / Wompi), el repositorio de recargas, y la pasarela de pagos «externo» en el tier Datos. Sección nueva 4.5 en el `.md`. |

Cada carpeta trae el `.drawio` editable y el `.png` exportado desde draw.io. Fuente del escenario de interoperabilidad: [interoperabilidad-pagos.md](../../interoperabilidad-pagos.md).
