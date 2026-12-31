variable "project_id" {
  description = "The GCP project ID where resources will be provisioned"
  type        = string
}

variable "region" {
  description = "The GCP region for regional resources (Cloud Run, Domain Mapping)"
  type        = string
  default     = "europe-west1"
}

variable "service_name" {
  description = "The name of the Cloud Run service"
  type        = string
  default     = "docs-portal"
}

variable "image" {
  description = "The container image to deploy to Cloud Run"
  type        = string
}

variable "domain_name" {
  description = "The fully qualified custom domain name for the docs portal (e.g., docs.example.com). Leave empty to use Cloud Run default URI."
  type        = string
  default     = ""
}

variable "licensed_domains" {
  description = "List of corporate domains authorized to access the docs portal via IAP (e.g., ['example.com'] or ['domain:example.com'])"
  type        = list(string)
  default     = []
}

variable "iap_enabled" {
  description = "Whether to enable Identity-Aware Proxy (IAP) directly on the Cloud Run service"
  type        = bool
  default     = true
}

variable "iap_client_id" {
  description = "Optional OAuth 2.0 Client ID for Identity-Aware Proxy (IAP)"
  type        = string
  default     = ""
}

variable "iap_client_secret" {
  description = "Optional OAuth 2.0 Client Secret for Identity-Aware Proxy (IAP)"
  type        = string
  sensitive   = true
  default     = ""
}

variable "service_account_id" {
  description = "Optional custom service account ID (6-30 chars, lowercase letters, digits, hyphens). Leave empty to derive deterministically from service_name."
  type        = string
  default     = ""

  validation {
    condition     = var.service_account_id == "" || can(regex("^[a-z][a-z0-9-]{4,28}[a-z0-9]$", var.service_account_id))
    error_message = "service_account_id must be empty or 6-30 characters matching ^[a-z][a-z0-9-]{4,28}[a-z0-9]$ (start with a lowercase letter, contain only lowercase letters, digits, or hyphens, and end with a lowercase letter or digit). Leave empty to derive deterministically from service_name."
  }
}

variable "max_instances" {
  description = "The maximum number of instances for the Docs Portal service"
  type        = number
  default     = 3
}

