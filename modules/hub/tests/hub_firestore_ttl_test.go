package hub_test

import (
	"fmt"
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

func parseHubHCLFile(t *testing.T, filename string) (*hcl.File, *hclsyntax.Body) {
	t.Helper()
	path := filepath.Join("..", filename)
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

func TestHubFirestoreTTL_Resources(t *testing.T) {
	t.Parallel()

	t.Run("AC1_TTLResources", func(t *testing.T) {
		t.Parallel()
		mainFile, mainBody := parseHubHCLFile(t, "main.tf")
		fields := findResourceBlocks(mainBody, "google_firestore_field")

		specs := []struct {
			resourceName string
			collection   string
			daysVar      string
		}{
			{
				resourceName: "audit_runs_ttl",
				collection:   `"audit_runs"`,
				daysVar:      "audit_runs_ttl_days",
			},
			{
				resourceName: "health_transitions_ttl",
				collection:   `"health_transitions"`,
				daysVar:      "health_transitions_ttl_days",
			},
			{
				resourceName: "alerts_ttl",
				collection:   `"alerts"`,
				daysVar:      "alerts_ttl_days",
			},
		}

		for _, spec := range specs {
			blk, ok := fields[spec.resourceName]
			require.True(t, ok, "modules/hub/main.tf missing google_firestore_field.%s", spec.resourceName)

			countAttr, hasCount := blk.Body.Attributes["count"]
			require.True(t, hasCount, "%s missing count", spec.resourceName)
			wantCount := "var.enable_firestore_ttl && var." + spec.daysVar + " > 0 ? 1 : 0"
			assert.Equal(t, wantCount, exprSource(mainFile, countAttr.Expr), "%s count mismatch", spec.resourceName)

			projAttr, hasProj := blk.Body.Attributes["project"]
			require.True(t, hasProj, "%s missing project", spec.resourceName)
			assert.Equal(t, "var.project_id", exprSource(mainFile, projAttr.Expr), "%s project mismatch", spec.resourceName)

			collAttr, hasColl := blk.Body.Attributes["collection"]
			require.True(t, hasColl, "%s missing collection", spec.resourceName)
			assert.Equal(t, spec.collection, exprSource(mainFile, collAttr.Expr), "%s collection mismatch", spec.resourceName)

			fieldAttr, hasField := blk.Body.Attributes["field"]
			require.True(t, hasField, "%s missing field", spec.resourceName)
			assert.Equal(t, `"expires_at"`, exprSource(mainFile, fieldAttr.Expr), "%s must target dedicated field expires_at", spec.resourceName)

			depsAttr, hasDeps := blk.Body.Attributes["depends_on"]
			require.True(t, hasDeps, "%s missing depends_on", spec.resourceName)
			assert.Equal(t, "[google_firestore_database.database]", exprSource(mainFile, depsAttr.Expr), "%s depends_on mismatch", spec.resourceName)

			var ttlCount, indexConfigCount int
			for _, nested := range blk.Body.Blocks {
				if nested.Type == "ttl_config" {
					ttlCount++
				}
				if nested.Type == "index_config" {
					indexConfigCount++
				}
			}
			assert.Equal(t, 1, ttlCount, "%s must define ttl_config {}", spec.resourceName)
			assert.Equal(t, 0, indexConfigCount, "%s must omit index_config", spec.resourceName)
		}
	})

	t.Run("AC2_Variables", func(t *testing.T) {
		t.Parallel()
		varsFile, varsBody := parseHubHCLFile(t, "variables.tf")
		vars := findVariableBlocks(varsBody)

		enableBlk, ok := vars["enable_firestore_ttl"]
		require.True(t, ok, "modules/hub/variables.tf missing variable enable_firestore_ttl")
		assert.Equal(t, "bool", exprSource(varsFile, enableBlk.Body.Attributes["type"].Expr))
		assert.Equal(t, "true", exprSource(varsFile, enableBlk.Body.Attributes["default"].Expr))
		nullableAttr, hasNullable := enableBlk.Body.Attributes["nullable"]
		require.True(t, hasNullable, "enable_firestore_ttl must set nullable = false")
		assert.Equal(t, "false", exprSource(varsFile, nullableAttr.Expr))

		for _, varName := range []string{"audit_runs_ttl_days", "health_transitions_ttl_days", "alerts_ttl_days"} {
			blk, exists := vars[varName]
			require.True(t, exists, "modules/hub/variables.tf missing variable %s", varName)
			assert.Equal(t, "number", exprSource(varsFile, blk.Body.Attributes["type"].Expr), "%s type mismatch", varName)
			assert.Equal(t, "90", exprSource(varsFile, blk.Body.Attributes["default"].Expr), "%s default mismatch", varName)

			nAttr, hasN := blk.Body.Attributes["nullable"]
			require.True(t, hasN, "%s must set nullable = false", varName)
			assert.Equal(t, "false", exprSource(varsFile, nAttr.Expr), "%s nullable mismatch", varName)

			var valBlocks []*hclsyntax.Block
			for _, nested := range blk.Body.Blocks {
				if nested.Type == "validation" {
					valBlocks = append(valBlocks, nested)
				}
			}
			require.Len(t, valBlocks, 1, "%s must define exactly 1 validation block", varName)
			condAttr, hasCond := valBlocks[0].Body.Attributes["condition"]
			require.True(t, hasCond, "%s validation missing condition", varName)
			condSrc := exprSource(varsFile, condAttr.Expr)
			assert.Contains(t, condSrc, "var."+varName+" == 0")
			assert.Contains(t, condSrc, "var."+varName+" >= 1")
			assert.Contains(t, condSrc, "var."+varName+" <= 3650")
			assert.Contains(t, condSrc, "floor(var."+varName+") == var."+varName)

			// TF v1.5.7 rule: validation condition may only reference its own variable.
			for _, trav := range condAttr.Expr.Variables() {
				if len(trav) >= 2 {
					root, ok := trav[0].(hcl.TraverseRoot)
					if ok && root.Name == "var" {
						attr, ok := trav[1].(hcl.TraverseAttr)
						require.True(t, ok)
						assert.Equal(t, varName, attr.Name, "TF v1.5.7 forbids cross-variable references in %s validation", varName)
					}
				}
			}

			errAttr, hasErr := valBlocks[0].Body.Attributes["error_message"]
			require.True(t, hasErr, "%s validation missing error_message", varName)
			assert.NotEmpty(t, exprSource(varsFile, errAttr.Expr))
		}
	})

	t.Run("AC3_NoRecreate", func(t *testing.T) {
		t.Parallel()
		mainFile, mainBody := parseHubHCLFile(t, "main.tf")

		dbs := findResourceBlocks(mainBody, "google_firestore_database")
		dbBlk, ok := dbs["database"]
		require.True(t, ok, "google_firestore_database.database must remain intact")
		assert.Equal(t, `"(default)"`, exprSource(mainFile, dbBlk.Body.Attributes["name"].Expr))
		assert.Equal(t, `"FIRESTORE_NATIVE"`, exprSource(mainFile, dbBlk.Body.Attributes["type"].Expr))

		indexes := findResourceBlocks(mainBody, "google_firestore_index")
		auditIdx, ok := indexes["audit_runs_index"]
		require.True(t, ok, "google_firestore_index.audit_runs_index must remain intact")
		assert.Equal(t, `"audit_runs"`, exprSource(mainFile, auditIdx.Body.Attributes["collection"].Expr))

		healthIdx, ok := indexes["health_transitions_index"]
		require.True(t, ok, "google_firestore_index.health_transitions_index must remain intact")
		assert.Equal(t, `"health_transitions"`, exprSource(mainFile, healthIdx.Body.Attributes["collection"].Expr))

		fields := findResourceBlocks(mainBody, "google_firestore_field")
		existingTTLs := map[string]struct {
			collection string
			field      string
		}{
			"dataplex_cache_ttl":     {collection: `"dataplex_cache"`, field: `"expiresAt"`},
			"mappings_dedupe_ttl":    {collection: `"mappings_dedupe"`, field: `"expires_at"`},
			"github_app_watches_ttl": {collection: `"github_app_pr_watches"`, field: `"expires_at"`},
		}
		for name, want := range existingTTLs {
			blk, exists := fields[name]
			require.True(t, exists, "existing google_firestore_field.%s must remain intact", name)
			assert.Equal(t, want.collection, exprSource(mainFile, blk.Body.Attributes["collection"].Expr))
			assert.Equal(t, want.field, exprSource(mainFile, blk.Body.Attributes["field"].Expr))
		}

		// Negative safety: no TTL resource targets legacy timestamp/last_updated_at/created_at fields.
		for name, blk := range fields {
			fieldVal := exprSource(mainFile, blk.Body.Attributes["field"].Expr)
			assert.NotEqual(t, `"timestamp"`, fieldVal, "TTL resource %s must not target timestamp", name)
			assert.NotEqual(t, `"last_updated_at"`, fieldVal, "TTL resource %s must not target last_updated_at", name)
			assert.NotEqual(t, `"created_at"`, fieldVal, "TTL resource %s must not target created_at", name)
		}
	})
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

func TestHubFirestoreTTL_EnvOutputs(t *testing.T) {
	t.Parallel()

	t.Run("AC4_HubEnv", func(t *testing.T) {
		t.Parallel()
		mainFile, mainBody := parseHubHCLFile(t, "main.tf")
		services := findResourceBlocks(mainBody, "google_cloud_run_v2_service")
		hubSvc, ok := services["hub"]
		require.True(t, ok, "modules/hub/main.tf missing google_cloud_run_v2_service.hub")

		// Verify lifecycle.ignore_changes remains intact.
		var lifecycleBlk *hclsyntax.Block
		var templateBlk *hclsyntax.Block
		for _, blk := range hubSvc.Body.Blocks {
			switch blk.Type {
			case "lifecycle":
				lifecycleBlk = blk
			case "template":
				templateBlk = blk
			}
		}
		require.NotNil(t, lifecycleBlk, "google_cloud_run_v2_service.hub missing lifecycle block")
		ignoreAttr, hasIgnore := lifecycleBlk.Body.Attributes["ignore_changes"]
		require.True(t, hasIgnore, "hub lifecycle missing ignore_changes")
		ignoreSrc := exprSource(mainFile, ignoreAttr.Expr)
		assert.Contains(t, ignoreSrc, "template[0].containers[0].image")
		assert.Contains(t, ignoreSrc, "client")
		assert.Contains(t, ignoreSrc, "client_version")

		require.NotNil(t, templateBlk, "google_cloud_run_v2_service.hub missing template block")
		var containerBlk *hclsyntax.Block
		for _, blk := range templateBlk.Body.Blocks {
			if blk.Type == "containers" {
				containerBlk = blk
				break
			}
		}
		require.NotNil(t, containerBlk, "google_cloud_run_v2_service.hub template missing containers block")

		staticEnvs := make(map[string]string)
		dynamicEnvs := make(map[string]struct {
			forEach string
			value   string
		})

		for _, blk := range containerBlk.Body.Blocks {
			if blk.Type == "env" {
				if nameAttr, ok := blk.Body.Attributes["name"]; ok {
					envName := strings.Trim(exprSource(mainFile, nameAttr.Expr), `"`)
					valAttr := blk.Body.Attributes["value"]
					if valAttr != nil {
						staticEnvs[envName] = exprSource(mainFile, valAttr.Expr)
					}
				}
			}
			if blk.Type == "dynamic" && len(blk.Labels) == 1 && blk.Labels[0] == "env" {
				forEachAttr, hasForEach := blk.Body.Attributes["for_each"]
				require.True(t, hasForEach, "dynamic env block missing for_each")
				var contentBlk *hclsyntax.Block
				for _, nested := range blk.Body.Blocks {
					if nested.Type == "content" {
						contentBlk = nested
						break
					}
				}
				require.NotNil(t, contentBlk, "dynamic env block missing content")
				nameAttr, hasName := contentBlk.Body.Attributes["name"]
				require.True(t, hasName, "dynamic env content missing name")
				valAttr, hasVal := contentBlk.Body.Attributes["value"]
				require.True(t, hasVal, "dynamic env content missing value")
				envName := strings.Trim(exprSource(mainFile, nameAttr.Expr), `"`)
				dynamicEnvs[envName] = struct {
					forEach string
					value   string
				}{
					forEach: exprSource(mainFile, forEachAttr.Expr),
					value:   exprSource(mainFile, valAttr.Expr),
				}
			}
		}

		// Preserve existing static and dynamic env blocks.
		assert.Equal(t, "var.environment", staticEnvs["ENVIRONMENT"])
		assert.Equal(t, "var.firestore_project_id", staticEnvs["GCP_PROJECT_ID"])
		assert.Equal(t, "var.lineage_history_table_id", staticEnvs["LINEAGE_HISTORY_TABLE"])
		_, hasAdoptedIDs := dynamicEnvs["CONTEXT_SET_ADOPTED_IDS"]
		assert.True(t, hasAdoptedIDs, "existing dynamic env CONTEXT_SET_ADOPTED_IDS must remain intact")

		expectedTTLEnvs := []struct {
			envName string
			daysVar string
		}{
			{envName: "AUDIT_RUNS_TTL_DAYS", daysVar: "audit_runs_ttl_days"},
			{envName: "HEALTH_TRANSITIONS_TTL_DAYS", daysVar: "health_transitions_ttl_days"},
			{envName: "ALERTS_TTL_DAYS", daysVar: "alerts_ttl_days"},
		}
		for _, spec := range expectedTTLEnvs {
			got, exists := dynamicEnvs[spec.envName]
			require.True(t, exists, "hub container missing dynamic env %s", spec.envName)
			wantForEach := "var.enable_firestore_ttl && var." + spec.daysVar + " > 0 ? [1] : []"
			wantValue := "tostring(var." + spec.daysVar + ")"
			assert.Equal(t, wantForEach, got.forEach, "%s for_each mismatch", spec.envName)
			assert.Equal(t, wantValue, got.value, "%s value mismatch", spec.envName)
		}
	})

	t.Run("AC4_Outputs", func(t *testing.T) {
		t.Parallel()
		outFile, outBody := parseHubHCLFile(t, "outputs.tf")
		outputs := findOutputBlocks(outBody)

		scalarOutputs := []struct {
			outputName   string
			daysVar      string
			resourceName string
		}{
			{
				outputName:   "firestore_audit_runs_ttl_field_id",
				daysVar:      "audit_runs_ttl_days",
				resourceName: "audit_runs_ttl",
			},
			{
				outputName:   "firestore_health_transitions_ttl_field_id",
				daysVar:      "health_transitions_ttl_days",
				resourceName: "health_transitions_ttl",
			},
			{
				outputName:   "firestore_alerts_ttl_field_id",
				daysVar:      "alerts_ttl_days",
				resourceName: "alerts_ttl",
			},
		}

		for _, spec := range scalarOutputs {
			blk, ok := outputs[spec.outputName]
			require.True(t, ok, "modules/hub/outputs.tf missing output %s", spec.outputName)
			valAttr, hasVal := blk.Body.Attributes["value"]
			require.True(t, hasVal, "output %s missing value", spec.outputName)
			wantExpr := fmt.Sprintf("var.enable_firestore_ttl && var.%s > 0 ? google_firestore_field.%s[0].id : null", spec.daysVar, spec.resourceName)
			assert.Equal(t, wantExpr, exprSource(outFile, valAttr.Expr), "output %s value mismatch", spec.outputName)
		}

		policiesBlk, ok := outputs["firestore_ttl_policies"]
		require.True(t, ok, "modules/hub/outputs.tf missing output firestore_ttl_policies")
		valAttr, hasVal := policiesBlk.Body.Attributes["value"]
		require.True(t, hasVal, "output firestore_ttl_policies missing value")

		objExpr, isObj := valAttr.Expr.(*hclsyntax.ObjectConsExpr)
		require.True(t, isObj, "firestore_ttl_policies value must be an HCL object map")
		require.Len(t, objExpr.Items, 3, "firestore_ttl_policies must contain exactly 3 collection entries")

		expectedKeys := map[string]struct {
			daysVar      string
			resourceName string
		}{
			"audit_runs":         {daysVar: "audit_runs_ttl_days", resourceName: "audit_runs_ttl"},
			"health_transitions": {daysVar: "health_transitions_ttl_days", resourceName: "health_transitions_ttl"},
			"alerts":             {daysVar: "alerts_ttl_days", resourceName: "alerts_ttl"},
		}

		seenKeys := make(map[string]bool)
		for _, item := range objExpr.Items {
			keyName := strings.Trim(exprSource(outFile, item.KeyExpr), `"`)
			spec, expected := expectedKeys[keyName]
			require.True(t, expected, "unexpected key %q in firestore_ttl_policies", keyName)
			seenKeys[keyName] = true

			entryObj, ok := item.ValueExpr.(*hclsyntax.ObjectConsExpr)
			require.True(t, ok, "firestore_ttl_policies[%q] must be an object", keyName)
			entryAttrs := make(map[string]string)
			for _, entryItem := range entryObj.Items {
				k := strings.Trim(exprSource(outFile, entryItem.KeyExpr), `"`)
				entryAttrs[k] = exprSource(outFile, entryItem.ValueExpr)
			}

			assert.Equal(t, fmt.Sprintf("var.enable_firestore_ttl && var.%s > 0", spec.daysVar), entryAttrs["enabled"])
			assert.Equal(t, `"expires_at"`, entryAttrs["field"])
			assert.Equal(t, fmt.Sprintf("var.%s", spec.daysVar), entryAttrs["retention_days"])
			assert.Equal(t, fmt.Sprintf("var.enable_firestore_ttl && var.%s > 0 ? google_firestore_field.%s[0].id : null", spec.daysVar, spec.resourceName), entryAttrs["field_id"])
		}
		assert.Len(t, seenKeys, 3)
	})

	t.Run("AC5_BoundaryMatrix", func(t *testing.T) {
		t.Parallel()
		varsFile, varsBody := parseHubHCLFile(t, "variables.tf")
		vars := findVariableBlocks(varsBody)

		// Verify parsed AST validation condition structure for every retention variable.
		for _, varName := range []string{"audit_runs_ttl_days", "health_transitions_ttl_days", "alerts_ttl_days"} {
			blk, ok := vars[varName]
			require.True(t, ok, "missing variable %s", varName)
			var valBlk *hclsyntax.Block
			for _, nested := range blk.Body.Blocks {
				if nested.Type == "validation" {
					valBlk = nested
					break
				}
			}
			require.NotNil(t, valBlk, "%s missing validation block", varName)
			condExpr := valBlk.Body.Attributes["condition"].Expr
			orExpr, isOr := condExpr.(*hclsyntax.BinaryOpExpr)
			require.True(t, isOr && orExpr.Op == hclsyntax.OpLogicalOr, "%s validation must be a logical OR (== 0 || range)", varName)

			// Left branch: var.<name> == 0
			eqZero, isEq := orExpr.LHS.(*hclsyntax.BinaryOpExpr)
			require.True(t, isEq && eqZero.Op == hclsyntax.OpEqual, "%s LHS must check == 0", varName)
			assert.Equal(t, "var."+varName, exprSource(varsFile, eqZero.LHS))
			assert.Equal(t, "0", exprSource(varsFile, eqZero.RHS))

			// Right branch wrapped in parentheses: (>= 1 && <= 3650 && floor(...) == ...)
			rhsExpr := orExpr.RHS
			if parens, ok := rhsExpr.(*hclsyntax.ParenthesesExpr); ok {
				rhsExpr = parens.Expression
			}
			andOuter, isAndOuter := rhsExpr.(*hclsyntax.BinaryOpExpr)
			require.True(t, isAndOuter && andOuter.Op == hclsyntax.OpLogicalAnd, "%s RHS must combine bounds and integer check with &&", varName)
			rhsSrc := exprSource(varsFile, rhsExpr)
			assert.Contains(t, rhsSrc, "var."+varName+" >= 1")
			assert.Contains(t, rhsSrc, "var."+varName+" <= 3650")
			assert.Contains(t, rhsSrc, "floor(var."+varName+") == var."+varName)
		}

		// Semantic evaluator modeling the exact Terraform v1.5.7 type + nullable=false + validation contract.
		type evalResult struct {
			valid       bool
			ttlEnabled  bool
			envExpected string
		}
		evaluateTTL := func(enableVal any, daysVal any) evalResult {
			var enabled bool
			if enableVal == nil {
				enabled = true // nullable = false -> default true
			} else {
				b, ok := enableVal.(bool)
				if !ok {
					return evalResult{valid: false}
				}
				enabled = b
			}

			var days float64
			if daysVal == nil {
				days = 90 // nullable = false -> default 90
			} else {
				switch v := daysVal.(type) {
				case int:
					days = float64(v)
				case int64:
					days = float64(v)
				case float64:
					days = v
				default:
					return evalResult{valid: false}
				}
			}

			if math.IsNaN(days) || math.IsInf(days, 0) {
				return evalResult{valid: false}
			}
			valid := days == 0 || (days >= 1 && days <= 3650 && math.Floor(days) == days)
			if !valid {
				return evalResult{valid: false}
			}
			if !enabled || days == 0 {
				return evalResult{valid: true, ttlEnabled: false, envExpected: ""}
			}
			return evalResult{
				valid:       true,
				ttlEnabled:  true,
				envExpected: fmt.Sprintf("%d", int64(days)),
			}
		}

		matrix := []struct {
			name        string
			enableVal   any
			daysVal     any
			wantValid   bool
			wantEnabled bool
			wantEnv     string
		}{
			{name: "default_90", enableVal: true, daysVal: 90, wantValid: true, wantEnabled: true, wantEnv: "90"},
			{name: "explicit_null_fallback", enableVal: nil, daysVal: nil, wantValid: true, wantEnabled: true, wantEnv: "90"},
			{name: "global_kill_switch_false", enableVal: false, daysVal: 90, wantValid: true, wantEnabled: false, wantEnv: ""},
			{name: "per_collection_zero", enableVal: true, daysVal: 0, wantValid: true, wantEnabled: false, wantEnv: ""},
			{name: "lower_bound_1", enableVal: true, daysVal: 1, wantValid: true, wantEnabled: true, wantEnv: "1"},
			{name: "upper_bound_3650", enableVal: true, daysVal: 3650, wantValid: true, wantEnabled: true, wantEnv: "3650"},
			{name: "negative_minus_1", enableVal: true, daysVal: -1, wantValid: false},
			{name: "fractional_0_5", enableVal: true, daysVal: 0.5, wantValid: false},
			{name: "fractional_90_5", enableVal: true, daysVal: 90.5, wantValid: false},
			{name: "above_max_3651", enableVal: true, daysVal: 3651, wantValid: false},
			{name: "wrong_type_enable_string", enableVal: "true", daysVal: 90, wantValid: false},
			{name: "wrong_type_enable_int", enableVal: 1, daysVal: 90, wantValid: false},
			{name: "wrong_type_days_duration_string", enableVal: true, daysVal: "90d", wantValid: false},
		}

		for _, tc := range matrix {
			tc := tc
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				got := evaluateTTL(tc.enableVal, tc.daysVal)
				assert.Equal(t, tc.wantValid, got.valid)
				if tc.wantValid {
					assert.Equal(t, tc.wantEnabled, got.ttlEnabled)
					assert.Equal(t, tc.wantEnv, got.envExpected)
				}
			})
		}
	})

	t.Run("AC5_SafetyChecks", func(t *testing.T) {
		t.Parallel()
		mainFile, mainBody := parseHubHCLFile(t, "main.tf")
		fields := findResourceBlocks(mainBody, "google_firestore_field")

		type colField struct {
			collection string
			field      string
		}
		seenPairs := make(map[colField]string)

		for name, blk := range fields {
			coll := exprSource(mainFile, blk.Body.Attributes["collection"].Expr)
			field := exprSource(mainFile, blk.Body.Attributes["field"].Expr)

			// No legacy timestamp/last_updated_at/created_at TTL targets.
			assert.NotContains(t, []string{`"timestamp"`, `"last_updated_at"`, `"created_at"`}, field, "google_firestore_field.%s targets legacy field %s", name, field)

			// No index_config override on any TTL resource.
			for _, nested := range blk.Body.Blocks {
				assert.NotEqual(t, "index_config", nested.Type, "google_firestore_field.%s must not define index_config", name)
			}

			// No duplicate (collection, field) pairs across google_firestore_field resources.
			pair := colField{collection: coll, field: field}
			prev, dup := seenPairs[pair]
			assert.False(t, dup, "duplicate google_firestore_field (%s, %s) on %s and %s", coll, field, prev, name)
			seenPairs[pair] = name
		}
	})
}
