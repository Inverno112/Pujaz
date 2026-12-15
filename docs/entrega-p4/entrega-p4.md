# Pujaz: entrega del Prototipo 4

Pujaz es un sistema de subastas en línea: los postores recargan su billetera, pujan en tiempo real por lotes del catálogo y, al cerrar la subasta, el ganador paga y recibe la pieza. Este documento resume lo que se construyó en el Prototipo 4, cómo responde a cada requisito del enunciado y qué se midió. Cada sección enlaza al documento con el detalle.

## 1. Requisitos del enunciado y dónde se cumplen

| Requisito | Cómo se cumple en Pujaz | Detalle |
|---|---|---|
| **Load Balancer** | Dos niveles. Afuera, el balanceador de red de AWS (NLB) reparte entre los WAF de los dos nodos de aplicación. Adentro, `Pz_balanceador_lb` (componente propio, en Go) reparte cada petición entre las copias de cada microservicio, aparta las que no responden y reintenta solo lo que es seguro repetir | Sección 3; `Pz_balanceador_lb/README.md` |
| **Segundo patrón de rendimiento** | Autoescalado horizontal (HPA): cada servicio de lógica pasa de 2 a 4 copias cuando su CPU supera el 70 % | Sección 4.2; `infra/k8s/base/hpa.yaml` |
| **Replicación (Hot spare)** | Cada base de datos tiene una copia activa y una pasiva, al día todo el tiempo, en nodos distintos. Si cae la activa, la pasiva toma su lugar sola | Sección 5; `docs/entrega-p4/confiabilidad/informe.md` |
| **Service Discovery** | `Pz_registro_sd` (propio, en Go): lista de copias vivas de cada microservicio, que el balanceador consulta | Sección 3 |
| **Cluster** | Kubernetes con 4 nodos en pares: `app-1`/`app-2` (aplicación, activo-activo) y `data-1`/`data-2` (bases, activo-pasivo). Local en kind y en la nube en Amazon EKS | Sección 2; `docs/despliegue/despliegue.md` |
| **Health Endpoint Monitoring** | `Pz_latido_sc` (propio, en Go) va junto a cada microservicio, revisa su `/health` cada 5 s y, si responde, avisa al registro | Sección 3 |
| **Escenario de interoperabilidad** | Recarga de la billetera con una pasarela de pagos real (Rapyd, sandbox), detrás de un puerto y un adaptador | Sección 6; `docs/entrega-p4/interoperabilidad-pagos.md` |
| **Mantener la seguridad del P3** | Canal seguro TLS con certificado público, WAF con ModSecurity y OWASP CRS, y la segmentación de red del P3 reproducida con NetworkPolicies | Sección 7 |
| **Vistas de arquitectura** | C&C, despliegue, capas y descomposición, ajustadas a lo construido | `docs/vistas/` |

## 2. Dónde corre

| | Local | Nube |
|---|---|---|
| Plataforma | kind (Kubernetes en Docker) | **Amazon EKS** 1.37, región `us-east-1` |
| Nodos | 4 nodos más el de control | 4 máquinas EC2 `m7i-flex.large` (2 vCPU, 8 GB), un grupo de nodos por cada una |
| Entrada | HAProxy hacia los dos nodos de aplicación | NLB con IP fija y el nombre `pujaz.duckdns.org`, certificado de Let's Encrypt |
| Imágenes | Construidas en la máquina | Amazon ECR, construidas y subidas por GitHub Actions |
| Cómo se levanta | `infra/local.sh arriba` | `infra/aws.sh arriba` (Terraform + `kubectl`), unos 20 min |

**Por qué AWS:** la vista original estaba pensada para Google Cloud, pero allí no se pudo pagar con créditos; en AWS sí había. El clúster por dentro es el mismo (`docs/despliegue/despliegue.md`, "Por qué AWS y no GCP").

**CI/CD:** con un push a la rama de despliegue, GitHub Actions construye y sube a ECR solo las imágenes que cambiaron y, si el clúster está prendido, despliega. Entra a AWS por OIDC con un rol que solo acepta esa rama: no hay llaves de AWS guardadas en GitHub. Los secretos de la aplicación no pasan por GitHub.

