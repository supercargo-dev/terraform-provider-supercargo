locals {
  vault_audience                   = var.oidc_audience != "" ? var.oidc_audience : "supercargo-vault"
  vault_search_hash_entitlement_id = replace(substr(replace(replace(lower("sc-vault-search-hash${var.name_suffix != "" ? "-${var.name_suffix}" : ""}"), "/[^a-z0-9-]/", "-"), "/-+/", "-"), 0, 63), "/-+$/", "")
}

resource "google_project_service" "vault_apis" {
  for_each = toset([
    "cloudkms.googleapis.com",
    "secretmanager.googleapis.com",
    "pubsub.googleapis.com",
    "monitoring.googleapis.com",
    "logging.googleapis.com",
  ])

  project            = var.project_id
  service            = each.key
  disable_on_destroy = false
}

resource "time_sleep" "wait_for_vault_apis" {
  depends_on      = [google_project_service.vault_apis]
  create_duration = "30s"
}

resource "google_service_account" "vault_sa" {
  account_id   = "vault-sa${var.name_suffix != "" ? "-${var.name_suffix}" : ""}"
  display_name = "Supercargo Vault Service Account"
  project      = var.project_id
  depends_on   = [time_sleep.wait_for_vault_apis]
}

resource "google_secret_manager_secret" "vault_master_key" {
  project   = var.project_id
  secret_id = "supercargo-vault-master-key${var.name_suffix != "" ? "-${var.name_suffix}" : ""}"
  replication {
    auto {}
  }
  depends_on = [time_sleep.wait_for_vault_apis]
}

resource "random_id" "vault_master_key" {
  byte_length = 32
}

resource "google_secret_manager_secret_version" "vault_master_key_data" {
  secret      = google_secret_manager_secret.vault_master_key.id
  secret_data = random_id.vault_master_key.b64_std
}

resource "google_secret_manager_secret_iam_member" "vault_sa_secret_accessor" {
  project   = var.project_id
  secret_id = google_secret_manager_secret.vault_master_key.id
  role      = "roles/secretmanager.secretAccessor"
  member    = "serviceAccount:${google_service_account.vault_sa.email}"
}

resource "google_secret_manager_secret" "global_pepper" {
  project   = var.project_id
  secret_id = "supercargo-vault-global-pepper${var.name_suffix != "" ? "-${var.name_suffix}" : ""}"
  replication {
    auto {}
  }
  depends_on = [time_sleep.wait_for_vault_apis]
}

resource "random_password" "global_pepper" {
  length  = 32
  special = false
}

resource "google_secret_manager_secret_version" "global_pepper_data" {
  secret      = google_secret_manager_secret.global_pepper.id
  secret_data = random_password.global_pepper.result
}

resource "google_secret_manager_secret_iam_member" "vault_sa_pepper_accessor" {
  project   = var.project_id
  secret_id = google_secret_manager_secret.global_pepper.id
  role      = "roles/secretmanager.secretAccessor"
  member    = "serviceAccount:${google_service_account.vault_sa.email}"
}

resource "google_kms_key_ring" "keyring" {
  name     = var.keyring_name
  location = var.region
  project  = var.project_id

  lifecycle {
    prevent_destroy = true
  }

  depends_on = [time_sleep.wait_for_vault_apis]
}

resource "google_kms_crypto_key" "master_key" {
  name            = var.crypto_key_name
  key_ring        = google_kms_key_ring.keyring.id
  rotation_period = var.key_rotation_period
  purpose         = "ENCRYPT_DECRYPT"

  version_template {
    algorithm = "GOOGLE_SYMMETRIC_ENCRYPTION"
  }

  lifecycle {
    prevent_destroy = true
  }
}

resource "google_kms_crypto_key_iam_member" "vault_sa_binding" {
  crypto_key_id = google_kms_crypto_key.master_key.id
  role          = "roles/cloudkms.cryptoKeyEncrypterDecrypter"
  member        = "serviceAccount:${google_service_account.vault_sa.email}"
}

resource "google_kms_crypto_key_iam_member" "gateway_sa_binding" {
  count         = var.create_gateway_bindings && trimspace(var.gateway_service_account_email) != "" ? 1 : 0
  crypto_key_id = google_kms_crypto_key.master_key.id
  role          = "roles/cloudkms.cryptoKeyEncrypterDecrypter"
  member        = "serviceAccount:${trimspace(var.gateway_service_account_email)}"
}

resource "google_project_iam_member" "vault_firestore_user" {
  project = var.project_id
  role    = "roles/datastore.user"
  member  = "serviceAccount:${google_service_account.vault_sa.email}"
}

resource "google_project_iam_member" "vault_logging" {
  project = var.project_id
  role    = "roles/logging.logWriter"
  member  = "serviceAccount:${google_service_account.vault_sa.email}"
}

resource "google_project_iam_member" "vault_monitoring" {
  project = var.project_id
  role    = "roles/monitoring.metricWriter"
  member  = "serviceAccount:${google_service_account.vault_sa.email}"
}

resource "google_service_account_iam_member" "vault_token_creator" {
  service_account_id = google_service_account.vault_sa.name
  role               = "roles/iam.serviceAccountOpenIdTokenCreator"
  member             = "serviceAccount:${google_service_account.vault_sa.email}"
}

resource "google_pubsub_topic_iam_member" "vault_pubsub_publisher" {
  project = var.project_id
  topic   = google_pubsub_topic.key_created.name
  role    = "roles/pubsub.publisher"
  member  = "serviceAccount:${google_service_account.vault_sa.email}"
}

resource "google_pubsub_topic" "key_created" {
  name       = "key-created${var.name_suffix != "" ? "-${var.name_suffix}" : ""}"
  project    = var.project_id
  depends_on = [time_sleep.wait_for_vault_apis]
}

