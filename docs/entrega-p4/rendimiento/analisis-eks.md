# Prueba de rendimiento en AWS (EKS): resultados y análisis

Búsqueda de la rodilla de la curva de rendimiento con Pujaz desplegado en Amazon EKS, para el Load Balancer y el HPA del Prototipo 4. Es la misma prueba de `docs/entrega-p4/rendimiento/analisis.md` (P3, en un Codespace), llevada al clúster.

Evidencia en `docs/entrega-p4/pruebas-aws/2026-12-14/`: `k6-rodilla.txt` (primera medición), `k6-rodilla-2-parcial.txt` y `k6-rodilla-3.txt` (medición final), con la vigilancia de nodos, Pods y HPA en `hpa-rodilla*.txt`.

## Cómo se hizo

| Aspecto | Detalle |
|---|---|
| **Funcionalidad** | Consulta del catálogo: query GraphQL `items` |
| **Camino de cada petición** | k6 → `pz-waf-fw` (TLS, ModSecurity con OWASP CRS) → `pz-web-rp` → `pz-api-ag` → `pz-balanceador-lb` → `pz-catalogo-cl` → `pz-catalogo-db` (Mongo) |
| **Servidor** | EKS con 2 nodos de aplicación `m7i-flex.large` (2 vCPU, 8 GB cada uno); cada componente con una copia en cada nodo; el catálogo con HPA de 2 a 4 copias |
| **Cliente** | k6 dentro del clúster, en un quinto nodo (`carga`, 2 vCPU, 8 GB) que solo se prende para la prueba. Así la red del cliente no limita la medición |
| **Carga** | 30 s por nivel; cada usuario hace una petición y espera 1 s; 60 s de pausa entre niveles. Cuenta como error toda respuesta que no sea 200 o que no traiga el catálogo (trae `errors` de GraphQL) |
| **WAF** | Mientras corre la prueba, la red interna del clúster queda exenta de los límites de frecuencia del WAF (el resto de las reglas, incluida ModSecurity, sigue activo). Se quita sola al terminar |
| **Método** | Se sube por niveles hasta el primero con errores y luego se busca por mitades entre el último sin errores y el primero con errores, hasta una diferencia de 25 usuarios. La rodilla es el último nivel con 0 % de errores |

## Resultados de la medición final

Clúster repartido (una copia de cada componente por nodo) y WAF con ModSecurity.

| Usuarios | Peticiones/s | Promedio | p95 | Máximo | Errores |
|---|---|---|---|---|---|
| 1000 | 397 | 1,38 s | 1,99 s | 3,5 s | 0 % |
| 1500 | 422 | 2,31 s | 3,50 s | 5,1 s | 0 % |
| 2000 | 412 | 3,42 s | 4,95 s | 7,5 s | 0 % |
| 2500 | 408 | 4,53 s | 6,48 s | 10,3 s | 0 % |
| 3000 | 408 | 5,48 s | 7,96 s | 10,7 s | 0 % |
| 3062 | 406 | 5,71 s | 8,43 s | 11,0 s | 0 % |
| 3093 | 409 | 5,64 s | 8,35 s | 12,2 s | 0 % |
| **3109** | **406** | **5,77 s** | **8,31 s** | **11,3 s** | **0 % (rodilla)** |
| 3125 | 397 | 5,75 s | 10,05 s | 12,7 s | 1,22 % |
| 3250 | 407 | 5,89 s | 9,62 s | 13,2 s | 0,22 % |
| 3500 | 417 | 6,37 s | 9,37 s | 11,5 s | 1,55 % |
| 4000 | 406 | 7,29 s | 11,11 s | 15,0 s | 3,73 % |

Los niveles 1000 y 1500 salen de una primera pasada que se cortó; los demás, de la pasada completa.

## Rodilla de la curva

**La rodilla está en 3109 usuarios concurrentes.** Hasta ahí se atienden todas las peticiones; desde 3125 aparecen errores.

## Comparación

| Medición | Rodilla | Techo (peticiones/s) | Cómo estaba el sistema |
|---|---|---|---|
| P3, Codespace de 4 núcleos con Docker Compose | 510 usuarios | ~37 | Todo en una sola máquina |
| P4, EKS, primera medición | 1718 usuarios | ~475 | Casi toda la carga en `app-2` (98 % de CPU contra 9 % de `app-1`); WAF sin ModSecurity |
| **P4, EKS, medición final** | **3109 usuarios** | **~410** | Carga repartida en los dos nodos (97 % y 98 % de CPU); WAF con ModSecurity |

## Observaciones

- **Repartir la carga casi duplicó la rodilla.** De 1718 a 3109 usuarios (+81 %). En la primera medición, después de la caída de `app-1` las copias se habían quedado en `app-2` y la prueba corrió sobre medio clúster. Con el descheduler, cada componente vuelve a tener una copia en cada nodo y el balanceador reparte entre las dos.
- **El techo de peticiones por segundo bajó un poco (de ~475 a ~410), y la causa más probable es ModSecurity.** Desde 1500 usuarios el sistema atiende unas 410 peticiones/s y de ahí no pasa: los usuarios que sobran hacen fila y el tiempo de respuesta sube (de 2,3 s a 5,8 s) sin errores, hasta que la espera se acerca a los 15 s y empiezan los errores. Ninguna respuesta pasó de 15 s, así que lo más probable es que ese sea el tiempo máximo de espera de algún componente del camino; no se confirmó cuál. Revisar cada petición con OWASP CRS cuesta CPU, y ahora el WAF es el componente que más consume. No se midió el mismo clúster repartido sin ModSecurity, así que esto se deduce del consumo, no de una comparación directa.
- **El cuello de botella es la CPU de los nodos de aplicación.** En la rodilla, los dos nodos estaban al 97–98 %. Consumo máximo por copia:

| Componente | CPU por copia (máximo) |
|---|---|
| `pz-waf-fw` (TLS + ModSecurity) | ~0,84 núcleos |
| `pz-api-ag` (gateway) | ~0,40 núcleos |
| `pz-catalogo-cl` | ~0,38 núcleos (con 4 copias: el HPA llegó a su máximo) |
| `pz-balanceador-lb` | ~0,12 núcleos |
| `pz-web-rp` | ~0,06 núcleos |

- **El HPA funcionó, pero no puede crear CPU.** El catálogo pasó de 2 a 4 copias con 101–149 % de su reserva, pero las copias nuevas comparten los mismos 2 nodos. Para subir más el techo hay que agregar nodos de aplicación (o máquinas más grandes) y escalar también el WAF y el gateway, que hoy tienen 2 copias fijas.
- **Cerca de la rodilla los resultados varían.** 3125 dio 1,22 % de errores y 3250 solo 0,22 %. Es normal en el borde: unas pocas peticiones llegan o no al tiempo máximo de espera según cómo se acomode la fila. Por eso la rodilla se toma como el último nivel sin errores y no como el primero con pocos.

## Limitaciones

- La prueba usa una sola consulta (el catálogo). Pujar, recargar o ver el precio en vivo cargan otros servicios y otras bases.
- k6 corre dentro del clúster: no mide la red del usuario ni la del balanceador de AWS.
- Durante la prueba, la red interna está exenta de los límites de frecuencia del WAF. Un atacante desde una sola IP no llegaría a esta carga: el WAF lo frena antes (10 peticiones/s en `/graphql`).
