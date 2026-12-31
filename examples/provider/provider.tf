terraform {
  required_providers {
    keenable = {
      source  = "registry.opentofu.org/pankolabs/keenable"
      version = "~> 0.1"
    }
  }
}

# Reads KEENABLE_API_KEY from the environment by default.
provider "keenable" {
  # api_key       = var.keenable_api_key
  # base_url      = "https://api.keenable.ai"
  # client_source = "infra-monitors"
}
