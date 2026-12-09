variable "project_id" {
  description = "The GCP project ID where the Bento ingress service and supporting resources are deployed."
  type        = string
}

variable "region" {
  description = "The GCP region for the Cloud Run v2 Bento ingress service."
  type        = string
}

variable "product_slug" {
  description = "The GCP-label-safe Data Product slug."
  type        = string
}

variable "port_name" {
  description = "The input port name within the Data Product."
  type        = string
}

variable "environment" {
  description = "Deployment environment label (e.g. dev, staging, prod)."
  type        = string
  default     = "dev"
}

variable "name_suffix" {
  description = "Optional deterministic suffix appended to resource names for environment or branch disambiguation."
  type        = string
  default     = ""
}

variable "source_uri" {
  description = "Declarative Bento input URI (bento://webhook[/<provider>], bento://browser, bento://kafka, bento://sftp, bento://gcs, or bento://pubsub)."
  type        = string
  default     = "bento://webhook"

  validation {
    condition     = startswith(var.source_uri, "bento://")
    error_message = "source_uri must begin with bento:// (e.g. bento://webhook/stripe, bento://browser, bento://kafka, bento://sftp, bento://gcs, or bento://pubsub)."
  }
}

variable "image" {
  description = "Container image URI for the Supercargo Bento runtime."
  type        = string
  default     = "ghcr.io/supercargo-dev/supercargo-bento:latest"
}

variable "bento_config_yaml" {
  description = "Compiled Bento pipeline YAML mounted at /etc/bento/config.yaml via Secret Manager."
  type        = string
  default     = ""
}

variable "credentials_secret" {
  description = "Optional GCP Secret Manager resource name (<secret> or projects/<project>/secrets/<secret>[/versions/<ver>]) bound per transport (BENTO_WEBHOOK_SECRET, BENTO_KAFKA_PASSWORD, BENTO_KAFKA_TOKEN, BENTO_SFTP_PASSWORD, or mounted at /etc/bento-sftp/sftp_key)."
  type        = string
  default     = ""
}

variable "service_account_id" {
  description = "Optional custom service account ID (6-30 lowercase chars). If empty, deterministically derived with 30-char MD5 truncation."
  type        = string
  default     = ""

  validation {
    condition     = var.service_account_id == "" || (length(var.service_account_id) >= 6 && length(var.service_account_id) <= 30 && can(regex("^[a-z]([-a-z0-9]*[a-z0-9])$", var.service_account_id)))
    error_message = "service_account_id must be 6-30 characters and match ^[a-z]([-a-z0-9]*[a-z0-9])$."
  }
}

variable "max_instances" {
  description = "Maximum number of Cloud Run instances for both service-level and template-level scaling."
  type        = number
  default     = 3
}

variable "container_cpu" {
  description = "CPU limit for the Bento container."
  type        = string
  default     = "1"
}

variable "container_memory" {
  description = "Memory limit for the Bento container."
  type        = string
  default     = "512Mi"
}

variable "deletion_protection" {
  description = "Whether to enable Cloud Run deletion protection on the Bento service."
  type        = bool
  default     = false
}

variable "ingress_traffic" {
  description = "Optional Cloud Run ingress override. Defaults to INGRESS_TRAFFIC_ALL for bento://webhook* and bento://browser, and INGRESS_TRAFFIC_INTERNAL_ONLY for bento://kafka, bento://sftp, bento://gcs, and bento://pubsub."
  type        = string
  default     = ""
}

variable "allow_unauthenticated_webhook" {
  description = "Whether to allow unauthenticated HTTP POSTs (roles/run.invoker for allUsers) on bento://webhook* services protected by raw-bytes HMAC verification when authorized_invokers is empty."
  type        = bool
  default     = true
}

variable "authorized_invokers" {
  description = "Explicit IAM members granted roles/run.invoker on the Bento Cloud Run service."
  type        = list(string)
  default     = []
}

