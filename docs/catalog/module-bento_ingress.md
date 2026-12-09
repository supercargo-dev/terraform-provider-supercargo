---
type: "Supercargo Terraform Module"
title: "bento_ingress Module"
description: "Terraform module for deploying and configuring bento_ingress."
visibility: "customer"
tags: [terraform, module, okf]
---

# bento_ingress Module

Terraform module for deploying and configuring `bento_ingress`.

## Architecture & Data Flow

```mermaid
flowchart LR
    Inputs["Module Inputs"] --> Module["bento_ingress Module"]
    Module --> Resources["Managed Resources"]
    Module --> Outputs["Module Outputs"]
```

## Golden Path Usage

```terraform
module "bento_ingress" {
  source = "github.com/supercargo-dev/terraform-provider-supercargo//modules/bento_ingress"
  port_name                = var.port_name
  product_slug             = var.product_slug
  project_id               = var.project_id
  region                   = var.region
}
```

## Configuration Variables

| Variable | Type | Default | Sensitive | Description |
| :--- | :--- | :--- | :--- | :--- |
| `alert_notification_channels` | `list(string)` | `[]` | no | List of Cloud Monitoring notification channel IDs attached to Bento alert policies. |
| `allow_unauthenticated_webhook` | `bool` | `true` | no | Whether to allow unauthenticated HTTP POSTs (roles/run.invoker for allUsers) on bento://webhook* services protected by raw-bytes HMAC verification when authorized_invokers is empty. |
| `authorized_invokers` | `list(string)` | `[]` | no | Explicit IAM members granted roles/run.invoker on the Bento Cloud Run service. |
| `bento_config_yaml` | `string` | `""` | no | Compiled Bento pipeline YAML mounted at /etc/bento/config.yaml via Secret Manager. |
| `clean_topic_name` | `string` | `""` | no | Optional existing Pub/Sub clean topic name/ID. When empty, a port-scoped clean topic is provisioned. |
| `container_cpu` | `string` | `"1"` | no | CPU limit for the Bento container. |
| `container_memory` | `string` | `"512Mi"` | no | Memory limit for the Bento container. |
| `credentials_secret` | `string` | `""` | no | Optional GCP Secret Manager resource name (<secret> or projects/<project>/secrets/<secret>[/versions/<ver>]) bound per transport (BENTO_WEBHOOK_SECRET, BENTO_KAFKA_PASSWORD, BENTO_KAFKA_TOKEN, BENTO_SFTP_PASSWORD, or mounted at /etc/bento-sftp/sftp_key). |
| `delete_on_finish` | `bool` | `false` | no | Whether Bento deletes processed GCS objects after publishing (controls GCS_DELETE_ON_FINISH and roles/storage.objectAdmin vs objectViewer). |
| `deletion_protection` | `bool` | `false` | no | Whether to enable Cloud Run deletion protection on the Bento service. |
| `dlq_report_endpoint` | `string` | `""` | no | Hub DLQ report endpoint injected as DLQ_REPORT_ENDPOINT. |
| `dlq_spike_threshold` | `number` | `0` | no | Threshold of DLQ publish operations per 60s alignment period that triggers a DLQ spike alert. |
| `dlq_topic_name` | `string` | `""` | no | Optional existing Pub/Sub DLQ topic name/ID. When empty, a port-scoped DLQ topic is provisioned. |
| `enable_infrastructure_alerts` | `bool` | `true` | no | Whether to enable Cloud Run 5xx, DLQ spike, and HMAC 401 reject burst alert policies. |
| `enable_monitoring` | `bool` | `true` | no | Whether to provision Cloud Monitoring alert policies for this Bento ingress port. |
| `environment` | `string` | `"dev"` | no | Deployment environment label (e.g. dev, staging, prod). |
| `gcs_bucket` | `string` | `""` | no | GCS bucket name (or gs://bucket URI) for bento://gcs ports. |
| `gcs_prefix` | `string` | `""` | no | Optional GCS object prefix injected as GCS_PREFIX for bento://gcs ports. |
| `hmac_reject_burst_threshold` | `number` | `50` | no | Threshold of HTTP 401 HMAC rejection responses per 60s alignment period that triggers an alert. |
| `hub_endpoint` | `string` | `""` | no | Hub gRPC/HTTP endpoint injected as HUB_ENDPOINT. |
| `image` | `string` | `"ghcr.io/supercargo-dev/supercargo-bento:latest"` | no | Container image URI for the Supercargo Bento runtime. |
| `ingress_traffic` | `string` | `""` | no | Optional Cloud Run ingress override. Defaults to INGRESS_TRAFFIC_ALL for bento://webhook* and bento://browser, and INGRESS_TRAFFIC_INTERNAL_ONLY for bento://kafka, bento://sftp, bento://gcs, and bento://pubsub. |
| `kafka_brokers` | `string` | `""` | no | Comma-separated Kafka bootstrap brokers injected as KAFKA_BROKERS. |
| `kafka_consumer_group` | `string` | `""` | no | Kafka consumer group injected as KAFKA_CONSUMER_GROUP. |
| `kafka_sasl_mechanism` | `string` | `""` | no | Kafka SASL mechanism ("", "none", "PLAIN", "SCRAM-SHA-256", "SCRAM-SHA-512", or "OAUTHBEARER"). |
| `kafka_sasl_username` | `string` | `""` | no | Kafka SASL username injected as BENTO_KAFKA_USERNAME when kafka_sasl_mechanism is PLAIN, SCRAM-SHA-256, or SCRAM-SHA-512. |
| `kafka_tls_enabled` | `bool` | `true` | no | Whether TLS is enabled for bento://kafka connections (injected as KAFKA_TLS_ENABLED). |
| `kafka_topic` | `string` | `""` | no | Kafka topic name injected as KAFKA_TOPIC. |
| `labels` | `map(string)` | `{}` | no | Map of RFC-1035 compliant GCP resource labels (max 64 entries) applied across Bento Cloud Run, Pub/Sub, and Secret Manager resources. |
| `max_instances` | `number` | `3` | no | Maximum number of Cloud Run instances for both service-level and template-level scaling. |
| `name_suffix` | `string` | `""` | no | Optional deterministic suffix appended to resource names for environment or branch disambiguation. |
| `port_name` | `string` | *required* | no | The input port name within the Data Product. |
| `product_slug` | `string` | *required* | no | The GCP-label-safe Data Product slug. |
| `project_id` | `string` | *required* | no | The GCP project ID where the Bento ingress service and supporting resources are deployed. |
| `pubsub_subscription` | `string` | `""` | no | Pub/Sub subscription name or full ID injected as PUBSUB_SUBSCRIPTION for bento://pubsub ports. |
| `region` | `string` | *required* | no | The GCP region for the Cloud Run v2 Bento ingress service. |
| `service_account_id` | `string` | `""` | no | Optional custom service account ID (6-30 lowercase chars). If empty, deterministically derived with 30-char MD5 truncation. |
| `sftp_address` | `string` | `""` | no | SFTP server host:port endpoint injected as BENTO_SFTP_ADDRESS for bento://sftp ports. |
| `sftp_auth_mode` | `string` | `""` | no | SFTP authentication mode ("", "ssh_key", or "password"). |
| `sftp_username` | `string` | `""` | no | SFTP login username injected as BENTO_SFTP_USERNAME for bento://sftp ports. |
| `sftp_watch_interval` | `string` | `"30s"` | no | Polling interval for bento://sftp directory watching (positive Go duration, e.g. 30s, 5m). |
| `sla_tier` | `string` | `"TIER_2"` | no | SLA tier (TIER_1, TIER_2, TIER_3) aligned with Data Product monitoring. |
| `source_uri` | `string` | `"bento://webhook"` | no | Declarative Bento input URI (bento://webhook[/<provider>], bento://browser, bento://kafka, bento://sftp, bento://gcs, or bento://pubsub). |
| `vault_endpoint` | `string` | `""` | no | Vault gRPC/HTTP endpoint injected as VAULT_ENDPOINT. |
| `vendor_drift_endpoint` | `string` | `""` | no | Hub value-free vendor schema drift telemetry endpoint injected as VENDOR_DRIFT_ENDPOINT. |
| `vpc_connector_id` | `string` | `""` | no | Optional Serverless VPC Access connector resource ID for private Kafka/SFTP egress. |
| `vpc_egress` | `string` | `"PRIVATE_RANGES_ONLY"` | no | Cloud Run VPC egress mode when vpc_connector_id is set (PRIVATE_RANGES_ONLY or ALL_TRAFFIC). |

## Module Outputs

| Output | Sensitive | Description |
| :--- | :--- | :--- |
| `clean_topic_id` | no | The Pub/Sub Clean topic resource ID for validated records. |
| `config_secret_id` | no | Port-scoped Secret Manager secret ID backing /etc/bento/config.yaml. |
| `dlq_topic_id` | no | The Pub/Sub DLQ topic resource ID for quarantined/errored records. |
| `service_account_email` | no | Plan-time deterministic service account email for the Bento runtime. |
| `service_account_id` | no | Plan-time deterministic service account ID (<= 30 chars) for the Bento runtime. |
| `service_name` | no | The deterministic Cloud Run v2 service name (sc-bento-<slug>-<port>). |
| `service_url` | no | The HTTPS URI of the deployed Bento Cloud Run v2 service. |

## Implementation
- Source Code: `modules/bento_ingress`
