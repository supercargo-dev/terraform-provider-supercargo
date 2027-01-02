package monitoring_control_plane_test

import (
	"math"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclparse"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func parseModuleHCLFile(t *testing.T, relParts ...string) (*hcl.File, *hclsyntax.Body) {
	t.Helper()
	path := filepath.Join(append([]string{".."}, relParts...)...)
	parser := hclparse.NewParser()
	file, diags := parser.ParseHCLFile(path)
	require.False(t, diags.HasErrors(), "HCL parse errors in %s: %s", path, diags.Error())
	require.NotNil(t, file)
	body, ok := file.Body.(*hclsyntax.Body)
	require.True(t, ok, "expected *hclsyntax.Body for %s", path)
	return file, body
}

func exprSource(file *hcl.File, expr hclsyntax.Expression) string {
	if expr == nil {
		return ""
	}
	rng := expr.Range()
	return strings.TrimSpace(string(file.Bytes[rng.Start.Byte:rng.End.Byte]))
}

func findResourceBlocks(body *hclsyntax.Body, resType string) map[string]*hclsyntax.Block {
	out := make(map[string]*hclsyntax.Block)
	for _, blk := range body.Blocks {
		if blk.Type == "resource" && len(blk.Labels) == 2 && blk.Labels[0] == resType {
			out[blk.Labels[1]] = blk
		}
	}
	return out
}

func findVariableBlocks(body *hclsyntax.Body) map[string]*hclsyntax.Block {
	out := make(map[string]*hclsyntax.Block)
	for _, blk := range body.Blocks {
		if blk.Type == "variable" && len(blk.Labels) == 1 {
			out[blk.Labels[0]] = blk
		}
	}
	return out
}

func findOutputBlocks(body *hclsyntax.Body) map[string]*hclsyntax.Block {
	out := make(map[string]*hclsyntax.Block)
	for _, blk := range body.Blocks {
		if blk.Type == "output" && len(blk.Labels) == 1 {
			out[blk.Labels[0]] = blk
		}
	}
	return out
}

func findModuleBlocks(body *hclsyntax.Body) map[string]*hclsyntax.Block {
	out := make(map[string]*hclsyntax.Block)
	for _, blk := range body.Blocks {
		if blk.Type == "module" && len(blk.Labels) == 1 {
			out[blk.Labels[0]] = blk
		}
	}
	return out
}

func findLocals(body *hclsyntax.Body) map[string]hclsyntax.Expression {
	out := make(map[string]hclsyntax.Expression)
	for _, blk := range body.Blocks {
		if blk.Type == "locals" {
			for name, attr := range blk.Body.Attributes {
				out[name] = attr.Expr
			}
		}
	}
	return out
}

func findSingleNestedBlock(t *testing.T, parent *hclsyntax.Block, blockType string) *hclsyntax.Block {
	t.Helper()
	var matches []*hclsyntax.Block
	for _, blk := range parent.Body.Blocks {
		if blk.Type == blockType {
			matches = append(matches, blk)
		}
	}
	require.Len(t, matches, 1, "expected exactly 1 %s block inside %s %v", blockType, parent.Type, parent.Labels)
	return matches[0]
}

