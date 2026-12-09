locals {
  normalized_authorized_invokers = toset(compact([
    for m in var.authorized_invokers : trimspace(m)
  ]))
}

resource "google_service_account" "bento" {
  account_id   = local.service_account_id
  display_name = "Bento Ingress Service Account for ${var.product_slug} (${var.port_name})"
  project      = var.project_id
}

# Least-privilege Secret Manager IAM: port-scoped /etc/bento/config.yaml secret
resource "google_secret_manager_secret_iam_member" "bento_config_accessor" {
  project   = var.project_id
  secret_id = google_secret_manager_secret.bento_config.secret_id
  role      = "roles/secretmanager.secretAccessor"
  member    = "serviceAccount:${local.service_account_email}"

  depends_on = [google_service_account.bento]
}

# Least-privilege Secret Manager IAM: conditional transport secret (stripped of /versions/...)
resource "google_secret_manager_secret_iam_member" "webhook_secret_accessor" {
  count     = local.binds_credentials_secret ? 1 : 0
  project   = var.project_id
  secret_id = local.credentials_secret_iam_id
  role      = "roles/secretmanager.secretAccessor"
  member    = "serviceAccount:${local.service_account_email}"

  depends_on = [google_service_account.bento]
}

# Least-privilege Pub/Sub publisher IAM for Clean and DLQ topics
resource "google_pubsub_topic_iam_member" "bento_clean_publisher" {
  project = var.project_id
  topic   = local.clean_topic_name
  role    = "roles/pubsub.publisher"
  member  = "serviceAccount:${local.service_account_email}"

  depends_on = [
    google_service_account.bento,
    google_pubsub_topic.clean,
  ]
}

resource "google_pubsub_topic_iam_member" "bento_dlq_publisher" {
  project = var.project_id
  topic   = local.dlq_topic_name
  role    = "roles/pubsub.publisher"
  member  = "serviceAccount:${local.service_account_email}"

  depends_on = [
    google_service_account.bento,
    google_pubsub_topic.dlq,
  ]
}

# Least-privilege Pub/Sub subscriber IAM when source is bento://pubsub
resource "google_pubsub_subscription_iam_member" "bento_pubsub_subscriber" {
  count        = local.is_pubsub && local.pubsub_subscription_name != "" ? 1 : 0
  project      = var.project_id
  subscription = local.pubsub_subscription_name
  role         = "roles/pubsub.subscriber"
  member       = "serviceAccount:${local.service_account_email}"

  depends_on = [google_service_account.bento]
}

# Least-privilege GCS bucket IAM when source is bento://gcs
resource "google_storage_bucket_iam_member" "bento_gcs_accessor" {
  count  = local.is_gcs && local.gcs_bucket_name != "" ? 1 : 0
  bucket = local.gcs_bucket_name
  role   = var.delete_on_finish ? "roles/storage.objectAdmin" : "roles/storage.objectViewer"
  member = "serviceAccount:${local.service_account_email}"

  depends_on = [google_service_account.bento]
}

# Cloud Run invoker IAM: public only for webhook and browser ports when allow_unauthenticated_webhook = true and no explicit authorized_invokers
resource "google_cloud_run_v2_service_iam_member" "webhook_public_invoker" {
  count    = (local.is_webhook || local.is_browser) && var.allow_unauthenticated_webhook && length(local.normalized_authorized_invokers) == 0 ? 1 : 0
  project  = var.project_id
  location = var.region
  name     = google_cloud_run_v2_service.bento.name
  role     = "roles/run.invoker"
  member   = "allUsers"
}

resource "google_cloud_run_v2_service_iam_member" "authorized_invokers" {
  for_each = local.normalized_authorized_invokers
  project  = var.project_id
  location = var.region
  name     = google_cloud_run_v2_service.bento.name
  role     = "roles/run.invoker"
  member   = each.value
}

# Observability runtime permissions (logging and metrics only)
resource "google_project_iam_member" "bento_logging" {
  project = var.project_id
  role    = "roles/logging.logWriter"
  member  = "serviceAccount:${local.service_account_email}"

  depends_on = [google_service_account.bento]
}

resource "google_project_iam_member" "bento_monitoring" {
  project = var.project_id
  role    = "roles/monitoring.metricWriter"
  member  = "serviceAccount:${local.service_account_email}"

  depends_on = [google_service_account.bento]
}
