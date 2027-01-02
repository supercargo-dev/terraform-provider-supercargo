---
type: "Supercargo Terraform Module"
title: "hub Module"
description: "Terraform module for deploying and configuring hub."
visibility: "customer"
tags: [terraform, module, okf]
---

# hub Module

Terraform module for deploying and configuring `hub`.

## Architecture & Data Flow

```mermaid
flowchart TD
    CLI["Supercargo CLI (sc)"] -->|Register Manifest & Contract| Hub["Hub Service (Cloud Run)"]
    MCP["Supercargo MCP"] -->|Connect-RPC| Hub
    MCP -.->|Opt-in JobUser / Dataset Viewer| BigQuery[("BigQuery Audit Sink")]
    Hub -->|Store Entities| Firestore[("Cloud Firestore")]
    Hub -->|Audit Events| BigQuery
```

## Golden Path Usage

```terraform
module "hub" {
  source = "github.com/supercargo-dev/terraform-provider-supercargo//modules/hub"
  control_plane_topic      = var.control_plane_topic
  environment              = var.environment
  firestore_project_id     = var.firestore_project_id
  image_project_id         = var.image_project_id
  project_id               = var.project_id
  project_number           = var.project_number
  region                   = var.region
}
```

## Configuration Variables

| Variable | Type | Default | Sensitive | Description |
| :--- | :--- | :--- | :--- | :--- |
| `additional_sre_notification_channels` | `list(string)` | `[]` | no | Additional notification channels for SRE operations |
| `alert_email_address` | `string` | `""` | no | Email address for alerts |
| `alert_notification_channels` | `list(string)` | `[]` | no | List of existing notification channel IDs |
| `alert_pagerduty_service_key` | `string` | (sensitive) | yes | PagerDuty service key for critical alerts |
| `alert_slack_channel` | `string` | `""` | no | Slack notification channel name for alerts |
| `alerts_ttl_days` | `number` | `90` | no | Retention period in days for Firestore alerts documents (0 disables TTL policy; valid range 1..3650) |
| `audit_dataset_id` | `string` | `"supercargo_audit"` | no | The BigQuery dataset ID for storing raw and materialized audit outbox events |
| `audit_runs_ttl_days` | `number` | `90` | no | Retention period in days for Firestore audit_runs documents (0 disables TTL policy; valid range 1..3650) |
| `audit_table_id` | `string` | `"outbox_events"` | no | The BigQuery table ID for raw outbox events |
| `audit_view_id` | `string` | `"outbox_events_view"` | no | The BigQuery view ID for canonical outbox events |
| `auth_enforce` | `bool` | `true` | no | Whether to enforce OIDC authentication (Shadow Mode if false) |
| `authorized_invokers` | `list(string)` | `[]` | no | List of IAM members authorized to invoke the hub directly |
| `authorized_reporter_sas` | `list(string)` | `[]` | no | List of service account emails authorized to report anomalies or lineage directly to Hub (wired to HUB_AUTHORIZED_REPORTER_SA) |
| `bigquery_deletion_protection` | `bool` | `true` | no | Whether to enable deletion protection on BigQuery datasets and tables |
| `bigquery_location` | `string` | `""` | no | The BigQuery dataset location (defaults to region if empty) |
| `catalog_dataset_id` | `string` | `"supercargo_catalog"` | no | BigQuery dataset ID for asset catalog and health history |
| `context_set_adopted_ids` | `map(string)` | `{}` | no | Map of Data Product URN/slug to pre-existing Dataplex Context Set ID or resource name (wired to CONTEXT_SET_ADOPTED_IDS as JSON) |
| `context_set_iam_bindings` | `map(object({ location = optional(string, "global") admins = optional(list(string), []) viewers = optional(list(string), []) }))` | `{}` | no | Declarative Dataplex Context Set EntryGroup IAM bindings keyed by Context Set EntryGroup ID |
| `context_set_iam_sync_enabled` | `bool` | `true` | no | Whether Hub reconciles Policy v3 conditional Content IAM bindings on Context Sets |
| `context_set_sync_enabled` | `bool` | `true` | no | Whether Hub reconciles Dataplex Context Sets, entries, and reference EntryLinks |
| `control_plane_topic` | `string` | *required* | no | The Pub/Sub topic ID for the control plane ingestion |
| `create_gateway_invoker` | `bool` | `false` | no | Whether to create the IAM binding for the Gateway service account |
| `current_health_view_id` | `string` | `"asset_current_health"` | no | BigQuery view ID for latest asset health analytical projection |
| `custom_audiences` | `list(string)` | `[]` | no | List of custom audiences to accept for OIDC |
| `dataform_events_topic` | `string` | `"supercargo-dataform-events"` | no | Base Pub/Sub topic name for Dataform workflow execution events |
| `dataform_sink_filter` | `string` | `""` | no | Custom Cloud Logging sink filter expression for Dataform events (falls back to default dual-compatible filter if empty) |
| `dataplex_streaming_enabled` | `bool` | `true` | no | Whether Hub prefers Dataplex SearchLineageStreaming over regional SearchLinks fallback |
| `enable_audit_sink` | `bool` | `true` | no | Whether to provision the BigQuery audit sink and Pub/Sub subscription for outbox events |
| `enable_dataform_integration` | `bool` | `false` | no | Whether to provision the Dataform Cloud Logging sink and Pub/Sub push subscription |
| `enable_firestore_ttl` | `bool` | `true` | no | Whether to provision native Firestore TTL policies on operational history collections (audit_runs, health_transitions, alerts) |
| `enable_health_mesh` | `bool` | `true` | no | Whether to provision the Pub/Sub health events mesh, BigQuery catalog dataset, and streaming subscription |
| `enable_job_monitoring_integration` | `bool` | `false` | no | Whether to provision the Cloud Run Job logging sink, Pub/Sub topics, and Cloud Monitoring alert integration |
| `enable_lineage_history` | `bool` | `true` | no | Whether to provision the Pub/Sub lineage events topic, BigQuery lineage_events_history table, and streaming subscription |
| `enable_monitoring` | `bool` | `false` | no | Whether to provision the Cloud Monitoring pack for the Hub control plane |
| `environment` | `string` | *required* | no | The environment name (dev, staging, prod) |
| `field_closures_view_id` | `string` | `"v_field_closures"` | no | BigQuery view ID for recursive column-level field lineage closures |
| `field_edges_table_id` | `string` | `"field_edges"` | no | BigQuery table ID for column-level field lineage edges |
| `field_edges_topic` | `string` | `"supercargo-field-edges"` | no | Base Pub/Sub topic name for column-level field edge CDC events |
| `firestore_project_id` | `string` | *required* | no | Project ID where Firestore resides |
| `force_deploy_trigger` | `string` | `"static"` | no | A value that, when changed, triggers a new Cloud Run revision (e.g. git SHA or image digest). Use 'latest' or a fixed value for idempotency. |
| `gateway_service_account_email` | `string` | `null` | no | The service account email of the Ingestion Gateway |
| `github_app_allowed_principals` | `list(string)` | `[]` | no | List of additional authenticated principal emails or groups authorized to invoke /api/v1/github/onboard |
| `github_app_enabled` | `bool` | `false` | no | Whether to deploy the Supercargo GitHub App companion Cloud Run service |
| `github_app_id` | `string` | `""` | no | The GitHub App ID configured for PR guardrail verification and coding-agent onboarding |
| `github_app_image_tag` | `string` | `""` | no | The image tag for the supercargo-github-app service (Git SHA). Optional for local infra updates. |
| `github_app_max_instances` | `number` | `3` | no | The maximum number of instances for the GitHub App companion service |
| `github_app_oidc_audience` | `string` | `""` | no | Custom OIDC audience for the GitHub App companion service (falls back to var.oidc_audience or service URI) |
| `github_app_private_key_secret_id` | `string` | `""` | no | Optional existing Secret Manager secret ID holding the GitHub App RS256 private key PEM. When empty, the module creates a managed secret placeholder. |
| `github_app_telemetry_identity_salt` | `string` | (sensitive) | yes | Identity salt for GitHub App telemetry pseudonymization (sensitive; must be provided explicitly in production with no deterministic fallback) |
| `github_app_telemetry_topic` | `string` | `"supercargo-platform-telemetry"` | no | Pub/Sub topic ID for anonymized GitHub App Sentinel intervention telemetry |
| `github_app_webhook_secret_id` | `string` | `""` | no | Optional existing Secret Manager secret ID holding the GitHub App webhook HMAC secret. When empty, the module creates a managed secret placeholder. |
| `health_events_topic` | `string` | `"supercargo-health-events"` | no | Base Pub/Sub topic name for asset health transition events |
| `health_history_table_id` | `string` | `"asset_health_history"` | no | BigQuery table ID for asset health transition history |
| `health_transitions_ttl_days` | `number` | `90` | no | Retention period in days for Firestore health_transitions documents (0 disables TTL policy; valid range 1..3650) |
| `hub_image_tag` | `string` | `""` | no | The image tag for the hub service (Git SHA). Optional for local infra updates. |
| `iam_domain` | `string` | `"example.com"` | no | The domain for IAM groups and users |
| `image_project_id` | `string` | *required* | no | Project ID where the Artifact Registry resides |
| `incident_events_table_id` | `string` | `"asset_incident_events"` | no | BigQuery table ID for append-only asset incident CDC events |
| `incident_events_topic` | `string` | `"supercargo-incident-events"` | no | Base Pub/Sub topic name for bounded asset incident CDC events |
| `incidents_view_id` | `string` | `"asset_incidents"` | no | BigQuery view ID for deduplicated bounded asset incidents |
| `ingress_type` | `string` | `"INGRESS_TRAFFIC_ALL"` | no | The type of ingress traffic allowed (INGRESS_TRAFFIC_ALL or INGRESS_TRAFFIC_INTERNAL_ONLY or INGRESS_TRAFFIC_INTERNAL_AND_GCLB) |
| `job_events_topic` | `string` | `"supercargo-job-events"` | no | Base Pub/Sub topic name for Cloud Run Job execution and Cloud Monitoring alert events |
| `job_sink_filter` | `string` | `""` | no | Custom Cloud Logging sink filter expression for Cloud Run Job events (falls back to default job completion filter if empty) |
| `lineage_backpush_enabled` | `bool` | `false` | no | Whether Hub mirrors non-GCP/custom lineage edges back to Dataplex Knowledge Catalog |
| `lineage_current_edges_view_id` | `string` | `"lineage_current_edges"` | no | BigQuery view ID for latest lineage submission edges analytical projection |
| `lineage_events_topic` | `string` | `"supercargo-lineage-events"` | no | Base Pub/Sub topic name for canonical lineage submission events |
| `lineage_history_table_id` | `string` | `"lineage_events_history"` | no | BigQuery table ID for append-only lineage submission event history |
| `lineage_keepalive_check_interval` | `string` | `"6h"` | no | Interval at which the Hub lineage keep-alive worker checks for expiring custom links |
| `lineage_keepalive_ttl` | `string` | `"600h"` | no | Duration threshold after which active custom lineage links are refreshed by the keep-alive worker |
| `max_instances` | `number` | `3` | no | The maximum number of instances for the Hub service |
| `mcp_allowed_invokers` | `list(string)` | `[]` | no | List of IAM members authorized to invoke the MCP companion service (e.g. serviceAccount:..., group:...) |
| `mcp_bigquery_enabled` | `bool` | `false` | no | Whether to grant opt-in least-privilege BigQuery IAM (roles/bigquery.jobUser on var.project_id and dataset-scoped roles/bigquery.dataViewer on var.mcp_bigquery_viewer_datasets) to supercargo-mcp-sa when mcp_enabled is true |
| `mcp_bigquery_viewer_datasets` | `list(string)` | `[]` | no | BigQuery dataset IDs within var.project_id granted dataset-scoped roles/bigquery.dataViewer for supercargo-mcp when mcp_bigquery_enabled is true |
| `mcp_enabled` | `bool` | `false` | no | Whether to deploy the Supercargo MCP companion Cloud Run service |
| `mcp_image_tag` | `string` | `""` | no | The image tag for the supercargo-mcp service (Git SHA). Optional for local infra updates. |
| `mcp_max_instances` | `number` | `3` | no | The maximum number of instances for the MCP companion service |
| `mcp_oidc_audience` | `string` | `""` | no | Custom OIDC audience for the MCP companion service. In non-development environments, either this or var.oidc_audience must be set to enforce fail-closed token validation. |
| `name_suffix` | `string` | `""` | no | Optional deterministic suffix appended to resource names for environment/branch disambiguation. Defaults to empty. |
| `oidc_audience` | `string` | `""` | no | The expected audience for OIDC tokens |
| `openlineage_invoker_service_accounts` | `list(string)` | `[]` | no | Optional list of service account emails (or serviceAccount: members) granted roles/run.invoker on Hub for OpenLineage push ingress |
| `platform_trust_team` | `string` | `"platform-trust"` | no | The name of the platform trust team (or email of trusted SA) for emergency bypass |
| `project_id` | `string` | *required* | no | The GCP Project ID |
| `project_number` | `string` | *required* | no | The GCP Project Number |
| `region` | `string` | *required* | no | The GCP region |
| `shovel_image_tag` | `string` | `""` | no | The image tag for the metadata_shovel service |
| `shovel_max_instances` | `number` | `3` | no | The maximum number of instances for the metadata shovel service |
| `shovel_oidc_audience` | `string` | `""` | no | The expected audience for metadata shovel OIDC tokens. Falls back to oidc_audience or supercargo-metadata-shovel-<env>. |
| `sla_tier` | `string` | `"TIER_1"` | no | SLA tier for the control plane (TIER_1, TIER_2, TIER_3) |
| `timesfm_incident_feedback_view_id` | `string` | `"v_timesfm_incident_feedback"` | no | BigQuery view ID for TimesFM false-negative and false-alarm incident feedback |
| `topic_routing` | `map(string)` | `{}` | no | A map of URN prefixes to Pub/Sub topic names for custom routing in the metadata shovel. |

