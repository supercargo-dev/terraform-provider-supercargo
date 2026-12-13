output "control_project_id" {
  description = "The GCP project ID hosting the Supercargo control and security planes."
  value       = var.control_project_id
}

output "data_project_id" {
  description = "Resolved GCP project ID hosting data products (equals control_project_id in single-project mode)."
  value       = local.resolved_data_project_id
}

output "is_split_project" {
  description = "Whether data_project_id differs from control_project_id."
  value       = local.is_split_project
}

output "region" {
  description = "The GCP region where Supercargo platform services are deployed."
  value       = var.region
}

output "environment" {
  description = "The deployment environment name."
  value       = var.environment
}

output "hub_url" {
  description = "The Cloud Run URI of the Supercargo Hub service."
  value       = module.hub.service_url
}

output "hub_service_name" {
  description = "The Cloud Run service name of the Supercargo Hub."
  value       = module.hub.service_name
}

output "hub_oidc_audience" {
  description = "The configured OIDC audience for the Supercargo Hub."
  value       = local.hub_oidc_audience
}

output "vault_url" {
  description = "The Cloud Run URI of the Supercargo Vault service."
  value       = module.vault.service_url
}

output "vault_service_name" {
  description = "The Cloud Run service name of the Supercargo Vault."
  value       = module.vault.service_name
}

output "vault_oidc_audience" {
  description = "The configured OIDC audience for the Supercargo Vault."
  value       = local.vault_oidc_audience
}

output "master_key_id" {
  description = "The Cloud KMS master CryptoKey ID created for Vault and Gateway encryption."
  value       = module.vault.master_key_id
}

output "wif_provider_name" {
  description = "The full resource name of the GitHub Workload Identity Pool Provider."
  value       = module.gh_wif.provider_name
}

output "wif_service_account" {
  description = "The email address of the GitHub Actions WIF deployment service account."
  value       = module.gh_wif.service_account_email
}

output "starter_gateway_sa_email" {
  description = "Deterministic service account email pre-authorized in Vault for the starter data product."
  value       = local.starter_gateway_sa_email
}

output "vault_dataset_id" {
  description = "The BigQuery dataset ID created for Vault token mappings."
  value       = google_bigquery_dataset.supercargo_vault.dataset_id
}

output "token_mappings_table_id" {
  description = "The BigQuery table ID storing PII token mappings."
  value       = google_bigquery_table.token_mappings.table_id
}

output "control_plane_topic" {
  description = "The Pub/Sub topic name for control plane ingestion."
  value       = google_pubsub_topic.control_plane.name
}
