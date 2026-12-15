provider "google" {
  project = var.project_id
  region  = var.region
}

provider "supercargo" {
  hub_address = var.hub_address
  audience    = var.hub_oidc_audience != "" ? var.hub_oidc_audience : null
}

data "supercargo_shared_plane_products" "this" {
  domain             = var.domain
  provisioning_state = var.provisioning_state
  project_id         = var.project_id
}

module "shared_domain" {
  source = "../../modules/shared_domain"

  project_id                  = var.project_id
  region                      = var.region
  domain                      = var.domain
  shared_gateway_service_name = var.shared_gateway_service_name
  shared_gateway_uri          = var.shared_gateway_uri
  provisioning_state          = var.provisioning_state
  products                    = data.supercargo_shared_plane_products.this.products
  labels                      = var.labels
}

module "shared_repair_relay" {
  source = "../../modules/shared_repair_relay"

  project_id             = var.project_id
  region                 = var.region
  domain                 = var.domain
  shared_gateway_url     = var.shared_gateway_uri
  repair_bucket          = var.repair_bucket
  push_invoker_sa_email  = module.shared_domain.push_invoker_service_account_email
  create_push_invoker_sa = false
  labels                 = var.labels

  depends_on = [module.shared_domain]
}
