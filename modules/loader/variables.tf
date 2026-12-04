variable "project_id" {
  description = "GCP Project ID"
  type        = string
}

variable "region" {
  description = "GCP Region"
  type        = string
  default     = "europe-west1"
}

variable "domain_name" {
  description = "Data Domain Name (e.g. finance, marketing)"
  type        = string
}

variable "image" {
  description = "Container Image URL"
  type        = string
}

variable "ingress_config" {
  description = "JSON Configuration for the Ingress Service"
  type        = string
}

variable "bucket_name" {
  description = "Source GCS Bucket Name (optional when create_landing_bucket = true)"
  type        = string
  default     = ""
}

variable "create_landing_bucket" {
  description = "Whether this loader module should provision and own the GCS landing bucket"
  type        = bool
  default     = false
}

variable "landing_bucket_name" {
  description = "Optional explicit GCS landing bucket name when create_landing_bucket = true. Defaults to '<project_id>-<product_name|domain_name>-landing'."
  type        = string
  default     = ""
}

variable "landing_bucket_force_destroy" {
  description = "Whether to allow Terraform to destroy the managed GCS landing bucket even if objects remain"
  type        = bool
  default     = false
}

variable "product_name" {
  description = "Optional Data Product slug used in deterministic default landing_bucket_name derivation"
  type        = string
  default     = ""
}

variable "target_topic_ids" {
  description = "List of Target Pub/Sub Topic IDs to grant publish permissions on"
  type        = list(string)
}

variable "dlq_topic_id" {
  description = "Pub/Sub Topic ID for Dead Letter Queue"
  type        = string
}

variable "ingress_type" {
  description = "The type of ingress traffic allowed (INGRESS_TRAFFIC_ALL or INGRESS_TRAFFIC_INTERNAL_ONLY or INGRESS_TRAFFIC_INTERNAL_AND_GCLB)"
  type        = string
  default     = "INGRESS_TRAFFIC_INTERNAL_ONLY"
}

variable "allowed_gcs_buckets" {
  description = "Comma-separated list of allowed GCS bucket names for ingestion"
  type        = string
  default     = ""
}

variable "max_instances" {
  description = "The maximum number of instances for the Loader service"
  type        = number
  default     = 3
}

variable "labels" {
  description = "Map of RFC-1035 compliant GCP resource labels (max 64 entries) applied across loader Cloud Run, Pub/Sub, and managed GCS bucket resources."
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

