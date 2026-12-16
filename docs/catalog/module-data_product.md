---
type: "Supercargo Terraform Module"
title: "data_product Module"
description: "Terraform module for deploying and configuring data_product."
visibility: "customer"
tags: [terraform, module, okf]
---

# data_product Module

Terraform module for deploying and configuring `data_product`.

## Architecture & Data Flow

```mermaid
flowchart TD
    subgraph Ingestion["Data Product Ingestion"]
        Producer["Producer Service"] -->|Publish Events| RawTopic["Raw Topic (Pub/Sub)"]
        RawTopic -->|Push Subscription| Gateway["Gateway (Cloud Run)"]
        Gateway -->|Quarantine| DLQ["Dead Letter Queue (Pub/Sub)"]
        Gateway -->|Clean Events| CleanTopic["Clean Topic (Pub/Sub)"]
        CleanTopic -->|Storage Sink| BigQuery[("BigQuery Tables")]
    end
    subgraph Governance["Platform Governance"]
        Gateway -.->|Contract & Policy Check| Hub["Hub Service"]
        Gateway -.->|PII Pseudonymization| Vault["Vault Service"]
    end
```

## Golden Path Usage

```terraform
module "data_product" {
  source = "github.com/supercargo-dev/terraform-provider-supercargo//modules/data_product"
  hub_address              = var.hub_address
  image                    = var.image
  kms_address              = var.kms_address
  manifest_file            = var.manifest_file
  master_key_uri           = var.master_key_uri
  project_id               = var.project_id
  region                   = var.region
}
```

## Configuration Variables

