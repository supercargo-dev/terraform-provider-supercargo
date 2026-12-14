output "product_urn" {
  description = "The URN of the registered Data Product"
  value       = data.supercargo_data_product.this.urn
}

output "gateway_service_name" {
  description = "The name of the Gateway Cloud Run service"
  value       = module.gateway.service_name
}

output "gateway_url" {
  description = "The URL of the deployed Cloud Run Gateway"
  value       = module.gateway.service_url
}

output "raw_topic_id" {
  description = "The ID of the Raw topic"
  value       = module.gateway.raw_topic_id
}

output "clean_topic_id" {
  description = "The ID of the Clean topic"
  value       = module.gateway.clean_topic_id
}

output "dlq_topic_id" {
  description = "The ID of the Dead Letter Queue topic"
  value       = module.gateway.dlq_topic_id
}

output "push_invoker_service_account_email" {
  description = "The email of the Pub/Sub Push Invoker Service Account"
  value       = module.gateway.push_invoker_service_account_email
}

output "raw_subscription_id" {
  description = "The ID of the Raw Pub/Sub Push Subscription"
  value       = module.gateway.raw_subscription_id
}

output "dlq_subscription_id" {
  description = "The ID of the Dead Letter Queue Subscription"
  value       = module.gateway.dlq_subscription_id
}

output "bigquery_table_ids" {
  description = "A map of contract names to BigQuery table IDs"
  value       = module.gateway.bigquery_table_ids
}

output "service_account_email" {
  description = "The service account email of the Gateway"
  value       = module.gateway.service_account_email
}

output "service_account_id" {
  description = "The account ID of the Gateway Service Account"
  value       = module.gateway.service_account_id
}

output "contracts" {
  description = "Map of auto-discovered or explicitly provided contracts"
  value       = data.supercargo_data_product.this.contracts
}

output "managed_input_topics" {
  description = "Map of managed input port names to their created Pub/Sub topic IDs"
  value       = { for k, v in google_pubsub_topic.managed_input : k => v.id }
}

output "input_subscription_ids" {
  description = "Map of input port names to their Pub/Sub push subscription IDs"
  value       = { for k, v in google_pubsub_subscription.input_push : k => v.id }
}

output "dlq_alert_policy_undelivered_id" {
  description = "The ID of the Cloud Monitoring alert policy for DLQ undelivered messages"
  value       = module.gateway.dlq_alert_policy_undelivered_id
}

output "dlq_alert_policy_age_id" {
  description = "The ID of the Cloud Monitoring alert policy for DLQ oldest unacked message age"
  value       = module.gateway.dlq_alert_policy_age_id
}

output "dlt_cloud_run_job_names" {
  description = "Map of DLT input port names to their Cloud Run v2 Job names"
  value       = { for k, v in google_cloud_run_v2_job.dlt_jobs : k => v.name }
}

output "dlt_cloud_scheduler_job_ids" {
  description = "Map of DLT input port names to their Cloud Scheduler job IDs"
  value       = { for k, v in google_cloud_scheduler_job.dlt_schedules : k => v.id }
}

output "dlt_backfill_commands" {
  description = "Ready-to-run gcloud commands for ad-hoc DLT historical backfills"
  value       = { for k, v in local.dlt_input_ports : k => "gcloud run jobs execute ${google_cloud_run_v2_job.dlt_jobs[k].name} --region ${var.region} --project ${var.project_id} --args=\"--since=2026-01-01T00:00:00Z\"" }
}

output "dlt_runner_service_account_email" {
  description = "The email of the DLT Runner Service Account (null if no DLT ports declared)"
  value       = length(local.dlt_input_ports) > 0 ? local.dlt_runner_sa_email : null
}

output "dlt_scheduler_service_account_email" {
  description = "The email of the DLT Cloud Scheduler Service Account (null if no DLT ports declared)"
  value       = length(local.dlt_input_ports) > 0 ? local.dlt_scheduler_sa_email : null
}

