output "domain" {
  description = "The domain slug managed by this stack."
  value       = var.domain
}

output "raw_topic_id" {
  description = "The resource ID of the per-domain raw-shared-<domain> Pub/Sub topic."
  value       = google_pubsub_topic.raw.id
}

output "raw_topic_name" {
  description = "The name of the per-domain raw-shared-<domain> Pub/Sub topic."
  value       = google_pubsub_topic.raw.name
}

output "raw_push_subscription_id" {
  description = "The resource ID of the raw-shared-<domain>-push Pub/Sub push subscription."
  value       = google_pubsub_subscription.raw_push.id
}

output "push_invoker_service_account_email" {
  description = "The deterministic email of the per-domain Push Invoker service account."
  value       = local.push_invoker_sa_email
}

output "push_invoker_service_account_id" {
  description = "The deterministic <=30-char account ID of the per-domain Push Invoker service account."
  value       = local.push_invoker_sa_id
}

output "dlq_table_id" {
  description = "The BigQuery resource ID of the dlq.<domain> dead-letter table."
  value       = google_bigquery_table.dlq.id
}

output "dlq_subscription_id" {
  description = "The resource ID of the filtered dlq-bq-<domain> Pub/Sub BigQuery subscription."
  value       = google_pubsub_subscription.dlq_bq.id
}

output "internal_dataset_ids" {
  description = "Map of product slug to BigQuery internal dataset ID."
  value       = { for k, v in google_bigquery_dataset.internal : k => v.id }
}

output "internal_table_ids" {
  description = "Map of <slug>|<input_port_name>|<table_id> to BigQuery internal landing table ID."
  value       = { for k, v in google_bigquery_table.internal : k => v.id }
}

output "clean_bq_subscription_ids" {
  description = "Map of <slug>|<input_port_name>|<table_id> to filtered clean-shared Pub/Sub BigQuery subscription ID."
  value       = { for k, v in google_pubsub_subscription.clean_bq : k => v.id }
}
