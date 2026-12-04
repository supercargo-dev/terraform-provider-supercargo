package provider_test

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclparse"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func parseModuleHCLFiles(t *testing.T, modName string, files []string) map[string]*hcl.File {
	t.Helper()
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

func findVariableBlock(body *hclsyntax.Body, name string) *hclsyntax.Block {
	for _, b := range body.Blocks {
		if b.Type == "variable" && len(b.Labels) == 1 && b.Labels[0] == name {
			return b
		}
	}
	return nil
}

func findResourceBlock(body *hclsyntax.Body, resType, resName string) *hclsyntax.Block {
	for _, b := range body.Blocks {
		if b.Type == "resource" && len(b.Labels) == 2 && b.Labels[0] == resType && b.Labels[1] == resName {
			return b
		}
	}
	return nil
}

func findNestedBlock(body *hclsyntax.Body, blockType string) *hclsyntax.Block {
	for _, b := range body.Blocks {
		if b.Type == blockType {
			return b
		}
	}
	return nil
}

func hclExprString(fileBytes []byte, expr hclsyntax.Expression) string {
	if expr == nil {
		return ""
	}
	return string(expr.Range().SliceBytes(fileBytes))
}

func assertHasLabelsValidation(t *testing.T, modName string, varsFile *hcl.File, varName string) {
	t.Helper()
	body, ok := varsFile.Body.(*hclsyntax.Body)
	require.True(t, ok)
	v := findVariableBlock(body, varName)
	require.NotNilf(t, v, "%s/variables.tf must define variable %q", modName, varName)
	valBlock := findNestedBlock(v.Body, "validation")
	require.NotNilf(t, valBlock, "%s/variables.tf variable %q must declare a validation block", modName, varName)
	condExpr := hclExprString(varsFile.Bytes, valBlock.Body.Attributes["condition"].Expr)
	assert.Contains(t, condExpr, "64", "%s variable %q validation must enforce <= 64 labels", modName, varName)
	assert.Contains(t, condExpr, "goog", "%s variable %q validation must forbid 'goog' prefix", modName, varName)
	assert.Contains(t, condExpr, "^[a-z][a-z0-9_-]{0,62}$", "%s variable %q validation must enforce RFC-1035 key regex", modName, varName)
	assert.Contains(t, condExpr, "^[a-z0-9_-]{1,63}$", "%s variable %q validation must enforce RFC-1035 value regex", modName, varName)
}

