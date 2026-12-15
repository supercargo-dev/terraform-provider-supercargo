variable "project_id" {
  description = "GCP project ID hosting the shared data plane and per-domain resources."
  type        = string
}

variable "region" {
  description = "GCP region for Cloud Run v2 and Pub/Sub resources."
  type        = string
  default     = "europe-west1"
}

variable "domain" {
  description = "Business domain slug to converge (e.g. 'payments', 'orders')."
  type        = string
}

variable "hub_address" {
  description = "Supercargo Hub gRPC/HTTPS endpoint queried by data.supercargo_shared_plane_products."
  type        = string
}

variable "hub_oidc_audience" {
  description = "Optional OIDC audience for authenticating to Supercargo Hub."
  type        = string
  default     = ""
}

variable "shared_gateway_service_name" {
  description = "Cloud Run v2 service name of the central Shared Gateway."
  type        = string
}

variable "shared_gateway_uri" {
  description = "HTTPS base URI of the central Shared Gateway."
  type        = string
}

variable "repair_bucket" {
  description = "Raw GCS bucket name provisioned by modules/shared_data_plane for quarantined DLQ repair objects."
  type        = string
}

variable "provisioning_state" {
  description = "Optional provisioning state filter for data.supercargo_shared_plane_products (empty queries all states)."
  type        = string
  default     = ""
}

variable "labels" {
  description = "RFC-1035 compliant GCP resource labels applied to domain resources."
  type        = map(string)
  default     = {}
}
