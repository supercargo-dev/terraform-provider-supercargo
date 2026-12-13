variable "control_project_id" {
  description = "The Stage-1 GCP control project ID hosting Hub, Vault, and KMS."
  type        = string
}

variable "data_project_id" {
  description = "The Stage-1 resolved GCP data project ID hosting the starter data product."
  type        = string
}

variable "region" {
  description = "The GCP region for BigQuery connection and starter data product resources."
  type        = string
  default     = "europe-west1"
}

variable "hub_url" {
  description = "The Supercargo Hub Cloud Run URI exported by Stage 1."
  type        = string
}

variable "hub_service_name" {
  description = "The Supercargo Hub Cloud Run service name exported by Stage 1."
  type        = string
}

variable "hub_oidc_audience" {
  description = "The Supercargo Hub OIDC audience exported by Stage 1."
  type        = string
}

variable "vault_url" {
  description = "The Supercargo Vault Cloud Run URI exported by Stage 1."
  type        = string
}

variable "vault_service_name" {
  description = "The Supercargo Vault Cloud Run service name exported by Stage 1."
  type        = string
}

variable "vault_oidc_audience" {
  description = "The Supercargo Vault OIDC audience exported by Stage 1."
  type        = string
}

variable "master_key_id" {
  description = "The Cloud KMS master CryptoKey resource ID exported by Stage 1."
  type        = string
}

variable "wif_service_account" {
  description = "The GitHub Actions WIF deployment service account email exported by Stage 1."
  type        = string
}

variable "expected_gateway_sa_email" {
  description = "Optional Stage-1 starter_gateway_sa_email to enforce plan-time alignment with the starter data product Gateway service account."
  type        = string
  default     = ""
}

variable "team_name" {
  description = "Slug of the initial Supercargo team to register in Hub."
  type        = string
  default     = "platform-starter"
}

variable "team_data_asset" {
  description = "Authoritative data asset identifier for the initial team."
  type        = string
  default     = "starter"
}

variable "team_members" {
  description = "Additional user or group principals included alongside wif_service_account in the initial team."
  type        = list(string)
  default     = []
}

variable "kms_connection_id" {
  description = "BigQuery Cloud Resource connection ID created for Vault AEAD decryption."
  type        = string
  default     = "supercargo-kms-conn"
}

variable "manifest_file" {
  description = "Path to the starter Data Product manifest file."
  type        = string
}

variable "gateway_image" {
  description = "Container image URI for the starter Data Product Ingestion Gateway."
  type        = string
}

variable "bigquery_dataset_id" {
  description = "Public BigQuery dataset ID for the starter Data Product."
  type        = string
  default     = "starter_orders"
}

variable "bigquery_deletion_protection" {
  description = "Whether to enable BigQuery deletion protection on starter Data Product datasets and tables."
  type        = bool
  default     = false
}

variable "domain" {
  description = "Optional business domain override for canonical sc_domain FinOps attribution."
  type        = string
  default     = ""
}

variable "cost_center" {
  description = "Optional organizational cost center override for canonical sc_cost_center FinOps attribution."
  type        = string
  default     = ""
}

variable "labels" {
  description = "Optional RFC-1035 compliant GCP resource labels for starter Data Product resources."
  type        = map(string)
  default     = {}
}
