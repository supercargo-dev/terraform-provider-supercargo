locals {
  control_project_id       = trimspace(var.control_project_id)
  resolved_data_project_id = trimspace(var.data_project_id) != "" ? trimspace(var.data_project_id) : local.control_project_id
  is_split_project         = local.resolved_data_project_id != local.control_project_id
  is_prod_env              = contains(["prod", "production"], lower(trimspace(var.environment)))
  starter_gateway_sa_email = "gateway-${var.starter_product_slug}@${local.resolved_data_project_id}.iam.gserviceaccount.com"
  hub_oidc_audience        = trimspace(var.hub_oidc_audience) != "" ? trimspace(var.hub_oidc_audience) : "supercargo-hub-${var.environment}"
  vault_oidc_audience      = trimspace(var.vault_oidc_audience) != "" ? trimspace(var.vault_oidc_audience) : "supercargo-vault-${var.environment}"
  vault_image_uri          = "${var.region}-docker.pkg.dev/${var.supercargo_image_project_id}/vault/vault:${var.vault_image_tag}"

  wif_sa_id            = "github-actions-wif"
  wif_sa_email         = "${local.wif_sa_id}@${local.control_project_id}.iam.gserviceaccount.com"
  hub_runtime_sa_email = "hub-runtime-sa@${local.control_project_id}.iam.gserviceaccount.com"

  wif_target_projects = toset(distinct([local.control_project_id, local.resolved_data_project_id]))

  normalized_additional_hub_invokers = [
    for m in var.additional_hub_invokers : (
      can(regex("^(user|group|serviceAccount|domain):", trimspace(m)))
      ? trimspace(m)
      : "serviceAccount:${trimspace(m)}"
    )
  ]
  hub_authorized_invokers = distinct(concat(
    ["serviceAccount:${local.wif_sa_email}"],
    local.normalized_additional_hub_invokers,
  ))

  vault_authorized_tokenizer_sa = join(",", distinct(concat(
    [local.starter_gateway_sa_email],
    [for sa in var.additional_tokenizer_sas : trimspace(sa)],
  )))

  resolved_telemetry_identity_salt = trimspace(var.telemetry_identity_salt) != "" ? trimspace(var.telemetry_identity_salt) : (length(random_password.telemetry_identity_salt) > 0 ? random_password.telemetry_identity_salt[0].result : "")

  wif_project_role_names = toset([
    "roles/run.admin",
    "roles/bigquery.admin",
    "roles/pubsub.admin",
    "roles/iam.serviceAccountAdmin",
    "roles/iam.serviceAccountUser",
    "roles/resourcemanager.projectIamAdmin",
    "roles/monitoring.admin",
    "roles/serviceusage.serviceUsageAdmin",
  ])
  wif_project_role_bindings = {
    for pair in setproduct(local.wif_target_projects, local.wif_project_role_names) :
    "${pair[0]}|${pair[1]}" => {
      project = pair[0]
      role    = pair[1]
    }
  }

  split_hub_dataplex_lineage_roles = toset([
    "roles/datalineage.producer",
    "roles/datalineage.viewer",
    "roles/dataplex.catalogAdmin",
    "roles/dataplex.dataProductsAdmin",
    "roles/dataplex.contentCreator",
    "roles/dataplex.contentAdmin",
  ])
}

data "google_project" "control" {
  project_id = local.control_project_id
}

resource "google_project_service" "platform_apis" {
  for_each = toset([
    "iam.googleapis.com",
    "iamcredentials.googleapis.com",
    "cloudresourcemanager.googleapis.com",
    "serviceusage.googleapis.com",
    "pubsub.googleapis.com",
  ])

  project            = local.control_project_id
  service            = each.key
  disable_on_destroy = false
}

resource "google_project_service" "split_data_project_apis" {
  for_each = local.is_split_project ? toset([
    "bigquery.googleapis.com",
    "run.googleapis.com",
    "pubsub.googleapis.com",
    "iam.googleapis.com",
    "dataplex.googleapis.com",
    "datalineage.googleapis.com",
    "monitoring.googleapis.com",
    "logging.googleapis.com",
    "serviceusage.googleapis.com",
  ]) : toset([])

  project            = local.resolved_data_project_id
  service            = each.key
  disable_on_destroy = false
}

resource "google_pubsub_topic" "control_plane" {
  name       = "supercargo-control-plane-${var.environment}"
  project    = local.control_project_id
  depends_on = [google_project_service.platform_apis]
}

resource "random_password" "telemetry_identity_salt" {
  count   = !local.is_prod_env && trimspace(var.telemetry_identity_salt) == "" ? 1 : 0
  length  = 32
  special = false
}

module "gh_wif" {
  source = "../gh-wif"

  project_id         = local.control_project_id
  repository         = trimspace(var.github_repository)
  service_account_id = local.wif_sa_id

  depends_on = [google_project_service.platform_apis]
}

module "hub" {
  source = "../hub"

