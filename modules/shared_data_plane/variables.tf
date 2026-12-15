variable "project_id" {
  description = "The GCP project ID hosting the central shared data plane."
  type        = string
}

variable "region" {
  description = "The GCP region for the Shared Gateway Cloud Run service and GCS repair bucket."
  type        = string
}

variable "image" {
  description = "The container image URI for the Supercargo Shared Gateway service."
  type        = string
}

variable "hub_address" {
  description = "The gRPC/HTTP address of the Supercargo Hub service."
  type        = string
}

variable "vault_address" {
  description = "The gRPC/HTTP address of the Supercargo Vault service."
  type        = string
}

variable "master_key_uri" {
  description = "The GCP KMS master key URI (with or without gcp-kms:// prefix)."
  type        = string
}

variable "service_name" {
  description = "The Cloud Run v2 service name for the Shared Gateway."
  type        = string
  default     = "shared-gateway"
}

variable "clean_topic_name" {
  description = "The central Pub/Sub topic name for validated clean events."
  type        = string
  default     = "clean-shared"
}

variable "dlq_topic_name" {
  description = "The central Pub/Sub dead-letter topic name."
  type        = string
  default     = "dlq-shared"
}

variable "dlq_dataset_id" {
  description = "The central BigQuery dataset ID holding per-domain DLQ tables and the dlq_all view."
  type        = string
  default     = "dlq"
}

variable "dlq_domains" {
  description = "List of provisioned domain slugs whose dlq.<domain> tables are unioned into dlq.dlq_all. Leave empty on Day 0 for a schema-typed empty view."
  type        = list(string)
  default     = []
  validation {
    condition = alltrue([
      for d in var.dlq_domains : can(regex("^[a-z0-9][a-z0-9-]{0,30}[a-z0-9]$", d))
    ])
    error_message = "Every entry in dlq_domains must be a valid domain slug matching ^[a-z0-9][a-z0-9-]{0,30}[a-z0-9]$ (2-32 lowercase alphanumeric/hyphen chars)."
  }
}

variable "dlq_all_use_wildcard" {
  description = "When true (requires at least one physical table in the dlq dataset), builds dlq_all using a BigQuery wildcard table scan excluding _TABLE_SUFFIX = 'dlq_all'."
  type        = bool
  default     = false
}

variable "max_inflight_per_domain" {
  description = "Maximum concurrent in-flight validation requests permitted per business domain on the Shared Gateway."
  type        = number
  default     = 100
  validation {
    condition     = var.max_inflight_per_domain > 0
    error_message = "max_inflight_per_domain must be greater than 0."
  }
}

variable "auth_enforce" {
  description = "Whether the Shared Gateway enforces OIDC authentication on incoming push requests."
  type        = bool
  default     = true
}

variable "container_memory" {
  description = "Memory limit for the Shared Gateway Cloud Run container."
  type        = string
  default     = "512Mi"
}

variable "container_cpu" {
  description = "CPU limit for the Shared Gateway Cloud Run container."
  type        = string
  default     = "1"
}

variable "max_instances" {
  description = "Maximum Cloud Run container instances for the Shared Gateway."
  type        = number
  default     = 10
}

variable "ingress_type" {
  description = "Cloud Run v2 ingress setting (INGRESS_TRAFFIC_ALL, INGRESS_TRAFFIC_INTERNAL_ONLY, or INGRESS_TRAFFIC_INTERNAL_AND_GCLB)."
  type        = string
  default     = "INGRESS_TRAFFIC_ALL"
}

variable "gateway_audience" {
  description = "Expected OIDC audience for incoming requests to the Shared Gateway."
  type        = string
  default     = ""
}

variable "custom_audiences" {
  description = "Optional list of custom audiences accepted by Cloud Run IAM on the Shared Gateway."
  type        = list(string)
  default     = []
}

variable "hub_oidc_audience" {
  description = "OIDC audience used by the Shared Gateway when authenticating to Hub (defaults to var.hub_address when empty)."
  type        = string
  default     = ""
}

variable "vault_oidc_audience" {
  description = "OIDC audience used by the Shared Gateway when authenticating to Vault (defaults to var.vault_address when empty)."
  type        = string
  default     = ""
}

variable "repair_bucket_name" {
  description = "Optional custom GCS bucket name for DLQ repair staging. Defaults to <project_id>-sc-repair."
  type        = string
  default     = ""
}

variable "repair_bucket_retention_days" {
  description = "Lifecycle retention age in days before objects in the repair GCS bucket are deleted."
  type        = number
  default     = 30
  validation {
    condition     = var.repair_bucket_retention_days > 0
    error_message = "repair_bucket_retention_days must be greater than 0."
  }
}

variable "repair_bucket_force_destroy" {
  description = "Whether to allow Terraform to destroy the repair GCS bucket while objects remain."
  type        = bool
  default     = false
}

variable "bigquery_location" {
  description = "Optional BigQuery dataset location for the central dlq dataset. Defaults to var.region."
  type        = string
  default     = ""
}

variable "bigquery_deletion_protection" {
  description = "Whether to enable deletion protection on BigQuery resources."
  type        = bool
  default     = true
}

variable "labels" {
  description = "Map of RFC-1035 compliant GCP resource labels (max 64 entries) applied across Cloud Run, Pub/Sub, BigQuery, and GCS resources."
  type        = map(string)
  default     = {}
  validation {
    condition = length(var.labels) <= 64 && alltrue([
      for k, v in var.labels : (
        can(regex("^[a-z][a-z0-9_-]{0,62}$", k)) &&
        !startswith(k, "goog") &&
        can(regex("^[a-z0-9_-]{1,63}$", v))
      )
    ])
    error_message = "labels must contain at most 64 entries, with keys matching ^[a-z][a-z0-9_-]{0,62}$ (not starting with 'goog') and values matching ^[a-z0-9_-]{1,63}$."
  }
}

variable "enable_apis" {
  description = "Whether to enable required GCP APIs on the project."
  type        = bool
  default     = true
}

variable "create_service_account" {
  description = "Whether to create the Shared Gateway service account."
  type        = bool
  default     = true
}

variable "service_account_id" {
  description = "Optional custom service account ID for the Shared Gateway. Defaults to 'gateway-shared'."
  type        = string
  default     = ""
  validation {
    condition     = var.service_account_id == "" || (length(var.service_account_id) >= 6 && length(var.service_account_id) <= 30 && can(regex("^[a-z]([-a-z0-9]*[a-z0-9])$", var.service_account_id)))
    error_message = "service_account_id must be empty or 6-30 lowercase alphanumeric/hyphen characters matching ^[a-z]([-a-z0-9]*[a-z0-9])$."
  }
}
