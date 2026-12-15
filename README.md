# Pujaz · Sistema de subastas

<p align="center"><img src="docs/logo.png" alt="Logo de Pujaz" width="160"></p>

Pujaz es una plataforma web para una casa de subastas. Los usuarios registrados publican piezas y pujan por ellas en tiempo real: cuando alguien hace una oferta, todos los que están viendo esa subasta ven el nuevo precio sin recargar la página. Cada usuario tiene una billetera con saldo disponible y saldo reservado; al pujar, el monto ofrecido queda reservado, y si otra persona lo supera, vuelve automáticamente al saldo disponible.

Proyecto del curso Arquitectura de Software, Universidad Nacional de Colombia, 2026-II. Equipo **1C**.

La versión entregada en la primera entrega es la etiqueta **`v1.0-entrega1`**, y su documento es [p1_1c.md](p1_1c.md) ([PDF](p1_1c.pdf)).

## Arquitectura

![Vista C&C de Pujaz](docs/vistas/cc/vista-cc-ball-socket.png)

| Componente | Carpeta | Tecnología | Responsabilidad |
| --- | --- | --- | --- |
| `Pz_waf_fw` | `Pz_waf_fw/` | Nginx | Firewall de aplicación y único componente publicado (`8080` web, `8081` móvil): bloquea IP baneadas, limita la frecuencia por IP y filtra peticiones maliciosas antes de los proxies inversos. Ver su [README](Pz_waf_fw/README.md). |
| `Pz_web_fe` | `Pz_web_fe/` | TypeScript, Next.js | Pantallas de la aplicación con SSR: el servidor arma el listado y el detalle; el panel en vivo, la puja y los formularios corren en el navegador. Un Nginx (`pz-web-rp`), detrás del firewall, reenvía `/graphql` al gateway. |
| `Pz_api_ag` | `Pz_api_ag/` | TypeScript, Node.js, GraphQL | Único punto de entrada: valida el JWT, llama a los componentes de lógica y publica las actualizaciones de las subastas por WebSocket. |
| `Pz_transaccional_cl` | `Pz_transaccional_cl/` | Go | Usuarios, billetera, subastas y pujas, con transacciones. |
| `Pz_catalogo_cl` | `Pz_catalogo_cl/` | Python, FastAPI | Fichas de las piezas y búsqueda. |
| `Pz_postpuja_cl` | `Pz_postpuja_cl/` | Python, FastAPI, MongoDB | Entregas de las piezas ganadas: las crea con el evento `SubastaCerrada` y el ganador las confirma. |
| `Pz_transaccional_db` | migraciones en `Pz_transaccional_cl/migrations/` | PostgreSQL 15 | Datos transaccionales. |
| `Pz_catalogo_db` | semillas en `Pz_catalogo_db/` | MongoDB 6 | Catálogo de piezas. |

Más detalle:

- [Vista de componentes y conectores](docs/vistas/cc/vista-cc-broker.md)
- [Estilos arquitectónicos](docs/arquitectura/estilos_arquitectonicos.md)
- [Contrato GraphQL](docs/contrato/schema.graphql) y [contrato REST](docs/contrato/rest.md)
- [Modelo de datos](docs/arquitectura/modelo_de_datos.md)
- [Subarquitectura del gateway](docs/arquitectura/subarquitectura-gateway.md)
- [Infraestructura](docs/despliegue/infraestructura.md)

## Cómo ejecutarlo

Requisitos: Git y Docker con Docker Compose v2.

```bash
git clone https://github.com/heider88/Pujaz.git
cd Pujaz
git checkout v1.0-entrega1
cp .env.example .env
```

Abre `.env` y da valor a estas tres variables:

```env
POSTGRES_PASSWORD=una_contrasena_para_postgres
JWT_SECRET=un_secreto_de_al_menos_32_caracteres_para_los_tokens
CORS_ORIGIN=http://localhost:8080
```

Luego construye y levanta los seis contenedores:

```bash
docker compose up --build
```

Abre <http://localhost:8080>. Para detenerlo: `docker compose down` (agrega `-v` para borrar los datos y volver a las semillas).

En Windows, usa `Copy-Item .env.example .env` en lugar de `cp`. La guía completa está en el [instructivo de despliegue](docs/despliegue/Instructivo%20para%20desplegar%20PUJAZ.md).

## Datos de prueba

Ver [credenciales de prueba](docs/pruebas/credenciales_prueba.md). En resumen: usuario `ana@correo.com`, contraseña `12345678`, y código de recarga `PROMO2026`.

## Pruebas

```bash
cd Pz_web_fe && npm ci && npm test
cd Pz_postpuja_cl && pip install -r requirements.txt && python -m pytest
cd Pz_api_ag && npm install && npm test
```

Las pruebas de extremo a extremo (Playwright) están en `tests/e2e/` y su plan en [plan-pruebas-e2e.md](docs/pruebas/plan-pruebas-e2e.md).

## Equipo

- María Catalina Rodríguez Cardona (arquilíder)
- David Alejandro Sepúlveda Amaya
- Heider Hailober Navarro Quintero
- Frank Kenner Olmos Prada
- Yeiner Arwawingumu Zapata Vallejo
- Adrián Alberto Diosa Benavides
