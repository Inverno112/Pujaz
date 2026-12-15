# Informe de confiabilidad de Pujaz (Prototipo 4)

Pruebas de disponibilidad y de no pérdida de datos hechas el 14-dic-2026 sobre el despliegue en AWS (EKS). Este informe reúne los escenarios de calidad, los patrones que los atienden, cómo se probaron, qué se midió y qué falta.

La evidencia en bruto está en `docs/entrega-p4/pruebas-aws/2026-12-14/`. La sección 8 dice qué archivo respalda cada número.

## 1. Alcance

Pujaz tiene que seguir atendiendo cuando falla una máquina completa, no solo un proceso. En el P4 se agregaron cinco patrones para eso:

| Patrón | Para qué sirve en Pujaz | Dónde está |
|---|---|---|
| **Cluster** | Cuatro nodos con papeles fijos: `app-1` y `app-2` para la aplicación, `data-1` y `data-2` para las bases. Si cae una máquina, la otra del mismo papel sigue | `infra/terraform/aws/`, `infra/k8s/base/` |
| **Load Balancer** | Dos niveles. Afuera, el balanceador de red de AWS (NLB) reparte entre los WAF de los dos nodos `app`. Adentro, `Pz_balanceador_lb` reparte cada petición entre las copias de cada microservicio | `infra/k8s/aws/kustomization.yaml`, `Pz_balanceador_lb/` |
| **Service Discovery** | `Pz_registro_sd` lleva la lista de copias vivas de cada microservicio. El balanceador la consulta y deja de mandar trabajo a una copia que desapareció | `Pz_registro_sd/` |
| **Health Endpoint Monitoring** | `Pz_latido_sc` vive en el mismo Pod de cada microservicio, revisa su `/health` cada 5 s y solo si responde avisa al registro. Una copia sin latido sale de la lista a los 15 s | `Pz_latido_sc/` |
| **Hot spare (copia en caliente)** | Cada base tiene una copia activa y otra pasiva, una en cada nodo de datos, que se mantiene al día todo el tiempo. Si cae la activa, la pasiva toma su lugar sola | `infra/k8s/base/datos.yaml` |

Quedan fuera de este informe el rendimiento (`docs/entrega-p4/rendimiento/` y `docs/entrega-p4/p4-pendientes.md` 2.8) y la seguridad (`docs/escenarios/escenario-1/`, `Pz_waf_fw/README.md`).

## 2. Escenarios de calidad

### 2.1 Escenario C1: cae un nodo de aplicación

| Elemento | Descripción |
|---|---|
| **Fuente** | Falla de la infraestructura: AWS retira la máquina o se apaga por mantenimiento |
| **Estímulo** | Se pierde por completo el nodo `app-1`, con todas sus copias: WAF, proxies, gateway, balanceador, registro y microservicios |
| **Artefacto** | La cadena que atiende al usuario: NLB → WAF → proxy → `pz-api-ag` → `pz-balanceador-lb` → microservicios |
| **Ambiente** | Operación normal, con usuarios consultando el catálogo sin parar |
| **Respuesta** | El NLB deja de mandar tráfico al nodo caído y el otro nodo atiende todo. Kubernetes vuelve a crear las copias perdidas en `app-2`. Cuando `app-1` regresa, el descheduler reparte de nuevo las copias entre los dos nodos |
| **Medida de la respuesta** | Menos del 1 % de peticiones fallidas durante la caída. Ninguna ventana sin respuesta de más de 5 s |

### 2.2 Escenario C2: cae el nodo de datos que tiene las bases activas

