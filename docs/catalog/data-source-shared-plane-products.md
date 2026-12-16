---
type: "Supercargo Terraform Data Source"
title: "supercargo_shared_plane_products"
description: "Lists shared-plane Data Products registered in Supercargo Hub for per-domain shared infrastructure provisioning."
visibility: "customer"
tags: [terraform, data-source, okf]
---

# supercargo_shared_plane_products

Lists shared-plane Data Products registered in Supercargo Hub for per-domain shared infrastructure provisioning.

## Schema Attributes

| Attribute | Type | Required | Optional | Computed | Sensitive | Description |
| :--- | :--- | :--- | :--- | :--- | :--- | :--- |
| `domain` | `string` | no | yes | no | no | Optional business domain slug filter (^[a-z0-9][a-z0-9-]{0,30}[a-z0-9]$). Omit to query all shared-plane domains. |
| `id` | `string` | no | no | yes | no | Deterministic identifier for this shared-plane products query. |
| `products` | `list(object)` | no | no | yes | no | Sorted list of shared-plane data products and their internal landing table specifications. |
| `products.*.domain` | `string` | no | no | yes | no | Resolved business domain slug for the Data Product. |
| `products.*.internal_tables` | `list(object)` | no | no | yes | no | Sorted list of internal BigQuery landing table specifications for this product. |
| `products.*.internal_tables.*.bq_schema_json` | `string` | no | no | yes | no | BigQuery JSON schema definition for the landing table. |
| `products.*.internal_tables.*.contract_urn` | `string` | no | no | yes | no | Data Contract URN backing this landing table. |
| `products.*.internal_tables.*.dataset_id` | `string` | no | no | yes | no | Target BigQuery internal dataset ID (<slug_underscored>_internal). |
| `products.*.internal_tables.*.input_port_name` | `string` | no | no | yes | no | Input port name. |
| `products.*.internal_tables.*.record_name` | `string` | no | no | yes | no | Logical record name. |
| `products.*.internal_tables.*.table_id` | `string` | no | no | yes | no | Target BigQuery internal table ID. |
| `products.*.owner_team` | `string` | no | no | yes | no | Owning IDP team name. |
| `products.*.provisioning_state` | `string` | no | no | yes | no | Current Hub provisioning state string. |
| `products.*.push_invoker_sa` | `string` | no | no | yes | no | Deterministic GCP push invoker service account email for the domain. |
| `products.*.raw_topic` | `string` | no | no | yes | no | Canonical shared-plane raw Pub/Sub topic name (raw-shared-<domain>). |
| `products.*.slug` | `string` | no | no | yes | no | Data Product slug identifier. |
| `products.*.urn` | `string` | no | no | yes | no | Globally unique Data Product URN. |
| `project_id` | `string` | no | yes | no | no | Optional central GCP project ID used to derive deterministic push_invoker_sa emails when omitted by product manifests. |
| `provisioning_state` | `string` | no | yes | no | no | Optional provisioning state filter (PENDING, PROVISIONING, READY, FAILED, or full PROVISIONING_STATE_* proto name). |

## Implementation
- Source Code: `internal/provider`
