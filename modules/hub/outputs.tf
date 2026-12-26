output "service_url" {
  description = "The URI of the Hub Cloud Run service"
  value       = google_cloud_run_v2_service.hub.uri
}

output "service_name" {
  description = "The name of the Hub Cloud Run service"
  value       = google_cloud_run_v2_service.hub.name
}

output "deployment_project_id" {
  description = "The deployment GCP project ID"
  value       = var.project_id
}

output "contract_changed_topic_id" {
  description = "Pub/Sub topic ID for contract changed events"
  value       = google_pubsub_topic.contract_changed.id
}

output "contract_deleted_topic_id" {
  description = "Pub/Sub topic ID for contract deleted events"
  value       = google_pubsub_topic.contract_deleted.id
}

output "events_dlq_topic_name" {
  description = "The Pub/Sub dead-letter topic name for Hub alert relay events"
  value       = google_pubsub_topic.events_dlq.name
}

output "events_dlq_subscription_name" {
  description = "The Pub/Sub pull subscription name for inspecting Hub alert relay dead-letter messages"
  value       = google_pubsub_subscription.events_dlq_sub.name
}

output "hub_service_account_email" {
  description = "The service account email of the Hub runtime service"
  value       = google_service_account.hub_runtime.email
}

output "service_account_email" {
  description = "The service account email of the Hub runtime service"
  value       = google_service_account.hub_runtime.email
}

output "shovel_service_account_email" {
  description = "The service account email of the Metadata Shovel service"
  value       = google_service_account.shovel_runtime.email
}

output "audit_dataset_id" {
  description = "The BigQuery dataset ID for outbox audit events"
  value       = var.enable_audit_sink ? google_bigquery_dataset.supercargo_audit[0].dataset_id : null
}

output "audit_table_id" {
  description = "The BigQuery raw table ID for outbox audit events"
  value       = var.enable_audit_sink ? google_bigquery_table.outbox_events[0].table_id : null
}

output "audit_view_id" {
  description = "The BigQuery view ID for canonical outbox audit events"
  value       = var.enable_audit_sink ? google_bigquery_table.outbox_events_view[0].table_id : null
}

output "audit_subscription_id" {
  description = "The Pub/Sub subscription ID for the BigQuery audit sink"
  value       = var.enable_audit_sink ? google_pubsub_subscription.outbox_audit_bq[0].id : null
}

output "mcp_service_url" {
  description = "The URI of the Supercargo MCP companion Cloud Run service"
  value       = var.mcp_enabled ? google_cloud_run_v2_service.mcp[0].uri : null
}

output "mcp_service_name" {
  description = "The name of the Supercargo MCP companion Cloud Run service"
  value       = var.mcp_enabled ? google_cloud_run_v2_service.mcp[0].name : null
}

output "mcp_service_account_email" {
  description = "The service account email of the Supercargo MCP companion service"
  value       = var.mcp_enabled ? google_service_account.mcp_runtime[0].email : null
}

output "console_service_url" {
  description = "The URI of the Supercargo Console companion Cloud Run service"
  value       = var.console_enabled ? google_cloud_run_v2_service.console[0].uri : null
}

output "console_service_name" {
  description = "The name of the Supercargo Console companion Cloud Run service"
  value       = var.console_enabled ? google_cloud_run_v2_service.console[0].name : null
}

output "console_service_account_email" {
  description = "The service account email of the Supercargo Console companion service"
  value       = var.console_enabled ? google_service_account.console_runtime[0].email : null
}

output "github_app_service_url" {
  description = "The URI of the Supercargo GitHub App companion Cloud Run service"
  value       = var.github_app_enabled ? google_cloud_run_v2_service.github_app[0].uri : null
}

output "github_app_service_name" {
  description = "The name of the Supercargo GitHub App companion Cloud Run service"
  value       = var.github_app_enabled ? google_cloud_run_v2_service.github_app[0].name : null
}

output "github_app_service_account_email" {
  description = "The service account email of the Supercargo GitHub App companion service"
  value       = var.github_app_enabled ? google_service_account.github_app_runtime[0].email : null
}

output "health_events_topic_name" {
  description = "The Pub/Sub topic name for asset health transition events"
  value       = var.enable_health_mesh ? google_pubsub_topic.health_events[0].name : null
}

output "health_events_topic_id" {
  description = "The Pub/Sub topic ID for asset health transition events"
  value       = var.enable_health_mesh ? google_pubsub_topic.health_events[0].id : null
}

output "catalog_dataset_id" {
  description = "The BigQuery dataset ID for asset catalog and health history"
  value       = var.enable_health_mesh ? google_bigquery_dataset.supercargo_catalog[0].dataset_id : null
}

output "asset_health_history_table_id" {
  description = "The BigQuery table ID for asset health transition history"
  value       = var.enable_health_mesh ? google_bigquery_table.asset_health_history[0].table_id : null
}

output "asset_current_health_view_id" {
  description = "The BigQuery view ID for latest asset health analytical projection"
  value       = var.enable_health_mesh ? google_bigquery_table.asset_current_health[0].table_id : null
}

