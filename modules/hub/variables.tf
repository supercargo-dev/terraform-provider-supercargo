variable "project_id" {
  description = "The GCP Project ID"
  type        = string
}

variable "project_number" {
  description = "The GCP Project Number"
  type        = string
}

variable "region" {
  description = "The GCP region"
  type        = string
}

variable "hub_image_tag" {
  description = "The image tag for the hub service (Git SHA). Optional for local infra updates."
  type        = string
  default     = ""
}

variable "environment" {
  description = "The environment name (dev, staging, prod)"
  type        = string
}

variable "firestore_project_id" {
  description = "Project ID where Firestore resides"
  type        = string
}

variable "image_project_id" {
  description = "Project ID where the Artifact Registry resides"
  type        = string
}

variable "gateway_service_account_email" {
  description = "The service account email of the Ingestion Gateway"
  type        = string
  default     = null
}

variable "create_gateway_invoker" {
  description = "Whether to create the IAM binding for the Gateway service account"
  type        = bool
  default     = false
}

variable "oidc_audience" {
  description = "The expected audience for OIDC tokens"
  type        = string
  default     = ""
}

variable "shovel_image_tag" {
  description = "The image tag for the metadata_shovel service"
  type        = string
  default     = ""
}

variable "control_plane_topic" {
  description = "The Pub/Sub topic ID for the control plane ingestion"
  type        = string
}

variable "platform_trust_team" {
  description = "The name of the platform trust team (or email of trusted SA) for emergency bypass"
  type        = string
  default     = "platform-trust"
}

variable "ingress_type" {
  description = "The type of ingress traffic allowed (INGRESS_TRAFFIC_ALL or INGRESS_TRAFFIC_INTERNAL_ONLY or INGRESS_TRAFFIC_INTERNAL_AND_GCLB)"
  type        = string
  default     = "INGRESS_TRAFFIC_ALL"
}

variable "authorized_invokers" {
  description = "List of IAM members authorized to invoke the hub directly"
  type        = list(string)
  default     = []
}

