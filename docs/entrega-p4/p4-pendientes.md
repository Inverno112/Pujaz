# Prototipo 4: estado y pendientes

Estado de cada requisito del enunciado del Prototipo 4 a la fecha (14-dic-2026, después de las pruebas de confiabilidad en EKS), qué falta y cómo se resuelve. Lo construido está en `developcito` y en la rama `feat/despliegue-aws` (despliegue en AWS).

## 1. Resumen

| Requisito del enunciado | Estado | Qué falta |
|---|---|---|
| Load Balancer | Hecho y medido | **Rodilla en 3109 usuarios** en EKS, con la carga repartida en los dos nodos y el WAF con ModSecurity (techo ~410 peticiones/s). La primera medición (1718) corrió sobre medio clúster. Ver [rendimiento/analisis-eks.md](rendimiento/analisis-eks.md). |
| Segundo patrón de rendimiento (HPA) | Hecho y probado | Subió de 2 a 4 copias con la carga y volvió a 2 sin ella (2.8). |
| Replicación (Hot spare) | Hecho y probado | D1–D4 en EKS: 0 recargas confirmadas perdidas y ventanas con fallos de 10,6 s como máximo. Ver [confiabilidad/informe.md](confiabilidad/informe.md). |
| Service Discovery | Hecho | — |
| Cluster | Hecho | Local en kind y en AWS con EKS (4 nodos). Caída de `app-1` probada: 0 fallos (2.8). |
| Health Endpoint Monitoring | Hecho | — |
| Escenario de interoperabilidad | Hecho y redactado | Escenario de calidad en [interoperabilidad-pagos.md](interoperabilidad-pagos.md). Falta la recarga con Rapyd de punta a punta en EKS (3.1). |
| Mantener la seguridad del P3 | Hecho | NetworkPolicies en EKS; las fotos ya no pasan por el front web; el WAF revisa el cuerpo con ModSecurity y OWASP CRS, como dicen las vistas; la exención para k6 solo dura lo que dura la prueba (3.2). |
| Documento con las 4 vistas | A medias | Elegir la opción A o B y ajustarla a lo construido; guía para la vista de despliegue en `orientacion-vista-despliegue-aws.pdf` (3.3). |
| Documento de entrega | Falta | Redactarlo con las vistas, los escenarios y los resultados de este documento y del informe de confiabilidad (3.5). |

## 2. Lo que ya está hecho

### 2.1 Componentes nuevos (tier Distribución)

| Componente | Qué hace | Carpeta |
|---|---|---|
| `Pz_balanceador_lb` | Balanceador propio. Reparte por turnos entre las réplicas de cada módulo, aparta 10 s una réplica que no conecta, reintenta solo las funciones que no hacen daño al repetirse y deja pasar solo las rutas declaradas. Es un monolito modular: un módulo por módulo de la descomposición, cada uno con sus layers. | `Pz_balanceador_lb/` |
| `Pz_registro_sd` | Registro de servicios. Lista en memoria de las réplicas vivas de cada módulo; retira una réplica tras 15 s sin latido. Dos copias activas. | `Pz_registro_sd/` |
| `Pz_latido_sc` | Health Endpoint Monitoring. Va en el mismo Pod de cada microservicio: revisa su `/health` cada 5 s y, si responde, avisa a las dos copias del registro. Al apagarse pide la baja. | `Pz_latido_sc/` |

Los tres están en Go sin librerías externas, con pruebas (`go test -race`) que corren en el CI.

Documentación: vista de capas en `docs/vistas/anteriores/propuesta-2/capas/` (tier Distribución, piezas de cada componente y carpetas del código).

### 2.2 Clúster local

- `infra/terraform/local`: clúster kind con 1 nodo de control y 4 nodos (`app-1`, `app-2`, `data-1`, `data-2`), más un HAProxy de entrada que reparte entre `app-1` y `app-2` y descarta el nodo caído en unos 2 s. Hace el papel del balanceador de la nube.
- `infra/k8s`: manifiestos de todo el sistema.
  - Dos copias de cada componente de aplicación, una por nodo `app`.
  - Los microservicios no tienen Service: se llega a ellos por `Pz_balanceador_lb`.
  - El gateway y el cierre llaman al balanceador (`http://pz-balanceador-lb:8090/<módulo>`).
  - Cada cadena usa primero las copias de su propio nodo (`trafficDistribution: PreferSameNode`).
- `infra/local.sh`:

