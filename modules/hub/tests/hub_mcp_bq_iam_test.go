package hub_test

import (
	"strings"
	"testing"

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