| Elemento | Descripción |
|---|---|
| **Fuente** | Falla de la infraestructura, de dos formas: un apagado ordenado (mantenimiento: se vacía el nodo antes de apagarlo) o un corte de golpe (la máquina deja de existir sin aviso) |
| **Estímulo** | Se pierde el nodo de datos con las copias activas de las 6 bases: PostgreSQL de usuarios, subastas y billetera, MongoDB de catálogo y postpuja, y Redis de notificaciones |
| **Artefacto** | Las bases de datos y los servicios que escriben en ellas. La prueba usa la billetera, porque ahí perder una escritura es perder dinero de un usuario |
| **Ambiente** | Operación normal, con lecturas continuas y una recarga de saldo por segundo |
| **Respuesta** | La copia pasiva de cada base, en el otro nodo de datos, se promueve a activa. Los servicios se reconectan a la nueva activa sin que nadie los toque. Ninguna recarga que el sistema haya confirmado al usuario se pierde |
| **Medida de la respuesta** | **0 escrituras confirmadas perdidas**: el saldo final es igual al inicial más las recargas confirmadas. Ventana con fallos vista por el usuario de **30 s o menos**. Cada base vuelve a tener una activa sin intervención manual |

### 2.3 Escenario C3: vuelve el nodo caído y luego cae el otro

| Elemento | Descripción |
|---|---|
| **Fuente** | Recuperación de la infraestructura, seguida de una segunda falla |
| **Estímulo** | Regresa el nodo de datos caído (D3). Más tarde cae el otro nodo de datos, que ahora tiene las activas (D4) |
| **Artefacto** | Las 6 bases de datos |
| **Ambiente** | Después de una falla, con el sistema atendiendo |
| **Respuesta** | El nodo que vuelve entra como copia pasiva y se pone al día solo. Si después cae el nodo activo, el papel de activo vuelve al primero: los nodos se turnan |
| **Medida de la respuesta** | Cada base tiene otra vez 2 copias sanas sin intervención manual. En D4 se cumple lo mismo que en C2 |

## 3. Cómo funciona cada base ante la caída

| Base | Mecanismo | Cómo decide quién es la activa | Escritura confirmada |
|---|---|---|---|
| PostgreSQL ×3 | Operador CloudNativePG 1.30.3: un `Cluster` de 2 instancias por base | El operador vigila las instancias; si la activa no está sana, promueve la copia y mueve el Service `-rw` hacia ella | Réplica síncrona preferida (`synchronous: any 1, dataDurability: preferred`): con las dos copias vivas, la confirmación espera a que la copia la tenga; con una sola, sigue sin esperar |
| MongoDB ×2 | Replica set de 2 miembros con datos y 1 árbitro (en un nodo `app`) | Elección entre los miembros: el árbitro da el voto que falta para tener mayoría (2 de 3) | Mayoría del replica set |
| Redis | Principal y copia, con un centinela (Redis Sentinel) en un nodo `app` | El centinela ve caído al principal y promueve la copia. Notificaciones pregunta a Sentinel quién es el principal | Asíncrona: puede perderse lo último escrito. Solo guarda avisos en tiempo real, no dinero |
| RabbitMQ | Clúster de 3 miembros, uno por máquina (prefiere los nodos de datos y `app-1`), con colas quórum (`default_queue_type = quorum`) | Cada cola elige su líder entre los nodos que quedan | Mayoría de los nodos |

Para que no caigan las dos copias de una base a la vez, cada copia va en un nodo de datos distinto (`podAntiAffinity` sobre los nodos con `pujaz/rol: datos`). El árbitro de Mongo y el centinela de Redis van en un nodo `app`, para que su voto no caiga junto con una de las copias.

## 4. Cómo se probó

1. **Tráfico de fondo** (`infra/pruebas/caida_nodo.py`, desde fuera del clúster, por `https://pujaz.duckdns.org`):
   - 3 hilos de lectura (query `items`, una cada 0,5 s por hilo) y 1 hilo de escritura (`deposit` de 1 peso por segundo, con usuario autenticado).
   - Cada petición tiene 5 s de límite. Pasado ese tiempo cuenta como fallo.
   - Se mantiene por debajo de las 10 peticiones/s por IP que permite el WAF, para medir la caída y no ese límite.
