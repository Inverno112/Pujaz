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

variable "nodos_spot" {
  description = "Nodos que van en máquinas Spot. La cuota On-Demand de la cuenta (5 vCPU) no alcanza para los 4; Spot tiene otra cuota aparte. Si AWS sube la cuota On-Demand, dejar []"
  type        = set(string)
  default     = ["app-2", "data-2"]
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
