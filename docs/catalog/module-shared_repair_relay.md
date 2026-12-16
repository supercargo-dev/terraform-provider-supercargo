---
type: "Supercargo Terraform Module"
title: "shared_repair_relay Module"
description: "Terraform module for deploying and configuring shared_repair_relay."
visibility: "customer"
tags: [terraform, module, okf]
---

# shared_repair_relay Module

Terraform module for deploying and configuring `shared_repair_relay`.

## Architecture & Data Flow

```mermaid
flowchart LR
    Inputs["Module Inputs"] --> Module["shared_repair_relay Module"]
    Module --> Resources["Managed Resources"]
    Module --> Outputs["Module Outputs"]
```

## Golden Path Usage

```terraform
module "shared_repair_relay" {
  source = "github.com/supercargo-dev/terraform-provider-supercargo//modules/shared_repair_relay"
  domain                   = var.domain
  project_id               = var.project_id
  region                   = var.region
  repair_bucket            = var.repair_bucket
  shared_gateway_url       = var.shared_gateway_url
}
```

## Configuration Variables

| Variable | Type | Default | Sensitive | Description |
| :--- | :--- | :--- | :--- | :--- |
| `authorized_invokers` | `list(string)` | `[]` | no | Explicit IAM members granted roles/run.invoker on the repair relay service (public principals are rejected). |
| `bento_config_path` | `string` | `"/etc/bento/repair_relay.yaml"` | no | Filesystem path inside the container to the repair relay Bento configuration YAML. |
| `container_cpu` | `string` | `"1"` | no | CPU limit for the Cloud Run v2 repair relay container. |
| `container_memory` | `string` | `"512Mi"` | no | Memory limit for the Cloud Run v2 repair relay container. |
| `create_push_invoker_sa` | `bool` | `false` | no | Whether to create the sc-push-<domain> service account in this module (set true only for standalone deployments without modules/shared_domain). |
| `deletion_protection` | `bool` | `false` | no | Whether to enable Cloud Run deletion protection on the repair relay service. |
| `domain` | `string` | *required* | no | The business domain slug for this repair relay (2-32 lowercase alphanumeric/hyphen chars). |
| `image` | `string` | `"ghcr.io/supercargo-dev/supercargo-bento:latest"` | no | Container image URI for the Supercargo Bento repair relay runtime. |
| `ingress_type` | `string` | `"INGRESS_TRAFFIC_ALL"` | no | Cloud Run v2 ingress setting for the repair relay service. |
| `labels` | `map(string)` | `{}` | no | Map of RFC-1035 compliant GCP resource labels (max 64 entries) applied to the Cloud Run v2 service. |
| `max_instances` | `number` | `3` | no | Maximum number of Cloud Run instances for both service-level and template-level scaling. |
| `project_id` | `string` | *required* | no | The GCP project ID hosting the domain repair relay Cloud Run v2 service. |
| `push_invoker_sa_email` | `string` | `""` | no | Optional existing Push Invoker service account email (e.g. module.shared_domain.push_invoker_service_account_email). Defaults to the deterministic sc-push-<domain> formula. |
| `region` | `string` | *required* | no | The GCP region for the Cloud Run v2 repair relay service. |
| `repair_bucket` | `string` | *required* | no | The raw GCS bucket name storing quarantined DLQ repair objects (must not include gs:// or slashes). |
| `service_name` | `string` | `""` | no | Optional custom Cloud Run v2 service name. Defaults to sc-repair-relay-<domain> (truncated to 63 chars). |
| `shared_gateway_audience` | `string` | `""` | no | Expected OIDC audience for repair relay requests sent to the Shared Gateway. Defaults to var.shared_gateway_url. |
| `shared_gateway_url` | `string` | *required* | no | The HTTPS base URL of the central Shared Gateway Cloud Run v2 service. |

## Module Outputs

| Output | Sensitive | Description |
| :--- | :--- | :--- |
| `repair_bucket` | no | The GCS bucket name holding quarantined repair objects. |
| `repair_gs_uri_prefix` | no | The full gs://<repair_bucket>/<domain>/ URI prefix accessible to this repair relay. |
| `repair_prefix` | no | The domain-scoped GCS object key prefix permitted by IAM condition (<domain>/). |
| `service_account_email` | no | The deterministic Push Invoker service account email bound to the repair relay. |
| `service_account_id` | no | The <=30-char Push Invoker service account ID bound to the repair relay. |
| `service_id` | no | The Cloud Run v2 resource ID of the domain repair relay. |
| `service_name` | no | The Cloud Run v2 service name of the domain repair relay. |
| `service_url` | no | The HTTPS URI of the domain repair relay Cloud Run v2 service. |

## Implementation
- Source Code: `modules/shared_repair_relay`