func TestEventsDLQAndHubPassThrough(t *testing.T) {
	t.Parallel()

	t.Run("AC1_EventsDLQVariableAndAlert", func(t *testing.T) {
		t.Parallel()
		varsFile, varsBody := parseModuleHCLFile(t, "variables.tf")
		vars := findVariableBlocks(varsBody)

		dlqVar, ok := vars["events_dlq_subscription_name"]
		require.True(t, ok, "variables.tf missing variable events_dlq_subscription_name")
		assert.Equal(t, "string", exprSource(varsFile, dlqVar.Body.Attributes["type"].Expr))
		assert.Equal(t, `""`, exprSource(varsFile, dlqVar.Body.Attributes["default"].Expr))

		mainFile, mainBody := parseModuleHCLFile(t, "main.tf")
		locals := findLocals(mainBody)
		dlqIDExpr, hasLocal := locals["events_dlq_subscription_id"]
		require.True(t, hasLocal, "main.tf missing local.events_dlq_subscription_id")
		wantNormalizer := `var.events_dlq_subscription_name != null && var.events_dlq_subscription_name != "" ? element(split("/", var.events_dlq_subscription_name), length(split("/", var.events_dlq_subscription_name)) - 1) : ""`
		assert.Equal(t, wantNormalizer, exprSource(mainFile, dlqIDExpr))

		alerts := findResourceBlocks(mainBody, "google_monitoring_alert_policy")
		dlqAlert, ok := alerts["events_dlq_backlog"]
		require.True(t, ok, "main.tf missing google_monitoring_alert_policy.events_dlq_backlog")

		wantCount := `var.enable_control_plane_alerts && var.events_dlq_subscription_name != null && var.events_dlq_subscription_name != "" ? 1 : 0`
		countSrc := exprSource(mainFile, dlqAlert.Body.Attributes["count"].Expr)
		assert.Equal(t, wantCount, countSrc)
		assert.NotContains(t, countSrc, ".id")
		assert.NotContains(t, countSrc, ".uri")
		assert.NotContains(t, countSrc, ".email")

		assert.Equal(t, "var.project_id", exprSource(mainFile, dlqAlert.Body.Attributes["project"].Expr))
		assert.Equal(t, `"[Tier 1] [DATA] Hub Events Dead Letter Queue Backlog${local.name_suffix_display}"`, exprSource(mainFile, dlqAlert.Body.Attributes["display_name"].Expr))
		assert.Equal(t, `"OR"`, exprSource(mainFile, dlqAlert.Body.Attributes["combiner"].Expr))
		assert.Equal(t, "local.all_alert_notification_channels", exprSource(mainFile, dlqAlert.Body.Attributes["notification_channels"].Expr))

		condBlk := findSingleNestedBlock(t, dlqAlert, "conditions")
		threshBlk := findSingleNestedBlock(t, condBlk, "condition_threshold")
		filterSrc := exprSource(mainFile, threshBlk.Body.Attributes["filter"].Expr)
		assert.Contains(t, filterSrc, `resource.type = \"pubsub_subscription\"`)
		assert.Contains(t, filterSrc, `resource.labels.subscription_id = \"${local.events_dlq_subscription_id}\"`)
		assert.Contains(t, filterSrc, `metric.type = \"pubsub.googleapis.com/subscription/num_undelivered_messages\"`)
		assert.Equal(t, `"0s"`, exprSource(mainFile, threshBlk.Body.Attributes["duration"].Expr))
		assert.Equal(t, `"COMPARISON_GT"`, exprSource(mainFile, threshBlk.Body.Attributes["comparison"].Expr))
		assert.Equal(t, "0", exprSource(mainFile, threshBlk.Body.Attributes["threshold_value"].Expr))

		triggerBlk := findSingleNestedBlock(t, threshBlk, "trigger")
		assert.Equal(t, "1", exprSource(mainFile, triggerBlk.Body.Attributes["count"].Expr))

		aggBlk := findSingleNestedBlock(t, threshBlk, "aggregations")
		assert.Equal(t, `"60s"`, exprSource(mainFile, aggBlk.Body.Attributes["alignment_period"].Expr))
		assert.Equal(t, `"ALIGN_MAX"`, exprSource(mainFile, aggBlk.Body.Attributes["per_series_aligner"].Expr))

		docBlk := findSingleNestedBlock(t, dlqAlert, "documentation")
		docSrc := exprSource(mainFile, docBlk.Body.Attributes["content"].Expr)
		assert.LessOrEqual(t, len(docSrc), 800, "events_dlq_backlog documentation exceeds 800 chars")
		assert.Contains(t, docSrc, "gcloud pubsub subscriptions pull ${local.events_dlq_subscription_id} --limit=5 --auto-ack=false")
		assert.Equal(t, `"text/markdown"`, exprSource(mainFile, docBlk.Body.Attributes["mime_type"].Expr))

		stratBlk := findSingleNestedBlock(t, dlqAlert, "alert_strategy")
		assert.Equal(t, `"604800s"`, exprSource(mainFile, stratBlk.Body.Attributes["auto_close"].Expr))
		for _, nested := range stratBlk.Body.Blocks {
			assert.NotEqual(t, "notification_rate_limit", nested.Type, "condition_threshold alert_strategy must not set notification_rate_limit")
		}
	})

	t.Run("AC1_EventsDLQOutput", func(t *testing.T) {
		t.Parallel()
		outFile, outBody := parseModuleHCLFile(t, "outputs.tf")
		outputs := findOutputBlocks(outBody)

		blk, ok := outputs["events_dlq_backlog_alert_id"]
		require.True(t, ok, "outputs.tf missing events_dlq_backlog_alert_id")
		assert.Equal(t, "try(google_monitoring_alert_policy.events_dlq_backlog[0].id, null)", exprSource(outFile, blk.Body.Attributes["value"].Expr))
	})

	t.Run("AC2_HubMonitoringPassThrough", func(t *testing.T) {
		t.Parallel()
		hubFile, hubBody := parseModuleHCLFile(t, "..", "hub", "main.tf")
		modules := findModuleBlocks(hubBody)
		monMod, ok := modules["monitoring"]
		require.True(t, ok, "modules/hub/main.tf missing module \"monitoring\"")

		assert.Equal(t, "var.enable_monitoring ? 1 : 0", exprSource(hubFile, monMod.Body.Attributes["count"].Expr))
		assert.Equal(t, `"../monitoring_control_plane"`, exprSource(hubFile, monMod.Body.Attributes["source"].Expr))

		dlqAttr, hasDLQ := monMod.Body.Attributes["events_dlq_subscription_name"]
		require.True(t, hasDLQ, "module \"monitoring\" missing events_dlq_subscription_name")
		assert.Equal(t, "google_pubsub_subscription.events_dlq_sub.name", exprSource(hubFile, dlqAttr.Expr))

		expectedForwarded := map[string]string{
			"project_id":                  "var.project_id",
			"environment":                 "var.environment",
			"name_suffix":                 "var.name_suffix",
			"region":                      "var.region",
			"hub_service_name":            "google_cloud_run_v2_service.hub.name",
			"shovel_service_name":         "google_cloud_run_v2_service.shovel.name",
			"hub_max_instances":           "var.max_instances",
			"shovel_max_instances":        "var.shovel_max_instances",
			"shovel_trigger_name":         "google_eventarc_trigger.outbox_trigger.name",
			"firestore_database_id":       "google_firestore_database.database.name",
			"sla_tier":                    "var.sla_tier",
			"alert_slack_channel":         "var.alert_slack_channel",
			"alert_email_address":         "var.alert_email_address",
			"alert_pagerduty_service_key": "var.alert_pagerduty_service_key",
		}
		for k, want := range expectedForwarded {
			attr, exists := monMod.Body.Attributes[k]
			require.True(t, exists, "module \"monitoring\" missing attribute %s", k)
			assert.Equal(t, want, exprSource(hubFile, attr.Expr))
		}

		// Verify google_pubsub_subscription.events_dlq_sub remains unconditional
		subs := findResourceBlocks(hubBody, "google_pubsub_subscription")
		dlqSub, ok := subs["events_dlq_sub"]
		require.True(t, ok, "modules/hub/main.tf missing google_pubsub_subscription.events_dlq_sub")
		_, hasCount := dlqSub.Body.Attributes["count"]
		assert.False(t, hasCount, "events_dlq_sub must remain unconditional")

		// Verify enable_monitoring default remains false in modules/hub/variables.tf
		hubVarsFile, hubVarsBody := parseModuleHCLFile(t, "..", "hub", "variables.tf")
		hubVars := findVariableBlocks(hubVarsBody)
		enMon, ok := hubVars["enable_monitoring"]
		require.True(t, ok, "modules/hub/variables.tf missing enable_monitoring")
		assert.Equal(t, "false", exprSource(hubVarsFile, enMon.Body.Attributes["default"].Expr))
	})
}