  project_id                    = local.control_project_id
  project_number                = data.google_project.control.number
  region                        = var.region
  environment                   = var.environment
  firestore_project_id          = local.control_project_id
  image_project_id              = var.supercargo_image_project_id
  hub_image_tag                 = var.hub_image_tag
  shovel_image_tag              = var.shovel_image_tag
  control_plane_topic           = google_pubsub_topic.control_plane.name
  create_gateway_invoker        = false
  gateway_service_account_email = null
  oidc_audience                 = local.hub_oidc_audience
  custom_audiences              = [local.hub_oidc_audience]
  ingress_type                  = var.hub_ingress_type
  auth_enforce                  = true
  platform_trust_team           = var.platform_trust_team
  authorized_invokers           = local.hub_authorized_invokers
  bigquery_deletion_protection  = var.bigquery_deletion_protection
  enable_monitoring             = var.enable_monitoring

  depends_on = [
    google_project_service.platform_apis,
    module.gh_wif,
  ]
}

module "vault" {
  source = "../vault"

  project_id                    = local.control_project_id
  project_number                = data.google_project.control.number
  region                        = var.region
  image                         = local.vault_image_uri
  create_gateway_bindings       = false
  gateway_service_account_email = ""
  oidc_audience                 = local.vault_oidc_audience
  custom_audiences              = [local.vault_oidc_audience]
  ingress_type                  = var.vault_ingress_type
  auth_enforce                  = true
  telemetry_identity_salt       = local.resolved_telemetry_identity_salt
  authorized_tokenizer_sa       = local.vault_authorized_tokenizer_sa
  authorized_invokers           = []
  enable_monitoring             = var.enable_monitoring

  depends_on = [google_project_service.platform_apis]
}

resource "google_bigquery_dataset" "supercargo_vault" {
  project                    = local.control_project_id
  dataset_id                 = "supercargo_vault"
  location                   = var.region
  delete_contents_on_destroy = !var.bigquery_deletion_protection

  depends_on = [module.hub]

  lifecycle {
    precondition {
      condition     = !local.is_prod_env || (trimspace(var.telemetry_identity_salt) != "" && trimspace(var.telemetry_identity_salt) != "supercargo-default-salt")
      error_message = "telemetry_identity_salt must be explicitly provided and must not be empty or 'supercargo-default-salt' when environment is 'prod' or 'production'."
    }
    precondition {
      condition     = lower(trimprefix(trimspace(var.platform_trust_team), "serviceAccount:")) != lower(local.wif_sa_email) && !contains([for sa in var.additional_tokenizer_sas : lower(trimprefix(trimspace(sa), "serviceAccount:"))], lower(local.wif_sa_email))
      error_message = "WIF deployment service account must never be bound to platform_trust_team or additional_tokenizer_sas."
    }
  }
}

resource "google_bigquery_table" "token_mappings" {
  project             = local.control_project_id
  dataset_id          = google_bigquery_dataset.supercargo_vault.dataset_id
  table_id            = "token_mappings"
  deletion_protection = var.bigquery_deletion_protection

  time_partitioning {
    type  = "DAY"
    field = "created_at"
  }

  clustering = ["token", "id_search_hash"]

  schema = jsonencode([
    {
      name        = "token"
      type        = "STRING"
      mode        = "REQUIRED"
      description = "The Sovereign Token (HMAC-SHA256 of PII)."
    },
    {
      name        = "ciphertext"
      type        = "BYTES"
      mode        = "REQUIRED"
      description = "The KMS-encrypted cleartext PII."
    },
    {
      name        = "id_search_hash"
      type        = "STRING"
      mode        = "REQUIRED"
      description = "The Blind Index (HMAC-SHA256 of Federated ID)."
    },
    {
      name        = "entity_urn"
      type        = "STRING"
      mode        = "REQUIRED"
      description = "The Federated URN of the entity."
    },
    {
      name        = "created_at"
      type        = "TIMESTAMP"
      mode        = "REQUIRED"
      description = "The time the mapping was created."
    },
  ])
}

resource "google_bigquery_dataset_iam_member" "vault_sa_bq_editor" {
  project    = local.control_project_id
  dataset_id = google_bigquery_dataset.supercargo_vault.dataset_id
  role       = "roles/bigquery.dataEditor"
  member     = "serviceAccount:${module.vault.vault_service_account_email}"
}

resource "google_project_iam_member" "wif_project_roles" {
  for_each = local.wif_project_role_bindings

  project    = each.value.project
  role       = each.value.role
  member     = "serviceAccount:${local.wif_sa_email}"
  depends_on = [module.gh_wif]
}

resource "google_kms_crypto_key_iam_member" "wif_kms_admin" {
  crypto_key_id = module.vault.master_key_id
  role          = "roles/cloudkms.admin"
  member        = "serviceAccount:${local.wif_sa_email}"
  depends_on    = [module.gh_wif]
}

resource "google_project_iam_member" "split_hub_dataplex_lineage_iam" {
  for_each = local.is_split_project ? local.split_hub_dataplex_lineage_roles : toset([])

  project    = local.resolved_data_project_id
  role       = each.key
  member     = "serviceAccount:${local.hub_runtime_sa_email}"
  depends_on = [module.hub, google_project_service.split_data_project_apis]
}
