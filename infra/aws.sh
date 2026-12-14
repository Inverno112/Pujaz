#!/usr/bin/env bash
# Despliegue en AWS (EKS). Uso: infra/aws.sh preparar | arriba | imagenes | estado | abajo | abajo-todo
#   preparar    sin clúster (sin costo por hora): crea los repositorios de ECR y sube las imágenes
#   arriba      crea el clúster (Terraform), sube las imágenes que falten y despliega Pujaz
#   imagenes    reconstruye las imágenes con el código actual y reinicia los servicios
#   estado      nodos, pods, HPA, bases y la URL
#   abajo       borra el clúster y la red; deja las imágenes en ECR para la próxima vez
#   abajo-todo  borra también las imágenes
# Necesita: la CLI de AWS conectada (aws configure), terraform, kubectl, docker y un .env en la raíz.
set -euo pipefail
cd "$(dirname "$0")/.."
TF="terraform -chdir=infra/terraform/aws"
export KUBECONFIG="$PWD/infra/terraform/aws/kubeconfig"
CERTS="${CERTS:-$HOME/.pujaz-aws-certs}"   # fuera del repo
CNPG_VERSION=1.30.3

# Etiqueta de las imágenes: el commit actual (otro commit, otras imágenes).
TAG="${TAG:-$(git rev-parse --short HEAD)}"
PROPIAS="waf_fw web_fe api_ag usuarios_cl subastas_cl billetera_cl catalogo_cl postpuja_cl
         notificaciones_cl cierre_cl balanceador_lb registro_sd latido_sc"

REGION="${AWS_REGION:-us-east-1}"   # la misma de infra/terraform/aws (variable region)
region() { echo "$REGION"; }
registro() { echo "$(aws sts get-caller-identity --query Account --output text).dkr.ecr.$REGION.amazonaws.com"; }

infraestructura() {
  $TF init -input=false
  $TF apply -input=false -auto-approve
  aws eks update-kubeconfig --region "$(region)" --name "$($TF output -raw cluster)" --kubeconfig "$KUBECONFIG"
  kubectl get nodes -L pujaz/rol,pujaz/nodo
}

# Construye en linux/amd64 (los nodos son x86) y sube a ECR las que no estén con esta etiqueta.
imagenes() {
  local reg forzar="${1:-}"
  reg="$(registro)"
  aws ecr get-login-password --region "$(region)" | docker login --username AWS --password-stdin "$reg"
  for c in $PROPIAS; do
    local n="pz-${c//_/-}"
    if [ -z "$forzar" ] && aws ecr describe-images --region "$(region)" --repository-name "$n" \
         --image-ids imageTag="$TAG" >/dev/null 2>&1; then
      echo "== $n:$TAG ya está en ECR"
      continue
    fi
    echo "== construyendo $n:$TAG"
    local extra=()
    [ "$c" = api_ag ] && extra=(--build-context contrato=./docs/contrato)
    docker buildx build --platform linux/amd64 --provenance=false ${extra[@]+"${extra[@]}"} \
      -t "$reg/$n:$TAG" --push "Pz_$c"
  done
}

plataforma() {
  # Operador de las copias de PostgreSQL. metrics-server ya viene como addon de EKS.
  kubectl apply --server-side -f "https://github.com/cloudnative-pg/cloudnative-pg/releases/download/v${CNPG_VERSION}/cnpg-${CNPG_VERSION}.yaml"
  kubectl -n cnpg-system rollout status deployment cnpg-controller-manager --timeout=300s
}

secretos() {
  kubectl apply -f infra/k8s/base/espacio.yaml
  kubectl -n pujaz create secret generic pujaz-secretos --from-env-file=.env --dry-run=client -o yaml | kubectl apply -f -
  kubectl -n pujaz create secret generic pujaz-pg-app --type=kubernetes.io/basic-auth \
    --from-literal=username=pujaz_user \
    --from-literal=password="$(grep -E '^POSTGRES_PASSWORD=' .env | cut -d= -f2-)" \
    --dry-run=client -o yaml | kubectl apply -f -
  kubectl -n pujaz get secret pujaz-mq-cookie >/dev/null 2>&1 \
    || kubectl -n pujaz create secret generic pujaz-mq-cookie --from-literal=cookie="$(openssl rand -hex 24)"
  # Certificado provisional hasta saber el nombre del balanceador (el WAF lo necesita para arrancar).
  kubectl -n pujaz get secret pujaz-tls >/dev/null 2>&1 || certificado localhost
}

