# Pz_waf_fw · Firewall de aplicación

Las entradas web 8080 y móvil 8081 requieren **HTTPS/WSS**. Antes de iniciar,
genera o proporciona los certificados siguiendo [Canal seguro](../docs/seguridad/canal-seguro.md).
La terminación TLS ocurre en este WAF; los proxies internos conservan HTTP/WS.
La comprobación interna de salud usa `127.0.0.1:8090`, sin publicar ese puerto.

Nginx con ModSecurity v3 y las reglas OWASP CRS, delante de los dos proxies inversos. Es el único componente publicado hacia el host: todo el tráfico de la web y de la app móvil pasa por aquí antes de llegar a `pz-web-rp` y `pz-movil-rp`.

```
navegador ─▶ :8080 ┐                 ┌─▶ pz-web-rp   ─▶ pz-web-fe / pz-api-ag
                   ├─▶ pz-waf-fw ─────┤
app móvil ─▶ :8081 ┘   (red public)  └─▶ pz-movil-rp ─▶ pz-api-ag
                                      (red interna perimetro)
```

Imagen base: `owasp/modsecurity-crs:4.31.0-nginx-alpine-202612140612` (oficial de CRS, amd64 y arm64), con OWASP CRS 4.31.0 y libmodsecurity 3.0.18. De la imagen se usan solo Nginx, el módulo de ModSecurity y las reglas: su entrypoint y sus plantillas no se ejecutan, toda la configuración está en esta carpeta.

## Qué bloquea

| Regla | Respuesta | Dónde se configura |
|---|---|---|
| Ataques en la URL, las cabeceras o el **cuerpo** (incluido el JSON de `POST /graphql`: consulta y variables): inyección SQL, XSS, inyección de comandos, recorrido de directorios, archivos del sistema… | `403` | ModSecurity + OWASP CRS, `waf/modsecurity/` |
| Cuerpo JSON que no se puede analizar (así no esquiva las reglas) | `400` | `waf/modsecurity/modsecurity.conf`, regla `200002` |
| IP o rango en la lista negra | `403` | `listas/ip-bloqueadas.conf` |
| Más de 10 peticiones/s a `/graphql` por IP (ráfaga de 30) | `429` | `nginx.conf`, zona `api` |
| Más de 30 peticiones/s al resto por IP (ráfaga de 100, para los archivos de una página) | `429` | `nginx.conf`, zona `general` |
| Más de 30 conexiones abiertas a la vez por IP (incluye WebSocket) | `429` | `waf/reglas.conf`, `limit_conn` |
| Métodos distintos de `GET`, `HEAD`, `POST`, `OPTIONS` | `405` | `nginx.conf`, `$metodo_no_permitido` |
| Agentes de escáneres conocidos (sqlmap, nikto, nmap, nuclei…) | `403` | `nginx.conf`, `$agente_malicioso` |
| Firmas en la URL: `../`, `union select`, `<script`, `/etc/passwd`… | `403` | `nginx.conf`, `$uri_maliciosa` |
| Archivos ocultos (`.env`, `.git`) y rutas de escáneres (`wp-admin`, `.php`, `actuator`…) | `404` | `waf/reglas.conf` |
| Cuerpos de más de 1 MB | `413` | `client_max_body_size` (y `SecRequestBodyLimit`, con el mismo valor) |
| Conexiones lentas (slowloris): cabecera o cuerpo que tardan más de 10 s | se cierra | `client_header_timeout`, `client_body_timeout` |

ModSecurity revisa cada petición de las dos entradas (`:8080` y `:8081`), incluida la petición que abre el WebSocket de las suscripciones. Usa las reglas de OWASP CRS en **paranoia 1** (las de menos falsos positivos) y bloquea por **puntaje de anomalía**: cada regla que coincide suma puntos (5 una crítica) y la petición se bloquea cuando el total llega a **5**. El cuerpo JSON se analiza campo por campo, así que una inyección en `query` o en cualquier variable cuenta igual que una en la URL. Las respuestas no se inspeccionan. Un bloqueo devuelve `403` con la página de error de Nginx, no un error en formato GraphQL.

| Archivo | Qué tiene |
|---|---|
| `waf/modsecurity/main.conf` | Orden de carga: motor, configuración de CRS, reglas de CRS y exclusiones |
| `waf/modsecurity/modsecurity.conf` | Motor en `On` (bloquea), lectura del cuerpo, procesador JSON, límites y log |
| `waf/modsecurity/crs-setup.conf` | Paranoia 1, umbral de anomalía 5, sin análisis de respuestas |
| `waf/modsecurity/exclusiones.conf` | Excepciones para falsos positivos (hoy ninguna) |