2. **Antes de la caída:** se registra el saldo del usuario y se deja correr el tráfico 10 s.
3. **La caída:**
   - Ordenada (`aws`): el grupo de nodos de EKS pasa a 0 máquinas. EKS vacía el nodo (los Pods se cierran bien) y lo apaga.
   - De golpe (`aws-golpe`): `aws ec2 terminate-instances` sobre la máquina. El grupo de nodos pone una nueva.
4. **Vigilancia** (`infra/pruebas/aws_evidencia.sh caida`):
   - Foto del clúster antes y después: nodos, Pods y estado de cada base.
   - Cada 5 s se anota qué copia es la activa de cada base y en qué nodo está (archivo `activos-*.txt`).
5. **Al final:** se compara el saldo final con el inicial más las recargas confirmadas. Si falta algo, la prueba imprime `PÉRDIDA`.
6. **Antes de cada escenario de datos** se dejan todas las activas en el nodo que se va a tumbar (`aws_evidencia.sh activar-en data-N`): cambio de activa pedido a CloudNativePG, prioridad en Mongo y `sentinel failover` en Redis. Así la caída golpea a las 6 bases a la vez.

Los escenarios corrieron uno tras otro, esperando entre cada uno a que todo estuviera sano (2 copias por base, todos los Pods corriendo).

## 5. Resultados

### 5.1 C1: caída de `app-1`

| Prueba | Peticiones | Fallos | Lentas (más de 1 s) | Más lenta |
|---|---|---|---|---|
| EKS, caída ordenada de `app-1` | 555 | **0** | 1 | 1,3 s |
| kind (local), `app-1` ordenada y de golpe | ~555 cada una | 3 | — | menos de 1 s sin respuesta |
| kind (local), `app-2` ordenada y de golpe | ~555 cada una | 3 | — | menos de 1 s sin respuesta |
| kind, antes de los patrones del P4 | — | — | — | ~50 s sin respuesta |

- **Cumple:** 0 % de fallos en EKS (la meta era menos de 1 %).
- **Hallazgo:** al volver `app-1`, las copias se quedaron todas en `app-2` (98 % de CPU contra 9 %). Kubernetes reparte al crear un Pod, no después. Se arregló con el **descheduler** (`infra/k8s/plataforma/descheduler.yaml`): cada minuto saca los Pods que rompen la regla de "una copia por nodo" y el planificador los pone en el nodo que volvió. En la prueba sacó 4 Pods (postpuja, balanceador, proxy móvil y notificaciones) y cada componente quedó con una copia en cada nodo.

### 5.2 C2, D1: caída ordenada de `data-1`

Antes de la caída: las 3 PostgreSQL y Redis activas en `data-1`, Mongo en `data-2`.

| Medida | Resultado |
|---|---|
| Peticiones | 1082 |
| Fallos | **0** |
| Lentas (más de 1 s) | 16; la más lenta, 1,7 s |
| Recargas confirmadas / sin confirmar | 186 / 0 |
| Saldo | 500 000 → 500 186: subió **exactamente** lo confirmado |
| PostgreSQL ×3 | CloudNativePG vio que su activa estaba en un nodo que se iba a vaciar e hizo un **cambio ordenado** a la copia (`SwitchingOver`). Las 3 quedaron activas en `data-2` a las 21:46:16 |
| Redis | Sentinel marcó caído al principal a las 21:46:21,6 y promovió la copia a las 21:46:22,8: **1,2 s** |
| Mongo | Ya estaba activo en `data-2`: no cambió |

**Cumple:** 0 fallos y 0 pérdida.

### 5.3 C2, D2: caída de golpe de `data-1`

Antes de la caída: PostgreSQL ×3 y Mongo ×2 activos en `data-1`; Redis en `data-2` (ver 5.6).

