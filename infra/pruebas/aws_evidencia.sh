#!/usr/bin/env bash
# Evidencia de las pruebas en AWS, para la defensa. Guarda en docs/pruebas-aws/<fecha>/.
# Uso:
#   infra/pruebas/aws_evidencia.sh foto <etiqueta>        estado completo (nodos, pods, bases, réplicas)
#   infra/pruebas/aws_evidencia.sh vigilar <etiqueta> <s> HPA y consumo cada 15 s durante <s> segundos
#   infra/pruebas/aws_evidencia.sh carga [etiqueta] ["niveles"] [base_ok]  prende el nodo de carga, corre k6 vigilando el HPA y lo apaga
#                                                         (por defecto: carga, "1 50 100 200 500")
#   infra/pruebas/aws_evidencia.sh caida <nodo> <modo>    infra/pruebas/caida_nodo.py con fotos antes y después
set -uo pipefail
cd "$(dirname "$0")/../.."
export KUBECONFIG="${KUBECONFIG:-$PWD/infra/terraform/aws/kubeconfig}"
DIR="docs/pruebas-aws/$(date +%Y-%m-%d)"
mkdir -p "$DIR"
K="kubectl -n pujaz"

CLUSTER="${PUJAZ_CLUSTER:-pujaz}"

titulo() { printf '\n===== %s (%s) =====\n' "$1" "$(date +%H:%M:%S)"; }

# Primer pod que responda entre los miembros (durante una caída, alguno puede no estar).
en_miembro() {
  local base="$1"; shift
  for i in 0 1; do
    $K exec "$base-$i" "$@" 2>/dev/null && return 0
  done
  echo "(ningún miembro de $base respondió)"
}

foto() {
  titulo "Nodos"
  kubectl get nodes -L pujaz/rol,pujaz/nodo,eks.amazonaws.com/capacityType,topology.kubernetes.io/zone
  titulo "Pods y su nodo"
  $K get pods -o wide --sort-by=.spec.nodeName
  titulo "HPA"
  $K get hpa
  titulo "Consumo"
  kubectl top nodes
  $K top pods --sort-by=cpu | head -30
  titulo "PostgreSQL (CloudNativePG): primaria y réplica"
  $K get cluster.postgresql.cnpg.io
  $K get pods -l cnpg.io/cluster -L cnpg.io/cluster,cnpg.io/instanceRole -o wide
  for db in catalogo postpuja; do
    titulo "MongoDB $db: miembros del replica set"
    en_miembro "pz-$db-db" -- mongosh --quiet --eval \
      'rs.status().members.map(m => m.name + "  " + m.stateStr).join("\n")'
  done
  titulo "Redis: principal según Sentinel"
  $K exec pz-notificaciones-centinela-0 -- redis-cli -p 26379 sentinel get-master-addr-by-name notificaciones
  $K exec pz-notificaciones-centinela-0 -- redis-cli -p 26379 sentinel replicas notificaciones | grep -A1 '^name$' | grep -v -- '--'
  titulo "RabbitMQ: miembros y colas"
  for i in 0 1 2; do
    $K exec "pz-eventos-mq-$i" -- rabbitmqctl -q cluster_status 2>/dev/null | sed -n '/Running Nodes/,/^$/p' && break
  done
  for i in 0 1 2; do
    $K exec "pz-eventos-mq-$i" -- rabbitmqctl -q list_queues name type messages 2>/dev/null && break
  done
  titulo "Balanceador: réplicas que ve por módulo"
  for p in $($K get pods -l app=pz-balanceador-lb -o name); do
    echo "-- $p"
    $K exec "$p" -- wget -qO- localhost:8090/estado
    echo
  done
}

# Grupo de nodos de un nodo de la vista (Terraform les pone un sufijo al nombre).
grupo() {
  aws eks list-nodegroups --cluster-name "$CLUSTER" --query "nodegroups[?starts_with(@, '$1-')] | [0]" --output text
}

nodo_carga() { # 1 = prender, 0 = apagar
  aws eks update-nodegroup-config --cluster-name "$CLUSTER" --nodegroup-name "$(grupo carga)" \
    --scaling-config "minSize=0,maxSize=1,desiredSize=$1" >/dev/null
}

vigilar() {
  local hasta=$(( $(date +%s) + $1 ))
  while [ "$(date +%s)" -lt "$hasta" ]; do
    titulo "HPA"
    $K get hpa --no-headers
    kubectl top nodes --no-headers
    sleep 15
  done
}

case "${1:-}" in
  foto)
    foto 2>&1 | tee "$DIR/foto-${2:-estado}.txt"
    ;;
  vigilar)
    vigilar "${3:-300}" 2>&1 | tee "$DIR/hpa-${2:-vigilar}.txt"
    ;;
  carga)
    et="${2:-carga}"
    niveles="${3:-1 50 100 200 500}"
    base_ok="${4:-0}"   # último nivel ya medido sin errores (para buscar la rodilla desde ahí)
    # El nodo de carga cobra solo mientras corre la prueba: se apaga pase lo que pase.
    trap 'echo "Apagando el nodo de carga"; nodo_carga 0' EXIT
    nodo_carga 1
    echo "Esperando el nodo de carga (2-3 min)"
    until kubectl get nodes -l pujaz/nodo=carga --no-headers 2>/dev/null | grep -q ' Ready'; do sleep 10; done
    foto > "$DIR/foto-antes-$et.txt" 2>&1
    $K delete job pz-carga --ignore-not-found
    sed "s/{name: NIVELES, value: \"[^\"]*\"}/{name: NIVELES, value: \"$niveles\"}/; s/{name: BASE_OK, value: \"[^\"]*\"}/{name: BASE_OK, value: \"$base_ok\"}/" infra/pruebas/carga/k6.yaml | kubectl apply -f -
    # Cada nivel: 30 s + 60 s de pausa; se vigila 4 min más para ver bajar el HPA.
    n=$(echo $niveles | wc -w)
    vigilar $((n * 90 + 900)) > "$DIR/hpa-$et.txt" 2>&1 &
    vigila=$!
    $K wait --for=condition=Ready pod -l job-name=pz-carga --timeout=300s
    # Seguir el log puede cortarse con carga alta; se espera a que el Job termine y se baja el log completo.
    $K logs -f job/pz-carga || true
    until [ -n "$($K get job pz-carga -o jsonpath='{.status.completionTime}{.status.failed}')" ]; do sleep 15; done
    $K logs job/pz-carga > "$DIR/k6-$et.txt"
    wait "$vigila"
    foto > "$DIR/foto-despues-$et.txt" 2>&1
    echo "Guardado en $DIR (k6-$et.txt, hpa-$et.txt y fotos)"
    ;;
  caida)
    nodo="${2:?nodo: app-1, app-2, data-1 o data-2}"
    modo="${3:-aws}"
    export PUJAZ_URL="${PUJAZ_URL:-https://$(terraform -chdir=infra/terraform/aws output -raw ip_entrada):8080}"
    foto > "$DIR/foto-antes-caida-$nodo.txt" 2>&1
    python3 infra/pruebas/caida_nodo.py "$nodo" "$modo" | tee "$DIR/caida-$nodo-$modo.txt"
    foto > "$DIR/foto-despues-caida-$nodo.txt" 2>&1
    echo "Guardado en $DIR"
    ;;
  *)
    sed -n '2,7p' "$0"
    exit 1
    ;;
esac