## Module Outputs

| Output | Sensitive | Description |
| :--- | :--- | :--- |
| `asset_current_health_view_id` | no | The BigQuery view ID for latest asset health analytical projection |
| `asset_health_history_table_id` | no | The BigQuery table ID for asset health transition history |
| `asset_incident_events_table_id` | no | The BigQuery table ID for append-only asset incident CDC events |
| `asset_incidents_view_id` | no | The BigQuery view ID for deduplicated bounded asset incidents |
| `audit_dataset_id` | no | The BigQuery dataset ID for outbox audit events |
| `audit_subscription_id` | no | The Pub/Sub subscription ID for the BigQuery audit sink |
| `audit_subscription_name` | no | The Pub/Sub subscription name for the BigQuery audit sink (resolves #300) |
| `audit_table_id` | no | The BigQuery raw table ID for outbox audit events |
| `audit_view_id` | no | The BigQuery view ID for canonical outbox audit events |
| `catalog_dataset_id` | no | The BigQuery dataset ID for asset catalog and health history |
| `context_set_adopted_ids` | no | Configured map of Data Product URN/slug to adopted Dataplex Context Set IDs |
| `context_set_iam_bindings` | no | Configured declarative Dataplex Context Set EntryGroup IAM bindings |
| `contract_changed_topic_id` | no | Pub/Sub topic ID for contract changed events |
| `contract_deleted_topic_id` | no | Pub/Sub topic ID for contract deleted events |
| `dashboard_governance_url` | no | Direct GCP Console URL to the Governance & Privacy Plane dashboard |
| `dashboard_sre_url` | no | Direct GCP Console URL to the Control Plane SRE Infrastructure dashboard |
| `dataform_events_dlq_subscription_name` | no | The Pub/Sub pull subscription name for inspecting Dataform dead-letter messages |
| `dataform_events_dlq_topic_name` | no | The Pub/Sub dead-letter topic name for Dataform workflow execution events |
| `dataform_events_subscription_name` | no | The Pub/Sub push subscription name for Dataform workflow execution events |
| `dataform_events_topic_id` | no | The Pub/Sub topic ID for Dataform workflow execution events |
| `dataform_events_topic_name` | no | The Pub/Sub topic name for Dataform workflow execution events |
| `deployment_project_id` | no | The deployment GCP project ID |
| `events_dlq_subscription_name` | no | The Pub/Sub pull subscription name for inspecting Hub alert relay dead-letter messages |
| `events_dlq_topic_name` | no | The Pub/Sub dead-letter topic name for Hub alert relay events |
| `field_edges_subscription_name` | no | The Pub/Sub BigQuery subscription name for column-level field edge CDC events |
| `field_edges_table_id` | no | The BigQuery table ID for column-level field lineage edges |
| `field_edges_topic_name` | no | The Pub/Sub topic name for column-level field edge CDC events |
| `firestore_alerts_ttl_field_id` | no | Firestore field TTL policy resource ID for alerts.expires_at (null when disabled) |
| `firestore_audit_runs_ttl_field_id` | no | Firestore field TTL policy resource ID for audit_runs.expires_at (null when disabled) |
| `firestore_health_transitions_ttl_field_id` | no | Firestore field TTL policy resource ID for health_transitions.expires_at (null when disabled) |
| `firestore_ttl_policies` | no | Configured Firestore TTL policy summary keyed by collection name |
| `github_app_service_account_email` | no | The service account email of the Supercargo GitHub App companion service |
| `github_app_service_name` | no | The name of the Supercargo GitHub App companion Cloud Run service |
| `github_app_service_url` | no | The URI of the Supercargo GitHub App companion Cloud Run service |
| `health_events_subscription_name` | no | The Pub/Sub BigQuery subscription name for health events |
| `health_events_topic_id` | no | The Pub/Sub topic ID for asset health transition events |
| `health_events_topic_name` | no | The Pub/Sub topic name for asset health transition events |
| `hub_dataplex_content_roles` | no | List of GA predefined Dataplex Content IAM roles granted to the Hub runtime service account |
| `hub_dataplex_entry_links_custom_role_id` | no | Custom IAM role ID for EntryLinks (null: useReferenceEntryLink, useDefinitionEntryLink, useSynonymEntryLink, and dataplex.entryLinks.* are covered by GA predefined roles/dataplex.contentAdmin and roles/dataplex.catalogAdmin) |
| `hub_service_account_email` | no | The service account email of the Hub runtime service |
| `incident_events_dlq_topic_name` | no | The Pub/Sub dead-letter topic name for asset incident CDC events |
| `incident_events_subscription_name` | no | The Pub/Sub BigQuery subscription name for bounded asset incident CDC events |
| `incident_events_topic_id` | no | The Pub/Sub topic ID for bounded asset incident CDC events |
| `incident_events_topic_name` | no | The Pub/Sub topic name for bounded asset incident CDC events |
| `job_events_dlq_subscription_name` | no | The Pub/Sub pull subscription name for inspecting Cloud Run Job dead-letter messages |
| `job_events_dlq_topic_name` | no | The Pub/Sub dead-letter topic name for Cloud Run Job execution and Cloud Monitoring alert events |
| `job_events_subscription_name` | no | The Pub/Sub push subscription name for Cloud Run Job execution and Cloud Monitoring alert events |
| `job_events_topic_id` | no | The Pub/Sub topic ID for Cloud Run Job execution and Cloud Monitoring alert events |
| `job_events_topic_name` | no | The Pub/Sub topic name for Cloud Run Job execution and Cloud Monitoring alert events |
| `job_monitoring_notification_channel_id` | no | The Cloud Monitoring Pub/Sub notification channel ID for Hub alert routing |
| `lineage_current_edges_view_id` | no | The BigQuery view ID for latest lineage submission edges projection |
| `lineage_events_history_table_id` | no | The BigQuery table ID for lineage submission event history |
| `lineage_events_topic_name` | no | The Pub/Sub topic name for canonical lineage submission events |
| `mcp_bigquery_job_user_enabled` | no | Whether opt-in BigQuery jobUser IAM is enabled for the Supercargo MCP companion service |
| `mcp_bigquery_viewer_datasets` | no | Sorted list of BigQuery dataset IDs granted dataset-scoped roles/bigquery.dataViewer to Supercargo MCP |
| `mcp_service_account_email` | no | The service account email of the Supercargo MCP companion service |
| `mcp_service_name` | no | The name of the Supercargo MCP companion Cloud Run service |
| `mcp_service_url` | no | The URI of the Supercargo MCP companion Cloud Run service |
| `service_account_email` | no | The service account email of the Hub runtime service |
| `service_name` | no | The name of the Hub Cloud Run service |
| `service_url` | no | The URI of the Hub Cloud Run service |
| `shovel_service_account_email` | no | The service account email of the Metadata Shovel service |
| `shovel_service_name` | no | The name of the Metadata Shovel Cloud Run service |
| `timesfm_incident_feedback_view_id` | no | The BigQuery view ID for TimesFM false-negative and false-alarm incident feedback |
| `v_field_closures_view_id` | no | The BigQuery view ID for recursive column-level field lineage closures |

## Migration Guide: Retiring `console_*` Inputs

The legacy Web Console companion service (`console_enabled`, `console_image_tag`, `console_max_instances`, `console_allowed_invokers`, `console_iap_enabled`, `console_iap_audience`, `console_iap_allowed_members`, `console_telemetry_identity_salt`) and its outputs (`console_service_url`, `console_service_name`, `console_service_account_email`) have been retired from `modules/hub`.

- **Interactive Portal / UI Surface**: Migrate portal deployments from the retired `console_*` inputs on `modules/hub` to `data_app_portal` (external portal deployment surface). Remove any `console_*` variable assignments from your `module "hub"` block before upgrading.
- **Documentation Hosting**: `modules/docs_portal` remains preserved and unaffected in this repository for documentation portal deployments.

## Implementation
- Source Code: `modules/hub`
