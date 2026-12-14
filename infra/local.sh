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
  kubectl -n pujaz create secret tls pujaz-tls --cert=Pz_waf_fw/certs/server.crt --key=Pz_waf_fw/certs/server.key \
    --dry-run=client -o yaml | kubectl apply -f -
}

desplegar() {
  kubectl kustomize --load-restrictor LoadRestrictionsNone infra/k8s/local | kubectl apply -f -
}

esperar() {
  kubectl -n pujaz rollout status statefulset --timeout=300s
  kubectl -n pujaz rollout status deployment --timeout=300s
}

case "${1:-}" in
  arriba)
    $DC build
    propias
    $TF init -input=false
    $TF apply -input=false -auto-approve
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
