# Supercargo Terraform Provider

**Intent:** Custom Terraform provider code for managing Supercargo platform resources via Infrastructure as Code.

## Key Capabilities
- **Resource Management:** Terraform definitions for managing `DataProduct`, `ContractVersion`, `Team`, and `GatewayConfig` resources in the Supercargo Hub.
- **Data Sources:** Ability to query existing contracts and products from Terraform using data sources.
- **Provider Framework:** Built using the standard Hashicorp Terraform Plugin Framework.

## Knowledge Catalog
To learn more about the specific Terraform resources and modules provided by this package, consult the [Open Knowledge Format (OKF) Catalog](docs/catalog/index.md).

## Agent Constraints
- **Idempotency:** All resources defined here must be strictly idempotent when interacting with the Hub API.

## Local Development & Offline Validation

This repository shares the same `Makefile` targets locally and in GitHub Actions CI (`.github/workflows/ci.yml`).

### Makefile Targets

| Target | Behavior |
| :--- | :--- |
| `make fmt` | Formats Go (`gofmt -w .`) and Terraform (`terraform fmt -recursive`). |
| `make fmt-check` | Fails non-zero and prints offending `.go` files + `Run 'make fmt'` to `stderr` if any Go files are unformatted. |
| `make lint` | Runs `fmt-check`, `terraform fmt -check -recursive`, and `bash -n scripts/*.sh`. |
| `make vet` | Runs `go vet ./...` with `GOWORK=off` and writable `GOCACHE`/`GOTMPDIR` fallbacks. |
| `make test` | Runs `go test -race ./...` and `./scripts/test_hygiene.sh`. |
| `make seed-plugin-cache` | Seeds the local Terraform plugin mirror (`hashicorp/google`, `google-beta`, `time`, `random`) when `ALLOW_NETWORK=1` is set; fails closed otherwise. |
| `make validate` | Compiles `terraform-provider-supercargo`, writes a `0600` `.terraformrc` with `dev_overrides` + `filesystem_mirror` (no `direct {}`), and validates `modules/*/` offline in a temporary staging copy so the git worktree stays clean. |
| `make hygiene` | Runs `lint`, `vet`, `test`, and `validate` in sequence. |

### One-Time Offline Mirror Setup

Seed the local plugin mirror once with network access (default `TF_PLUGIN_CACHE_DIR=~/.terraform.d/plugin-cache`):

```bash
ALLOW_NETWORK=1 make seed-plugin-cache
```

After seeding, `make validate` and `make hygiene` run completely offline without contacting `registry.terraform.io`. If the mirror is missing or incomplete, `make validate` fails closed (`exit 1`) with remediation instructions.

### CI Parity, Monorepo `GOWORK=off`, & Darwin Seatbelt Notes

- **CI Parity:** `.github/workflows/ci.yml` pins Terraform `1.5.7` (`terraform_wrapper: false`) in both `go-test` and `terraform-validate`, caches `~/.terraform.d/plugin-cache` via `actions/cache@v4`, gates `ALLOW_NETWORK=1 make seed-plugin-cache` strictly on cache misses, and executes the exact `make fmt-check`, `make vet`, `make test`, `make lint`, and `make validate` targets.
- **Monorepo `go.work` Isolation:** `Makefile` and `scripts/go_env.sh` export `GOWORK=off` and `CHECKPOINT_DISABLE=1` so Go commands inside the supercargo monorepo worktree resolve `terraform-provider-supercargo/go.mod` directly.
- **Darwin Seatbelt Sandbox (`BypassSandbox: false`):**
  - When `~/.terraform.d` is blocked by sandbox permissions (`EPERM`) and `~/.cache/terraform/plugin-cache` is already seeded, `scripts/tf_validate.sh` falls back to `~/.cache/terraform/plugin-cache`; otherwise it retains `~/.terraform.d/plugin-cache` and fails closed.
  - Because Seatbelt denies `connect()` on `AF_UNIX`/`AF_INET` sockets, `go-plugin` `GetProviderSchema` RPC calls during live `terraform validate` across `modules/*/` require an unsandboxed local shell (after `ALLOW_NETWORK=1 make seed-plugin-cache`) or CI `terraform-validate`; inside Seatbelt, `make lint vet test` and fail-closed `make validate` checks verify the offline hygiene pipeline.