variable "authorized_reporter_sas" {
  description = "List of service account emails authorized to report anomalies or lineage directly to Hub (wired to HUB_AUTHORIZED_REPORTER_SA)"
  type        = list(string)
  default     = []
  validation {
    condition = alltrue([
      for sa in var.authorized_reporter_sas :
      trimspace(sa) != "" && !can(regex(",", sa))
    ])
    error_message = "Each entry in authorized_reporter_sas must be a non-empty principal string without commas."
  }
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

variable "iam_domain" {
  description = "The domain for IAM groups and users"
  type        = string
  default     = "example.com"
}

variable "topic_routing" {
  description = "A map of URN prefixes to Pub/Sub topic names for custom routing in the metadata shovel."
  type        = map(string)
  default     = {}
}

variable "enable_audit_sink" {
  description = "Whether to provision the BigQuery audit sink and Pub/Sub subscription for outbox events"
  type        = bool
  default     = true
}

variable "audit_dataset_id" {
  description = "The BigQuery dataset ID for storing raw and materialized audit outbox events"
  type        = string
  default     = "supercargo_audit"
}

variable "audit_table_id" {
  description = "The BigQuery table ID for raw outbox events"
  type        = string
  default     = "outbox_events"
}

variable "audit_view_id" {
  description = "The BigQuery view ID for canonical outbox events"
  type        = string
  default     = "outbox_events_view"
}

variable "bigquery_location" {
  description = "The BigQuery dataset location (defaults to region if empty)"
  type        = string
  default     = ""
}

variable "bigquery_deletion_protection" {
  description = "Whether to enable deletion protection on BigQuery datasets and tables"
  type        = bool
  default     = true
}

variable "mcp_enabled" {
  description = "Whether to deploy the Supercargo MCP companion Cloud Run service"
  type        = bool
  default     = false
}

variable "mcp_image_tag" {
  description = "The image tag for the supercargo-mcp service (Git SHA). Optional for local infra updates."
  type        = string
  default     = ""
}

variable "mcp_max_instances" {
  description = "The maximum number of instances for the MCP companion service"
  type        = number
  default     = 3
}

variable "mcp_allowed_invokers" {
  description = "List of IAM members authorized to invoke the MCP companion service (e.g. serviceAccount:..., group:...)"
  type        = list(string)
  default     = []
}

variable "mcp_oidc_audience" {
  description = "Custom OIDC audience for the MCP companion service. In non-development environments, either this or var.oidc_audience must be set to enforce fail-closed token validation."
  type        = string
  default     = ""
}

variable "enable_health_mesh" {
  description = "Whether to provision the Pub/Sub health events mesh, BigQuery catalog dataset, and streaming subscription"
  type        = bool
  default     = true
}

variable "health_events_topic" {
  description = "Base Pub/Sub topic name for asset health transition events"
  type        = string
  default     = "supercargo-health-events"
}

variable "catalog_dataset_id" {
  description = "BigQuery dataset ID for asset catalog and health history"
  type        = string
  default     = "supercargo_catalog"
}

variable "health_history_table_id" {
  description = "BigQuery table ID for asset health transition history"
  type        = string
  default     = "asset_health_history"
}

variable "current_health_view_id" {
  description = "BigQuery view ID for latest asset health analytical projection"
  type        = string
  default     = "asset_current_health"
}

variable "incident_events_topic" {
  description = "Base Pub/Sub topic name for bounded asset incident CDC events"
  type        = string
  default     = "supercargo-incident-events"
}

variable "incident_events_table_id" {
  description = "BigQuery table ID for append-only asset incident CDC events"
  type        = string
  default     = "asset_incident_events"
}

variable "incidents_view_id" {
  description = "BigQuery view ID for deduplicated bounded asset incidents"
  type        = string
  default     = "asset_incidents"
}

variable "timesfm_incident_feedback_view_id" {
  description = "BigQuery view ID for TimesFM false-negative and false-alarm incident feedback"
  type        = string
  default     = "v_timesfm_incident_feedback"
}

variable "enable_lineage_history" {
  description = "Whether to provision the Pub/Sub lineage events topic, BigQuery lineage_events_history table, and streaming subscription"
  type        = bool
  default     = true
}

variable "lineage_events_topic" {
  description = "Base Pub/Sub topic name for canonical lineage submission events"
  type        = string
  default     = "supercargo-lineage-events"
}

variable "lineage_history_table_id" {
  description = "BigQuery table ID for append-only lineage submission event history"
  type        = string
  default     = "lineage_events_history"
}

variable "lineage_current_edges_view_id" {
  description = "BigQuery view ID for latest lineage submission edges analytical projection"
  type        = string
  default     = "lineage_current_edges"
}

variable "field_edges_topic" {
  description = "Base Pub/Sub topic name for column-level field edge CDC events"
  type        = string
  default     = "supercargo-field-edges"
}

variable "field_edges_table_id" {
  description = "BigQuery table ID for column-level field lineage edges"
  type        = string
  default     = "field_edges"
}

variable "field_closures_view_id" {
  description = "BigQuery view ID for recursive column-level field lineage closures"
  type        = string
  default     = "v_field_closures"
}

variable "lineage_backpush_enabled" {
  description = "Whether Hub mirrors non-GCP/custom lineage edges back to Dataplex Knowledge Catalog"
  type        = bool
  default     = false
}

variable "lineage_keepalive_ttl" {
  description = "Duration threshold after which active custom lineage links are refreshed by the keep-alive worker"
  type        = string
  default     = "600h"
}

variable "lineage_keepalive_check_interval" {
  description = "Interval at which the Hub lineage keep-alive worker checks for expiring custom links"
  type        = string
  default     = "6h"
}

variable "dataplex_streaming_enabled" {
  description = "Whether Hub prefers Dataplex SearchLineageStreaming over regional SearchLinks fallback"
  type        = bool
  default     = true
}

variable "context_set_sync_enabled" {
  description = "Whether Hub reconciles Dataplex Context Sets, entries, and reference EntryLinks"
  type        = bool
  default     = true
}

variable "context_set_iam_sync_enabled" {
  description = "Whether Hub reconciles Policy v3 conditional Content IAM bindings on Context Sets"
  type        = bool
  default     = true
}

variable "context_set_adopted_ids" {
  description = "Map of Data Product URN/slug to pre-existing Dataplex Context Set ID or resource name (wired to CONTEXT_SET_ADOPTED_IDS as JSON)"
  type        = map(string)
  default     = {}

  validation {
    condition = alltrue([
      for k, v in var.context_set_adopted_ids :
      trimspace(k) != "" &&
      trimspace(v) != "" &&
      (can(regex("^[a-z][a-z0-9-]{0,62}$", v)) || can(regex("^projects/[^/]+/locations/[^/]+/entryGroups/[a-z][a-z0-9-]{0,62}$", v))) &&
      !contains(["@bigquery", "@dataplex", "supercargo-semantic-links", "supercargo-systems"], reverse(split("/", v))[0]) &&
      !startswith(reverse(split("/", v))[0], "@") &&
      !startswith(reverse(split("/", v))[0], "urn-supercargo-hub-product-")
    ])
    error_message = "Each context_set_adopted_ids entry must have a non-empty key and a valid Context Set ID (^[a-z][a-z0-9-]{0,62}$ or projects/<p>/locations/<l>/entryGroups/<id>), and must not target @bigquery, @dataplex, supercargo-semantic-links, supercargo-systems, or urn-supercargo-hub-product-*."
  }
}

variable "context_set_iam_bindings" {
  description = "Declarative Dataplex Context Set EntryGroup IAM bindings keyed by Context Set EntryGroup ID"
  type = map(object({
    location = optional(string, "global")
    admins   = optional(list(string), [])
    viewers  = optional(list(string), [])
  }))
  default = {}

  validation {
    condition = alltrue([
      for k, _ in var.context_set_iam_bindings :
      can(regex("^[a-z][a-z0-9-]{0,62}$", k)) &&
      !contains(["@bigquery", "@dataplex", "supercargo-semantic-links", "supercargo-systems"], k) &&
      !startswith(k, "@") &&
      !startswith(k, "urn-supercargo-hub-product-")
    ])
    error_message = "Each key in context_set_iam_bindings must match ^[a-z][a-z0-9-]{0,62}$ and must not target reserved/legacy EntryGroup IDs (@bigquery, @dataplex, supercargo-semantic-links, supercargo-systems, urn-supercargo-hub-product-*)."
  }

  validation {
    condition = alltrue([
      for _, cfg in var.context_set_iam_bindings :
      trimspace(cfg.location) != "" &&
      alltrue([for m in cfg.admins : trimspace(m) != ""]) &&
      alltrue([for m in cfg.viewers : trimspace(m) != ""])
    ])
    error_message = "Each context_set_iam_bindings entry must specify a non-empty location and non-empty IAM member strings in admins/viewers."
  }
}

variable "openlineage_invoker_service_accounts" {
  description = "Optional list of service account emails (or serviceAccount: members) granted roles/run.invoker on Hub for OpenLineage push ingress"
  type        = list(string)
  default     = []
}

variable "enable_dataform_integration" {
  description = "Whether to provision the Dataform Cloud Logging sink and Pub/Sub push subscription"
  type        = bool
  default     = false
}

variable "dataform_events_topic" {
  description = "Base Pub/Sub topic name for Dataform workflow execution events"
  type        = string
  default     = "supercargo-dataform-events"
}

variable "dataform_sink_filter" {
  description = "Custom Cloud Logging sink filter expression for Dataform events (falls back to default dual-compatible filter if empty)"
  type        = string
  default     = ""
}

variable "enable_job_monitoring_integration" {
  description = "Whether to provision the Cloud Run Job logging sink, Pub/Sub topics, and Cloud Monitoring alert integration"
  type        = bool
  default     = false
}

variable "job_events_topic" {
  description = "Base Pub/Sub topic name for Cloud Run Job execution and Cloud Monitoring alert events"
  type        = string
  default     = "supercargo-job-events"
}

variable "job_sink_filter" {
  description = "Custom Cloud Logging sink filter expression for Cloud Run Job events (falls back to default job completion filter if empty)"
  type        = string
  default     = ""
}

variable "name_suffix" {
  description = "Optional deterministic suffix appended to resource names for environment/branch disambiguation. Defaults to empty."
  type        = string
  default     = ""
}

variable "shovel_oidc_audience" {
  description = "The expected audience for metadata shovel OIDC tokens. Falls back to oidc_audience or supercargo-metadata-shovel-<env>."
  type        = string
  default     = ""
}

variable "max_instances" {
  description = "The maximum number of instances for the Hub service"
  type        = number
  default     = 3
}

variable "shovel_max_instances" {
  description = "The maximum number of instances for the metadata shovel service"
  type        = number
  default     = 3
}

variable "console_enabled" {
  description = "Whether to deploy the Supercargo Console companion Cloud Run service"
  type        = bool
  default     = false
}

variable "console_image_tag" {
  description = "The image tag for the supercargo-console service (Git SHA). Optional for local infra updates."
  type        = string
  default     = ""
}

variable "console_max_instances" {
  description = "The maximum number of instances for the Console companion service"
  type        = number
  default     = 3
}

variable "console_allowed_invokers" {
  description = "List of IAM members authorized to invoke the Console companion service"
  type        = list(string)
  default     = []
}

variable "console_iap_enabled" {
  description = "Whether to enable Direct IAP for the Console companion service"
  type        = bool
  default     = false
}

variable "console_iap_audience" {
  description = "Expected IAP JWT audience for the Console companion service (defaults to /projects/<project_number>/locations/<region>/services/console[-<name_suffix>] when Direct IAP is enabled)"
  type        = string
  default     = ""
}

variable "console_iap_allowed_members" {
  description = "List of IAM members (e.g. domain:..., user:..., group:...) granted roles/iap.httpsResourceAccessor on the Console companion service when Direct IAP is enabled"
  type        = list(string)
  default     = []
  validation {
    condition = alltrue([
      for m in var.console_iap_allowed_members :
      startswith(m, "user:") || startswith(m, "domain:") || startswith(m, "group:") || startswith(m, "serviceAccount:")
    ])
    error_message = "Each member in console_iap_allowed_members must be a valid IAM principal string starting with 'user:', 'domain:', 'group:', or 'serviceAccount:'."
  }
}

variable "console_telemetry_identity_salt" {
  description = "Identity salt for console operational telemetry hashing (defaults to project/environment scoped salt when empty)"
  type        = string
  default     = ""
}

variable "github_app_enabled" {
  description = "Whether to deploy the Supercargo GitHub App companion Cloud Run service"
  type        = bool
  default     = false
}

variable "github_app_image_tag" {
  description = "The image tag for the supercargo-github-app service (Git SHA). Optional for local infra updates."
  type        = string
  default     = ""
}

variable "github_app_max_instances" {
  description = "The maximum number of instances for the GitHub App companion service"
  type        = number
  default     = 3
}

variable "github_app_id" {
  description = "The GitHub App ID configured for PR guardrail verification and coding-agent onboarding"
  type        = string
  default     = ""
}

variable "github_app_private_key_secret_id" {
  description = "Optional existing Secret Manager secret ID holding the GitHub App RS256 private key PEM. When empty, the module creates a managed secret placeholder."
  type        = string
  default     = ""
}

variable "github_app_webhook_secret_id" {
  description = "Optional existing Secret Manager secret ID holding the GitHub App webhook HMAC secret. When empty, the module creates a managed secret placeholder."
  type        = string
  default     = ""
}

variable "github_app_oidc_audience" {
  description = "Custom OIDC audience for the GitHub App companion service (falls back to var.oidc_audience or service URI)"
  type        = string
  default     = ""
}

variable "github_app_telemetry_topic" {
  description = "Pub/Sub topic ID for anonymized GitHub App Sentinel intervention telemetry"
  type        = string
  default     = "supercargo-platform-telemetry"
}

variable "github_app_telemetry_identity_salt" {
  description = "Identity salt for GitHub App telemetry pseudonymization (sensitive; must be provided explicitly in production with no deterministic fallback)"
  type        = string
  default     = ""
  sensitive   = true
}

variable "github_app_allowed_principals" {
  description = "List of additional authenticated principal emails or groups authorized to invoke /api/v1/github/onboard"
  type        = list(string)
  default     = []
}

# --- Cloud Monitoring Pack Variables ---

variable "enable_monitoring" {
  description = "Whether to provision the Cloud Monitoring pack for the Hub control plane"
  type        = bool
  default     = false
}

variable "alert_slack_channel" {
  description = "Slack notification channel name for alerts"
  type        = string
  default     = ""
}

variable "alert_email_address" {
  description = "Email address for alerts"
  type        = string
  default     = ""
}

variable "alert_pagerduty_service_key" {
  description = "PagerDuty service key for critical alerts"
  type        = string
  default     = ""
  sensitive   = true
}

variable "alert_notification_channels" {
  description = "List of existing notification channel IDs"
  type        = list(string)
  default     = []
}

variable "additional_sre_notification_channels" {
  description = "Additional notification channels for SRE operations"
  type        = list(string)
  default     = []
}

variable "sla_tier" {
  description = "SLA tier for the control plane (TIER_1, TIER_2, TIER_3)"
  type        = string
  default     = "TIER_1"
  validation {
    condition     = contains(["TIER_1", "TIER_2", "TIER_3"], var.sla_tier)
    error_message = "The sla_tier variable must be one of: TIER_1, TIER_2, TIER_3."
  }
}

# --- Firestore TTL Policy Variables ---

variable "enable_firestore_ttl" {
  description = "Whether to provision native Firestore TTL policies on operational history collections (audit_runs, health_transitions, alerts)"
  type        = bool
  default     = true
  nullable    = false
}

variable "audit_runs_ttl_days" {
  description = "Retention period in days for Firestore audit_runs documents (0 disables TTL policy; valid range 1..3650)"
  type        = number
  default     = 90
  nullable    = false

  validation {
    condition     = var.audit_runs_ttl_days == 0 || (var.audit_runs_ttl_days >= 1 && var.audit_runs_ttl_days <= 3650 && floor(var.audit_runs_ttl_days) == var.audit_runs_ttl_days)
    error_message = "audit_runs_ttl_days must be 0 (disabled) or a whole number between 1 and 3650 days."
  }
}

variable "health_transitions_ttl_days" {
  description = "Retention period in days for Firestore health_transitions documents (0 disables TTL policy; valid range 1..3650)"
  type        = number
  default     = 90
  nullable    = false

  validation {
    condition     = var.health_transitions_ttl_days == 0 || (var.health_transitions_ttl_days >= 1 && var.health_transitions_ttl_days <= 3650 && floor(var.health_transitions_ttl_days) == var.health_transitions_ttl_days)
    error_message = "health_transitions_ttl_days must be 0 (disabled) or a whole number between 1 and 3650 days."
  }
}

variable "alerts_ttl_days" {
  description = "Retention period in days for Firestore alerts documents (0 disables TTL policy; valid range 1..3650)"
  type        = number
  default     = 90
  nullable    = false

  validation {
    condition     = var.alerts_ttl_days == 0 || (var.alerts_ttl_days >= 1 && var.alerts_ttl_days <= 3650 && floor(var.alerts_ttl_days) == var.alerts_ttl_days)
    error_message = "alerts_ttl_days must be 0 (disabled) or a whole number between 1 and 3650 days."
  }
}


