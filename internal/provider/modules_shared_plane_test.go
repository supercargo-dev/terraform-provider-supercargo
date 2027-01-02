package provider_test

import (
	"crypto/sha256"
	"encoding/hex"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclparse"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/supercargo-dev/core/pkg/validation"
)

func parseSharedPlaneModuleFiles(t *testing.T, modName string, files []string) map[string]*hcl.File {
	t.Helper()
	// Fresh parser per parallel test invocation (hclparse.Parser.files is unsynchronized under -race).
	parser := hclparse.NewParser()
	parsed := make(map[string]*hcl.File, len(files))
	for _, f := range files {
		full := filepath.Join("..", "..", "modules", modName, f)
		hf, diags := parser.ParseHCLFile(full)
		require.False(t, diags.HasErrors(), "failed parsing %s/%s: %v", modName, f, diags)
		parsed[f] = hf
	}
	return parsed
}

func spFindBlock(body *hclsyntax.Body, blockType string, labels ...string) *hclsyntax.Block {
	for _, b := range body.Blocks {
		if b.Type != blockType || len(b.Labels) != len(labels) {
			continue
		}
		match := true
		for i, lbl := range labels {
			if b.Labels[i] != lbl {
				match = false
				break
			}
		}
		if match {
			return b
		}
	}
	return nil
}

func spFindNestedBlock(body *hclsyntax.Body, blockType string) *hclsyntax.Block {
	for _, b := range body.Blocks {
		if b.Type == blockType {
			return b
		}
	}
	return nil
}

func spExprString(fileBytes []byte, expr hclsyntax.Expression) string {
	if expr == nil {
		return ""
	}
	return string(expr.Range().SliceBytes(fileBytes))
}

func spLocalsMap(file *hcl.File) map[string]string {
	body := file.Body.(*hclsyntax.Body)
	out := make(map[string]string)
	for _, b := range body.Blocks {
		if b.Type == "locals" {
			for k, attr := range b.Body.Attributes {
				out[k] = spExprString(file.Bytes, attr.Expr)
			}
		}
	}
	return out
}

func spVariablesMap(file *hcl.File) map[string]*hclsyntax.Block {
	body := file.Body.(*hclsyntax.Body)
	out := make(map[string]*hclsyntax.Block)
	for _, b := range body.Blocks {
		if b.Type == "variable" && len(b.Labels) == 1 {
			out[b.Labels[0]] = b
		}
	}
	return out
}

func spOutputsMap(file *hcl.File) map[string]string {
	body := file.Body.(*hclsyntax.Body)
	out := make(map[string]string)
	for _, b := range body.Blocks {
		if b.Type == "output" && len(b.Labels) == 1 {
			if attr, ok := b.Body.Attributes["value"]; ok {
				out[b.Labels[0]] = spExprString(file.Bytes, attr.Expr)
			}
		}
	}
	return out
}

func spAssertLabelsValidation(t *testing.T, modName string, varsFile *hcl.File) {
	t.Helper()
	vars := spVariablesMap(varsFile)
	v := vars["labels"]
	require.NotNilf(t, v, "%s/variables.tf must define labels", modName)
	val := spFindNestedBlock(v.Body, "validation")
	require.NotNilf(t, val, "%s/variables.tf labels must declare validation", modName)
	cond := spExprString(varsFile.Bytes, val.Body.Attributes["condition"].Expr)
	assert.Contains(t, cond, "64")
	assert.Contains(t, cond, "goog")
	assert.Contains(t, cond, "^[a-z][a-z0-9_-]{0,62}$")
	assert.Contains(t, cond, "^[a-z0-9_-]{1,63}$")
}

// hclEquivalentPushInvokerSAEmail mirrors the exact HCL formula in modules/shared_domain/main.tf
// so property and fuzz tests verify parity against validation.SharedPushInvokerSAEmail.
func hclEquivalentPushInvokerSAEmail(domain, projectID string) string {
	cand := "sc-push-" + domain
	saID := cand
	if len(cand) > 30 {
		trimmed := strings.TrimRight(cand[:23], "-")
		sum := sha256.Sum256([]byte(cand))
		saID = trimmed + "-" + hex.EncodeToString(sum[:])[:6]
	}
	return saID + "@" + projectID + ".iam.gserviceaccount.com"
}