| Comando | Qué hace |
|---|---|
| `infra/local.sh arriba` | Construye las imágenes, crea el clúster y despliega todo |
| `infra/local.sh imagenes` | Reconstruye y recarga las imágenes después de cambiar código |
| `infra/local.sh estado` | Nodos y Pods |
| `infra/local.sh registro` | Lo que ve cada balanceador: réplicas por módulo, apartadas y peticiones atendidas |
| `infra/local.sh abajo` | Borra el clúster |

### 2.3 Pruebas en el clúster

Con tráfico de lectura continuo por la entrada (HAProxy → WAF → proxy → gateway → balanceador → catálogo):

| Prueba | Resultado |
|---|---|
| Apagar `app-1` (ordenado y de golpe) | 3 fallos de ~555 peticiones, en menos de 1 s |
| Apagar `app-2` (ordenado y de golpe) | 3 fallos de ~555 peticiones, en menos de 1 s |
| Antes de estos cambios | ~50 s sin respuesta al apagar un nodo |
| Matar una réplica, un registro, los dos registros o un balanceador | 0 fallos |
| Reparto de 104 lecturas | Exacto: 26 por réplica de catálogo desde cada balanceador |

Prueba de caída: `python3 infra/pruebas/caida_nodo.py app-1 normal` (o `golpe`).

Nota: la prueba manda unas 8 peticiones/s porque el WAF limita `/graphql` a 10 peticiones/s por IP. Con más tráfico, al caer un nodo, solo queda un WAF y la prueba mide ese límite (respuestas 429), no la caída.

### 2.4 Otros arreglos en la rama

- Subastas y billetera se reconectan a RabbitMQ si se cae.
- El cierre de subastas vencidas anuncia cada subasta una sola vez, aunque corran varias copias.
- Crear la billetera es idempotente.
- `Pz_usuarios_cl` usa imágenes Temurin multiarquitectura: las variantes `alpine` solo existen para amd64.

### 2.5 HPA (segundo patrón de rendimiento)

- metrics-server instalado (en kind con `--kubelet-insecure-tls`; en EKS como complemento).
- Un `HorizontalPodAutoscaler` (`autoscaling/v2`) por servicio de lógica: usuarios, subastas, billetera, catálogo, postpuja y notificaciones. Mínimo 2, máximo 4, CPU al 70 %, como dicen las vistas (`infra/k8s/base/hpa.yaml`).
- Esos Deployments ya no fijan `replicas`: manda el HPA.

### 2.6 Copia en caliente de las bases (Hot spare)

`data-1` tiene la copia activa y `data-2` la pasiva, como en las vistas (`infra/k8s/base/datos.yaml`).

| Base | Cómo se replica | Cambio automático si cae `data-1` |
|---|---|---|
| PostgreSQL (usuarios, subastas, billetera) | Operador CloudNativePG: un `Cluster` de 2 instancias por base, réplica síncrona preferida | Sí: CloudNativePG promueve la copia y el Service apunta a la nueva activa |
| MongoDB (catálogo, postpuja) | Replica set de 2 miembros más un árbitro | Sí: el árbitro da la mayoría para elegir la nueva activa |
| Redis (notificaciones) | Principal y copia, con Redis Sentinel | Sí: Sentinel promueve la copia; notificaciones se conecta por Sentinel |
| RabbitMQ (eventos) | Clúster de 3 nodos | Sí: las colas siguen en los nodos que quedan |

### 2.7 Despliegue en AWS (EKS)

GCP se descartó porque no se pudo activar la facturación con créditos. El despliegue quedó en AWS, con los créditos de la cuenta. Detalle en [despliegue.md](../despliegue/despliegue.md).

- `infra/terraform/aws`: EKS 1.37 con los mismos 4 nodos de la vista (`app-1`, `app-2`, `data-1`, `data-2`, tipo `m7i-flex.large`), un quinto nodo `carga` que solo se prende para k6, ECR para las 13 imágenes y una IP fija para la entrada.
- `infra/k8s/aws`: los mismos manifiestos de `infra/k8s/base`, con la entrada por un balanceador de red de AWS (NLB) en la IP fija y discos gp3.
- `infra/aws.sh`:

| Comando | Qué hace |
|---|---|
| `infra/aws.sh preparar` | Sin clúster: crea ECR y la IP fija, sube las imágenes y genera el certificado de la IP |
| `infra/aws.sh arriba` | Crea EKS y despliega todo (~20 min) |
| `infra/aws.sh estado` | Nodos y Pods |
| `infra/aws.sh movil` | Comando para compilar la app móvil contra la IP fija |
| `infra/aws.sh abajo` | Borra el clúster; deja la IP, las imágenes y el certificado para volver a subir |

- La IP fija hace que la URL y el certificado no cambien entre subidas: la app móvil se compila una sola vez.
- La segmentación de red del P3 se aplica con NetworkPolicies (`infra/k8s/base/redes.yaml`): ninguna conexión entra a un Pod salvo por los caminos permitidos. En EKS las aplica el agente de políticas del VPC CNI.
- Ninguna llave va en el repo: las de Rapyd salen de `.env` a un Secret y los certificados quedan fuera del repo.
- Costo: unos US$0,55 por hora de créditos mientras el clúster está arriba. Se sube para probar y se baja al terminar.
- **CI/CD** (`.github/workflows/imagenes-aws.yml`): con push a `feat/despliegue-aws`, GitHub construye y sube a ECR solo las imágenes que cambiaron y, si el clúster está prendido, despliega. Entra a AWS por OIDC con el rol `pujaz-ci`, sin llaves guardadas. Detalle en [despliegue.md](../despliegue/despliegue.md).

### 2.8 Resultados de las pruebas en EKS (14-dic-2026)

Evidencia completa en `docs/entrega-p4/pruebas-aws/2026-12-14/`.

**Rendimiento del balanceador (k6 dentro del clúster, query `items`: WAF → gateway → balanceador → catálogo).** La rodilla se buscó como en `docs/entrega-p4/rendimiento/analisis.md`: se sube hasta el primer nivel con errores y luego se busca por mitades entre el último sin errores y el primero con errores.

| Usuarios | Peticiones/s | Promedio | p95 | Errores |
|---|---|---|---|---|
| 1 | 1 | 8 ms | 11 ms | 0 % |
| 200 | 194 | 18 ms | 58 ms | 0 % |
| 500 | 420 | 161 ms | 938 ms | 0 % |
| 1000 | 348 | 1,72 s | 3,6 s | 0 % |
| 1250 | 485 | 1,46 s | 2,8 s | 0 % |
| 1500 | 464 | 1,67 s | 3,6 s | 0 % |
| 1625 | 464 | 2,25 s | 4,3 s | 0 % |
| 1687 | 472 | 2,34 s | 3,8 s | 0 % |
| **1718** | **476** | **2,36 s** | **3,6 s** | **0 % (rodilla)** |
| 1734 | 469 | 2,34 s | 3,9 s | 0,15 % |
| 1750 | 399 | 2,63 s | 4,3 s | 0,70 % |
| 2000 | 267 | 3,05 s | 5,0 s | 1,82 % |

- **Rodilla: 1718 usuarios concurrentes.** Desde 1734 aparecen errores.
- El techo es de unas 475 peticiones/s, contra 37 del Codespace (rodilla en 510).
- **Ojo:** después de la caída de `app-1`, los Pods no volvieron a repartirse y la búsqueda corrió casi toda sobre `app-2` (98 % de CPU contra 9 % de `app-1`). Hay que repetirla con la carga repartida (3.2.3).

**HPA.** El catálogo subió de 2 a 3 copias con 93 % de CPU y a 4 con 123 %. Sin carga volvió a 3 y a 2 en unos 5 minutos. Los demás servicios se quedaron en 2, porque la prueba no los usa.

**Caída de `app-1`** (se pone en 0 su grupo de nodos con tráfico de fondo): de 555 peticiones, 0 fallos y 1 lenta (más de 1 s).