output "health_events_subscription_name" {
  description = "The Pub/Sub BigQuery subscription name for health events"
  value       = var.enable_health_mesh ? google_pubsub_subscription.health_events_bq[0].name : null
}

output "incident_events_topic_name" {
  description = "The Pub/Sub topic name for bounded asset incident CDC events"
  value       = var.enable_health_mesh ? google_pubsub_topic.incident_events[0].name : null
}

output "incident_events_topic_id" {
  description = "The Pub/Sub topic ID for bounded asset incident CDC events"
  value       = var.enable_health_mesh ? google_pubsub_topic.incident_events[0].id : null
}

output "incident_events_dlq_topic_name" {
  description = "The Pub/Sub dead-letter topic name for asset incident CDC events"
  value       = var.enable_health_mesh ? google_pubsub_topic.incident_events_dlq[0].name : null
}

output "asset_incident_events_table_id" {
  description = "The BigQuery table ID for append-only asset incident CDC events"
  value       = var.enable_health_mesh ? google_bigquery_table.asset_incident_events[0].table_id : null
}

output "asset_incidents_view_id" {
  description = "The BigQuery view ID for deduplicated bounded asset incidents"
  value       = var.enable_health_mesh ? google_bigquery_table.asset_incidents[0].table_id : null
}

output "timesfm_incident_feedback_view_id" {
  description = "The BigQuery view ID for TimesFM false-negative and false-alarm incident feedback"
  value       = var.enable_health_mesh ? google_bigquery_table.v_timesfm_incident_feedback[0].table_id : null
}

output "incident_events_subscription_name" {
  description = "The Pub/Sub BigQuery subscription name for bounded asset incident CDC events"
  value       = var.enable_health_mesh ? google_pubsub_subscription.incident_events_bq[0].name : null
}

output "lineage_events_topic_name" {
  description = "The Pub/Sub topic name for canonical lineage submission events"
  value       = var.enable_lineage_history ? google_pubsub_topic.lineage_events[0].name : null
}

output "lineage_events_history_table_id" {
  description = "The BigQuery table ID for lineage submission event history"
  value       = var.enable_lineage_history ? google_bigquery_table.lineage_events_history[0].table_id : null
}

output "lineage_current_edges_view_id" {
  description = "The BigQuery view ID for latest lineage submission edges projection"
  value       = var.enable_lineage_history ? google_bigquery_table.lineage_current_edges[0].table_id : null
}

output "field_edges_topic_name" {
  description = "The Pub/Sub topic name for column-level field edge CDC events"
  value       = var.enable_lineage_history ? google_pubsub_topic.field_edges[0].name : null
}

output "field_edges_table_id" {
  description = "The BigQuery table ID for column-level field lineage edges"
  value       = var.enable_lineage_history ? google_bigquery_table.field_edges[0].table_id : null
}

output "v_field_closures_view_id" {
  description = "The BigQuery view ID for recursive column-level field lineage closures"
  value       = var.enable_lineage_history ? google_bigquery_table.v_field_closures[0].table_id : null
}

output "field_edges_subscription_name" {
  description = "The Pub/Sub BigQuery subscription name for column-level field edge CDC events"
  value       = var.enable_lineage_history ? google_pubsub_subscription.field_edges_bq[0].name : null
}

output "dataform_events_topic_name" {
  description = "The Pub/Sub topic name for Dataform workflow execution events"
  value       = var.enable_dataform_integration ? google_pubsub_topic.dataform_events[0].name : null
}

output "dataform_events_topic_id" {
  description = "The Pub/Sub topic ID for Dataform workflow execution events"
  value       = var.enable_dataform_integration ? google_pubsub_topic.dataform_events[0].id : null
}

output "dataform_events_dlq_topic_name" {
  description = "The Pub/Sub dead-letter topic name for Dataform workflow execution events"
  value       = var.enable_dataform_integration ? google_pubsub_topic.dataform_events_dlq[0].name : null
}

output "dataform_events_subscription_name" {
  description = "The Pub/Sub push subscription name for Dataform workflow execution events"
  value       = var.enable_dataform_integration ? google_pubsub_subscription.dataform_events_push[0].name : null
}

output "dataform_events_dlq_subscription_name" {
  description = "The Pub/Sub pull subscription name for inspecting Dataform dead-letter messages"
  value       = var.enable_dataform_integration ? google_pubsub_subscription.dataform_events_dlq_pull[0].name : null
}

# --- Cloud Monitoring Pack Outputs ---

output "shovel_service_name" {
  description = "The name of the Metadata Shovel Cloud Run service"
  value       = google_cloud_run_v2_service.shovel.name
}

output "audit_subscription_name" {
  description = "The Pub/Sub subscription name for the BigQuery audit sink (resolves #300)"
  value       = var.enable_audit_sink ? google_pubsub_subscription.outbox_audit_bq[0].name : ""
}

