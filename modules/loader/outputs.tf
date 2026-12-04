output "service_url" {
  description = "The URL of the Loader service"
  value       = google_cloud_run_v2_service.loader.uri
}

output "service_account_email" {
  description = "The service account email for the Loader"
  value       = google_service_account.loader_sa.email
}

output "landing_bucket_name" {
  description = "The name of the managed GCS landing bucket when create_landing_bucket is true, or null otherwise."
  value       = var.create_landing_bucket ? google_storage_bucket.landing[0].name : null
}

output "effective_bucket_name" {
  description = "The effective GCS landing bucket name wired to Loader IAM, notifications, and default ALLOWED_GCS_BUCKETS."
  value       = local.effective_bucket_name
}
