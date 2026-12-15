#!/usr/bin/env bash
# Simulación local del clúster. Uso: infra/local.sh arriba | imagenes | estado | registro | abajo
set -euo pipefail
cd "$(dirname "$0")/.."
TF="terraform -chdir=infra/terraform/local"
export KUBECONFIG="$PWD/infra/terraform/local/kubeconfig"
DC="docker compose -p pujaz-replicas -f docker-compose.yml -f docker-compose.replicas.yml"

# Componentes que no están en docker-compose.yml (el CI cuenta sus servicios).
PROPIAS="balanceador_lb registro_sd latido_sc"
propias() {
  for c in $PROPIAS; do
    docker build -q -t "pujaz-replicas-pz-${c//_/-}:latest" "Pz_$c" >/dev/null
  done
}
nombres_propias() {
  for c in $PROPIAS; do echo "pujaz-replicas-pz-${c//_/-}:latest"; done
}

secretos() {
  kubectl apply -f infra/k8s/base/espacio.yaml
  kubectl -n pujaz create secret generic pujaz-secretos --from-env-file=.env --dry-run=client -o yaml | kubectl apply -f -
  # Usuario de las bases PostgreSQL de CloudNativePG (tipo basic-auth), con la misma contraseña de .env.
  kubectl -n pujaz create secret generic pujaz-pg-app --type=kubernetes.io/basic-auth \
    --from-literal=username=pujaz_user \
    --from-literal=password="$(grep -E '^POSTGRES_PASSWORD=' .env | cut -d= -f2-)" \
    --dry-run=client -o yaml | kubectl apply -f -
  # Cookie de Erlang de RabbitMQ: se crea una vez (si cambia, los 3 miembros dejan de entenderse).
  kubectl -n pujaz get secret pujaz-mq-cookie >/dev/null 2>&1 \
    || kubectl -n pujaz create secret generic pujaz-mq-cookie --from-literal=cookie="$(openssl rand -hex 24)"
  kubectl -n pujaz create secret tls pujaz-tls --cert=Pz_waf_fw/certs/server.crt --key=Pz_waf_fw/certs/server.key \
    --dry-run=client -o yaml | kubectl apply -f -
}

# Versiones fijas de lo que no es de Pujaz.
CNPG_VERSION=1.30.3
METRICS_VERSION=v0.9.1

# Plataforma: el operador CloudNativePG (las copias de PostgreSQL) y, solo en kind, metrics-server
# (lo usa el HPA; GKE ya lo trae).
plataforma() {
  kubectl apply --server-side -f "https://github.com/cloudnative-pg/cloudnative-pg/releases/download/v${CNPG_VERSION}/cnpg-${CNPG_VERSION}.yaml"
  kubectl apply -f "https://github.com/kubernetes-sigs/metrics-server/releases/download/${METRICS_VERSION}/components.yaml"
  # Los kubelet de kind tienen certificados autofirmados.
  kubectl -n kube-system patch deployment metrics-server --type=json \
    -p '[{"op":"add","path":"/spec/template/spec/containers/0/args/-","value":"--kubelet-insecure-tls"}]' 2>/dev/null || true
  kubectl -n cnpg-system rollout status deployment cnpg-controller-manager --timeout=300s
  # Descheduler: vuelve a repartir los Pods cuando regresa un nodo caído.
  kubectl apply -f infra/k8s/plataforma/descheduler.yaml
}

# Los nodos de datos solo reciben las bases y sus copias (las que toleran el taint).
datos_aparte() {
  kubectl taint nodes -l pujaz/rol=datos role=data:NoSchedule --overwrite
}

desplegar() {
  kubectl kustomize --load-restrictor LoadRestrictionsNone infra/k8s/local | kubectl apply -f -
}

esperar() {
  kubectl -n pujaz wait cluster.postgresql.cnpg.io --all --for=condition=Ready --timeout=600s
  kubectl -n pujaz rollout status statefulset --timeout=300s
  kubectl -n pujaz rollout status deployment --timeout=300s
}

case "${1:-}" in
  arriba)
    $DC build
    propias
    $TF init -input=false
    $TF apply -input=false -auto-approve
    datos_aparte
    plataforma
    secretos
    desplegar
    esperar
    echo "Listo: https://localhost:8080"
    ;;
  imagenes) # después de cambiar código
    $DC build
    propias
    { $DC config --images | grep '^pujaz-replicas-' | sed 's/$/:latest/; s/:latest:latest/:latest/'; nombres_propias; } | sort -u \
      | xargs kind load docker-image --name pujaz --nodes "$(kind get nodes --name pujaz | grep worker | paste -sd, -)"
    kubectl -n pujaz rollout restart deployment
    esperar
    ;;
  estado)
    kubectl get nodes -L pujaz/nodo
    kubectl -n pujaz get pods -o wide
    kubectl -n pujaz get hpa
    kubectl -n pujaz get cluster.postgresql.cnpg.io
    ;;
  registro) # lo que ve cada balanceador: réplicas por módulo, apartadas y peticiones
    for p in $(kubectl -n pujaz get pods -l app=pz-balanceador-lb -o name); do
      echo "== $p"
      kubectl -n pujaz exec "$p" -- wget -qO- localhost:8090/estado
    done
    ;;
  abajo)
    $TF destroy -input=false -auto-approve
    ;;
  *)
    echo "Uso: infra/local.sh arriba | imagenes | estado | registro | abajo" >&2
    exit 1
    ;;
esac
