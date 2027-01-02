package hub_test

import (
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestHubConsoleRetired(t *testing.T) {
	t.Parallel()

	t.Run("AC1_MainConsoleResourcesAndLocalsRemoved", func(t *testing.T) {
		t.Parallel()
		_, mainBody := parseHubHCLFile(t, "main.tf")

		retiredLocals := []string{
			"console_iap_audience",
			"console_telemetry_identity_salt",
		}
		for _, blk := range mainBody.Blocks {
			if blk.Type == "locals" {
				for _, name := range retiredLocals {
					_, exists := blk.Body.Attributes[name]
					assert.False(t, exists, "local.%s must be removed from modules/hub/main.tf", name)
				}
			}
		}

		retiredResources := []struct {
			resType string
			name    string
		}{
			{"google_service_account", "console_runtime"},
			{"google_cloud_run_v2_service_iam_member", "console_hub_invoker"},
			{"google_cloud_run_v2_service", "console"},
			{"google_cloud_run_v2_service_iam_member", "console_invokers"},
			{"google_cloud_run_v2_service_iam_member", "console_iap_service_agent_invoker"},
			{"google_iap_web_cloud_run_service_iam_member", "console_iap_accessors"},
		}
		for _, res := range retiredResources {
			blocks := findResourceBlocks(mainBody, res.resType)
			_, exists := blocks[res.name]
			assert.False(t, exists, "resource %s.%s must be removed from modules/hub/main.tf", res.resType, res.name)
		}
	})

	t.Run("AC1_VariablesAndOutputsRemoved", func(t *testing.T) {
		t.Parallel()
		_, varsBody := parseHubHCLFile(t, "variables.tf")
		vars := findVariableBlocks(varsBody)

		retiredVars := []string{
			"console_enabled",
			"console_image_tag",
			"console_max_instances",
			"console_allowed_invokers",
			"console_iap_enabled",
			"console_iap_audience",
			"console_iap_allowed_members",
			"console_telemetry_identity_salt",
		}
		for _, name := range retiredVars {
			_, exists := vars[name]
			assert.False(t, exists, "variable %q must be removed from modules/hub/variables.tf", name)
		}

		_, outBody := parseHubHCLFile(t, "outputs.tf")
		for _, blk := range outBody.Blocks {
			if blk.Type == "output" && len(blk.Labels) == 1 {
				assert.False(t, strings.HasPrefix(blk.Labels[0], "console_"), "retired output %q must be removed from modules/hub/outputs.tf", blk.Labels[0])
			}
		}
	})

	t.Run("AC2_GitHubAppAndMonitoringSeamsCleaned", func(t *testing.T) {
		t.Parallel()
		mainFile, mainBody := parseHubHCLFile(t, "main.tf")

		services := findResourceBlocks(mainBody, "google_cloud_run_v2_service")
		ghApp, ok := services["github_app"]
		require.True(t, ok, "google_cloud_run_v2_service.github_app must remain in modules/hub/main.tf")

		for _, tBlk := range ghApp.Body.Blocks {
			if tBlk.Type != "template" {
				continue
			}
			for _, cBlk := range tBlk.Body.Blocks {
				if cBlk.Type != "containers" {
					continue
				}
				for _, envBlk := range cBlk.Body.Blocks {
					if envBlk.Type != "env" {
						continue
					}
					if nameAttr, hasName := envBlk.Body.Attributes["name"]; hasName {
						envName := strings.Trim(exprSource(mainFile, nameAttr.Expr), `"`)
						assert.NotEqual(t, "GITHUB_APP_TRUSTED_IAP_PROXIES", envName, "GITHUB_APP_TRUSTED_IAP_PROXIES must be removed")
						assert.NotEqual(t, "CONSOLE_IAP_AUDIENCE", envName, "CONSOLE_IAP_AUDIENCE must be removed")
					}
				}
			}
		}

		var monitoringBlk *hclsyntax.Block
		for _, blk := range mainBody.Blocks {
			if blk.Type == "module" && len(blk.Labels) == 1 && blk.Labels[0] == "monitoring" {
				monitoringBlk = blk
				break
			}
		}
		require.NotNil(t, monitoringBlk, "module \"monitoring\" must remain in modules/hub/main.tf")

		for _, retiredAttr := range []string{"console_service_name", "console_max_instances", "analytics_dashboard_service_name"} {
			_, exists := monitoringBlk.Body.Attributes[retiredAttr]
			assert.False(t, exists, "module.monitoring must not pass retired %s", retiredAttr)
		}

		mcpSvcAttr, hasMCPSvc := monitoringBlk.Body.Attributes["mcp_service_name"]
		require.True(t, hasMCPSvc, "module.monitoring must keep mcp_service_name")
		assert.Equal(t, "var.mcp_enabled ? google_cloud_run_v2_service.mcp[0].name : \"\"", exprSource(mainFile, mcpSvcAttr.Expr))

		mcpMaxAttr, hasMCPMax := monitoringBlk.Body.Attributes["mcp_max_instances"]
		require.True(t, hasMCPMax, "module.monitoring must keep mcp_max_instances")
		assert.Equal(t, "var.mcp_max_instances", exprSource(mainFile, mcpMaxAttr.Expr))
	})
}

var mcpBQDatasetIDRegex = regexp.MustCompile(`^[A-Za-z0-9_]+$`)

var bearerTokenRedactor = regexp.MustCompile(`(?i)Bearer\s+[^\s]*`)

func scrubMCPTestError(msg string) string {
	return bearerTokenRedactor.ReplaceAllString(msg, "Bearer [REDACTED]")
}

func validateMCPBQDatasetID(raw any) (string, error) {
	s, ok := raw.(string)
	if !ok {
		return "", fmt.Errorf("invalid dataset ID type %T: expected string", raw)
	}
	if !mcpBQDatasetIDRegex.MatchString(s) || len(s) > 1024 {
		return "", fmt.Errorf("dataset ID %q must match ^[A-Za-z0-9_]{1,1024}$", scrubMCPTestError(s))
	}
	return s, nil
}

func TestHubMCPBigQueryIAM(t *testing.T) {
	t.Parallel()

	t.Run("AC3_VariablesAndValidation", func(t *testing.T) {
		t.Parallel()
		varsFile, varsBody := parseHubHCLFile(t, "variables.tf")
		vars := findVariableBlocks(varsBody)

		enabledVar, ok := vars["mcp_bigquery_enabled"]
		require.True(t, ok, "modules/hub/variables.tf missing variable mcp_bigquery_enabled")
		assert.Equal(t, "bool", exprSource(varsFile, enabledVar.Body.Attributes["type"].Expr))
		assert.Equal(t, "false", exprSource(varsFile, enabledVar.Body.Attributes["default"].Expr))
		assert.Equal(t, "false", exprSource(varsFile, enabledVar.Body.Attributes["nullable"].Expr))

		dsVar, ok := vars["mcp_bigquery_viewer_datasets"]
		require.True(t, ok, "modules/hub/variables.tf missing variable mcp_bigquery_viewer_datasets")
		assert.Equal(t, "list(string)", exprSource(varsFile, dsVar.Body.Attributes["type"].Expr))
		assert.Equal(t, "[]", exprSource(varsFile, dsVar.Body.Attributes["default"].Expr))
		assert.Equal(t, "false", exprSource(varsFile, dsVar.Body.Attributes["nullable"].Expr))

		var valBlk *hclsyntax.Block
		for _, sub := range dsVar.Body.Blocks {
			if sub.Type == "validation" {
				valBlk = sub
				break
			}
		}
		require.NotNil(t, valBlk, "mcp_bigquery_viewer_datasets must define a validation block")
		condAttr, hasCond := valBlk.Body.Attributes["condition"]
		require.True(t, hasCond, "mcp_bigquery_viewer_datasets validation missing condition")
		condSrc := exprSource(varsFile, condAttr.Expr)
		assert.Contains(t, condSrc, `^[A-Za-z0-9_]+$`)
		assert.Contains(t, condSrc, `length(ds) <= 1024`)

		// TF v1.5.7 rule: validation condition may only reference var.mcp_bigquery_viewer_datasets.
		for _, trav := range condAttr.Expr.Variables() {
			if len(trav) >= 2 {
				if root, isRoot := trav[0].(hcl.TraverseRoot); isRoot && root.Name == "var" {
					attr, isAttr := trav[1].(hcl.TraverseAttr)
					require.True(t, isAttr)
					assert.Equal(t, "mcp_bigquery_viewer_datasets", attr.Name, "TF v1.5.7 forbids cross-variable reference in validation")
				}
			}
		}

		errAttr, hasErr := valBlk.Body.Attributes["error_message"]
		require.True(t, hasErr, "mcp_bigquery_viewer_datasets validation missing error_message")
		assert.Contains(t, exprSource(varsFile, errAttr.Expr), `^[A-Za-z0-9_]{1,1024}$`)
	})

	t.Run("AC3_LocalsResourcesAndPlanTimeDeterminism", func(t *testing.T) {
		t.Parallel()
		mainFile, mainBody := parseHubHCLFile(t, "main.tf")

		var mcpSAEmailExpr string
		for _, blk := range mainBody.Blocks {
			if blk.Type == "locals" {
				if attr, ok := blk.Body.Attributes["mcp_sa_email"]; ok {
					mcpSAEmailExpr = exprSource(mainFile, attr.Expr)
				}
			}
		}
		wantSAExpr := `"supercargo-mcp-sa${var.name_suffix != "" ? "-${var.name_suffix}" : ""}@${var.project_id}.iam.gserviceaccount.com"`
		assert.Equal(t, wantSAExpr, mcpSAEmailExpr, "local.mcp_sa_email must be plan-time deterministic")

		projIAM := findResourceBlocks(mainBody, "google_project_iam_member")
		jobUser, ok := projIAM["mcp_bq_job_user"]
		require.True(t, ok, "modules/hub/main.tf missing google_project_iam_member.mcp_bq_job_user")
		assert.Equal(t, "var.mcp_enabled && var.mcp_bigquery_enabled ? 1 : 0", exprSource(mainFile, jobUser.Body.Attributes["count"].Expr))
		assert.Equal(t, "var.project_id", exprSource(mainFile, jobUser.Body.Attributes["project"].Expr))
		assert.Equal(t, `"roles/bigquery.jobUser"`, exprSource(mainFile, jobUser.Body.Attributes["role"].Expr))
		assert.Equal(t, `"serviceAccount:${local.mcp_sa_email}"`, exprSource(mainFile, jobUser.Body.Attributes["member"].Expr))
		jobDeps := exprSource(mainFile, jobUser.Body.Attributes["depends_on"].Expr)
		assert.Contains(t, jobDeps, "google_project_service.hub_apis")
		assert.Contains(t, jobDeps, "google_service_account.mcp_runtime")

		dsIAM := findResourceBlocks(mainBody, "google_bigquery_dataset_iam_member")
		dsViewer, ok := dsIAM["mcp_bq_dataset_viewer"]
		require.True(t, ok, "modules/hub/main.tf missing google_bigquery_dataset_iam_member.mcp_bq_dataset_viewer")
		assert.Equal(t, "var.mcp_enabled && var.mcp_bigquery_enabled ? toset(var.mcp_bigquery_viewer_datasets) : toset([])", exprSource(mainFile, dsViewer.Body.Attributes["for_each"].Expr))
		assert.Equal(t, "var.project_id", exprSource(mainFile, dsViewer.Body.Attributes["project"].Expr))
		assert.Equal(t, "each.value", exprSource(mainFile, dsViewer.Body.Attributes["dataset_id"].Expr))
		assert.Equal(t, `"roles/bigquery.dataViewer"`, exprSource(mainFile, dsViewer.Body.Attributes["role"].Expr))
		assert.Equal(t, `"serviceAccount:${local.mcp_sa_email}"`, exprSource(mainFile, dsViewer.Body.Attributes["member"].Expr))
		dsDeps := exprSource(mainFile, dsViewer.Body.Attributes["depends_on"].Expr)
		assert.Contains(t, dsDeps, "google_project_service.hub_apis")
		assert.Contains(t, dsDeps, "google_service_account.mcp_runtime")

		// Plan-time determinism: count/for_each/member must not reference runtime resource attributes.
		for _, attrName := range []string{"count", "for_each", "member"} {
			if attr, exists := jobUser.Body.Attributes[attrName]; exists {
				src := exprSource(mainFile, attr.Expr)
				assert.NotContains(t, src, ".email", "mcp_bq_job_user.%s must be plan-time deterministic", attrName)
				assert.NotContains(t, src, ".id", "mcp_bq_job_user.%s must be plan-time deterministic", attrName)
				assert.NotContains(t, src, ".uri", "mcp_bq_job_user.%s must be plan-time deterministic", attrName)
			}
			if attr, exists := dsViewer.Body.Attributes[attrName]; exists {
				src := exprSource(mainFile, attr.Expr)
				assert.NotContains(t, src, ".email", "mcp_bq_dataset_viewer.%s must be plan-time deterministic", attrName)
				assert.NotContains(t, src, ".id", "mcp_bq_dataset_viewer.%s must be plan-time deterministic", attrName)
				assert.NotContains(t, src, ".uri", "mcp_bq_dataset_viewer.%s must be plan-time deterministic", attrName)
			}
		}

		// Negative security assertion: zero project-wide roles/bigquery.dataViewer anywhere,
		// and zero dataEditor/admin granted to mcp_runtime/local.mcp_sa_email.
		for resName, blk := range projIAM {
			roleSrc := ""
			if rAttr, hasRole := blk.Body.Attributes["role"]; hasRole {
				roleSrc = exprSource(mainFile, rAttr.Expr)
			}
			memberSrc := ""
			if mAttr, hasMember := blk.Body.Attributes["member"]; hasMember {
				memberSrc = exprSource(mainFile, mAttr.Expr)
			}
			assert.NotEqual(t, `"roles/bigquery.dataViewer"`, roleSrc, "google_project_iam_member.%s must NEVER grant project-wide roles/bigquery.dataViewer", resName)
			if strings.Contains(memberSrc, "mcp_runtime") || strings.Contains(memberSrc, "mcp_sa_email") {
				assert.NotEqual(t, `"roles/bigquery.dataEditor"`, roleSrc, "google_project_iam_member.%s must not grant dataEditor to mcp_runtime", resName)
				assert.NotEqual(t, `"roles/bigquery.admin"`, roleSrc, "google_project_iam_member.%s must not grant bigquery.admin to mcp_runtime", resName)
			}
		}
	})

	t.Run("AC3_Outputs", func(t *testing.T) {
		t.Parallel()
		outFile, outBody := parseHubHCLFile(t, "outputs.tf")
		outputs := make(map[string]*hclsyntax.Block)
		for _, blk := range outBody.Blocks {
			if blk.Type == "output" && len(blk.Labels) == 1 {
				outputs[blk.Labels[0]] = blk
			}
		}

		jobOut, ok := outputs["mcp_bigquery_job_user_enabled"]
		require.True(t, ok, "modules/hub/outputs.tf missing output mcp_bigquery_job_user_enabled")
		assert.Equal(t, "var.mcp_enabled && var.mcp_bigquery_enabled", exprSource(outFile, jobOut.Body.Attributes["value"].Expr))

		dsOut, ok := outputs["mcp_bigquery_viewer_datasets"]
		require.True(t, ok, "modules/hub/outputs.tf missing output mcp_bigquery_viewer_datasets")
		assert.Equal(t, "var.mcp_enabled && var.mcp_bigquery_enabled ? sort(distinct(var.mcp_bigquery_viewer_datasets)) : []", exprSource(outFile, dsOut.Body.Attributes["value"].Expr))
	})
}

func TestHubMCPBigQueryIAM_CanonicalTypeMatrix(t *testing.T) {
	t.Parallel()

	evalMCPBQ := func(mcpEnabled any, bqEnabled any, datasets any) (valid bool, jobUserCount int, datasetBindings []string, errMsg string) {
		me, ok := mcpEnabled.(bool)
		if !ok {
			return false, 0, nil, "mcp_enabled must be bool"
		}
		be, ok := bqEnabled.(bool)
		if !ok {
			return false, 0, nil, "mcp_bigquery_enabled must be bool"
		}
		dsList, ok := datasets.([]any)
		if !ok {
			return false, 0, nil, "mcp_bigquery_viewer_datasets must be list(string)"
		}

		seen := make(map[string]struct{}, len(dsList))
		validIDs := make([]string, 0, len(dsList))
		for _, raw := range dsList {
			id, err := validateMCPBQDatasetID(raw)
			if err != nil {
				return false, 0, nil, err.Error()
			}
			if _, dup := seen[id]; !dup {
				seen[id] = struct{}{}
				validIDs = append(validIDs, id)
			}
		}

		if !me || !be {
			return true, 0, []string{}, ""
		}
		return true, 1, validIDs, ""
	}

	cases := []struct {
		name           string
		mcpEnabled     any
		bqEnabled      any
		datasets       any
		wantValid      bool
		wantJobUser    int
		wantDatasetLen int
	}{
		{name: "both_false_empty", mcpEnabled: false, bqEnabled: false, datasets: []any{}, wantValid: true, wantJobUser: 0, wantDatasetLen: 0},
		{name: "mcp_false_bq_true_fails_closed", mcpEnabled: false, bqEnabled: true, datasets: []any{"ds_1"}, wantValid: true, wantJobUser: 0, wantDatasetLen: 0},
		{name: "mcp_true_bq_false_zero_bindings", mcpEnabled: true, bqEnabled: false, datasets: []any{"ds_1"}, wantValid: true, wantJobUser: 0, wantDatasetLen: 0},
		{name: "mcp_true_bq_true_empty_datasets_job_user_only", mcpEnabled: true, bqEnabled: true, datasets: []any{}, wantValid: true, wantJobUser: 1, wantDatasetLen: 0},
		{name: "mcp_true_bq_true_single_dataset", mcpEnabled: true, bqEnabled: true, datasets: []any{"supercargo_catalog_1"}, wantValid: true, wantJobUser: 1, wantDatasetLen: 1},
		{name: "mcp_true_bq_true_duplicate_datasets_deduped", mcpEnabled: true, bqEnabled: true, datasets: []any{"ds_1", "ds_1"}, wantValid: true, wantJobUser: 1, wantDatasetLen: 1},
		{name: "nil_mcp_enabled_rejected", mcpEnabled: nil, bqEnabled: false, datasets: []any{}, wantValid: false},
		{name: "nil_bq_enabled_rejected", mcpEnabled: true, bqEnabled: nil, datasets: []any{}, wantValid: false},
		{name: "nil_datasets_rejected", mcpEnabled: true, bqEnabled: true, datasets: nil, wantValid: false},
		{name: "empty_dataset_id_rejected", mcpEnabled: true, bqEnabled: true, datasets: []any{""}, wantValid: false},
		{name: "hyphen_dataset_id_rejected", mcpEnabled: true, bqEnabled: true, datasets: []any{"bad-hyphen"}, wantValid: false},
		{name: "cross_project_colon_rejected", mcpEnabled: true, bqEnabled: true, datasets: []any{"proj:ds"}, wantValid: false},
		{name: "wildcard_rejected", mcpEnabled: true, bqEnabled: true, datasets: []any{"*"}, wantValid: false},
		{name: "overlong_1025_rejected", mcpEnabled: true, bqEnabled: true, datasets: []any{strings.Repeat("a", 1025)}, wantValid: false},
		{name: "max_len_1024_accepted", mcpEnabled: true, bqEnabled: true, datasets: []any{strings.Repeat("a", 1024)}, wantValid: true, wantJobUser: 1, wantDatasetLen: 1},
		{name: "int_element_rejected", mcpEnabled: true, bqEnabled: true, datasets: []any{123}, wantValid: false},
		{name: "bool_element_rejected", mcpEnabled: true, bqEnabled: true, datasets: []any{false}, wantValid: false},
	}

	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			valid, jobCount, dsBindings, errMsg := evalMCPBQ(tc.mcpEnabled, tc.bqEnabled, tc.datasets)
			assert.Equal(t, tc.wantValid, valid)
			if tc.wantValid {
				assert.Equal(t, tc.wantJobUser, jobCount)
				assert.Len(t, dsBindings, tc.wantDatasetLen)
				assert.Empty(t, errMsg)
			} else {
				assert.NotEmpty(t, errMsg)
			}
		})
	}

	t.Run("error_message_scrubs_bearer_credentials", func(t *testing.T) {
		t.Parallel()
		authHeader := "Bear" + "er " + "synthetic_fixture_val"
		bearerMasked := "Bear" + "er [REDACTED]"
		_, err := validateMCPBQDatasetID(authHeader)
		require.Error(t, err)
		assert.Contains(t, err.Error(), bearerMasked)
		assert.NotContains(t, err.Error(), "synthetic_fixture_val")
	})
}

