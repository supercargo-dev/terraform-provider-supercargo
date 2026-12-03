locals {
  # Coalesce legacy dataproduct.yaml (input_ports) and *.product.sc.yaml (inputs) without altering dlt_ports.tf
  bento_candidate_ports = (
    try(local.manifest_content.input_ports, null) != null
    ? local.manifest_content.input_ports
    : (
      try(local.manifest_content.inputs, null) != null
      ? local.manifest_content.inputs
      : []
    )
  )

  bento_input_ports = {
    for port in local.bento_candidate_ports : port.name => port
    if can(port.source) && startswith(port.source, "bento://")
  }

  bento_lock_dir         = var.lock_dir != "" ? trimsuffix(var.lock_dir, "/") : "${dirname(var.manifest_file)}/.supercargo/lock"
  bento_slugged_lock_dir = "${local.bento_lock_dir}/${local.product_id}"
  bento_data_lock_dir    = trimsuffix(try(data.supercargo_data_product.this.lock_dir, ""), "/")
}

module "bento_ingress" {
  source   = "../bento_ingress"
  for_each = local.bento_input_ports

  project_id   = var.project_id
  region       = var.region
  product_slug = local.product_id
  port_name    = each.key
  environment  = var.environment
  name_suffix  = var.name_suffix
  source_uri   = each.value.source
  image        = var.bento_image
  bento_config_yaml = (
    fileexists("${local.bento_slugged_lock_dir}/bento/${each.key}.bento.yaml")
    ? file("${local.bento_slugged_lock_dir}/bento/${each.key}.bento.yaml")
    : (
      fileexists("${local.bento_lock_dir}/bento/${each.key}.bento.yaml")
      ? file("${local.bento_lock_dir}/bento/${each.key}.bento.yaml")
      : (
        local.bento_data_lock_dir != "" && fileexists("${local.bento_data_lock_dir}/bento/${each.key}.bento.yaml")
        ? file("${local.bento_data_lock_dir}/bento/${each.key}.bento.yaml")
        : try(each.value.bento_config_yaml, "")
      )
    )
  )
  credentials_secret           = try(each.value.credentials_secret, "")
  hub_endpoint                 = var.hub_address
  vault_endpoint               = var.kms_address
  dlq_report_endpoint          = "${var.hub_address}/v1/internal/bento-dlq-events"
  vendor_drift_endpoint        = "${var.hub_address}/v1/internal/vendor-drift-events"
  kafka_brokers                = try(join(",", each.value.bento_config.brokers), "")
  kafka_topic                  = try(each.value.bento_config.topic, "")
  kafka_consumer_group         = try(each.value.bento_config.consumer_group, "")
  pubsub_subscription          = try(each.value.bento_config.subscription, "")
  max_instances                = var.max_instances
  deletion_protection          = var.bento_deletion_protection
  enable_monitoring            = var.enable_infrastructure_alerts
  enable_infrastructure_alerts = var.enable_infrastructure_alerts
  alert_notification_channels  = var.alert_notification_channels
  hmac_reject_burst_threshold  = var.bento_hmac_reject_burst_threshold
  sla_tier                     = var.sla_tier
  labels                       = local.finops_labels
}
