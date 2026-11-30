locals {
  name_suffix_display = var.name_suffix != "" ? " - ${var.name_suffix}" : ""

  # Strictly lowercase GCP-label-safe user_labels (no colons, no asset_urn)
  label_product_slug = trimsuffix(substr(replace(replace(lower(var.product_slug), "_", "-"), "/[^a-z0-9-]/", "-"), 0, 63), "-")
  label_port_name    = trimsuffix(substr(replace(lower(var.port_name), "/[^a-z0-9_-]/", "_"), 0, 63), "_")
  label_environment  = trimsuffix(substr(replace(lower(var.environment), "/[^a-z0-9_-]/", "-"), 0, 63), "-")

  base_user_labels = {
    product_slug = local.label_product_slug
    port_name    = local.label_port_name
    environment  = local.label_environment
  }

  sla_tier_labels = {
    TIER_1 = "Tier 1"
    TIER_2 = "Tier 2"
    TIER_3 = "Tier 3"
  }
  sla_tier_label = lookup(local.sla_tier_labels, var.sla_tier, replace(var.sla_tier, "_", " "))
}

# 1. DLQ Spike Alert (incident_category = "schema")
resource "google_monitoring_alert_policy" "bento_dlq_spike" {
  count        = var.enable_monitoring && var.enable_infrastructure_alerts ? 1 : 0
  project      = var.project_id
  display_name = "[${local.sla_tier_label}] [SCHEMA] Bento DLQ Spike (${var.product_slug} - ${var.port_name})${local.name_suffix_display}"
  combiner     = "OR"
  depends_on = [
    google_cloud_run_v2_service.bento,
    google_pubsub_topic.dlq,
  ]

  user_labels = merge(local.base_user_labels, {
    incident_category = "schema"
  })

  conditions {
    display_name = "Bento DLQ Publish Operations > ${var.dlq_spike_threshold}"
    condition_threshold {
      filter          = "resource.type = \"pubsub_topic\" AND resource.labels.topic_id = \"${local.dlq_topic_name}\" AND metric.type = \"pubsub.googleapis.com/topic/send_message_operation_count\""
      duration        = "0s"
      comparison      = "COMPARISON_GT"
      threshold_value = var.dlq_spike_threshold
      trigger {
        count = 1
      }
      aggregations {
        alignment_period   = "60s"
        per_series_aligner = "ALIGN_DELTA"
      }
    }
  }

  documentation {
    content   = <<-EOT
      ## [SCHEMA] Bento Ingress DLQ Spike (${var.product_slug} / ${var.port_name})
      Records failed schema or contract validation and were quarantined to `${local.dlq_topic_name}`.
      ### Remediation
      Inspect DLQ payloads or Hub vendor drift events, update the input contract or shield mapping, and replay quarantined messages.
      ```bash
      gcloud pubsub topics list --filter="name:${local.dlq_topic_name}" --project=${var.project_id}
      ```
    EOT
    mime_type = "text/markdown"
  }

  notification_channels = var.alert_notification_channels
  alert_strategy {
    auto_close = "604800s"
  }
}

# 2. Cloud Run 5xx Errors Alert (incident_category = "infra")
resource "google_monitoring_alert_policy" "bento_5xx_errors" {
  count        = var.enable_monitoring && var.enable_infrastructure_alerts ? 1 : 0
  project      = var.project_id
  display_name = "[${local.sla_tier_label}] [INFRA] Bento Cloud Run 5xx Errors (${var.product_slug} - ${var.port_name})${local.name_suffix_display}"
  combiner     = "OR"
  depends_on   = [google_cloud_run_v2_service.bento]

  user_labels = merge(local.base_user_labels, {
    incident_category = "infra"
  })

  conditions {
    display_name = "Bento Cloud Run 5xx Rate > 0"
    condition_threshold {
      filter          = "resource.type = \"cloud_run_revision\" AND resource.labels.service_name = \"${google_cloud_run_v2_service.bento.name}\" AND metric.type = \"run.googleapis.com/request_count\" AND metric.label.response_code_class = \"5xx\""
      duration        = "0s"
      comparison      = "COMPARISON_GT"
      threshold_value = 0
      trigger {
        count = 1
      }
      aggregations {
        alignment_period   = "60s"
        per_series_aligner = "ALIGN_RATE"
      }
    }
  }

  documentation {
    content   = <<-EOT
      ## [INFRA] Bento Cloud Run 5xx Errors (${var.product_slug} / ${var.port_name})
      Service `${google_cloud_run_v2_service.bento.name}` returned HTTP 5xx (e.g. fail-closed Vault/PubSub unavailability).
      ### Remediation
      Check Vault/Hub health and Secret Manager access for `${local.service_account_email}`.
      ```bash
      gcloud run services logs read ${google_cloud_run_v2_service.bento.name} --region=${var.region} --project=${var.project_id} --limit=50
      ```
    EOT
    mime_type = "text/markdown"
  }

  notification_channels = var.alert_notification_channels
  alert_strategy {
    auto_close = "604800s"
  }
}

# 3. Webhook 401 HMAC Reject Burst Alert (incident_category = "infra")
resource "google_monitoring_alert_policy" "bento_hmac_reject_burst" {
  count        = var.enable_monitoring && var.enable_infrastructure_alerts && local.is_webhook ? 1 : 0
  project      = var.project_id
  display_name = "[${local.sla_tier_label}] [INFRA] Bento Webhook 401 HMAC Reject Burst (${var.product_slug} - ${var.port_name})${local.name_suffix_display}"
  combiner     = "OR"
  depends_on   = [google_cloud_run_v2_service.bento]

  user_labels = merge(local.base_user_labels, {
    incident_category = "infra"
  })

  conditions {
    display_name = "Bento HTTP 401 Rejections > ${var.hmac_reject_burst_threshold}"
    condition_threshold {
      filter          = "resource.type = \"cloud_run_revision\" AND resource.labels.service_name = \"${google_cloud_run_v2_service.bento.name}\" AND metric.type = \"run.googleapis.com/request_count\" AND metric.label.response_code = \"401\""
      duration        = "60s"
      comparison      = "COMPARISON_GT"
      threshold_value = var.hmac_reject_burst_threshold
      trigger {
        count = 1
      }
      aggregations {
        alignment_period   = "60s"
        per_series_aligner = "ALIGN_DELTA"
      }
    }
  }

  documentation {
    content   = <<-EOT
      ## [INFRA] Bento Webhook 401 HMAC Reject Burst (${var.product_slug} / ${var.port_name})
      Service `${google_cloud_run_v2_service.bento.name}` rejected >${var.hmac_reject_burst_threshold} requests/min with HTTP 401.
      ### Remediation
      Verify webhook signing secret rotation in Secret Manager (`BENTO_WEBHOOK_SECRET`), Stripe replay clock skew, or spoofed ingress traffic.
      ```bash
      gcloud run services logs read ${google_cloud_run_v2_service.bento.name} --region=${var.region} --project=${var.project_id} --limit=50
      ```
    EOT
    mime_type = "text/markdown"
  }

  notification_channels = var.alert_notification_channels
  alert_strategy {
    auto_close = "604800s"
  }
}
