data "google_project" "current" {
  project_id = var.project_id
}

resource "google_project_service" "apis" {
  for_each = var.enable_apis ? toset([
    "run.googleapis.com",
    "pubsub.googleapis.com",
    "bigquery.googleapis.com",
    "storage.googleapis.com",
    "cloudkms.googleapis.com",
    "iam.googleapis.com",
  ]) : toset([])

  project            = var.project_id
  service            = each.key
  disable_on_destroy = false
}

locals {
  service_account_id    = var.service_account_id != "" ? var.service_account_id : "gateway-shared"
  service_account_email = "${local.service_account_id}@${var.project_id}.iam.gserviceaccount.com"
  pubsub_service_agent  = "serviceAccount:service-${data.google_project.current.number}@gcp-sa-pubsub.iam.gserviceaccount.com"
  bigquery_location     = var.bigquery_location != "" ? var.bigquery_location : var.region
  repair_bucket_name    = var.repair_bucket_name != "" ? var.repair_bucket_name : "${var.project_id}-sc-repair"
  master_key_uri        = startswith(var.master_key_uri, "gcp-kms://") ? var.master_key_uri : "gcp-kms://${var.master_key_uri}"

  dlq_all_columns = "subscription_name, message_id, publish_time, attributes, contract_urn, urn, error_code, error_detail, original_payload, traceparent, trace_id"

  dlq_all_empty_query = <<-SQL
    SELECT
      CAST(NULL AS STRING) AS subscription_name,
      CAST(NULL AS STRING) AS message_id,
      CAST(NULL AS TIMESTAMP) AS publish_time,
      CAST(NULL AS STRING) AS attributes,
      CAST(NULL AS STRING) AS contract_urn,
      CAST(NULL AS STRING) AS urn,
      CAST(NULL AS STRING) AS error_code,
      CAST(NULL AS STRING) AS error_detail,
      CAST(NULL AS STRING) AS original_payload,
      CAST(NULL AS STRING) AS traceparent,
      CAST(NULL AS STRING) AS trace_id
    WHERE FALSE
  SQL

  dlq_all_query = var.dlq_all_use_wildcard ? (
    "SELECT ${local.dlq_all_columns} FROM `${var.project_id}.${var.dlq_dataset_id}.*` WHERE _TABLE_SUFFIX != 'dlq_all'"
    ) : (
    length(var.dlq_domains) > 0 ? join("\nUNION ALL\n", [
      for d in var.dlq_domains : "SELECT ${local.dlq_all_columns} FROM `${var.project_id}.${var.dlq_dataset_id}.${d}`"
    ]) : local.dlq_all_empty_query
  )
}

resource "google_service_account" "shared_gateway" {
  count        = var.create_service_account ? 1 : 0
  account_id   = local.service_account_id
  display_name = "Supercargo Shared Gateway Service Account"
  project      = var.project_id
  depends_on   = [google_project_service.apis]
}

resource "google_pubsub_topic" "clean_shared" {
  name       = var.clean_topic_name
  project    = var.project_id
  labels     = var.labels
  depends_on = [google_project_service.apis]
}

resource "google_pubsub_topic" "dlq_shared" {
  name       = var.dlq_topic_name
  project    = var.project_id
  labels     = var.labels
  depends_on = [google_project_service.apis]
}

resource "google_pubsub_topic_iam_member" "shared_gateway_publisher_clean" {
  project    = var.project_id
  topic      = google_pubsub_topic.clean_shared.name
  role       = "roles/pubsub.publisher"
  member     = "serviceAccount:${local.service_account_email}"
  depends_on = [google_service_account.shared_gateway]
}

resource "google_pubsub_topic_iam_member" "shared_gateway_publisher_dlq" {
  project    = var.project_id
  topic      = google_pubsub_topic.dlq_shared.name
  role       = "roles/pubsub.publisher"
  member     = "serviceAccount:${local.service_account_email}"
  depends_on = [google_service_account.shared_gateway]
}

# Shared Pub/Sub service agent DLQ publisher binding lives centrally in shared_data_plane
# so destroying a single domain stack never revokes DLQ publishing for sibling domains.
resource "google_pubsub_topic_iam_member" "pubsub_dlq_publisher" {
  project = var.project_id
  topic   = google_pubsub_topic.dlq_shared.name
  role    = "roles/pubsub.publisher"
  member  = local.pubsub_service_agent
}

