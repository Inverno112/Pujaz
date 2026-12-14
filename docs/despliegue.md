# Despliegue de Pujaz en la nube (GKE)

Plan para llevar a Google Cloud lo que hoy corre en kind (`infra/local.sh arriba`), sin cambiar la
vista de despliegue: 4 nodos (`app-1`, `app-2`, `data-1`, `data-2`), HPA en los servicios de lógica
y cada base con su copia en el segundo nodo de datos.

## Estado

| Pieza | Estado |
|---|---|
| Manifiestos de Kubernetes (`infra/k8s/base`): HPA, CloudNativePG, replica set de Mongo, Redis Sentinel, RabbitMQ de 3 miembros | Listos |
| Pasarela de pagos Rapyd (PR #64) | En revisión; necesaria para la recarga en la nube |
| Terraform de GCP (`infra/terraform/gcp/`) | Por escribir |
| Overlay `infra/k8s/gcp/` | Por escribir |
| Facturación | Con los créditos de GCP de una integrante del equipo (ver paso 1) |

## Quién hace qué

| Paso | Quién | Qué |
|---|---|---|
| 1 | Dueña de los créditos | Da acceso a su cuenta de facturación |
| 2 | Quien despliega | Proyecto, APIs y sesión de `gcloud` |
| 3 | Terraform | Red, clúster, nodos, IP fija y registro de imágenes |
| 4 | Quien despliega | Imágenes, certificado y Secrets |
| 5 | `kubectl` | Operador, manifiestos y comprobación |
| 6 | Quien despliega | Apagar todo al terminar |

## 1. Facturación con los créditos del equipo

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

## 2. Proyecto, APIs y sesión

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

## 3. Terraform (`infra/terraform/gcp/`)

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

## 4. Imágenes, certificado y Secrets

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

## 5. Desplegar con `kubectl`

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

## 6. Costos y apagado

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

- **AWS con k3s en EC2** (créditos del plan gratuito): viable. El plan gratuito solo permite algunos
  tipos de instancia; el que alcanza es `m7i-flex.large` (2 vCPU, 8 GB). k3s ya trae
  metrics-server y almacenamiento local. Los manifiestos son los mismos; cambia solo el Terraform.
- **EKS**: suma ~US$0.10/h por el plano de control, necesita los complementos de EBS y
  metrics-server, y no está confirmado que el plan gratuito lo permita.
- **Repartir entre AWS y GCP** (por ejemplo, la copia de las bases en otra nube): posible con un k3s
  unido por WireGuard y regiones vecinas (us-east-1 y us-east4), pero cambia la vista de despliegue
  y suma puntos de falla. Queda como trabajo futuro.
