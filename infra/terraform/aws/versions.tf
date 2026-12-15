terraform {
  required_version = ">= 1.9"

  required_providers {
    aws = {
      source  = "hashicorp/aws"
      version = "~> 6.0"
    }
  }
}

# Credenciales: las de la CLI de AWS (aws configure / aws login), nunca en el repo.
provider "aws" {
  region = var.region

  default_tags {
    tags = {
      Proyecto  = "pujaz"
      Terraform = "true"
    }
  }
}