variable "hub_endpoint" {
  description = "Hub gRPC/HTTP endpoint injected as HUB_ENDPOINT."
  type        = string
  default     = ""
}

variable "vault_endpoint" {
  description = "Vault gRPC/HTTP endpoint injected as VAULT_ENDPOINT."
  type        = string
  default     = ""
}

variable "dlq_report_endpoint" {
  description = "Hub DLQ report endpoint injected as DLQ_REPORT_ENDPOINT."
  type        = string
  default     = ""
}

variable "vendor_drift_endpoint" {
  description = "Hub value-free vendor schema drift telemetry endpoint injected as VENDOR_DRIFT_ENDPOINT."
  type        = string
  default     = ""
}

variable "kafka_brokers" {
  description = "Comma-separated Kafka bootstrap brokers injected as KAFKA_BROKERS."
  type        = string
  default     = ""
}

variable "kafka_topic" {
  description = "Kafka topic name injected as KAFKA_TOPIC."
  type        = string
  default     = ""
}

variable "kafka_consumer_group" {
  description = "Kafka consumer group injected as KAFKA_CONSUMER_GROUP."
  type        = string
  default     = ""
}

variable "kafka_tls_enabled" {
  description = "Whether TLS is enabled for bento://kafka connections (injected as KAFKA_TLS_ENABLED)."
  type        = bool
  default     = true
  nullable    = false
}

variable "kafka_sasl_mechanism" {
  description = "Kafka SASL mechanism (\"\", \"none\", \"PLAIN\", \"SCRAM-SHA-256\", \"SCRAM-SHA-512\", or \"OAUTHBEARER\")."
  type        = string
  default     = ""
  nullable    = false

  validation {
    condition     = contains(["", "none", "PLAIN", "SCRAM-SHA-256", "SCRAM-SHA-512", "OAUTHBEARER"], var.kafka_sasl_mechanism)
    error_message = "kafka_sasl_mechanism must be empty or one of: none, PLAIN, SCRAM-SHA-256, SCRAM-SHA-512, OAUTHBEARER."
  }
}

variable "kafka_sasl_username" {
  description = "Kafka SASL username injected as BENTO_KAFKA_USERNAME when kafka_sasl_mechanism is PLAIN, SCRAM-SHA-256, or SCRAM-SHA-512."
  type        = string
  default     = ""
  nullable    = false
}

variable "sftp_address" {
  description = "SFTP server host:port endpoint injected as BENTO_SFTP_ADDRESS for bento://sftp ports."
  type        = string
  default     = ""
  nullable    = false

  validation {
    condition     = var.sftp_address == "" || can(regex("^(\\[[0-9a-fA-F:]+\\]|[a-zA-Z0-9.-]+):[0-9]{1,5}$", var.sftp_address))
    error_message = "sftp_address must be empty or a valid host:port endpoint (e.g. sftp.example.com:22)."
  }
}

variable "sftp_username" {
  description = "SFTP login username injected as BENTO_SFTP_USERNAME for bento://sftp ports."
  type        = string
  default     = ""
  nullable    = false
}

variable "sftp_auth_mode" {
  description = "SFTP authentication mode (\"\", \"ssh_key\", or \"password\")."
  type        = string
  default     = ""
  nullable    = false

  validation {
    condition     = contains(["", "ssh_key", "password"], var.sftp_auth_mode)
    error_message = "sftp_auth_mode must be empty or one of: ssh_key, password."
  }
}

variable "sftp_watch_interval" {
  description = "Polling interval for bento://sftp directory watching (positive Go duration, e.g. 30s, 5m)."
  type        = string
  default     = "30s"
  nullable    = false

  validation {
    condition     = can(regex("^([0-9]+(\\.[0-9]+)?(ns|us|µs|ms|s|m|h))+$", var.sftp_watch_interval)) && !can(regex("^(0+(\\.0+)?(ns|us|µs|ms|s|m|h))+$", var.sftp_watch_interval))
    error_message = "sftp_watch_interval must be a positive Go duration string (e.g. 30s, 5m)."
  }
}

