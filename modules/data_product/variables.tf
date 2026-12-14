variable "manifest_file" {
  description = "Path to the Data Product manifest YAML/JSON file"
  type        = string
}

variable "project_id" {
  description = "The GCP project ID"
  type        = string
}

variable "region" {
  description = "The GCP region"
  type        = string
}

variable "contracts" {
  description = "Map of contracts to register and provision"
  type = map(object({
    version      = string
    schema_json  = string
    commit_sha   = string
    content_hash = string
  }))
  default = {}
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

variable "bigquery_dataset_id" {
  description = "The BigQuery dataset ID where the table should be created"
  type        = string
  default     = ""
}

variable "auth_enforce" {
  description = "Whether to enforce OIDC authentication (Shadow Mode if false)"
  type        = bool
  default     = true
}

variable "force_deploy_trigger" {
  description = "A value that, when changed, triggers a new Cloud Run revision (e.g. git SHA or image digest). Use 'latest' or a fixed value for idempotency."
  type        = string
  default     = "static"
}
variable "custom_audiences" {
  type    = list(string)
  default = []
}

variable "gateway_audience" {
  type    = string
  default = ""
}

variable "bigquery_deletion_protection" {
  description = "Whether to enable deletion protection on BigQuery tables"
  type        = bool
  default     = true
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

variable "alert_slack_channel" {
  description = "Slack channel for alerts (e.g. #team-alerts)"
  type        = string
  default     = ""
}

variable "alert_email_address" {
  description = "Email address for alerts"
  type        = string
  default     = ""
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

variable "max_instances" {
  description = "The maximum number of instances for the Gateway service"
  type        = number
  default     = 3
}

variable "dlt_runner_image" {
  description = "The container image for DLT pipeline runners"
  type        = string
  default     = "ghcr.io/supercargo-dev/supercargo-dlt-runner:latest"
}

variable "dlt_deletion_protection" {
  description = "Whether to protect DLT Cloud Run v2 Jobs from accidental deletion"
  type        = bool
  default     = false
}

variable "dlt_time_zone" {
  description = "Time zone for Cloud Scheduler cron jobs (e.g. UTC, America/New_York)"
  type        = string
  default     = "UTC"
}

variable "dlt_cpu" {
  description = "The CPU allocation for DLT Cloud Run jobs"
  type        = string
  default     = "1"
}

variable "dlt_memory" {
  description = "The memory limit for DLT Cloud Run jobs"
  type        = string
  default     = "1Gi"
}

variable "dlt_timeout" {
  description = "The maximum execution timeout for DLT Cloud Run jobs"
  type        = string
  default     = "3600s"
}

variable "dlt_max_retries" {
  description = "The maximum number of retry attempts for failed DLT Cloud Run jobs"
  type        = number
  default     = 3
}

variable "dlt_runner_service_account_id" {
  description = "Optional custom service account ID for DLT runner Cloud Run jobs. If unset, derived deterministically."
  type        = string
  default     = ""
  validation {
    condition     = var.dlt_runner_service_account_id == "" || (length(var.dlt_runner_service_account_id) >= 6 && length(var.dlt_runner_service_account_id) <= 30 && can(regex("^[a-z]([-a-z0-9]*[a-z0-9])$", var.dlt_runner_service_account_id)))
    error_message = "The dlt_runner_service_account_id must be between 6 and 30 characters and conform to GCP service account naming conventions."
  }
}

variable "dlt_scheduler_service_account_id" {
  description = "Optional custom service account ID for DLT Cloud Scheduler jobs. If unset, derived deterministically."
  type        = string
  default     = ""
  validation {
    condition     = var.dlt_scheduler_service_account_id == "" || (length(var.dlt_scheduler_service_account_id) >= 6 && length(var.dlt_scheduler_service_account_id) <= 30 && can(regex("^[a-z]([-a-z0-9]*[a-z0-9])$", var.dlt_scheduler_service_account_id)))
    error_message = "The dlt_scheduler_service_account_id must be between 6 and 30 characters and conform to GCP service account naming conventions."
  }
}

variable "dlt_scheduler_attempt_deadline" {
  description = "The attempt deadline for Cloud Scheduler jobs triggering DLT Cloud Run jobs"
  type        = string
  default     = "320s"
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

variable "internal_bigquery_dataset_id" {
  description = "The BigQuery dataset ID for private internal landing tables. Defaults to '<public_dataset_id>_internal'."
  type        = string
  default     = ""
}

variable "lock_dir" {
  description = "Optional explicit path to the compiled .supercargo/lock directory. If omitted, auto-discovered."
  type        = string
  default     = ""
}

variable "authorized_consumers" {
  description = "List of IAM principals (users, groups, service accounts) granted roles/bigquery.dataViewer strictly on the public dataset."
  type        = list(string)
  default     = []
}

variable "runner_service_accounts" {
  description = "List of runner service account emails (e.g. dbt, ingestion jobs) granted roles/bigquery.dataEditor strictly on the internal dataset."
  type        = list(string)
  default     = []
}

variable "enable_pam_entitlements" {
  description = "Whether to provision GCP Privileged Access Manager (PAM) JIT entitlements for sensitive, reidentified, or role-restricted output ports."
  type        = bool
  default     = true
}

variable "pam_location" {
  description = "GCP PAM location ('global' or a regional identifier such as 'us-central1')."
  type        = string
  default     = "global"
  validation {
    condition     = can(regex("^(global|[a-z]+-[a-z]+[0-9]+)$", var.pam_location))
    error_message = "pam_location must be 'global' or a valid GCP region identifier matching ^(global|[a-z]+-[a-z]+[0-9]+)$."
  }
}

variable "pam_max_request_duration" {
  description = "Maximum GCP PAM grant duration in seconds (bounded between 900s and 3600s)."
  type        = string
  default     = "3600s"
  validation {
    condition     = can(regex("^[0-9]+s$", var.pam_max_request_duration)) && tonumber(trimsuffix(var.pam_max_request_duration, "s")) >= 900 && tonumber(trimsuffix(var.pam_max_request_duration, "s")) <= 3600
    error_message = "pam_max_request_duration must be an integer seconds string between 900s and 3600s (inclusive)."
  }
}

variable "pam_eligible_consumers" {
  description = "List of IAM principals (user:, group:, serviceAccount:, domain:) eligible to request PAM JIT access to sensitive data product output ports."
  type        = list(string)
  default     = []
  validation {
    condition = alltrue([
      for m in var.pam_eligible_consumers : can(regex("^(user|group|serviceAccount|domain):.+$", trimspace(m)))
    ])
    error_message = "Every entry in pam_eligible_consumers must start with user:, group:, serviceAccount:, or domain:."
  }
}

variable "pam_approvers" {
  description = "List of IAM principals (user:, group:, serviceAccount:, domain:) authorized to approve PAM JIT access requests."
  type        = list(string)
  default     = []
  validation {
    condition = alltrue([
      for m in var.pam_approvers : can(regex("^(user|group|serviceAccount|domain):.+$", trimspace(m)))
    ])
    error_message = "Every entry in pam_approvers must start with user:, group:, serviceAccount:, or domain:."
  }
}

variable "enable_reidentified_kms_pam" {
  description = "Whether to include roles/cloudkms.cryptoKeyDecrypter on var.master_key_uri inside PAM JIT entitlements for reidentified ports (opt-in for direct-decrypt BigQuery/CMEK deployments)."
  type        = bool
  default     = false
}

variable "conditional_consumer_grants" {
  description = "Map of time-bounded conditional IAM grants applied to compiled public BigQuery output views with request.time < timestamp(expiration)."
  type = map(object({
    members    = list(string)
    expiration = string
    role       = optional(string, "roles/bigquery.dataViewer")
  }))
  default = {}
  validation {
    condition = alltrue([
      for k, g in var.conditional_consumer_grants : (
        can(regex("^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(Z|[+-][0-9]{2}:[0-9]{2})$", g.expiration)) &&
        can(formatdate("", g.expiration)) &&
        contains(["roles/bigquery.dataViewer", "roles/bigquery.metadataViewer"], coalesce(g.role, "roles/bigquery.dataViewer")) &&
        length(g.members) > 0 &&
        alltrue([
          for m in g.members : can(regex("^(user|group|serviceAccount|domain):.+$", trimspace(m)))
        ])
      )
    ])
    error_message = "Each conditional_consumer_grants entry requires an RFC3339 expiration timestamp, an allowed role (roles/bigquery.dataViewer or roles/bigquery.metadataViewer), and non-empty members prefixed with user:, group:, serviceAccount:, or domain:."
  }
}

variable "environment" {
  description = "Deployment environment label (e.g. dev, staging, prod) forwarded to Bento ingress monitoring."
  type        = string
  default     = "dev"
}

variable "dlt_job_invoker_members" {
  description = "List of IAM members (e.g., Apps Script or workflow service accounts) granted least-privilege roles/run.invoker on Google Sheets DLT Cloud Run v2 Jobs. Never grants roles/run.developer or runWithOverrides."
  type        = list(string)
  default     = []
}

variable "dlt_gsheet_state_bucket_prefix" {
  description = "Optional prefix prepended to the deterministic GCS state bucket name provisioned for Google Sheets DLT input ports."
  type        = string
  default     = ""
}

variable "bento_image" {
  description = "Container image URI for Bento ingress Cloud Run services."
  type        = string
  default     = "ghcr.io/supercargo-dev/supercargo-bento:latest"
}

variable "bento_deletion_protection" {
  description = "Whether to enable Cloud Run deletion protection on Bento ingress services."
  type        = bool
  default     = false
}

variable "bento_hmac_reject_burst_threshold" {
  description = "Threshold of HTTP 401 HMAC rejections per 60s alignment period triggering Bento webhook burst alerts."
  type        = number
  default     = 50
}

variable "bento_vpc_connector_id" {
  description = "Default Serverless VPC Access connector resource ID forwarded to Bento ingress ports when manifest bento_config.vpc_connector_id is omitted or empty."
  type        = string
  default     = ""
  nullable    = false

  validation {
    condition     = var.bento_vpc_connector_id == "" || !can(regex("\\s", var.bento_vpc_connector_id))
    error_message = "bento_vpc_connector_id must not contain whitespace."
  }
}

variable "bento_vpc_egress" {
  description = "Default Cloud Run VPC egress mode forwarded to Bento ingress ports when manifest bento_config.vpc_egress is omitted or empty (PRIVATE_RANGES_ONLY or ALL_TRAFFIC)."
  type        = string
  default     = "PRIVATE_RANGES_ONLY"
  nullable    = false

  validation {
    condition     = contains(["PRIVATE_RANGES_ONLY", "ALL_TRAFFIC"], var.bento_vpc_egress)
    error_message = "bento_vpc_egress must be one of: PRIVATE_RANGES_ONLY, ALL_TRAFFIC."
  }
}

variable "domain" {
  description = "Optional RFC-1035 business domain override for canonical sc_domain FinOps attribution."
  type        = string
  default     = ""
  validation {
    condition     = var.domain == "" || can(regex("^[a-z0-9_-]{1,63}$", var.domain))
    error_message = "domain must be empty or match ^[a-z0-9_-]{1,63}$."
  }
}

variable "cost_center" {
  description = "Optional RFC-1035 organizational cost center override for canonical sc_cost_center FinOps attribution."
  type        = string
  default     = ""
  validation {
    condition     = var.cost_center == "" || can(regex("^[a-z0-9_-]{1,63}$", var.cost_center))
    error_message = "cost_center must be empty or match ^[a-z0-9_-]{1,63}$."
  }
}

variable "labels" {
  description = "Map of RFC-1035 compliant GCP resource labels (max 64 entries) merged beneath canonical sc_* FinOps attribution labels."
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

variable "manage_iceberg_buckets" {
  description = "Whether Supercargo should provision and manage GCS buckets referenced by BigLake Managed Iceberg ports."
  type        = bool
  default     = true
}

variable "manage_iceberg_connections" {
  description = "Whether Supercargo should provision BigLake Cloud Resource connections and bind bucket-scoped storage IAM."
  type        = bool
  default     = true
}

variable "iceberg_archived_retention_days" {
  description = "Retention period in days before archived non-current GCS object versions in managed Iceberg buckets are permanently deleted."
  type        = number
  default     = 30

  validation {
    condition     = var.iceberg_archived_retention_days >= 1 && floor(var.iceberg_archived_retention_days) == var.iceberg_archived_retention_days
    error_message = "iceberg_archived_retention_days must be an integer greater than or equal to 1."
  }
}