func TestAlertVariables(t *testing.T) {
	t.Parallel()
	varsFile, varsBody := parseModuleHCLFile(t, "variables.tf")
	vars := findVariableBlocks(varsBody)

	gwVar, ok := vars["gateway_service_name"]
	require.True(t, ok, "variables.tf missing variable gateway_service_name")
	assert.Equal(t, "string", exprSource(varsFile, gwVar.Body.Attributes["type"].Expr))
	assert.Equal(t, `""`, exprSource(varsFile, gwVar.Body.Attributes["default"].Expr))

	jobVar, ok := vars["analytics_job_names"]
	require.True(t, ok, "variables.tf missing variable analytics_job_names")
	assert.Equal(t, "list(string)", exprSource(varsFile, jobVar.Body.Attributes["type"].Expr))
	assert.Equal(t, `["analytics-collector", "analytics-detector"]`, exprSource(varsFile, jobVar.Body.Attributes["default"].Expr))

	thresholdSpecs := []struct {
		name       string
		defaultVal string
	}{
		{name: "control_plane_error_spike_threshold", defaultVal: "10"},
		{name: "otel_metrics_export_failure_threshold", defaultVal: "3"},
	}

	for _, spec := range thresholdSpecs {
		blk, exists := vars[spec.name]
		require.True(t, exists, "variables.tf missing variable %s", spec.name)
		assert.Equal(t, "number", exprSource(varsFile, blk.Body.Attributes["type"].Expr))
		assert.Equal(t, spec.defaultVal, exprSource(varsFile, blk.Body.Attributes["default"].Expr))

		valBlk := findSingleNestedBlock(t, blk, "validation")
		condAttr, hasCond := valBlk.Body.Attributes["condition"]
		require.True(t, hasCond, "%s validation missing condition", spec.name)
		condSrc := exprSource(varsFile, condAttr.Expr)
		assert.Contains(t, condSrc, "var."+spec.name+" >= 0")
		assert.Contains(t, condSrc, "floor(var."+spec.name+") == var."+spec.name)

		// TF v1.5.7 rule: validation condition may only reference its own variable.
		for _, trav := range condAttr.Expr.Variables() {
			if len(trav) >= 2 {
				if root, ok := trav[0].(hcl.TraverseRoot); ok && root.Name == "var" {
					attr, ok := trav[1].(hcl.TraverseAttr)
					require.True(t, ok)
					assert.Equal(t, spec.name, attr.Name, "TF v1.5.7 forbids cross-variable reference in %s validation", spec.name)
				}
			}
		}

		errAttr, hasErr := valBlk.Body.Attributes["error_message"]
		require.True(t, hasErr, "%s validation missing error_message", spec.name)
		assert.NotEmpty(t, exprSource(varsFile, errAttr.Expr))
	}
}

