# Entrada local: un HAProxy en la red de Docker de kind hace el papel del Load
# Balancer de Google. Reparte entre los dos nodos app y revisa cada segundo que
# respondan; un nodo apagado sale del reparto en unos 2 s. No es un componente de
# Pujaz: en GCP lo reemplaza el balanceador de la nube.
#
# El TLS sigue terminando en Pz_waf_fw: HAProxy solo pasa bytes (modo TCP).
# El Service del WAF usa externalTrafficPolicy: Local, así un nodo sin WAF no
# acepta la conexión y HAProxy lo descarta.

locals {
  # kind nombra los workers en el orden de local.nodos: app-1 y app-2 son los dos primeros.
  nodos_app = ["${var.nombre}-worker", "${var.nombre}-worker2"]

  haproxy_cfg = <<-CFG
    global
      log stdout format raw local0

    defaults
      mode tcp
      log global
      option tcplog
      timeout connect 1s
      timeout client 60s
      timeout server 60s
      timeout check 1s
      retries 2
      option redispatch

    %{~for nombre, puertos in { web = [var.puerto_web, 30080], movil = [var.puerto_movil, 30081] } }
    frontend entrada_${nombre}
      bind :${puertos[0]}
      default_backend nodos_${nombre}

    backend nodos_${nombre}
      balance roundrobin
      default-server check inter 1s fall 2 rise 2 on-marked-down shutdown-sessions
      %{~for i, nodo in local.nodos_app}
      server app-${i + 1} ${nodo}:${puertos[1]}
      %{~endfor}
    %{endfor}
  CFG
}

resource "docker_image" "haproxy" {
  name         = "haproxy:lts-alpine"
  keep_locally = true
}

resource "docker_container" "entrada" {
  name    = "${var.nombre}-entrada"
  image   = docker_image.haproxy.image_id
  restart = "unless-stopped"

  networks_advanced {
    name = "kind"
  }

  ports {
    internal = var.puerto_web
    external = var.puerto_web
    ip       = "127.0.0.1"
  }
  ports {
    internal = var.puerto_movil
    external = var.puerto_movil
    ip       = "127.0.0.1"
  }

  upload {
    file    = "/usr/local/etc/haproxy/haproxy.cfg"
    content = local.haproxy_cfg
  }

  depends_on = [kind_cluster.pujaz]
}
