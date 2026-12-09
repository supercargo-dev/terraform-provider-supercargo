# Bento Ingress Terraform Module (`bento_ingress`)

Reusable Terraform module provisioning a scale-to-zero Google Cloud Run v2 service running a compiled WarpStream Bento pipeline (`/etc/bento/config.yaml`), port-scoped Secret Manager configuration, least-privilege IAM, Clean/DLQ Pub/Sub topics, and GCP-label-safe Cloud Monitoring alerts integrated with Hub's `MonitoringEventConsumer`.

## Architecture

- **Scale-to-Zero Cloud Run v2 (`google_cloud_run_v2_service.bento`)**:
  - Service name follows `sc-bento-<product_slug>-<port_name>` (truncated cleanly to 63 chars) for unambiguous Hub incident attribution.
  - Configures `cpu_idle = true`, `min_instance_count = 0`, and explicit `max_instance_count = var.max_instances` on both top-level `scaling` and `template[0].scaling`.
  - Mounts `google_secret_manager_secret.bento_config` as a directory at `/etc/bento` (`items { path = "config.yaml", version = "latest" }`) and runs with `args = ["-c", "/etc/bento/config.yaml"]`.
  - Routes `var.credentials_secret` strictly by transport branch (`bento://webhook*`, `bento://kafka` SASL, `bento://sftp` password/SSH key) without leaking unrelated env vars or secret material across transports.
  - Supports optional Serverless VPC Access (`vpc_connector_id`, `vpc_egress`) via conditional `dynamic "vpc_access"` and defaults non-public transports (`kafka`, `sftp`, `gcs`, `pubsub`) to `INGRESS_TRAFFIC_INTERNAL_ONLY` while allowing explicit `ingress_traffic` overrides.
  - Enforces fail-closed Terraform `lifecycle.precondition` checks for required SASL usernames, Secret Manager references, and `sftp_auth_mode`.
  - Decouples container image deployments via `lifecycle { ignore_changes = [template[0].containers[0].image, client, client_version] }`.
- **Transport Matrix**:

  | Transport (`source_uri`) | Auth / Sub-Mode | Secret Binding (`credentials_secret`) | Plain Env Bindings | Ingress & IAM |
  | :--- | :--- | :--- | :--- | :--- |
  | `bento://webhook[/<provider>]` | HMAC / default | Env `BENTO_WEBHOOK_SECRET` | Common endpoints | `INGRESS_TRAFFIC_ALL` (overrideable); `secretAccessor` on `credentials_secret` |
  | `bento://browser` | JWT / AppCheck | None | Common endpoints | `INGRESS_TRAFFIC_ALL` (overrideable); optional `allUsers` invoker |
  | `bento://kafka` | `""` or `"none"` | None | `KAFKA_BROKERS`, `KAFKA_TOPIC`, `KAFKA_CONSUMER_GROUP`, `KAFKA_TLS_ENABLED` | `INGRESS_TRAFFIC_INTERNAL_ONLY`; no `allUsers` |
  | `bento://kafka` | `PLAIN`, `SCRAM-SHA-256`, `SCRAM-SHA-512` | Env `BENTO_KAFKA_PASSWORD` | Above + `KAFKA_SASL_MECHANISM`, `BENTO_KAFKA_USERNAME` | `INGRESS_TRAFFIC_INTERNAL_ONLY`; `secretAccessor` on `credentials_secret` |
  | `bento://kafka` | `OAUTHBEARER` | Env `BENTO_KAFKA_TOKEN` | Above + `KAFKA_SASL_MECHANISM="OAUTHBEARER"` | `INGRESS_TRAFFIC_INTERNAL_ONLY`; `secretAccessor` on `credentials_secret` |
  | `bento://sftp` | `"password"` | Env `BENTO_SFTP_PASSWORD` | `BENTO_SFTP_ADDRESS`, `BENTO_SFTP_USERNAME`, `SFTP_WATCH_INTERVAL` | `INGRESS_TRAFFIC_INTERNAL_ONLY`; `secretAccessor` on `credentials_secret` |
  | `bento://sftp` | `"ssh_key"` | Volume `sftp-key` (`0400` / `default_mode = 256`) at `/etc/bento-sftp/sftp_key` | Above + `BENTO_SFTP_KEY_PATH="/etc/bento-sftp/sftp_key"` | `INGRESS_TRAFFIC_INTERNAL_ONLY`; `secretAccessor` on `credentials_secret` |
  | `bento://gcs` | N/A | None | `GCS_BUCKET`, `GCS_PREFIX`, `GCS_DELETE_ON_FINISH` | `INGRESS_TRAFFIC_INTERNAL_ONLY`; `roles/storage.objectViewer` (`objectAdmin` if `delete_on_finish = true`) |
  | `bento://pubsub` | N/A | None | `PUBSUB_SUBSCRIPTION` | `INGRESS_TRAFFIC_INTERNAL_ONLY`; `roles/pubsub.subscriber` |