func TestErrorSpikeAlert(t *testing.T) {
	t.Parallel()
	mainFile, mainBody := parseModuleHCLFile(t, "main.tf")

	locals := findLocals(mainBody)
	svcListExpr, ok := locals["control_plane_error_log_services"]
	require.True(t, ok, "main.tf missing local.control_plane_error_log_services")
	svcListSrc := exprSource(mainFile, svcListExpr)
	for _, v := range []string{
		"var.hub_service_name",
		"var.vault_service_name",
		"var.gateway_service_name",
		"var.shovel_service_name",
		"var.mcp_service_name",
	} {
		assert.Contains(t, svcListSrc, v)
	}
	assert.NotContains(t, svcListSrc, "var.console_service_name")
	assert.Contains(t, svcListSrc, "s != null && s != \"\"")

	svcFilterExpr, ok := locals["control_plane_error_log_service_filter"]
	require.True(t, ok, "main.tf missing local.control_plane_error_log_service_filter")
	svcFilterSrc := exprSource(mainFile, svcFilterExpr)
	assert.Contains(t, svcFilterSrc, `join(" OR "`)

	metrics := findResourceBlocks(mainBody, "google_logging_metric")
	errMetric, ok := metrics["control_plane_error_logs"]
	require.True(t, ok, "main.tf missing google_logging_metric.control_plane_error_logs")

	wantCount := "var.enable_control_plane_alerts && length(local.control_plane_error_log_services) > 0 ? 1 : 0"
	assert.Equal(t, wantCount, exprSource(mainFile, errMetric.Body.Attributes["count"].Expr))
	assert.Equal(t, "var.project_id", exprSource(mainFile, errMetric.Body.Attributes["project"].Expr))
	assert.Equal(t, `"supercargo_control_plane_errors${local.name_suffix_id}"`, exprSource(mainFile, errMetric.Body.Attributes["name"].Expr))

	metricFilter := exprSource(mainFile, errMetric.Body.Attributes["filter"].Expr)
	assert.Contains(t, metricFilter, `resource.type=\"cloud_run_revision\"`)
	assert.Contains(t, metricFilter, `resource.labels.service_name=(${local.control_plane_error_log_service_filter})`)
	assert.Contains(t, metricFilter, `severity>=ERROR`)

	_, hasLabelExtractors := errMetric.Body.Attributes["label_extractors"]
	assert.False(t, hasLabelExtractors, "control_plane_error_logs must have zero label_extractors")

	descBlk := findSingleNestedBlock(t, errMetric, "metric_descriptor")
	assert.Equal(t, `"DELTA"`, exprSource(mainFile, descBlk.Body.Attributes["metric_kind"].Expr))
	assert.Equal(t, `"INT64"`, exprSource(mainFile, descBlk.Body.Attributes["value_type"].Expr))
	assert.Equal(t, `"1"`, exprSource(mainFile, descBlk.Body.Attributes["unit"].Expr))

	alerts := findResourceBlocks(mainBody, "google_monitoring_alert_policy")
	errAlert, ok := alerts["control_plane_error_spike"]
	require.True(t, ok, "main.tf missing google_monitoring_alert_policy.control_plane_error_spike")

	assert.Equal(t, wantCount, exprSource(mainFile, errAlert.Body.Attributes["count"].Expr))
	assert.Equal(t, "[google_logging_metric.control_plane_error_logs]", exprSource(mainFile, errAlert.Body.Attributes["depends_on"].Expr))
	assert.Equal(t, "local.all_alert_notification_channels", exprSource(mainFile, errAlert.Body.Attributes["notification_channels"].Expr))

	condBlk := findSingleNestedBlock(t, errAlert, "conditions")
	threshBlk := findSingleNestedBlock(t, condBlk, "condition_threshold")
	alertFilter := exprSource(mainFile, threshBlk.Body.Attributes["filter"].Expr)
	assert.Contains(t, alertFilter, `resource.type = \"cloud_run_revision\"`)
	assert.Contains(t, alertFilter, `logging.googleapis.com/user/${google_logging_metric.control_plane_error_logs[0].name}`)
	assert.Equal(t, `"0s"`, exprSource(mainFile, threshBlk.Body.Attributes["duration"].Expr))
	assert.Equal(t, `"COMPARISON_GT"`, exprSource(mainFile, threshBlk.Body.Attributes["comparison"].Expr))
	assert.Equal(t, "var.control_plane_error_spike_threshold", exprSource(mainFile, threshBlk.Body.Attributes["threshold_value"].Expr))

	triggerBlk := findSingleNestedBlock(t, threshBlk, "trigger")
	assert.Equal(t, "1", exprSource(mainFile, triggerBlk.Body.Attributes["count"].Expr))

	aggBlk := findSingleNestedBlock(t, threshBlk, "aggregations")
	assert.Equal(t, `"300s"`, exprSource(mainFile, aggBlk.Body.Attributes["alignment_period"].Expr))
	assert.Equal(t, `"ALIGN_DELTA"`, exprSource(mainFile, aggBlk.Body.Attributes["per_series_aligner"].Expr))
	assert.Equal(t, `"REDUCE_SUM"`, exprSource(mainFile, aggBlk.Body.Attributes["cross_series_reducer"].Expr))
	assert.Equal(t, `["resource.label.service_name"]`, exprSource(mainFile, aggBlk.Body.Attributes["group_by_fields"].Expr))

	docBlk := findSingleNestedBlock(t, errAlert, "documentation")
	docSrc := exprSource(mainFile, docBlk.Body.Attributes["content"].Expr)
	assert.LessOrEqual(t, len(docSrc), 800)
	assert.Contains(t, docSrc, "gcloud logging read")

	stratBlk := findSingleNestedBlock(t, errAlert, "alert_strategy")
	assert.Equal(t, `"604800s"`, exprSource(mainFile, stratBlk.Body.Attributes["auto_close"].Expr))
	for _, nested := range stratBlk.Body.Blocks {
		assert.NotEqual(t, "notification_rate_limit", nested.Type)
	}
}

