locals {
  product_slug_clean = trimsuffix(replace(replace(lower(var.product_slug), "_", "-"), "/[^a-z0-9-]/", "-"), "-")
  port_slug          = trimsuffix(replace(replace(lower(var.port_name), "_", "-"), "/[^a-z0-9-]/", "-"), "-")
  name_suffix_part   = var.name_suffix != "" ? "-${trimsuffix(replace(replace(lower(var.name_suffix), "_", "-"), "/[^a-z0-9-]/", "-"), "-")}" : ""

  # Service name follows sc-bento-<slug>-<port> for Hub MonitoringEventConsumer fallback attribution
  raw_service_name = "sc-bento-${local.product_slug_clean}-${local.port_slug}${local.name_suffix_part}"
  service_name     = trimsuffix(substr(local.raw_service_name, 0, 63), "-")

  # Plan-time deterministic SA identity with 30-char MD5 truncation
  candidate_sa          = var.service_account_id != "" ? var.service_account_id : "bento-${local.product_slug_clean}-${local.port_slug}${local.name_suffix_part}"
  service_account_id    = length(local.candidate_sa) <= 30 ? local.candidate_sa : "${substr(regexreplace(substr(local.candidate_sa, 0, 23), "-+$", ""), 0, 23)}-${substr(md5(local.candidate_sa), 0, 6)}"
  service_account_email = "${local.service_account_id}@${var.project_id}.iam.gserviceaccount.com"

  # Port-scoped Secret Manager secret name for /etc/bento/config.yaml
  raw_config_secret_name   = "sc-bento-cfg-${local.product_slug_clean}-${local.port_slug}${local.name_suffix_part}"
  bento_config_secret_name = trimsuffix(substr(local.raw_config_secret_name, 0, 255), "-")

  # Source kind classification
  is_webhook      = startswith(var.source_uri, "bento://webhook")
  is_browser      = startswith(var.source_uri, "bento://browser")
  is_kafka        = startswith(var.source_uri, "bento://kafka")
  is_sftp         = startswith(var.source_uri, "bento://sftp")
  is_gcs          = startswith(var.source_uri, "bento://gcs")
  is_pubsub       = startswith(var.source_uri, "bento://pubsub")
  ingress_traffic = var.ingress_traffic != "" ? var.ingress_traffic : ((local.is_webhook || local.is_browser) ? "INGRESS_TRAFFIC_ALL" : "INGRESS_TRAFFIC_INTERNAL_ONLY")

  # Transport normalization, VPC connector, and auth mode classification
  has_vpc_connector      = trimspace(var.vpc_connector_id) != ""
  gcs_bucket_name        = trimsuffix(trimprefix(trimspace(var.gcs_bucket), "gs://"), "/")
  is_kafka_sasl_password = local.is_kafka && contains(["PLAIN", "SCRAM-SHA-256", "SCRAM-SHA-512"], var.kafka_sasl_mechanism)
  is_kafka_sasl_oauth    = local.is_kafka && var.kafka_sasl_mechanism == "OAUTHBEARER"
  is_sftp_password       = local.is_sftp && var.sftp_auth_mode == "password"
  is_sftp_ssh_key        = local.is_sftp && var.sftp_auth_mode == "ssh_key"

  # Conditional transport credentials secret parsing (<secret> or projects/<p>/secrets/<s>[/versions/<ver>])
  has_credentials_secret     = trimspace(var.credentials_secret) != ""
  credentials_secret_parts   = split("/versions/", trimspace(var.credentials_secret))
  credentials_secret_base    = local.credentials_secret_parts[0]
  credentials_secret_version = length(local.credentials_secret_parts) > 1 && trimspace(local.credentials_secret_parts[1]) != "" ? local.credentials_secret_parts[1] : "latest"
  credentials_secret_iam_id  = local.credentials_secret_base

  credentials_secret_env_name = (
    !local.has_credentials_secret ? "" : (
      local.is_webhook ? "BENTO_WEBHOOK_SECRET" : (
        local.is_kafka_sasl_password ? "BENTO_KAFKA_PASSWORD" : (
          local.is_kafka_sasl_oauth ? "BENTO_KAFKA_TOKEN" : (
            local.is_sftp_password ? "BENTO_SFTP_PASSWORD" : ""
          )
        )
      )
    )
  )
  mount_sftp_ssh_key_file  = local.is_sftp_ssh_key && local.has_credentials_secret
  binds_credentials_secret = local.credentials_secret_env_name != "" || local.mount_sftp_ssh_key_file

  # Plan-time deterministic Pub/Sub base topic/subscription names
  clean_topic_name         = var.clean_topic_name != "" ? element(split("/", var.clean_topic_name), length(split("/", var.clean_topic_name)) - 1) : trimsuffix(substr("bento-clean-${local.product_slug_clean}-${local.port_slug}${local.name_suffix_part}", 0, 255), "-")
  dlq_topic_name           = var.dlq_topic_name != "" ? element(split("/", var.dlq_topic_name), length(split("/", var.dlq_topic_name)) - 1) : trimsuffix(substr("bento-dlq-${local.product_slug_clean}-${local.port_slug}${local.name_suffix_part}", 0, 255), "-")
  pubsub_subscription_name = var.pubsub_subscription != "" ? element(split("/", var.pubsub_subscription), length(split("/", var.pubsub_subscription)) - 1) : ""

  # Omit empty optional env vars so Bento config defaults and endpoint validators are not shadowed
  optional_env_vars = {
    for k, v in {
      HUB_ENDPOINT          = trimspace(var.hub_endpoint)
      VAULT_ENDPOINT        = trimspace(var.vault_endpoint)
      DLQ_REPORT_ENDPOINT   = trimspace(var.dlq_report_endpoint)
      VENDOR_DRIFT_ENDPOINT = trimspace(var.vendor_drift_endpoint)
      KAFKA_BROKERS         = local.is_kafka ? trimspace(var.kafka_brokers) : ""
      KAFKA_TOPIC           = local.is_kafka ? trimspace(var.kafka_topic) : ""
      KAFKA_CONSUMER_GROUP  = local.is_kafka ? trimspace(var.kafka_consumer_group) : ""
      KAFKA_TLS_ENABLED     = local.is_kafka ? tostring(var.kafka_tls_enabled) : ""
      KAFKA_SASL_MECHANISM  = (local.is_kafka_sasl_password || local.is_kafka_sasl_oauth) ? trimspace(var.kafka_sasl_mechanism) : ""
      BENTO_KAFKA_USERNAME  = local.is_kafka_sasl_password ? trimspace(var.kafka_sasl_username) : ""
      BENTO_SFTP_ADDRESS    = local.is_sftp ? trimspace(var.sftp_address) : ""
      BENTO_SFTP_USERNAME   = local.is_sftp ? trimspace(var.sftp_username) : ""
      BENTO_SFTP_KEY_PATH   = local.mount_sftp_ssh_key_file ? "/etc/bento-sftp/sftp_key" : ""
      SFTP_WATCH_INTERVAL   = local.is_sftp ? trimspace(var.sftp_watch_interval) : ""
      GCS_BUCKET            = local.is_gcs ? local.gcs_bucket_name : ""
      GCS_PREFIX            = local.is_gcs ? trimspace(var.gcs_prefix) : ""
      GCS_DELETE_ON_FINISH  = local.is_gcs ? tostring(var.delete_on_finish) : ""
      PUBSUB_SUBSCRIPTION   = local.is_pubsub ? trimspace(local.pubsub_subscription_name) : ""
    } : k => v if v != ""
  }
}

