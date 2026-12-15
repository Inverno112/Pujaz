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

output "ip_entrada" {
  description = "IP pública fija de la entrada (web en :8080, app móvil en :8081)"
  value       = aws_eip.entrada.public_ip
}

output "eip_entrada" {
  description = "ID de la IP fija, para la anotación del Service del WAF"
  value       = aws_eip.entrada.allocation_id
}

output "subred_entrada" {
  description = "Subred del balanceador: la misma zona de los nodos"
  value       = module.vpc.public_subnets[0]
}

output "rol_ci" {
  description = "Rol que asume GitHub Actions (variable AWS_ROL_CI del repositorio)"
  value       = aws_iam_role.ci.arn
}
