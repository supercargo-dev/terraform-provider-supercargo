---
type: "Supercargo Terraform Module"
title: "bootstrap_platform Module"
description: "Terraform module for deploying and configuring bootstrap_platform."
visibility: "customer"
tags: [terraform, module, okf]
---

# bootstrap_platform Module

Terraform module for deploying and configuring `bootstrap_platform`.

## Architecture & Data Flow

```mermaid
flowchart LR
    Inputs["Module Inputs"] --> Module["bootstrap_platform Module"]
    Module --> Resources["Managed Resources"]
    Module --> Outputs["Module Outputs"]
```

## Golden Path Usage

```terraform
module "bootstrap_platform" {
  source = "github.com/supercargo-dev/terraform-provider-supercargo//modules/bootstrap_platform"
  control_project_id       = var.control_project_id
  github_repository        = var.github_repository
}
```

## Configuration Variables

| Variable | Type | Default | Sensitive | Description |
| :--- | :--- | :--- | :--- | :--- |
| `additional_hub_invokers` | `list(string)` | `[]` | no | Additional IAM principals (or bare service account emails) granted roles/run.invoker on Hub. |
| `additional_tokenizer_sas` | `list(string)` | `[]` | no | Additional service account emails authorized to call Vault tokenization endpoints. |
| `bigquery_deletion_protection` | `bool` | `false` | no | Whether to enable BigQuery table deletion protection on the Vault dataset. |
| `control_project_id` | `string` | *required* | no | The GCP project ID hosting the Supercargo control and security planes (Hub, Vault, KMS, WIF). |
| `data_project_id` | `string` | `""` | no | Optional GCP project ID hosting data products (defaults to control_project_id for single-project deployments). |
| `enable_monitoring` | `bool` | `true` | no | Whether to enable Cloud Monitoring packs for Hub and Vault. |
| `environment` | `string` | `"dev"` | no | Deployment environment name (e.g., dev, staging, prod). |
| `github_repository` | `string` | *required* | no | The GitHub repository slug in 'owner/repo' format authorized via Workload Identity Federation. |
| `hub_image_tag` | `string` | `"latest"` | no | Container image tag for the Supercargo Hub service. |
| `hub_ingress_type` | `string` | `"INGRESS_TRAFFIC_ALL"` | no | Cloud Run ingress setting for Hub (INGRESS_TRAFFIC_ALL, INGRESS_TRAFFIC_INTERNAL_ONLY, or INGRESS_TRAFFIC_INTERNAL_AND_GCLB). |
| `hub_oidc_audience` | `string` | `""` | no | Custom OIDC audience for the Hub service (defaults to supercargo-hub-<environment> when empty). |
| `platform_trust_team` | `string` | `"platform-trust"` | no | Name of the platform trust team (or trusted SA email) for emergency bypass. |
| `region` | `string` | `"europe-west1"` | no | The GCP region where Supercargo platform services and datasets are deployed. |
| `shovel_image_tag` | `string` | `"latest"` | no | Container image tag for the Supercargo Metadata Shovel service. |
| `starter_product_slug` | `string` | `"starter-orders"` | no | Product slug pre-authorized in Vault for the Stage 2 starter data product. |
| `supercargo_image_project_id` | `string` | `"supercargo-admin"` | no | The GCP project ID hosting Supercargo Artifact Registry container images. |
| `telemetry_identity_salt` | `string` | (sensitive) | yes | Secret salt for Vault telemetry identity pseudonymization (auto-generated in non-prod if empty; required in prod/production). |
| `vault_image_tag` | `string` | `"latest"` | no | Container image tag for the Supercargo Vault service. |
| `vault_ingress_type` | `string` | `"INGRESS_TRAFFIC_ALL"` | no | Cloud Run ingress setting for Vault (INGRESS_TRAFFIC_ALL, INGRESS_TRAFFIC_INTERNAL_ONLY, or INGRESS_TRAFFIC_INTERNAL_LOAD_BALANCER). |
| `vault_oidc_audience` | `string` | `""` | no | Custom OIDC audience for the Vault service (defaults to supercargo-vault-<environment> when empty). |

## Module Outputs

| Output | Sensitive | Description |
| :--- | :--- | :--- |
| `control_plane_topic` | no | The Pub/Sub topic name for control plane ingestion. |
| `control_project_id` | no | The GCP project ID hosting the Supercargo control and security planes. |
| `data_project_id` | no | Resolved GCP project ID hosting data products (equals control_project_id in single-project mode). |
| `environment` | no | The deployment environment name. |
| `hub_oidc_audience` | no | The configured OIDC audience for the Supercargo Hub. |
| `hub_service_name` | no | The Cloud Run service name of the Supercargo Hub. |
| `hub_url` | no | The Cloud Run URI of the Supercargo Hub service. |
| `is_split_project` | no | Whether data_project_id differs from control_project_id. |
| `master_key_id` | no | The Cloud KMS master CryptoKey ID created for Vault and Gateway encryption. |
| `region` | no | The GCP region where Supercargo platform services are deployed. |
| `starter_gateway_sa_email` | no | Deterministic service account email pre-authorized in Vault for the starter data product. |
| `token_mappings_table_id` | no | The BigQuery table ID storing PII token mappings. |
| `vault_dataset_id` | no | The BigQuery dataset ID created for Vault token mappings. |
| `vault_oidc_audience` | no | The configured OIDC audience for the Supercargo Vault. |
| `vault_service_name` | no | The Cloud Run service name of the Supercargo Vault. |
| `vault_url` | no | The Cloud Run URI of the Supercargo Vault service. |
| `wif_provider_name` | no | The full resource name of the GitHub Workload Identity Pool Provider. |
| `wif_service_account` | no | The email address of the GitHub Actions WIF deployment service account. |

## Implementation
- Source Code: `modules/bootstrap_platform`
