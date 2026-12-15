#!/usr/bin/env bash
# Despliegue en AWS (EKS). Uso: infra/aws.sh preparar | arriba | imagenes | subir | desplegar | config | estado | movil | abajo | abajo-todo
#   preparar    sin clúster (sin costo por hora): repositorios de ECR, IP fija, certificado e imágenes
#   arriba      crea el clúster (Terraform), sube las imágenes que falten y despliega Pujaz
#   imagenes    después de cambiar código (con commit): sube las imágenes que cambiaron y despliega
#   subir       solo construye y sube a ECR las imágenes que cambiaron (lo usa el CI)
#   desplegar   solo aplica el overlay con las imágenes del commit y espera (lo usa el CD)
#   config      vuelve a cargar secretos, certificado y URLs públicas (p. ej. tras crear el dominio en .env)
#   estado      nodos, pods, HPA, bases y la URL
#   movil       el comando para compilar la app móvil contra la nube
#   abajo       borra el clúster y la red; deja imágenes, IP fija y certificado para la próxima vez
#   abajo-todo  borra también las imágenes y la IP fija
# Necesita: la CLI de AWS conectada (aws configure), terraform, kubectl, docker y un .env en la raíz.
set -euo pipefail
cd "$(dirname "$0")/.."
TF="terraform -chdir=infra/terraform/aws"
export KUBECONFIG="$PWD/infra/terraform/aws/kubeconfig"
CERTS="${CERTS:-$HOME/.pujaz-aws-certs}"   # fuera del repo
# Dominio público opcional (DuckDNS apuntando a la IP fija): con él, certificado de Let's Encrypt.
DOMINIO="$( (grep -E '^DUCKDNS_DOMINIO=' .env 2>/dev/null || true) | tail -1 | cut -d= -f2- | tr -d '[:space:]"')"
DOMINIO="${DOMINIO:+$DOMINIO.duckdns.org}"
DOMINIO="${PUJAZ_DOMINIO:-$DOMINIO}"   # el CI no tiene .env: le pasa el dominio completo
LEGO="$CERTS/lego/certificates"
CNPG_VERSION=1.30.3

PROPIAS="waf_fw web_fe api_ag usuarios_cl subastas_cl billetera_cl catalogo_cl postpuja_cl
         notificaciones_cl cierre_cl balanceador_lb registro_sd latido_sc"

REGION="${AWS_REGION:-us-east-1}"   # la misma de infra/terraform/aws (variable region)
region() { echo "$REGION"; }
registro() { echo "$(aws sts get-caller-identity --query Account --output text).dkr.ecr.$REGION.amazonaws.com"; }

# Etiqueta de cada imagen: huella de su carpeta en el último commit. Un cambio en infra o en otro
# servicio no obliga a reconstruirla; un cambio en su código sí (hay que hacer commit antes).
etiqueta() {
  local c="$1" huella
  huella="$(git rev-parse "HEAD:Pz_$c")"
  [ "$c" = api_ag ] && huella="$huella$(git rev-parse HEAD:docs/contrato)" # usa el contrato al construir
  echo "$huella" | shasum | cut -c1-12
}

ip_entrada() { $TF output -raw ip_entrada; }

# IP fija y subred del balanceador. Con el clúster arriba se leen del Service del WAF (así el
# CI, que no tiene el estado de Terraform, puede desplegar); si no existe, salen de Terraform.
anotacion_entrada() {
  kubectl -n pujaz get svc pz-waf-fw -o "jsonpath={.metadata.annotations.service\.beta\.kubernetes\.io/aws-load-balancer-$1}" 2>/dev/null || true
}
eip_entrada() { local v; v="$(anotacion_entrada eip-allocations)"; if [ -n "$v" ]; then echo "$v"; else $TF output -raw eip_entrada; fi; }
subred_entrada() { local v; v="$(anotacion_entrada subnets)"; if [ -n "$v" ]; then echo "$v"; else $TF output -raw subred_entrada; fi; }

infraestructura() {
  $TF init -input=false
  $TF apply -input=false -auto-approve
  aws eks update-kubeconfig --region "$(region)" --name "$($TF output -raw cluster)" --kubeconfig "$KUBECONFIG"
  kubectl get nodes -L pujaz/rol,pujaz/nodo
}

