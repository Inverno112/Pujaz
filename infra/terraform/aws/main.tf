# Clúster EKS con los 4 nodos de la vista de despliegue (app-1, app-2, data-1 y data-2) y un
# quinto nodo, "carga", que solo se prende durante la prueba de rendimiento.

data "aws_availability_zones" "disponibles" {
  state = "available"
}

locals {
  zonas = slice(data.aws_availability_zones.disponibles.names, 0, 2)

  # taint: quién no tolera el nodo. "carga" arranca en 0 máquinas (no cobra) y
  # infra/pruebas/aws_evidencia.sh lo sube a 1 solo mientras corre k6.
  nodos = {
    "app-1"  = { rol = "app", tipo = var.tipo_nodo, maquinas = 1, taint = null }
    "app-2"  = { rol = "app", tipo = var.tipo_nodo, maquinas = 1, taint = null }
    "data-1" = { rol = "datos", tipo = var.tipo_nodo, maquinas = 1, taint = "data" }
    "data-2" = { rol = "datos", tipo = var.tipo_nodo, maquinas = 1, taint = "data" }
    "carga"  = { rol = "carga", tipo = var.tipo_nodo_carga, maquinas = 0, taint = "carga" }
  }
}

# --- Red ---
# Solo subredes públicas: los nodos salen a internet (Docker Hub, Rapyd) sin NAT Gateway,
# que cobra por hora. Desde afuera solo entra lo que abre el balanceador.
module "vpc" {
  source  = "terraform-aws-modules/vpc/aws"
  version = "~> 6.0"

  name = var.nombre
  cidr = "10.20.0.0/16"

  azs            = local.zonas
  public_subnets = ["10.20.0.0/20", "10.20.16.0/20"]

  map_public_ip_on_launch = true
  enable_nat_gateway      = false

  # Donde Kubernetes pone el balanceador de red (Service LoadBalancer).
  public_subnet_tags = {
    "kubernetes.io/role/elb"              = "1"
    "kubernetes.io/cluster/${var.nombre}" = "shared"
  }
}

# --- Permiso del driver de discos (EBS) por Pod Identity ---
module "ebs_csi" {
  source  = "terraform-aws-modules/eks-pod-identity/aws"
  version = "~> 2.0"

  name = "${var.nombre}-ebs-csi"

  attach_aws_ebs_csi_policy = true
}

# --- EKS ---
module "eks" {
  source  = "terraform-aws-modules/eks/aws"
  version = "~> 21.0"

  name               = var.nombre
  kubernetes_version = var.version_kubernetes

  endpoint_public_access = true

  # Quien corre Terraform queda como administrador del clúster.
  enable_cluster_creator_admin_permissions = true

  vpc_id     = module.vpc.vpc_id
  subnet_ids = module.vpc.public_subnets

  addons = {
    vpc-cni = {
      before_compute = true
      # Prefijos de IP: más pods por nodo (sin esto, ~29 en m7i-flex.large).
      # enableNetworkPolicy: aplica las NetworkPolicies de infra/k8s/base/redes.yaml.
      configuration_values = jsonencode({
        enableNetworkPolicy = "true"
        env = {
          ENABLE_PREFIX_DELEGATION = "true"
          WARM_PREFIX_TARGET       = "1"
        }
      })
    }
    eks-pod-identity-agent = {
      before_compute = true
    }
    kube-proxy = {}
    coredns    = {}
    aws-ebs-csi-driver = { # discos de las bases
      pod_identity_association = [{
        role_arn        = module.ebs_csi.iam_role_arn
        service_account = "ebs-csi-controller-sa"
      }]
    }
    metrics-server = {} # lo usa el HPA
  }

  eks_managed_node_groups = {
    for nombre, nodo in local.nodos : nombre => {
      ami_type       = "AL2023_x86_64_STANDARD"
      instance_types = [nodo.tipo]
      capacity_type  = contains(var.nodos_spot, nombre) ? "SPOT" : "ON_DEMAND"

      min_size     = nodo.maquinas
      max_size     = 1
      desired_size = nodo.maquinas

      # Todos en la misma zona: un disco EBS solo se monta en su zona, y un nodo
      # recreado en otra dejaría a su base sin disco.
      subnet_ids = [module.vpc.public_subnets[0]]

      labels = {
        "pujaz/rol"  = nodo.rol
        "pujaz/nodo" = nombre
      }

      # Los nodos de datos solo reciben las bases y sus copias, y el de carga solo k6
      # (los que toleran el taint).
      taints = nodo.taint == null ? {} : {
        rol = {
          key    = "role"
          value  = nodo.taint
          effect = "NO_SCHEDULE"
        }
      }

      # Con prefijos de IP caben más pods; el kubelet debe saberlo.
      cloudinit_pre_nodeadm = [{
        content_type = "application/node.eks.aws"
        content      = <<-EOT
          ---
          apiVersion: node.eks.aws/v1alpha1
          kind: NodeConfig
          spec:
            kubelet:
              config:
                maxPods: 110
        EOT
      }]
    }
  }
}

# --- Imágenes propias ---
resource "aws_ecr_repository" "imagen" {
  for_each = var.imagenes

  name                 = each.value
  image_tag_mutability = "MUTABLE"
  force_delete         = true # que destroy no falle por las imágenes guardadas
}

# --- IP pública fija de la entrada ---
# Se la asigna el balanceador de red (NLB) del WAF. Sobrevive a "infra/aws.sh abajo", como las
# imágenes: la URL y el certificado son los mismos cada vez que se sube, y la app móvil se
# compila una sola vez.
resource "aws_eip" "entrada" {
  domain = "vpc"

  tags = {
    Name = "${var.nombre}-entrada"
  }
}
