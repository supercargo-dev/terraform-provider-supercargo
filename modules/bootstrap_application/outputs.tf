output "team_urn" {
  description = "The URN of the initial Supercargo team registered in Hub."
  value       = supercargo_team.initial.urn
}

output "kms_connection_id" {
  description = "The BigQuery Cloud Resource connection ID for Vault KMS decryption."
  value       = google_bigquery_connection.kms_conn.id
}

output "kms_connection_service_account" {
  description = "The Google-managed service account email for the BigQuery KMS connection."
  value       = google_bigquery_connection.kms_conn.cloud_resource[0].service_account_id
}

output "product_urn" {
  description = "The URN of the starter Data Product."
  value       = module.starter_data_product.product_urn
}

output "gateway_url" {
  description = "The Cloud Run URI of the starter Data Product Ingestion Gateway."
  value       = module.starter_data_product.gateway_url
}

output "gateway_service_name" {
  description = "The Cloud Run service name of the starter Data Product Ingestion Gateway."
  value       = module.starter_data_product.gateway_service_name
}

output "gateway_service_account_email" {
  description = "The service account email of the starter Data Product Ingestion Gateway."
  value       = module.starter_data_product.service_account_email
}

output "raw_topic_id" {
  description = "The Pub/Sub topic ID for raw starter Data Product ingestion events."
  value       = module.starter_data_product.raw_topic_id
}

output "clean_topic_id" {
  description = "The Pub/Sub topic ID for validated starter Data Product events."
  value       = module.starter_data_product.clean_topic_id
}

output "dlq_topic_id" {
  description = "The Pub/Sub Dead Letter Queue topic ID for the starter Data Product."
  value       = module.starter_data_product.dlq_topic_id
}

output "internal_dataset_id" {
  description = "The BigQuery dataset ID for private internal starter Data Product tables."
  value       = module.starter_data_product.internal_dataset_id
}

output "public_dataset_id" {
  description = "The BigQuery dataset ID for public starter Data Product output views."
  value       = module.starter_data_product.public_dataset_id
}
