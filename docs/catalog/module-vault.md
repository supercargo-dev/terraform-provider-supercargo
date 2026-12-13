---
type: "Supercargo Terraform Module"
title: "vault Module"
description: "Terraform module for deploying and configuring vault."
visibility: "customer"
tags: [terraform, module, okf]
---

# vault Module

Terraform module for deploying and configuring `vault`.

## Architecture & Data Flow

```mermaid
flowchart LR
    Caller["Gateway / Shovel Service"] -->|Tokenize Batch| Vault["Vault Service (Cloud Run)"]
    Vault -->|Envelope Encryption| KMS["Google Cloud KMS"]
    Vault -->|Token & Salt Storage| Firestore[("Cloud Firestore")]
```

## Golden Path Usage

```terraform
module "vault" {
  source = "github.com/supercargo-dev/terraform-provider-supercargo//modules/vault"
  image                    = var.image
  project_id               = var.project_id
  project_number           = var.project_number
}
```

## Configuration Variables

| Variable | Type | Default | Sensitive | Description |
| :--- | :--- | :--- | :--- | :--- |
| `alert_notification_channels` | `list(string)` | `[]` | no | List of Cloud Monitoring notification channel IDs for alert routing |
| `auth_enforce` | `bool` | `true` | no | Whether to enforce OIDC authentication (Shadow Mode if false) |
| `authorized_invokers` | `list(string)` | `[]` | no | List of IAM members authorized to invoke the vault directly |
| `authorized_tokenizer_sa` | `string` | `""` | no | Authorized tokenizer service account email |
| `create_gateway_bindings` | `bool` | `true` | no | Whether to create KMS and Cloud Run invoker IAM bindings for the Gateway service account |
| `crypto_key_name` | `string` | `"supercargo-vault-master-key"` | no | The name of the Cloud KMS CryptoKey for the Vault master key. Defaults to 'supercargo-vault-master-key'. |
| `custom_audiences` | `list(string)` | `[]` | no | List of custom audiences to accept for OIDC |
| `enable_monitoring` | `bool` | `true` | no | Whether to enable Cloud Monitoring alerts for Vault |
| `enable_search_hash_pam` | `bool` | `false` | no | Whether to provision a GCP PAM JIT entitlement for Vault SearchHash operations. |
| `enforce_search_justification` | `bool` | `true` | no | Whether Vault SearchHash requires an explicit ticket_id justification on every request. |
| `force_deploy_trigger` | `string` | `"static"` | no | A value that, when changed, triggers a new Cloud Run revision (e.g. git SHA or image digest). Use 'latest' or a fixed value for idempotency. |
| `gateway_service_account_email` | `string` | `""` | no | The service account email of the Ingestion Gateway |
| `image` | `string` | *required* | no | The container image to deploy |
| `ingress_type` | `string` | `"INGRESS_TRAFFIC_INTERNAL_ONLY"` | no | The ingress type for the Cloud Run service |
| `key_rotation_period` | `string` | `"2592000s"` | no | The rotation period for the Cloud KMS master key (e.g. '2592000s' for 30 days). |
| `keyring_name` | `string` | `"supercargo-vault-keyring"` | no | The name of the Cloud KMS KeyRing for the Vault. Defaults to 'supercargo-vault-keyring' (stable naming without random suffixes to prevent recreation of immutable KMS resources). |
| `max_instances` | `number` | `3` | no | The maximum number of instances for the Vault service |
| `name_suffix` | `string` | `""` | no | Optional deterministic suffix appended to resource names for environment/branch disambiguation. Defaults to empty. |
| `oidc_audience` | `string` | `""` | no | The expected audience for OIDC tokens |
| `project_id` | `string` | *required* | no | The GCP project ID |
| `project_number` | `string` | *required* | no | The GCP Project Number |
| `region` | `string` | `"europe-west1"` | no | The GCP region |
| `search_hash_allowed_roles` | `list(string)` | `[]` | no | Optional list of Vault RBAC roles/principals permitted to call SearchHash (when empty, Vault defaults to privacyOfficer/complianceAuditor). |
| `search_hash_pam_approvers` | `list(string)` | `[]` | no | List of IAM principals (user:, group:, serviceAccount:, domain:) authorized to approve Vault SearchHash PAM JIT requests. |
| `search_hash_pam_location` | `string` | `"global"` | no | GCP PAM location ('global' or a regional identifier such as 'us-central1') for the Vault SearchHash entitlement. |
| `search_hash_pam_max_duration` | `string` | `"3600s"` | no | Maximum GCP PAM grant duration in seconds (bounded between 900s and 3600s) for Vault SearchHash. |
| `search_hash_pam_requesters` | `list(string)` | `[]` | no | List of IAM principals (user:, group:, serviceAccount:, domain:) eligible to request PAM JIT access for Vault SearchHash. |
| `service_name` | `string` | `"vault"` | no | The name of the Cloud Run service |
| `sla_tier` | `string` | `"TIER_1"` | no | The SLA tier (TIER_1, TIER_2, TIER_3) |
| `telemetry_identity_salt` | `string` | `"supercargo-default-salt"` | no | Identity salt for vault operational telemetry hashing |
| `telemetry_topic_id` | `string` | `"supercargo-platform-telemetry"` | no | Target Pub/Sub topic ID for vault operational telemetry |

## Module Outputs

| Output | Sensitive | Description |
| :--- | :--- | :--- |
| `master_key_id` | no | - |
| `search_hash_pam_console_url` | no | GCP Console PAM entitlement deep-link for Vault SearchHash JIT access (null when disabled) |
| `search_hash_pam_entitlement_id` | no | Provisioned GCP PAM entitlement ID for Vault SearchHash JIT access (null when disabled) |
| `search_hash_pam_gcloud_command` | no | Ready-to-run gcloud beta pam grants create command for Vault SearchHash JIT access (null when disabled) |
| `service_account_email` | no | - |
| `service_name` | no | - |
| `service_url` | no | - |
| `vault_service_account_email` | no | - |

## Implementation
- Source Code: `modules/vault`