Además, el firewall reemplaza `X-Forwarded-For` con la IP real del cliente, así que un cliente no puede hacerse pasar por otra IP. Los proxies inversos confían en `X-Real-IP` solo porque únicamente el firewall llega a ellos.

## Bloquear o eximir una IP

1. Agrega la línea en `listas/ip-bloqueadas.conf` (o en `listas/ip-confiables.conf` para que no cuente en los límites):
   ```
   203.0.113.7 1;
   198.51.100.0/24 1;
   ```
2. Recarga sin reiniciar:
   ```bash
   docker compose exec pz-waf-fw nginx -s reload
   ```

La carpeta `listas/` se monta en el contenedor, así que no hace falta reconstruir la imagen.

## Ver qué regla bloqueó una petición

Nginx deja en su log una línea por bloqueo con la regla `949110` y el puntaje total. El detalle sale en el **log de auditoría** de ModSecurity: una línea JSON por stdout (nada se guarda en disco) por cada petición en la que se disparó alguna regla o que terminó en `4xx`/`5xx` (salvo `404` y `429`). No incluye las cabeceras ni el cuerpo, para no copiar tokens ni contraseñas al log.

```bash
docker compose logs --no-log-prefix pz-waf-fw | grep '^{"transaction"' | tail -n 5
```

En cada línea, `messages` lista las reglas que coincidieron: `ruleId`, `message` y, en `data`, el campo y el valor. Por ejemplo, una inyección en el login:

```
"ruleId":"942100", "message":"SQL Injection Attack Detected via libinjection",
"data":"Matched Data: s&1c found within ARGS:json.query: mutation { login(email: \"' OR 1=1 --\" ..."
```

La consulta GraphQL aparece como `ARGS:json.query` y las variables como `ARGS:json.variables.<nombre>` (por ejemplo `ARGS:json.variables.input.name`). El `unique_id` es el mismo de la línea de error de Nginx, así que se pueden cruzar.

## Agregar una exclusión (falso positivo)

Si una petición legítima recibe `403`:

1. Busca en el log de auditoría qué regla (`ruleId`) y qué campo (`ARGS:...`) la bloquearon.
2. Agrega en `waf/modsecurity/exclusiones.conf` la exclusión más angosta posible, con un comentario del motivo. Lo normal es sacar **solo ese campo** de **solo esa regla**:
   ```
   # La descripción de los artículos es texto libre y la regla 941100 la confunde con XSS.
   SecRuleUpdateTargetById 941100 "!ARGS:json.variables.input.description"
   ```
   Evita `SecRuleRemoveById` (apaga la regla para todo) y no bajes el umbral ni pongas el motor en `DetectionOnly`.
3. Reconstruye y prueba: `docker compose up -d --build pz-waf-fw`. Los archivos de `waf/` van dentro de la imagen, así que sin reconstruir el cambio no se ve.
4. Agrega la petición a `LEGITIMAS` en `tests/test_waf.py` para que el CI la siga probando.

## Cómo probarlo

**Configuración y reglas.** En el job `waf-config`, el CI levanta el firewall con los proxies reales y un upstream falso (`tests/compose.tls.yml`), corre `nginx -t` y después `tests/test_tls.py` (TLS y WebSocket) y `tests/test_waf.py` (ModSecurity). Este último manda las operaciones reales de Pujaz (login, registro, listado, puja, recargas, publicar…) con `Authorization: Bearer`, que deben llegar al upstream, e inyección SQL, XSS y recorrido de directorios dentro del cuerpo GraphQL, que deben dar `403`. Para correrlo igual que el CI:

```bash
python3 Pz_waf_fw/generate_certificates.py   # solo si todavía no tienes Pz_waf_fw/certs
docker compose -p pujaz-tls-test -f Pz_waf_fw/tests/compose.tls.yml up -d --build --wait
docker compose -p pujaz-tls-test -f Pz_waf_fw/tests/compose.tls.yml run --rm test
docker compose -p pujaz-tls-test -f Pz_waf_fw/tests/compose.tls.yml down
```

Para revisar solo la configuración a mano:

```bash
docker compose build pz-waf-fw
docker compose run --rm --no-deps pz-waf-fw nginx -t
```

**Reglas.** Con el sistema levantado (`docker compose up --build`), cada comando debe dar la respuesta indicada:

```bash
# Tráfico normal: 200
curl --cacert Pz_waf_fw/certs/ca.crt -s -o /dev/null -w "%{http_code}\n" https://localhost:8080/
curl --cacert Pz_waf_fw/certs/ca.crt -s -o /dev/null -w "%{http_code}\n" "https://localhost:8080/graphql?query=%7B__typename%7D"

# Rutas de escáneres y archivos ocultos: 404
curl --cacert Pz_waf_fw/certs/ca.crt -s -o /dev/null -w "%{http_code}\n" https://localhost:8080/.env
curl --cacert Pz_waf_fw/certs/ca.crt -s -o /dev/null -w "%{http_code}\n" https://localhost:8080/wp-admin/

# Agente de un escáner y firma de ataque en la URL: 403
curl --cacert Pz_waf_fw/certs/ca.crt -s -o /dev/null -w "%{http_code}\n" -A sqlmap https://localhost:8080/
curl --cacert Pz_waf_fw/certs/ca.crt -s -o /dev/null -w "%{http_code}\n" "https://localhost:8080/?id=1%20UNION%20SELECT%20password"

# Inyección SQL y XSS dentro del cuerpo GraphQL (ModSecurity): 403
curl --cacert Pz_waf_fw/certs/ca.crt -s -o /dev/null -w "%{http_code}\n" -H 'Content-Type: application/json' \
  --data '{"query":"mutation L($e: String!) { login(email: $e, password: \"x\") { token } }","variables":{"e":"admin@correo.com'"'"' OR '"'"'1'"'"'='"'"'1'"'"' --"}}' \
  https://localhost:8080/graphql
curl --cacert Pz_waf_fw/certs/ca.crt -s -o /dev/null -w "%{http_code}\n" -H 'Content-Type: application/json' \
  --data '{"query":"mutation C($i: CreateItemInput!) { createItem(input: $i) { id } }","variables":{"i":{"name":"<script>alert(1)</script>","basePrice":1}}}' \
  https://localhost:8080/graphql

# Método no permitido: 405
curl --cacert Pz_waf_fw/certs/ca.crt -s -o /dev/null -w "%{http_code}\n" -X DELETE https://localhost:8080/graphql

# Peticiones demasiado seguidas: después de la ráfaga de 30 empiezan los 429
for i in $(seq 60); do curl --cacert Pz_waf_fw/certs/ca.crt -s -o /dev/null -w "%{http_code} " -X POST https://localhost:8080/graphql; done; echo

# Lo mismo por la entrada móvil (:8081)
curl --cacert Pz_waf_fw/certs/ca.crt -s -o /dev/null -w "%{http_code}\n" -A sqlmap https://localhost:8081/graphql
```

En el bucle, las primeras respuestas son un error del gateway (un `4xx` como `400`), porque la petición va sin consulta GraphQL y sí llega al gateway. Lo que importa es que después aparezcan los `429`: esas ya no pasan del firewall.

**IP bloqueada.**

1. Mira con qué IP llegas al firewall:
   ```bash
   curl --cacert Pz_waf_fw/certs/ca.crt -s -o /dev/null https://localhost:8080/
   docker compose logs --tail 1 pz-waf-fw
   ```
   La IP es el primer campo de la línea.
2. Agrégala en `listas/ip-bloqueadas.conf` (por ejemplo `172.18.0.1 1;`) y recarga con `docker compose exec pz-waf-fw nginx -s reload`.
3. `curl --cacert Pz_waf_fw/certs/ca.crt -s -o /dev/null -w "%{http_code}\n" https://localhost:8080/` debe dar `403`.
4. Quita la línea y vuelve a recargar.

Las peticiones bloqueadas por frecuencia también quedan en el log, con el mensaje `limiting requests`:

```bash
docker compose logs pz-waf-fw | grep "limiting"
```

## Qué tener en cuenta

- **Docker Desktop (Windows y macOS) no conserva la IP del cliente:** todas las peticiones llegan con la IP de la máquina virtual de Docker, así que los límites se comparten entre todos los usuarios. En Linux sí se ve la IP real. La IP que ve el firewall aparece en el log: `docker compose logs pz-waf-fw`.
- **Pruebas de carga (lab 6):** k6 desde una sola máquina choca con los límites y recibe `429`. Agrega su IP a `listas/ip-confiables.conf` antes de correrlas.
- **Costo de ModSecurity.** Revisar cada petición con las ~865 reglas de CRS suma unos **2,5 ms** por `POST /graphql` (medido con `ab` contra el upstream falso: ~0,8 ms sin ModSecurity y ~3,4 ms con él, una petición a la vez) y el contenedor usa unos 50 MB de memoria. Frente al tiempo del gateway y los microservicios es poco, pero en las pruebas de carga el firewall gasta más CPU que antes.
- **Falsos positivos.** Las operaciones reales de Pujaz de `tests/test_waf.py` no disparan ninguna regla. Un texto libre poco común (una descripción con fragmentos de código o de SQL, por ejemplo) podría dar `403`; en ese caso, mira el log de auditoría y agrega una exclusión angosta.
- **No distingue el login de otras operaciones,** porque todas van por `POST /graphql`. El límite de 10 peticiones/s por IP frena la fuerza bruta, pero un límite propio por cuenta tendría que ir en el gateway.
