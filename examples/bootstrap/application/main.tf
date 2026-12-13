data "terraform_remote_state" "platform" {
  count   = trimspace(var.platform_state_bucket) != "" ? 1 : 0
  backend = "gcs"

  config = {
    bucket = trimspace(var.platform_state_bucket) != "" ? trimspace(var.platform_state_bucket) : "supercargo-bootstrap-unused"
    prefix = var.platform_state_prefix
  }
}

locals {
  control_project_id        = trimspace(var.control_project_id) != "" ? trimspace(var.control_project_id) : try(data.terraform_remote_state.platform[0].outputs.control_project_id, "")
  data_project_id           = trimspace(var.data_project_id) != "" ? trimspace(var.data_project_id) : try(data.terraform_remote_state.platform[0].outputs.data_project_id, "")
  region                    = trimspace(var.region) != "" ? trimspace(var.region) : try(data.terraform_remote_state.platform[0].outputs.region, "europe-west1")
  hub_url                   = trimspace(var.hub_url) != "" ? trimspace(var.hub_url) : try(data.terraform_remote_state.platform[0].outputs.hub_url, "")
  hub_service_name          = trimspace(var.hub_service_name) != "" ? trimspace(var.hub_service_name) : try(data.terraform_remote_state.platform[0].outputs.hub_service_name, "")
  hub_oidc_audience         = trimspace(var.hub_oidc_audience) != "" ? trimspace(var.hub_oidc_audience) : try(data.terraform_remote_state.platform[0].outputs.hub_oidc_audience, "")
  vault_url                 = trimspace(var.vault_url) != "" ? trimspace(var.vault_url) : try(data.terraform_remote_state.platform[0].outputs.vault_url, "")
  vault_service_name        = trimspace(var.vault_service_name) != "" ? trimspace(var.vault_service_name) : try(data.terraform_remote_state.platform[0].outputs.vault_service_name, "")
  vault_oidc_audience       = trimspace(var.vault_oidc_audience) != "" ? trimspace(var.vault_oidc_audience) : try(data.terraform_remote_state.platform[0].outputs.vault_oidc_audience, "")
  master_key_id             = trimspace(var.master_key_id) != "" ? trimspace(var.master_key_id) : try(data.terraform_remote_state.platform[0].outputs.master_key_id, "")
  wif_service_account       = trimspace(var.wif_service_account) != "" ? trimspace(var.wif_service_account) : try(data.terraform_remote_state.platform[0].outputs.wif_service_account, "")
  expected_gateway_sa_email = trimspace(var.expected_gateway_sa_email) != "" ? trimspace(var.expected_gateway_sa_email) : try(data.terraform_remote_state.platform[0].outputs.starter_gateway_sa_email, "")
  gateway_image             = trimspace(var.gateway_image) != "" ? trimspace(var.gateway_image) : "${local.region}-docker.pkg.dev/${var.supercargo_image_project_id}/gateway/gateway:${var.gateway_image_tag}"
}

provider "google" {
  project = local.data_project_id != "" ? local.data_project_id : null
  region  = local.region
}

provider "supercargo" {
  hub_address = local.hub_url
  audience    = local.hub_oidc_audience
}

module "bootstrap_application" {
  source = "../../../modules/bootstrap_application"

  control_project_id           = local.control_project_id
  data_project_id              = local.data_project_id
  region                       = local.region
  hub_url                      = local.hub_url
  hub_service_name             = local.hub_service_name
  hub_oidc_audience            = local.hub_oidc_audience
  vault_url                    = local.vault_url
  vault_service_name           = local.vault_service_name
  vault_oidc_audience          = local.vault_oidc_audience
  master_key_id                = local.master_key_id
  wif_service_account          = local.wif_service_account
  expected_gateway_sa_email    = local.expected_gateway_sa_email
  team_name                    = var.team_name
  team_data_asset              = var.team_data_asset
  team_members                 = var.team_members
  kms_connection_id            = var.kms_connection_id
  manifest_file                = "${path.module}/starter-orders.product.sc.yaml"
  gateway_image                = local.gateway_image
  bigquery_dataset_id          = var.bigquery_dataset_id
  bigquery_deletion_protection = var.bigquery_deletion_protection
  domain                       = var.domain
  cost_center                  = var.cost_center
  labels                       = var.labels
}
