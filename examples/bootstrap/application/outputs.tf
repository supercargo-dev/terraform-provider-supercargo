output "team_urn" {
  description = "The URN of the initial Supercargo team registered in Hub."
  value       = module.bootstrap_application.team_urn
}

output "kms_connection_id" {
  description = "The BigQuery Cloud Resource connection ID for Vault KMS decryption."
  value       = module.bootstrap_application.kms_connection_id
}

output "kms_connection_service_account" {
  description = "The Google-managed service account email for the BigQuery KMS connection."
  value       = module.bootstrap_application.kms_connection_service_account
}

output "product_urn" {
  description = "The URN of the starter Data Product."
  value       = module.bootstrap_application.product_urn
}

output "gateway_url" {
  description = "The Cloud Run URI of the starter Data Product Ingestion Gateway."
  value       = module.bootstrap_application.gateway_url
}

output "gateway_service_name" {
  description = "The Cloud Run service name of the starter Data Product Ingestion Gateway."
  value       = module.bootstrap_application.gateway_service_name
}

output "gateway_service_account_email" {
  description = "The service account email of the starter Data Product Ingestion Gateway."
  value       = module.bootstrap_application.gateway_service_account_email
}

output "raw_topic_id" {
  description = "The Pub/Sub topic ID for raw starter Data Product ingestion events."
  value       = module.bootstrap_application.raw_topic_id
}

output "clean_topic_id" {
  description = "The Pub/Sub topic ID for validated starter Data Product events."
  value       = module.bootstrap_application.clean_topic_id
}

output "dlq_topic_id" {
  description = "The Pub/Sub Dead Letter Queue topic ID for the starter Data Product."
  value       = module.bootstrap_application.dlq_topic_id
}

output "internal_dataset_id" {
  description = "The BigQuery dataset ID for private internal starter Data Product tables."
  value       = module.bootstrap_application.internal_dataset_id
}

output "public_dataset_id" {
  description = "The BigQuery dataset ID for public starter Data Product output views."
  value       = module.bootstrap_application.public_dataset_id
}
