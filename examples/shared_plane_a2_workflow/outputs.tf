output "domain" {
  description = "The converged domain slug."
  value       = var.domain
}

output "product_urns" {
  description = "Data Product URNs discovered for this domain from Supercargo Hub."
  value       = [for p in data.supercargo_shared_plane_products.this.products : p.urn if p.urn != ""]
}

output "push_invoker_service_account_email" {
  description = "Deterministic sc-push-<domain> service account email shared by Pub/Sub push and repair relay."
  value       = module.shared_domain.push_invoker_service_account_email
}

output "raw_topic_name" {
  description = "Per-domain raw-shared-<domain> Pub/Sub topic name."
  value       = module.shared_domain.raw_topic_name
}

output "repair_relay_service_name" {
  description = "Cloud Run v2 service name of the domain repair relay."
  value       = module.shared_repair_relay.service_name
}

output "repair_relay_service_url" {
  description = "HTTPS URL of the domain repair relay."
  value       = module.shared_repair_relay.service_url
}

output "repair_gs_uri_prefix" {
  description = "GCS URI prefix accessible to the domain repair relay."
  value       = module.shared_repair_relay.repair_gs_uri_prefix
}