- **Least-Privilege IAM (`iam.tf`)**:
  - Deterministic 30-char MD5-truncated service account identity computed at plan time (`local.service_account_email`).
  - Port-scoped `roles/secretmanager.secretAccessor` on `/etc/bento/config.yaml` and conditional `var.credentials_secret` (stripping `/versions/...` cleanly) only when the active transport binds a secret. Never grants project-wide Secret Manager access.
  - Scoped `roles/pubsub.publisher` on Clean/DLQ topics, `roles/pubsub.subscriber` for `bento://pubsub`, and `google_storage_bucket_iam_member.bento_gcs_accessor` (`roles/storage.objectViewer` by default, `roles/storage.objectAdmin` strictly when `delete_on_finish = true`) for `bento://gcs`.
- **GCP-Label-Safe Closed-Loop Monitoring (`monitoring.tf`)**:
  - Emits strictly lowercase GCP-safe `user_labels` (`product_slug`, `port_name`, `environment`, `incident_category`) without `asset_urn` or colons.
  - Provisions alert policies for DLQ spikes (`incident_category = "schema"`), Cloud Run 5xx errors (`incident_category = "infra"`), and configurable HTTP 401 HMAC reject bursts (`hmac_reject_burst_threshold`, default `50`, `incident_category = "infra"`).

## Transport, SFTP, GCS & VPC Variables

| Variable | Type | Default | Description |
| :--- | :--- | :--- | :--- |
| `kafka_tls_enabled` | `bool` | `true` | Enables TLS for `bento://kafka` (`KAFKA_TLS_ENABLED`). |
| `kafka_sasl_mechanism` | `string` | `""` | Kafka SASL mechanism (`""`, `"none"`, `"PLAIN"`, `"SCRAM-SHA-256"`, `"SCRAM-SHA-512"`, `"OAUTHBEARER"`). |
| `kafka_sasl_username` | `string` | `""` | Kafka SASL username (`BENTO_KAFKA_USERNAME`), required for password SASL mechanisms. |
| `sftp_address` | `string` | `""` | SFTP `host:port` endpoint (`BENTO_SFTP_ADDRESS`). |
| `sftp_username` | `string` | `""` | SFTP username (`BENTO_SFTP_USERNAME`). |
| `sftp_auth_mode` | `string` | `""` | SFTP auth mode (`""`, `"ssh_key"`, `"password"`). |
| `sftp_watch_interval` | `string` | `"30s"` | Positive Go duration for SFTP polling (`SFTP_WATCH_INTERVAL`). |
| `gcs_bucket` | `string` | `""` | GCS bucket name or `gs://bucket` URI (`GCS_BUCKET` and bucket IAM). |
| `gcs_prefix` | `string` | `""` | Optional GCS object prefix (`GCS_PREFIX`). |
| `delete_on_finish` | `bool` | `false` | Sets `GCS_DELETE_ON_FINISH` and escalates bucket IAM to `roles/storage.objectAdmin` when `true`. |
| `vpc_connector_id` | `string` | `""` | Optional Serverless VPC Access connector ID attached via `vpc_access`. |
| `vpc_egress` | `string` | `"PRIVATE_RANGES_ONLY"` | Cloud Run VPC egress mode (`PRIVATE_RANGES_ONLY` or `ALL_TRAFFIC`). |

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
