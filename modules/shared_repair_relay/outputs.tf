output "service_name" {
  description = "The Cloud Run v2 service name of the domain repair relay."
  value       = google_cloud_run_v2_service.repair_relay.name
}

output "service_id" {
  description = "The Cloud Run v2 resource ID of the domain repair relay."
  value       = google_cloud_run_v2_service.repair_relay.id
}

output "service_url" {
  description = "The HTTPS URI of the domain repair relay Cloud Run v2 service."
  value       = google_cloud_run_v2_service.repair_relay.uri
}

output "service_account_email" {
  description = "The deterministic Push Invoker service account email bound to the repair relay."
  value       = local.push_invoker_sa_email
}

output "service_account_id" {
  description = "The <=30-char Push Invoker service account ID bound to the repair relay."
  value       = local.push_invoker_sa_id
}

output "repair_bucket" {
  description = "The GCS bucket name holding quarantined repair objects."
  value       = var.repair_bucket
}

output "repair_prefix" {
  description = "The domain-scoped GCS object key prefix permitted by IAM condition (<domain>/)."
  value       = "${var.domain}/"
}

output "repair_gs_uri_prefix" {
  description = "The full gs://<repair_bucket>/<domain>/ URI prefix accessible to this repair relay."
  value       = "gs://${var.repair_bucket}/${var.domain}/"
}