resource "google_secret_manager_secret" "bento_config" {
  project   = var.project_id
  secret_id = local.bento_config_secret_name
  labels    = var.labels

  replication {
    auto {}
  }
}

resource "google_secret_manager_secret_version" "bento_config" {
  count       = var.bento_config_yaml != "" ? 1 : 0
  secret      = google_secret_manager_secret.bento_config.id
  secret_data = var.bento_config_yaml
}

resource "google_pubsub_topic" "clean" {
  count   = var.clean_topic_name == "" ? 1 : 0
  project = var.project_id
  name    = local.clean_topic_name
  labels  = var.labels
}

resource "google_pubsub_topic" "dlq" {
  count   = var.dlq_topic_name == "" ? 1 : 0
  project = var.project_id
  name    = local.dlq_topic_name
  labels  = var.labels
}

resource "google_cloud_run_v2_service" "bento" {
  name                = local.service_name
  location            = var.region
  project             = var.project_id
  ingress             = local.ingress_traffic
  deletion_protection = var.deletion_protection
  labels              = var.labels

  scaling {
    min_instance_count = 0
    max_instance_count = var.max_instances
  }

  depends_on = [
    google_service_account.bento,
    google_secret_manager_secret_iam_member.bento_config_accessor,
    google_secret_manager_secret_version.bento_config,
    google_secret_manager_secret_iam_member.webhook_secret_accessor,
    google_storage_bucket_iam_member.bento_gcs_accessor,
    google_pubsub_topic_iam_member.bento_clean_publisher,
    google_pubsub_topic_iam_member.bento_dlq_publisher,
    google_project_iam_member.bento_logging,
    google_project_iam_member.bento_monitoring,
  ]

  template {
    service_account = local.service_account_email
    labels          = var.labels

    scaling {
      min_instance_count = 0
      max_instance_count = var.max_instances
    }

    dynamic "vpc_access" {
      for_each = local.has_vpc_connector ? [trimspace(var.vpc_connector_id)] : []
      content {
        connector = vpc_access.value
        egress    = var.vpc_egress
      }
    }

    volumes {
      name = "bento-config"
      secret {
        secret = google_secret_manager_secret.bento_config.secret_id
        items {
          path    = "config.yaml"
          version = "latest"
        }
      }
    }

    dynamic "volumes" {
      for_each = local.mount_sftp_ssh_key_file ? [1] : []
      content {
        name = "sftp-key"
        secret {
          secret       = local.credentials_secret_base
          default_mode = 256
          items {
            path    = "sftp_key"
            version = local.credentials_secret_version
          }
        }
      }
    }

    containers {
      image = var.image
      args  = ["-c", "/etc/bento/config.yaml"]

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

      volume_mounts {
        name       = "bento-config"
        mount_path = "/etc/bento"
      }

      dynamic "volume_mounts" {
        for_each = local.mount_sftp_ssh_key_file ? [1] : []
        content {
          name       = "sftp-key"
          mount_path = "/etc/bento-sftp"
        }
      }

      env {
        name  = "GCP_PROJECT_ID"
        value = var.project_id
      }

      env {
        name  = "CLEAN_TOPIC"
        value = local.clean_topic_name
      }

      env {
        name  = "DLQ_TOPIC"
        value = local.dlq_topic_name
      }

      dynamic "env" {
        for_each = local.optional_env_vars
        content {
          name  = env.key
          value = env.value
        }
      }

      dynamic "env" {
        for_each = local.credentials_secret_env_name != "" ? [local.credentials_secret_env_name] : []
        content {
          name = env.value
          value_source {
            secret_key_ref {
              secret  = local.credentials_secret_base
              version = local.credentials_secret_version
            }
          }
        }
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
      client_version,
    ]

    precondition {
      condition     = !local.is_kafka_sasl_password || trimspace(var.kafka_sasl_username) != ""
      error_message = "kafka_sasl_username must be non-empty when source_uri is bento://kafka and kafka_sasl_mechanism is PLAIN, SCRAM-SHA-256, or SCRAM-SHA-512."
    }

    precondition {
      condition     = !(local.is_kafka_sasl_password || local.is_kafka_sasl_oauth || local.is_sftp_password || local.is_sftp_ssh_key) || local.has_credentials_secret
      error_message = "credentials_secret must be set to a GCP Secret Manager secret resource name when Kafka SASL or SFTP authentication (password or ssh_key) is enabled."
    }

    precondition {
      condition     = !(local.is_sftp && local.has_credentials_secret) || trimspace(var.sftp_auth_mode) != ""
      error_message = "sftp_auth_mode must be set to \"password\" or \"ssh_key\" when credentials_secret is provided for bento://sftp."
    }
  }
}
