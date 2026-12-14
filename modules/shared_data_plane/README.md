# `modules/shared_data_plane`

Provisions the central multi-tenant Supercargo Shared Data Plane chassis in a single Terraform state:

- **Shared Gateway (`google_cloud_run_v2_service.shared_gateway`)**: Request-based Cloud Run v2 (`cpu_idle = true`) with `/healthz` startup/liveness probes, `SHARED_CLEAN_TOPIC`, `SHARED_DLQ_TOPIC`, `MAX_INFLIGHT_PER_DOMAIN`, and `AUTH_ENFORCE`.
- **Shared Pub/Sub Topics**: `clean-shared` and `dlq-shared` with least-privilege topic-scoped `roles/pubsub.publisher` IAM for the Gateway service account and `gcp-sa-pubsub` DLQ publishing.
- **Central DLQ BigQuery Dataset & Union View**: `dlq` dataset, `gcp-sa-pubsub` dataset IAM (`roles/bigquery.dataEditor`, `roles/bigquery.metadataViewer`), and Day-0 safe `dlq_all` view.
- **Repair Staging Bucket**: `gs://<project_id>-sc-repair` with uniform bucket-level access, enforced public access prevention, and age-based lifecycle deletion.

## Usage

```hcl
module "shared_data_plane" {
  source = "github.com/supercargo-dev/terraform-provider-supercargo//modules/shared_data_plane"

  project_id     = "my-gcp-project"
  region         = "europe-west1"
  image          = "europe-west1-docker.pkg.dev/my-gcp-project/supercargo/gateway:latest"
  hub_address    = "https://hub.internal.example.com"
  vault_address  = "https://vault.internal.example.com"
  master_key_uri = "projects/my-gcp-project/locations/europe-west1/keyRings/sc/cryptoKeys/master"
  dlq_domains    = ["payments", "orders"]
}
```
