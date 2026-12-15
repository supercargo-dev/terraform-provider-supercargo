output "gateway_service_name" {
  description = "The Cloud Run v2 service name of the Shared Gateway."
  value       = google_cloud_run_v2_service.shared_gateway.name
}

output "gateway_service_url" {
  description = "The HTTPS URI of the Shared Gateway Cloud Run v2 service."
  value       = google_cloud_run_v2_service.shared_gateway.uri
}

output "gateway_service_account_email" {
  description = "The deterministic service account email used by the Shared Gateway."
  value       = local.service_account_email
}

output "clean_topic_id" {
  description = "The resource ID of the central clean-shared Pub/Sub topic."
  value       = google_pubsub_topic.clean_shared.id
}

output "clean_topic_name" {
  description = "The name of the central clean-shared Pub/Sub topic."
  value       = google_pubsub_topic.clean_shared.name
}

output "dlq_topic_id" {
  description = "The resource ID of the central dlq-shared Pub/Sub topic."
  value       = google_pubsub_topic.dlq_shared.id
}

output "dlq_topic_name" {
  description = "The name of the central dlq-shared Pub/Sub topic."
  value       = google_pubsub_topic.dlq_shared.name
}

output "dlq_dataset_id" {
  description = "The BigQuery dataset ID hosting per-domain DLQ tables and dlq_all."
  value       = google_bigquery_dataset.dlq.dataset_id
}

output "dlq_all_view_id" {
  description = "The BigQuery resource ID of the dlq_all union view."
  value       = google_bigquery_table.dlq_all.id
}

output "repair_bucket_name" {
  description = "The name of the GCS bucket used for DLQ repair staging."
  value       = google_storage_bucket.repair.name
}

output "repair_bucket_url" {
  description = "The gs:// URL of the GCS bucket used for DLQ repair staging."
  value       = "gs://${google_storage_bucket.repair.name}"
}