**Costo:** unos US$0,55 por hora mientras el clúster está prendido. Se prende para probar y se apaga al terminar; la IP fija, las imágenes y el certificado se conservan para volver a subir igual.

## 3. Cómo viaja una petición

```
Usuario ── HTTPS ──▶ NLB (IP fija) ──▶ Pz_waf_fw ──▶ Pz_web_rp / Pz_movil_rp ──▶ Pz_api_ag (GraphQL)
                     (app-1 o app-2)   (TLS, ModSecurity)   (proxies)
Pz_api_ag ──▶ Pz_balanceador_lb ──▶ copia elegida del microservicio ──▶ su base (activa en data-1 o data-2)
                    │
                    └── consulta ──▶ Pz_registro_sd ◀── latido cada 5 s ── Pz_latido_sc (junto a cada copia)
```

- Cada nodo de aplicación tiene una copia de toda la cadena. El NLB manda cada conexión a uno de los dos.
- Los microservicios no tienen un Service de Kubernetes propio: solo se llega a ellos por el balanceador, que conoce sus copias por el registro.
- El balanceador prefiere las copias de su mismo nodo y, si una no conecta, la aparta 10 s y prueba con otra.

## 4. Rendimiento

### 4.1 Load Balancer

Prueba con k6 dentro del clúster, en una máquina aparte que solo se prende para la prueba, contra la consulta del catálogo (WAF → gateway → balanceador → catálogo). Se sube la cantidad de usuarios hasta el primer nivel con errores y luego se busca por mitades entre el último sin errores y el primero con errores.

| Medición | Rodilla | Techo | Notas |
|---|---|---|---|
| P3, Codespace de 4 núcleos con Docker Compose | 510 usuarios | ~37 peticiones/s | `docs/entrega-p4/rendimiento/analisis.md` |
| P4, EKS, primera medición | 1718 usuarios | ~475 peticiones/s | La carga quedó casi toda en un nodo (ver 4.3) |
| **P4, EKS, carga repartida y WAF con ModSecurity** | **3109 usuarios** | ~410 peticiones/s | Los dos nodos al 97–98 % de CPU. `docs/entrega-p4/rendimiento/analisis-eks.md` |

### 4.2 HPA

Con carga, el catálogo subió de 2 a 3 copias con 93 % de CPU y a 4 con 123 %. Sin carga volvió a 2 en unos 5 minutos. Los demás servicios se quedaron en 2, porque la prueba no los usa.

### 4.3 Lo que enseñaron las pruebas

- **Kubernetes reparte al crear, no después.** Tras la caída de un nodo de aplicación, las copias se quedaron en el otro nodo (98 % de CPU contra 9 %). Se agregó el **descheduler**, que cada minuto vuelve a repartir los Pods.
- **k6 necesita memoria.** Con 4 GB se cayó en 1500 usuarios; la máquina de carga pasó a 8 GB.
- **ModSecurity cuesta CPU.** Revisar el cuerpo de cada petición con OWASP CRS suma unos 2,5 ms por petición, y en la rodilla el WAF es el componente que más consume (~0,84 núcleos por copia). Es la causa más probable de que el techo bajara de ~475 a ~410 peticiones/s.
- **Repartir la carga casi duplicó la rodilla** (de 1718 a 3109 usuarios). El cuello de botella ahora es la CPU de los dos nodos de aplicación; el HPA llevó el catálogo a 4 copias, pero sin más nodos no hay más CPU que repartir.

## 5. Confiabilidad

Detalle completo, con escenarios de calidad, método y evidencia: `docs/entrega-p4/confiabilidad/informe.md`.

