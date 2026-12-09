package provider_test

import (
	"crypto/md5"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/hcl/v2/hclparse"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestModules_BentoIngress_CloudRunAndSecretMount(t *testing.T) {
	t.Parallel()
	bentoDir := filepath.Join("..", "..", "modules", "bento_ingress")

	t.Run("ModuleFilesExistAndParseCleanly", func(t *testing.T) {
		t.Parallel()
		tfFiles := []string{"versions.tf", "variables.tf", "main.tf", "iam.tf", "monitoring.tf", "outputs.tf"}
		for _, tf := range tfFiles {
			parser := hclparse.NewParser()
			path := filepath.Join(bentoDir, tf)
			_, body := parseHCLFileAST(t, parser, path)
			require.NotNil(t, body, "%s must parse into hclsyntax.Body", tf)
		}
		readmePath := filepath.Join(bentoDir, "README.md")
		readmeBytes, err := os.ReadFile(readmePath)
		require.NoError(t, err, "modules/bento_ingress/README.md must exist")
		assert.Contains(t, string(readmeBytes), "bento_ingress")
	})

	t.Run("CloudRunV2ScaleToZeroDualScalingProbesAndMounts", func(t *testing.T) {
		t.Parallel()
		parser := hclparse.NewParser()
		mainPath := filepath.Join(bentoDir, "main.tf")
		file, body := parseHCLFileAST(t, parser, mainPath)

		var svc *hclsyntax.Block
		var bqSecret, bqSecretVer *hclsyntax.Block
		localsAttrs := make(map[string]string)

		for _, block := range body.Blocks {
			switch block.Type {
			case "locals":
				for k, attr := range block.Body.Attributes {
					localsAttrs[k] = getExprSource(file, attr.Expr)
				}
			case "resource":
				if len(block.Labels) == 2 {
					switch block.Labels[0] + "." + block.Labels[1] {
					case "google_cloud_run_v2_service.bento":
						svc = block
					case "google_secret_manager_secret.bento_config":
						bqSecret = block
					case "google_secret_manager_secret_version.bento_config":
						bqSecretVer = block
					}
				}
			}
		}

		require.NotNil(t, svc, "main.tf must declare resource google_cloud_run_v2_service.bento")
		require.NotNil(t, bqSecret, "main.tf must declare port-scoped google_secret_manager_secret.bento_config")
		require.NotNil(t, bqSecretVer, "main.tf must declare google_secret_manager_secret_version.bento_config")

		// deletion_protection = var.deletion_protection
		delAttr, hasDel := svc.Body.Attributes["deletion_protection"]
		require.True(t, hasDel, "google_cloud_run_v2_service.bento must set deletion_protection")
		assert.Equal(t, "var.deletion_protection", getExprSource(file, delAttr.Expr))

		// Top-level scaling block: min_instance_count = 0, max_instance_count = var.max_instances
		var topScaling, tmplBlock *hclsyntax.Block
		for _, sub := range svc.Body.Blocks {
			switch sub.Type {
			case "scaling":
				topScaling = sub
			case "template":
				tmplBlock = sub
			}
		}
		require.NotNil(t, topScaling, "google_cloud_run_v2_service.bento must set top-level scaling block")
		assert.Equal(t, "0", getExprSource(file, topScaling.Body.Attributes["min_instance_count"].Expr))
		assert.Equal(t, "var.max_instances", getExprSource(file, topScaling.Body.Attributes["max_instance_count"].Expr))

		// Template scaling & deterministic service account
		require.NotNil(t, tmplBlock, "google_cloud_run_v2_service.bento must have template block")
		assert.Equal(t, "local.service_account_email", getExprSource(file, tmplBlock.Body.Attributes["service_account"].Expr))

		var tmplScaling, volBlock, containerBlock, sftpDynamicVol *hclsyntax.Block
		for _, sub := range tmplBlock.Body.Blocks {
			switch sub.Type {
			case "scaling":
				tmplScaling = sub
			case "volumes":
				volBlock = sub
			case "dynamic":
				if len(sub.Labels) == 1 && sub.Labels[0] == "volumes" {
					sftpDynamicVol = sub
				}
			case "containers":
				containerBlock = sub
			}
		}
		require.NotNil(t, tmplScaling, "template must define scaling block")
		assert.Equal(t, "0", getExprSource(file, tmplScaling.Body.Attributes["min_instance_count"].Expr))
		assert.Equal(t, "var.max_instances", getExprSource(file, tmplScaling.Body.Attributes["max_instance_count"].Expr))

		// Secret volume mounting google_secret_manager_secret.bento_config.secret_id -> config.yaml
		require.NotNil(t, volBlock, "template must define volumes block for /etc/bento")
		var secretVol *hclsyntax.Block
		for _, sub := range volBlock.Body.Blocks {
			if sub.Type == "secret" {
				secretVol = sub
				break
			}
		}
		require.NotNil(t, secretVol, "volumes must contain secret block")
		assert.Equal(t, "google_secret_manager_secret.bento_config.secret_id", getExprSource(file, secretVol.Body.Attributes["secret"].Expr))
		var itemsBlock *hclsyntax.Block
		for _, sub := range secretVol.Body.Blocks {
			if sub.Type == "items" {
				itemsBlock = sub
				break
			}
		}
		require.NotNil(t, itemsBlock, "secret volume must map items block")
		assert.Equal(t, `"config.yaml"`, getExprSource(file, itemsBlock.Body.Attributes["path"].Expr))
		assert.Equal(t, `"latest"`, getExprSource(file, itemsBlock.Body.Attributes["version"].Expr))

		// Conditional SFTP SSH key secret volume (read-only 0400 / 256 at non-overlapping /etc/bento-sftp)
		require.NotNil(t, sftpDynamicVol, "template must define dynamic volumes block for sftp-key")
		assert.Contains(t, getExprSource(file, sftpDynamicVol.Body.Attributes["for_each"].Expr), "local.mount_sftp_ssh_key_file")
		var sftpContent, sftpSecretVol, sftpItems *hclsyntax.Block
		for _, sub := range sftpDynamicVol.Body.Blocks {
			if sub.Type == "content" {
				sftpContent = sub
				break
			}
		}
		require.NotNil(t, sftpContent, "dynamic volumes must have content block")
		assert.Equal(t, `"sftp-key"`, getExprSource(file, sftpContent.Body.Attributes["name"].Expr))
		for _, sub := range sftpContent.Body.Blocks {
			if sub.Type == "secret" {
				sftpSecretVol = sub
				break
			}
		}
		require.NotNil(t, sftpSecretVol, "sftp-key volume must define secret block")
		assert.Equal(t, "local.credentials_secret_base", getExprSource(file, sftpSecretVol.Body.Attributes["secret"].Expr))
		assert.Equal(t, "256", getExprSource(file, sftpSecretVol.Body.Attributes["default_mode"].Expr))
		for _, sub := range sftpSecretVol.Body.Blocks {
			if sub.Type == "items" {
				sftpItems = sub
				break
			}
		}
		require.NotNil(t, sftpItems, "sftp-key secret volume must map items block")
		assert.Equal(t, `"sftp_key"`, getExprSource(file, sftpItems.Body.Attributes["path"].Expr))
		assert.Equal(t, "local.credentials_secret_version", getExprSource(file, sftpItems.Body.Attributes["version"].Expr))

		// Container: args, cpu_idle, /etc/bento mount, sftp-key mount, probes, unified env vars, transport-branched secret env
		require.NotNil(t, containerBlock, "template must define containers block")
		argsAttr, hasArgs := containerBlock.Body.Attributes["args"]
		require.True(t, hasArgs, "container must set args")
		assert.Equal(t, `["-c", "/etc/bento/config.yaml"]`, getExprSource(file, argsAttr.Expr))

		var resBlock, mountBlock, sftpMountDynamic *hclsyntax.Block
		staticEnvs := make(map[string]string)
		var hasTransportSecretDynamic, hasOptionalEnvDynamic bool
		for _, sub := range containerBlock.Body.Blocks {
			switch sub.Type {
			case "resources":
				resBlock = sub
			case "volume_mounts":
				mountBlock = sub
			case "env":
				if nameAttr, ok := sub.Body.Attributes["name"]; ok {
					envName := strings.Trim(getExprSource(file, nameAttr.Expr), `"`)
					if valAttr, ok := sub.Body.Attributes["value"]; ok {
						staticEnvs[envName] = getExprSource(file, valAttr.Expr)
					}
				}
			case "dynamic":
				if len(sub.Labels) == 1 && sub.Labels[0] == "volume_mounts" {
					sftpMountDynamic = sub
				} else if len(sub.Labels) == 1 && sub.Labels[0] == "env" {
					src := getExprSource(file, sub.Body.Attributes["for_each"].Expr)
					switch {
					case strings.Contains(src, "local.credentials_secret_env_name"):
						for _, contentBlk := range sub.Body.Blocks {
							if contentBlk.Type == "content" {
								if nAttr, ok := contentBlk.Body.Attributes["name"]; ok && getExprSource(file, nAttr.Expr) == "env.value" {
									hasTransportSecretDynamic = true
								}
							}
						}
					case strings.Contains(src, "local.optional_env_vars"):
						for _, contentBlk := range sub.Body.Blocks {
							if contentBlk.Type == "content" {
								nAttr, hasName := contentBlk.Body.Attributes["name"]
								vAttr, hasVal := contentBlk.Body.Attributes["value"]
								if hasName && hasVal &&
									getExprSource(file, nAttr.Expr) == "env.key" &&
									getExprSource(file, vAttr.Expr) == "env.value" {
									hasOptionalEnvDynamic = true
								}
							}
						}
					default:
						t.Errorf("unexpected dynamic env for_each expression: %s", src)
					}
				}
			}
		}

		require.NotNil(t, resBlock, "container must define resources block")
		assert.Equal(t, "true", getExprSource(file, resBlock.Body.Attributes["cpu_idle"].Expr))
		require.NotNil(t, mountBlock, "container must define volume_mounts block")
		assert.Equal(t, `"/etc/bento"`, getExprSource(file, mountBlock.Body.Attributes["mount_path"].Expr))
		require.NotNil(t, sftpMountDynamic, "container must define dynamic volume_mounts block for sftp-key")
		assert.Contains(t, getExprSource(file, sftpMountDynamic.Body.Attributes["for_each"].Expr), "local.mount_sftp_ssh_key_file")
		var sftpMountContent *hclsyntax.Block
		for _, sub := range sftpMountDynamic.Body.Blocks {
			if sub.Type == "content" {
				sftpMountContent = sub
				break
			}
		}
		require.NotNil(t, sftpMountContent)
		assert.Equal(t, `"sftp-key"`, getExprSource(file, sftpMountContent.Body.Attributes["name"].Expr))
		assert.Equal(t, `"/etc/bento-sftp"`, getExprSource(file, sftpMountContent.Body.Attributes["mount_path"].Expr))
		assert.True(t, hasTransportSecretDynamic, "container must inject transport-branched secret env via dynamic env block gated on local.credentials_secret_env_name")
		assert.True(t, hasOptionalEnvDynamic, "container must inject optional env vars via dynamic env block iterating local.optional_env_vars")

		requiredStaticEnvVars := []string{
			"GCP_PROJECT_ID",
			"CLEAN_TOPIC",
			"DLQ_TOPIC",
		}
		for _, envKey := range requiredStaticEnvVars {
			assert.Contains(t, staticEnvs, envKey, "container missing required static env var %s", envKey)
		}

		optionalEnvVars := []string{
			"HUB_ENDPOINT",
			"VAULT_ENDPOINT",
			"DLQ_REPORT_ENDPOINT",
			"VENDOR_DRIFT_ENDPOINT",
			"KAFKA_BROKERS",
			"KAFKA_TOPIC",
			"KAFKA_CONSUMER_GROUP",
			"KAFKA_TLS_ENABLED",
			"KAFKA_SASL_MECHANISM",
			"BENTO_KAFKA_USERNAME",
			"BENTO_SFTP_ADDRESS",
			"BENTO_SFTP_USERNAME",
			"BENTO_SFTP_KEY_PATH",
			"SFTP_WATCH_INTERVAL",
			"GCS_BUCKET",
			"GCS_PREFIX",
			"GCS_DELETE_ON_FINISH",
			"PUBSUB_SUBSCRIPTION",
		}
		optionalEnvLocalSrc := localsAttrs["optional_env_vars"]
		require.NotEmpty(t, optionalEnvLocalSrc, "locals must define optional_env_vars map filtered to non-empty values")
		assert.Contains(t, optionalEnvLocalSrc, `!= ""`)
		for _, envKey := range optionalEnvVars {
			assert.NotContains(t, staticEnvs, envKey, "optional env var %s must use dynamic env rather than unconditional static env", envKey)
			assert.Contains(t, optionalEnvLocalSrc, envKey, "local.optional_env_vars missing %s", envKey)
		}

		// Plan-time deterministic SA formula & secret /versions/ parsing in locals
		assert.Contains(t, localsAttrs["service_account_id"], "md5(local.candidate_sa)")
		assert.Contains(t, localsAttrs["credentials_secret_parts"], `split("/versions/"`)
	})

	t.Run("NoDynamicEmailInForEachOrCount", func(t *testing.T) {
		t.Parallel()
		for _, tf := range []string{"main.tf", "iam.tf", "monitoring.tf"} {
			parser := hclparse.NewParser()
			file, body := parseHCLFileAST(t, parser, filepath.Join(bentoDir, tf))
			for _, block := range body.Blocks {
				if block.Type == "resource" || block.Type == "module" {
					for _, meta := range []string{"count", "for_each"} {
						if attr, ok := block.Body.Attributes[meta]; ok {
							expr := getExprSource(file, attr.Expr)
							assert.NotContains(t, expr, ".email", "%s.%s %s must not reference dynamic .email", tf, strings.Join(block.Labels, "."), meta)
						}
					}
				}
			}
		}
	})
}