output "dashboard_sre_url" {
  description = "Direct GCP Console URL to the Control Plane SRE Infrastructure dashboard"
  value       = var.enable_monitoring && length(module.monitoring) > 0 ? module.monitoring[0].dashboard_sre_url : ""
}

output "dashboard_governance_url" {
  description = "Direct GCP Console URL to the Governance & Privacy Plane dashboard"
  value       = var.enable_monitoring && length(module.monitoring) > 0 ? module.monitoring[0].dashboard_governance_url : ""
}

output "job_events_topic_name" {
  description = "The Pub/Sub topic name for Cloud Run Job execution and Cloud Monitoring alert events"
  value       = var.enable_job_monitoring_integration ? google_pubsub_topic.job_events[0].name : null
}

output "job_events_topic_id" {
  description = "The Pub/Sub topic ID for Cloud Run Job execution and Cloud Monitoring alert events"
  value       = var.enable_job_monitoring_integration ? google_pubsub_topic.job_events[0].id : null
}

output "job_events_dlq_topic_name" {
  description = "The Pub/Sub dead-letter topic name for Cloud Run Job execution and Cloud Monitoring alert events"
  value       = var.enable_job_monitoring_integration ? google_pubsub_topic.job_events_dlq[0].name : null
}

output "job_events_subscription_name" {
  description = "The Pub/Sub push subscription name for Cloud Run Job execution and Cloud Monitoring alert events"
  value       = var.enable_job_monitoring_integration ? google_pubsub_subscription.job_events_push[0].name : null
}

output "job_events_dlq_subscription_name" {
  description = "The Pub/Sub pull subscription name for inspecting Cloud Run Job dead-letter messages"
  value       = var.enable_job_monitoring_integration ? google_pubsub_subscription.job_events_dlq_pull[0].name : null
}

output "job_monitoring_notification_channel_id" {
  description = "The Cloud Monitoring Pub/Sub notification channel ID for Hub alert routing"
  value       = var.enable_job_monitoring_integration ? google_monitoring_notification_channel.hub_events[0].id : null
}

output "hub_dataplex_content_roles" {
  description = "List of GA predefined Dataplex Content IAM roles granted to the Hub runtime service account"
  value       = ["roles/dataplex.contentCreator", "roles/dataplex.contentAdmin"]
}

output "hub_dataplex_entry_links_custom_role_id" {
  description = "Custom IAM role ID for EntryLinks (null: useReferenceEntryLink, useDefinitionEntryLink, useSynonymEntryLink, and dataplex.entryLinks.* are covered by GA predefined roles/dataplex.contentAdmin and roles/dataplex.catalogAdmin)"
  value       = null
}

output "context_set_adopted_ids" {
  description = "Configured map of Data Product URN/slug to adopted Dataplex Context Set IDs"
  value       = var.context_set_adopted_ids
}

output "context_set_iam_bindings" {
  description = "Configured declarative Dataplex Context Set EntryGroup IAM bindings"
  value       = var.context_set_iam_bindings
}

# --- Firestore TTL Policy Outputs ---

output "firestore_audit_runs_ttl_field_id" {
  description = "Firestore field TTL policy resource ID for audit_runs.expires_at (null when disabled)"
  value       = var.enable_firestore_ttl && var.audit_runs_ttl_days > 0 ? google_firestore_field.audit_runs_ttl[0].id : null
}

output "firestore_health_transitions_ttl_field_id" {
  description = "Firestore field TTL policy resource ID for health_transitions.expires_at (null when disabled)"
  value       = var.enable_firestore_ttl && var.health_transitions_ttl_days > 0 ? google_firestore_field.health_transitions_ttl[0].id : null
}

output "firestore_alerts_ttl_field_id" {
  description = "Firestore field TTL policy resource ID for alerts.expires_at (null when disabled)"
  value       = var.enable_firestore_ttl && var.alerts_ttl_days > 0 ? google_firestore_field.alerts_ttl[0].id : null
}

output "firestore_ttl_policies" {
  description = "Configured Firestore TTL policy summary keyed by collection name"
  value = {
    audit_runs = {
      enabled        = var.enable_firestore_ttl && var.audit_runs_ttl_days > 0
      field          = "expires_at"
      retention_days = var.audit_runs_ttl_days
      field_id       = var.enable_firestore_ttl && var.audit_runs_ttl_days > 0 ? google_firestore_field.audit_runs_ttl[0].id : null
    }
    health_transitions = {
      enabled        = var.enable_firestore_ttl && var.health_transitions_ttl_days > 0
      field          = "expires_at"
      retention_days = var.health_transitions_ttl_days
      field_id       = var.enable_firestore_ttl && var.health_transitions_ttl_days > 0 ? google_firestore_field.health_transitions_ttl[0].id : null
    }
    alerts = {
      enabled        = var.enable_firestore_ttl && var.alerts_ttl_days > 0
      field          = "expires_at"
      retention_days = var.alerts_ttl_days
      field_id       = var.enable_firestore_ttl && var.alerts_ttl_days > 0 ? google_firestore_field.alerts_ttl[0].id : null
    }
  }
}

