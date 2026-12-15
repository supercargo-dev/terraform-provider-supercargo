data "google_project" "current" {
  project_id = var.project_id
}

data "supercargo_shared_plane_products" "this" {
  count              = var.products == null ? 1 : 0
  domain             = var.domain
  provisioning_state = var.provisioning_state
  project_id         = var.project_id
}

locals {
  candidate_push_sa_id  = "sc-push-${var.domain}"
  push_invoker_sa_id    = length(local.candidate_push_sa_id) <= 30 ? local.candidate_push_sa_id : "${regexreplace(substr(local.candidate_push_sa_id, 0, 23), "-+$", "")}-${substr(sha256(local.candidate_push_sa_id), 0, 6)}"
  push_invoker_sa_email = "${local.push_invoker_sa_id}@${var.project_id}.iam.gserviceaccount.com"
  pubsub_service_agent  = "serviceAccount:service-${data.google_project.current.number}@gcp-sa-pubsub.iam.gserviceaccount.com"
  bigquery_location     = var.bigquery_location != "" ? var.bigquery_location : var.region
  gateway_audience      = var.gateway_audience != "" ? trimspace(split(",", var.gateway_audience)[0]) : var.shared_gateway_uri
  push_endpoint         = "${trimsuffix(var.shared_gateway_uri, "/")}/${trimprefix(var.pubsub_push_path, "/")}"
  resolved_products     = var.products != null ? var.products : (length(data.supercargo_shared_plane_products.this) > 0 ? data.supercargo_shared_plane_products.this[0].products : [])

  internal_datasets = {
    for slug, _ in { for p in local.resolved_products : p.slug => p... } : slug => {
      slug       = slug
      dataset_id = "${replace(slug, "-", "_")}_internal"
    }
  }

  internal_table_entries = flatten([
    for p in local.resolved_products : [
      for t in p.internal_tables : {
        key             = "${p.slug}|${t.input_port_name}|${t.table_id}"
        product_slug    = p.slug
        input_port_name = t.input_port_name
        contract_urn    = t.contract_urn
        record_name     = t.record_name
        dataset_id      = try(t.dataset_id, "") != "" ? t.dataset_id : "${replace(p.slug, "-", "_")}_internal"
        table_id        = t.table_id
        bq_schema_json  = t.bq_schema_json
        raw_sub_name    = "clean-bq-${var.domain}-${replace(p.slug, "_", "-")}-${replace(t.input_port_name, "_", "-")}-${replace(t.table_id, "_", "-")}"
      }
    ]
  ])

  internal_tables = {
    for entry in local.internal_table_entries : entry.key => merge(entry, {
      subscription_name = length(entry.raw_sub_name) <= 255 ? entry.raw_sub_name : "${regexreplace(substr(entry.raw_sub_name, 0, 248), "-+$", "")}-${substr(sha256(entry.raw_sub_name), 0, 6)}"
    })
  }
}

resource "google_pubsub_topic" "raw" {
  name    = "raw-shared-${var.domain}"
  project = var.project_id
  labels  = var.labels
}

resource "google_service_account" "push_invoker" {
  account_id   = local.push_invoker_sa_id
  display_name = "Supercargo Shared Push Invoker (${var.domain})"
  project      = var.project_id
}

resource "google_cloud_run_v2_service_iam_member" "shared_gateway_invoker" {
  project    = var.project_id
  location   = var.region
  name       = var.shared_gateway_service_name
  role       = "roles/run.invoker"
  member     = "serviceAccount:${local.push_invoker_sa_email}"
  depends_on = [google_service_account.push_invoker]
}

resource "google_service_account_iam_member" "push_invoker_token_creator" {
  service_account_id = "projects/${var.project_id}/serviceAccounts/${local.push_invoker_sa_email}"
  role               = "roles/iam.serviceAccountTokenCreator"
  member             = local.pubsub_service_agent
  depends_on         = [google_service_account.push_invoker]
}

resource "google_pubsub_subscription" "raw_push" {
  name    = "raw-shared-${var.domain}-push"
  topic   = google_pubsub_topic.raw.name
  project = var.project_id
  labels  = var.labels

  ack_deadline_seconds       = var.pubsub_ack_deadline_seconds
  message_retention_duration = var.pubsub_message_retention_duration

  expiration_policy {
    ttl = ""
  }

  push_config {
    push_endpoint = local.push_endpoint
    oidc_token {
      service_account_email = local.push_invoker_sa_email
      audience              = local.gateway_audience
    }
  }

  retry_policy {
    minimum_backoff = var.pubsub_minimum_backoff
    maximum_backoff = var.pubsub_maximum_backoff
  }

  dead_letter_policy {
    dead_letter_topic     = "projects/${var.project_id}/topics/${var.dlq_topic_name}"
    max_delivery_attempts = var.pubsub_max_delivery_attempts
  }

  depends_on = [
    google_cloud_run_v2_service_iam_member.shared_gateway_invoker,
    google_service_account_iam_member.push_invoker_token_creator,
  ]
}

resource "google_pubsub_subscription_iam_member" "pubsub_raw_dlq_subscriber" {
  project      = var.project_id
  subscription = google_pubsub_subscription.raw_push.name
  role         = "roles/pubsub.subscriber"
  member       = local.pubsub_service_agent
}

