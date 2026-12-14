# `modules/shared_domain`

Provisions an isolated per-domain shared data plane stack that routes domain ingestion through the central Shared Gateway provisioned by `modules/shared_data_plane`:

- **Domain Ingress Topic & OIDC Push Subscription**: `raw-shared-<domain>` Pub/Sub topic, deterministic `sc-push-<domain>` (SHA-256 hash-truncated when >30 chars) service account with `roles/run.invoker` + `roles/iam.serviceAccountTokenCreator`, and `raw-shared-<domain>-push` subscription with `dead_letter_policy` targeting `dlq-shared`.
- **Per-Domain BigQuery DLQ Table & Filtered Subscription**: `dlq.<domain>` (`DAY` partitioning on `publish_time`, 30-day default retention, `require_partition_filter = true`, clustering on `["contract_urn", "error_code"]`, 11-column schema) fed by `dlq-bq-<domain>` (`filter = "attributes.domain = \"<domain>\""`, `write_metadata = true`).
- **Multi-Product Internal Landing Datasets, Tables & Filtered `clean-shared` Subscriptions**: Discovers domain products via `data.supercargo_shared_plane_products` (or explicit `var.products` override), provisioning `<slug_underscored>_internal` datasets, `gcp-sa-pubsub` IAM, typed BigQuery landing tables, and `clean-shared` BigQuery subscriptions filtered by `(domain, product_slug, data_contract_id)`.

## Usage

```hcl
module "payments_domain" {
  source = "github.com/supercargo-dev/terraform-provider-supercargo//modules/shared_domain"

  project_id                  = "my-gcp-project"
  region                      = "europe-west1"
  domain                      = "payments"
  shared_gateway_service_name = module.shared_data_plane.gateway_service_name
  shared_gateway_uri          = module.shared_data_plane.gateway_service_url
}
```