func TestOTelExportAlert(t *testing.T) {
	t.Parallel()
	mainFile, mainBody := parseModuleHCLFile(t, "main.tf")

	metrics := findResourceBlocks(mainBody, "google_logging_metric")
	otelMetric, ok := metrics["otel_metrics_export_failures"]
	require.True(t, ok, "main.tf missing google_logging_metric.otel_metrics_export_failures")

	wantCount := "var.enable_control_plane_alerts && length(local.control_plane_error_log_services) > 0 ? 1 : 0"
	assert.Equal(t, wantCount, exprSource(mainFile, otelMetric.Body.Attributes["count"].Expr))
	assert.Equal(t, "var.project_id", exprSource(mainFile, otelMetric.Body.Attributes["project"].Expr))
	assert.Equal(t, `"supercargo_otel_export_failures${local.name_suffix_id}"`, exprSource(mainFile, otelMetric.Body.Attributes["name"].Expr))

	metricFilter := exprSource(mainFile, otelMetric.Body.Attributes["filter"].Expr)
	assert.Contains(t, metricFilter, `resource.type=\"cloud_run_revision\"`)
	assert.Contains(t, metricFilter, `resource.labels.service_name=(${local.control_plane_error_log_service_filter})`)
	assert.Contains(t, metricFilter, `failed to upload metrics`)

	_, hasLabelExtractors := otelMetric.Body.Attributes["label_extractors"]
	assert.False(t, hasLabelExtractors, "otel_metrics_export_failures must have zero label_extractors")

	descBlk := findSingleNestedBlock(t, otelMetric, "metric_descriptor")
	assert.Equal(t, `"DELTA"`, exprSource(mainFile, descBlk.Body.Attributes["metric_kind"].Expr))
	assert.Equal(t, `"INT64"`, exprSource(mainFile, descBlk.Body.Attributes["value_type"].Expr))
	assert.Equal(t, `"1"`, exprSource(mainFile, descBlk.Body.Attributes["unit"].Expr))

	alerts := findResourceBlocks(mainBody, "google_monitoring_alert_policy")
	otelAlert, ok := alerts["otel_metrics_export_failure"]
	require.True(t, ok, "main.tf missing google_monitoring_alert_policy.otel_metrics_export_failure")

	assert.Equal(t, wantCount, exprSource(mainFile, otelAlert.Body.Attributes["count"].Expr))
	assert.Equal(t, "[google_logging_metric.otel_metrics_export_failures]", exprSource(mainFile, otelAlert.Body.Attributes["depends_on"].Expr))
	assert.Equal(t, "local.tier2_alert_notification_channels", exprSource(mainFile, otelAlert.Body.Attributes["notification_channels"].Expr))

	condBlk := findSingleNestedBlock(t, otelAlert, "conditions")
	threshBlk := findSingleNestedBlock(t, condBlk, "condition_threshold")
	alertFilter := exprSource(mainFile, threshBlk.Body.Attributes["filter"].Expr)
	assert.Contains(t, alertFilter, `resource.type = \"cloud_run_revision\"`)
	assert.Contains(t, alertFilter, `logging.googleapis.com/user/${google_logging_metric.otel_metrics_export_failures[0].name}`)
	assert.Equal(t, `"0s"`, exprSource(mainFile, threshBlk.Body.Attributes["duration"].Expr))
	assert.Equal(t, `"COMPARISON_GT"`, exprSource(mainFile, threshBlk.Body.Attributes["comparison"].Expr))
	assert.Equal(t, "var.otel_metrics_export_failure_threshold", exprSource(mainFile, threshBlk.Body.Attributes["threshold_value"].Expr))

	triggerBlk := findSingleNestedBlock(t, threshBlk, "trigger")
	assert.Equal(t, "1", exprSource(mainFile, triggerBlk.Body.Attributes["count"].Expr))

	aggBlk := findSingleNestedBlock(t, threshBlk, "aggregations")
	assert.Equal(t, `"300s"`, exprSource(mainFile, aggBlk.Body.Attributes["alignment_period"].Expr))
	assert.Equal(t, `"ALIGN_DELTA"`, exprSource(mainFile, aggBlk.Body.Attributes["per_series_aligner"].Expr))
	assert.Equal(t, `"REDUCE_SUM"`, exprSource(mainFile, aggBlk.Body.Attributes["cross_series_reducer"].Expr))
	assert.Equal(t, `["resource.label.service_name"]`, exprSource(mainFile, aggBlk.Body.Attributes["group_by_fields"].Expr))

	docBlk := findSingleNestedBlock(t, otelAlert, "documentation")
	docSrc := exprSource(mainFile, docBlk.Body.Attributes["content"].Expr)
	assert.LessOrEqual(t, len(docSrc), 800)
	assert.Contains(t, docSrc, "gcloud logging read")

	stratBlk := findSingleNestedBlock(t, otelAlert, "alert_strategy")
	assert.Equal(t, `"604800s"`, exprSource(mainFile, stratBlk.Body.Attributes["auto_close"].Expr))
	for _, nested := range stratBlk.Body.Blocks {
		assert.NotEqual(t, "notification_rate_limit", nested.Type)
	}
}

