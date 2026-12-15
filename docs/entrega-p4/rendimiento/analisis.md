# Prueba de rendimiento con el WAF: resultados y análisis

Es la misma prueba de carga del laboratorio 6 ([`docs/labs/lab6/analisis.md`](../../labs/lab6/analisis.md)), repetida con la arquitectura actual. Ahora toda petición entra por el firewall de aplicación `pz-waf-fw`, que termina TLS (HTTPS). El objetivo es encontrar la rodilla de la curva de rendimiento con más precisión.

Datos crudos: `resultados_waf_2.zip`, con un `.txt` y un `.json` de k6 por nivel (100 a 600 usuarios).

## Cómo se hizo la prueba

| Aspecto | Detalle |
|---|---|
| **Funcionalidad** | Listado del catálogo de lotes (`GET /`, página principal) |
| **Camino de cada petición** | k6 → *port forwarding* de GitHub (HTTPS) → `pz-waf-fw` (terminación TLS y reglas del WAF) → `pz-web-rp` → `pz-web-fe` (Next.js, SSR) → `pz-api-ag` (GraphQL, query `items`) → `pz-catalogo-cl` → `pz-catalogo-db` (Mongo) |
| **Servidor** | GitHub Codespace de 4 núcleos con Docker Compose (Pujaz completo, rama `developcito`) |
| **Cliente** | Otro GitHub Codespace de 2 núcleos con k6 (nodo independiente del servidor) |
| **Acceso** | URL pública del *port forwarding* de GitHub, con el puerto en protocolo HTTPS hacia el WAF |
| **Carga** | 30 s por nivel; cada usuario pide la página y espera 1 s; 60 s de pausa entre niveles |
| **Criterio de éxito** | Respuesta 200 **y** que el HTML traiga el catálogo (el lote "Reloj Vintage") |
| **WAF** | La IP por la que entra k6 (`172.19.0.1`, la puerta de enlace de la red de Docker) se agregó a `Pz_waf_fw/listas/ip-confiables.conf`. Así no cuenta para los límites de frecuencia (30 peticiones/s en `/`) ni de conexiones. Las demás reglas siguieron activas. Se exime porque el objetivo es medir la capacidad del sistema y no el límite del firewall. |

### Corrida descartada

El primer intento se hizo sin eximir la IP de k6: con 500 usuarios, el 75 % de las peticiones recibió `429 Too Many Requests` del WAF (2539 de 3388, las mismas 2539 líneas `limiting requests` del log del WAF). Esa corrida mide el límite del firewall, no la capacidad de Pujaz, así que se descartó. Después de eximir la IP y recargar el WAF, el log no registró ningún otro `429`.

## Resultados

Se hicieron tres pasadas, todas con la IP de k6 exenta:

1. **500 a 1000 usuarios**, para ubicar la zona de la rodilla.
2. **200 a 600 usuarios**, para acercarse.
3. **100, 510, 520, 530 y 540 usuarios**, para tener un punto bajo de referencia y precisar la rodilla.

### Tabla principal (pasadas 2 y 3)

| Usuarios (VUs) | Promedio | Mediana | p95 | Máximo | Errores | Peticiones/s | Tiempo para la curva |
|---:|---:|---:|---:|---:|---:|---:|---:|
| 100 | 1,47 s | 1,42 s | 2,38 s | 4,74 s | 0 % | 39,2 | 1,47 s |
| 200 | 4,27 s | 3,79 s | 7,76 s | 9,48 s | 0 % | 35,6 | 4,27 s |
| 300 | 6,08 s | 6,22 s | 8,89 s | 11,91 s | 0 % | 38,9 | 6,08 s |
| 400 | 8,54 s | 8,29 s | 12,62 s | 14,73 s | 0 % | 37,7 | 8,54 s |
| 450 | 9,71 s | 9,33 s | 14,95 s | 16,93 s | 0 % | 36,6 | 9,71 s |
| 500 | 10,74 s | 10,20 s | 16,20 s | 18,50 s | 0 % | 37,1 | 10,74 s |
| **510** | **11,06 s** | 10,57 s | 17,05 s | 19,04 s | **0 %** | 36,4 | **11,06 s** |
| **520** | 11,32 s | 10,75 s | 17,72 s | 19,87 s | **0,61 %** | 35,6 | **∞** |
| 530 | 10,97 s | 10,69 s | 16,85 s | 19,02 s | 1,27 % | 37,1 | ∞ |
| 540 | 10,85 s | 10,38 s | 18,63 s | 21,14 s | 1,92 % | 37,5 | ∞ |
| 550 | 10,78 s | 10,55 s | 16,50 s | 18,78 s | 4,14 % | 37,5 | ∞ |
| 600 | 10,41 s | 10,51 s | 16,36 s | 19,32 s | 5,62 % | 39,2 | ∞ |

### Primera pasada (solo el resumen de la consola)

Los archivos de esta pasada se borraron al lanzar la siguiente; quedan los valores que mostró k6 al terminar.

| Usuarios (VUs) | Promedio | p95 | Errores | Peticiones/s |
|---:|---:|---:|---:|---:|
| 500 | 6,93 s | 11,35 s | 7,45 % | 43 |
| 600 | 6,74 s | 11,61 s | 13,18 % | 44 |
| 700 | 6,52 s | 11,66 s | 17,33 % | 47 |
| 800 | 8,88 s | 15,65 s | 15,96 % | 45 |
| 900 | 8,49 s | 16,22 s | 20,52 % | 47 |
| 1000 | 8,20 s | 16,52 s | 24,73 % | 49 |

