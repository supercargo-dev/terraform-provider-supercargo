terraform {
  required_version = ">= 1.5"

  required_providers {
    supercargo = {
      source  = "supercargo-dev/supercargo"
      version = ">= 0.1.0"
    }
    google = {
      source  = "hashicorp/google"
      version = ">= 5.30"
    }
  }
}