func TestAnalyticsJobsAndOutputs(t *testing.T) {
	t.Parallel()
	mainFile, mainBody := parseModuleHCLFile(t, "main.tf")
	locals := findLocals(mainBody)

	jobsExpr, ok := locals["monitored_batch_jobs"]
	require.True(t, ok, "main.tf missing local.monitored_batch_jobs")
	jobsSrc := exprSource(mainFile, jobsExpr)
	assert.Contains(t, jobsSrc, "var.analytics_job_names")
	assert.Contains(t, jobsSrc, "coalesce(var.analytics_job_names, [])")

	// Preserve job_failed_execution for_each verbatim
	alerts := findResourceBlocks(mainBody, "google_monitoring_alert_policy")
	jobAlert, ok := alerts["job_failed_execution"]
	require.True(t, ok, "main.tf missing job_failed_execution")
	assert.Equal(t, "var.enable_control_plane_alerts ? local.monitored_batch_jobs : toset([])", exprSource(mainFile, jobAlert.Body.Attributes["for_each"].Expr))

	// Preserve modules/hub/main.tf monitored_batch_jobs = [] opt-out
	hubFile, hubBody := parseModuleHCLFile(t, "..", "hub", "main.tf")
	monMod := findModuleBlocks(hubBody)["monitoring"]
	require.NotNil(t, monMod)
	assert.Equal(t, "[]", exprSource(hubFile, monMod.Body.Attributes["monitored_batch_jobs"].Expr))

	// Verify all 5 nullable ID outputs
	outFile, outBody := parseModuleHCLFile(t, "outputs.tf")
	outputs := findOutputBlocks(outBody)
	expectedOutputs := map[string]string{
		"events_dlq_backlog_alert_id":            "try(google_monitoring_alert_policy.events_dlq_backlog[0].id, null)",
		"control_plane_error_logs_metric_id":     "try(google_logging_metric.control_plane_error_logs[0].id, null)",
		"control_plane_error_spike_alert_id":     "try(google_monitoring_alert_policy.control_plane_error_spike[0].id, null)",
		"otel_metrics_export_failures_metric_id": "try(google_logging_metric.otel_metrics_export_failures[0].id, null)",
		"otel_metrics_export_failure_alert_id":   "try(google_monitoring_alert_policy.otel_metrics_export_failure[0].id, null)",
	}
	for name, wantExpr := range expectedOutputs {
		blk, exists := outputs[name]
		require.True(t, exists, "outputs.tf missing output %s", name)
		assert.Equal(t, wantExpr, exprSource(outFile, blk.Body.Attributes["value"].Expr), "output %s value mismatch", name)
	}
}