**Arreglos que salieron de las pruebas:**
- El gateway no arrancaba con RabbitMQ en clúster: la cola del precio en vivo ahora se declara clásica.
- El nodo de carga pasó a 8 GB: con 4 GB, k6 se quedaba sin memoria en 1500 usuarios.
- Entrada con dominio y certificado público: `https://pujaz.duckdns.org` (DuckDNS y Let's Encrypt). El WAF sigue terminando el TLS.

## 3. Pendientes y cómo resolverlos

### 3.1 Pruebas en EKS: hechas y pendientes

1. ~~**Caída de los nodos de datos (Hot spare).**~~ Hecho. Detalle completo en [confiabilidad/informe.md](confiabilidad/informe.md).

| # | Escenario | Fallos | Recargas confirmadas | ¿Se perdió alguna? |
|---|---|---|---|---|
| D1 | Caída ordenada de `data-1` | 0 de 1082 | 186 | No: el saldo subió exactamente 186 |
| D2 | Caída de golpe de `data-1` (se termina la máquina) | 5 de 1063, en 10,6 s | 166 (7 sin confirmar, no aplicadas) | No: subió exactamente 166 |
| D3 | Vuelve `data-1` | — | — | Las 6 bases con 2 copias sanas sin intervención, tras D1 y tras D2 |
| D4 | Caída ordenada de `data-2` con las 6 bases activas en él | 6 de 1060, en 10,4 s | 186 | No: subió exactamente 186; el activo volvió a `data-1` |

   Por aclarar: en D2, CloudNativePG registró la promoción ~2 min 20 s después del corte, aunque el cliente casi no vio errores en ese tiempo (informe, 5.3).

2. ~~**Despliegue de los arreglos y pruebas de humo.**~~ Hecho, desplegado por el CI/CD desde GitHub. Por `https://pujaz.duckdns.org`: web 200, catálogo y login responden, la foto `/lotes/reloj-vintage.jpg` llega desde el catálogo (200, `image/jpeg`); inyección SQL, XSS y `../../etc/passwd` en el cuerpo de GraphQL dan 403; un Pod con la etiqueta del proxy móvil ya no llega a `pz-web-fe` y uno con la del proxy web sí; la lista de IP confiables del WAF está vacía fuera de las pruebas de carga.
3. **Recarga con Rapyd de punta a punta:** desde la web, pagar con una tarjeta de prueba y ver el saldo nuevo.
4. **App móvil contra la nube:** entrar, ver el catálogo con fotos y pujar (con datos móviles: la red de la universidad bloquea el 8443).
5. ~~**Terminar la rodilla con la carga repartida.**~~ Hecho: **3109 usuarios**, desde 3125 aparecen errores. Los dos nodos de aplicación llegaron al 97–98 % de CPU; el WAF con ModSecurity es lo que más consume (~0,84 núcleos por copia). Ver [rendimiento/analisis-eks.md](rendimiento/analisis-eks.md).

### 3.2 Detalles por corregir

1. ~~**Las fotos de la app pasan por el front web.**~~ Corregido: las fotos (`/lotes/<archivo>`) las sirve `Pz_catalogo_cl` desde `static/lotes/`. Los dos proxies mandan `/lotes/` a `pz-api-ag`, que las pide al catálogo por `pz-balanceador-lb`. `pz-web-fe` vuelve a recibir solo de `pz-web-rp`. Falta un validador para fotos subidas por usuarios (hoy solo hay fotos semilla).
2. ~~**La exención del WAF para k6 es permanente.**~~ Corregido: `infra/k8s/aws/ip-confiables.conf` queda vacío; `aws_evidencia.sh carga` pone la red interna como confiable al empezar y la quita al terminar (también si la prueba se corta).
3. ~~**Reparto después de una caída.**~~ Corregido con el descheduler (`infra/k8s/plataforma/descheduler.yaml`): cada minuto saca los Pods que rompen "una copia por nodo" y el planificador los pone en el nodo que volvió. Falta repetir la búsqueda de la rodilla con la carga repartida.
4. **HPA en `Pz_api_ag`: por decidir.** La vigilancia de la prueba solo guardó el consumo por nodo. Hay que registrar también el consumo por Pod para ver si el gateway llega a 1 núcleo.
5. **La app en redes que bloquean puertos.** Algunas redes solo dejan salir por 80, 443 y 8080; la app usa 8081 (u 8443). Opción: que la app también entre por el 443 con otro nombre (`movil.pujaz.duckdns.org`).
6. ~~**El WAF no hacía lo que dicen las vistas.**~~ Corregido: ahora usa ModSecurity con OWASP CRS 4.31 (paranoia 1, umbral 5) y revisa el cuerpo JSON de GraphQL. Una inyección SQL, un XSS o `../../etc/passwd` en una variable dan 403; los flujos reales pasan sin exclusiones. Cuesta unos 2,5 ms por petición. Ver `Pz_waf_fw/README.md`. `docs/vistas/anteriores/capas/vista-capas.md` todavía dice que el WAF no usa ModSecurity: hay que corregirlo.

### 3.3 Vistas

1. Elegir la opción A o B de `docs/vistas/anteriores/propuesta-2` para C&C y despliegue.
2. Ajustarla a lo construido:
   - Los microservicios no tienen Service: se llega a ellos por el balanceador.
   - La entrada local es HAProxy; en la nube, el balanceador de red de AWS en la IP fija.
   - La nube es AWS (EKS), no GCP.
   - El HPA según lo que se decida en 3.1.
3. Descomposición: agregar la nota de que el balanceador se organiza por sus módulos (ver la vista de capas, sección 4.1.5).

### 3.4 Redacción del escenario de interoperabilidad

La implementación está lista (ver [interoperabilidad-pagos.md](interoperabilidad-pagos.md)). Falta contarlo desde una situación concreta del negocio: un postor quiere recargar su billetera con dinero real, a través de una pasarela de pagos externa, para poder pujar. El escenario tiene que dejar claro:
- Qué pasa cuando el pago se aprueba: el saldo aparece en la billetera una sola vez y el postor puede pujar con él.
- Qué pasa cuando el pago se rechaza o llega alterado: el saldo no cambia y el postor sabe por qué.
- Cómo se mide que se cumple.

Queda como mejora, no como requisito: un proceso que revise solo las recargas que quedaron `PENDING` porque el usuario pagó y no volvió.

### 3.5 Documento de entrega

Falta redactarlo. Debe reunir las 4 vistas ajustadas (3.3), el escenario de interoperabilidad (3.4) y los resultados de las pruebas (2.8 y 3.1), con la evidencia de `docs/entrega-p4/pruebas-aws/`.

### 3.6 Otras opciones de escenario (por si el equipo cambia)

Si el equipo prefiere otro escenario, estas opciones también son intercambios con un sistema externo a partir de un momento real de la subasta. Ninguna está implementada. Antes de elegir, hay que confirmar que el proveedor ofrece un ambiente de pruebas gratuito.

| Escenario | Situación | Módulo | Sistema externo (ejemplos) | Dificultad |
|---|---|---|---|---|
| Envío de la pieza ganada | Al confirmarse la venta, Pujaz pide a una transportadora la guía de envío y luego consulta su estado. El ganador ve en sus entregas el número de guía y en qué va el paquete. | Postpuja | API de una transportadora o agregador de envíos | Media. Si no hay sandbox, se usa un simulador con el mismo contrato |
| Aviso al postor superado fuera de la app | Cuando a alguien le superan la puja, además del aviso en la app le llega un correo o un WhatsApp, para que pueda volver a pujar a tiempo aunque no tenga la app abierta. | Notificaciones | Servicio de correo o de mensajería con sandbox | Baja: ya existe el evento de puja superada; solo se agrega el envío |
| Factura electrónica del cobro | Al cobrar al ganador, Pujaz pide a un proveedor de facturación la factura electrónica del cobro y la guarda en el historial de la billetera. | Billetera | Proveedor de facturación electrónica | Alta: el formato de la factura tiene reglas legales (DIAN) |
| Iniciar sesión con una cuenta externa | El usuario entra a Pujaz con su cuenta de Google en lugar de crear una contraseña. Pujaz recibe y valida la identidad que envía Google. | Usuarios | Proveedor de identidad con OpenID Connect | Media: toca el gateway y la sesión del front |
| Casa de subastas aliada | Un sistema aliado consulta las subastas activas de Pujaz por una API pública con un formato acordado, para mostrarlas en su propio sitio. | Subastas (vía gateway) | Un cliente externo, simulado con un script | Baja, pero es el más débil: el sistema externo sería inventado |

**Criterio para elegir:** que el sistema externo sea real y tenga ambiente de pruebas, que se pueda demostrar en vivo, y que el resultado se vea en Pujaz (saldo, guía o aviso). La recarga con pasarela de pagos sigue siendo la que mejor cumple las tres condiciones. Le siguen el aviso fuera de la app, por lo poco que hay que cambiar, y el envío de la pieza, por lo cercano al negocio.

## 4. Límites conocidos

- Una petición que ya iba en camino cuando cae un nodo puede fallar; el usuario la repite.
- Si los dos registros caen, el balanceador sigue con la última lista conocida; no ve réplicas nuevas hasta que un registro vuelva.
- En AWS todos los nodos están en una sola zona, porque los discos de las bases van atados a una zona. Si cae la zona entera, cae el sistema.
- La recarga se confirma consultando el pago al volver de Rapyd, no por webhook.
