variable "region" {
  description = "Región de AWS"
  type        = string
  default     = "us-east-1"
}

variable "nombre" {
  description = "Nombre del clúster y prefijo de los recursos"
  type        = string
  default     = "pujaz"
}

variable "version_kubernetes" {
  description = "Versión de Kubernetes de EKS (una con soporte estándar: las viejas cobran soporte extendido)"
  type        = string
  default     = "1.37"
}

variable "tipo_nodo" {
  description = "Tipo de máquina de los nodos (el plan gratuito solo permite algunos; este es el más grande)"
  type        = string
  default     = "m7i-flex.large"
}

variable "tipo_nodo_carga" {
  description = "Tipo de máquina del nodo de carga (k6); solo se prende durante la prueba de rendimiento"
  type        = string
  default     = "m7i-flex.large" # 8 GB: con 4 GB, k6 se quedó sin memoria en 1500 usuarios
}

variable "nodos_spot" {
  description = "Nodos que van en máquinas Spot (más baratas, pero AWS puede reclamarlas). Sirve si la cuota On-Demand no alcanza para los 4 nodos, por ejemplo [\"app-2\", \"data-2\"]"
  type        = set(string)
  default     = []
}

variable "imagenes" {
  description = "Repositorios de ECR para las imágenes propias"
  type        = set(string)
  default = [
    "pz-waf-fw",
    "pz-web-fe",
    "pz-api-ag",
    "pz-usuarios-cl",
    "pz-subastas-cl",
    "pz-billetera-cl",
    "pz-catalogo-cl",
    "pz-postpuja-cl",
    "pz-notificaciones-cl",
    "pz-cierre-cl",
    "pz-balanceador-lb",
    "pz-registro-sd",
    "pz-latido-sc",
  ]
}

# Repositorio de GitHub que corre el CI/CD, tal como lo firma GitHub en el token OIDC (claim
# "sub"). El fork usa el formato inmutable: repo:<dueño>@<id dueño>/<repo>@<id repo>.
# Se consulta con: gh api repos/dasayo/Pujaz/actions/oidc/customization/sub
variable "ci_repositorio" {
  description = "Prefijo del sub del token OIDC de GitHub"
  type        = string
  default     = "repo:dasayo@83363300/Pujaz@1407162669"
}

variable "ci_rama" {
  description = "Única rama que puede asumir el rol del CI/CD"
  type        = string
  default     = "feat/despliegue-aws"
}