func TestBoundaryMatrixAndSafety(t *testing.T) {
	t.Parallel()

	t.Run("SafetyChecks", func(t *testing.T) {
		t.Parallel()
		mainFile, mainBody := parseModuleHCLFile(t, "main.tf")

		// 1. local.raw_control_plane_services must NOT include gateway
		locals := findLocals(mainBody)
		rawServicesSrc := exprSource(mainFile, locals["raw_control_plane_services"])
		assert.NotContains(t, rawServicesSrc, "gateway_service_name")
		assert.NotContains(t, rawServicesSrc, "gateway =")

		// 2. PlanTimeDeterminism across main.tf, slos.tf, dashboards.tf
		for _, tfFile := range []string{"main.tf", "slos.tf", "dashboards.tf"} {
			f, body := parseModuleHCLFile(t, tfFile)
			for _, blk := range body.Blocks {
				if blk.Type == "resource" {
					resName := blk.Labels[0] + "." + blk.Labels[1]
					if countAttr, ok := blk.Body.Attributes["count"]; ok {
						src := exprSource(f, countAttr.Expr)
						assert.False(t, strings.Contains(src, ".id") || strings.Contains(src, ".uri") || strings.Contains(src, ".email"),
							"resource %s count in %s must be plan-time deterministic: %s", resName, tfFile, src)
					}
					if forEachAttr, ok := blk.Body.Attributes["for_each"]; ok {
						src := exprSource(f, forEachAttr.Expr)
						assert.False(t, strings.Contains(src, ".id") || strings.Contains(src, ".uri") || strings.Contains(src, ".email"),
							"resource %s for_each in %s must be plan-time deterministic: %s", resName, tfFile, src)
					}
				}
			}
		}

		// 3. DocumentationStringLength <= 800, gcloud present, no secrets, and no notification_rate_limit on condition_threshold
		for _, tfFile := range []string{"main.tf", "slos.tf"} {
			f, body := parseModuleHCLFile(t, tfFile)
			alerts := findResourceBlocks(body, "google_monitoring_alert_policy")
			for name, blk := range alerts {
				docBlk := findSingleNestedBlock(t, blk, "documentation")
				docSrc := exprSource(f, docBlk.Body.Attributes["content"].Expr)
				assert.LessOrEqual(t, len(docSrc), 800, "%s in %s documentation exceeds 800 chars", name, tfFile)
				assert.Contains(t, docSrc, "gcloud", "%s in %s documentation must contain gcloud", name, tfFile)
				assert.NotContains(t, docSrc, "Bearer ")
				assert.NotContains(t, docSrc, "ghp"+"_")
				assert.NotContains(t, docSrc, "github_pat"+"_")

				condBlk := findSingleNestedBlock(t, blk, "conditions")
				var hasThreshold bool
				for _, nested := range condBlk.Body.Blocks {
					if nested.Type == "condition_threshold" {
						hasThreshold = true
						if filterAttr, ok := nested.Body.Attributes["filter"]; ok {
							filterSrc := exprSource(f, filterAttr.Expr)
							assert.NotContains(t, filterSrc, "Bearer ")
							assert.NotContains(t, filterSrc, "ghp"+"_")
						}
					}
				}
				if hasThreshold {
					for _, nested := range blk.Body.Blocks {
						if nested.Type == "alert_strategy" {
							for _, s := range nested.Body.Blocks {
								assert.NotEqual(t, "notification_rate_limit", s.Type, "%s in %s uses condition_threshold and must not set notification_rate_limit", name, tfFile)
							}
						}
					}
				}
			}
		}
	})

	t.Run("PolymorphicBoundaryMatrix", func(t *testing.T) {
		t.Parallel()

		// Threshold validator model matching TF v1.5.7 number + floor(x) == x && >= 0
		validateThreshold := func(val any) (bool, int64) {
			if val == nil {
				return false, 0
			}
			var n float64
			switch v := val.(type) {
			case int:
				n = float64(v)
			case int64:
				n = float64(v)
			case float64:
				n = v
			default:
				return false, 0
			}
			if math.IsNaN(n) || math.IsInf(n, 0) {
				return false, 0
			}
			if n < 0 || math.Floor(n) != n {
				return false, 0
			}
			return true, int64(n)
		}

		thresholdCases := []struct {
			name      string
			val       any
			wantValid bool
			wantInt   int64
		}{
			{name: "zero_value_valid", val: int64(0), wantValid: true, wantInt: 0},
			{name: "zero_float_valid", val: float64(0.0), wantValid: true, wantInt: 0},
			{name: "default_otel_3", val: 3, wantValid: true, wantInt: 3},
			{name: "default_error_10", val: 10, wantValid: true, wantInt: 10},
			{name: "negative_invalid", val: -1, wantValid: false},
			{name: "fractional_invalid", val: 2.5, wantValid: false},
			{name: "nan_invalid", val: math.NaN(), wantValid: false},
			{name: "inf_invalid", val: math.Inf(1), wantValid: false},
			{name: "string_invalid", val: "10", wantValid: false},
			{name: "bool_invalid", val: false, wantValid: false},
			{name: "nil_invalid", val: nil, wantValid: false},
		}

		for _, tc := range thresholdCases {
			tc := tc
			t.Run("threshold_"+tc.name, func(t *testing.T) {
				t.Parallel()
				ok, got := validateThreshold(tc.val)
				assert.Equal(t, tc.wantValid, ok)
				if tc.wantValid {
					assert.Equal(t, tc.wantInt, got)
				}
			})
		}

		// DLQ subscription normalizer & guard model
		evalDLQ := func(enableAlerts any, subName any) (enabled bool, subID string) {
			en, ok := enableAlerts.(bool)
			if !ok || !en {
				return false, ""
			}
			s, ok := subName.(string)
			if !ok || s == "" {
				return false, ""
			}
			parts := strings.Split(s, "/")
			return true, parts[len(parts)-1]
		}

		dlqCases := []struct {
			name        string
			enable      any
			sub         any
			wantEnabled bool
			wantID      string
		}{
			{name: "empty_string", enable: true, sub: "", wantEnabled: false, wantID: ""},
			{name: "null_value", enable: true, sub: nil, wantEnabled: false, wantID: ""},
			{name: "alerts_disabled", enable: false, sub: "supercargo-events-dlq-sub", wantEnabled: false, wantID: ""},
			{name: "short_name", enable: true, sub: "supercargo-events-dlq-sub", wantEnabled: true, wantID: "supercargo-events-dlq-sub"},
			{name: "full_resource_path", enable: true, sub: "projects/my-proj/subscriptions/supercargo-events-dlq-sub-dev", wantEnabled: true, wantID: "supercargo-events-dlq-sub-dev"},
		}

		for _, tc := range dlqCases {
			tc := tc
			t.Run("dlq_"+tc.name, func(t *testing.T) {
				t.Parallel()
				gotEn, gotID := evalDLQ(tc.enable, tc.sub)
				assert.Equal(t, tc.wantEnabled, gotEn)
				assert.Equal(t, tc.wantID, gotID)
			})
		}

		// Service filter & batch jobs model
		evalServiceFilter := func(enableAlerts any, services []any) (count int, filter string) {
			en, ok := enableAlerts.(bool)
			if !ok || !en {
				return 0, ""
			}
			var clean []string
			for _, raw := range services {
				if s, ok := raw.(string); ok && s != "" {
					clean = append(clean, `"`+s+`"`)
				}
			}
			if len(clean) == 0 {
				return 0, ""
			}
			return 1, strings.Join(clean, " OR ")
		}

		cnt, flt := evalServiceFilter(true, []any{"hub", nil, "gateway", "", "supercargo-mcp"})
		assert.Equal(t, 1, cnt)
		assert.Equal(t, `"hub" OR "gateway" OR "supercargo-mcp"`, flt)

		cntEmpty, fltEmpty := evalServiceFilter(true, []any{"", nil, ""})
		assert.Equal(t, 0, cntEmpty)
		assert.Equal(t, "", fltEmpty)
	})
}