func TestModules_SharedDataPlane_AST(t *testing.T) {
	t.Parallel()

	files := parseSharedPlaneModuleFiles(t, "shared_data_plane", []string{
		"versions.tf",
		"variables.tf",
		"main.tf",
		"outputs.tf",
	})

	t.Run("versions_and_variables", func(t *testing.T) {
		t.Parallel()
		verStr := string(files["versions.tf"].Bytes)
		assert.Contains(t, verStr, `required_version = ">= 1.5"`)
		assert.Contains(t, verStr, "hashicorp/google")
		assert.Contains(t, verStr, ">= 5.30")

		vars := spVariablesMap(files["variables.tf"])
		expectedVars := []string{
			"project_id", "region", "image", "hub_address", "vault_address", "master_key_uri",
			"service_name", "clean_topic_name", "dlq_topic_name", "dlq_dataset_id",
			"dlq_domains", "dlq_all_use_wildcard", "max_inflight_per_domain", "auth_enforce",
			"container_memory", "container_cpu", "max_instances", "ingress_type",
			"gateway_audience", "custom_audiences", "hub_oidc_audience", "vault_oidc_audience",
			"repair_bucket_name", "repair_bucket_retention_days", "repair_bucket_force_destroy",
			"bigquery_location", "bigquery_deletion_protection", "labels",
			"enable_apis", "create_service_account", "service_account_id",
		}
		for _, v := range expectedVars {
			assert.Contains(t, vars, v, "shared_data_plane/variables.tf missing %s", v)
		}

		maxInflight := vars["max_inflight_per_domain"]
		val := spFindNestedBlock(maxInflight.Body, "validation")
		require.NotNil(t, val, "max_inflight_per_domain must have validation > 0")
		assert.Contains(t, spExprString(files["variables.tf"].Bytes, val.Body.Attributes["condition"].Expr), "> 0")

		spAssertLabelsValidation(t, "shared_data_plane", files["variables.tf"])
	})

	t.Run("cloud_run_gateway_and_iam", func(t *testing.T) {
		t.Parallel()
		mainFile := files["main.tf"]
		mainBody := mainFile.Body.(*hclsyntax.Body)
		mainStr := string(mainFile.Bytes)

		projData := spFindBlock(mainBody, "data", "google_project", "current")
		require.NotNil(t, projData, "must declare data.google_project.current")

		gw := spFindBlock(mainBody, "resource", "google_cloud_run_v2_service", "shared_gateway")
		require.NotNil(t, gw, "must declare google_cloud_run_v2_service.shared_gateway")

		tmpl := spFindNestedBlock(gw.Body, "template")
		require.NotNil(t, tmpl)
		cont := spFindNestedBlock(tmpl.Body, "containers")
		require.NotNil(t, cont)
		res := spFindNestedBlock(cont.Body, "resources")
		require.NotNil(t, res)
		require.Contains(t, res.Body.Attributes, "cpu_idle")
		assert.Equal(t, "true", strings.TrimSpace(spExprString(mainFile.Bytes, res.Body.Attributes["cpu_idle"].Expr)))

		startup := spFindNestedBlock(cont.Body, "startup_probe")
		require.NotNil(t, startup)
		startupHTTP := spFindNestedBlock(startup.Body, "http_get")
		require.NotNil(t, startupHTTP)
		assert.Contains(t, spExprString(mainFile.Bytes, startupHTTP.Body.Attributes["path"].Expr), "/healthz")

		liveness := spFindNestedBlock(cont.Body, "liveness_probe")
		require.NotNil(t, liveness)
		livenessHTTP := spFindNestedBlock(liveness.Body, "http_get")
		require.NotNil(t, livenessHTTP)
		assert.Contains(t, spExprString(mainFile.Bytes, livenessHTTP.Body.Attributes["path"].Expr), "/healthz")

		envMap := make(map[string]string)
		for _, b := range cont.Body.Blocks {
			if b.Type == "env" {
				nameExpr := strings.Trim(spExprString(mainFile.Bytes, b.Body.Attributes["name"].Expr), `"`)
				valExpr := spExprString(mainFile.Bytes, b.Body.Attributes["value"].Expr)
				envMap[nameExpr] = valExpr
			}
		}
		assert.Contains(t, envMap["SHARED_CLEAN_TOPIC"], "var.clean_topic_name")
		assert.Contains(t, envMap["SHARED_DLQ_TOPIC"], "var.dlq_topic_name")
		assert.Contains(t, envMap["MAX_INFLIGHT_PER_DOMAIN"], "tostring(var.max_inflight_per_domain)")
		assert.Contains(t, envMap["AUTH_ENFORCE"], `var.auth_enforce ? "true" : "false"`)
		for _, reqEnv := range []string{"HUB_ADDRESS", "VAULT_ADDRESS", "MASTER_KEY_URI", "GOOGLE_CLOUD_PROJECT", "GATEWAY_AUDIENCE", "HUB_OIDC_AUDIENCE", "VAULT_OIDC_AUDIENCE"} {
			assert.Contains(t, envMap, reqEnv, "shared_gateway missing env %s", reqEnv)
		}

		// Topics and least-privilege topic IAM (no project-wide pubsub.publisher)
		assert.NotNil(t, spFindBlock(mainBody, "resource", "google_pubsub_topic", "clean_shared"))
		assert.NotNil(t, spFindBlock(mainBody, "resource", "google_pubsub_topic", "dlq_shared"))
		assert.NotContains(t, mainStr, `google_project_iam_member`)
		assert.NotContains(t, mainStr, `google_service_account.shared_gateway[0].email`, "must use deterministic local SA email")

		for _, iamName := range []string{"shared_gateway_publisher_clean", "shared_gateway_publisher_dlq", "pubsub_dlq_publisher"} {
			blk := spFindBlock(mainBody, "resource", "google_pubsub_topic_iam_member", iamName)
			require.NotNilf(t, blk, "missing google_pubsub_topic_iam_member.%s", iamName)
			assert.Contains(t, spExprString(mainFile.Bytes, blk.Body.Attributes["role"].Expr), "roles/pubsub.publisher")
		}
		pubsubDLQ := spFindBlock(mainBody, "resource", "google_pubsub_topic_iam_member", "pubsub_dlq_publisher")
		assert.Contains(t, mainStr, "data.google_project.current.number")
		assert.Contains(t, mainStr, "@gcp-sa-pubsub.iam.gserviceaccount.com")
		_ = pubsubDLQ
	})

	t.Run("dlq_dataset_view_and_repair_bucket", func(t *testing.T) {
		t.Parallel()
		mainFile := files["main.tf"]
		mainBody := mainFile.Body.(*hclsyntax.Body)

		dlqDS := spFindBlock(mainBody, "resource", "google_bigquery_dataset", "dlq")
		require.NotNil(t, dlqDS)
		assert.Contains(t, spExprString(mainFile.Bytes, dlqDS.Body.Attributes["dataset_id"].Expr), "var.dlq_dataset_id")

		writerIAM := spFindBlock(mainBody, "resource", "google_bigquery_dataset_iam_member", "pubsub_dlq_bq_writer")
		require.NotNil(t, writerIAM)
		assert.Contains(t, spExprString(mainFile.Bytes, writerIAM.Body.Attributes["role"].Expr), "roles/bigquery.dataEditor")

		metaIAM := spFindBlock(mainBody, "resource", "google_bigquery_dataset_iam_member", "pubsub_dlq_bq_metadata")
		require.NotNil(t, metaIAM)
		assert.Contains(t, spExprString(mainFile.Bytes, metaIAM.Body.Attributes["role"].Expr), "roles/bigquery.metadataViewer")

		dlqAll := spFindBlock(mainBody, "resource", "google_bigquery_table", "dlq_all")
		require.NotNil(t, dlqAll)
		assert.NotContains(t, dlqAll.Body.Attributes, "schema", "BigQuery view must omit static schema attribute")
		viewBlk := spFindNestedBlock(dlqAll.Body, "view")
		require.NotNil(t, viewBlk)
		assert.Equal(t, "false", strings.TrimSpace(spExprString(mainFile.Bytes, viewBlk.Body.Attributes["use_legacy_sql"].Expr)))

		locals := spLocalsMap(mainFile)
		dlqQuery := locals["dlq_all_query"]
		dlqEmptyQuery := locals["dlq_all_empty_query"]
		assert.Contains(t, dlqQuery, "local.dlq_all_empty_query")
		assert.Contains(t, dlqQuery, "UNION ALL")
		assert.Contains(t, dlqQuery, "_TABLE_SUFFIX != 'dlq_all'")
		assert.Contains(t, dlqEmptyQuery, "WHERE FALSE")
		assert.Contains(t, dlqEmptyQuery, "CAST(NULL AS TIMESTAMP) AS publish_time")
		assert.Contains(t, dlqEmptyQuery, "CAST(NULL AS STRING) AS attributes")
		for _, col := range []string{
			"subscription_name", "message_id", "publish_time", "attributes",
			"contract_urn", "urn", "error_code", "error_detail",
			"original_payload", "traceparent", "trace_id",
		} {
			assert.Contains(t, dlqEmptyQuery, col)
		}

		bucket := spFindBlock(mainBody, "resource", "google_storage_bucket", "repair")
		require.NotNil(t, bucket)
		assert.Equal(t, "true", strings.TrimSpace(spExprString(mainFile.Bytes, bucket.Body.Attributes["uniform_bucket_level_access"].Expr)))
		assert.Contains(t, spExprString(mainFile.Bytes, bucket.Body.Attributes["public_access_prevention"].Expr), "enforced")
		lcRule := spFindNestedBlock(bucket.Body, "lifecycle_rule")
		require.NotNil(t, lcRule)
		condBlk := spFindNestedBlock(lcRule.Body, "condition")
		require.NotNil(t, condBlk)
		assert.Contains(t, spExprString(mainFile.Bytes, condBlk.Body.Attributes["age"].Expr), "var.repair_bucket_retention_days")
		actBlk := spFindNestedBlock(lcRule.Body, "action")
		require.NotNil(t, actBlk)
		assert.Contains(t, spExprString(mainFile.Bytes, actBlk.Body.Attributes["type"].Expr), "Delete")

		outputs := spOutputsMap(files["outputs.tf"])
		for _, outName := range []string{
			"gateway_service_name", "gateway_service_url", "gateway_service_account_email",
			"clean_topic_id", "clean_topic_name", "dlq_topic_id", "dlq_topic_name",
			"dlq_dataset_id", "dlq_all_view_id", "repair_bucket_name", "repair_bucket_url",
		} {
			assert.Contains(t, outputs, outName, "shared_data_plane/outputs.tf missing %s", outName)
		}
		assert.Contains(t, outputs["repair_bucket_url"], "gs://")
	})
}

