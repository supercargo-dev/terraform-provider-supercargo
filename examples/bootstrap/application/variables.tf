variable "platform_state_bucket" {
  description = "GCS bucket storing Stage-1 platform Terraform remote state. Leave empty only when supplying all Stage-1 outputs via explicit override variables."
  type        = string
  default     = ""
}

variable "platform_state_prefix" {
  description = "GCS object prefix for the Stage-1 platform Terraform state."
  type        = string
  default     = "terraform/state"
}

variable "control_project_id" {
  description = "Optional override for Stage-1 control_project_id."
  type        = string
  default     = ""
}

variable "data_project_id" {
  description = "Optional override for Stage-1 data_project_id."
  type        = string
  default     = ""
}

variable "region" {
  description = "Optional override for Stage-1 region."
  type        = string
  default     = ""
}

variable "hub_url" {
  description = "Optional override for Stage-1 hub_url."
  type        = string
  default     = ""
}

variable "hub_service_name" {
  description = "Optional override for Stage-1 hub_service_name."
  type        = string
  default     = ""
}

variable "hub_oidc_audience" {
  description = "Optional override for Stage-1 hub_oidc_audience."
  type        = string
  default     = ""
}

variable "vault_url" {
  description = "Optional override for Stage-1 vault_url."
  type        = string
  default     = ""
}

variable "vault_service_name" {
  description = "Optional override for Stage-1 vault_service_name."
  type        = string
  default     = ""
}

variable "vault_oidc_audience" {
  description = "Optional override for Stage-1 vault_oidc_audience."
  type        = string
  default     = ""
}

variable "master_key_id" {
  description = "Optional override for Stage-1 master_key_id."
  type        = string
  default     = ""
}

variable "wif_service_account" {
  description = "Optional override for Stage-1 wif_service_account."
  type        = string
  default     = ""
}

variable "expected_gateway_sa_email" {
  description = "Optional override for Stage-1 starter_gateway_sa_email."
  type        = string
  default     = ""
}

variable "supercargo_image_project_id" {
  description = "The GCP project ID hosting Supercargo Artifact Registry container images."
  type        = string
  default     = "supercargo-admin"
}

variable "gateway_image_tag" {
  description = "Container image tag for the Ingestion Gateway service."
  type        = string
  default     = "latest"
}

variable "gateway_image" {
  description = "Optional full container image URI override for the Ingestion Gateway."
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
