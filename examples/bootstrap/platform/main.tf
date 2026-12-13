module "bootstrap_platform" {
  source = "../../../modules/bootstrap_platform"

  control_project_id           = var.control_project_id
  data_project_id              = var.data_project_id
  region                       = var.region
  github_repository            = var.github_repository
  environment                  = var.environment
  starter_product_slug         = var.starter_product_slug
  supercargo_image_project_id  = var.supercargo_image_project_id
  hub_image_tag                = var.hub_image_tag
  vault_image_tag              = var.vault_image_tag
  shovel_image_tag             = var.shovel_image_tag
  hub_oidc_audience            = var.hub_oidc_audience
  vault_oidc_audience          = var.vault_oidc_audience
  hub_ingress_type             = var.hub_ingress_type
  vault_ingress_type           = var.vault_ingress_type
  platform_trust_team          = var.platform_trust_team
  additional_hub_invokers      = var.additional_hub_invokers
  additional_tokenizer_sas     = var.additional_tokenizer_sas
  telemetry_identity_salt      = var.telemetry_identity_salt
  bigquery_deletion_protection = var.bigquery_deletion_protection
  enable_monitoring            = var.enable_monitoring
}
