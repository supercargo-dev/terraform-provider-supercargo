package provider_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hashicorp/hcl/v2/hclparse"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestModules_HubContextSetIAMParity_AST(t *testing.T) {
	t.Parallel()
	hubDir := filepath.Join("..", "..", "modules", "hub")

	t.Run("IAMRolesAndNoCustomRole", func(t *testing.T) {
		t.Parallel()
		parser := hclparse.NewParser()
		mainFile, mainBody := parseHCLFileAST(t, parser, filepath.Join(hubDir, "main.tf"))

		resources := make(map[string]*hclsyntax.Block)
		var customRoles []*hclsyntax.Block
		for _, blk := range mainBody.Blocks {
			if blk.Type == "resource" && len(blk.Labels) == 2 {
				resources[blk.Labels[0]+"."+blk.Labels[1]] = blk
				if blk.Labels[0] == "google_project_iam_custom_role" {
					customRoles = append(customRoles, blk)
				}
			}
		}

		// No custom role should be created because GA predefined roles/dataplex.contentAdmin
		// and roles/dataplex.catalogAdmin already cover all required EntryLink permissions.
		assert.Empty(t, customRoles, "modules/hub/main.tf must not create google_project_iam_custom_role when GA predefined roles cover EntryLinks")

		// Existing Dataplex IAM bindings preserved untouched.
		catAdmin, ok := resources["google_project_iam_member.hub_dataplex_catalog_admin"]
		require.True(t, ok, "existing google_project_iam_member.hub_dataplex_catalog_admin must be preserved")
		assert.Equal(t, `"roles/dataplex.catalogAdmin"`, getExprSource(mainFile, catAdmin.Body.Attributes["role"].Expr))

		dpAdmin, ok := resources["google_project_iam_member.hub_dataplex_data_products_admin"]
		require.True(t, ok, "existing google_project_iam_member.hub_dataplex_data_products_admin must be preserved")
		assert.Equal(t, `"roles/dataplex.dataProductsAdmin"`, getExprSource(mainFile, dpAdmin.Body.Attributes["role"].Expr))

		// New Dataplex Content IAM parity roles.
		contentIAM := []struct {
			resKey   string
			wantRole string
		}{
			{
				resKey:   "google_project_iam_member.hub_dataplex_content_creator",
				wantRole: `"roles/dataplex.contentCreator"`,
			},
			{
				resKey:   "google_project_iam_member.hub_dataplex_content_admin",
				wantRole: `"roles/dataplex.contentAdmin"`,
			},
		}

		for _, tc := range contentIAM {
			blk, exists := resources[tc.resKey]
			require.True(t, exists, "modules/hub/main.tf missing resource %s", tc.resKey)

			projAttr, hasProj := blk.Body.Attributes["project"]
			require.True(t, hasProj, "%s missing project", tc.resKey)
			assert.Equal(t, "var.project_id", getExprSource(mainFile, projAttr.Expr))

			roleAttr, hasRole := blk.Body.Attributes["role"]
			require.True(t, hasRole, "%s missing role", tc.resKey)
			assert.Equal(t, tc.wantRole, getExprSource(mainFile, roleAttr.Expr))

			memberAttr, hasMember := blk.Body.Attributes["member"]
			require.True(t, hasMember, "%s missing member", tc.resKey)
			assert.Equal(t, `"serviceAccount:${google_service_account.hub_runtime.email}"`, getExprSource(mainFile, memberAttr.Expr))

			depAttr, hasDep := blk.Body.Attributes["depends_on"]
			require.True(t, hasDep, "%s missing depends_on", tc.resKey)
			assert.Contains(t, getExprSource(mainFile, depAttr.Expr), "google_project_service.hub_apis")
		}

		// Hub Cloud Run service must depend on both new IAM bindings.
		hubSvc, ok := resources["google_cloud_run_v2_service.hub"]
		require.True(t, ok, "modules/hub/main.tf missing google_cloud_run_v2_service.hub")
		depAttr, hasDep := hubSvc.Body.Attributes["depends_on"]
		require.True(t, hasDep, "google_cloud_run_v2_service.hub missing depends_on")
		depSrc := getExprSource(mainFile, depAttr.Expr)
		assert.Contains(t, depSrc, "time_sleep.wait_for_apis")
		assert.Contains(t, depSrc, "google_project_iam_member.hub_firestore_user")
		assert.Contains(t, depSrc, "google_project_iam_member.hub_dataplex_content_creator")
		assert.Contains(t, depSrc, "google_project_iam_member.hub_dataplex_content_admin")
	})

	t.Run("ContextSetEntryGroupIAMBindings", func(t *testing.T) {
		t.Parallel()
		parser := hclparse.NewParser()
		mainFile, mainBody := parseHCLFileAST(t, parser, filepath.Join(hubDir, "main.tf"))

		var flatExpr string
		for _, blk := range mainBody.Blocks {
			if blk.Type == "locals" {
				for name, attr := range blk.Body.Attributes {
					if strings.Contains(name, "context_set_iam") {
						flatExpr = getExprSource(mainFile, attr.Expr)
						break
					}
				}
			}
		}
		require.NotEmpty(t, flatExpr, "modules/hub/main.tf locals must flatten var.context_set_iam_bindings")
		assert.Contains(t, flatExpr, "var.context_set_iam_bindings")
		assert.Contains(t, flatExpr, "roles/dataplex.contentAdmin")
		assert.Contains(t, flatExpr, "roles/dataplex.contentViewer")
		assert.Contains(t, flatExpr, "|")

		var entryGroupIAM *hclsyntax.Block
		for _, blk := range mainBody.Blocks {
			if blk.Type == "resource" && len(blk.Labels) == 2 &&
				blk.Labels[0] == "google_dataplex_entry_group_iam_member" &&
				blk.Labels[1] == "context_set_iam" {
				entryGroupIAM = blk
				break
			}
		}
		require.NotNil(t, entryGroupIAM, "modules/hub/main.tf missing resource google_dataplex_entry_group_iam_member.context_set_iam")

		forEachAttr, hasForEach := entryGroupIAM.Body.Attributes["for_each"]
		require.True(t, hasForEach, "context_set_iam missing for_each")
		assert.Contains(t, getExprSource(mainFile, forEachAttr.Expr), "local.")

		expectedAttrs := map[string]string{
			"project":        "var.project_id",
			"location":       "each.value.location",
			"entry_group_id": "each.value.entry_group_id",
			"role":           "each.value.role",
			"member":         "each.value.member",
		}
		for attrName, wantExpr := range expectedAttrs {
			attr, ok := entryGroupIAM.Body.Attributes[attrName]
			require.True(t, ok, "context_set_iam missing attribute %q", attrName)
			assert.Equal(t, wantExpr, getExprSource(mainFile, attr.Expr))
		}

		depAttr, hasDep := entryGroupIAM.Body.Attributes["depends_on"]
		require.True(t, hasDep, "context_set_iam missing depends_on")
		assert.Contains(t, getExprSource(mainFile, depAttr.Expr), "google_project_service.hub_apis")

		// Guard: never target legacy entry groups in main.tf IAM resources.
		rawMain, err := os.ReadFile(filepath.Join(hubDir, "main.tf"))
		require.NoError(t, err)
		assert.NotContains(t, string(rawMain), "urn-supercargo-hub-product-")
	})

	t.Run("CloudRunHubEnvWiring", func(t *testing.T) {
		t.Parallel()
		parser := hclparse.NewParser()
		mainFile, mainBody := parseHCLFileAST(t, parser, filepath.Join(hubDir, "main.tf"))

		var hubSvc *hclsyntax.Block
		for _, blk := range mainBody.Blocks {
			if blk.Type == "resource" && len(blk.Labels) == 2 &&
				blk.Labels[0] == "google_cloud_run_v2_service" &&
				blk.Labels[1] == "hub" {
				hubSvc = blk
				break
			}
		}
		require.NotNil(t, hubSvc)

		var containerBlk *hclsyntax.Block
		for _, tBlk := range hubSvc.Body.Blocks {
			if tBlk.Type == "template" {
				for _, cBlk := range tBlk.Body.Blocks {
					if cBlk.Type == "containers" {
						containerBlk = cBlk
						break
					}
				}
			}
		}
		require.NotNil(t, containerBlk)

		staticEnvs := make(map[string]string)
		var foundDynamicAdopted bool
		for _, sub := range containerBlk.Body.Blocks {
			if sub.Type == "env" {
				nameAttr, hasName := sub.Body.Attributes["name"]
				valAttr, hasVal := sub.Body.Attributes["value"]
				if hasName && hasVal {
					envName := strings.Trim(getExprSource(mainFile, nameAttr.Expr), `"`)
					staticEnvs[envName] = getExprSource(mainFile, valAttr.Expr)
				}
			}
			if sub.Type == "dynamic" && len(sub.Labels) == 1 && sub.Labels[0] == "env" {
				forEachAttr, hasForEach := sub.Body.Attributes["for_each"]
				if !hasForEach {
					continue
				}
				forEachSrc := getExprSource(mainFile, forEachAttr.Expr)
				if !strings.Contains(forEachSrc, "var.context_set_adopted_ids") {
					continue
				}
				for _, contentBlk := range sub.Body.Blocks {
					if contentBlk.Type != "content" {
						continue
					}
					nAttr, hasN := contentBlk.Body.Attributes["name"]
					vAttr, hasV := contentBlk.Body.Attributes["value"]
					if hasN && hasV && getExprSource(mainFile, nAttr.Expr) == `"CONTEXT_SET_ADOPTED_IDS"` {
						assert.Equal(t, "jsonencode(var.context_set_adopted_ids)", getExprSource(mainFile, vAttr.Expr))
						assert.Contains(t, forEachSrc, "length(var.context_set_adopted_ids) > 0")
						foundDynamicAdopted = true
					}
				}
			}
		}

		assert.True(t, foundDynamicAdopted, "google_cloud_run_v2_service.hub must dynamically wire CONTEXT_SET_ADOPTED_IDS via jsonencode(var.context_set_adopted_ids) when non-empty")
		assert.Equal(t, "tostring(var.context_set_sync_enabled)", staticEnvs["CONTEXT_SET_SYNC_ENABLED"])
		assert.Equal(t, "tostring(var.context_set_iam_sync_enabled)", staticEnvs["CONTEXT_SET_IAM_SYNC_ENABLED"])
	})

	t.Run("VariablesAndValidations", func(t *testing.T) {
		t.Parallel()
		parser := hclparse.NewParser()
		varFile, varBody := parseHCLFileAST(t, parser, filepath.Join(hubDir, "variables.tf"))

		varsByName := make(map[string]*hclsyntax.Block)
		for _, blk := range varBody.Blocks {
			if blk.Type == "variable" && len(blk.Labels) == 1 {
				varsByName[blk.Labels[0]] = blk
			}
		}

		// 1. context_set_iam_bindings
		iamVar, ok := varsByName["context_set_iam_bindings"]
		require.True(t, ok, "modules/hub/variables.tf missing variable \"context_set_iam_bindings\"")
		iamTypeSrc := getExprSource(varFile, iamVar.Body.Attributes["type"].Expr)
		assert.Contains(t, iamTypeSrc, "map(object(")
		assert.Contains(t, iamTypeSrc, `optional(string, "global")`)
		assert.Contains(t, iamTypeSrc, "optional(list(string), [])")
		assert.Equal(t, "{}", getExprSource(varFile, iamVar.Body.Attributes["default"].Expr))

		var iamConds []string
		for _, sub := range iamVar.Body.Blocks {
			if sub.Type == "validation" {
				condAttr, hasCond := sub.Body.Attributes["condition"]
				require.True(t, hasCond)
				iamConds = append(iamConds, getExprSource(varFile, condAttr.Expr))
				errAttr, hasErr := sub.Body.Attributes["error_message"]
				require.True(t, hasErr)
				assert.NotEmpty(t, strings.Trim(getExprSource(varFile, errAttr.Expr), `"`))
			}
		}
		require.NotEmpty(t, iamConds, "context_set_iam_bindings must include validation blocks")
		allIAMConds := strings.Join(iamConds, "\n")
		for _, reqToken := range []string{
			"^[a-z][a-z0-9-]{0,62}$",
			"@bigquery",
			"@dataplex",
			"supercargo-semantic-links",
			"supercargo-systems",
			"urn-supercargo-hub-product-",
		} {
			assert.Contains(t, allIAMConds, reqToken, "context_set_iam_bindings validation must check %q", reqToken)
		}

		// 2. context_set_adopted_ids
		adoptedVar, ok := varsByName["context_set_adopted_ids"]
		require.True(t, ok, "modules/hub/variables.tf missing variable \"context_set_adopted_ids\"")
		assert.Equal(t, "map(string)", getExprSource(varFile, adoptedVar.Body.Attributes["type"].Expr))
		assert.Equal(t, "{}", getExprSource(varFile, adoptedVar.Body.Attributes["default"].Expr))

		var adoptedConds []string
		for _, sub := range adoptedVar.Body.Blocks {
			if sub.Type == "validation" {
				condAttr, hasCond := sub.Body.Attributes["condition"]
				require.True(t, hasCond)
				adoptedConds = append(adoptedConds, getExprSource(varFile, condAttr.Expr))
				errAttr, hasErr := sub.Body.Attributes["error_message"]
				require.True(t, hasErr)
				assert.NotEmpty(t, strings.Trim(getExprSource(varFile, errAttr.Expr), `"`))
			}
		}
		require.NotEmpty(t, adoptedConds, "context_set_adopted_ids must include validation blocks")
		allAdoptedConds := strings.Join(adoptedConds, "\n")
		for _, reqToken := range []string{
			"trimspace",
			"@bigquery",
			"@dataplex",
			"supercargo-semantic-links",
			"supercargo-systems",
			"urn-supercargo-hub-product-",
		} {
			assert.Contains(t, allAdoptedConds, reqToken, "context_set_adopted_ids validation must check %q", reqToken)
		}

		// 3. Optional rollout toggles with backward-compatible defaults
		for _, toggleName := range []string{"context_set_sync_enabled", "context_set_iam_sync_enabled"} {
			tVar, exists := varsByName[toggleName]
			require.True(t, exists, "modules/hub/variables.tf missing variable %q", toggleName)
			assert.Equal(t, "bool", getExprSource(varFile, tVar.Body.Attributes["type"].Expr))
			assert.Equal(t, "true", getExprSource(varFile, tVar.Body.Attributes["default"].Expr))
		}
	})

	t.Run("OutputsExported", func(t *testing.T) {
		t.Parallel()
		parser := hclparse.NewParser()
		outFile, outBody := parseHCLFileAST(t, parser, filepath.Join(hubDir, "outputs.tf"))

		outputsByName := make(map[string]*hclsyntax.Block)
		for _, blk := range outBody.Blocks {
			if blk.Type == "output" && len(blk.Labels) == 1 {
				outputsByName[blk.Labels[0]] = blk
			}
		}

		expectedOutputs := map[string]string{
			"hub_dataplex_content_roles":              `["roles/dataplex.contentCreator", "roles/dataplex.contentAdmin"]`,
			"hub_dataplex_entry_links_custom_role_id": "null",
			"context_set_adopted_ids":                 "var.context_set_adopted_ids",
			"context_set_iam_bindings":                "var.context_set_iam_bindings",
		}
		for name, wantVal := range expectedOutputs {
			blk, ok := outputsByName[name]
			require.True(t, ok, "modules/hub/outputs.tf missing output %q", name)
			valAttr, hasVal := blk.Body.Attributes["value"]
			require.True(t, hasVal, "output %q missing value", name)
			assert.Equal(t, wantVal, getExprSource(outFile, valAttr.Expr))

			descAttr, hasDesc := blk.Body.Attributes["description"]
			require.True(t, hasDesc, "output %q missing description", name)
			assert.NotEmpty(t, strings.Trim(getExprSource(outFile, descAttr.Expr), `"`))
		}

		customRoleDesc := getExprSource(outFile, outputsByName["hub_dataplex_entry_links_custom_role_id"].Body.Attributes["description"].Expr)
		assert.Contains(t, customRoleDesc, "roles/dataplex.contentAdmin")
		assert.Contains(t, customRoleDesc, "roles/dataplex.catalogAdmin")
	})
}
