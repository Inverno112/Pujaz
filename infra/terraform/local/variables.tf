variable "nombre" {
  description = "Nombre del clúster"
  type        = string
  default     = "pujaz"
}

variable "puerto_web" {
  description = "Puerto del Mac para la web"
  type        = number
  default     = 8080
}

variable "puerto_movil" {
  description = "Puerto del Mac para la app móvil"
  type        = number
  default     = 8081
}

variable "imagenes" {
  description = "Imágenes propias que se cargan en los nodos (deben existir en Docker)"
  type        = set(string)
  default = [
    "pujaz-replicas-pz-waf-fw:latest",
    "pujaz-replicas-pz-web-fe:latest",
    "pujaz-replicas-pz-api-ag:latest",
    "pujaz-replicas-pz-usuarios-cl:latest",
    "pujaz-replicas-pz-subastas-cl:latest",
    "pujaz-replicas-pz-billetera-cl:latest",
    "pujaz-replicas-pz-catalogo-cl:latest",
    "pujaz-replicas-pz-postpuja-cl:latest",
    "pujaz-replicas-pz-notificaciones-cl:latest",
    "pujaz-replicas-pz-cierre-cl:latest",
    "pujaz-replicas-pz-balanceador-lb:latest",
    "pujaz-replicas-pz-registro-sd:latest",
    "pujaz-replicas-pz-latido-sc:latest",
  ]
}
