output "region" {
  value = var.region
}

output "cluster" {
  value = module.eks.cluster_name
}

output "registro" {
  description = "Prefijo de las imágenes en ECR"
  value       = split("/", aws_ecr_repository.imagen["pz-waf-fw"].repository_url)[0]
}

output "conectar" {
  value = "aws eks update-kubeconfig --region ${var.region} --name ${module.eks.cluster_name}"
}
