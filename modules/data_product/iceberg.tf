locals {
  iceberg_input_ports = {
    for k, v in local.internal_input_tables : k => v
    if lookup(v, "storage_format", "native") == "iceberg"
  }

  iceberg_output_tables = {
    for k, v in try(data.supercargo_data_product.this.outputs, {}) : k => v
    if lookup(v, "materialization", "view") == "table" && lookup(v, "storage_format", "native") == "iceberg"
  }

  iceberg_ports = merge(
    {
      for k, v in local.iceberg_input_ports : "input::${k}" => v
    },
    {
      for k, v in local.iceberg_output_tables : "output::${k}" => v
    }
  )

  iceberg_buckets = {
    for bucket, items in {
      for k, v in local.iceberg_ports : v.iceberg_bucket => {
        bucket = v.iceberg_bucket
      }...
      if trimspace(lookup(v, "iceberg_bucket", "")) != ""
    } : bucket => items[0]
  }

  iceberg_connections = {
    for conn_id, items in {
      for k, v in local.iceberg_ports : v.connection_id => {
        connection_id       = v.connection_id
        connection_short_id = v.connection_short_id
        connection_project  = v.connection_project
        connection_location = v.connection_location
      }...
      if trimspace(lookup(v, "connection_id", "")) != ""
    } : conn_id => items[0]
  }

  iceberg_bucket_connection_pairs = {
    for pair_key, items in {
      for k, v in local.iceberg_ports : "${v.iceberg_bucket}::${v.connection_id}" => {
        bucket        = v.iceberg_bucket
        connection_id = v.connection_id
      }...
      if trimspace(lookup(v, "iceberg_bucket", "")) != "" && trimspace(lookup(v, "connection_id", "")) != ""
    } : pair_key => items[0]
  }
}

resource "google_storage_bucket" "iceberg" {
  for_each                    = var.manage_iceberg_buckets ? local.iceberg_buckets : {}
  name                        = each.value.bucket
  location                    = var.region
  project                     = var.project_id
  uniform_bucket_level_access = true
  public_access_prevention    = "enforced"
  force_destroy               = false
  labels                      = local.finops_labels

  versioning {
    enabled = true
  }

  lifecycle_rule {
    condition {
      with_state         = "ARCHIVED"
      age                = var.iceberg_archived_retention_days
      num_newer_versions = 5
    }
    action {
      type = "Delete"
    }
  }
}

resource "google_bigquery_connection" "iceberg" {
  for_each      = var.manage_iceberg_connections ? local.iceberg_connections : {}
  connection_id = each.value.connection_short_id
  location      = each.value.connection_location
  project       = each.value.connection_project
  friendly_name = "Supercargo BigLake Iceberg connection (${each.value.connection_short_id})"

  cloud_resource {}

  lifecycle {
    precondition {
      condition     = each.value.connection_project == var.project_id
      error_message = "Managed BigLake connection '${each.value.connection_id}' targets project '${each.value.connection_project}', which differs from var.project_id ('${var.project_id}'). Either set manage_iceberg_connections = false for brownfield connections or align connection_id project with var.project_id."
    }
    precondition {
      condition     = each.value.connection_location == var.region
      error_message = "Managed BigLake connection '${each.value.connection_id}' targets location '${each.value.connection_location}', which differs from var.region ('${var.region}'). Either set manage_iceberg_connections = false for brownfield connections or align connection_id location with var.region."
    }
  }
}

resource "google_storage_bucket_iam_member" "iceberg_connection_storage" {
  for_each = var.manage_iceberg_connections ? local.iceberg_bucket_connection_pairs : {}
  bucket   = var.manage_iceberg_buckets ? google_storage_bucket.iceberg[each.value.bucket].name : each.value.bucket
  role     = "roles/storage.objectAdmin"
  member   = "serviceAccount:${google_bigquery_connection.iceberg[each.value.connection_id].cloud_resource[0].service_account_id}"
}

resource "google_bigquery_table" "iceberg_output_tables" {
  for_each            = local.iceberg_output_tables
  project             = var.project_id
  dataset_id          = google_bigquery_dataset.public.dataset_id
  table_id            = each.value.name
  deletion_protection = var.bigquery_deletion_protection
  schema              = each.value.schema_json
  labels              = local.finops_labels

  biglake_configuration {
    connection_id = var.manage_iceberg_connections ? google_bigquery_connection.iceberg[each.value.connection_id].name : each.value.connection_id
    file_format   = "PARQUET"
    table_format  = "ICEBERG"
    storage_uri   = each.value.storage_uri
  }

  depends_on = [
    google_storage_bucket.iceberg,
    google_storage_bucket_iam_member.iceberg_connection_storage,
  ]
}
