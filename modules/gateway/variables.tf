variable "project_id" {
  description = "The GCP project ID"
  type        = string
}

variable "region" {
  description = "The GCP region"
  type        = string
}

variable "product_id" {
  description = "The ID of the Data Product (used for naming resources)"
  type        = string
}

variable "environment" {
  description = "The deployment environment (e.g. dev, staging, prod)"
  type        = string
  default     = "dev"
}

variable "image" {
  description = "The container image for The Guardian service"
  type        = string
}

variable "log_level" {
  description = "Log level for the service"
  type        = string
  default     = "info"
}

variable "container_memory" {
  description = "The memory limit for the container."
  type        = string
  default     = "512Mi"
}

variable "container_cpu" {
  description = "The CPU limit for the container."
  type        = string
  default     = "1"
}

variable "pubsub_max_delivery_attempts" {
  description = "The maximum number of delivery attempts for a message."
  type        = number
  default     = 5
}

variable "pubsub_minimum_backoff" {
  description = "The minimum backoff duration for retries."
  type        = string
  default     = "30s"
}

variable "pubsub_maximum_backoff" {
  description = "The maximum backoff duration for retries."
  type        = string
  default     = "600s"
}

variable "pubsub_message_retention_duration" {
  description = "The duration to retain messages in subscriptions."
  type        = string
  default     = "600s" # 10 minutes
}

variable "pubsub_expiration_policy_ttl" {
  description = "The TTL for idle subscriptions to auto-delete."
  type        = string
  default     = "1209600s" # 14 days
}


variable "hub_address" {
  description = "The address of the Hub service"
  type        = string
}

variable "kms_address" {
  description = "The address of the KMS (Vault) service"
  type        = string
}

variable "vault_address" {
  description = "The address of the Vault service"
  type        = string
  default     = ""
}

variable "master_key_uri" {
  description = "The URI of the Master Key in GCP KMS"
  type        = string
}

variable "hub_oidc_audience" {
  description = "The OIDC audience for the Hub service (Internal OIDC)"
  type        = string
  default     = ""
}

variable "vault_oidc_audience" {
  description = "The OIDC audience for the Vault service (Internal OIDC)"
  type        = string
  default     = ""
}

variable "pubsub_push_path" {
  description = "The URL path for Pub/Sub push requests"
  type        = string
  default     = "/pubsub/push/"
}

variable "bigquery_target_table" {
  description = "The BigQuery table to stream clean data into (optional)"
  type        = string
  default     = ""
}

variable "bigquery_subscription_filter" {
  description = "Pub/Sub filter expression for the BigQuery subscription"
  type        = string
  default     = ""
}

variable "bigquery_use_table_schema" {
  description = "Whether to use the BigQuery table schema for the subscription"
  type        = bool
  default     = true
}

variable "bigquery_dataset_id" {
  description = "The BigQuery dataset ID where the table should be created"
  type        = string
  default     = ""
}

variable "contracts" {
  description = "A map of contract configurations for strongly typed BigQuery tables"
  type = map(object({
    id     = string
    schema = string # JSON schema
  }))
  default = {}
}

variable "alert_slack_channel" {
  type        = string
  description = "Slack channel for alerts (e.g. #team-alerts)"
  default     = ""
}

variable "alert_email_address" {
  type        = string
  description = "Email address for alerts"
  default     = ""
}

variable "gateway_audience" {
  type        = string
  description = "The expected audience for OIDC tokens (e.g. the service URL)"
  default     = ""
}

variable "ingress_type" {
  description = "The type of ingress traffic allowed (INGRESS_TRAFFIC_ALL or INGRESS_TRAFFIC_INTERNAL_ONLY or INGRESS_TRAFFIC_INTERNAL_AND_GCLB)"
  type        = string
  default     = "INGRESS_TRAFFIC_ALL"
}

variable "authorized_invokers" {
  description = "List of IAM members authorized to invoke the gateway"
  type        = list(string)
  default     = []
}

variable "authorized_invoker_service_accounts" {
  description = "List of service account emails authorized to invoke the gateway service"
  type        = list(string)
  default     = []
}