# Construye en linux/amd64 (los nodos son x86) y sube a ECR las que no estén con su etiqueta.
imagenes() {
  local reg
  reg="$(registro)"
  aws ecr get-login-password --region "$(region)" | docker login --username AWS --password-stdin "$reg"
  for c in $PROPIAS; do
    local n="pz-${c//_/-}" tag
    tag="$(etiqueta "$c")"
    if aws ecr describe-images --region "$(region)" --repository-name "$n" --image-ids imageTag="$tag" >/dev/null 2>&1; then
      echo "== $n:$tag ya está en ECR"
      continue
    fi
    echo "== construyendo $n:$tag"
    local extra=()
    [ "$c" = api_ag ] && extra=(--build-context contrato=./docs/contrato)
    docker buildx build --platform linux/amd64 --provenance=false ${extra[@]+"${extra[@]}"} \
      -t "$reg/$n:$tag" --push "Pz_$c"
  done
}

# Certificado de la IP fija: se genera una vez y se reutiliza (la app móvil confía en su CA).
certificado() {
  local ip
  ip="$(ip_entrada)"
  if ! openssl x509 -in "$CERTS/server.crt" -noout -ext subjectAltName 2>/dev/null | grep -q "IP Address:$ip"; then
    rm -rf "$CERTS"
    python3 Pz_waf_fw/generate_certificates.py --output "$CERTS" --san "$ip" >/dev/null
    echo "Certificado nuevo para $ip en $CERTS (hay que recompilar la app móvil: infra/aws.sh movil)"
  fi
}

# Certificado público del dominio (Let's Encrypt, validado por DNS en DuckDNS): se pide solo si
# falta o vence en menos de 30 días. El WAF sigue terminando el TLS; solo cambia quién lo firma.
certificado_publico() {
  [ -n "$DOMINIO" ] || return 0
  if ! openssl x509 -in "$LEGO/$DOMINIO.crt" -noout -checkend $((30 * 86400)) >/dev/null 2>&1; then
    DUCKDNS_TOKEN="$(grep -E '^DUCKDNS_TOKEN=' .env | tail -1 | cut -d= -f2- | tr -d '[:space:]"')" \
      lego run --accept-tos --path "$CERTS/lego" --dns duckdns --dns.propagation.wait 90s -d "$DOMINIO"
  fi
}

# Dirección pública de la web: el dominio (puerto 443) o, sin dominio, la IP fija en el 8080.
web() {
  if [ -n "$DOMINIO" ]; then echo "https://$DOMINIO"; else echo "https://$(ip_entrada):8080"; fi
}

plataforma() {
  # Operador de las copias de PostgreSQL. metrics-server ya viene como addon de EKS.
  kubectl apply --server-side -f "https://github.com/cloudnative-pg/cloudnative-pg/releases/download/v${CNPG_VERSION}/cnpg-${CNPG_VERSION}.yaml"
  kubectl -n cnpg-system rollout status deployment cnpg-controller-manager --timeout=300s
  # Descheduler: vuelve a repartir los Pods cuando regresa un nodo caído.
  kubectl apply -f infra/k8s/plataforma/descheduler.yaml
}

secretos() {
  kubectl apply -f infra/k8s/base/espacio.yaml
  # El token de DuckDNS solo lo usa este script: no va a los Pods.
  kubectl -n pujaz create secret generic pujaz-secretos --from-env-file=<(grep -v '^DUCKDNS_' .env) \
    --dry-run=client -o yaml | kubectl apply -f -
  kubectl -n pujaz create secret generic pujaz-pg-app --type=kubernetes.io/basic-auth \
    --from-literal=username=pujaz_user \
    --from-literal=password="$(grep -E '^POSTGRES_PASSWORD=' .env | cut -d= -f2-)" \
    --dry-run=client -o yaml | kubectl apply -f -
  kubectl -n pujaz get secret pujaz-mq-cookie >/dev/null 2>&1 \
    || kubectl -n pujaz create secret generic pujaz-mq-cookie --from-literal=cookie="$(openssl rand -hex 24)"
  certificado
  certificado_publico
  if [ -n "$DOMINIO" ]; then
    kubectl -n pujaz create secret tls pujaz-tls --cert="$LEGO/$DOMINIO.crt" --key="$LEGO/$DOMINIO.key" \
      --dry-run=client -o yaml | kubectl apply -f -
  else
    kubectl -n pujaz create secret tls pujaz-tls --cert="$CERTS/server.crt" --key="$CERTS/server.key" \
      --dry-run=client -o yaml | kubectl apply -f -
  fi
}