| Medida | Resultado |
|---|---|
| Peticiones | 1063 |
| Fallos | **5** (todos por tiempo agotado), entre los segundos 12,4 y 22,9 de la prueba: **ventana de 10,6 s** |
| Tramo más largo sin ninguna respuesta buena | 5,4 s |
| Lentas (más de 1 s) | 6; la más lenta, 5,2 s |
| Recargas confirmadas / sin confirmar | 166 / 7 |
| Saldo | 500 186 → 500 352: subió **exactamente** lo confirmado |
| Mongo ×2 | Sin activa a las 22:00:32 y con nueva activa en `data-2` a las 22:00:47: **entre 15 y 20 s** después del corte (22:00:27) |
| PostgreSQL ×3 | CloudNativePG declaró enferma a la activa e inició la promoción (`FailingOver`) a las ~22:02:40. Las 3 quedaron activas en `data-2` a las 22:02:48 |

**Cumple la medida:** la ventana con fallos fue de 10,6 s (meta: 30 s o menos) y no se perdió ninguna recarga confirmada.

- Las 7 recargas sin confirmar no se aplicaron. El saldo subió 166, no 173. El usuario vio un error y puede repetirlas sin que se le cobre dos veces.
- **Por aclarar:** CloudNativePG registra la promoción unos 2 min 20 s después del corte. Pero el cliente siguió recargando casi sin errores en ese tiempo, y los logs de billetera no muestran errores de base. Los datos no cuadran con una billetera sin base durante 2 minutos. Una explicación posible es que, con `terminate-instances`, la máquina se apaga de forma ordenada durante un rato antes de desaparecer. Falta comprobarlo con la hora exacta en que la instancia dejó de existir (en el historial de EC2) y con los logs de la base.

### 5.4 C3, D3: vuelta de `data-1`

| Después de | Todo sano a las | Estado |
|---|---|---|
| D1 | 21:50:38 | Las 6 bases con 2 copias sanas; `data-1` entró como copia pasiva y `data-2` siguió activo |
| D2 | 22:09:11 | Igual. El grupo de nodos puso una máquina nueva (creada a las 22:02:10). Los discos de las bases (EBS) se volvieron a montar en ella y cada copia se puso al día sola |

Además, Mongo, por la prioridad configurada, devolvió el papel de activo al miembro de `data-1` cuando este estuvo al día.

### 5.5 C3, D4: caída ordenada de `data-2` siendo el activo

Antes de la caída: **las 6 bases activas en `data-2`**.

| Medida | Resultado |
|---|---|
| Peticiones | 1060 |
| Fallos | **6** (todos lecturas, por tiempo agotado), entre los segundos 85,3 y 95,7: **ventana de 10,4 s** |
| Tramo más largo sin ninguna respuesta buena | 10,4 s |
| Lentas (más de 1 s) | 10; la más lenta, 1,3 s |
| Recargas confirmadas / sin confirmar | 186 / 0 |
| Saldo | 500 352 → 500 538: subió **exactamente** lo confirmado |
| Cambio de activo | Entre las 22:10:12 y las 22:11:38 se vació `data-2`; a las 22:12:00 las 6 bases ya estaban activas en `data-1`: PostgreSQL ×3 (cambio ordenado de CloudNativePG), Mongo ×2 (elección) y Redis (Sentinel) |

**Cumple:** 10,4 s con fallos (meta: 30 s o menos), 0 pérdida y el papel de activo volvió a `data-1`: los nodos se turnan. Es la única prueba en la que las 6 bases cambiaron de activo a la vez.

- Los fallos llegaron unos 75 s después de pedir el apagado. Es el momento en que EKS terminó de vaciar el nodo y cerró los Pods de las bases; antes de eso, el nodo seguía atendiendo.

### 5.6 Problemas de la propia prueba

- **D2 no tumbó a Redis activo.** El paso que deja todas las activas en `data-1` antes de D2 no logró mover a Redis ni, dentro de su espera de 3 minutos, a Mongo. Mongo sí recibió la prioridad, pero lo más probable es que su copia todavía se estuviera poniendo al día después de D1: Mongo solo pasa el papel de activo a un miembro al día. Sentinel también rechaza el cambio si la copia está sincronizando. Por eso Redis se probó en D1 y D4, Mongo en D2 y D4, y PostgreSQL en las tres.
- **Hueco en la vigilancia de D1:** la lectura cada 5 s se quedó sin respuesta del clúster durante 1,5 min mientras se vaciaba el nodo. Las horas exactas se sacaron de los eventos de CloudNativePG y del log de Sentinel.

