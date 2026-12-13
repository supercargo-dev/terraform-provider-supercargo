variable "control_project_id" {
  description = "The GCP project ID hosting the Supercargo control and security planes (Hub, Vault, KMS, WIF)."
  type        = string

  validation {
    condition     = trimspace(var.control_project_id) != ""
    error_message = "control_project_id must not be empty."
  }
}

variable "data_project_id" {
  description = "Optional GCP project ID hosting data products (defaults to control_project_id for single-project deployments)."
  type        = string
  default     = ""
}

variable "region" {
  description = "The GCP region where Supercargo platform services and datasets are deployed."
  type        = string
  default     = "europe-west1"
}

variable "github_repository" {
  description = "The GitHub repository slug in 'owner/repo' format authorized via Workload Identity Federation."
  type        = string

  validation {
    condition     = can(regex("^[^/\\s]+/[^/\\s]+$", trimspace(var.github_repository)))
    error_message = "github_repository must be formatted as 'owner/repo'."
  }
}

variable "environment" {
  description = "Deployment environment name (e.g., dev, staging, prod)."
  type        = string
  default     = "dev"
}

variable "starter_product_slug" {
  description = "Product slug pre-authorized in Vault for the Stage 2 starter data product."
  type        = string
  default     = "starter-orders"
}

variable "supercargo_image_project_id" {
  description = "The GCP project ID hosting Supercargo Artifact Registry container images."
  type        = string
  default     = "supercargo-admin"
}

variable "hub_image_tag" {
  description = "Container image tag for the Supercargo Hub service."
  type        = string
  default     = "latest"
}

variable "vault_image_tag" {
  description = "Container image tag for the Supercargo Vault service."
  type        = string
  default     = "latest"
}

variable "shovel_image_tag" {
  description = "Container image tag for the Supercargo Metadata Shovel service."
  type        = string
  default     = "latest"
}

variable "hub_oidc_audience" {
  description = "Custom OIDC audience for the Hub service (defaults to supercargo-hub-<environment> when empty)."
  type        = string
  default     = ""
}

variable "vault_oidc_audience" {
  description = "Custom OIDC audience for the Vault service (defaults to supercargo-vault-<environment> when empty)."
  type        = string
  default     = ""
}

variable "hub_ingress_type" {
  description = "Cloud Run ingress setting for Hub."
  type        = string
  default     = "INGRESS_TRAFFIC_ALL"
}

variable "vault_ingress_type" {
  description = "Cloud Run ingress setting for Vault."
  type        = string
  default     = "INGRESS_TRAFFIC_ALL"
}

variable "platform_trust_team" {
  description = "Name of the platform trust team (or trusted SA email) for emergency bypass."
  type        = string
  default     = "platform-trust"
}

variable "additional_hub_invokers" {
  description = "Additional IAM principals (or bare service account emails) granted roles/run.invoker on Hub."
  type        = list(string)
  default     = []
}

variable "additional_tokenizer_sas" {
  description = "Additional service account emails authorized to call Vault tokenization endpoints."
  type        = list(string)
  default     = []
}

variable "telemetry_identity_salt" {
  description = "Secret salt for Vault telemetry identity pseudonymization (auto-generated in non-prod if empty; required in prod/production)."
  type        = string
  default     = ""
  sensitive   = true

  validation {
    condition     = trimspace(var.telemetry_identity_salt) != "supercargo-default-salt"
    error_message = "telemetry_identity_salt must not use the insecure literal 'supercargo-default-salt'."
  }
}

variable "bigquery_deletion_protection" {
  description = "Whether to enable BigQuery table deletion protection on the Vault dataset."
  type        = bool
  default     = false
}

variable "enable_monitoring" {
  description = "Whether to enable Cloud Monitoring packs for Hub and Vault."
  type        = bool
  default     = true
}
