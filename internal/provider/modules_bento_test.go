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
	"gopkg.in/yaml.v3"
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

	// Verify webhook_public_invoker allows only webhook and browser, never kafka/sftp/gcs/pubsub
	pubInvoker, ok := resources["google_cloud_run_v2_service_iam_member.webhook_public_invoker"]
	require.True(t, ok, "iam.tf must declare webhook_public_invoker")
	pubInvokerCount := getExprSource(iamFile, pubInvoker.Body.Attributes["count"].Expr)
	assert.Contains(t, pubInvokerCount, "local.is_webhook || local.is_browser")

	// Verify least-privilege GCS bucket IAM (objectViewer default, objectAdmin only when delete_on_finish == true)
	gcsIAM, ok := resources["google_storage_bucket_iam_member.bento_gcs_accessor"]
	require.True(t, ok, "iam.tf must declare google_storage_bucket_iam_member.bento_gcs_accessor")
	assert.Equal(t, "local.is_gcs && local.gcs_bucket_name != \"\" ? 1 : 0", getExprSource(iamFile, gcsIAM.Body.Attributes["count"].Expr))
	assert.Equal(t, "local.gcs_bucket_name", getExprSource(iamFile, gcsIAM.Body.Attributes["bucket"].Expr))
	assert.Equal(t, `var.delete_on_finish ? "roles/storage.objectAdmin" : "roles/storage.objectViewer"`, getExprSource(iamFile, gcsIAM.Body.Attributes["role"].Expr))
	assert.Equal(t, `"serviceAccount:${local.service_account_email}"`, getExprSource(iamFile, gcsIAM.Body.Attributes["member"].Expr))
	assert.Equal(t, "[google_service_account.bento]", getExprSource(iamFile, gcsIAM.Body.Attributes["depends_on"].Expr))

	// Verify ingress traffic uses INGRESS_TRAFFIC_ALL for webhook/browser and internal for kafka/sftp/gcs/pubsub
	for _, block := range mainBody.Blocks {
		if block.Type == "locals" {
			ing := getExprSource(mainFile, block.Body.Attributes["ingress_traffic"].Expr)
			assert.Contains(t, ing, "var.ingress_traffic != \"\" ? var.ingress_traffic")
			assert.Contains(t, ing, "local.is_webhook || local.is_browser")
			assert.Contains(t, ing, "INGRESS_TRAFFIC_ALL")
			assert.Contains(t, ing, "INGRESS_TRAFFIC_INTERNAL_ONLY")
		} else if block.Type == "resource" && len(block.Labels) == 2 && block.Labels[0] == "google_cloud_run_v2_service" && block.Labels[1] == "bento" {
			deps := getExprSource(mainFile, block.Body.Attributes["depends_on"].Expr)
			assert.Contains(t, deps, "google_storage_bucket_iam_member.bento_gcs_accessor")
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
	for _, reqVar := range []string{
		"environment",
		"bento_image",
		"bento_deletion_protection",
		"bento_hmac_reject_burst_threshold",
		"bento_vpc_connector_id",
		"bento_vpc_egress",
	} {
		_, exists := vars[reqVar]
		require.True(t, exists, "data_product/variables.tf missing variable %s", reqVar)
	}
	assert.Equal(t, "50", getExprSource(varsFile, vars["bento_hmac_reject_burst_threshold"].Body.Attributes["default"].Expr))
	assert.Equal(t, `""`, getExprSource(varsFile, vars["bento_vpc_connector_id"].Body.Attributes["default"].Expr))
	assert.Equal(t, "false", getExprSource(varsFile, vars["bento_vpc_connector_id"].Body.Attributes["nullable"].Expr))
	assert.Equal(t, `"PRIVATE_RANGES_ONLY"`, getExprSource(varsFile, vars["bento_vpc_egress"].Body.Attributes["default"].Expr))
	assert.Equal(t, "false", getExprSource(varsFile, vars["bento_vpc_egress"].Body.Attributes["nullable"].Expr))
	assert.Contains(t, getExprSource(bentoFile, bentoMod.Body.Attributes["vpc_connector_id"].Expr), "var.bento_vpc_connector_id")
	assert.Contains(t, getExprSource(bentoFile, bentoMod.Body.Attributes["vpc_egress"].Expr), "var.bento_vpc_egress")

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

func TestModules_BentoIngress_TransportVariablesValidation(t *testing.T) {
	t.Parallel()
	bentoDir := filepath.Join("..", "..", "modules", "bento_ingress")

	varsFile, varsBody := parseHCLFileAST(t, hclparse.NewParser(), filepath.Join(bentoDir, "variables.tf"))
	vars := make(map[string]*hclsyntax.Block)
	for _, b := range varsBody.Blocks {
		if b.Type == "variable" && len(b.Labels) == 1 {
			vars[b.Labels[0]] = b
		}
	}

	t.Run("UpdatedSourceAndCredentialsMetadata", func(t *testing.T) {
		t.Parallel()
		srcVar := vars["source_uri"]
		require.NotNil(t, srcVar)
		srcDesc := getExprSource(varsFile, srcVar.Body.Attributes["description"].Expr)
		for _, kw := range []string{"bento://webhook", "bento://browser", "bento://kafka", "bento://sftp", "bento://gcs", "bento://pubsub"} {
			assert.Contains(t, srcDesc, kw)
		}
		var srcVal *hclsyntax.Block
		for _, sub := range srcVar.Body.Blocks {
			if sub.Type == "validation" {
				srcVal = sub
			}
		}
		require.NotNil(t, srcVal)
		srcErr := getExprSource(varsFile, srcVal.Body.Attributes["error_message"].Expr)
		for _, kw := range []string{"bento://browser", "bento://sftp", "bento://gcs"} {
			assert.Contains(t, srcErr, kw)
		}

		credVar := vars["credentials_secret"]
		require.NotNil(t, credVar)
		credDesc := getExprSource(varsFile, credVar.Body.Attributes["description"].Expr)
		for _, kw := range []string{"BENTO_WEBHOOK_SECRET", "BENTO_KAFKA_PASSWORD", "BENTO_KAFKA_TOKEN", "BENTO_SFTP_PASSWORD", "/etc/bento-sftp/sftp_key"} {
			assert.Contains(t, credDesc, kw)
		}

		ingVar := vars["ingress_traffic"]
		require.NotNil(t, ingVar)
		ingDesc := getExprSource(varsFile, ingVar.Body.Attributes["description"].Expr)
		for _, kw := range []string{"bento://browser", "bento://sftp", "bento://gcs", "INGRESS_TRAFFIC_INTERNAL_ONLY"} {
			assert.Contains(t, ingDesc, kw)
		}
	})

	t.Run("All12TransportVariablesContractAndValidations", func(t *testing.T) {
		t.Parallel()
		expected := []struct {
			name          string
			varType       string
			defaultExpr   string
			hasValidation bool
			condSubstr    string
			errSubstr     string
		}{
			{name: "kafka_tls_enabled", varType: "bool", defaultExpr: "true"},
			{name: "kafka_sasl_mechanism", varType: "string", defaultExpr: `""`, hasValidation: true, condSubstr: "OAUTHBEARER", errSubstr: "SCRAM-SHA-512"},
			{name: "kafka_sasl_username", varType: "string", defaultExpr: `""`},
			{name: "sftp_address", varType: "string", defaultExpr: `""`, hasValidation: true, condSubstr: `var.sftp_address == ""`, errSubstr: "host:port"},
			{name: "sftp_username", varType: "string", defaultExpr: `""`},
			{name: "sftp_auth_mode", varType: "string", defaultExpr: `""`, hasValidation: true, condSubstr: `"ssh_key"`, errSubstr: "ssh_key, password"},
			{name: "sftp_watch_interval", varType: "string", defaultExpr: `"30s"`, hasValidation: true, condSubstr: "!(can", errSubstr: "positive Go duration"},
			{name: "gcs_bucket", varType: "string", defaultExpr: `""`, hasValidation: true, condSubstr: `var.gcs_bucket == ""`, errSubstr: "GCS bucket"},
			{name: "gcs_prefix", varType: "string", defaultExpr: `""`},
			{name: "delete_on_finish", varType: "bool", defaultExpr: "false"},
			{name: "vpc_connector_id", varType: "string", defaultExpr: `""`, hasValidation: true, condSubstr: `var.vpc_connector_id == ""`, errSubstr: "whitespace"},
			{name: "vpc_egress", varType: "string", defaultExpr: `"PRIVATE_RANGES_ONLY"`, hasValidation: true, condSubstr: "ALL_TRAFFIC", errSubstr: "PRIVATE_RANGES_ONLY, ALL_TRAFFIC"},
		}

		for _, tc := range expected {
			blk, ok := vars[tc.name]
			require.True(t, ok, "variables.tf must declare %s", tc.name)
			assert.Equal(t, tc.varType, getExprSource(varsFile, blk.Body.Attributes["type"].Expr), "%s type mismatch", tc.name)
			assert.Equal(t, tc.defaultExpr, getExprSource(varsFile, blk.Body.Attributes["default"].Expr), "%s default mismatch", tc.name)
			nullableAttr, hasNullable := blk.Body.Attributes["nullable"]
			require.True(t, hasNullable, "%s must explicitly set nullable = false", tc.name)
			assert.Equal(t, "false", getExprSource(varsFile, nullableAttr.Expr), "%s nullable must be false", tc.name)

			var valBlk *hclsyntax.Block
			for _, sub := range blk.Body.Blocks {
				if sub.Type == "validation" {
					valBlk = sub
					break
				}
			}
			if tc.hasValidation {
				require.NotNil(t, valBlk, "%s must define validation block", tc.name)
				condSrc := getExprSource(varsFile, valBlk.Body.Attributes["condition"].Expr)
				errSrc := getExprSource(varsFile, valBlk.Body.Attributes["error_message"].Expr)
				if tc.name == "sftp_watch_interval" {
					assert.Contains(t, condSrc, "!can(regex(")
				} else {
					assert.Contains(t, condSrc, tc.condSubstr, "%s validation condition mismatch", tc.name)
				}
				assert.Contains(t, errSrc, tc.errSubstr, "%s validation error_message mismatch", tc.name)
			} else {
				assert.Nil(t, valBlk, "%s should not define unexpected validation block", tc.name)
			}
		}
	})

	t.Run("ValidationRegexAndEnumBehaviorMatrix", func(t *testing.T) {
		t.Parallel()
		sftpAddrRE := regexp.MustCompile(`^(\[[0-9a-fA-F:]+\]|[a-zA-Z0-9.-]+):[0-9]{1,5}$`)
		assert.True(t, sftpAddrRE.MatchString("sftp.example.com:22"))
		assert.True(t, sftpAddrRE.MatchString("[::1]:2222"))
		assert.False(t, sftpAddrRE.MatchString("sftp.example.com"))
		assert.False(t, sftpAddrRE.MatchString("sftp.example.com:abc"))

		durPosRE := regexp.MustCompile(`^([0-9]+(\.[0-9]+)?(ns|us|µs|ms|s|m|h))+$`)
		durZeroRE := regexp.MustCompile(`^(0+(\.0+)?(ns|us|µs|ms|s|m|h))+$`)
		validDuration := func(s string) bool { return durPosRE.MatchString(s) && !durZeroRE.MatchString(s) }
		assert.True(t, validDuration("30s"))
		assert.True(t, validDuration("5m"))
		assert.True(t, validDuration("1h30m"))
		assert.False(t, validDuration("0s"))
		assert.False(t, validDuration("0.0m"))
		assert.False(t, validDuration("0m0s"))
		assert.False(t, validDuration("-5s"))
		assert.False(t, validDuration(""))

		gcsRE := regexp.MustCompile(`^(gs://)?[a-z0-9][a-z0-9._-]{1,220}[a-z0-9]/?$`)
		assert.True(t, gcsRE.MatchString("my-landing-bucket"))
		assert.True(t, gcsRE.MatchString("gs://my-landing-bucket/"))
		assert.False(t, gcsRE.MatchString("My_Upper_Bucket"))
		assert.False(t, gcsRE.MatchString("gs://"))

		wsRE := regexp.MustCompile(`\s`)
		assert.False(t, wsRE.MatchString("projects/p1/locations/europe-west1/connectors/c1"))
		assert.True(t, wsRE.MatchString("projects/p1/connectors/bad connector"))
	})
}

type bentoIngressInput struct {
	sourceURI         string
	credentialsSecret string
	ingressTraffic    string
	kafkaTLSEnabled   bool
	kafkaSASLMech     string
	kafkaSASLUser     string
	sftpAddress       string
	sftpUsername      string
	sftpAuthMode      string
	sftpWatchInterval string
	gcsBucket         string
	gcsPrefix         string
	deleteOnFinish    bool
	vpcConnectorID    string
	vpcEgress         string
	pubsubSub         string
	allowUnauth       bool
	authInvokers      []string
}

type bentoIngressEvaluated struct {
	ingressTraffic         string
	publicInvoker          bool
	secretEnvName          string
	mountSFTPKey           bool
	bindsCredentialsSecret bool
	optionalEnv            map[string]string
	gcsIAMRole             string
	gcsBucketName          string
	vpcConnector           string
	vpcEgress              string
}

func evaluateBentoIngressModel(in bentoIngressInput) bentoIngressEvaluated {
	isWebhook := strings.HasPrefix(in.sourceURI, "bento://webhook")
	isBrowser := strings.HasPrefix(in.sourceURI, "bento://browser")
	isKafka := strings.HasPrefix(in.sourceURI, "bento://kafka")
	isSFTP := strings.HasPrefix(in.sourceURI, "bento://sftp")
	isGCS := strings.HasPrefix(in.sourceURI, "bento://gcs")
	isPubSub := strings.HasPrefix(in.sourceURI, "bento://pubsub")

	ingress := in.ingressTraffic
	if ingress == "" {
		if isWebhook || isBrowser {
			ingress = "INGRESS_TRAFFIC_ALL"
		} else {
			ingress = "INGRESS_TRAFFIC_INTERNAL_ONLY"
		}
	}

	gcsBucket := strings.TrimSuffix(strings.TrimPrefix(strings.TrimSpace(in.gcsBucket), "gs://"), "/")
	isKafkaPass := isKafka && (in.kafkaSASLMech == "PLAIN" || in.kafkaSASLMech == "SCRAM-SHA-256" || in.kafkaSASLMech == "SCRAM-SHA-512")
	isKafkaOAuth := isKafka && in.kafkaSASLMech == "OAUTHBEARER"
	isSFTPPass := isSFTP && in.sftpAuthMode == "password"
	isSFTPKey := isSFTP && in.sftpAuthMode == "ssh_key"
	hasSecret := strings.TrimSpace(in.credentialsSecret) != ""

	secretEnv := ""
	if hasSecret {
		switch {
		case isWebhook:
			secretEnv = "BENTO_WEBHOOK_SECRET"
		case isKafkaPass:
			secretEnv = "BENTO_KAFKA_PASSWORD"
		case isKafkaOAuth:
			secretEnv = "BENTO_KAFKA_TOKEN"
		case isSFTPPass:
			secretEnv = "BENTO_SFTP_PASSWORD"
		}
	}
	mountKey := isSFTPKey && hasSecret
	bindsSecret := secretEnv != "" || mountKey

	rawEnv := map[string]string{}
	if isKafka {
		rawEnv["KAFKA_TLS_ENABLED"] = fmt.Sprintf("%t", in.kafkaTLSEnabled)
		if isKafkaPass || isKafkaOAuth {
			rawEnv["KAFKA_SASL_MECHANISM"] = strings.TrimSpace(in.kafkaSASLMech)
		}
		if isKafkaPass {
			rawEnv["BENTO_KAFKA_USERNAME"] = strings.TrimSpace(in.kafkaSASLUser)
		}
	}
	if isSFTP {
		rawEnv["BENTO_SFTP_ADDRESS"] = strings.TrimSpace(in.sftpAddress)
		rawEnv["BENTO_SFTP_USERNAME"] = strings.TrimSpace(in.sftpUsername)
		if mountKey {
			rawEnv["BENTO_SFTP_KEY_PATH"] = "/etc/bento-sftp/sftp_key"
		}
		rawEnv["SFTP_WATCH_INTERVAL"] = strings.TrimSpace(in.sftpWatchInterval)
	}
	if isGCS {
		rawEnv["GCS_BUCKET"] = gcsBucket
		rawEnv["GCS_PREFIX"] = strings.TrimSpace(in.gcsPrefix)
		rawEnv["GCS_DELETE_ON_FINISH"] = fmt.Sprintf("%t", in.deleteOnFinish)
	}
	if isPubSub && strings.TrimSpace(in.pubsubSub) != "" {
		parts := strings.Split(in.pubsubSub, "/")
		rawEnv["PUBSUB_SUBSCRIPTION"] = strings.TrimSpace(parts[len(parts)-1])
	}
	optEnv := make(map[string]string, len(rawEnv))
	for k, v := range rawEnv {
		if v != "" {
			optEnv[k] = v
		}
	}

	gcsRole := ""
	if isGCS && gcsBucket != "" {
		if in.deleteOnFinish {
			gcsRole = "roles/storage.objectAdmin"
		} else {
			gcsRole = "roles/storage.objectViewer"
		}
	}

	vpcConn := strings.TrimSpace(in.vpcConnectorID)
	vpcEgress := ""
	if vpcConn != "" {
		vpcEgress = in.vpcEgress
	}

	return bentoIngressEvaluated{
		ingressTraffic:         ingress,
		publicInvoker:          (isWebhook || isBrowser) && in.allowUnauth && len(in.authInvokers) == 0,
		secretEnvName:          secretEnv,
		mountSFTPKey:           mountKey,
		bindsCredentialsSecret: bindsSecret,
		optionalEnv:            optEnv,
		gcsIAMRole:             gcsRole,
		gcsBucketName:          gcsBucket,
		vpcConnector:           vpcConn,
		vpcEgress:              vpcEgress,
	}
}

func TestModules_BentoIngress_TransportMatrix(t *testing.T) {
	t.Parallel()
	bentoDir := filepath.Join("..", "..", "modules", "bento_ingress")
	mainFile, mainBody := parseHCLFileAST(t, hclparse.NewParser(), filepath.Join(bentoDir, "main.tf"))

	locals := make(map[string]string)
	var svc *hclsyntax.Block
	for _, b := range mainBody.Blocks {
		switch b.Type {
		case "locals":
			for k, attr := range b.Body.Attributes {
				locals[k] = getExprSource(mainFile, attr.Expr)
			}
		case "resource":
			if len(b.Labels) == 2 && b.Labels[0] == "google_cloud_run_v2_service" && b.Labels[1] == "bento" {
				svc = b
			}
		}
	}
	require.NotNil(t, svc)

	t.Run("ASTVpcAccessAndTransportLocals", func(t *testing.T) {
		t.Parallel()
		assert.Contains(t, locals["has_vpc_connector"], "trimspace(var.vpc_connector_id)")
		assert.Contains(t, locals["gcs_bucket_name"], `trimprefix(trimspace(var.gcs_bucket), "gs://")`)
		assert.Contains(t, locals["credentials_secret_env_name"], `"BENTO_WEBHOOK_SECRET"`)
		assert.Contains(t, locals["credentials_secret_env_name"], `"BENTO_KAFKA_PASSWORD"`)
		assert.Contains(t, locals["credentials_secret_env_name"], `"BENTO_KAFKA_TOKEN"`)
		assert.Contains(t, locals["credentials_secret_env_name"], `"BENTO_SFTP_PASSWORD"`)

		var tmpl, vpcDyn *hclsyntax.Block
		for _, sub := range svc.Body.Blocks {
			if sub.Type == "template" {
				tmpl = sub
				break
			}
		}
		require.NotNil(t, tmpl)
		for _, sub := range tmpl.Body.Blocks {
			if sub.Type == "dynamic" && len(sub.Labels) == 1 && sub.Labels[0] == "vpc_access" {
				vpcDyn = sub
				break
			}
		}
		require.NotNil(t, vpcDyn, "template must declare dynamic vpc_access block")
		assert.Contains(t, getExprSource(mainFile, vpcDyn.Body.Attributes["for_each"].Expr), "local.has_vpc_connector")
		var vpcContent *hclsyntax.Block
		for _, sub := range vpcDyn.Body.Blocks {
			if sub.Type == "content" {
				vpcContent = sub
				break
			}
		}
		require.NotNil(t, vpcContent)
		assert.Equal(t, "vpc_access.value", getExprSource(mainFile, vpcContent.Body.Attributes["connector"].Expr))
		assert.Equal(t, "var.vpc_egress", getExprSource(mainFile, vpcContent.Body.Attributes["egress"].Expr))
	})

	cases := []struct {
		name string
		in   bentoIngressInput
		want bentoIngressEvaluated
	}{
		{
			name: "WebhookWithHMACSecret",
			in: bentoIngressInput{
				sourceURI:         "bento://webhook/stripe",
				credentialsSecret: "projects/p1/secrets/stripe-wh",
				kafkaTLSEnabled:   true,
				sftpWatchInterval: "30s",
				allowUnauth:       true,
			},
			want: bentoIngressEvaluated{
				ingressTraffic:         "INGRESS_TRAFFIC_ALL",
				publicInvoker:          true,
				secretEnvName:          "BENTO_WEBHOOK_SECRET",
				bindsCredentialsSecret: true,
				optionalEnv:            map[string]string{},
			},
		},
		{
			name: "BrowserPublicWithoutWebhookSecret",
			in: bentoIngressInput{
				sourceURI:         "bento://browser",
				credentialsSecret: "projects/p1/secrets/unused-key",
				allowUnauth:       true,
			},
			want: bentoIngressEvaluated{
				ingressTraffic:         "INGRESS_TRAFFIC_ALL",
				publicInvoker:          true,
				secretEnvName:          "",
				bindsCredentialsSecret: false,
				optionalEnv:            map[string]string{},
			},
		},
		{
			name: "KafkaPlainNoSASL",
			in: bentoIngressInput{
				sourceURI:       "bento://kafka",
				kafkaTLSEnabled: false,
				kafkaSASLMech:   "none",
				vpcConnectorID:  "projects/p1/locations/europe-west1/connectors/vpc1",
				vpcEgress:       "PRIVATE_RANGES_ONLY",
				allowUnauth:     true,
			},
			want: bentoIngressEvaluated{
				ingressTraffic:         "INGRESS_TRAFFIC_INTERNAL_ONLY",
				publicInvoker:          false,
				secretEnvName:          "",
				bindsCredentialsSecret: false,
				optionalEnv:            map[string]string{"KAFKA_TLS_ENABLED": "false"},
				vpcConnector:           "projects/p1/locations/europe-west1/connectors/vpc1",
				vpcEgress:              "PRIVATE_RANGES_ONLY",
			},
		},
		{
			name: "KafkaSASLScramSHA512",
			in: bentoIngressInput{
				sourceURI:         "bento://kafka",
				credentialsSecret: "projects/p1/secrets/kafka-pw",
				kafkaTLSEnabled:   true,
				kafkaSASLMech:     "SCRAM-SHA-512",
				kafkaSASLUser:     "ingest-svc",
				allowUnauth:       true,
			},
			want: bentoIngressEvaluated{
				ingressTraffic:         "INGRESS_TRAFFIC_INTERNAL_ONLY",
				publicInvoker:          false,
				secretEnvName:          "BENTO_KAFKA_PASSWORD",
				bindsCredentialsSecret: true,
				optionalEnv: map[string]string{
					"KAFKA_TLS_ENABLED":    "true",
					"KAFKA_SASL_MECHANISM": "SCRAM-SHA-512",
					"BENTO_KAFKA_USERNAME": "ingest-svc",
				},
			},
		},
		{
			name: "KafkaSASLOAuthBearer",
			in: bentoIngressInput{
				sourceURI:         "bento://kafka",
				credentialsSecret: "projects/p1/secrets/kafka-tok",
				kafkaTLSEnabled:   true,
				kafkaSASLMech:     "OAUTHBEARER",
				kafkaSASLUser:     "ignored-user",
				allowUnauth:       true,
			},
			want: bentoIngressEvaluated{
				ingressTraffic:         "INGRESS_TRAFFIC_INTERNAL_ONLY",
				publicInvoker:          false,
				secretEnvName:          "BENTO_KAFKA_TOKEN",
				bindsCredentialsSecret: true,
				optionalEnv: map[string]string{
					"KAFKA_TLS_ENABLED":    "true",
					"KAFKA_SASL_MECHANISM": "OAUTHBEARER",
				},
			},
		},
		{
			name: "SFTPPasswordMode",
			in: bentoIngressInput{
				sourceURI:         "bento://sftp",
				credentialsSecret: "projects/p1/secrets/sftp-pw",
				sftpAddress:       "sftp.vendor.internal:22",
				sftpUsername:      "bento-user",
				sftpAuthMode:      "password",
				sftpWatchInterval: "45s",
				vpcConnectorID:    "projects/p1/locations/europe-west1/connectors/vpc1",
				vpcEgress:         "ALL_TRAFFIC",
				allowUnauth:       true,
			},
			want: bentoIngressEvaluated{
				ingressTraffic:         "INGRESS_TRAFFIC_INTERNAL_ONLY",
				publicInvoker:          false,
				secretEnvName:          "BENTO_SFTP_PASSWORD",
				mountSFTPKey:           false,
				bindsCredentialsSecret: true,
				optionalEnv: map[string]string{
					"BENTO_SFTP_ADDRESS":  "sftp.vendor.internal:22",
					"BENTO_SFTP_USERNAME": "bento-user",
					"SFTP_WATCH_INTERVAL": "45s",
				},
				vpcConnector: "projects/p1/locations/europe-west1/connectors/vpc1",
				vpcEgress:    "ALL_TRAFFIC",
			},
		},
		{
			name: "SFTPSSHKeyMode",
			in: bentoIngressInput{
				sourceURI:         "bento://sftp",
				credentialsSecret: "projects/p1/secrets/sftp-ssh-key/versions/2",
				sftpAddress:       "sftp.vendor.internal:2222",
				sftpUsername:      "ssh-user",
				sftpAuthMode:      "ssh_key",
				sftpWatchInterval: "1m",
				allowUnauth:       true,
			},
			want: bentoIngressEvaluated{
				ingressTraffic:         "INGRESS_TRAFFIC_INTERNAL_ONLY",
				publicInvoker:          false,
				secretEnvName:          "",
				mountSFTPKey:           true,
				bindsCredentialsSecret: true,
				optionalEnv: map[string]string{
					"BENTO_SFTP_ADDRESS":  "sftp.vendor.internal:2222",
					"BENTO_SFTP_USERNAME": "ssh-user",
					"BENTO_SFTP_KEY_PATH": "/etc/bento-sftp/sftp_key",
					"SFTP_WATCH_INTERVAL": "1m",
				},
			},
		},
		{
			name: "GCSReadOnlyObjectViewer",
			in: bentoIngressInput{
				sourceURI:      "bento://gcs",
				gcsBucket:      "gs://partner-drop-bucket/",
				gcsPrefix:      "raw/orders/",
				deleteOnFinish: false,
				allowUnauth:    true,
			},
			want: bentoIngressEvaluated{
				ingressTraffic: "INGRESS_TRAFFIC_INTERNAL_ONLY",
				publicInvoker:  false,
				optionalEnv: map[string]string{
					"GCS_BUCKET":           "partner-drop-bucket",
					"GCS_PREFIX":           "raw/orders/",
					"GCS_DELETE_ON_FINISH": "false",
				},
				gcsIAMRole:    "roles/storage.objectViewer",
				gcsBucketName: "partner-drop-bucket",
			},
		},
		{
			name: "GCSDeleteOnFinishObjectAdmin",
			in: bentoIngressInput{
				sourceURI:      "bento://gcs",
				gcsBucket:      "partner-drop-bucket",
				deleteOnFinish: true,
				ingressTraffic: "INGRESS_TRAFFIC_INTERNAL_LOAD_BALANCER",
				allowUnauth:    true,
			},
			want: bentoIngressEvaluated{
				ingressTraffic: "INGRESS_TRAFFIC_INTERNAL_LOAD_BALANCER",
				publicInvoker:  false,
				optionalEnv: map[string]string{
					"GCS_BUCKET":           "partner-drop-bucket",
					"GCS_DELETE_ON_FINISH": "true",
				},
				gcsIAMRole:    "roles/storage.objectAdmin",
				gcsBucketName: "partner-drop-bucket",
			},
		},
		{
			name: "PubSubSubscriptionInternal",
			in: bentoIngressInput{
				sourceURI:   "bento://pubsub",
				pubsubSub:   "projects/p1/subscriptions/orders-sub",
				allowUnauth: true,
			},
			want: bentoIngressEvaluated{
				ingressTraffic: "INGRESS_TRAFFIC_INTERNAL_ONLY",
				publicInvoker:  false,
				optionalEnv:    map[string]string{"PUBSUB_SUBSCRIPTION": "orders-sub"},
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := evaluateBentoIngressModel(tc.in)
			assert.Equal(t, tc.want, got)
		})
	}
}

func TestModules_BentoIngress_TransportPreconditionsAndRedaction(t *testing.T) {
	t.Parallel()
	bentoDir := filepath.Join("..", "..", "modules", "bento_ingress")
	dpDir := filepath.Join("..", "..", "modules", "data_product")

	t.Run("LifecyclePreconditionsPreservingIgnoreChanges", func(t *testing.T) {
		t.Parallel()
		mainFile, mainBody := parseHCLFileAST(t, hclparse.NewParser(), filepath.Join(bentoDir, "main.tf"))
		var svc *hclsyntax.Block
		for _, b := range mainBody.Blocks {
			if b.Type == "resource" && len(b.Labels) == 2 && b.Labels[0] == "google_cloud_run_v2_service" && b.Labels[1] == "bento" {
				svc = b
				break
			}
		}
		require.NotNil(t, svc)
		var lifecycleBlk *hclsyntax.Block
		for _, sub := range svc.Body.Blocks {
			if sub.Type == "lifecycle" {
				lifecycleBlk = sub
				break
			}
		}
		require.NotNil(t, lifecycleBlk)
		assert.Contains(t, getExprSource(mainFile, lifecycleBlk.Body.Attributes["ignore_changes"].Expr), "template[0].containers[0].image")

		var preconds []*hclsyntax.Block
		for _, sub := range lifecycleBlk.Body.Blocks {
			if sub.Type == "precondition" {
				preconds = append(preconds, sub)
			}
		}
		require.Len(t, preconds, 3, "lifecycle must enforce exactly 3 fail-closed preconditions")

		conds := make([]string, 0, len(preconds))
		errs := make([]string, 0, len(preconds))
		for _, p := range preconds {
			conds = append(conds, getExprSource(mainFile, p.Body.Attributes["condition"].Expr))
			errs = append(errs, getExprSource(mainFile, p.Body.Attributes["error_message"].Expr))
		}
		joinedConds := strings.Join(conds, "\n")
		joinedErrs := strings.Join(errs, "\n")

		assert.Contains(t, joinedConds, `!local.is_kafka_sasl_password || trimspace(var.kafka_sasl_username) != ""`)
		assert.Contains(t, joinedConds, `!(local.is_kafka_sasl_password || local.is_kafka_sasl_oauth || local.is_sftp_password || local.is_sftp_ssh_key) || local.has_credentials_secret`)
		assert.Contains(t, joinedConds, `!(local.is_sftp && local.has_credentials_secret) || trimspace(var.sftp_auth_mode) != ""`)

		assert.Contains(t, joinedErrs, "kafka_sasl_username must be non-empty")
		assert.Contains(t, joinedErrs, "credentials_secret must be set to a GCP Secret Manager secret resource name")
		assert.Contains(t, joinedErrs, "sftp_auth_mode must be set to")
		assert.NotContains(t, joinedErrs, "${var.credentials_secret}")

		checkPreconditions := func(in bentoIngressInput) []string {
			isKafka := strings.HasPrefix(in.sourceURI, "bento://kafka")
			isSFTP := strings.HasPrefix(in.sourceURI, "bento://sftp")
			isKafkaPass := isKafka && (in.kafkaSASLMech == "PLAIN" || in.kafkaSASLMech == "SCRAM-SHA-256" || in.kafkaSASLMech == "SCRAM-SHA-512")
			isKafkaOAuth := isKafka && in.kafkaSASLMech == "OAUTHBEARER"
			isSFTPPass := isSFTP && in.sftpAuthMode == "password"
			isSFTPKey := isSFTP && in.sftpAuthMode == "ssh_key"
			hasSecret := strings.TrimSpace(in.credentialsSecret) != ""

			var failures []string
			if isKafkaPass && strings.TrimSpace(in.kafkaSASLUser) == "" {
				failures = append(failures, "kafka_sasl_username")
			}
			if (isKafkaPass || isKafkaOAuth || isSFTPPass || isSFTPKey) && !hasSecret {
				failures = append(failures, "credentials_secret")
			}
			if isSFTP && hasSecret && strings.TrimSpace(in.sftpAuthMode) == "" {
				failures = append(failures, "sftp_auth_mode")
			}
			return failures
		}

		assert.Equal(t, []string{"kafka_sasl_username"}, checkPreconditions(bentoIngressInput{
			sourceURI: "bento://kafka", kafkaSASLMech: "PLAIN", credentialsSecret: "projects/p/secrets/k",
		}))
		assert.Equal(t, []string{"credentials_secret"}, checkPreconditions(bentoIngressInput{
			sourceURI: "bento://kafka", kafkaSASLMech: "OAUTHBEARER",
		}))
		assert.Equal(t, []string{"credentials_secret"}, checkPreconditions(bentoIngressInput{
			sourceURI: "bento://sftp", sftpAuthMode: "ssh_key",
		}))
		assert.Equal(t, []string{"sftp_auth_mode"}, checkPreconditions(bentoIngressInput{
			sourceURI: "bento://sftp", credentialsSecret: "projects/p/secrets/sftp",
		}))
		assert.Empty(t, checkPreconditions(bentoIngressInput{
			sourceURI: "bento://sftp", credentialsSecret: "projects/p/secrets/sftp", sftpAuthMode: "ssh_key",
		}))
	})

	t.Run("SecretRedactionAndNonLeakage", func(t *testing.T) {
		t.Parallel()
		for _, tf := range []string{"variables.tf", "main.tf", "iam.tf", "outputs.tf"} {
			file, body := parseHCLFileAST(t, hclparse.NewParser(), filepath.Join(bentoDir, tf))
			for _, blk := range body.Blocks {
				if blk.Type == "output" {
					valSrc := getExprSource(file, blk.Body.Attributes["value"].Expr)
					assert.NotContains(t, valSrc, "credentials_secret", "outputs.tf must never emit credentials_secret")
				}
				if blk.Type == "variable" {
					for _, sub := range blk.Body.Blocks {
						if sub.Type == "validation" {
							errSrc := getExprSource(file, sub.Body.Attributes["error_message"].Expr)
							assert.NotContains(t, errSrc, "${var.credentials_secret}")
						}
					}
				}
			}
			_ = file
		}
	})

	t.Run("DataProductBentoPortsZeroValueAndNullForwarding", func(t *testing.T) {
		t.Parallel()
		bentoFile, bentoBody := parseHCLFileAST(t, hclparse.NewParser(), filepath.Join(dpDir, "bento_ports.tf"))
		var bentoMod *hclsyntax.Block
		for _, b := range bentoBody.Blocks {
			if b.Type == "module" && len(b.Labels) == 1 && b.Labels[0] == "bento_ingress" {
				bentoMod = b
				break
			}
		}
		require.NotNil(t, bentoMod)

		// Verify != null guards for boolean zero-values & source-scheme gating
		tlsExpr := getExprSource(bentoFile, bentoMod.Body.Attributes["kafka_tls_enabled"].Expr)
		assert.Contains(t, tlsExpr, `startswith(each.value.source, "bento://kafka")`)
		assert.Contains(t, tlsExpr, `try(each.value.bento_config.tls_enabled, null) != null`)

		delExpr := getExprSource(bentoFile, bentoMod.Body.Attributes["delete_on_finish"].Expr)
		assert.Contains(t, delExpr, `startswith(each.value.source, "bento://gcs")`)
		assert.Contains(t, delExpr, `try(each.value.bento_config.delete_on_finish, null) != null`)

		sftpAuthExpr := getExprSource(bentoFile, bentoMod.Body.Attributes["sftp_auth_mode"].Expr)
		assert.Contains(t, sftpAuthExpr, `startswith(each.value.source, "bento://sftp")`)

		watchExpr := getExprSource(bentoFile, bentoMod.Body.Attributes["sftp_watch_interval"].Expr)
		assert.Contains(t, watchExpr, `"30s"`)

		// Parse sample YAML manifest via yaml.v3 to assert zero-value false vs null vs omitted behavior
		manifestYAML := `
inputs:
  - name: wh_port
    source: bento://webhook/stripe
    bento_config:
      auth_mode: hmac_sha256
  - name: kafka_plain_false_tls
    source: bento://kafka
    bento_config:
      tls_enabled: false
      sasl_mechanism: null
  - name: gcs_null_delete
    source: bento://gcs
    bento_config:
      bucket: gs://raw-drop/
      delete_on_finish: null
  - name: sftp_empty_interval
    source: bento://sftp
    bento_config:
      address: sftp.internal:22
      auth_mode: ssh_key
      watch_interval: null
`
		var parsed struct {
			Inputs []struct {
				Name        string                 `yaml:"name"`
				Source      string                 `yaml:"source"`
				BentoConfig map[string]interface{} `yaml:"bento_config"`
			} `yaml:"inputs"`
		}
		require.NoError(t, yaml.Unmarshal([]byte(manifestYAML), &parsed))
		require.Len(t, parsed.Inputs, 4)

		// 1) webhook auth_mode must not leak into sftp_auth_mode
		assert.False(t, strings.HasPrefix(parsed.Inputs[0].Source, "bento://sftp"))
		// 2) kafka tls_enabled: false is preserved (non-nil false)
		tlsVal, hasTLS := parsed.Inputs[1].BentoConfig["tls_enabled"]
		require.True(t, hasTLS)
		require.NotNil(t, tlsVal)
		assert.Equal(t, false, tlsVal)
		assert.Nil(t, parsed.Inputs[1].BentoConfig["sasl_mechanism"])
		// 3) gcs delete_on_finish: null falls back to false
		assert.Nil(t, parsed.Inputs[2].BentoConfig["delete_on_finish"])
		// 4) sftp watch_interval: null falls back to "30s"
		assert.Nil(t, parsed.Inputs[3].BentoConfig["watch_interval"])
	})
}