output "dlt_gsheet_state_bucket_name" {
  description = "The name of the GCS state bucket provisioned for Google Sheets DLT input ports (null if no Google Sheets ports declared)"
  value       = length(google_storage_bucket.dlt_gsheet_state) > 0 ? google_storage_bucket.dlt_gsheet_state[0].name : null
}

output "dashboard_id" {
  description = "The resource ID of the Data Product Cloud Monitoring dashboard"
  value       = module.gateway.dashboard_id
}

output "dashboard_url" {
  description = "The direct GCP Console URL for the Data Product Cloud Monitoring dashboard in view mode"
  value       = module.gateway.dashboard_url
}

output "internal_dataset_id" {
  description = "The dataset ID of the private internal BigQuery dataset"
  value       = google_bigquery_dataset.internal.dataset_id
}

output "public_dataset_id" {
  description = "The dataset ID of the public BigQuery dataset"
  value       = google_bigquery_dataset.public.dataset_id
}

output "authorized_view_table_ids" {
  description = "Map of output view names to their BigQuery table IDs"
  value       = { for k, v in google_bigquery_table.outputs : k => v.table_id }
}

output "landing_table_ids" {
  description = "Map of boundary input landing port names to their BigQuery table IDs"
  value       = { for k, v in google_bigquery_table.inputs : k => v.table_id }
}

output "pam_entitlement_ids" {
  description = "Map of output port slugs to provisioned GCP PAM entitlement IDs"
  value       = { for k, v in google_privileged_access_manager_entitlement.port_jit : k => v.entitlement_id }
}

output "pam_gcloud_commands" {
  description = "Map of output port slugs to ready-to-run gcloud beta pam grants create commands"
  value = {
    for k, v in google_privileged_access_manager_entitlement.port_jit :
    k => "gcloud beta pam grants create --entitlement=${v.entitlement_id} --requested-duration=${tonumber(trimsuffix(var.pam_max_request_duration, "s")) < 1800 ? var.pam_max_request_duration : "1800s"} --justification=\"TICKET-123: reason\" --location=${var.pam_location} --project=${var.project_id}"
  }
}

output "pam_console_urls" {
  description = "Map of output port slugs to GCP Console PAM entitlement deep-links"
  value = {
    for k, v in google_privileged_access_manager_entitlement.port_jit :
    k => "https://console.cloud.google.com/iam-admin/pam/entitlements/detail/${var.pam_location}/${v.entitlement_id}?project=${var.project_id}"
  }
}

output "bento_service_urls" {
  description = "Map of Bento input port names to their Cloud Run v2 service HTTPS URLs"
  value       = { for k, m in module.bento_ingress : k => m.service_url }
}

output "bento_dlq_topics" {
  description = "Map of Bento input port names to their Dead Letter Queue Pub/Sub topic IDs"
  value       = { for k, m in module.bento_ingress : k => m.dlq_topic_id }
}

output "iceberg_bucket_names" {
  description = "Map of Iceberg GCS bucket keys to provisioned bucket names"
  value       = { for k, v in google_storage_bucket.iceberg : k => v.name }
}

output "iceberg_connection_ids" {
  description = "Map of BigLake Iceberg connection keys to provisioned connection resource names"
  value       = { for k, v in google_bigquery_connection.iceberg : k => v.name }
}

output "iceberg_connection_service_accounts" {
  description = "Map of BigLake Iceberg connection keys to their provisioned Cloud Resource service account emails"
  value       = { for k, v in google_bigquery_connection.iceberg : k => v.cloud_resource[0].service_account_id }
}

output "iceberg_table_ids" {
  description = "Map of Iceberg BigLake input and direct output port keys to their BigQuery table IDs"
  value = merge(
    { for k, v in google_bigquery_table.inputs : k => v.table_id if lookup(local.internal_input_tables[k], "storage_format", "native") == "iceberg" },
    { for k, v in google_bigquery_table.iceberg_output_tables : k => v.table_id }
  )
}