func TestModules_BentoIngress_LeastPrivilegeIAM(t *testing.T) {
	t.Parallel()
	bentoDir := filepath.Join("..", "..", "modules", "bento_ingress")
	parser := hclparse.NewParser()
	iamFile, iamBody := parseHCLFileAST(t, parser, filepath.Join(bentoDir, "iam.tf"))
	mainFile, mainBody := parseHCLFileAST(t, hclparse.NewParser(), filepath.Join(bentoDir, "main.tf"))

	resources := make(map[string]*hclsyntax.Block)
	for _, block := range iamBody.Blocks {
		if block.Type == "resource" && len(block.Labels) == 2 {
			resources[block.Labels[0]+"."+block.Labels[1]] = block
		}
	}

	// Verify no project-wide secretmanager.secretAccessor
	for key, block := range resources {
		if strings.HasPrefix(key, "google_project_iam_member.") {
			role := getExprSource(iamFile, block.Body.Attributes["role"].Expr)
			assert.NotEqual(t, `"roles/secretmanager.secretAccessor"`, role, "must never grant project-wide secretmanager.secretAccessor")
		}
	}

	// Verify conditional webhook_secret_accessor stripped of /versions/
	whIAM, ok := resources["google_secret_manager_secret_iam_member.webhook_secret_accessor"]
	require.True(t, ok, "iam.tf must declare google_secret_manager_secret_iam_member.webhook_secret_accessor")
	assert.Equal(t, "local.binds_credentials_secret ? 1 : 0", getExprSource(iamFile, whIAM.Body.Attributes["count"].Expr))
	assert.Equal(t, `"roles/secretmanager.secretAccessor"`, getExprSource(iamFile, whIAM.Body.Attributes["role"].Expr))
	assert.Equal(t, "local.credentials_secret_iam_id", getExprSource(iamFile, whIAM.Body.Attributes["secret_id"].Expr))

	// Verify port-scoped config secret IAM
	cfgIAM, ok := resources["google_secret_manager_secret_iam_member.bento_config_accessor"]
	require.True(t, ok, "iam.tf must declare google_secret_manager_secret_iam_member.bento_config_accessor")
	assert.Equal(t, "google_secret_manager_secret.bento_config.secret_id", getExprSource(iamFile, cfgIAM.Body.Attributes["secret_id"].Expr))
	assert.Equal(t, `"roles/secretmanager.secretAccessor"`, getExprSource(iamFile, cfgIAM.Body.Attributes["role"].Expr))

	// Verify Pub/Sub clean & dlq publishers + pubsub subscriber
	cleanPub, ok := resources["google_pubsub_topic_iam_member.bento_clean_publisher"]
	require.True(t, ok, "iam.tf must declare bento_clean_publisher")
	assert.Equal(t, `"roles/pubsub.publisher"`, getExprSource(iamFile, cleanPub.Body.Attributes["role"].Expr))

	dlqPub, ok := resources["google_pubsub_topic_iam_member.bento_dlq_publisher"]
	require.True(t, ok, "iam.tf must declare bento_dlq_publisher")
	assert.Equal(t, `"roles/pubsub.publisher"`, getExprSource(iamFile, dlqPub.Body.Attributes["role"].Expr))

	subIAM, ok := resources["google_pubsub_subscription_iam_member.bento_pubsub_subscriber"]
	require.True(t, ok, "iam.tf must declare bento_pubsub_subscriber for bento://pubsub ports")
	assert.Equal(t, `"roles/pubsub.subscriber"`, getExprSource(iamFile, subIAM.Body.Attributes["role"].Expr))
	assert.Contains(t, getExprSource(iamFile, subIAM.Body.Attributes["count"].Expr), "local.is_pubsub")

	// Verify ingress traffic uses INGRESS_TRAFFIC_ALL for webhook and internal for kafka/pubsub
	for _, block := range mainBody.Blocks {
		if block.Type == "locals" {
			ing := getExprSource(mainFile, block.Body.Attributes["ingress_traffic"].Expr)
			assert.Contains(t, ing, "INGRESS_TRAFFIC_ALL")
			assert.Contains(t, ing, "INGRESS_TRAFFIC_INTERNAL_ONLY")
		}
	}
}

