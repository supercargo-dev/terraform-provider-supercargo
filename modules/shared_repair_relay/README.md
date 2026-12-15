# `modules/shared_repair_relay`

Provisions an isolated, domain-scoped Cloud Run v2 DLQ repair relay (`core/plugins/bento` running `/etc/bento/repair_relay.yaml`) that replays quarantined objects from `<repair_bucket>/<domain>/` back through the central Shared Gateway provisioned by `modules/shared_data_plane`:

- **Prefix-Scoped GCS `objectViewer` Isolation**: Grants `roles/storage.objectViewer` on `var.repair_bucket` to `sc-push-<domain>` strictly constrained by the GCP IAM condition `resource.name.startsWith("projects/_/buckets/<repair_bucket>/objects/<domain>/")`, preventing cross-domain object reads.
- **Deterministic `sc-push-<domain>` Runtime Identity**: Attaches `push_invoker_sa_email` (typically supplied from `module.shared_domain.push_invoker_service_account_email` with `create_push_invoker_sa = false`, or derived using the deterministic 30-char SHA-256 formula) so metadata-server OIDC tokens (`SHARED_GATEWAY_AUDIENCE`) pass Shared Gateway AuthZ.
- **Zero-Scale Cloud Run v2 Contract**: Configures `cpu_idle = true`, matching service and template scaling (`min_instance_count = 0`, `max_instance_count = var.max_instances`), `/healthz` startup/liveness probes, explicit `authorized_invokers` IAM bindings (rejecting public principals), and zero project-level IAM bindings.

## Usage

```hcl
module "payments_repair_relay" {
  source = "github.com/supercargo-dev/terraform-provider-supercargo//modules/shared_repair_relay"

  project_id            = "my-gcp-project"
  region                = "europe-west1"
  domain                = "payments"
  shared_gateway_url    = module.shared_data_plane.gateway_service_url
  repair_bucket         = module.shared_data_plane.repair_bucket_name
  push_invoker_sa_email = module.payments_domain.push_invoker_service_account_email

  depends_on = [module.payments_domain]
}
```
