# Option A2 Zero-Destroy Shared-Plane Domain Convergence Workflow

This directory provides a copy-paste reference Terraform root and GitHub Actions convergence workflow for **Option A2** shared-plane domain deployments:

1. **Product Discovery**: Queries `data "supercargo_shared_plane_products" "this"` from Supercargo Hub for `var.domain`.
2. **Domain Ingestion & BigQuery Landing**: Wires `module "shared_domain"` using the discovered `products` list (provisions `raw-shared-<domain>`, deterministic `sc-push-<domain>` SA, `dlq.<domain>`, and `<slug>_internal` tables + filtered `clean-shared` subscriptions).
3. **Prefix-Scoped Repair Relay**: Wires `module "shared_repair_relay"` with `push_invoker_sa_email = module.shared_domain.push_invoker_service_account_email` and `create_push_invoker_sa = false` so the domain repair relay shares the single exact-equality `sc-push-<domain>` identity and reads only `gs://<repair_bucket>/<domain>/`.
4. **Fail-Closed Zero-Destroy Plan Gate (`plan_gate.sh`)**: Inspects `terraform show -json tfplan` strictly **before** `terraform apply` and aborts any destructive (`delete`) or replacement (`["delete","create"]`, `["create","delete"]`) change unless an audited break-glass override is explicitly provided.
5. **Hub Provisioning State Feedback**: Reports `READY` or credential-scrubbed (`Bearer [REDACTED]`) `FAILED` status back to Supercargo Hub via `sc ops report-provisioning-state --product-urn <urn> --apply-run-id "$GITHUB_RUN_ID"`.

## Prerequisites

- **GCP Workload Identity Federation (WIF)**: Set repository/environment variables `GCP_WIF_PROVIDER`, `GCP_TERRAFORM_SA_EMAIL`, `GCP_PROJECT_ID`, `GCP_REGION`, `SUPERCARGO_HUB_ADDRESS`, `SUPERCARGO_HUB_AUDIENCE`, `SHARED_GATEWAY_SERVICE_NAME`, `SHARED_GATEWAY_URI`, and `SHARED_REPAIR_BUCKET` (plus optional `SUPERCARGO_HUB_IAP_CLIENT_ID` when Hub sits behind IAP).
- **`sc` CLI & Connect-RPC Hub URI**: The runner environment must have `sc` installed on `PATH` for `sc ops report-provisioning-state`. `SUPERCARGO_HUB_ADDRESS` must include the `https://` scheme so `SUPERCARGO_HUB_URI` resolves cleanly for Connect-RPC calls.
- **GitHub `setup-terraform` Wrapper Disabled**: Keep `terraform_wrapper: false` so `terraform show -json` and `terraform output -json` emit clean JSON without stdout wrapper banners.
- **`repository_dispatch` Payload Keys**: Hub dispatch events (`event_type: supercargo-product-converge`) supply `client_payload.domain` (required) and optional `client_payload.product_urn`. Break-glass inputs are strictly disabled on `repository_dispatch` and honored only via manual `workflow_dispatch`.
- **Terraform State Backend**: Add a `backend "gcs" {}` block in `versions.tf` configured for your per-domain state prefix before deploying to production.

## `plan_gate.sh` CLI & Exit Codes

```bash
terraform plan -out=tfplan
terraform show -json tfplan > tfplan.json
./plan_gate.sh [--allow-destructive true|false] [--audit-note <reason>] tfplan.json
```

| Exit Code | Meaning | Behavior |
| :---: | :--- | :--- |
| `0` | Safe plan or audited break-glass | Zero `delete` actions across `resource_changes`, or `allow_destructive_apply == "true"` with non-empty `break_glass_audit_note` on valid plan JSON. |
| `1` | Blocked destructive/replacement plan | At least one resource change contains `"delete"` in `change.actions` (including replacements) without a valid break-glass override. |
| `2` | Fail-closed input/validation error | Missing file, 0-byte input, malformed JSON, missing/non-array `resource_changes`, invalid `change.actions`, unrecognized `allow_destructive_apply` (e.g. `"TRUE"`), or break-glass missing a non-whitespace audit note. |

All diagnostic messages and break-glass audit logs scrub `Bearer <token>` patterns to `Bearer [REDACTED]`.