func TestMonitoringControlPlane_ConsoleAndAnalyticsDashboardRetired(t *testing.T) {
	t.Parallel()

	t.Run("AC4_VariablesCleaned", func(t *testing.T) {
		t.Parallel()
		_, varsBody := parseModuleHCLFile(t, "variables.tf")
		vars := findVariableBlocks(varsBody)

		for _, retired := range []string{
			"console_service_name",
			"console_max_instances",
			"analytics_dashboard_service_name",
			"analytics_dashboard_max_instances",
		} {
			_, exists := vars[retired]
			assert.False(t, exists, "variables.tf must remove retired variable %s", retired)
		}

		for _, retained := range []string{"mcp_service_name", "mcp_max_instances"} {
			_, exists := vars[retained]
			assert.True(t, exists, "variables.tf must retain %s", retained)
		}
	})

	t.Run("AC4_MainLocalsCleaned", func(t *testing.T) {
		t.Parallel()
		mainFile, mainBody := parseModuleHCLFile(t, "main.tf")
		locals := findLocals(mainBody)

		rawSvcsExpr, ok := locals["raw_control_plane_services"]
		require.True(t, ok, "main.tf missing local.raw_control_plane_services")
		rawSvcsSrc := exprSource(mainFile, rawSvcsExpr)
		assert.NotContains(t, rawSvcsSrc, "console_service_name")
		assert.NotContains(t, rawSvcsSrc, "analytics_dashboard")
		assert.Contains(t, rawSvcsSrc, "var.mcp_service_name")

		errLogExpr, ok := locals["control_plane_error_log_services"]
		require.True(t, ok, "main.tf missing local.control_plane_error_log_services")
		errLogSrc := exprSource(mainFile, errLogExpr)
		assert.NotContains(t, errLogSrc, "var.console_service_name")
		assert.Contains(t, errLogSrc, "var.mcp_service_name")
	})

	t.Run("AC4_DashboardsSection4AndSLOsClean", func(t *testing.T) {
		t.Parallel()
		dashFile, dashBody := parseModuleHCLFile(t, "dashboards.tf")
		dashboards := findResourceBlocks(dashBody, "google_monitoring_dashboard")
		govDash, ok := dashboards["governance_privacy"]
		require.True(t, ok, "dashboards.tf missing google_monitoring_dashboard.governance_privacy")

		dashJSONSrc := exprSource(dashFile, govDash.Body.Attributes["dashboard_json"].Expr)
		assert.Contains(t, dashJSONSrc, "Companion Service Interactions")
		assert.Contains(t, dashJSONSrc, "### Section 4: Companion Service Interactions (Supercargo MCP)")
		assert.Contains(t, dashJSONSrc, "MCP Companion Service Requests")
		assert.Contains(t, dashJSONSrc, "MCP Companion Service P99 Latency")
		assert.Contains(t, dashJSONSrc, "run.googleapis.com/request_latencies")
		assert.Contains(t, dashJSONSrc, "ALIGN_PERCENTILE_99")
		assert.NotContains(t, dashJSONSrc, "Console Companion Service Requests")
		assert.NotContains(t, dashJSONSrc, "var.console_service_name")
		assert.NotContains(t, dashJSONSrc, "Console Direct IAP")
		assert.NotContains(t, dashJSONSrc, "analytics_dashboard")

		sloFile, sloBody := parseModuleHCLFile(t, "slos.tf")
		sloSrc := string(sloFile.Bytes)
		assert.NotContains(t, strings.ToLower(sloSrc), "console")
		assert.NotContains(t, strings.ToLower(sloSrc), "analytics_dashboard")
		assert.NotEmpty(t, sloBody.Blocks)
	})
}
