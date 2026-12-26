package monitoring_control_plane_test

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

func TestMonitoringControlPlane_Slice1_EventsDLQAndHubPassThrough(t *testing.T) {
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