# Certificado autofirmado con el nombre público del balanceador.
certificado() {
  rm -rf "$CERTS"
  python3 Pz_waf_fw/generate_certificates.py --output "$CERTS" --san "$1" >/dev/null
  kubectl -n pujaz create secret tls pujaz-tls --cert="$CERTS/server.crt" --key="$CERTS/server.key" \
    --dry-run=client -o yaml | kubectl apply -f -
}

desplegar() {
  local reg
  reg="$(registro)"
  kubectl kustomize --load-restrictor LoadRestrictionsNone infra/k8s/aws \
    | sed -E "s#image: pujaz/(pz-[a-z-]+):local#image: $reg/\1:$TAG#" \
    | kubectl apply -f -
}

nombre_publico() {
  kubectl -n pujaz get svc pz-waf-fw -o jsonpath='{.status.loadBalancer.ingress[0].hostname}'
}

# El balanceador tarda en tener nombre; con él se arman el certificado y las URLs.
entrada() {
  local dns=""
  for _ in $(seq 1 60); do
    dns="$(nombre_publico)"
    [ -n "$dns" ] && break
    sleep 5
  done
  [ -n "$dns" ] || { echo "El balanceador no tiene nombre todavía: revisa 'kubectl -n pujaz describe svc pz-waf-fw'" >&2; exit 1; }
  certificado "$dns"
  kubectl -n pujaz set env deployment/pz-api-ag CORS_ORIGIN="https://$dns:8080"
  kubectl -n pujaz set env deployment/pz-billetera-cl PAGOS_URL_REGRESO="https://$dns:8080/billetera/recarga"
  kubectl -n pujaz rollout restart deployment/pz-waf-fw
}

esperar() {
  kubectl -n pujaz wait cluster.postgresql.cnpg.io --all --for=condition=Ready --timeout=900s
  kubectl -n pujaz rollout status statefulset --timeout=600s
  kubectl -n pujaz rollout status deployment --timeout=600s
}

# Lo que pueda seguir cobrando después de destruir.
revisar_cobros() {
  local r
  r="$(aws configure get region)"
  echo "== Debe salir vacío:"
  aws eks list-clusters --region "$r" --query clusters --output text
  aws ec2 describe-instances --region "$r" --filters Name=tag:Proyecto,Values=pujaz Name=instance-state-name,Values=pending,running,stopping,stopped \
    --query "Reservations[].Instances[].InstanceId" --output text
  aws elbv2 describe-load-balancers --region "$r" --query "LoadBalancers[].LoadBalancerName" --output text
  aws ec2 describe-volumes --region "$r" --filters Name=status,Values=available --query "Volumes[].VolumeId" --output text
}

bajar_kubernetes() {
  # Primero lo que creó Kubernetes y Terraform no conoce: el balanceador y los discos de las bases.
  if kubectl get namespace pujaz >/dev/null 2>&1; then
    kubectl delete namespace pujaz --wait=true --timeout=600s
  fi
  for _ in $(seq 1 60); do
    [ -z "$(kubectl get pv -o name 2>/dev/null)" ] && break
    sleep 5
  done
}

case "${1:-}" in
  preparar) # hacer commit antes: la etiqueta de las imágenes es el commit
    $TF init -input=false
    $TF apply -input=false -auto-approve -target=aws_ecr_repository.imagen
    imagenes
    ;;
  arriba)
    [ -f .env ] || { echo "Falta .env en la raíz" >&2; exit 1; }
    infraestructura
    imagenes
    plataforma
    secretos
    desplegar
    entrada
    esperar
    echo "Listo: https://$(nombre_publico):8080  (app móvil: puerto 8081)"
    ;;
  imagenes) # después de cambiar código: commit y luego esto
    imagenes forzar
    desplegar
    entrada
    esperar
    ;;
  estado)
    kubectl get nodes -L pujaz/rol,pujaz/nodo,eks.amazonaws.com/capacityType
    kubectl -n pujaz get pods -o wide
    kubectl -n pujaz get hpa
    kubectl -n pujaz get cluster.postgresql.cnpg.io
    echo "URL: https://$(nombre_publico):8080"
    ;;
  abajo) # deja las imágenes en ECR (centavos al mes) para subir rápido la próxima vez
    bajar_kubernetes || true
    $TF destroy -input=false -auto-approve \
      -target=module.eks -target=module.vpc -target=module.ebs_csi
    revisar_cobros
    ;;
  abajo-todo)
    bajar_kubernetes || true
    $TF destroy -input=false -auto-approve
    revisar_cobros
    ;;
  *)
    sed -n '2,9p' "$0"
    exit 1
    ;;
esac
