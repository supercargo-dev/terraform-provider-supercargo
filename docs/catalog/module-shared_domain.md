---
type: "Supercargo Terraform Module"
title: "shared_domain Module"
description: "Terraform module for deploying and configuring shared_domain."
visibility: "customer"
tags: [terraform, module, okf]
---

# shared_domain Module

Terraform module for deploying and configuring `shared_domain`.

## Architecture & Data Flow

```mermaid
flowchart LR
    Inputs["Module Inputs"] --> Module["shared_domain Module"]
    Module --> Resources["Managed Resources"]
    Module --> Outputs["Module Outputs"]
```

## Golden Path Usage

```terraform
module "shared_domain" {
  source = "github.com/supercargo-dev/terraform-provider-supercargo//modules/shared_domain"
  domain                   = var.domain
  project_id               = var.project_id
  region                   = var.region
  shared_gateway_service_name = var.shared_gateway_service_name
  shared_gateway_uri       = var.shared_gateway_uri
}
```

## Configuration Variables

| Variable | Type | Default | Sensitive | Description |
| :--- | :--- | :--- | :--- | :--- |
| `bigquery_deletion_protection` | `bool` | `true` | no | Whether to enable deletion protection on dlq.<domain> and internal landing BigQuery tables. |
| `bigquery_location` | `string` | `""` | no | Optional BigQuery location for per-product internal datasets. Defaults to var.region. |
| `bigquery_use_table_schema` | `bool` | `true` | no | Whether clean_bq Pub/Sub BigQuery subscriptions validate against the destination BigQuery table schema. |
| `clean_topic_name` | `string` | `"clean-shared"` | no | Name of the central clean-shared Pub/Sub topic provisioned by shared_data_plane. |
| `dlq_dataset_id` | `string` | `"dlq"` | no | BigQuery dataset ID holding per-domain DLQ tables provisioned by shared_data_plane. |
| `dlq_partition_expiration_ms` | `number` | `2592000000` | no | Partition expiration in milliseconds for dlq.<domain> (defaults to 30 days: 2592000000 ms). |
| `dlq_topic_name` | `string` | `"dlq-shared"` | no | Name of the central dlq-shared Pub/Sub topic provisioned by shared_data_plane. |
| `domain` | `string` | *required* | no | The business domain slug for this shared-plane domain stack (2-32 lowercase alphanumeric/hyphen chars). |
| `gateway_audience` | `string` | `""` | no | Expected OIDC audience for Pub/Sub push tokens sent to the Shared Gateway. Defaults to var.shared_gateway_uri. |
| `labels` | `map(string)` | `{}` | no | Map of RFC-1035 compliant GCP resource labels (max 64 entries) applied across Pub/Sub and BigQuery resources. |
| `products` | `list(object({ urn = optional(string, "") slug = string domain = optional(string, "") owner_team = optional(string, "") provisioning_state = optional(string, "") push_invoker_sa = optional(string, "") raw_topic = optional(string, "") internal_tables = list(object({ input_port_name = string contract_urn = string record_name = optional(string, "") dataset_id = optional(string, "") table_id = string bq_schema_json = string })) }))` | `null` | no | Optional explicit list of shared-plane products (when non-null, bypasses data.supercargo_shared_plane_products). |
| `project_id` | `string` | *required* | no | The GCP project ID hosting the shared data plane and per-domain resources. |
| `provisioning_state` | `string` | `""` | no | Optional Hub provisioning_state filter passed to data.supercargo_shared_plane_products (empty queries all states). |
| `pubsub_ack_deadline_seconds` | `number` | `30` | no | Ack deadline in seconds for the domain raw push subscription. |
| `pubsub_max_delivery_attempts` | `number` | `5` | no | Maximum delivery attempts before Pub/Sub forwards messages to dlq-shared. |
| `pubsub_maximum_backoff` | `string` | `"600s"` | no | Maximum exponential backoff duration for Pub/Sub retry policies. |
| `pubsub_message_retention_duration` | `string` | `"600s"` | no | Unacknowledged message retention duration for Pub/Sub subscriptions. |
| `pubsub_minimum_backoff` | `string` | `"10s"` | no | Minimum exponential backoff duration for Pub/Sub retry policies. |
| `pubsub_push_path` | `string` | `"/pubsub/push/"` | no | HTTP path on the Shared Gateway that receives Pub/Sub push requests. |
| `region` | `string` | *required* | no | The GCP region of the Shared Gateway Cloud Run service. |
| `shared_gateway_service_name` | `string` | *required* | no | The Cloud Run v2 service name of the central Shared Gateway. |
| `shared_gateway_uri` | `string` | *required* | no | The HTTPS base URI of the central Shared Gateway Cloud Run v2 service. |

## Module Outputs

| Output | Sensitive | Description |
| :--- | :--- | :--- |
| `clean_bq_subscription_ids` | no | Map of <slug>\|<input_port_name>\|<table_id> to filtered clean-shared Pub/Sub BigQuery subscription ID. |
| `dlq_subscription_id` | no | The resource ID of the filtered dlq-bq-<domain> Pub/Sub BigQuery subscription. |
| `dlq_table_id` | no | The BigQuery resource ID of the dlq.<domain> dead-letter table. |
| `domain` | no | The domain slug managed by this stack. |
| `internal_dataset_ids` | no | Map of product slug to BigQuery internal dataset ID. |
| `internal_table_ids` | no | Map of <slug>\|<input_port_name>\|<table_id> to BigQuery internal landing table ID. |
| `push_invoker_service_account_email` | no | The deterministic email of the per-domain Push Invoker service account. |
| `push_invoker_service_account_id` | no | The deterministic <=30-char account ID of the per-domain Push Invoker service account. |
| `raw_push_subscription_id` | no | The resource ID of the raw-shared-<domain>-push Pub/Sub push subscription. |
| `raw_topic_id` | no | The resource ID of the per-domain raw-shared-<domain> Pub/Sub topic. |
| `raw_topic_name` | no | The name of the per-domain raw-shared-<domain> Pub/Sub topic. |

## Implementation
- Source Code: `modules/shared_domain`