**Por qué ∞:** igual que en el laboratorio 6, una petición que falla nunca obtiene respuesta, así que su tiempo es infinito. Si en un nivel falla aunque sea una petición, el promedio de ese nivel es infinito. El promedio que reporta k6 en esos niveles solo cuenta las peticiones que sí terminaron.

## Curva de rendimiento

![Curva de rendimiento](curva_rendimiento.png)

*Nota: en el eje X los niveles están igualmente espaciados para que se lean los puntos cercanos a la rodilla; no es una escala lineal. Desde 520 usuarios el tiempo para la curva es ∞.*

## Rodilla de la curva

**La rodilla está en 510 usuarios concurrentes.**

- Hasta **510 usuarios** se atienden todas las peticiones (0 % de errores) y el promedio es finito: 11,1 s.
- Con **520 usuarios** aparecen los primeros errores (0,61 %) y el promedio para la curva se vuelve infinito.
- Según la guía, la rodilla está por debajo del primer nivel con errores mayores a 0 %. Ese nivel es 520, así que la rodilla es el último nivel sin errores: 510.
- Desde ahí los errores crecen con cada nivel: 1,27 % en 530, 1,92 % en 540, 4,14 % en 550 y 5,62 % en 600. La primera pasada muestra que siguen subiendo hasta el 25 % con 1000 usuarios.

**Conclusión:** con el WAF y TLS en el camino, el sistema responde todas las peticiones hasta 510 usuarios concurrentes, que es la rodilla de la curva. Desde 520 usuarios ya no alcanza a responder todas las peticiones.

## Observaciones

- **El sistema llega a su tope mucho antes de la rodilla.** Ya con 100 usuarios atiende unas 39 peticiones por segundo, y de ahí no pasa: en todos los niveles se mantiene entre 36 y 39 peticiones/s. Por eso el promedio sube de 1,5 s (100 usuarios) a 11,1 s (510) sin que haya errores: las peticiones que sobran hacen fila. La rodilla es el punto donde la fila ya no alcanza y empiezan las fallas.
- **El cuello de botella está en el servidor.** Casi todo el tiempo de respuesta es espera hasta el primer byte (`http_req_waiting`: 1,4 s con 100 usuarios y 11,0 s con 510). La descarga de la respuesta (`http_req_receiving`) se mantiene por debajo de 0,25 s en todos los niveles.
- **Los errores son peticiones sin respuesta válida, no páginas sin catálogo.** En los niveles con errores, las peticiones que fallan el chequeo `catalogo cargado` son las mismas que fallan `status 200` (por ejemplo, 9 de 9 en 520 y 89 de 89 en 600). Es decir, no recibieron un 200; no son páginas que llegaron sin el catálogo.
- **No hubo errores 5xx en el WAF.** En la revisión del log hecha después de la primera pasada (500 a 1000 usuarios, con errores de hasta 25 %), el WAF solo había respondido `200`, aparte de los `429` de la corrida descartada. Las peticiones que fallaron en k6 probablemente se cortaron antes de llegar al WAF, en el túnel de GitHub, al acumularse la fila.
- **Comparación con el laboratorio 6.** Sin el WAF, la rodilla estaba entre 500 y 1000 usuarios y el techo era de unas 44 peticiones/s. Ahora el techo es de unas 37 peticiones/s, y con los niveles intermedios la rodilla queda en 510 usuarios. El techo más bajo es consistente con el trabajo adicional de cada petición: la negociación TLS y las reglas del WAF corren en la misma máquina de 4 núcleos que el resto de Pujaz.
- **Cerca de la rodilla los resultados varían entre corridas.** En la primera pasada, 500 usuarios dio 7,45 % de errores; en la segunda, 0 %. El Codespace es una máquina compartida y su rendimiento cambia de una corrida a otra.

## Limitaciones

- El servidor es un Codespace compartido de GitHub, no un servidor dedicado, y corre todos los contenedores de Pujaz aunque la prueba solo usa seis (`pz-waf-fw`, `pz-web-rp`, `pz-web-fe`, `pz-api-ag`, `pz-catalogo-cl` y `pz-catalogo-db`).
- El tráfico entra por el *port forwarding* de GitHub, que hace parte del camino medido. Ese túnel anuncia un límite de 1500 peticiones por minuto por puerto (cabecera `ratelimit-limit: HttpRequestRatePerPort:1500/m`) y probablemente explica parte de los errores en los niveles altos.
- Con Docker, todas las peticiones llegan al WAF con la misma IP (`172.19.0.1`). Eximirla quita los límites de frecuencia para cualquier visitante de la URL pública mientras dura la prueba. Al terminar, el archivo se restauró con `git checkout Pz_waf_fw/listas/ip-confiables.conf`.
- No se registró el código HTTP de cada petición fallida: k6 escribe esos mensajes en *stderr* y el script solo guarda *stdout*.
- Cada nivel dura 30 s y se corrió una sola vez, así que los niveles cercanos a la rodilla pueden variar entre corridas.