func TestModules_BentoIngress_GCPLabelSafeMonitoring(t *testing.T) {
	t.Parallel()
	bentoDir := filepath.Join("..", "..", "modules", "bento_ingress")

	varsFile, varsBody := parseHCLFileAST(t, hclparse.NewParser(), filepath.Join(bentoDir, "variables.tf"))
	monFile, monBody := parseHCLFileAST(t, hclparse.NewParser(), filepath.Join(bentoDir, "monitoring.tf"))

	// Check configurable hmac_reject_burst_threshold variable
	var hmacVar *hclsyntax.Block
	for _, b := range varsBody.Blocks {
		if b.Type == "variable" && len(b.Labels) == 1 && b.Labels[0] == "hmac_reject_burst_threshold" {
			hmacVar = b
			break
		}
	}
	require.NotNil(t, hmacVar, "variables.tf must declare hmac_reject_burst_threshold")
	assert.Equal(t, "number", getExprSource(varsFile, hmacVar.Body.Attributes["type"].Expr))
	assert.Equal(t, "50", getExprSource(varsFile, hmacVar.Body.Attributes["default"].Expr))

	// Check locals sanitization (lowercase, no colons)
	localsMap := make(map[string]string)
	alerts := make(map[string]*hclsyntax.Block)
	for _, b := range monBody.Blocks {
		if b.Type == "locals" {
			for k, attr := range b.Body.Attributes {
				localsMap[k] = getExprSource(monFile, attr.Expr)
			}
		} else if b.Type == "resource" && len(b.Labels) == 2 && b.Labels[0] == "google_monitoring_alert_policy" {
			alerts[b.Labels[1]] = b
		}
	}

	assert.Contains(t, localsMap["label_product_slug"], "lower(var.product_slug)")
	assert.Contains(t, localsMap["label_port_name"], "lower(var.port_name)")
	assert.Contains(t, localsMap["label_environment"], "lower(var.environment)")
	assert.NotContains(t, localsMap["base_user_labels"], "asset_urn")
	assert.Contains(t, localsMap["sla_tier_labels"], `TIER_1`)
	assert.Contains(t, localsMap["sla_tier_labels"], `TIER_2`)
	assert.Contains(t, localsMap["sla_tier_labels"], `TIER_3`)
	assert.Contains(t, localsMap["sla_tier_label"], `var.sla_tier`)

	expectedAlerts := map[string]string{
		"bento_dlq_spike":         `"schema"`,
		"bento_5xx_errors":        `"infra"`,
		"bento_hmac_reject_burst": `"infra"`,
	}
	for name, expectedCat := range expectedAlerts {
		alert, ok := alerts[name]
		require.True(t, ok, "monitoring.tf missing google_monitoring_alert_policy.%s", name)
		assert.Equal(t, "var.alert_notification_channels", getExprSource(monFile, alert.Body.Attributes["notification_channels"].Expr))

		displaySrc := getExprSource(monFile, alert.Body.Attributes["display_name"].Expr)
		assert.Contains(t, displaySrc, "[${local.sla_tier_label}]", "%s display_name must interpolate local.sla_tier_label instead of hardcoded [Tier 1]", name)
		assert.NotContains(t, displaySrc, "[Tier 1]", "%s display_name must not hardcode [Tier 1]", name)

		labelsAttr, hasLabels := alert.Body.Attributes["user_labels"]
		require.True(t, hasLabels, "%s must define user_labels", name)
		labelsSrc := getExprSource(monFile, labelsAttr.Expr)
		assert.Contains(t, labelsSrc, "local.base_user_labels")
		assert.Contains(t, labelsSrc, "incident_category = "+expectedCat)
		assert.NotContains(t, labelsSrc, "asset_urn")
		assert.NotContains(t, labelsSrc, ":")

		var docBlock *hclsyntax.Block
		for _, sub := range alert.Body.Blocks {
			if sub.Type == "documentation" {
				docBlock = sub
				break
			}
		}
		require.NotNil(t, docBlock, "%s must define documentation block", name)
		docSrc := getExprSource(monFile, docBlock.Body.Attributes["content"].Expr)
		assert.Contains(t, docSrc, "gcloud")
		assert.LessOrEqual(t, len(docSrc), 800)
	}

	// Verify hmac alert uses var.hmac_reject_burst_threshold
	hmacAlert := alerts["bento_hmac_reject_burst"]
	hmacSrc := getExprSource(monFile, hmacAlert.Body.Attributes["display_name"].Expr)
	assert.Contains(t, strings.ToLower(hmacSrc), "hmac")
	assert.Contains(t, string(monFile.Bytes), "var.hmac_reject_burst_threshold")
}