func TestModules_SharedDomain_IngressAndSA_AST(t *testing.T) {
	t.Parallel()

	files := parseSharedPlaneModuleFiles(t, "shared_domain", []string{
		"versions.tf",
		"variables.tf",
		"main.tf",
		"outputs.tf",
	})

	verStr := string(files["versions.tf"].Bytes)
	assert.Contains(t, verStr, "hashicorp/google")
	assert.Contains(t, verStr, ">= 5.30")
	assert.Contains(t, verStr, "supercargo-dev/supercargo")

	vars := spVariablesMap(files["variables.tf"])
	for _, reqVar := range []string{
		"project_id", "region", "domain", "shared_gateway_service_name", "shared_gateway_uri",
		"provisioning_state", "products", "gateway_audience", "pubsub_push_path",
		"clean_topic_name", "dlq_topic_name", "dlq_dataset_id", "dlq_partition_expiration_ms",
		"pubsub_ack_deadline_seconds", "pubsub_max_delivery_attempts",
		"pubsub_minimum_backoff", "pubsub_maximum_backoff", "pubsub_message_retention_duration",
		"bigquery_location", "bigquery_deletion_protection", "bigquery_use_table_schema", "labels",
	} {
		assert.Contains(t, vars, reqVar, "shared_domain/variables.tf missing %s", reqVar)
	}
	domainVal := spFindNestedBlock(vars["domain"].Body, "validation")
	require.NotNil(t, domainVal)
	assert.Contains(t, spExprString(files["variables.tf"].Bytes, domainVal.Body.Attributes["condition"].Expr), "^[a-z0-9][a-z0-9-]{0,30}[a-z0-9]$")
	spAssertLabelsValidation(t, "shared_domain", files["variables.tf"])

	mainFile := files["main.tf"]
	mainBody := mainFile.Body.(*hclsyntax.Body)
	mainStr := string(mainFile.Bytes)

	assert.NotNil(t, spFindBlock(mainBody, "data", "google_project", "current"))
	dsProducts := spFindBlock(mainBody, "data", "supercargo_shared_plane_products", "this")
	require.NotNil(t, dsProducts)
	assert.Contains(t, spExprString(mainFile.Bytes, dsProducts.Body.Attributes["count"].Expr), "var.products == null ? 1 : 0")

	rawTopic := spFindBlock(mainBody, "resource", "google_pubsub_topic", "raw")
	require.NotNil(t, rawTopic)
	assert.Contains(t, spExprString(mainFile.Bytes, rawTopic.Body.Attributes["name"].Expr), "raw-shared-${var.domain}")

	locals := spLocalsMap(mainFile)
	assert.Contains(t, locals["candidate_push_sa_id"], "sc-push-${var.domain}")
	assert.Contains(t, locals["push_invoker_sa_id"], `replace(substr(local.candidate_push_sa_id, 0, 23), "/-+$/", "")`)
	assert.Contains(t, locals["push_invoker_sa_id"], "substr(sha256(local.candidate_push_sa_id), 0, 6)")
	assert.Contains(t, locals["push_invoker_sa_email"], "${local.push_invoker_sa_id}@${var.project_id}.iam.gserviceaccount.com")
	assert.NotContains(t, mainStr, "trimright(")

	pushSA := spFindBlock(mainBody, "resource", "google_service_account", "push_invoker")
	require.NotNil(t, pushSA)
	assert.Equal(t, "local.push_invoker_sa_id", strings.TrimSpace(spExprString(mainFile.Bytes, pushSA.Body.Attributes["account_id"].Expr)))

	// Deterministic IAM bindings: never reference dynamic google_service_account.push_invoker.email
	assert.NotContains(t, mainStr, "google_service_account.push_invoker.email")
	assert.NotContains(t, mainStr, "google_service_account.push_invoker.name")

	invokerIAM := spFindBlock(mainBody, "resource", "google_cloud_run_v2_service_iam_member", "shared_gateway_invoker")
	require.NotNil(t, invokerIAM)
	assert.Contains(t, spExprString(mainFile.Bytes, invokerIAM.Body.Attributes["role"].Expr), "roles/run.invoker")
	assert.Contains(t, spExprString(mainFile.Bytes, invokerIAM.Body.Attributes["member"].Expr), "local.push_invoker_sa_email")

	tokCreator := spFindBlock(mainBody, "resource", "google_service_account_iam_member", "push_invoker_token_creator")
	require.NotNil(t, tokCreator)
	assert.Contains(t, spExprString(mainFile.Bytes, tokCreator.Body.Attributes["role"].Expr), "roles/iam.serviceAccountTokenCreator")
	assert.Contains(t, spExprString(mainFile.Bytes, tokCreator.Body.Attributes["service_account_id"].Expr), "local.push_invoker_sa_email")

	rawPush := spFindBlock(mainBody, "resource", "google_pubsub_subscription", "raw_push")
	require.NotNil(t, rawPush)
	assert.Contains(t, spExprString(mainFile.Bytes, rawPush.Body.Attributes["name"].Expr), "raw-shared-${var.domain}-push")
	assert.NotContains(t, mainStr, "max_outstanding_messages", "google_pubsub_subscription does not support max_outstanding_messages")
	assert.Contains(t, spExprString(mainFile.Bytes, rawPush.Body.Attributes["ack_deadline_seconds"].Expr), "var.pubsub_ack_deadline_seconds")

	pushCfg := spFindNestedBlock(rawPush.Body, "push_config")
	require.NotNil(t, pushCfg)
	oidc := spFindNestedBlock(pushCfg.Body, "oidc_token")
	require.NotNil(t, oidc)
	assert.Contains(t, spExprString(mainFile.Bytes, oidc.Body.Attributes["service_account_email"].Expr), "local.push_invoker_sa_email")
	assert.NotNil(t, spFindNestedBlock(rawPush.Body, "retry_policy"))
	dlp := spFindNestedBlock(rawPush.Body, "dead_letter_policy")
	require.NotNil(t, dlp)
	assert.Contains(t, spExprString(mainFile.Bytes, dlp.Body.Attributes["dead_letter_topic"].Expr), "var.dlq_topic_name")

	dlqSubIAM := spFindBlock(mainBody, "resource", "google_pubsub_subscription_iam_member", "pubsub_raw_dlq_subscriber")
	require.NotNil(t, dlqSubIAM)
	assert.Contains(t, spExprString(mainFile.Bytes, dlqSubIAM.Body.Attributes["role"].Expr), "roles/pubsub.subscriber")

	outputs := spOutputsMap(files["outputs.tf"])
	for _, outName := range []string{
		"domain", "raw_topic_id", "raw_topic_name", "raw_push_subscription_id",
		"push_invoker_service_account_email", "push_invoker_service_account_id",
		"dlq_table_id", "dlq_subscription_id", "internal_dataset_ids", "internal_table_ids", "clean_bq_subscription_ids",
	} {
		assert.Contains(t, outputs, outName, "shared_domain/outputs.tf missing %s", outName)
	}
}

