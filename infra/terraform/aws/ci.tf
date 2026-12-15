# --- CI/CD desde GitHub Actions (.github/workflows/imagenes-aws.yml) ---
# GitHub entrega al job un token OIDC firmado; AWS lo cambia por credenciales temporales de
# este rol. No hay llaves de AWS guardadas en GitHub. Solo la rama var.ci_rama del fork puede
# asumir el rol.
# El proveedor y el rol sobreviven a "infra/aws.sh abajo" (no cuestan); el acceso al clúster
# se crea y se borra con el clúster.

resource "aws_iam_openid_connect_provider" "github" {
  url            = "https://token.actions.githubusercontent.com"
  client_id_list = ["sts.amazonaws.com"]
  # Sin thumbprint_list: para GitHub, AWS valida el certificado con sus propias CA.
}

data "aws_iam_policy_document" "ci_confianza" {
  statement {
    actions = ["sts:AssumeRoleWithWebIdentity"]
    principals {
      type        = "Federated"
      identifiers = [aws_iam_openid_connect_provider.github.arn]
    }
    condition {
      test     = "StringEquals"
      variable = "token.actions.githubusercontent.com:aud"
      values   = ["sts.amazonaws.com"]
    }
    condition {
      test     = "StringEquals"
      variable = "token.actions.githubusercontent.com:sub"
      values   = ["${var.ci_repositorio}:ref:refs/heads/${var.ci_rama}"]
    }
  }
}

resource "aws_iam_role" "ci" {
  name                 = "${var.nombre}-ci"
  description          = "GitHub Actions: sube imágenes a ECR y despliega en EKS"
  assume_role_policy   = data.aws_iam_policy_document.ci_confianza.json
  max_session_duration = 3600
}

data "aws_iam_policy_document" "ci_permisos" {
  statement {
    sid       = "IniciarSesionEnEcr"
    actions   = ["ecr:GetAuthorizationToken"]
    resources = ["*"]
  }
  statement {
    sid = "SubirImagenes"
    actions = [
      "ecr:BatchCheckLayerAvailability",
      "ecr:BatchGetImage",
      "ecr:CompleteLayerUpload",
      "ecr:DescribeImages",
      "ecr:GetDownloadUrlForLayer",
      "ecr:InitiateLayerUpload",
      "ecr:PutImage",
      "ecr:UploadLayerPart",
    ]
    resources = [for r in aws_ecr_repository.imagen : r.arn]
  }
  statement {
    sid       = "VerElCluster"
    actions   = ["eks:DescribeCluster"]
    resources = ["arn:aws:eks:${var.region}:${data.aws_caller_identity.actual.account_id}:cluster/${var.nombre}"]
  }
}

data "aws_caller_identity" "actual" {}

resource "aws_iam_role_policy" "ci" {
  name   = "imagenes-y-despliegue"
  role   = aws_iam_role.ci.id
  policy = data.aws_iam_policy_document.ci_permisos.json
}

# Dentro del clúster, el rol del CI aplica el overlay de infra/k8s/aws (incluye recursos de
# todo el clúster), por eso es administrador.
resource "aws_eks_access_entry" "ci" {
  cluster_name  = module.eks.cluster_name
  principal_arn = aws_iam_role.ci.arn
}

resource "aws_eks_access_policy_association" "ci" {
  cluster_name  = module.eks.cluster_name
  principal_arn = aws_iam_role.ci.arn
  policy_arn    = "arn:aws:eks::aws:cluster-access-policy/AmazonEKSClusterAdminPolicy"

  access_scope {
    type = "cluster"
  }

  depends_on = [aws_eks_access_entry.ci]
}
