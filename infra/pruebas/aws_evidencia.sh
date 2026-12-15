#!/usr/bin/env bash
# Evidencia de las pruebas en AWS, para la defensa. Guarda en docs/entrega-p4/pruebas-aws/<fecha>/.
# Uso:
#   infra/pruebas/aws_evidencia.sh foto <etiqueta>        estado completo (nodos, pods, bases, réplicas)
#   infra/pruebas/aws_evidencia.sh vigilar <etiqueta> <s> HPA y consumo cada 15 s durante <s> segundos
#   infra/pruebas/aws_evidencia.sh carga [etiqueta] ["niveles"] [base_ok]  prende el nodo de carga, corre k6 vigilando el HPA y lo apaga
#                                                         (por defecto: carga, "1 50 100 200 500")
#   infra/pruebas/aws_evidencia.sh caida <nodo> <modo> [etiqueta]  caida_nodo.py con fotos y el activo de cada base cada 5 s
#   infra/pruebas/aws_evidencia.sh activos                el activo de cada base y su nodo, una vez
#   infra/pruebas/aws_evidencia.sh activar-en <data-N>     deja el activo de todas las bases en ese nodo (switchover)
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

# Una línea con el activo de cada base y su nodo (para ver el segundo de cada promoción).
activos() {
  local T="--request-timeout=6s" nodos pods linea c p m r
  nodos="$(kubectl $T get nodes -L pujaz/nodo --no-headers 2>/dev/null | awk '{print $1"="$NF}')"
  pods="$($K $T get pods -o custom-columns=N:.metadata.name,IP:.status.podIP,NODO:.spec.nodeName --no-headers 2>/dev/null)"
  nodo_de() { local n; n="$(echo "$pods" | awk -v p="$1" '$1==p{print $3}')"; echo "$nodos" | awk -F= -v n="$n" '$1==n{print $2}'; }
  linea="$(date +%H:%M:%S)"
  for c in usuarios subastas billetera; do
    p="$($K $T get cluster.postgresql.cnpg.io "pz-$c-db" -o jsonpath='{.status.currentPrimary}' 2>/dev/null)"
    linea="$linea pg-$c=${p##*-}($(nodo_de "$p"))"
  done
  for c in catalogo postpuja; do
    m=""
    for i in 0 1; do
      m="$($K $T exec "pz-$c-db-$i" -- mongosh --quiet --eval \
        'rs.status().members.filter(x=>x.stateStr=="PRIMARY").map(x=>x.name.split(".")[0])[0]||"ninguno"' 2>/dev/null)" && break
    done
    linea="$linea mongo-$c=${m##*-}($(nodo_de "$m"))"
  done
  r="$($K $T exec pz-notificaciones-centinela-0 -- redis-cli -p 26379 sentinel get-master-addr-by-name notificaciones 2>/dev/null | head -1)"
  r="${r%%.*}"   # Sentinel anuncia el nombre del Pod (pz-notificaciones-db-N.pz-notificaciones-db)
  linea="$linea redis=${r##*-}($(nodo_de "$r"))"
  echo "$linea"
}