func TestModules_SharedDomain_DLQTableAndSubscription_AST(t *testing.T) {
	t.Parallel()

	files := parseSharedPlaneModuleFiles(t, "shared_domain", []string{"main.tf", "variables.tf"})
	mainFile := files["main.tf"]
	mainBody := mainFile.Body.(*hclsyntax.Body)

	dlqTable := spFindBlock(mainBody, "resource", "google_bigquery_table", "dlq")
	require.NotNil(t, dlqTable)
	assert.Contains(t, spExprString(mainFile.Bytes, dlqTable.Body.Attributes["dataset_id"].Expr), "var.dlq_dataset_id")
	assert.Contains(t, spExprString(mainFile.Bytes, dlqTable.Body.Attributes["table_id"].Expr), "var.domain")
	assert.Contains(t, spExprString(mainFile.Bytes, dlqTable.Body.Attributes["deletion_protection"].Expr), "var.bigquery_deletion_protection")
	assert.Equal(t, "true", strings.TrimSpace(spExprString(mainFile.Bytes, dlqTable.Body.Attributes["require_partition_filter"].Expr)))
	assert.Contains(t, spExprString(mainFile.Bytes, dlqTable.Body.Attributes["clustering"].Expr), `"contract_urn"`)
	assert.Contains(t, spExprString(mainFile.Bytes, dlqTable.Body.Attributes["clustering"].Expr), `"error_code"`)

	tp := spFindNestedBlock(dlqTable.Body, "time_partitioning")
	require.NotNil(t, tp)
	assert.Contains(t, spExprString(mainFile.Bytes, tp.Body.Attributes["type"].Expr), `"DAY"`)
	assert.Contains(t, spExprString(mainFile.Bytes, tp.Body.Attributes["field"].Expr), `"publish_time"`)
	assert.Contains(t, spExprString(mainFile.Bytes, tp.Body.Attributes["expiration_ms"].Expr), "var.dlq_partition_expiration_ms")

	// Verify 11-column schema via HCL AST traversal of jsonencode([...])
	schemaAttr, ok := dlqTable.Body.Attributes["schema"]
	require.True(t, ok, "dlq table must declare schema attribute")
	fnCall, ok := schemaAttr.Expr.(*hclsyntax.FunctionCallExpr)
	require.True(t, ok, "dlq table schema must be a jsonencode(...) function call")
	require.Equal(t, "jsonencode", fnCall.Name)
	require.Len(t, fnCall.Args, 1)
	tupleExpr, ok := fnCall.Args[0].(*hclsyntax.TupleConsExpr)
	require.True(t, ok, "jsonencode argument must be a tuple/list of column objects")
	require.Len(t, tupleExpr.Exprs, 11, "dlq table must declare all 11 metadata + payload columns")

	colTypes := make(map[string]string, len(tupleExpr.Exprs))
	for _, elem := range tupleExpr.Exprs {
		objExpr, ok := elem.(*hclsyntax.ObjectConsExpr)
		require.True(t, ok, "schema column entry must be an HCL object")
		var colName, colType string
		for _, item := range objExpr.Items {
			keyVal, keyDiags := item.KeyExpr.Value(nil)
			require.False(t, keyDiags.HasErrors())
			valVal, valDiags := item.ValueExpr.Value(nil)
			require.False(t, valDiags.HasErrors())
			switch keyVal.AsString() {
			case "name":
				colName = valVal.AsString()
			case "type":
				colType = valVal.AsString()
			}
		}
		require.NotEmpty(t, colName)
		colTypes[colName] = colType
	}
	assert.Equal(t, "STRING", colTypes["subscription_name"])
	assert.Equal(t, "STRING", colTypes["message_id"])
	assert.Equal(t, "TIMESTAMP", colTypes["publish_time"])
	assert.Equal(t, "STRING", colTypes["attributes"])
	assert.Equal(t, "STRING", colTypes["contract_urn"])
	assert.Equal(t, "STRING", colTypes["urn"])
	assert.Equal(t, "STRING", colTypes["error_code"])
	assert.Equal(t, "STRING", colTypes["error_detail"])
	assert.Equal(t, "STRING", colTypes["original_payload"])
	assert.Equal(t, "STRING", colTypes["traceparent"])
	assert.Equal(t, "STRING", colTypes["trace_id"])

	dlqSub := spFindBlock(mainBody, "resource", "google_pubsub_subscription", "dlq_bq")
	require.NotNil(t, dlqSub)
	assert.Contains(t, spExprString(mainFile.Bytes, dlqSub.Body.Attributes["name"].Expr), "dlq-bq-${var.domain}")
	assert.Contains(t, spExprString(mainFile.Bytes, dlqSub.Body.Attributes["filter"].Expr), `attributes.domain = \"${var.domain}\"`)

	bqCfg := spFindNestedBlock(dlqSub.Body, "bigquery_config")
	require.NotNil(t, bqCfg)
	assert.Equal(t, "false", strings.TrimSpace(spExprString(mainFile.Bytes, bqCfg.Body.Attributes["use_topic_schema"].Expr)))
	assert.Equal(t, "true", strings.TrimSpace(spExprString(mainFile.Bytes, bqCfg.Body.Attributes["use_table_schema"].Expr)))
	assert.Equal(t, "true", strings.TrimSpace(spExprString(mainFile.Bytes, bqCfg.Body.Attributes["write_metadata"].Expr)))
	assert.Equal(t, "true", strings.TrimSpace(spExprString(mainFile.Bytes, bqCfg.Body.Attributes["drop_unknown_fields"].Expr)))
}

