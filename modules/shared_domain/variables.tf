variable "project_id" {
  description = "The GCP project ID hosting the shared data plane and per-domain resources."
  type        = string
}

variable "region" {
  description = "The GCP region of the Shared Gateway Cloud Run service."
  type        = string
}

variable "domain" {
  description = "The business domain slug for this shared-plane domain stack (2-32 lowercase alphanumeric/hyphen chars)."
  type        = string
  validation {
    condition     = can(regex("^[a-z0-9][a-z0-9-]{0,30}[a-z0-9]$", var.domain))
    error_message = "domain must be 2-32 characters matching ^[a-z0-9][a-z0-9-]{0,30}[a-z0-9]$ (e.g. 'payments', 'core-ledger')."
  }
}

variable "shared_gateway_service_name" {
  description = "The Cloud Run v2 service name of the central Shared Gateway."
  type        = string
}

variable "shared_gateway_uri" {
  description = "The HTTPS base URI of the central Shared Gateway Cloud Run v2 service."
  type        = string
}

variable "provisioning_state" {
  description = "Optional Hub provisioning_state filter passed to data.supercargo_shared_plane_products (empty queries all states)."
  type        = string
  default     = ""
}

variable "products" {
  description = "Optional explicit list of shared-plane products (when non-null, bypasses data.supercargo_shared_plane_products)."
  type = list(object({
    urn                = optional(string, "")
    slug               = string
    domain             = optional(string, "")
    owner_team         = optional(string, "")
    provisioning_state = optional(string, "")
    push_invoker_sa    = optional(string, "")
    raw_topic          = optional(string, "")
    internal_tables = list(object({
      input_port_name = string
      contract_urn    = string
      record_name     = optional(string, "")
      dataset_id      = optional(string, "")
      table_id        = string
      bq_schema_json  = string
    }))
  }))
  default = null
}

variable "gateway_audience" {
  description = "Expected OIDC audience for Pub/Sub push tokens sent to the Shared Gateway. Defaults to var.shared_gateway_uri."
  type        = string
  default     = ""
}

variable "pubsub_push_path" {
  description = "HTTP path on the Shared Gateway that receives Pub/Sub push requests."
  type        = string
  default     = "/pubsub/push/"
}

variable "clean_topic_name" {
  description = "Name of the central clean-shared Pub/Sub topic provisioned by shared_data_plane."
  type        = string
  default     = "clean-shared"
}

variable "dlq_topic_name" {
  description = "Name of the central dlq-shared Pub/Sub topic provisioned by shared_data_plane."
  type        = string
  default     = "dlq-shared"
}

variable "dlq_dataset_id" {
  description = "BigQuery dataset ID holding per-domain DLQ tables provisioned by shared_data_plane."
  type        = string
  default     = "dlq"
}

variable "dlq_partition_expiration_ms" {
  description = "Partition expiration in milliseconds for dlq.<domain> (defaults to 30 days: 2592000000 ms)."
  type        = number
  default     = 2592000000
}

variable "pubsub_ack_deadline_seconds" {
  description = "Ack deadline in seconds for the domain raw push subscription."
  type        = number
  default     = 30
}

variable "pubsub_max_delivery_attempts" {
  description = "Maximum delivery attempts before Pub/Sub forwards messages to dlq-shared."
  type        = number
  default     = 5
}

variable "pubsub_minimum_backoff" {
  description = "Minimum exponential backoff duration for Pub/Sub retry policies."
  type        = string
  default     = "10s"
}

variable "pubsub_maximum_backoff" {
  description = "Maximum exponential backoff duration for Pub/Sub retry policies."
  type        = string
  default     = "600s"
}

variable "pubsub_message_retention_duration" {
  description = "Unacknowledged message retention duration for Pub/Sub subscriptions."
  type        = string
  default     = "600s"
}

variable "bigquery_location" {
  description = "Optional BigQuery location for per-product internal datasets. Defaults to var.region."
  type        = string
  default     = ""
}

variable "bigquery_deletion_protection" {
  description = "Whether to enable deletion protection on dlq.<domain> and internal landing BigQuery tables."
  type        = bool
  default     = true
}

variable "bigquery_use_table_schema" {
  description = "Whether clean_bq Pub/Sub BigQuery subscriptions validate against the destination BigQuery table schema."
  type        = bool
  default     = true
}

variable "labels" {
  description = "Map of RFC-1035 compliant GCP resource labels (max 64 entries) applied across Pub/Sub and BigQuery resources."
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