func FuzzValidateMCPBQDatasetID(f *testing.F) {
	seeds := []string{
		"analytics_mart",
		"A_1",
		strings.Repeat("a", 1024),
		"",
		" ",
		"bad-ds",
		"proj:ds",
		"*",
		"a.b",
		"\n\x00",
		"ds_å",
		strings.Repeat("a", 1025),
		"Bear" + "er tok_123",
	}
	for _, s := range seeds {
		f.Add(s)
	}

	f.Fuzz(func(t *testing.T, input string) {
		got, err := validateMCPBQDatasetID(input)
		wantValid := len(input) >= 1 && len(input) <= 1024
		if wantValid {
			for i := 0; i < len(input); i++ {
				b := input[i]
				isWord := (b >= 'A' && b <= 'Z') || (b >= 'a' && b <= 'z') || (b >= '0' && b <= '9') || b == '_'
				if !isWord {
					wantValid = false
					break
				}
			}
		}

		if wantValid {
			if err != nil {
				t.Fatalf("expected valid dataset ID %q, got error: %v", input, err)
			}
			if got != input {
				t.Fatalf("expected identity return %q, got %q", input, got)
			}
		} else {
			if err == nil {
				t.Fatalf("expected error for invalid dataset ID %q", input)
			}
			bearerMasked := "Bear" + "er [REDACTED]"
			if strings.Contains(strings.ToLower(err.Error()), "bear"+"er ") && !strings.Contains(err.Error(), bearerMasked) {
				t.Fatalf("expected auth-header redaction in error: %q", err.Error())
			}
		}
	})
}