variable "gcs_bucket" {
  description = "GCS bucket name (or gs://bucket URI) for bento://gcs ports."
  type        = string
  default     = ""
  nullable    = false

  validation {
    condition     = var.gcs_bucket == "" || can(regex("^(gs://)?[a-z0-9][a-z0-9._-]{1,220}[a-z0-9]/?$", var.gcs_bucket))
    error_message = "gcs_bucket must be empty or a valid GCS bucket name (or gs://bucket URI)."
  }
}

variable "gcs_prefix" {
  description = "Optional GCS object prefix injected as GCS_PREFIX for bento://gcs ports."
  type        = string
  default     = ""
  nullable    = false
}

variable "delete_on_finish" {
  description = "Whether Bento deletes processed GCS objects after publishing (controls GCS_DELETE_ON_FINISH and roles/storage.objectAdmin vs objectViewer)."
  type        = bool
  default     = false
  nullable    = false
}

variable "vpc_connector_id" {
  description = "Optional Serverless VPC Access connector resource ID for private Kafka/SFTP egress."
  type        = string
  default     = ""
  nullable    = false

  validation {
    condition     = var.vpc_connector_id == "" || !can(regex("\\s", var.vpc_connector_id))
    error_message = "vpc_connector_id must not contain whitespace."
  }
}

variable "vpc_egress" {
  description = "Cloud Run VPC egress mode when vpc_connector_id is set (PRIVATE_RANGES_ONLY or ALL_TRAFFIC)."
  type        = string
  default     = "PRIVATE_RANGES_ONLY"
  nullable    = false

  validation {
    condition     = contains(["PRIVATE_RANGES_ONLY", "ALL_TRAFFIC"], var.vpc_egress)
    error_message = "vpc_egress must be one of: PRIVATE_RANGES_ONLY, ALL_TRAFFIC."
  }
}

variable "pubsub_subscription" {
  description = "Pub/Sub subscription name or full ID injected as PUBSUB_SUBSCRIPTION for bento://pubsub ports."
  type        = string
  default     = ""
}

variable "clean_topic_name" {
  description = "Optional existing Pub/Sub clean topic name/ID. When empty, a port-scoped clean topic is provisioned."
  type        = string
  default     = ""
}

variable "dlq_topic_name" {
  description = "Optional existing Pub/Sub DLQ topic name/ID. When empty, a port-scoped DLQ topic is provisioned."
  type        = string
  default     = ""
}

variable "enable_monitoring" {
  description = "Whether to provision Cloud Monitoring alert policies for this Bento ingress port."
  type        = bool
  default     = true
}

variable "enable_infrastructure_alerts" {
  description = "Whether to enable Cloud Run 5xx, DLQ spike, and HMAC 401 reject burst alert policies."
  type        = bool
  default     = true
}

variable "alert_notification_channels" {
  description = "List of Cloud Monitoring notification channel IDs attached to Bento alert policies."
  type        = list(string)
  default     = []
}

variable "dlq_spike_threshold" {
  description = "Threshold of DLQ publish operations per 60s alignment period that triggers a DLQ spike alert."
  type        = number
  default     = 0
}

variable "hmac_reject_burst_threshold" {
  description = "Threshold of HTTP 401 HMAC rejection responses per 60s alignment period that triggers an alert."
  type        = number
  default     = 50
}

variable "sla_tier" {
  description = "SLA tier (TIER_1, TIER_2, TIER_3) aligned with Data Product monitoring."
  type        = string
  default     = "TIER_2"

  validation {
    condition     = contains(["TIER_1", "TIER_2", "TIER_3"], var.sla_tier)
    error_message = "sla_tier must be one of: TIER_1, TIER_2, TIER_3."
  }
}

variable "labels" {
  description = "Map of RFC-1035 compliant GCP resource labels (max 64 entries) applied across Bento Cloud Run, Pub/Sub, and Secret Manager resources."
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