func TestModules_DataProduct_BentoIngress(t *testing.T) {
	t.Parallel()
	dpDir := filepath.Join("..", "..", "modules", "data_product")

	bentoFile, bentoBody := parseHCLFileAST(t, hclparse.NewParser(), filepath.Join(dpDir, "bento_ports.tf"))
	varsFile, varsBody := parseHCLFileAST(t, hclparse.NewParser(), filepath.Join(dpDir, "variables.tf"))
	outFile, outBody := parseHCLFileAST(t, hclparse.NewParser(), filepath.Join(dpDir, "outputs.tf"))

	// Check locals in bento_ports.tf
	localsMap := make(map[string]string)
	var bentoMod *hclsyntax.Block
	for _, b := range bentoBody.Blocks {
		if b.Type == "locals" {
			for k, attr := range b.Body.Attributes {
				localsMap[k] = getExprSource(bentoFile, attr.Expr)
			}
		} else if b.Type == "module" && len(b.Labels) == 1 && b.Labels[0] == "bento_ingress" {
			bentoMod = b
		}
	}

	require.Contains(t, localsMap, "bento_input_ports", "bento_ports.tf must define local.bento_input_ports")
	assert.Contains(t, localsMap["bento_candidate_ports"], "input_ports")
	assert.Contains(t, localsMap["bento_candidate_ports"], "inputs")
	assert.Contains(t, localsMap["bento_input_ports"], `startswith(port.source, "bento://")`)
	assert.Contains(t, localsMap["bento_lock_dir"], "var.lock_dir")
	assert.Contains(t, localsMap["bento_lock_dir"], `${dirname(var.manifest_file)}/.supercargo/lock`)
	assert.Contains(t, localsMap["bento_slugged_lock_dir"], "local.bento_lock_dir")
	assert.Contains(t, localsMap["bento_slugged_lock_dir"], "local.product_id")

	require.NotNil(t, bentoMod, "bento_ports.tf must declare module bento_ingress")
	assert.Equal(t, `"../bento_ingress"`, getExprSource(bentoFile, bentoMod.Body.Attributes["source"].Expr))
	assert.Equal(t, "local.bento_input_ports", getExprSource(bentoFile, bentoMod.Body.Attributes["for_each"].Expr))
	assert.Equal(t, "var.project_id", getExprSource(bentoFile, bentoMod.Body.Attributes["project_id"].Expr))
	assert.Equal(t, "local.product_id", getExprSource(bentoFile, bentoMod.Body.Attributes["product_slug"].Expr))
	assert.Equal(t, "var.alert_notification_channels", getExprSource(bentoFile, bentoMod.Body.Attributes["alert_notification_channels"].Expr))
	assert.Equal(t, `"${var.hub_address}/v1/internal/vendor-drift-events"`, getExprSource(bentoFile, bentoMod.Body.Attributes["vendor_drift_endpoint"].Expr))

	// Verify all 12 new transport fields are forwarded into module.bento_ingress
	forwardedTransportAttrs := []string{
		"kafka_tls_enabled",
		"kafka_sasl_mechanism",
		"kafka_sasl_username",
		"sftp_address",
		"sftp_username",
		"sftp_auth_mode",
		"sftp_watch_interval",
		"gcs_bucket",
		"gcs_prefix",
		"delete_on_finish",
		"vpc_connector_id",
		"vpc_egress",
	}
	for _, attrName := range forwardedTransportAttrs {
		_, hasAttr := bentoMod.Body.Attributes[attrName]
		assert.True(t, hasAttr, "module.bento_ingress must forward %s", attrName)
	}

	// Must-Fix #2: Verify bento_config_yaml checks slugged lock path FIRST before legacy .supercargo/lock/bento/...
	unwrapParens := func(expr hclsyntax.Expression) hclsyntax.Expression {
		for {
			if p, ok := expr.(*hclsyntax.ParenthesesExpr); ok {
				expr = p.Expression
				continue
			}
			return expr
		}
	}
	bentoCfgExpr := unwrapParens(bentoMod.Body.Attributes["bento_config_yaml"].Expr)
	outerCond, ok := bentoCfgExpr.(*hclsyntax.ConditionalExpr)
	require.True(t, ok, "bento_config_yaml must be a conditional expression checking slugged lock dir first")
	assert.Contains(t, getExprSource(bentoFile, outerCond.Condition), `fileexists("${local.bento_slugged_lock_dir}/bento/${each.key}.bento.yaml")`)
	assert.Contains(t, getExprSource(bentoFile, outerCond.TrueResult), `file("${local.bento_slugged_lock_dir}/bento/${each.key}.bento.yaml")`)

	fallbackCond, ok := unwrapParens(outerCond.FalseResult).(*hclsyntax.ConditionalExpr)
	require.True(t, ok, "bento_config_yaml false branch must fall back to legacy/explicit lock_dir check")
	assert.Contains(t, getExprSource(bentoFile, fallbackCond.Condition), `fileexists("${local.bento_lock_dir}/bento/${each.key}.bento.yaml")`)
	assert.Contains(t, getExprSource(bentoFile, fallbackCond.TrueResult), `file("${local.bento_lock_dir}/bento/${each.key}.bento.yaml")`)
	assert.Contains(t, getExprSource(bentoFile, fallbackCond.FalseResult), `try(each.value.bento_config_yaml, "")`)

	// Check variables in data_product/variables.tf
	vars := make(map[string]*hclsyntax.Block)
	for _, b := range varsBody.Blocks {
		if b.Type == "variable" && len(b.Labels) == 1 {
			vars[b.Labels[0]] = b
		}
	}
	for _, reqVar := range []string{"environment", "bento_image", "bento_deletion_protection", "bento_hmac_reject_burst_threshold"} {
		_, exists := vars[reqVar]
		assert.True(t, exists, "data_product/variables.tf missing variable %s", reqVar)
	}
	assert.Equal(t, "50", getExprSource(varsFile, vars["bento_hmac_reject_burst_threshold"].Body.Attributes["default"].Expr))

	// Check outputs in data_product/outputs.tf
	outputs := make(map[string]*hclsyntax.Block)
	for _, b := range outBody.Blocks {
		if b.Type == "output" && len(b.Labels) == 1 {
			outputs[b.Labels[0]] = b
		}
	}
	for _, outName := range []string{"bento_service_urls", "bento_dlq_topics"} {
		blk, exists := outputs[outName]
		require.True(t, exists, "data_product/outputs.tf missing output %s", outName)
		assert.Contains(t, getExprSource(outFile, blk.Body.Attributes["value"].Expr), "module.bento_ingress")
	}

	// Check modules/README.md lists bento_ingress/
	readmeBytes, err := os.ReadFile(filepath.Join("..", "..", "modules", "README.md"))
	require.NoError(t, err)
	assert.Contains(t, string(readmeBytes), "bento_ingress/")
}