func TestModules_SharedDomain_LandingTablesAndSubscriptions_AST(t *testing.T) {
	t.Parallel()

	files := parseSharedPlaneModuleFiles(t, "shared_domain", []string{"main.tf"})
	mainFile := files["main.tf"]
	mainBody := mainFile.Body.(*hclsyntax.Body)

	locals := spLocalsMap(mainFile)
	assert.Contains(t, locals["internal_datasets"], `replace(slug, "-", "_")}_internal`)
	assert.Contains(t, locals["internal_datasets"], "p.slug => p...")
	assert.Contains(t, locals["internal_tables"], "255")

	intDS := spFindBlock(mainBody, "resource", "google_bigquery_dataset", "internal")
	require.NotNil(t, intDS)
	assert.Equal(t, "local.internal_datasets", strings.TrimSpace(spExprString(mainFile.Bytes, intDS.Body.Attributes["for_each"].Expr)))

	for _, iamName := range []string{"pubsub_bq_writer", "pubsub_bq_metadata"} {
		blk := spFindBlock(mainBody, "resource", "google_bigquery_dataset_iam_member", iamName)
		require.NotNilf(t, blk, "missing google_bigquery_dataset_iam_member.%s", iamName)
		assert.Equal(t, "local.internal_datasets", strings.TrimSpace(spExprString(mainFile.Bytes, blk.Body.Attributes["for_each"].Expr)))
		assert.Contains(t, spExprString(mainFile.Bytes, blk.Body.Attributes["member"].Expr), "local.pubsub_service_agent")
	}

	intTable := spFindBlock(mainBody, "resource", "google_bigquery_table", "internal")
	require.NotNil(t, intTable)
	assert.Equal(t, "local.internal_tables", strings.TrimSpace(spExprString(mainFile.Bytes, intTable.Body.Attributes["for_each"].Expr)))
	assert.Contains(t, spExprString(mainFile.Bytes, intTable.Body.Attributes["deletion_protection"].Expr), "var.bigquery_deletion_protection")
	assert.Contains(t, spExprString(mainFile.Bytes, intTable.Body.Attributes["schema"].Expr), "each.value.bq_schema_json")

	cleanBQ := spFindBlock(mainBody, "resource", "google_pubsub_subscription", "clean_bq")
	require.NotNil(t, cleanBQ)
	assert.Equal(t, "local.internal_tables", strings.TrimSpace(spExprString(mainFile.Bytes, cleanBQ.Body.Attributes["for_each"].Expr)))
	filterExpr := spExprString(mainFile.Bytes, cleanBQ.Body.Attributes["filter"].Expr)
	assert.Contains(t, filterExpr, `attributes.domain = \"${var.domain}\"`)
	assert.Contains(t, filterExpr, `attributes.product_slug = \"${each.value.product_slug}\"`)
	assert.Contains(t, filterExpr, `attributes.data_contract_id = \"${each.value.contract_urn}\"`)

	bqCfg := spFindNestedBlock(cleanBQ.Body, "bigquery_config")
	require.NotNil(t, bqCfg)
	assert.Contains(t, spExprString(mainFile.Bytes, bqCfg.Body.Attributes["table"].Expr), "google_bigquery_table.internal[each.key].dataset_id")
	assert.Equal(t, "false", strings.TrimSpace(spExprString(mainFile.Bytes, bqCfg.Body.Attributes["write_metadata"].Expr)))
	assert.Equal(t, "true", strings.TrimSpace(spExprString(mainFile.Bytes, bqCfg.Body.Attributes["drop_unknown_fields"].Expr)))
	assert.Contains(t, spExprString(mainFile.Bytes, bqCfg.Body.Attributes["use_table_schema"].Expr), "var.bigquery_use_table_schema")

	depsExpr := spExprString(mainFile.Bytes, cleanBQ.Body.Attributes["depends_on"].Expr)
	assert.Contains(t, depsExpr, "google_bigquery_dataset_iam_member.pubsub_bq_writer")
	assert.Contains(t, depsExpr, "google_bigquery_table.internal")

	cleanDLQSub := spFindBlock(mainBody, "resource", "google_pubsub_subscription_iam_member", "pubsub_clean_bq_dlq_subscriber")
	require.NotNil(t, cleanDLQSub)
	assert.Equal(t, "local.internal_tables", strings.TrimSpace(spExprString(mainFile.Bytes, cleanDLQSub.Body.Attributes["for_each"].Expr)))
	assert.Contains(t, spExprString(mainFile.Bytes, cleanDLQSub.Body.Attributes["role"].Expr), "roles/pubsub.subscriber")
}

