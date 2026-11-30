# Bento Ingress Terraform Module (`bento_ingress`)

Reusable Terraform module provisioning a scale-to-zero Google Cloud Run v2 service running a compiled WarpStream Bento pipeline (`/etc/bento/config.yaml`), port-scoped Secret Manager configuration, least-privilege IAM, Clean/DLQ Pub/Sub topics, and GCP-label-safe Cloud Monitoring alerts integrated with Hub's `MonitoringEventConsumer`.

## Architecture

- **Scale-to-Zero Cloud Run v2 (`google_cloud_run_v2_service.bento`)**:
  - Service name follows `sc-bento-<product_slug>-<port_name>` (truncated cleanly to 63 chars) for unambiguous Hub incident attribution.
  - Configures `cpu_idle = true`, `min_instance_count = 0`, and explicit `max_instance_count = var.max_instances` on both top-level `scaling` and `template[0].scaling`.
  - Mounts `google_secret_manager_secret.bento_config` as a directory at `/etc/bento` (`items { path = "config.yaml", version = "latest" }`) and runs with `args = ["-c", "/etc/bento/config.yaml"]`.
  - Injects `BENTO_WEBHOOK_SECRET` conditionally via `dynamic "env"` + `secret_key_ref` ONLY when `var.credentials_secret != ""`.
  - Decouples container image deployments via `lifecycle { ignore_changes = [template[0].containers[0].image, client, client_version] }`.
- **Least-Privilege IAM (`iam.tf`)**:
  - Deterministic 30-char MD5-truncated service account identity computed at plan time (`local.service_account_email`).
  - Port-scoped `roles/secretmanager.secretAccessor` on `/etc/bento/config.yaml` and conditional `var.credentials_secret` (stripping `/versions/...` cleanly). Never grants project-wide Secret Manager access.
  - Scoped `roles/pubsub.publisher` on Clean/DLQ topics and `roles/pubsub.subscriber` when `source_uri` begins with `bento://pubsub`.
- **GCP-Label-Safe Closed-Loop Monitoring (`monitoring.tf`)**:
  - Emits strictly lowercase GCP-safe `user_labels` (`product_slug`, `port_name`, `environment`, `incident_category`) without `asset_urn` or colons.
  - Provisions alert policies for DLQ spikes (`incident_category = "schema"`), Cloud Run 5xx errors (`incident_category = "infra"`), and configurable HTTP 401 HMAC reject bursts (`hmac_reject_burst_threshold`, default `50`, `incident_category = "infra"`).

## Usage

```hcl
module "bento_ingress" {
  source = "../../modules/bento_ingress"

  project_id                  = "my-gcp-project"
  region                      = "europe-west1"
  product_slug                = "orders"
  port_name                   = "stripe_events"
  source_uri                  = "bento://webhook/stripe"
  bento_config_yaml           = file(".supercargo/lock/bento/stripe_events.bento.yaml")
  credentials_secret          = "projects/my-gcp-project/secrets/stripe-webhook-secret"
  hub_endpoint                = "https://hub.internal.supercargo.net"
  vault_endpoint              = "https://vault.internal.supercargo.net"
  alert_notification_channels = ["projects/my-gcp-project/notificationChannels/12345"]
}
```