variable "auth_enforce" {
  description = "Whether to enforce OIDC authentication (Shadow Mode if false)"
  type        = bool
  default     = true
}

variable "custom_audiences" {
  description = "List of custom audiences to accept for OIDC"
  type        = list(string)
  default     = []
}

variable "force_deploy_trigger" {
  description = "A value that, when changed, triggers a new Cloud Run revision (e.g. git SHA or image digest). Use 'latest' or a fixed value for idempotency."
  type        = string
  default     = "static"
}

variable "bigquery_deletion_protection" {
  description = "Whether to enable deletion protection on BigQuery tables"
  type        = bool
  default     = true
}

variable "enable_dlq_alerts" {
  description = "Whether to enable Cloud Monitoring alert policies for DLQ"
  type        = bool
  default     = true
}

variable "dlq_alert_threshold" {
  description = "Threshold count of undelivered messages in DLQ to trigger alert"
  type        = number
  default     = 0
}

variable "dlq_unacked_message_age_seconds" {
  description = "Threshold age (in seconds) of oldest unacknowledged message in DLQ to trigger alert"
  type        = number
  default     = 300
}

variable "dlq_runbook_url" {
  description = "Runbook URL for DLQ incident remediation"
  type        = string
  default     = "https://docs.supercargo.dev/operations/runbooks/dlq-remediation"
}

variable "alert_pagerduty_service_key" {
  description = "PagerDuty integration/service key for alert routing"
  type        = string
  default     = ""
  sensitive   = true
}

variable "alert_notification_channels" {
  description = "List of existing Cloud Monitoring notification channel IDs to attach to alerts"
  type        = list(string)
  default     = []
}

variable "name_suffix" {
  description = "Optional deterministic suffix appended to resource names for environment/branch disambiguation. Defaults to empty."
  type        = string
  default     = ""
}

variable "service_account_id" {
  description = "Optional custom service account ID for the Gateway. If unset, defaults to 'gateway-<product_id>' with optional name_suffix."
  type        = string
  default     = ""
  validation {
    condition     = var.service_account_id == "" || (length(var.service_account_id) >= 6 && length(var.service_account_id) <= 30 && can(regex("^[a-z]([-a-z0-9]*[a-z0-9])$", var.service_account_id)))
    error_message = "The service_account_id must be between 6 and 30 characters and conform to GCP service account naming conventions."
  }
}

variable "create_service_account" {
  description = "Whether to create the Gateway Service Account (set false when using a pre-existing service account)"
  type        = bool
  default     = true
}

variable "max_instances" {
  description = "The maximum number of instances for the Gateway service"
  type        = number
  default     = 3
}

variable "sla_tier" {
  description = "The SLA tier of the data product (TIER_1, TIER_2, or TIER_3). Calibrates alert thresholds and paging severity."
  type        = string
  default     = "TIER_2"
  validation {
    condition     = contains(["TIER_1", "TIER_2", "TIER_3"], var.sla_tier)
    error_message = "The sla_tier variable must be one of: TIER_1, TIER_2, TIER_3."
  }
}

variable "enable_monitoring_dashboard" {
  description = "Whether to provision the turnkey Cloud Monitoring Dashboard for this data product"
  type        = bool
  default     = true
}

variable "enable_infrastructure_alerts" {
  description = "Whether to provision Cloud Monitoring alert policies for Cloud Run, Pub/Sub, DLT jobs, and BigQuery sinks"
  type        = bool
  default     = true
}

variable "additional_sre_notification_channels" {
  description = "Additional Cloud Monitoring notification channel IDs for SRE / platform monitoring (e.g., webhook, central ops)"
  type        = list(string)
  default     = []
}

variable "unacked_message_age_threshold_seconds" {
  description = "Optional override for Pub/Sub unacknowledged message age alert threshold. If unset, derived from sla_tier."
  type        = number
  default     = null
}

variable "labels" {
  description = "Map of RFC-1035 compliant GCP resource labels (max 64 entries) applied across gateway Cloud Run, Pub/Sub, and BigQuery resources."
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
