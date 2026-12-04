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
| `credentials_secret` | `string` | `""` | no | Optional GCP Secret Manager resource name (<secret> or projects/<project>/secrets/<secret>[/versions/<ver>]) injected as BENTO_WEBHOOK_SECRET. |
| `deletion_protection` | `bool` | `false` | no | Whether to enable Cloud Run deletion protection on the Bento service. |
| `dlq_report_endpoint` | `string` | `""` | no | Hub DLQ report endpoint injected as DLQ_REPORT_ENDPOINT. |
| `dlq_spike_threshold` | `number` | `0` | no | Threshold of DLQ publish operations per 60s alignment period that triggers a DLQ spike alert. |
| `dlq_topic_name` | `string` | `""` | no | Optional existing Pub/Sub DLQ topic name/ID. When empty, a port-scoped DLQ topic is provisioned. |
| `enable_infrastructure_alerts` | `bool` | `true` | no | Whether to enable Cloud Run 5xx, DLQ spike, and HMAC 401 reject burst alert policies. |
| `enable_monitoring` | `bool` | `true` | no | Whether to provision Cloud Monitoring alert policies for this Bento ingress port. |
| `environment` | `string` | `"dev"` | no | Deployment environment label (e.g. dev, staging, prod). |
| `hmac_reject_burst_threshold` | `number` | `50` | no | Threshold of HTTP 401 HMAC rejection responses per 60s alignment period that triggers an alert. |
| `hub_endpoint` | `string` | `""` | no | Hub gRPC/HTTP endpoint injected as HUB_ENDPOINT. |
| `image` | `string` | `"ghcr.io/supercargo-dev/supercargo-bento:latest"` | no | Container image URI for the Supercargo Bento runtime. |
| `ingress_traffic` | `string` | `""` | no | Optional Cloud Run ingress override. Defaults to INGRESS_TRAFFIC_ALL for bento://webhook* and INGRESS_TRAFFIC_INTERNAL_ONLY otherwise. |
| `kafka_brokers` | `string` | `""` | no | Comma-separated Kafka bootstrap brokers injected as KAFKA_BROKERS. |
| `kafka_consumer_group` | `string` | `""` | no | Kafka consumer group injected as KAFKA_CONSUMER_GROUP. |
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
| `sla_tier` | `string` | `"TIER_2"` | no | SLA tier (TIER_1, TIER_2, TIER_3) aligned with Data Product monitoring. |
| `source_uri` | `string` | `"bento://webhook"` | no | Declarative Bento input URI (bento://webhook[/<provider>], bento://kafka, or bento://pubsub). |
| `vault_endpoint` | `string` | `""` | no | Vault gRPC/HTTP endpoint injected as VAULT_ENDPOINT. |
| `vendor_drift_endpoint` | `string` | `""` | no | Hub value-free vendor schema drift telemetry endpoint injected as VENDOR_DRIFT_ENDPOINT. |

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
