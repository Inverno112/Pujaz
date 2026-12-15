# Despliegue de Pujaz en la nube

Cómo llevar a la nube lo que hoy corre en kind (`infra/local.sh arriba`), sin cambiar la vista de
despliegue: 4 nodos (`app-1`, `app-2`, `data-1`, `data-2`), HPA en los servicios de lógica y cada
base con su copia en el segundo nodo de datos.

El camino principal es **AWS con EKS**. El de **GKE** queda documentado más abajo como alternativa.

### Por qué AWS y no GCP

El plan inicial era GKE (PR #65). Se cambió a AWS porque en GCP no se pudo pagar con créditos:

- Los créditos de prueba de la cuenta de quien maneja el despliegue ya habían vencido.
- Al crear una cuenta de facturación nueva, Google la rechazó (error `OR_BACR2_59`).
- Una compañera activó sus créditos, pero no aparecieron en ninguna cuenta de facturación ni proyecto,
  así que no se pudieron enlazar al proyecto.

En AWS sí había créditos disponibles (US$100 del plan gratuito, que no genera cobros reales). EKS da lo
mismo que pedía el plan de GKE: Kubernetes administrado con los 4 nodos de la vista de despliegue. Los
manifiestos de `infra/k8s/base` no cambian; solo cambia la capa de la nube (Terraform, overlay y
script). Si se consiguen los créditos de GCP, la sección de GKE sigue sirviendo.

| Pieza | Estado |
|---|---|
| Manifiestos de Kubernetes (`infra/k8s/base`): HPA, CloudNativePG, replica set de Mongo, Redis Sentinel, RabbitMQ de 3 miembros | Listos |
| AWS: Terraform (`infra/terraform/aws/`), overlay (`infra/k8s/aws/`) y script (`infra/aws.sh`) | Listos |
| Pasarela de pagos Rapyd (PR #64) | Integrada en developcito |
| GKE: Terraform y overlay | Por escribir (solo si se vuelve a GCP) |

## AWS (EKS)

### Quién hace qué

| Paso | Quién | Qué |
|---|---|---|
| 1 | Quien despliega | Conecta la CLI de AWS (una vez) |
| 2 | `infra/aws.sh arriba` → Terraform | Red, clúster EKS, 4 nodos, complementos y registro de imágenes (ECR) |
| 3 | `infra/aws.sh arriba` → Docker | Construye y sube las 13 imágenes propias que falten |
| 4 | `infra/aws.sh arriba` → `kubectl` | Operador de PostgreSQL, Secrets, manifiestos, certificado y URLs públicas |
| 5 | Quien despliega | Prueba y, al terminar, `infra/aws.sh abajo` |

### 1. Antes de la primera vez

- Herramientas: `aws` (CLI v2), `terraform`, `kubectl` (versión cercana a la del clúster, 1.37) y Docker.
- CLI conectada con un usuario de IAM con permisos de administrador: `aws configure` (región
  `us-east-1`) y comprobar con `aws sts get-caller-identity`. La llave queda en `~/.aws/`, nunca en el repo.
- `.env` en la raíz, igual que para Compose (con `POSTGRES_PASSWORD`, `JWT_SECRET` y las llaves de Rapyd).
- Presupuesto con alerta en la consola de AWS (Billing → Budgets), por ejemplo de US$10.

### 2. Lo que crea Terraform (`infra/terraform/aws/`)

| Recurso | Para qué |
|---|---|
| VPC con 2 subredes públicas, sin NAT Gateway | Red propia; los nodos salen a internet sin pagar NAT |
| Clúster EKS (Kubernetes 1.37) | Plano de control administrado por AWS |
| 4 grupos de nodos de 1 nodo `m7i-flex.large` (2 vCPU, 8 GB) | `app-1`, `app-2`, `data-1`, `data-2`, con las etiquetas `pujaz/rol` y `pujaz/nodo` |
| Taint `role=data:NoSchedule` en `data-1` y `data-2` | Solo las bases y sus copias van ahí |
| Complementos: VPC CNI (con prefijos de IP), CoreDNS, kube-proxy, Pod Identity, driver de discos EBS y metrics-server | Red de los pods, DNS, discos de las bases y métricas del HPA |
| Grupo de nodos `carga` (`c7i-flex.large`), en 0 máquinas | Solo se prende durante la prueba de rendimiento, para que k6 no le quite cómputo a los 4 nodos de la vista |
| Repositorios de ECR | Imágenes propias |
| IP elástica de la entrada | Dirección fija del balanceador: la URL y el certificado son los mismos cada vez que se sube |

- **Cuotas de la cuenta:** los 4 nodos On-Demand suman 8 vCPU. La cuota inicial del plan gratuito
  era de 5; se pidió subirla en Service Quotas (código `L-1216C47A`) y AWS la aprobó. Si una cuenta
  nueva no la tiene, la variable `nodos_spot` (por ejemplo `["app-2", "data-2"]`) manda esos nodos a
  Spot, que tiene otra cuota aparte; AWS puede reclamar esas máquinas con 2 minutos de aviso.
- **Una sola zona para los nodos:** un disco EBS solo se monta en su zona.
- **Sin secretos en Terraform:** los Secrets los crea el script con `kubectl`.

### 3. Subir, revisar y bajar

```bash
infra/aws.sh preparar    # sin clúster: repositorios, IP fija, certificado e imágenes (lo lento)
infra/aws.sh arriba      # ~20 min (EKS tarda ~10)
infra/aws.sh estado      # nodos, pods, HPA, bases y la URL
infra/aws.sh movil       # comando para compilar la app móvil contra la nube
infra/aws.sh imagenes    # después de cambiar código (con commit): sube solo lo que cambió
infra/aws.sh config      # vuelve a cargar secretos (.env), certificado y URLs públicas
infra/aws.sh abajo       # borra clúster y red; deja imágenes, IP fija y certificado
infra/aws.sh abajo-todo  # borra también las imágenes y la IP fija
```

- **Entrada:** un balanceador de red de AWS (NLB) con la IP elástica fija, en la subred de los
  nodos, hacia el WAF de cada nodo app. Web en `https://<IP>:8080` y app móvil en `:8081`. El
  certificado se genera una vez para esa IP (fuera del repo, en `~/.pujaz-aws-certs`) y se reutiliza;
  el script pone `CORS_ORIGIN` y `PAGOS_URL_REGRESO` con la IP. El navegador muestra la advertencia
  de certificado autofirmado; la app móvil confía en la CA que se le pasa al compilar.
- **App móvil:** se compila una vez con lo que imprime `infra/aws.sh movil` (URL y CA) y sirve en
  cada subida mientras no se borre la IP fija (`abajo-todo`).
- **Imágenes:** se construyen en `linux/amd64` (los nodos son x86). En un Mac ARM usa emulación y
  tarda. La etiqueta de cada una es la huella de su carpeta en el último commit: solo se
  reconstruye lo que cambió.
- **`abajo`** primero borra el namespace (suelta el balanceador y los discos de las bases, que
  Terraform no conoce), luego destruye y al final lista lo que pudiera seguir cobrando: debe salir vacío.

#### CI/CD con GitHub Actions (`.github/workflows/imagenes-aws.yml`)

Construir las 13 imágenes en un Mac ARM y subirlas por una conexión lenta es lo más pesado del
despliegue. Con el CI/CD, el push a `feat/despliegue-aws` basta: GitHub construye y despliega.

| Job | Qué hace |
|---|---|
| `imagenes` (CI) | `infra/aws.sh subir`: construye en amd64 y sube a ECR solo las imágenes cuya carpeta cambió (misma etiqueta que el script local) |
| `despliegue` (CD) | Si el clúster está prendido, `infra/aws.sh desplegar`: aplica el overlay con esas imágenes y espera. Si está apagado, no hace nada; `arriba` usará las imágenes ya subidas |

- **Se dispara** con push a `feat/despliegue-aws` que cambie código (`Pz_*`), el contrato,
  `infra/k8s`, `infra/aws.sh` o el propio workflow; también a mano desde la pestaña Actions.
  Un push solo de documentos no lo dispara.
- **Credenciales sin llaves:** GitHub firma un token OIDC para el job y AWS lo cambia por
  credenciales temporales del rol `pujaz-ci` (`infra/terraform/aws/ci.tf`). El rol solo acepta la
  rama `feat/despliegue-aws` del fork `dasayo/Pujaz`, solo puede subir a los repositorios `pz-*` de
  ECR y entra al clúster con una entrada de acceso de EKS.
- **Variables del repositorio** (Settings → Secrets and variables → Actions → Variables):
  `AWS_ROL_CI` = salida `rol_ci` de Terraform; `CD_PAUSADO` = `1` para que no despliegue (por
  ejemplo, durante las pruebas de caída), aunque igual sube imágenes.
- **Lo que no hace:** los secretos (`.env`), el certificado y el dominio no pasan por GitHub. Se
  cargan desde el computador con `infra/aws.sh config`, que manda pocos kilobytes. Subir o bajar el
  clúster (`arriba`/`abajo`) también es local, porque el estado de Terraform solo está ahí.

### 4. Comprobar y probar

```bash
export KUBECONFIG=$PWD/infra/terraform/aws/kubeconfig
kubectl get nodes -L pujaz/rol,pujaz/nodo,eks.amazonaws.com/capacityType
kubectl -n pujaz get pods -o wide        # servicios en app-1/app-2; bases en data-1 y data-2
kubectl -n pujaz get cluster             # cada PostgreSQL con 2 instancias
kubectl -n pujaz get hpa                 # porcentajes, no <unknown>
```

**Prueba de caída de `data-1`:** con `infra/pruebas/caida_nodo.py` corriendo, bajar el grupo de nodos:

```bash
aws eks update-nodegroup-config --cluster-name pujaz --nodegroup-name <grupo data-1> \
  --scaling-config minSize=0,maxSize=1,desiredSize=0
```

(El nombre exacto del grupo sale en `aws eks list-nodegroups --cluster-name pujaz`.) Se espera:
PostgreSQL promueve la copia de `data-2`, Mongo elige primaria nueva, Sentinel cambia el Redis
principal y RabbitMQ sigue con 2 de 3. Medir segundos con fallos y comparar saldos antes y después.
Volver con `minSize=1,maxSize=1,desiredSize=1`.

### 5. Pruebas (orden para no pagar horas de más)

Antes de prender, sin costo por hora: hacer commit de todo y `infra/aws.sh preparar` (crea solo los
repositorios de ECR y sube las imágenes; es lo más lento). Después, con el clúster arriba:

| # | Paso | Comando | Tiempo |
|---|---|---|---|
| 1 | Subir | `infra/aws.sh arriba` | ~20 min |
| 2 | Humo: estado completo y la web (entrar, catálogo, pujar, recargar con Rapyd) | `infra/pruebas/aws_evidencia.sh foto inicial` | ~10 min |
| 3 | Rendimiento del balanceador + HPA (k6 en el nodo `carga`, niveles 1–500) | `infra/pruebas/aws_evidencia.sh carga` | ~18 min |
| 4 | Caída de `app-1` | `infra/pruebas/aws_evidencia.sh caida app-1 aws` | ~8 min |
| 5 | Caída de `data-1` (Hot spare): lecturas y recargas continuas; el saldo debe subir exactamente lo confirmado | `infra/pruebas/aws_evidencia.sh caida data-1 aws` | ~15 min |
| 6 | Foto final y bajar | `infra/pruebas/aws_evidencia.sh foto final` y `infra/aws.sh abajo` | ~10 min |

- La evidencia queda en `docs/entrega-p4/pruebas-aws/<fecha>/`.
- k6 corre en un quinto nodo, `carga`, aparte de los 4 de la vista: no les quita cómputo. El script
  lo prende (2–3 min), corre la prueba y lo apaga aunque algo falle. Ataca el Service interno del
  WAF, así que la conexión de quien prueba no entra en la medición; no pasa por el NLB de AWS, pero
  sí por el balanceador propio (`Pz_balanceador_lb`), que es el que se mide. El rango interno de la VPC está exento del límite del WAF
  (`infra/k8s/aws/ip-confiables.conf`); el tráfico de internet sigue limitado.
- **Regla de corte:** si algo falla y no se arregla en ~15 min, se guarda el error, se baja y se
  arregla sin el clúster prendido.

### 6. Costo

Aproximado (sin verificar; sale de los créditos): EKS ~US$0.10/h + 4 nodos ~US$0.38/h + balanceador,
discos e IP ~US$0.05/h ≈ **US$0.55/h**. Unas 8 h de pruebas y defensa ≈ US$4–5. Las imágenes en ECR, unos centavos al mes.

## GKE (alternativa)

### G1. Facturación con los créditos del equipo

Crear una cuenta de facturación nueva falló con el error `OR_BACR2_59` (problema del lado de Google,
reportado por varios usuarios). Por eso se usa una cuenta de facturación que ya existe y tiene
créditos:

1. La dueña de los créditos entra a **console.cloud.google.com/billing** → su cuenta de facturación
   → **Administración de la cuenta** → **Agregar principal**.
2. Agrega la cuenta de quien despliega con el rol **Usuario de la cuenta de facturación**
   (`roles/billing.user`).
3. Quien despliega comprueba que la ve y la vincula al proyecto:

```bash
gcloud billing accounts list
gcloud billing projects link $PROYECTO --billing-account=<ID de la cuenta con créditos>
```

El gasto sale de esos créditos: acordar con la dueña cuánto tiempo queda prendido.

### G2. Proyecto, APIs y sesión

Herramientas: `gcloud` (con `gke-gcloud-auth-plugin`), `terraform`, `kubectl` y `docker`.

```bash
export PROYECTO=<id del proyecto>
export REGION=us-central1 ZONA=us-central1-a

gcloud auth login
gcloud auth application-default login        # la sesión que usa Terraform (sin llaves JSON)
gcloud config set project $PROYECTO
gcloud services enable compute.googleapis.com container.googleapis.com \
  artifactregistry.googleapis.com iam.googleapis.com cloudresourcemanager.googleapis.com
gcloud auth application-default set-quota-project $PROYECTO
```

Recomendado: un presupuesto con alerta (Facturación → Presupuestos y alertas) de US$10–30.

Cuota: los 4 nodos `e2-standard-2` suman 8 vCPU. Revisar la cuota `CPUS` de la región.

### G3. Terraform (`infra/terraform/gcp/`)

Crea:

| Recurso | Para qué |
|---|---|
| VPC y subred | Red propia de Pujaz |
| Clúster GKE Standard zonal, sin pool por defecto | Plano de control (el nivel gratuito de GKE cubre su tarifa) |
| 4 node pools de 1 nodo `e2-standard-2` | `app-1`, `app-2`, `data-1`, `data-2`, con las etiquetas `pujaz/rol` y `pujaz/nodo` |
| Taint `role=data:NoSchedule` en `data-1` y `data-2` | Solo las bases y sus copias van ahí (ya lo toleran en `datos.yaml`) |
| Cuenta de servicio de los nodos | Bajar imágenes y escribir registros |
| IP pública regional fija | Entrada del WAF |
| Artifact Registry (Docker) | Imágenes propias |

Un node pool por nodo para que la etiqueta `pujaz/nodo` sobreviva si GKE recrea el nodo.
`max_surge = 0` en las actualizaciones para no pasarse de 8 vCPU. Nodos públicos: no hace falta
Cloud NAT. `deletion_protection = false` para poder destruirlo.

Terraform no crea Secrets: así el estado no guarda contraseñas ni llaves.

```bash
cd infra/terraform/gcp
terraform init
terraform apply -var proyecto=$PROYECTO          # 10-15 min
export IP=$(terraform output -raw ip_entrada)
export KUBECONFIG=~/.kube/pujaz-gcp              # aparte del de kind
gcloud container clusters get-credentials pujaz --zone $ZONA --project $PROYECTO
kubectl get nodes -L pujaz/rol,pujaz/nodo
```

### G4. Imágenes, certificado y Secrets

**Imágenes** (13 propias, en `linux/amd64`; las de terceros vienen de Docker Hub y ghcr.io):

```bash
export REG=$REGION-docker.pkg.dev/$PROYECTO/pujaz TAG=v1
gcloud auth configure-docker $REGION-docker.pkg.dev
for c in waf_fw web_fe usuarios_cl subastas_cl billetera_cl catalogo_cl postpuja_cl \
         notificaciones_cl cierre_cl balanceador_lb registro_sd latido_sc; do
  docker buildx build --platform linux/amd64 -t $REG/pz-${c//_/-}:$TAG --push Pz_$c
done
docker buildx build --platform linux/amd64 --build-context contrato=./docs/contrato \
  -t $REG/pz-api-ag:$TAG --push Pz_api_ag
```

En un Mac ARM esto usa emulación y tarda; la alternativa es `gcloud builds submit` (Cloud Build).
Cambiar `TAG` en cada despliegue: los Deployments usan `IfNotPresent`.

**Certificado** con la IP pública, fuera de `Pz_waf_fw/certs` (ese es el de local):

```bash
python3 Pz_waf_fw/generate_certificates.py --output ~/pujaz-gcp-certs --san $IP
```

**Secrets**, igual que `secretos()` en `infra/local.sh` pero con el certificado nuevo:
`pujaz-secretos` (desde `.env`, con `RAPYD_ACCESS_KEY` y `RAPYD_SECRET_KEY`), `pujaz-pg-app`,
`pujaz-mq-cookie` (se crea una sola vez) y `pujaz-tls`.

### G5. Desplegar con `kubectl`

**Overlay `infra/k8s/gcp/`** (sobre `../base`):

- Imágenes → Artifact Registry con `newTag: $TAG`.
- Service `pz-waf-fw` → `LoadBalancer` con la IP fija y `externalTrafficPolicy: Local`.
- `pz-api-ag`: `CORS_ORIGIN=https://<IP>:8080`.
- `pz-billetera-cl`: `PAGOS_URL_REGRESO=https://<IP>:8080/billetera/recarga`.
- **Sin** parche de tolerancias: ya están en `datos.yaml`, y uno general les quitaría al árbitro y
  al Sentinel de `app-1` la regla que los mueve a otro nodo a los 30 s.

```bash
# Operador de PostgreSQL (GKE ya trae metrics-server: no instalarlo)
kubectl apply --server-side -f \
  https://github.com/cloudnative-pg/cloudnative-pg/releases/download/v1.30.3/cnpg-1.30.3.yaml
kubectl -n cnpg-system rollout status deployment cnpg-controller-manager --timeout=300s

kubectl kustomize --load-restrictor LoadRestrictionsNone infra/k8s/gcp | kubectl apply -f -
kubectl -n pujaz wait cluster.postgresql.cnpg.io --all --for=condition=Ready --timeout=600s
kubectl -n pujaz rollout status statefulset --timeout=300s
kubectl -n pujaz rollout status deployment --timeout=300s
```

**Comprobar:**

```bash
kubectl -n pujaz get pods -o wide        # servicios en app-1/app-2; bases en data-1 y data-2
kubectl -n pujaz get cluster             # cada PostgreSQL con 2 instancias
kubectl -n pujaz get hpa                 # porcentajes, no <unknown>
kubectl -n pujaz get svc pz-waf-fw       # EXTERNAL-IP = $IP
curl -k https://$IP:8080/
```

**Prueba de caída:** con `infra/pruebas/caida_nodo.py` corriendo, sacar `data-1` (por ejemplo,
`gcloud container clusters resize pujaz --node-pool data-1 --num-nodes 0 --zone $ZONA`). Se espera:
PostgreSQL promueve la copia de `data-2`, Mongo elige primaria nueva, Sentinel cambia el Redis
principal y RabbitMQ sigue con 2 de 3. Medir segundos con fallos y comparar saldos antes y después.

### G6. Costos y apagado

Aproximado: 4 × `e2-standard-2` + balanceador + discos ≈ **US$0.32/h** (≈ US$7–8 por día prendido).

Al terminar, en este orden:

```bash
kubectl delete namespace pujaz --wait=true   # suelta el balanceador y los discos de las bases
cd infra/terraform/gcp && terraform destroy -var proyecto=$PROYECTO
gcloud compute instances list; gcloud compute disks list
gcloud compute forwarding-rules list; gcloud compute addresses list   # deben salir vacías
```

Sin el primer paso pueden quedar discos y reglas del balanceador cobrando.

## Alternativas consideradas

- **k3s en EC2 en lugar de EKS:** sin el costo del plano de control (~US$0.10/h) y con
  metrics-server y almacenamiento incluidos. Queda como plan B si EKS fallara: los manifiestos y
  casi todo el overlay sirven igual.
- **Repartir entre AWS y GCP** (por ejemplo, la copia de las bases en otra nube): posible con un k3s
  unido por WireGuard y regiones vecinas (us-east-1 y us-east4), pero cambia la vista de despliegue
  y suma puntos de falla. Queda como trabajo futuro.
