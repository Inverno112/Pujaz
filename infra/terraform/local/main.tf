# Clúster local: un nodo de control y los cuatro nodos de la vista de despliegue.
# Cada nodo es un contenedor de Docker.

locals {
  nodos = [
    { nombre = "app-1", rol = "app" },
    { nombre = "app-2", rol = "app" },
    { nombre = "data-1", rol = "datos" },
    { nombre = "data-2", rol = "datos" },
  ]
}

resource "kind_cluster" "pujaz" {
  name            = var.nombre
  wait_for_ready  = true
  kubeconfig_path = abspath("${path.module}/kubeconfig")

  kind_config {
    kind        = "Cluster"
    api_version = "kind.x-k8s.io/v1alpha4"

    # Sin puertos publicados: la entrada la hace HAProxy (entrada.tf), que reparte
    # entre los dos nodos app como lo haría el Load Balancer de Google.
    node {
      role = "control-plane"
    }

    dynamic "node" {
      for_each = local.nodos
      content {
        role = "worker"
        labels = {
          "pujaz/nodo" = node.value.nombre
          "pujaz/rol"  = node.value.rol
        }
      }
    }
  }
}

resource "kind_load" "imagen" {
  for_each = var.imagenes

  image        = each.value
  cluster_name = kind_cluster.pujaz.name

  # Un clúster nuevo viene sin imágenes: hay que volver a cargarlas todas.
  lifecycle {
    replace_triggered_by = [kind_cluster.pujaz.id]
  }
}

output "kubeconfig" {
  value = kind_cluster.pujaz.kubeconfig_path
}