# Aplica el overlay con las imágenes de ECR, la IP fija y las URLs públicas.
desplegar() {
  local reg c n reemplazos=()
  reg="$(registro)"
  for c in $PROPIAS; do
    n="pz-${c//_/-}"
    reemplazos+=(-e "s#image: pujaz/$n:local#image: $reg/$n:$(etiqueta "$c")#")
  done
  reemplazos+=(-e "s#EIP_ENTRADA#$(eip_entrada)#" -e "s#SUBRED_ENTRADA#$(subred_entrada)#")
  # Los Jobs que inician Mongo no se pueden modificar: se borran y se vuelven a crear. Al repetirse
  # no cambian nada (el replica set ya existe y los datos iniciales solo se cargan en una base vacía).
  kubectl -n pujaz delete job pz-catalogo-db-iniciar pz-postpuja-db-iniciar --ignore-not-found
  kubectl kustomize --load-restrictor LoadRestrictionsNone infra/k8s/aws | sed "${reemplazos[@]}" | kubectl apply -f -
  kubectl -n pujaz set env deployment/pz-api-ag CORS_ORIGIN="$(web)"
  kubectl -n pujaz set env deployment/pz-billetera-cl PAGOS_URL_REGRESO="$(web)/billetera/recarga"
}

# El balanceador tarda unos minutos en quedar listo con la IP fija.
entrada() {
  local listo=""
  for _ in $(seq 1 60); do
    listo="$(kubectl -n pujaz get svc pz-waf-fw -o jsonpath='{.status.loadBalancer.ingress[0].hostname}')"
    [ -n "$listo" ] && break
    sleep 5
  done
  [ -n "$listo" ] || { echo "El balanceador no está listo: revisa 'kubectl -n pujaz describe svc pz-waf-fw'" >&2; exit 1; }
}

esperar() {
  kubectl -n pujaz wait cluster.postgresql.cnpg.io --all --for=condition=Ready --timeout=900s
  kubectl -n pujaz rollout status statefulset --timeout=600s
  kubectl -n pujaz rollout status deployment --timeout=600s
}

movil() {
  local ip
  ip="$(ip_entrada)"
  if [ -n "$DOMINIO" ]; then
    # Certificado de Let's Encrypt: el celular ya confía en él, no hace falta pasar la CA.
    cat <<EOT
Desde Pz_movil_fe:
  flutter run \\
    --dart-define=PUJAZ_GRAPHQL_HTTP=https://$DOMINIO:8443/graphql \\
    --dart-define=PUJAZ_GRAPHQL_WS=wss://$DOMINIO:8443/graphql
Web: $(web)
EOT
    return
  fi
  cat <<EOT
Desde Pz_movil_fe:
  flutter run \\
    --dart-define=PUJAZ_GRAPHQL_HTTP=https://$ip:8081/graphql \\
    --dart-define=PUJAZ_GRAPHQL_WS=wss://$ip:8081/graphql \\
    --dart-define=PUJAZ_CA_CERT_B64=\$(base64 < $CERTS/ca.crt | tr -d '\\n')
Web: https://$ip:8080
EOT
}

# Lo que pueda seguir cobrando después de destruir.
revisar_cobros() {
  echo "== Debe salir vacío (la IP fija y ECR quedan a propósito con 'abajo'):"
  aws eks list-clusters --region "$REGION" --query clusters --output text
  aws ec2 describe-instances --region "$REGION" --filters Name=tag:Proyecto,Values=pujaz Name=instance-state-name,Values=pending,running,stopping,stopped \
    --query "Reservations[].Instances[].InstanceId" --output text
  aws elbv2 describe-load-balancers --region "$REGION" --query "LoadBalancers[].LoadBalancerName" --output text
  aws ec2 describe-volumes --region "$REGION" --filters Name=status,Values=available --query "Volumes[].VolumeId" --output text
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
  preparar) # sin costo por hora; hacer commit antes (las etiquetas salen del commit)
    $TF init -input=false
    $TF apply -input=false -auto-approve -target=aws_ecr_repository.imagen -target=aws_eip.entrada \
      -target=aws_iam_role_policy.ci
    certificado
    certificado_publico
    imagenes
    movil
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
    echo "Listo: $(web)  (app móvil: infra/aws.sh movil)"
    ;;
  imagenes)
    imagenes
    desplegar
    esperar
    ;;
  subir)
    imagenes
    ;;
  desplegar)
    desplegar
    esperar
    ;;
  estado)
    kubectl get nodes -L pujaz/rol,pujaz/nodo,eks.amazonaws.com/capacityType
    kubectl -n pujaz get pods -o wide
    kubectl -n pujaz get hpa
    kubectl -n pujaz get cluster.postgresql.cnpg.io
    echo "URL: $(web)"
    ;;
  movil)
    movil
    ;;
  config) # secretos, certificado y URLs públicas sin reconstruir nada; reinicia el WAF para el certificado
    secretos
    desplegar
    kubectl -n pujaz rollout restart deployment/pz-waf-fw
    esperar
    echo "Listo: $(web)"
    ;;
  abajo) # deja imágenes, IP fija y certificado (centavos) para subir igual la próxima vez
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
    sed -n '2,10p' "$0"
    exit 1
    ;;
esac
