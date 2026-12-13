resource "supercargo_team" "initial" {
  name       = var.team_name
  data_asset = var.team_data_asset
  members    = distinct(compact(concat([trimspace(var.wif_service_account)], var.team_members)))

  lifecycle {
    precondition {
      condition     = trimspace(var.control_project_id) != "" && trimspace(var.data_project_id) != ""
      error_message = "control_project_id and data_project_id must be provided from Stage-1 outputs or explicit overrides."
    }
    precondition {
      condition     = trimspace(var.hub_url) != "" && trimspace(var.hub_service_name) != "" && trimspace(var.hub_oidc_audience) != ""
      error_message = "hub_url, hub_service_name, and hub_oidc_audience must be provided from Stage-1 outputs or explicit overrides."
    }
    precondition {
      condition     = trimspace(var.vault_url) != "" && trimspace(var.vault_service_name) != "" && trimspace(var.vault_oidc_audience) != ""
      error_message = "vault_url, vault_service_name, and vault_oidc_audience must be provided from Stage-1 outputs or explicit overrides."
    }
    precondition {
      condition     = trimspace(var.master_key_id) != "" && trimspace(var.wif_service_account) != ""
      error_message = "master_key_id and wif_service_account must be provided from Stage-1 outputs or explicit overrides."
    }
  }
}

resource "google_project_service" "bigqueryconnection_api" {
  project            = var.data_project_id
  service            = "bigqueryconnection.googleapis.com"
  disable_on_destroy = false
}

resource "google_bigquery_connection" "kms_conn" {
  connection_id = var.kms_connection_id
  project       = var.data_project_id
  location      = var.region
  friendly_name = "Supercargo KMS Connection"
  cloud_resource {}

  depends_on = [google_project_service.bigqueryconnection_api]
}

resource "google_kms_crypto_key_iam_member" "kms_conn_decrypter" {
  crypto_key_id = var.master_key_id
  role          = "roles/cloudkms.cryptoKeyDecrypter"
  member        = "serviceAccount:${google_bigquery_connection.kms_conn.cloud_resource[0].service_account_id}"
}

module "starter_data_product" {
  source = "../data_product"

  manifest_file                = var.manifest_file
  project_id                   = var.data_project_id
  region                       = var.region
  image                        = var.gateway_image
  hub_address                  = var.hub_url
  kms_address                  = var.vault_url
  master_key_uri               = var.master_key_id
  hub_oidc_audience            = var.hub_oidc_audience
  vault_oidc_audience          = var.vault_oidc_audience
  bigquery_dataset_id          = var.bigquery_dataset_id
  bigquery_deletion_protection = var.bigquery_deletion_protection
  auth_enforce                 = true
  domain                       = var.domain
  cost_center                  = var.cost_center
  labels                       = var.labels
}

resource "google_cloud_run_v2_service_iam_member" "gateway_hub_invoker" {
  project  = var.control_project_id
  location = var.region
  name     = var.hub_service_name
  role     = "roles/run.invoker"
  member   = "serviceAccount:${module.starter_data_product.service_account_email}"

  depends_on = [module.starter_data_product, supercargo_team.initial]
}

resource "google_cloud_run_v2_service_iam_member" "gateway_vault_invoker" {
  project  = var.control_project_id
  location = var.region
  name     = var.vault_service_name
  role     = "roles/run.invoker"
  member   = "serviceAccount:${module.starter_data_product.service_account_email}"

  depends_on = [module.starter_data_product, supercargo_team.initial]

  lifecycle {
    precondition {
      condition     = trimspace(var.expected_gateway_sa_email) == "" || module.starter_data_product.service_account_email == trimspace(var.expected_gateway_sa_email)
      error_message = "Gateway SA alignment failed: module.starter_data_product.service_account_email (${module.starter_data_product.service_account_email}) does not match Stage-1 expected_gateway_sa_email (${trimspace(var.expected_gateway_sa_email)}). Verify starter_product_slug in Stage 1 matches the URN product slug in your starter manifest."
    }
  }
}

resource "google_kms_crypto_key_iam_member" "gateway_kms_user" {
  crypto_key_id = var.master_key_id
  role          = "roles/cloudkms.cryptoKeyEncrypterDecrypter"
  member        = "serviceAccount:${module.starter_data_product.service_account_email}"

  depends_on = [module.starter_data_product, supercargo_team.initial]
}
