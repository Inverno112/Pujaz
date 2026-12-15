# Prototipo 4: estado y pendientes

Estado de cada requisito del enunciado del Prototipo 4 a la fecha (14-dic-2026), qué falta y cómo se resuelve. Lo construido está en `developcito` y en la rama `feat/despliegue-aws` (despliegue en AWS).

## 1. Resumen

| Requisito del enunciado | Estado | Qué falta |
|---|---|---|
| Load Balancer | Hecho; falta medir | Probado ante caídas en local. Falta la prueba de rendimiento con k6 en EKS (3.1). |
| Segundo patrón de rendimiento (HPA) | Hecho; falta probar | HPA en los 6 servicios de lógica (mínimo 2, máximo 4, CPU al 70 %). Falta verlo subir y bajar con la carga de k6 (3.1). |
| Replicación (Hot spare) | Hecho; falta probar | Aplicación activa-activa y copia en caliente de cada base en `data-2`. Falta tumbar `data-1` en EKS (3.1). |
| Service Discovery | Hecho | — |
| Cluster | Hecho | Local en kind y en AWS con EKS (4 nodos). Falta correr las pruebas allá (3.1). |
| Health Endpoint Monitoring | Hecho | — |
| Escenario de interoperabilidad | Hecho; falta probar y redactar | Recarga de la billetera con Rapyd (sandbox). Falta la prueba de punta a punta en EKS (3.1) y la redacción del escenario (3.3). |
| Mantener la seguridad del P3 | Hecho | La segmentación por zonas del P3 pasa a NetworkPolicies (`infra/k8s/base/redes.yaml`), aplicadas en EKS. |
| Documento con las 4 vistas | A medias | Elegir la opción A o B de C&C y despliegue y ajustarla a lo construido (3.2). |

## 2. Lo que ya está hecho

### 2.1 Componentes nuevos (tier Distribución)

| Componente | Qué hace | Carpeta |
|---|---|---|
| `Pz_balanceador_lb` | Balanceador propio. Reparte por turnos entre las réplicas de cada módulo, aparta 10 s una réplica que no conecta, reintenta solo las funciones que no hacen daño al repetirse y deja pasar solo las rutas declaradas. Es un monolito modular: un módulo por módulo de la descomposición, cada uno con sus layers. | `Pz_balanceador_lb/` |
| `Pz_registro_sd` | Registro de servicios. Lista en memoria de las réplicas vivas de cada módulo; retira una réplica tras 15 s sin latido. Dos copias activas. | `Pz_registro_sd/` |
| `Pz_latido_sc` | Health Endpoint Monitoring. Va en el mismo Pod de cada microservicio: revisa su `/health` cada 5 s y, si responde, avisa a las dos copias del registro. Al apagarse pide la baja. | `Pz_latido_sc/` |

Los tres están en Go sin librerías externas, con pruebas (`go test -race`) que corren en el CI.

Documentación: vista de capas en `docs/vistas/propuesta-2/capas/` (tier Distribución, piezas de cada componente y carpetas del código).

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

GCP se descartó porque no se pudo activar la facturación con créditos. El despliegue quedó en AWS, con los créditos de la cuenta. Detalle en [despliegue.md](despliegue.md).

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

## 3. Pendientes y cómo resolverlos

### 3.1 Pruebas en EKS (en curso)

Se corren en este orden, guardando la evidencia en `docs/pruebas-aws/<fecha>/` con `infra/pruebas/aws_evidencia.sh`:

1. **Humo:** entrar a la web y a la app móvil, ver el catálogo, pujar. Foto del estado: dónde quedó cada Pod, PostgreSQL 2/2, Mongo con activa, copia y árbitro, Sentinel y RabbitMQ con 3 nodos.
2. **Rendimiento del balanceador y HPA:** k6 dentro del clúster, en el nodo `carga`, contra la query GraphQL `items` (WAF → gateway → balanceador → catálogo). Niveles de 1, 50, 100, 200 y 500 usuarios, con el método de `docs/rendimiento/analisis.md`. Al mismo tiempo se graba `kubectl get hpa` y `kubectl top`. El rango interno del clúster queda exento del límite del WAF solo para esta prueba; el tráfico de internet sigue limitado.
3. **HPA bajando:** sin carga, ver que vuelve a 2 copias.
4. **Caída de `app-1`:** `caida_nodo.py app-1 aws`. Se mide cuántas peticiones fallan.
5. **Caída de `data-1` (Hot spare):** `caida_nodo.py data-1 aws`. Se mide cuánto tarda cada base en promover su copia y cuántas peticiones fallan, y se verifica que los saldos no pierdan ninguna recarga confirmada.
6. **Recarga con Rapyd de punta a punta:** desde la web, pagar con una tarjeta de prueba y ver el saldo nuevo. En EKS la URL de regreso es la IP fija, no `localhost`.

**Por decidir con el resultado de k6:** el HPA en `Pz_api_ag`. Si `kubectl top pods` muestra el gateway cerca de 1 núcleo, se agrega y se actualizan las vistas. Al reducir copias se cortan los WebSockets del precio en vivo y los clientes deben reconectarse.

### 3.2 Vistas

1. Elegir la opción A o B de `docs/vistas/propuesta-2` para C&C y despliegue.
2. Ajustarla a lo construido:
   - Los microservicios no tienen Service: se llega a ellos por el balanceador.
   - La entrada local es HAProxy; en la nube, el balanceador de red de AWS en la IP fija.
   - La nube es AWS (EKS), no GCP.
   - El HPA según lo que se decida en 3.1.
3. Descomposición: agregar la nota de que el balanceador se organiza por sus módulos (ver la vista de capas, sección 4.1.5).

### 3.3 Redacción del escenario de interoperabilidad

La implementación está lista (ver [interoperabilidad-pagos.md](interoperabilidad-pagos.md)). Falta contarlo desde una situación concreta del negocio: un postor quiere recargar su billetera con dinero real, a través de una pasarela de pagos externa, para poder pujar. El escenario tiene que dejar claro:
- Qué pasa cuando el pago se aprueba: el saldo aparece en la billetera una sola vez y el postor puede pujar con él.
- Qué pasa cuando el pago se rechaza o llega alterado: el saldo no cambia y el postor sabe por qué.
- Cómo se mide que se cumple.

Queda como mejora, no como requisito: un proceso que revise solo las recargas que quedaron `PENDING` porque el usuario pagó y no volvió.

### 3.4 Otras opciones de escenario (por si el equipo cambia)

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
