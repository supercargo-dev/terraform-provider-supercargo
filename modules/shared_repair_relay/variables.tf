variable "project_id" {
  description = "The GCP project ID hosting the domain repair relay Cloud Run v2 service."
  type        = string
}

variable "region" {
  description = "The GCP region for the Cloud Run v2 repair relay service."
  type        = string
}

variable "domain" {
  description = "The business domain slug for this repair relay (2-32 lowercase alphanumeric/hyphen chars)."
  type        = string

  validation {
    condition     = can(regex("^[a-z0-9][a-z0-9-]{0,30}[a-z0-9]$", var.domain))
    error_message = "domain must be 2-32 characters matching ^[a-z0-9][a-z0-9-]{0,30}[a-z0-9]$ (e.g. 'payments', 'core-ledger')."
  }
}

variable "shared_gateway_url" {
  description = "The HTTPS base URL of the central Shared Gateway Cloud Run v2 service."
  type        = string

  validation {
    condition     = can(regex("^https://", var.shared_gateway_url))
    error_message = "shared_gateway_url must be an HTTPS URL starting with https://."
  }
}

variable "repair_bucket" {
  description = "The raw GCS bucket name storing quarantined DLQ repair objects (must not include gs:// or slashes)."
  type        = string

  validation {
    condition     = can(regex("^[a-z0-9][a-z0-9._-]{1,220}[a-z0-9]$", var.repair_bucket))
    error_message = "repair_bucket must be a raw GCS bucket name matching ^[a-z0-9][a-z0-9._-]{1,220}[a-z0-9]$ without gs://, slashes, or whitespace."
  }
}

variable "image" {
  description = "Container image URI for the Supercargo Bento repair relay runtime."
  type        = string
  default     = "ghcr.io/supercargo-dev/supercargo-bento:latest"

  validation {
    condition     = trimspace(var.image) != ""
    error_message = "image must be a non-empty container image URI."
  }
}

variable "push_invoker_sa_email" {
  description = "Optional existing Push Invoker service account email (e.g. module.shared_domain.push_invoker_service_account_email). Defaults to the deterministic sc-push-<domain> formula."
  type        = string
  default     = ""

  validation {
    condition     = trimspace(var.push_invoker_sa_email) == "" || can(regex("^[a-z0-9-]+@[a-z0-9.-]+\\.iam\\.gserviceaccount\\.com$", trimspace(var.push_invoker_sa_email)))
    error_message = "push_invoker_sa_email must be empty or a valid IAM service account email ending in .iam.gserviceaccount.com."
  }
}

variable "create_push_invoker_sa" {
  description = "Whether to create the sc-push-<domain> service account in this module (set true only for standalone deployments without modules/shared_domain)."
  type        = bool
  default     = false
}

variable "shared_gateway_audience" {
  description = "Expected OIDC audience for repair relay requests sent to the Shared Gateway. Defaults to var.shared_gateway_url."
  type        = string
  default     = ""
}

variable "bento_config_path" {
  description = "Filesystem path inside the container to the repair relay Bento configuration YAML."
  type        = string
  default     = "/etc/bento/repair_relay.yaml"

  validation {
    condition     = trimspace(var.bento_config_path) != ""
    error_message = "bento_config_path must be non-empty."
  }
}

variable "service_name" {
  description = "Optional custom Cloud Run v2 service name. Defaults to sc-repair-relay-<domain> (truncated to 63 chars)."
  type        = string
  default     = ""

  validation {
    condition     = trimspace(var.service_name) == "" || can(regex("^[a-z]([a-z0-9-]{0,61}[a-z0-9])?$", trimspace(var.service_name)))
    error_message = "service_name must be empty or a valid 1-63 char Cloud Run service name matching ^[a-z]([a-z0-9-]{0,61}[a-z0-9])?$."
  }
}

variable "container_cpu" {
  description = "CPU limit for the Cloud Run v2 repair relay container."
  type        = string
  default     = "1"
}

variable "container_memory" {
  description = "Memory limit for the Cloud Run v2 repair relay container."
  type        = string
  default     = "512Mi"
}

variable "max_instances" {
  description = "Maximum number of Cloud Run instances for both service-level and template-level scaling."
  type        = number
  default     = 3

  validation {
    condition     = var.max_instances > 0
    error_message = "max_instances must be greater than 0."
  }
}

variable "ingress_type" {
  description = "Cloud Run v2 ingress setting for the repair relay service."
  type        = string
  default     = "INGRESS_TRAFFIC_ALL"

  validation {
    condition     = contains(["INGRESS_TRAFFIC_ALL", "INGRESS_TRAFFIC_INTERNAL_ONLY", "INGRESS_TRAFFIC_INTERNAL_LOAD_BALANCER"], var.ingress_type)
    error_message = "ingress_type must be one of INGRESS_TRAFFIC_ALL, INGRESS_TRAFFIC_INTERNAL_ONLY, or INGRESS_TRAFFIC_INTERNAL_LOAD_BALANCER."
  }
}

variable "deletion_protection" {
  description = "Whether to enable Cloud Run deletion protection on the repair relay service."
  type        = bool
  default     = false
}

variable "authorized_invokers" {
  description = "Explicit IAM members granted roles/run.invoker on the repair relay service (public principals are rejected)."
  type        = list(string)
  default     = []

  validation {
    condition = alltrue([
      for m in var.authorized_invokers : !contains(["allUsers", "allAuthenticatedUsers"], trimspace(m))
    ])
    error_message = "authorized_invokers must not grant public access via allUsers or allAuthenticatedUsers."
  }
}

variable "labels" {
  description = "Map of RFC-1035 compliant GCP resource labels (max 64 entries) applied to the Cloud Run v2 service."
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