resource "google_bigquery_table" "dlq" {
  project                  = var.project_id
  dataset_id               = var.dlq_dataset_id
  table_id                 = var.domain
  deletion_protection      = var.bigquery_deletion_protection
  require_partition_filter = true
  clustering               = ["contract_urn", "error_code"]
  labels                   = var.labels

  time_partitioning {
    type          = "DAY"
    field         = "publish_time"
    expiration_ms = var.dlq_partition_expiration_ms
  }

  schema = jsonencode([
    {
      name = "subscription_name"
      type = "STRING"
      mode = "NULLABLE"
    },
    {
      name = "message_id"
      type = "STRING"
      mode = "NULLABLE"
    },
    {
      name = "publish_time"
      type = "TIMESTAMP"
      mode = "NULLABLE"
    },
    {
      name = "attributes"
      type = "STRING"
      mode = "NULLABLE"
    },
    {
      name = "contract_urn"
      type = "STRING"
      mode = "NULLABLE"
    },
    {
      name = "urn"
      type = "STRING"
      mode = "NULLABLE"
    },
    {
      name = "error_code"
      type = "STRING"
      mode = "NULLABLE"
    },
    {
      name = "error_detail"
      type = "STRING"
      mode = "NULLABLE"
    },
    {
      name = "original_payload"
      type = "STRING"
      mode = "NULLABLE"
    },
    {
      name = "traceparent"
      type = "STRING"
      mode = "NULLABLE"
    },
    {
      name = "trace_id"
      type = "STRING"
      mode = "NULLABLE"
    },
  ])
}

resource "google_pubsub_subscription" "dlq_bq" {
  name                       = "dlq-bq-${var.domain}"
  topic                      = "projects/${var.project_id}/topics/${var.dlq_topic_name}"
  project                    = var.project_id
  labels                     = var.labels
  message_retention_duration = var.pubsub_message_retention_duration

  expiration_policy {
    ttl = ""
  }

  filter = "attributes.domain = \"${var.domain}\""

  bigquery_config {
    table               = "${var.project_id}.${var.dlq_dataset_id}.${google_bigquery_table.dlq.table_id}"
    use_topic_schema    = false
    use_table_schema    = true
    write_metadata      = true
    drop_unknown_fields = true
  }

  retry_policy {
    minimum_backoff = var.pubsub_minimum_backoff
    maximum_backoff = var.pubsub_maximum_backoff
  }
}

resource "google_bigquery_dataset" "internal" {
  for_each                   = local.internal_datasets
  dataset_id                 = each.value.dataset_id
  project                    = var.project_id
  location                   = local.bigquery_location
  delete_contents_on_destroy = !var.bigquery_deletion_protection
  labels                     = var.labels
}

resource "google_bigquery_dataset_iam_member" "pubsub_bq_writer" {
  for_each   = local.internal_datasets
  project    = var.project_id
  dataset_id = google_bigquery_dataset.internal[each.key].dataset_id
  role       = "roles/bigquery.dataEditor"
  member     = local.pubsub_service_agent
}

resource "google_bigquery_dataset_iam_member" "pubsub_bq_metadata" {
  for_each   = local.internal_datasets
  project    = var.project_id
  dataset_id = google_bigquery_dataset.internal[each.key].dataset_id
  role       = "roles/bigquery.metadataViewer"
  member     = local.pubsub_service_agent
}

resource "google_bigquery_table" "internal" {
  for_each            = local.internal_tables
  project             = var.project_id
  dataset_id          = google_bigquery_dataset.internal[each.value.product_slug].dataset_id
  table_id            = each.value.table_id
  deletion_protection = var.bigquery_deletion_protection
  labels              = var.labels
  schema              = each.value.bq_schema_json
}

resource "google_pubsub_subscription" "clean_bq" {
  for_each                   = local.internal_tables
  name                       = each.value.subscription_name
  topic                      = "projects/${var.project_id}/topics/${var.clean_topic_name}"
  project                    = var.project_id
  labels                     = var.labels
  message_retention_duration = var.pubsub_message_retention_duration

  expiration_policy {
    ttl = ""
  }

  filter = "attributes.domain = \"${var.domain}\" AND attributes.product_slug = \"${each.value.product_slug}\" AND attributes.data_contract_id = \"${each.value.contract_urn}\""

  bigquery_config {
    table               = "${var.project_id}.${google_bigquery_table.internal[each.key].dataset_id}.${google_bigquery_table.internal[each.key].table_id}"
    use_topic_schema    = false
    use_table_schema    = var.bigquery_use_table_schema
    write_metadata      = false
    drop_unknown_fields = true
  }

  dead_letter_policy {
    dead_letter_topic     = "projects/${var.project_id}/topics/${var.dlq_topic_name}"
    max_delivery_attempts = var.pubsub_max_delivery_attempts
  }

  retry_policy {
    minimum_backoff = var.pubsub_minimum_backoff
    maximum_backoff = var.pubsub_maximum_backoff
  }

  depends_on = [
    google_bigquery_dataset_iam_member.pubsub_bq_writer,
    google_bigquery_dataset_iam_member.pubsub_bq_metadata,
    google_bigquery_table.internal,
  ]
}

resource "google_pubsub_subscription_iam_member" "pubsub_clean_bq_dlq_subscriber" {
  for_each     = local.internal_tables
  project      = var.project_id
  subscription = google_pubsub_subscription.clean_bq[each.key].name
  role         = "roles/pubsub.subscriber"
  member       = local.pubsub_service_agent
}