| Variable | Type | Default | Sensitive | Description |
| :--- | :--- | :--- | :--- | :--- |
| `additional_sre_notification_channels` | `list(string)` | `[]` | no | Additional Cloud Monitoring notification channel IDs for SRE / platform monitoring (e.g., webhook, central ops) |
| `alert_email_address` | `string` | `""` | no | Email address for alerts |
| `alert_notification_channels` | `list(string)` | `[]` | no | List of existing Cloud Monitoring notification channel IDs to attach to alerts |
| `alert_pagerduty_service_key` | `string` | (sensitive) | yes | PagerDuty integration/service key for alert routing |
| `alert_slack_channel` | `string` | `""` | no | Slack channel for alerts (e.g. #team-alerts) |
| `auth_enforce` | `bool` | `true` | no | Whether to enforce OIDC authentication (Shadow Mode if false) |
| `authorized_consumers` | `list(string)` | `[]` | no | List of IAM principals (users, groups, service accounts) granted roles/bigquery.dataViewer strictly on the public dataset. |
| `authorized_invoker_service_accounts` | `list(string)` | `[]` | no | List of service account emails authorized to invoke the gateway service |
| `authorized_invokers` | `list(string)` | `[]` | no | List of IAM members authorized to invoke the gateway |
| `bento_deletion_protection` | `bool` | `false` | no | Whether to enable Cloud Run deletion protection on Bento ingress services. |
| `bento_hmac_reject_burst_threshold` | `number` | `50` | no | Threshold of HTTP 401 HMAC rejections per 60s alignment period triggering Bento webhook burst alerts. |
| `bento_image` | `string` | `"ghcr.io/supercargo-dev/supercargo-bento:latest"` | no | Container image URI for Bento ingress Cloud Run services. |
| `bento_vpc_connector_id` | `string` | `""` | no | Default Serverless VPC Access connector resource ID forwarded to Bento ingress ports when manifest bento_config.vpc_connector_id is omitted or empty. |
| `bento_vpc_egress` | `string` | `"PRIVATE_RANGES_ONLY"` | no | Default Cloud Run VPC egress mode forwarded to Bento ingress ports when manifest bento_config.vpc_egress is omitted or empty (PRIVATE_RANGES_ONLY or ALL_TRAFFIC). |
| `bigquery_dataset_id` | `string` | `""` | no | The BigQuery dataset ID where the table should be created |
| `bigquery_deletion_protection` | `bool` | `true` | no | Whether to enable deletion protection on BigQuery tables |
| `conditional_consumer_grants` | `map(object({ members = list(string) expiration = string role = optional(string, "roles/bigquery.dataViewer") }))` | `{}` | no | Map of time-bounded conditional IAM grants applied to compiled public BigQuery output views with request.time < timestamp(expiration). |
| `container_cpu` | `string` | `"1"` | no | The CPU limit for the container. |
| `container_memory` | `string` | `"512Mi"` | no | The memory limit for the container. |
| `contracts` | `map(object({ version = string schema_json = string commit_sha = string content_hash = string }))` | `{}` | no | Map of contracts to register and provision |
| `cost_center` | `string` | `""` | no | Optional RFC-1035 organizational cost center override for canonical sc_cost_center FinOps attribution. |
| `custom_audiences` | `list(string)` | `[]` | no | - |
| `dlq_alert_threshold` | `number` | `0` | no | Threshold count of undelivered messages in DLQ to trigger alert |
| `dlq_runbook_url` | `string` | `"https://docs.supercargo.dev/operations/runbooks/dlq-remediation"` | no | Runbook URL for DLQ incident remediation |
| `dlq_unacked_message_age_seconds` | `number` | `300` | no | Threshold age (in seconds) of oldest unacknowledged message in DLQ to trigger alert |
| `dlt_cpu` | `string` | `"1"` | no | The CPU allocation for DLT Cloud Run jobs |
| `dlt_deletion_protection` | `bool` | `false` | no | Whether to protect DLT Cloud Run v2 Jobs from accidental deletion |
| `dlt_gsheet_state_bucket_prefix` | `string` | `""` | no | Optional prefix prepended to the deterministic GCS state bucket name provisioned for Google Sheets DLT input ports. |
| `dlt_job_invoker_members` | `list(string)` | `[]` | no | List of IAM members (e.g., Apps Script or workflow service accounts) granted least-privilege roles/run.invoker on Google Sheets DLT Cloud Run v2 Jobs. Never grants roles/run.developer or runWithOverrides. |
| `dlt_max_retries` | `number` | `3` | no | The maximum number of retry attempts for failed DLT Cloud Run jobs |
| `dlt_memory` | `string` | `"1Gi"` | no | The memory limit for DLT Cloud Run jobs |
| `dlt_runner_image` | `string` | `"ghcr.io/supercargo-dev/supercargo-dlt-runner:latest"` | no | The container image for DLT pipeline runners |
| `dlt_runner_service_account_id` | `string` | `""` | no | Optional custom service account ID for DLT runner Cloud Run jobs. If unset, derived deterministically. |
| `dlt_scheduler_attempt_deadline` | `string` | `"320s"` | no | The attempt deadline for Cloud Scheduler jobs triggering DLT Cloud Run jobs |
| `dlt_scheduler_service_account_id` | `string` | `""` | no | Optional custom service account ID for DLT Cloud Scheduler jobs. If unset, derived deterministically. |
| `dlt_time_zone` | `string` | `"UTC"` | no | Time zone for Cloud Scheduler cron jobs (e.g. UTC, America/New_York) |
| `dlt_timeout` | `string` | `"3600s"` | no | The maximum execution timeout for DLT Cloud Run jobs |
| `domain` | `string` | `""` | no | Optional RFC-1035 business domain override for canonical sc_domain FinOps attribution. |
| `enable_dlq_alerts` | `bool` | `true` | no | Whether to enable Cloud Monitoring alert policies for DLQ |
| `enable_infrastructure_alerts` | `bool` | `true` | no | Whether to provision Cloud Monitoring alert policies for Cloud Run, Pub/Sub, DLT jobs, and BigQuery sinks |
| `enable_monitoring_dashboard` | `bool` | `true` | no | Whether to provision the turnkey Cloud Monitoring Dashboard for this data product |
| `enable_pam_entitlements` | `bool` | `true` | no | Whether to provision GCP Privileged Access Manager (PAM) JIT entitlements for sensitive, reidentified, or role-restricted output ports. |
| `enable_reidentified_kms_pam` | `bool` | `false` | no | Whether to include roles/cloudkms.cryptoKeyDecrypter on var.master_key_uri inside PAM JIT entitlements for reidentified ports (opt-in for direct-decrypt BigQuery/CMEK deployments). |
| `environment` | `string` | `"dev"` | no | Deployment environment label (e.g. dev, staging, prod) forwarded to Bento ingress monitoring. |
| `force_deploy_trigger` | `string` | `"static"` | no | A value that, when changed, triggers a new Cloud Run revision (e.g. git SHA or image digest). Use 'latest' or a fixed value for idempotency. |
| `gateway_audience` | `string` | `""` | no | - |
| `hub_address` | `string` | *required* | no | The address of the Hub service |
| `hub_oidc_audience` | `string` | `""` | no | The OIDC audience for the Hub service (Internal OIDC) |
| `iceberg_archived_retention_days` | `number` | `30` | no | Retention period in days before archived non-current GCS object versions in managed Iceberg buckets are permanently deleted. |
| `image` | `string` | *required* | no | The container image for The Guardian service |
| `internal_bigquery_dataset_id` | `string` | `""` | no | The BigQuery dataset ID for private internal landing tables. Defaults to '<public_dataset_id>_internal'. |
| `kms_address` | `string` | *required* | no | The address of the KMS (Vault) service |
| `labels` | `map(string)` | `{}` | no | Map of RFC-1035 compliant GCP resource labels (max 64 entries) merged beneath canonical sc_* FinOps attribution labels. |
| `lock_dir` | `string` | `""` | no | Optional explicit path to the compiled .supercargo/lock directory. If omitted, auto-discovered. |
| `log_level` | `string` | `"info"` | no | Log level for the service |
| `manage_iceberg_buckets` | `bool` | `true` | no | Whether Supercargo should provision and manage GCS buckets referenced by BigLake Managed Iceberg ports. |
| `manage_iceberg_connections` | `bool` | `true` | no | Whether Supercargo should provision BigLake Cloud Resource connections and bind bucket-scoped storage IAM. |
| `manifest_file` | `string` | *required* | no | Path to the Data Product manifest YAML/JSON file |
| `master_key_uri` | `string` | *required* | no | The URI of the Master Key in GCP KMS |
| `max_instances` | `number` | `3` | no | The maximum number of instances for the Gateway service |
| `name_suffix` | `string` | `""` | no | Optional deterministic suffix appended to resource names for environment/branch disambiguation. Defaults to empty. |
| `pam_approvers` | `list(string)` | `[]` | no | List of IAM principals (user:, group:, serviceAccount:, domain:) authorized to approve PAM JIT access requests. |
| `pam_eligible_consumers` | `list(string)` | `[]` | no | List of IAM principals (user:, group:, serviceAccount:, domain:) eligible to request PAM JIT access to sensitive data product output ports. |
| `pam_location` | `string` | `"global"` | no | GCP PAM location ('global' or a regional identifier such as 'us-central1'). |
| `pam_max_request_duration` | `string` | `"3600s"` | no | Maximum GCP PAM grant duration in seconds (bounded between 900s and 3600s). |
| `project_id` | `string` | *required* | no | The GCP project ID |
| `pubsub_expiration_policy_ttl` | `string` | `"1209600s"` | no | The TTL for idle subscriptions to auto-delete. |
| `pubsub_max_delivery_attempts` | `number` | `5` | no | The maximum number of delivery attempts for a message. |
| `pubsub_maximum_backoff` | `string` | `"600s"` | no | The maximum backoff duration for retries. |
| `pubsub_message_retention_duration` | `string` | `"600s"` | no | The duration to retain messages in subscriptions. |
| `pubsub_minimum_backoff` | `string` | `"30s"` | no | The minimum backoff duration for retries. |
| `region` | `string` | *required* | no | The GCP region |
| `runner_service_accounts` | `list(string)` | `[]` | no | List of runner service account emails (e.g. dbt, ingestion jobs) granted roles/bigquery.dataEditor strictly on the internal dataset. |
| `service_account_id` | `string` | `""` | no | Optional custom service account ID for the Gateway. If unset, defaults to 'gateway-<product_id>' with optional name_suffix. |
| `sla_tier` | `string` | `"TIER_2"` | no | The SLA tier of the data product (TIER_1, TIER_2, or TIER_3). Calibrates alert thresholds and paging severity. |
| `unacked_message_age_threshold_seconds` | `number` | `null` | no | Optional override for Pub/Sub unacknowledged message age alert threshold. If unset, derived from sla_tier. |
| `vault_oidc_audience` | `string` | `""` | no | The OIDC audience for the Vault service (Internal OIDC) |

## Module Outputs

| Output | Sensitive | Description |
| :--- | :--- | :--- |
| `authorized_view_table_ids` | no | Map of output view names to their BigQuery table IDs |
| `bento_dlq_topics` | no | Map of Bento input port names to their Dead Letter Queue Pub/Sub topic IDs |
| `bento_service_urls` | no | Map of Bento input port names to their Cloud Run v2 service HTTPS URLs |
| `bigquery_table_ids` | no | A map of contract names to BigQuery table IDs |
| `clean_topic_id` | no | The ID of the Clean topic |
| `contracts` | no | Map of auto-discovered or explicitly provided contracts |
| `dashboard_id` | no | The resource ID of the Data Product Cloud Monitoring dashboard |
| `dashboard_url` | no | The direct GCP Console URL for the Data Product Cloud Monitoring dashboard in view mode |
| `dlq_alert_policy_age_id` | no | The ID of the Cloud Monitoring alert policy for DLQ oldest unacked message age |
| `dlq_alert_policy_undelivered_id` | no | The ID of the Cloud Monitoring alert policy for DLQ undelivered messages |
| `dlq_subscription_id` | no | The ID of the Dead Letter Queue Subscription |
| `dlq_topic_id` | no | The ID of the Dead Letter Queue topic |
| `dlt_backfill_commands` | no | Ready-to-run gcloud commands for ad-hoc DLT historical backfills |
| `dlt_cloud_run_job_names` | no | Map of DLT input port names to their Cloud Run v2 Job names |
| `dlt_cloud_scheduler_job_ids` | no | Map of DLT input port names to their Cloud Scheduler job IDs |
| `dlt_gsheet_state_bucket_name` | no | The name of the GCS state bucket provisioned for Google Sheets DLT input ports (null if no Google Sheets ports declared) |
| `dlt_runner_service_account_email` | no | The email of the DLT Runner Service Account (null if no DLT ports declared) |
| `dlt_scheduler_service_account_email` | no | The email of the DLT Cloud Scheduler Service Account (null if no DLT ports declared) |
| `gateway_service_name` | no | The name of the Gateway Cloud Run service |
| `gateway_url` | no | The URL of the deployed Cloud Run Gateway |
| `iceberg_bucket_names` | no | Map of Iceberg GCS bucket keys to provisioned bucket names |
| `iceberg_connection_ids` | no | Map of BigLake Iceberg connection keys to provisioned connection resource names |
| `iceberg_connection_service_accounts` | no | Map of BigLake Iceberg connection keys to their provisioned Cloud Resource service account emails |
| `iceberg_table_ids` | no | Map of Iceberg BigLake input and direct output port keys to their BigQuery table IDs |
| `input_subscription_ids` | no | Map of input port names to their Pub/Sub push subscription IDs |
| `internal_dataset_id` | no | The dataset ID of the private internal BigQuery dataset |
| `landing_table_ids` | no | Map of boundary input landing port names to their BigQuery table IDs |
| `managed_input_topics` | no | Map of managed input port names to their created Pub/Sub topic IDs |
| `pam_console_urls` | no | Map of output port slugs to GCP Console PAM entitlement deep-links |
| `pam_entitlement_ids` | no | Map of output port slugs to provisioned GCP PAM entitlement IDs |
| `pam_gcloud_commands` | no | Map of output port slugs to ready-to-run gcloud beta pam grants create commands |
| `product_urn` | no | The URN of the registered Data Product |
| `public_dataset_id` | no | The dataset ID of the public BigQuery dataset |
| `push_invoker_service_account_email` | no | The email of the Pub/Sub Push Invoker Service Account |
| `raw_subscription_id` | no | The ID of the Raw Pub/Sub Push Subscription |
| `raw_topic_id` | no | The ID of the Raw topic |
| `service_account_email` | no | The service account email of the Gateway |
| `service_account_id` | no | The account ID of the Gateway Service Account |

## Implementation
- Source Code: `modules/data_product`
