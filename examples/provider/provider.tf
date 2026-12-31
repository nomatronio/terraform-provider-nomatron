variable "service_account_token" {
  type      = string
  sensitive = true
  ephemeral = true
}

terraform {
  required_providers {
    nomatron = {
      source = "nomatronio/nomatron"
    }
  }
}

provider "nomatron" {
  address = "https://nomatron.example.com"
  token   = var.service_account_token
}
