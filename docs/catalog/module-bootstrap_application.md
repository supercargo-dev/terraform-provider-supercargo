---
type: "Supercargo Terraform Module"
title: "bootstrap_application Module"
description: "Terraform module for deploying and configuring bootstrap_application."
visibility: "customer"
tags: [terraform, module, okf]
---

# bootstrap_application Module

Terraform module for deploying and configuring `bootstrap_application`.

## Architecture & Data Flow

```mermaid
flowchart LR
    Inputs["Module Inputs"] --> Module["bootstrap_application Module"]
    Module --> Resources["Managed Resources"]
    Module --> Outputs["Module Outputs"]
```

## Golden Path Usage

```terraform
module "bootstrap_application" {
  source = "github.com/supercargo-dev/terraform-provider-supercargo//modules/bootstrap_application"
  control_project_id       = var.control_project_id
  data_project_id          = var.data_project_id
  gateway_image            = var.gateway_image
  hub_oidc_audience        = var.hub_oidc_audience
  hub_service_name         = var.hub_service_name
  hub_url                  = var.hub_url
  manifest_file            = var.manifest_file
  master_key_id            = var.master_key_id
  vault_oidc_audience      = var.vault_oidc_audience
  vault_service_name       = var.vault_service_name
  vault_url                = var.vault_url
  wif_service_account      = var.wif_service_account
}
```

## Configuration Variables

| Variable | Type | Default | Sensitive | Description |
| :--- | :--- | :--- | :--- | :--- |
| `bigquery_dataset_id` | `string` | `"starter_orders"` | no | Public BigQuery dataset ID for the starter Data Product. |
| `bigquery_deletion_protection` | `bool` | `false` | no | Whether to enable BigQuery deletion protection on starter Data Product datasets and tables. |
| `control_project_id` | `string` | *required* | no | The Stage-1 GCP control project ID hosting Hub, Vault, and KMS. |
| `cost_center` | `string` | `""` | no | Optional organizational cost center override for canonical sc_cost_center FinOps attribution. |
| `data_project_id` | `string` | *required* | no | The Stage-1 resolved GCP data project ID hosting the starter data product. |
| `domain` | `string` | `""` | no | Optional business domain override for canonical sc_domain FinOps attribution. |
| `expected_gateway_sa_email` | `string` | `""` | no | Optional Stage-1 starter_gateway_sa_email to enforce plan-time alignment with the starter data product Gateway service account. |
| `gateway_image` | `string` | *required* | no | Container image URI for the starter Data Product Ingestion Gateway. |
| `hub_oidc_audience` | `string` | *required* | no | The Supercargo Hub OIDC audience exported by Stage 1. |
| `hub_service_name` | `string` | *required* | no | The Supercargo Hub Cloud Run service name exported by Stage 1. |
| `hub_url` | `string` | *required* | no | The Supercargo Hub Cloud Run URI exported by Stage 1. |
| `kms_connection_id` | `string` | `"supercargo-kms-conn"` | no | BigQuery Cloud Resource connection ID created for Vault AEAD decryption. |
| `labels` | `map(string)` | `{}` | no | Optional RFC-1035 compliant GCP resource labels for starter Data Product resources. |
| `manifest_file` | `string` | *required* | no | Path to the starter Data Product manifest file. |
| `master_key_id` | `string` | *required* | no | The Cloud KMS master CryptoKey resource ID exported by Stage 1. |
| `region` | `string` | `"europe-west1"` | no | The GCP region for BigQuery connection and starter data product resources. |
| `team_data_asset` | `string` | `"starter"` | no | Authoritative data asset identifier for the initial team. |
| `team_members` | `list(string)` | `[]` | no | Additional user or group principals included alongside wif_service_account in the initial team. |
| `team_name` | `string` | `"platform-starter"` | no | Slug of the initial Supercargo team to register in Hub. |
| `vault_oidc_audience` | `string` | *required* | no | The Supercargo Vault OIDC audience exported by Stage 1. |
| `vault_service_name` | `string` | *required* | no | The Supercargo Vault Cloud Run service name exported by Stage 1. |
| `vault_url` | `string` | *required* | no | The Supercargo Vault Cloud Run URI exported by Stage 1. |
| `wif_service_account` | `string` | *required* | no | The GitHub Actions WIF deployment service account email exported by Stage 1. |

## Module Outputs

| Output | Sensitive | Description |
| :--- | :--- | :--- |
| `clean_topic_id` | no | The Pub/Sub topic ID for validated starter Data Product events. |
| `dlq_topic_id` | no | The Pub/Sub Dead Letter Queue topic ID for the starter Data Product. |
| `gateway_service_account_email` | no | The service account email of the starter Data Product Ingestion Gateway. |
| `gateway_service_name` | no | The Cloud Run service name of the starter Data Product Ingestion Gateway. |
| `gateway_url` | no | The Cloud Run URI of the starter Data Product Ingestion Gateway. |
| `internal_dataset_id` | no | The BigQuery dataset ID for private internal starter Data Product tables. |
| `kms_connection_id` | no | The BigQuery Cloud Resource connection ID for Vault KMS decryption. |
| `kms_connection_service_account` | no | The Google-managed service account email for the BigQuery KMS connection. |
| `product_urn` | no | The URN of the starter Data Product. |
| `public_dataset_id` | no | The BigQuery dataset ID for public starter Data Product output views. |
| `raw_topic_id` | no | The Pub/Sub topic ID for raw starter Data Product ingestion events. |
| `team_urn` | no | The URN of the initial Supercargo team registered in Hub. |

## Implementation
- Source Code: `modules/bootstrap_application`