resource "google_cloud_run_v2_service" "vault" {
  provider = google-beta
  name     = "${var.service_name}${var.name_suffix != "" ? "-${var.name_suffix}" : ""}"
  location = var.region
  project  = var.project_id

  launch_stage = "BETA"

  # Production logic: Internal-only ingress (or controlled via variable)
  ingress = var.ingress_type

  custom_audiences = var.custom_audiences

  deletion_protection = false

  depends_on = [
    time_sleep.wait_for_vault_apis,
    google_secret_manager_secret_iam_member.vault_sa_secret_accessor,
    google_secret_manager_secret_iam_member.vault_sa_pepper_accessor,
    google_secret_manager_secret_version.vault_master_key_data,
    google_secret_manager_secret_version.global_pepper_data
  ]

  template {
    service_account = google_service_account.vault_sa.email

    scaling {
      min_instance_count = 0
      max_instance_count = var.max_instances
    }

    containers {
      image = var.image

      resources {
        cpu_idle = true
        limits = {
          cpu    = "1000m"
          memory = "512Mi"
        }
      }

      env {
        name  = "GCP_PROJECT_ID"
        value = var.project_id
      }

      env {
        name  = "GLOBAL_PEPPER_SECRET_ID"
        value = google_secret_manager_secret.global_pepper.secret_id
      }

      env {
        name  = "MASTER_KEY_ID"
        value = google_kms_crypto_key.master_key.id
      }

      env {
        name  = "KEY_CREATED_TOPIC_ID"
        value = google_pubsub_topic.key_created.name
      }

      env {
        name  = "OIDC_AUDIENCE"
        value = local.vault_audience
      }

      env {
        name  = "VAULT_AUDIENCE"
        value = local.vault_audience
      }

      env {
        name  = "SUPERCARGO_TELEMETRY_IDENTITY_SALT"
        value = var.telemetry_identity_salt
      }

      env {
        name  = "VAULT_TELEMETRY_TOPIC_ID"
        value = var.telemetry_topic_id
      }

      env {
        name  = "VAULT_AUTHORIZED_TOKENIZER_SA"
        value = var.authorized_tokenizer_sa != "" ? var.authorized_tokenizer_sa : var.gateway_service_account_email
      }

      env {
        name  = "AUTH_ENFORCE"
        value = var.auth_enforce ? "true" : "false"
      }

      env {
        name  = "FORCE_DEPLOY"
        value = var.force_deploy_trigger
      }

      env {
        name  = "VAULT_ENFORCE_SEARCH_JUSTIFICATION"
        value = var.enforce_search_justification ? "true" : "false"
      }

      env {
        name  = "ENFORCE_SEARCH_JUSTIFICATION"
        value = var.enforce_search_justification ? "true" : "false"
      }

      env {
        name  = "VAULT_SEARCH_HASH_ENFORCE_RBAC"
        value = "true"
      }

      env {
        name  = "VAULT_SEARCH_HASH_ALLOWED_ROLES"
        value = join(",", var.search_hash_allowed_roles)
      }

      env {
        name = "VAULT_MASTER_KEY"
        value_source {
          secret_key_ref {
            secret  = google_secret_manager_secret.vault_master_key.secret_id
            version = "latest"
          }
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

  lifecycle {
    ignore_changes = [
      template[0].containers[0].image,
      client,
      client_version
    ]
  }
}

resource "google_cloud_run_v2_service_iam_member" "gateway_invoker" {
  count    = var.create_gateway_bindings && trimspace(var.gateway_service_account_email) != "" ? 1 : 0
  name     = google_cloud_run_v2_service.vault.name
  location = google_cloud_run_v2_service.vault.location
  project  = google_cloud_run_v2_service.vault.project
  role     = "roles/run.invoker"
  member   = "serviceAccount:${trimspace(var.gateway_service_account_email)}"
}

resource "google_cloud_run_v2_service_iam_member" "additional_invokers" {
  for_each = toset(var.authorized_invokers)
  project  = var.project_id
  location = var.region
  name     = google_cloud_run_v2_service.vault.name
  role     = "roles/run.invoker"
  member   = each.value
}

resource "google_privileged_access_manager_entitlement" "vault_search_hash_jit" {
  for_each = var.enable_search_hash_pam && length(var.search_hash_pam_requesters) > 0 ? toset(["search_hash"]) : toset([])

  parent               = "projects/${var.project_id}"
  location             = var.search_hash_pam_location
  entitlement_id       = local.vault_search_hash_entitlement_id
  max_request_duration = var.search_hash_pam_max_duration

  requester_justification_config {
    unstructured {}
  }

  eligible_users {
    principals = [for m in var.search_hash_pam_requesters : trimspace(m)]
  }

  privileged_access {
    gcp_iam_access {
      resource_type = "cloudresourcemanager.googleapis.com/Project"
      resource      = "//cloudresourcemanager.googleapis.com/projects/${var.project_id}"

      role_bindings {
        role                 = "roles/run.invoker"
        condition_expression = "resource.name == \"projects/${var.project_id}/locations/${var.region}/services/${google_cloud_run_v2_service.vault.name}\""
      }
    }
  }

  approval_workflow {
    manual_approvals {
      require_approver_justification = true
      steps {
        approvals_needed = 1
        approvers {
          principals = [for m in var.search_hash_pam_approvers : trimspace(m)]
        }
      }
    }
  }

  lifecycle {
    precondition {
      condition     = length(var.search_hash_pam_approvers) > 0
      error_message = "var.search_hash_pam_approvers must contain at least one IAM principal (user:, group:, serviceAccount:, domain:) when enable_search_hash_pam is true and search_hash_pam_requesters is non-empty."
    }
  }
}

