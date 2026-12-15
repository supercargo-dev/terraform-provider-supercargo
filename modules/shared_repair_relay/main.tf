locals {
  candidate_push_sa_id           = "sc-push-${var.domain}"
  computed_push_invoker_sa_id    = length(local.candidate_push_sa_id) <= 30 ? local.candidate_push_sa_id : "${regexreplace(substr(local.candidate_push_sa_id, 0, 23), "-+$", "")}-${substr(sha256(local.candidate_push_sa_id), 0, 6)}"
  computed_push_invoker_sa_email = "${local.computed_push_invoker_sa_id}@${var.project_id}.iam.gserviceaccount.com"
  push_invoker_sa_email          = trimspace(var.push_invoker_sa_email) != "" ? trimspace(var.push_invoker_sa_email) : local.computed_push_invoker_sa_email
  push_invoker_sa_id             = split("@", local.push_invoker_sa_email)[0]
  gateway_audience               = trimspace(var.shared_gateway_audience) != "" ? trimspace(var.shared_gateway_audience) : var.shared_gateway_url
  service_name                   = trimspace(var.service_name) != "" ? trimspace(var.service_name) : trimsuffix(substr("sc-repair-relay-${var.domain}", 0, 63), "-")
}

resource "google_service_account" "push_invoker" {
  count        = var.create_push_invoker_sa ? 1 : 0
  account_id   = local.computed_push_invoker_sa_id
  display_name = "Supercargo Shared Push Invoker (${var.domain})"
  project      = var.project_id
}

resource "google_storage_bucket_iam_member" "repair_domain_viewer" {
  bucket     = var.repair_bucket
  role       = "roles/storage.objectViewer"
  member     = "serviceAccount:${local.push_invoker_sa_email}"
  depends_on = [google_service_account.push_invoker]

  condition {
    title       = "domain_prefix_only_${var.domain}"
    description = "Restricts repair relay GCS reads and prefix listings to objects under ${var.domain}/."
    expression  = "resource.name.startsWith(\"projects/_/buckets/${var.repair_bucket}/objects/${var.domain}/\") || (resource.type == \"storage.googleapis.com/Bucket\" && api.getAttribute(\"storage.googleapis.com/objectListPrefix\", \"\").startsWith(\"${var.domain}/\"))"
  }
}

resource "google_cloud_run_v2_service" "repair_relay" {
  name                = local.service_name
  location            = var.region
  project             = var.project_id
  ingress             = var.ingress_type
  deletion_protection = var.deletion_protection
  labels              = var.labels

  scaling {
    min_instance_count = 0
    max_instance_count = var.max_instances
  }

  depends_on = [
    google_service_account.push_invoker,
    google_storage_bucket_iam_member.repair_domain_viewer,
  ]

  template {
    service_account = local.push_invoker_sa_email
    labels          = var.labels

    scaling {
      min_instance_count = 0
      max_instance_count = var.max_instances
    }

    containers {
      image = var.image
      args  = ["-c", var.bento_config_path]

      ports {
        container_port = 8080
      }

      resources {
        cpu_idle = true
        limits = {
          cpu    = var.container_cpu
          memory = var.container_memory
        }
      }

      env {
        name  = "ALLOWED_DOMAIN"
        value = var.domain
      }

      env {
        name  = "SHARED_GATEWAY_URL"
        value = var.shared_gateway_url
      }

      env {
        name  = "REPAIR_BUCKET"
        value = var.repair_bucket
      }

      env {
        name  = "SHARED_GATEWAY_AUDIENCE"
        value = local.gateway_audience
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

  lifecycle {
    precondition {
      condition     = !(var.create_push_invoker_sa && trimspace(var.push_invoker_sa_email) != "")
      error_message = "create_push_invoker_sa cannot be true when push_invoker_sa_email is explicitly supplied."
    }
  }
}

resource "google_cloud_run_v2_service_iam_member" "authorized_invokers" {
  for_each = toset(var.authorized_invokers)
  project  = var.project_id
  location = var.region
  name     = google_cloud_run_v2_service.repair_relay.name
  role     = "roles/run.invoker"
  member   = each.value
}
