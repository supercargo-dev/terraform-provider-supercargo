output "service_name" {
  description = "The deterministic Cloud Run v2 service name (sc-bento-<slug>-<port>)."
  value       = google_cloud_run_v2_service.bento.name
}

output "service_url" {
  description = "The HTTPS URI of the deployed Bento Cloud Run v2 service."
  value       = google_cloud_run_v2_service.bento.uri
}

output "service_account_email" {
  description = "Plan-time deterministic service account email for the Bento runtime."
  value       = local.service_account_email
}

output "service_account_id" {
  description = "Plan-time deterministic service account ID (<= 30 chars) for the Bento runtime."
  value       = local.service_account_id
}

output "config_secret_id" {
  description = "Port-scoped Secret Manager secret ID backing /etc/bento/config.yaml."
  value       = google_secret_manager_secret.bento_config.secret_id
}

output "clean_topic_id" {
  description = "The Pub/Sub Clean topic resource ID for validated records."
  value       = var.clean_topic_name == "" ? google_pubsub_topic.clean[0].id : "projects/${var.project_id}/topics/${local.clean_topic_name}"
}

output "dlq_topic_id" {
  description = "The Pub/Sub DLQ topic resource ID for quarantined/errored records."
  value       = var.dlq_topic_name == "" ? google_pubsub_topic.dlq[0].id : "projects/${var.project_id}/topics/${local.dlq_topic_name}"
}