| Prueba en EKS | Fallos vistos por el usuario | Escrituras confirmadas perdidas |
|---|---|---|
| Caída de `app-1` | 0 de 555 | — |
| D1: caída ordenada de `data-1` | 0 de 1082 | 0 de 186 |
| D2: caída de golpe de `data-1` | 5 de 1063, en 10,6 s | 0 de 166 |
| D3: vuelta de `data-1` | — | Las 6 bases con 2 copias sanas sin intervención |
| D4: caída de `data-2` con las 6 bases activas en él | 6 de 1060, en 10,4 s | 0 de 186 |

- **Cómo se comprueba que no se pierde nada:** durante cada caída se hace una recarga de 1 peso por segundo y al final se compara el saldo con las recargas confirmadas. En las tres caídas de datos, el saldo subió exactamente lo confirmado.
- **Cada base tiene su mecanismo:** CloudNativePG para PostgreSQL (usuarios, subastas, billetera), replica set con árbitro para MongoDB (catálogo, postpuja), Sentinel para Redis (notificaciones) y colas quórum en RabbitMQ.
- **Límite principal:** los 4 nodos están en una sola zona de AWS, porque los discos de las bases van atados a una zona. Se tolera la caída de una máquina, no la de la zona entera.

## 6. Interoperabilidad: recarga con pasarela de pagos

Un postor que se quedó sin saldo en medio de una subasta paga con tarjeta en la página de la pasarela y vuelve a Pujaz con el saldo acreditado. Pujaz no le cree al navegador: cuando el postor vuelve, le pregunta a la pasarela el estado real del pago y acredita solo si está aprobado, si es de esa recarga y si el monto y la moneda coinciden.

- **Patrones:** Puertos y Adaptadores (puerto `PasarelaPagos` en la billetera) y Anti-Corruption Layer (cada adaptador traduce el API de su pasarela al modelo de Pujaz).
- **Medidas:** un pago aprobado se acredita exactamente una vez, aunque se confirme varias veces a la vez; los rechazados, vencidos, alterados o ajenos no cambian el saldo; ninguna llave llega al navegador; cambiar de pasarela es cambiar una variable.

Escenario completo, casos y pruebas: `docs/entrega-p4/interoperabilidad-pagos.md`.

## 7. Seguridad mantenida del P3

| Medida del P3 | En el P4 |
|---|---|
| Canal seguro (TLS) | El WAF termina TLS con un certificado de Let's Encrypt para `pujaz.duckdns.org`. Navegador y app confían en él sin pasos extra |
| WAF | `Pz_waf_fw`: Nginx con **ModSecurity y OWASP CRS** (paranoia 1). Revisa URL, cabeceras y cuerpo JSON de GraphQL. Una inyección SQL, un XSS o un recorrido de rutas dentro de una variable GraphQL dan 403. Se mantienen los límites de frecuencia, las listas de IP y las reglas propias |
| Segmentación de red | En Compose eran redes de Docker; en Kubernetes son NetworkPolicies (`infra/k8s/base/redes.yaml`): todo bloqueado por defecto y una regla por cada camino permitido. Comprobado en EKS con un Pod intruso: antes llegaba a 7 servicios internos, después a ninguno |
| Secretos | Llaves de Rapyd, contraseñas y certificados solo en `.env`, en un Secret de Kubernetes y fuera del repositorio. El CI/CD no los toca |

Para las pruebas de carga, la red interna del clúster queda exenta de los límites de frecuencia del WAF solo mientras corre la prueba; al terminar se quita sola.

## 8. Cómo reproducir

```bash
infra/aws.sh arriba                                     # sube el clúster y despliega (~20 min)
infra/pruebas/aws_evidencia.sh caida app-1 aws          # caída de un nodo de aplicación
infra/pruebas/aws_evidencia.sh activar-en data-1        # todas las bases activas en data-1
infra/pruebas/aws_evidencia.sh caida data-1 aws-golpe   # caída de golpe del nodo de datos
infra/pruebas/aws_evidencia.sh carga rodilla "1000 1500 2000" 500   # búsqueda de la rodilla
infra/aws.sh abajo                                      # apaga todo lo que cobra por hora
```

Toda la evidencia de las pruebas del 14-dic está en `docs/entrega-p4/pruebas-aws/2026-12-14/`.