func TestModules_FinOps_DataPlaneLabelPropagation(t *testing.T) {
	t.Parallel()

	t.Run("all 5 Data Plane modules declare strict RFC-1035 labels variable validation", func(t *testing.T) {
		t.Parallel()
		for _, mod := range []string{"data_product", "gateway", "bento_ingress", "loader", "analytics_runner"} {
			mod := mod
			t.Run(mod, func(t *testing.T) {
				t.Parallel()
				files := parseModuleHCLFiles(t, mod, []string{"variables.tf"})
				assertHasLabelsValidation(t, mod, files["variables.tf"], "labels")
			})
		}
	})

	t.Run("data_product variables, data source wiring, and resource labels", func(t *testing.T) {
		t.Parallel()
		files := parseModuleHCLFiles(t, "data_product", []string{"variables.tf", "main.tf", "ingress.tf", "dlt_ports.tf", "bento_ports.tf"})

		varsBody := files["variables.tf"].Body.(*hclsyntax.Body)
		for _, vName := range []string{"domain", "cost_center"} {
			vb := findVariableBlock(varsBody, vName)
			require.NotNilf(t, vb, "data_product/variables.tf must declare %q", vName)
			valBlock := findNestedBlock(vb.Body, "validation")
			require.NotNilf(t, valBlock, "data_product/variables.tf %q must have validation block", vName)
			cond := hclExprString(files["variables.tf"].Bytes, valBlock.Body.Attributes["condition"].Expr)
			assert.Contains(t, cond, "^[a-z0-9_-]{1,63}$")
		}

		// Ensure duplicate landing bucket is NOT present in data_product.
		assert.Nil(t, findVariableBlock(varsBody, "create_landing_bucket"), "data_product must NOT define create_landing_bucket")
		mainBody := files["main.tf"].Body.(*hclsyntax.Body)
		assert.Nil(t, findResourceBlock(mainBody, "google_storage_bucket", "landing"), "data_product must NOT define google_storage_bucket.landing")

		// Check data.supercargo_data_product.this passes domain & cost_center
		var dpData *hclsyntax.Block
		for _, b := range mainBody.Blocks {
			if b.Type == "data" && len(b.Labels) == 2 && b.Labels[0] == "supercargo_data_product" && b.Labels[1] == "this" {
				dpData = b
				break
			}
		}
		require.NotNil(t, dpData)
		require.Contains(t, dpData.Body.Attributes, "domain")
		require.Contains(t, dpData.Body.Attributes, "cost_center")
		assert.Contains(t, hclExprString(files["main.tf"].Bytes, dpData.Body.Attributes["domain"].Expr), "var.domain")
		assert.Contains(t, hclExprString(files["main.tf"].Bytes, dpData.Body.Attributes["cost_center"].Expr), "var.cost_center")

		// Check local.finops_labels merge order (canonical sc_* wins over var.labels)
		var foundFinOpsLocal bool
		for _, b := range mainBody.Blocks {
			if b.Type == "locals" {
				if attr, ok := b.Body.Attributes["finops_labels"]; ok {
					foundFinOpsLocal = true
					expr := hclExprString(files["main.tf"].Bytes, attr.Expr)
					assert.Contains(t, expr, "merge(var.labels,")
					assert.Contains(t, expr, "data.supercargo_data_product.this.finops_labels")
				}
			}
		}
		assert.True(t, foundFinOpsLocal, "data_product/main.tf must define local.finops_labels")

		// Check main.tf resources and gateway module
		for _, res := range [][2]string{
			{"google_bigquery_dataset", "internal"},
			{"google_bigquery_dataset", "public"},
			{"google_bigquery_table", "inputs"},
			{"google_bigquery_table", "outputs"},
		} {
			rb := findResourceBlock(mainBody, res[0], res[1])
			require.NotNil(t, rb, "%s.%s missing", res[0], res[1])
			require.Contains(t, rb.Body.Attributes, "labels", "%s.%s must declare labels", res[0], res[1])
			assert.Contains(t, hclExprString(files["main.tf"].Bytes, rb.Body.Attributes["labels"].Expr), "local.finops_labels")
		}

		var gwMod *hclsyntax.Block
		for _, b := range mainBody.Blocks {
			if b.Type == "module" && len(b.Labels) == 1 && b.Labels[0] == "gateway" {
				gwMod = b
				break
			}
		}
		require.NotNil(t, gwMod)
		require.Contains(t, gwMod.Body.Attributes, "labels")
		assert.Contains(t, hclExprString(files["main.tf"].Bytes, gwMod.Body.Attributes["labels"].Expr), "local.finops_labels")

		// Check ingress.tf
		ingBody := files["ingress.tf"].Body.(*hclsyntax.Body)
		for _, res := range [][2]string{
			{"google_pubsub_topic", "managed_input"},
			{"google_pubsub_subscription", "input_push"},
		} {
			rb := findResourceBlock(ingBody, res[0], res[1])
			require.NotNil(t, rb)
			require.Contains(t, rb.Body.Attributes, "labels")
			assert.Contains(t, hclExprString(files["ingress.tf"].Bytes, rb.Body.Attributes["labels"].Expr), "local.finops_labels")
		}

		// Check dlt_ports.tf
		dltBody := files["dlt_ports.tf"].Body.(*hclsyntax.Body)
		dltJob := findResourceBlock(dltBody, "google_cloud_run_v2_job", "dlt_jobs")
		require.NotNil(t, dltJob)
		require.Contains(t, dltJob.Body.Attributes, "labels")
		assert.Contains(t, hclExprString(files["dlt_ports.tf"].Bytes, dltJob.Body.Attributes["labels"].Expr), "local.finops_labels")
		outerTmpl := findNestedBlock(dltJob.Body, "template")
		require.NotNil(t, outerTmpl)
		require.Contains(t, outerTmpl.Body.Attributes, "labels", "dlt_jobs outer ExecutionTemplate must set labels")
		assert.Contains(t, hclExprString(files["dlt_ports.tf"].Bytes, outerTmpl.Body.Attributes["labels"].Expr), "local.finops_labels")
		innerTmpl := findNestedBlock(outerTmpl.Body, "template")
		require.NotNil(t, innerTmpl)
		assert.NotContains(t, innerTmpl.Body.Attributes, "labels", "dlt_jobs inner TaskTemplate must NOT set labels")

		sched := findResourceBlock(dltBody, "google_cloud_scheduler_job", "dlt_schedules")
		require.NotNil(t, sched)
		assert.NotContains(t, sched.Body.Attributes, "labels", "google_cloud_scheduler_job does not support labels in GCP")

		gsheetBucket := findResourceBlock(dltBody, "google_storage_bucket", "dlt_gsheet_state")
		require.NotNil(t, gsheetBucket)
		require.Contains(t, gsheetBucket.Body.Attributes, "labels")
		assert.Contains(t, hclExprString(files["dlt_ports.tf"].Bytes, gsheetBucket.Body.Attributes["labels"].Expr), "local.finops_labels")

		// Check bento_ports.tf
		bentoBody := files["bento_ports.tf"].Body.(*hclsyntax.Body)
		var bentoMod *hclsyntax.Block
		for _, b := range bentoBody.Blocks {
			if b.Type == "module" && len(b.Labels) == 1 && b.Labels[0] == "bento_ingress" {
				bentoMod = b
				break
			}
		}
		require.NotNil(t, bentoMod)
		require.Contains(t, bentoMod.Body.Attributes, "labels")
		assert.Contains(t, hclExprString(files["bento_ports.tf"].Bytes, bentoMod.Body.Attributes["labels"].Expr), "local.finops_labels")
	})

	t.Run("gateway module labels on Cloud Run service + template, PubSub, and BigQuery table", func(t *testing.T) {
		t.Parallel()
		files := parseModuleHCLFiles(t, "gateway", []string{"main.tf", "subscriptions.tf"})
		mainBody := files["main.tf"].Body.(*hclsyntax.Body)
		subsBody := files["subscriptions.tf"].Body.(*hclsyntax.Body)

		gwSvc := findResourceBlock(mainBody, "google_cloud_run_v2_service", "gateway")
		require.NotNil(t, gwSvc)
		require.Contains(t, gwSvc.Body.Attributes, "labels")
		assert.Contains(t, hclExprString(files["main.tf"].Bytes, gwSvc.Body.Attributes["labels"].Expr), "var.labels")
		gwTmpl := findNestedBlock(gwSvc.Body, "template")
		require.NotNil(t, gwTmpl)
		require.Contains(t, gwTmpl.Body.Attributes, "labels")
		assert.Contains(t, hclExprString(files["main.tf"].Bytes, gwTmpl.Body.Attributes["labels"].Expr), "var.labels")

		for _, res := range [][2]string{
			{"google_pubsub_topic", "raw"},
			{"google_pubsub_topic", "clean"},
			{"google_pubsub_topic", "dlq"},
			{"google_bigquery_table", "validated_data"},
		} {
			rb := findResourceBlock(mainBody, res[0], res[1])
			require.NotNil(t, rb)
			require.Contains(t, rb.Body.Attributes, "labels")
			assert.Contains(t, hclExprString(files["main.tf"].Bytes, rb.Body.Attributes["labels"].Expr), "var.labels")
		}

		for _, sub := range []string{"raw_push", "clean_sub", "clean_bq", "dlq_sub"} {
			rb := findResourceBlock(subsBody, "google_pubsub_subscription", sub)
			require.NotNil(t, rb)
			require.Contains(t, rb.Body.Attributes, "labels")
			assert.Contains(t, hclExprString(files["subscriptions.tf"].Bytes, rb.Body.Attributes["labels"].Expr), "var.labels")
		}
	})

	t.Run("bento_ingress module labels on Cloud Run service + template, PubSub topics, and secret", func(t *testing.T) {
		t.Parallel()
		files := parseModuleHCLFiles(t, "bento_ingress", []string{"main.tf"})
		mainBody := files["main.tf"].Body.(*hclsyntax.Body)

		bentoSvc := findResourceBlock(mainBody, "google_cloud_run_v2_service", "bento")
		require.NotNil(t, bentoSvc)
		require.Contains(t, bentoSvc.Body.Attributes, "labels")
		assert.Contains(t, hclExprString(files["main.tf"].Bytes, bentoSvc.Body.Attributes["labels"].Expr), "var.labels")
		bentoTmpl := findNestedBlock(bentoSvc.Body, "template")
		require.NotNil(t, bentoTmpl)
		require.Contains(t, bentoTmpl.Body.Attributes, "labels")
		assert.Contains(t, hclExprString(files["main.tf"].Bytes, bentoTmpl.Body.Attributes["labels"].Expr), "var.labels")

		for _, res := range [][2]string{
			{"google_pubsub_topic", "clean"},
			{"google_pubsub_topic", "dlq"},
			{"google_secret_manager_secret", "bento_config"},
		} {
			rb := findResourceBlock(mainBody, res[0], res[1])
			require.NotNil(t, rb)
			require.Contains(t, rb.Body.Attributes, "labels")
			assert.Contains(t, hclExprString(files["main.tf"].Bytes, rb.Body.Attributes["labels"].Expr), "var.labels")
		}
	})

	t.Run("loader module exclusive optional create_landing_bucket and labels wiring", func(t *testing.T) {
		t.Parallel()
		files := parseModuleHCLFiles(t, "loader", []string{"variables.tf", "main.tf", "outputs.tf"})
		varsBody := files["variables.tf"].Body.(*hclsyntax.Body)
		mainBody := files["main.tf"].Body.(*hclsyntax.Body)
		outputsBody := files["outputs.tf"].Body.(*hclsyntax.Body)

		// locals trim landing_bucket_name and product_name
		localsBlock := findNestedBlock(mainBody, "locals")
		require.NotNil(t, localsBlock)
		require.Contains(t, localsBlock.Body.Attributes, "default_landing_bucket_name")
		defaultBucketExpr := hclExprString(files["main.tf"].Bytes, localsBlock.Body.Attributes["default_landing_bucket_name"].Expr)
		assert.Contains(t, defaultBucketExpr, "? trimspace(var.landing_bucket_name)")
		assert.Contains(t, defaultBucketExpr, "? trimspace(var.product_name)")

		// outputs expose landing_bucket_name and effective_bucket_name
		foundOutputs := map[string]string{}
		for _, blk := range outputsBody.Blocks {
			if blk.Type == "output" && len(blk.Labels) == 1 {
				if attr, ok := blk.Body.Attributes["value"]; ok {
					foundOutputs[blk.Labels[0]] = hclExprString(files["outputs.tf"].Bytes, attr.Expr)
				}
			}
		}
		require.Contains(t, foundOutputs, "landing_bucket_name")
		assert.Contains(t, foundOutputs["landing_bucket_name"], "google_storage_bucket.landing[0].name")
		require.Contains(t, foundOutputs, "effective_bucket_name")
		assert.Contains(t, foundOutputs["effective_bucket_name"], "local.effective_bucket_name")

		// bucket_name is optional with default = ""
		bucketVar := findVariableBlock(varsBody, "bucket_name")
		require.NotNil(t, bucketVar)
		require.Contains(t, bucketVar.Body.Attributes, "default")
		assert.Equal(t, `""`, strings.TrimSpace(hclExprString(files["variables.tf"].Bytes, bucketVar.Body.Attributes["default"].Expr)))

		for _, vName := range []string{"create_landing_bucket", "landing_bucket_name", "landing_bucket_force_destroy", "product_name", "labels"} {
			require.NotNilf(t, findVariableBlock(varsBody, vName), "loader/variables.tf must define %q", vName)
		}

		// google_storage_bucket.landing
		landingBucket := findResourceBlock(mainBody, "google_storage_bucket", "landing")
		require.NotNil(t, landingBucket)
		require.Contains(t, landingBucket.Body.Attributes, "count")
		assert.Contains(t, hclExprString(files["main.tf"].Bytes, landingBucket.Body.Attributes["count"].Expr), "var.create_landing_bucket")
		assert.Contains(t, hclExprString(files["main.tf"].Bytes, landingBucket.Body.Attributes["location"].Expr), "var.region")
		assert.Contains(t, hclExprString(files["main.tf"].Bytes, landingBucket.Body.Attributes["uniform_bucket_level_access"].Expr), "true")
		assert.Contains(t, hclExprString(files["main.tf"].Bytes, landingBucket.Body.Attributes["force_destroy"].Expr), "var.landing_bucket_force_destroy")
		assert.Contains(t, hclExprString(files["main.tf"].Bytes, landingBucket.Body.Attributes["labels"].Expr), "var.labels")

		// viewer & notification wired to local.effective_bucket_name + precondition
		for _, res := range [][2]string{
			{"google_storage_bucket_iam_member", "viewer"},
			{"google_storage_notification", "notification"},
		} {
			rb := findResourceBlock(mainBody, res[0], res[1])
			require.NotNil(t, rb)
			assert.Contains(t, hclExprString(files["main.tf"].Bytes, rb.Body.Attributes["bucket"].Expr), "local.effective_bucket_name")
			lc := findNestedBlock(rb.Body, "lifecycle")
			require.NotNilf(t, lc, "%s.%s must declare lifecycle precondition for bucket_name/create_landing_bucket", res[0], res[1])
			pre := findNestedBlock(lc.Body, "precondition")
			require.NotNil(t, pre)
			cond := hclExprString(files["main.tf"].Bytes, pre.Body.Attributes["condition"].Expr)
			assert.Contains(t, cond, "var.create_landing_bucket")
			assert.Contains(t, cond, "var.bucket_name")
		}

		// Cloud Run service + template + PubSub labels
		loaderSvc := findResourceBlock(mainBody, "google_cloud_run_v2_service", "loader")
		require.NotNil(t, loaderSvc)
		require.Contains(t, loaderSvc.Body.Attributes, "labels")
		assert.Contains(t, hclExprString(files["main.tf"].Bytes, loaderSvc.Body.Attributes["labels"].Expr), "var.labels")
		loaderTmpl := findNestedBlock(loaderSvc.Body, "template")
		require.NotNil(t, loaderTmpl)
		require.Contains(t, loaderTmpl.Body.Attributes, "labels")
		assert.Contains(t, hclExprString(files["main.tf"].Bytes, loaderTmpl.Body.Attributes["labels"].Expr), "var.labels")

		for _, res := range [][2]string{
			{"google_pubsub_topic", "trigger"},
			{"google_pubsub_subscription", "subscription"},
		} {
			rb := findResourceBlock(mainBody, res[0], res[1])
			require.NotNil(t, rb)
			require.Contains(t, rb.Body.Attributes, "labels")
			assert.Contains(t, hclExprString(files["main.tf"].Bytes, rb.Body.Attributes["labels"].Expr), "var.labels")
		}
	})

	t.Run("analytics_runner module labels on Cloud Run v2 job and outer ExecutionTemplate only", func(t *testing.T) {
		t.Parallel()
		files := parseModuleHCLFiles(t, "analytics_runner", []string{"main.tf"})
		mainBody := files["main.tf"].Body.(*hclsyntax.Body)

		job := findResourceBlock(mainBody, "google_cloud_run_v2_job", "analytics_runner")
		require.NotNil(t, job)
		require.Contains(t, job.Body.Attributes, "labels")
		assert.Contains(t, hclExprString(files["main.tf"].Bytes, job.Body.Attributes["labels"].Expr), "var.labels")

		outerTmpl := findNestedBlock(job.Body, "template")
		require.NotNil(t, outerTmpl)
		require.Contains(t, outerTmpl.Body.Attributes, "labels", "analytics_runner outer ExecutionTemplate must set labels")
		assert.Contains(t, hclExprString(files["main.tf"].Bytes, outerTmpl.Body.Attributes["labels"].Expr), "var.labels")

		innerTmpl := findNestedBlock(outerTmpl.Body, "template")
		require.NotNil(t, innerTmpl)
		assert.NotContains(t, innerTmpl.Body.Attributes, "labels", "analytics_runner inner TaskTemplate must NOT set labels")
	})
}
