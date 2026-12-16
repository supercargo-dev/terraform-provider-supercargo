---
type: "Supercargo Terraform Module"
title: "shared_data_plane Module"
description: "Terraform module for deploying and configuring shared_data_plane."
visibility: "customer"
tags: [terraform, module, okf]
---

# shared_data_plane Module

Terraform module for deploying and configuring `shared_data_plane`.

## Architecture & Data Flow

```mermaid
flowchart LR
    Inputs["Module Inputs"] --> Module["shared_data_plane Module"]
    Module --> Resources["Managed Resources"]
    Module --> Outputs["Module Outputs"]
```

## Golden Path Usage

```terraform
module "shared_data_plane" {
  source = "github.com/supercargo-dev/terraform-provider-supercargo//modules/shared_data_plane"
  hub_address              = var.hub_address
  image                    = var.image
  master_key_uri           = var.master_key_uri
  project_id               = var.project_id
  region                   = var.region
  vault_address            = var.vault_address
}
```

## Configuration Variables

| Variable | Type | Default | Sensitive | Description |
| :--- | :--- | :--- | :--- | :--- |
| `auth_enforce` | `bool` | `true` | no | Whether the Shared Gateway enforces OIDC authentication on incoming push requests. |
| `bigquery_deletion_protection` | `bool` | `true` | no | Whether to enable deletion protection on BigQuery resources. |
| `bigquery_location` | `string` | `""` | no | Optional BigQuery dataset location for the central dlq dataset. Defaults to var.region. |
| `clean_topic_name` | `string` | `"clean-shared"` | no | The central Pub/Sub topic name for validated clean events. |
| `container_cpu` | `string` | `"1"` | no | CPU limit for the Shared Gateway Cloud Run container. |
| `container_memory` | `string` | `"512Mi"` | no | Memory limit for the Shared Gateway Cloud Run container. |
| `create_service_account` | `bool` | `true` | no | Whether to create the Shared Gateway service account. |
| `custom_audiences` | `list(string)` | `[]` | no | Optional list of custom audiences accepted by Cloud Run IAM on the Shared Gateway. |
| `dlq_all_use_wildcard` | `bool` | `false` | no | When true (requires at least one physical table in the dlq dataset), builds dlq_all using a BigQuery wildcard table scan excluding _TABLE_SUFFIX = 'dlq_all'. |
| `dlq_dataset_id` | `string` | `"dlq"` | no | The central BigQuery dataset ID holding per-domain DLQ tables and the dlq_all view. |
| `dlq_domains` | `list(string)` | `[]` | no | List of provisioned domain slugs whose dlq.<domain> tables are unioned into dlq.dlq_all. Leave empty on Day 0 for a schema-typed empty view. |
| `dlq_topic_name` | `string` | `"dlq-shared"` | no | The central Pub/Sub dead-letter topic name. |
| `enable_apis` | `bool` | `true` | no | Whether to enable required GCP APIs on the project. |
| `gateway_audience` | `string` | `""` | no | Expected OIDC audience for incoming requests to the Shared Gateway. |
| `hub_address` | `string` | *required* | no | The gRPC/HTTP address of the Supercargo Hub service. |
| `hub_oidc_audience` | `string` | `""` | no | OIDC audience used by the Shared Gateway when authenticating to Hub (defaults to var.hub_address when empty). |
| `image` | `string` | *required* | no | The container image URI for the Supercargo Shared Gateway service. |
| `ingress_type` | `string` | `"INGRESS_TRAFFIC_ALL"` | no | Cloud Run v2 ingress setting (INGRESS_TRAFFIC_ALL, INGRESS_TRAFFIC_INTERNAL_ONLY, or INGRESS_TRAFFIC_INTERNAL_AND_GCLB). |
| `labels` | `map(string)` | `{}` | no | Map of RFC-1035 compliant GCP resource labels (max 64 entries) applied across Cloud Run, Pub/Sub, BigQuery, and GCS resources. |
| `master_key_uri` | `string` | *required* | no | The GCP KMS master key URI (with or without gcp-kms:// prefix). |
| `max_inflight_per_domain` | `number` | `100` | no | Maximum concurrent in-flight validation requests permitted per business domain on the Shared Gateway. |
| `max_instances` | `number` | `10` | no | Maximum Cloud Run container instances for the Shared Gateway. |
| `project_id` | `string` | *required* | no | The GCP project ID hosting the central shared data plane. |
| `region` | `string` | *required* | no | The GCP region for the Shared Gateway Cloud Run service and GCS repair bucket. |
| `repair_bucket_force_destroy` | `bool` | `false` | no | Whether to allow Terraform to destroy the repair GCS bucket while objects remain. |
| `repair_bucket_name` | `string` | `""` | no | Optional custom GCS bucket name for DLQ repair staging. Defaults to <project_id>-sc-repair. |
| `repair_bucket_retention_days` | `number` | `30` | no | Lifecycle retention age in days before objects in the repair GCS bucket are deleted. |
| `service_account_id` | `string` | `""` | no | Optional custom service account ID for the Shared Gateway. Defaults to 'gateway-shared'. |
| `service_name` | `string` | `"shared-gateway"` | no | The Cloud Run v2 service name for the Shared Gateway. |
| `vault_address` | `string` | *required* | no | The gRPC/HTTP address of the Supercargo Vault service. |
| `vault_oidc_audience` | `string` | `""` | no | OIDC audience used by the Shared Gateway when authenticating to Vault (defaults to var.vault_address when empty). |

## Module Outputs

| Output | Sensitive | Description |
| :--- | :--- | :--- |
| `clean_topic_id` | no | The resource ID of the central clean-shared Pub/Sub topic. |
| `clean_topic_name` | no | The name of the central clean-shared Pub/Sub topic. |
| `dlq_all_view_id` | no | The BigQuery resource ID of the dlq_all union view. |
| `dlq_dataset_id` | no | The BigQuery dataset ID hosting per-domain DLQ tables and dlq_all. |
| `dlq_topic_id` | no | The resource ID of the central dlq-shared Pub/Sub topic. |
| `dlq_topic_name` | no | The name of the central dlq-shared Pub/Sub topic. |
| `gateway_service_account_email` | no | The deterministic service account email used by the Shared Gateway. |
| `gateway_service_name` | no | The Cloud Run v2 service name of the Shared Gateway. |
| `gateway_service_url` | no | The HTTPS URI of the Shared Gateway Cloud Run v2 service. |
| `repair_bucket_name` | no | The name of the GCS bucket used for DLQ repair staging. |
| `repair_bucket_url` | no | The gs:// URL of the GCS bucket used for DLQ repair staging. |

## Implementation
- Source Code: `modules/shared_data_plane`
