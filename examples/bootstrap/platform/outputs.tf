output "control_project_id" {
  description = "The GCP project ID hosting the Supercargo control and security planes."
  value       = module.bootstrap_platform.control_project_id
}

output "data_project_id" {
  description = "Resolved GCP project ID hosting data products."
  value       = module.bootstrap_platform.data_project_id
}

output "is_split_project" {
  description = "Whether data_project_id differs from control_project_id."
  value       = module.bootstrap_platform.is_split_project
}

output "region" {
  description = "The GCP region where Supercargo platform services are deployed."
  value       = module.bootstrap_platform.region
}

output "environment" {
  description = "The deployment environment name."
  value       = module.bootstrap_platform.environment
}

output "hub_url" {
  description = "The Cloud Run URI of the Supercargo Hub service."
  value       = module.bootstrap_platform.hub_url
}

output "hub_service_name" {
  description = "The Cloud Run service name of the Supercargo Hub."
  value       = module.bootstrap_platform.hub_service_name
}

output "hub_oidc_audience" {
  description = "The configured OIDC audience for the Supercargo Hub."
  value       = module.bootstrap_platform.hub_oidc_audience
}

output "vault_url" {
  description = "The Cloud Run URI of the Supercargo Vault service."
  value       = module.bootstrap_platform.vault_url
}

output "vault_service_name" {
  description = "The Cloud Run service name of the Supercargo Vault."
  value       = module.bootstrap_platform.vault_service_name
}

output "vault_oidc_audience" {
  description = "The configured OIDC audience for the Supercargo Vault."
  value       = module.bootstrap_platform.vault_oidc_audience
}

output "master_key_id" {
  description = "The Cloud KMS master CryptoKey ID created for Vault and Gateway encryption."
  value       = module.bootstrap_platform.master_key_id
}

output "wif_provider_name" {
  description = "The full resource name of the GitHub Workload Identity Pool Provider."
  value       = module.bootstrap_platform.wif_provider_name
}

output "wif_service_account" {
  description = "The email address of the GitHub Actions WIF deployment service account."
  value       = module.bootstrap_platform.wif_service_account
}

output "starter_gateway_sa_email" {
  description = "Deterministic service account email pre-authorized in Vault for the starter data product."
  value       = module.bootstrap_platform.starter_gateway_sa_email
}

output "vault_dataset_id" {
  description = "The BigQuery dataset ID created for Vault token mappings."
  value       = module.bootstrap_platform.vault_dataset_id
}

output "token_mappings_table_id" {
  description = "The BigQuery table ID storing PII token mappings."
  value       = module.bootstrap_platform.token_mappings_table_id
}

output "control_plane_topic" {
  description = "The Pub/Sub topic name for control plane ingestion."
  value       = module.bootstrap_platform.control_plane_topic
}