## 6. Resumen contra las medidas

| Escenario | Medida | Resultado | ¿Cumple? |
|---|---|---|---|
| C1 caída de `app-1` (EKS) | menos de 1 % de fallos; ningún hueco de más de 5 s | 0 % de fallos; la más lenta 1,3 s | Sí |
| C2 D1 caída ordenada de `data-1` | 0 pérdida; ventana de 30 s o menos | 0 pérdida; 0 fallos | Sí |
| C2 D2 caída de golpe de `data-1` | 0 pérdida; ventana de 30 s o menos | 0 pérdida; 10,6 s con 5 fallos de 1063 | Sí |
| C3 D3 vuelta del nodo | 2 copias sanas sin intervención | Sí, tras D1 y tras D2 | Sí |
| C3 D4 caída de `data-2` activo (las 6 bases) | 0 pérdida; ventana de 30 s o menos | 0 pérdida; 10,4 s con 6 fallos de 1060; activo de vuelta en `data-1` | Sí |

## 7. Límites conocidos

- **Una sola zona de AWS.** Los 4 nodos están en `us-east-1a`, porque los discos EBS de las bases quedan atados a una zona. Si cae la zona entera, cae Pujaz. Repartir en dos zonas exigiría que cada copia de base use su propio disco en su zona; CloudNativePG y Mongo ya replican por red, así que es posible, pero no se hizo.
- **Una petición en vuelo puede fallar.** Si iba hacia el nodo que cae, el usuario ve un error y la repite. En las pruebas fue como mucho 5 de 1063.
- **Redis replica de forma asíncrona.** Puede perder los últimos avisos en tiempo real. No guarda dinero ni pujas.
- **Réplica síncrona "preferida" en PostgreSQL.** Con las dos copias vivas, ninguna escritura confirmada se pierde. Si la copia ya estaba caída y luego cae la activa, se pierde lo escrito desde la primera caída. Es el precio de no frenar las escrituras cuando queda una sola copia.
- **Un solo centinela de Redis.** Si cae `app-1` (donde prefiere estar) y justo después el principal de Redis, no hay quién promueva la copia hasta que Kubernetes reponga el centinela en `app-2` (menos de un minuto). Con 3 centinelas se evitaría.
- **Si caen los dos registros de servicios,** el balanceador sigue con la última lista que conocía; no ve copias nuevas hasta que vuelva uno.
- **Tiempo de promoción de PostgreSQL ante un corte de golpe:** ver "Por aclarar" en 5.3.

## 8. Evidencia

Todo en `docs/entrega-p4/pruebas-aws/2026-12-14/`:

| Escenario | Resultado del cliente | Quién era activo, cada 5 s | Estado antes y después |
|---|---|---|---|
| C1 `app-1` | `caida-app-1-aws.txt` | — | `foto-antes-caida-app-1.txt`, `foto-despues-caida-app-1.txt` |
| D1 | `caida-D1-data-1-ordenada.txt` | `activos-D1-data-1-ordenada.txt` | `foto-antes-caida-D1-…`, `foto-despues-caida-D1-…` |
| D2 | `caida-D2-data-1-golpe.txt` | `activos-D2-data-1-golpe.txt` | `foto-antes-caida-D2-…`, `foto-despues-caida-D2-…` |
| D4 | `caida-D4-data-2-activo.txt` | `activos-D4-data-2-activo.txt` | `foto-antes-caida-D4-…`, `foto-despues-caida-D4-…` |

Para repetir las pruebas: `infra/pruebas/aws_evidencia.sh caida <nodo> aws|aws-golpe <etiqueta>` y `infra/pruebas/aws_evidencia.sh activar-en data-N`.