func TestModules_SharedPushInvokerSA_GoHCLParity(t *testing.T) {
	t.Parallel()

	// Verify HCL uses replace(..., "/-+$/", "") matching Go strings.TrimRight(..., "-")
	files := parseSharedPlaneModuleFiles(t, "shared_domain", []string{"main.tf"})
	locals := spLocalsMap(files["main.tf"])
	assert.Contains(t, locals["push_invoker_sa_id"], `replace(substr(local.candidate_push_sa_id, 0, 23), "/-+$/", "")`)

	cases := []struct {
		name      string
		domain    string
		projectID string
	}{
		{name: "short_domain", domain: "payments", projectID: "proj-123"},
		{name: "exact_22_char_domain", domain: "aaaaaaaaaaaaaaaaaaaaaa", projectID: "proj-123"},
		{name: "long_23_char_domain", domain: "aaaaaaaaaaaaaaaaaaaaaaa", projectID: "proj-123"},
		{name: "long_trailing_hyphen_at_23", domain: "core-platform--billing-ops", projectID: "proj-123"},
		{name: "max_32_char_domain", domain: "enterprise-customer-billing-core", projectID: "proj-prod"},
		{name: "multi_hyphen_boundary", domain: "a-b-c-d-e-f-g---h-i-j-k-l", projectID: "proj-prod"},
	}

	re := regexp.MustCompile(`^[a-z0-9-]+@proj-[a-z0-9]+\.iam\.gserviceaccount\.com$`)
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			goEmail := validation.SharedPushInvokerSAEmail(tc.domain, tc.projectID)
			hclEmail := hclEquivalentPushInvokerSAEmail(tc.domain, tc.projectID)
			require.NotEmpty(t, goEmail)
			assert.Equal(t, goEmail, hclEmail)
			saPart := strings.Split(goEmail, "@")[0]
			assert.LessOrEqual(t, len(saPart), 30)
			assert.False(t, strings.HasSuffix(saPart, "-"))
			assert.Regexp(t, re, goEmail)
		})
	}
}

func FuzzSharedPushInvokerSA_GoHCLParity(f *testing.F) {
	f.Add("payments", "proj-1")
	f.Add("core-platform--billing-ops", "proj-123")
	f.Add("enterprise-customer-billing-core", "my-gcp-project")
	f.Add("a0", "p")
	f.Add("invalid_domain!", "proj-1")

	f.Fuzz(func(t *testing.T, domain, projectID string) {
		if strings.TrimSpace(projectID) != projectID {
			return
		}
		goEmail := validation.SharedPushInvokerSAEmail(domain, projectID)
		if goEmail == "" {
			return
		}
		hclEmail := hclEquivalentPushInvokerSAEmail(domain, projectID)
		if goEmail != hclEmail {
			t.Fatalf("Go vs HCL parity mismatch for domain=%q projectID=%q: go=%q hcl=%q", domain, projectID, goEmail, hclEmail)
		}
		saPart := strings.Split(goEmail, "@")[0]
		if len(saPart) > 30 || len(saPart) < 6 {
			t.Fatalf("SA ID length out of GCP bounds [6..30]: %q", saPart)
		}
	})
}