# Deja el activo de cada base en un nodo de datos (switchover controlado), para que la caída de
# ese nodo pruebe la promoción de todas las bases. Cada base elige su activo sola al arrancar.
activar_en() {
  local destino="$1" nodo c p m r
  nodo="$(kubectl get nodes -l "pujaz/nodo=$destino" -o name | head -1)"; nodo="${nodo#node/}"
  for c in usuarios subastas billetera; do
    p="$($K get pods -l "cnpg.io/cluster=pz-$c-db,cnpg.io/podRole=instance" --field-selector "spec.nodeName=$nodo" -o name | head -1)"; p="${p#pod/}"
    [ -n "$p" ] || { echo "pg-$c: sin instancia en $destino"; continue; }
    if [ "$($K get cluster.postgresql.cnpg.io "pz-$c-db" -o jsonpath='{.status.currentPrimary}')" != "$p" ]; then
      $K patch cluster.postgresql.cnpg.io "pz-$c-db" --subresource=status --type=merge -p "{\"status\":{\"targetPrimary\":\"$p\"}}" >/dev/null
      echo "pg-$c: cambio de activo pedido hacia $p"
    fi
  done
  for c in catalogo postpuja; do
    # Prioridad 2 al miembro del nodo destino y 1 al otro: Mongo lo elige activo y lo mantiene.
    m=""
    for i in 0 1; do
      [ "$($K get pod "pz-$c-db-$i" -o jsonpath='{.spec.nodeName}')" = "$nodo" ] && m="pz-$c-db-$i"
    done
    [ -n "$m" ] || { echo "mongo-$c: sin miembro en $destino"; continue; }
    for i in 0 1; do
      $K exec "pz-$c-db-$i" -- mongosh --quiet --eval "
        if (db.hello().isWritablePrimary) {
          const cfg = rs.conf();
          cfg.members.forEach(x => { if (!x.arbiterOnly) x.priority = x.host.startsWith('$m.') ? 2 : 1; });
          rs.reconfig(cfg);
          print('mongo-$c: prioridad para $m');
        }" 2>/dev/null
    done
  done
  r="$($K exec pz-notificaciones-centinela-0 -- redis-cli -p 26379 sentinel get-master-addr-by-name notificaciones | head -1)"
  r="${r%%.*}"
  if [ -n "$r" ] && [ "$($K get pod "$r" -o jsonpath='{.spec.nodeName}')" != "$nodo" ]; then
    $K exec pz-notificaciones-centinela-0 -- redis-cli -p 26379 sentinel failover notificaciones >/dev/null
    echo "redis: cambio de principal pedido"
  fi
  echo "Esperando a que cada base tenga su activo en $destino"
  for _ in $(seq 1 36); do
    activos | tee /dev/stderr | grep -q "($( [ "$destino" = data-1 ] && echo data-2 || echo data-1))\|()" || return 0
    sleep 5
  done
  echo "Alguna base no quedó activa en $destino" >&2
  return 1
}

# Exención del WAF para k6: la red interna no cuenta para los límites solo mientras corre la prueba.
exencion_waf() { # 1 = poner, 0 = quitar
  if [ "$1" = 1 ]; then
    $K create configmap waf-listas --from-literal=ip-confiables.conf="10.20.0.0/16 1;" --dry-run=client -o yaml | kubectl apply -f -
  else
    $K create configmap waf-listas --from-file=infra/k8s/aws/ip-confiables.conf --dry-run=client -o yaml | kubectl apply -f -
  fi
  # La lista va montada como archivo suelto (subPath): el WAF la lee al arrancar.
  $K rollout restart deployment/pz-waf-fw
  $K rollout status deployment/pz-waf-fw --timeout=180s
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
    $K top pods --containers --no-headers 2>/dev/null | sort -k3 -h -r | head -25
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
    trap 'echo "Quitando la exención del WAF y apagando el nodo de carga"; exencion_waf 0; nodo_carga 0' EXIT
    nodo_carga 1
    echo "Esperando el nodo de carga (2-3 min)"
    until kubectl get nodes -l pujaz/nodo=carga --no-headers 2>/dev/null | grep -q ' Ready'; do sleep 10; done
    exencion_waf 1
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
  activos)
    activos
    ;;
  activar-en)
    activar_en "${2:?nodo de datos: data-1 o data-2}"
    ;;
  caida)
    nodo="${2:?nodo: app-1, app-2, data-1 o data-2}"
    modo="${3:-aws}"
    export PUJAZ_URL="${PUJAZ_URL:-https://$(terraform -chdir=infra/terraform/aws output -raw ip_entrada):8080}"
    et="${4:-$nodo-$modo}"
    foto > "$DIR/foto-antes-caida-$et.txt" 2>&1
    # Mientras dura la caída, el activo de cada base cada 5 s (con su nodo).
    ( while :; do activos; sleep 5; done ) > "$DIR/activos-$et.txt" 2>&1 &
    vigia=$!
    python3 infra/pruebas/caida_nodo.py "$nodo" "$modo" | tee "$DIR/caida-$et.txt"
    kill "$vigia" 2>/dev/null
    foto > "$DIR/foto-despues-caida-$et.txt" 2>&1
    echo "Guardado en $DIR"
    ;;
  *)
    sed -n '2,7p' "$0"
    exit 1
    ;;
esac