resource "google_cloud_run_v2_service" "shared_gateway" {
  name                = var.service_name
  location            = var.region
  project             = var.project_id
  ingress             = var.ingress_type
  custom_audiences    = var.custom_audiences
  deletion_protection = false
  labels              = var.labels

  depends_on = [
    google_project_service.apis,
    google_service_account.shared_gateway,
    google_pubsub_topic_iam_member.shared_gateway_publisher_clean,
    google_pubsub_topic_iam_member.shared_gateway_publisher_dlq,
  ]

  template {
    service_account = local.service_account_email
    labels          = var.labels

    scaling {
      min_instance_count = 0
      max_instance_count = var.max_instances
    }

    containers {
      image = var.image

      env {
        name  = "GOOGLE_CLOUD_PROJECT"
        value = var.project_id
      }

      env {
        name  = "HUB_ADDRESS"
        value = var.hub_address
      }

      env {
        name  = "VAULT_ADDRESS"
        value = var.vault_address
      }

      env {
        name  = "MASTER_KEY_URI"
        value = local.master_key_uri
      }

      env {
        name  = "SHARED_CLEAN_TOPIC"
        value = var.clean_topic_name
      }

      env {
        name  = "SHARED_DLQ_TOPIC"
        value = var.dlq_topic_name
      }

      env {
        name  = "MAX_INFLIGHT_PER_DOMAIN"
        value = tostring(var.max_inflight_per_domain)
      }

      env {
        name  = "AUTH_ENFORCE"
        value = var.auth_enforce ? "true" : "false"
      }

      env {
        name  = "GATEWAY_AUDIENCE"
        value = var.gateway_audience
      }

      env {
        name  = "HUB_OIDC_AUDIENCE"
        value = var.hub_oidc_audience != "" ? var.hub_oidc_audience : var.hub_address
      }

      env {
        name  = "VAULT_OIDC_AUDIENCE"
        value = var.vault_oidc_audience != "" ? var.vault_oidc_audience : var.vault_address
      }

      resources {
        cpu_idle = true
        limits = {
          memory = var.container_memory
          cpu    = var.container_cpu
        }
      }

      ports {
        container_port = 8080
        name           = "h2c"
      }

      startup_probe {
        http_get {
          path = "/healthz"
          port = 8080
        }
        initial_delay_seconds = 0
        period_seconds        = 5
        timeout_seconds       = 2
        failure_threshold     = 12
      }

      liveness_probe {
        http_get {
          path = "/healthz"
          port = 8080
        }
        period_seconds    = 10
        timeout_seconds   = 2
        failure_threshold = 3
      }
    }
  }

  traffic {
    type    = "TRAFFIC_TARGET_ALLOCATION_TYPE_LATEST"
    percent = 100
  }
}

resource "google_bigquery_dataset" "dlq" {
  dataset_id                 = var.dlq_dataset_id
  project                    = var.project_id
  location                   = local.bigquery_location
  friendly_name              = "Supercargo Shared Dead-Letter Queue"
  delete_contents_on_destroy = !var.bigquery_deletion_protection
  labels                     = var.labels
  depends_on                 = [google_project_service.apis]
}

resource "google_bigquery_dataset_iam_member" "pubsub_dlq_bq_writer" {
  project    = var.project_id
  dataset_id = google_bigquery_dataset.dlq.dataset_id
  role       = "roles/bigquery.dataEditor"
  member     = local.pubsub_service_agent
}

resource "google_bigquery_dataset_iam_member" "pubsub_dlq_bq_metadata" {
  project    = var.project_id
  dataset_id = google_bigquery_dataset.dlq.dataset_id
  role       = "roles/bigquery.metadataViewer"
  member     = local.pubsub_service_agent
}

resource "google_bigquery_table" "dlq_all" {
  project             = var.project_id
  dataset_id          = google_bigquery_dataset.dlq.dataset_id
  table_id            = "dlq_all"
  deletion_protection = var.bigquery_deletion_protection
  labels              = var.labels

  view {
    query          = local.dlq_all_query
    use_legacy_sql = false
  }
}

resource "google_storage_bucket" "repair" {
  name                        = local.repair_bucket_name
  project                     = var.project_id
  location                    = var.region
  uniform_bucket_level_access = true
  public_access_prevention    = "enforced"
  force_destroy               = var.repair_bucket_force_destroy
  labels                      = var.labels
  depends_on                  = [google_project_service.apis]

  lifecycle_rule {
    condition {
      age = var.repair_bucket_retention_days
    }
    action {
      type = "Delete"
    }
  }
}