func TestModules_BentoIngress_PlanTimeFormulaMatrix(t *testing.T) {
	t.Parallel()

	deriveBentoSA := func(cand string) string {
		if len(cand) <= 30 {
			return cand
		}
		pfx := cand[:23]
		re := regexp.MustCompile("-+$")
		pfx = re.ReplaceAllString(pfx, "")
		hash := fmt.Sprintf("%x", md5.Sum([]byte(cand)))[:6]
		return pfx + "-" + hash
	}

	parseSecret := func(raw string) (secretID, version string, hasSecret bool) {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			return "", "", false
		}
		parts := strings.Split(trimmed, "/versions/")
		ver := "latest"
		if len(parts) > 1 && strings.TrimSpace(parts[1]) != "" {
			ver = parts[1]
		}
		return parts[0], ver, true
	}

	t.Run("ServiceAccountTruncation", func(t *testing.T) {
		t.Parallel()
		cases := []string{
			"bento-orders-stripe",
			"bento-orders-exactly-30-charss",
			"bento-orders-core-v2-very-long-webhook-port-name",
			"bento-sixteen-chars----boundary-test-port",
		}
		for _, c := range cases {
			got := deriveBentoSA(c)
			assert.LessOrEqual(t, len(got), 30)
			assert.NotContains(t, got, "--")
			assert.Regexp(t, `^[a-z0-9-]+$`, got)
		}
	})

	t.Run("CredentialsSecretVersionParsing", func(t *testing.T) {
		t.Parallel()
		s, v, ok := parseSecret("")
		assert.False(t, ok)
		assert.Empty(t, s)
		assert.Empty(t, v)

		s, v, ok = parseSecret("projects/p1/secrets/stripe-wh")
		assert.True(t, ok)
		assert.Equal(t, "projects/p1/secrets/stripe-wh", s)
		assert.Equal(t, "latest", v)

		s, v, ok = parseSecret("projects/p1/secrets/stripe-wh/versions/3")
		assert.True(t, ok)
		assert.Equal(t, "projects/p1/secrets/stripe-wh", s)
		assert.Equal(t, "3", v)
	})
}
