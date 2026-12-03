package provider

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/hcl/v2/hclparse"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSupercargoDataProduct_ProductSCYAML_And_GSheetLockDir(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	ds := NewSupercargoDataProductDataSource()
	var schemaResp datasource.SchemaResponse
	ds.Schema(ctx, datasource.SchemaRequest{}, &schemaResp)
	require.False(t, schemaResp.Diagnostics.HasError())

	t.Run("reads .product.sc.yaml without explicit urn and resolves .supercargo/lock/<slug>", func(t *testing.T) {
		t.Parallel()
		tempDir := t.TempDir()
		manifestPath := filepath.Join(tempDir, "finance-q4-royalty-overrides.product.sc.yaml")
		require.NoError(t, os.WriteFile(manifestPath, []byte(`apiVersion: supercargo.dev/v1
kind: DataProduct
slug: finance-q4-royalty-overrides
meta:
  owner:
    team_name: finance-platform
sla:
  tier: SLA_TIER_2_IMPORTANT
  freshness: 24h
inputs:
  - name: overrides_sheet
    type: dlt
    source: dlt://google_sheets/1AbCDefGhIjKlMnOpQrStUvWxYz0123/overrides?range=overrides%21A1%3AF
    record_ref: records/finance-q4-royalty-overrides.record.sc.yaml
    primary_key: ["override_id", "region"]
    write_disposition: append
    table: overrides
outputs:
  - name: overrides_v1
    lens: scd2
    source_ref: overrides_sheet
`), 0644))

		lockDir := filepath.Join(tempDir, ".supercargo", "lock", "finance-q4-royalty-overrides")
		viewsDir := filepath.Join(lockDir, "views")
		schemasDir := filepath.Join(lockDir, "schemas")
		ingressDir := filepath.Join(lockDir, "ingress")
		contractsDir := filepath.Join(lockDir, "contracts")
		require.NoError(t, os.MkdirAll(viewsDir, 0755))
		require.NoError(t, os.MkdirAll(schemasDir, 0755))
		require.NoError(t, os.MkdirAll(ingressDir, 0755))
		require.NoError(t, os.MkdirAll(contractsDir, 0755))

		require.NoError(t, os.WriteFile(filepath.Join(lockDir, "dataproduct.odps.yaml"), []byte(`apiVersion: v1.1.0
kind: DataProduct
id: urn:supercargo:hub:product:finance-q4-royalty-overrides
input_ports:
  - name: overrides_sheet
    source: dlt://google_sheets/1AbCDefGhIjKlMnOpQrStUvWxYz0123/overrides?range=overrides%21A1%3AF
outputPorts:
  - name: overrides_v1
    contractUrn: urn:supercargo:hub:contract:finance-q4-royalty-overrides-overrides_v1:v1
    lens: scd2
`), 0644))

		require.NoError(t, os.WriteFile(filepath.Join(ingressDir, "overrides_sheet.contract.yaml"), []byte(`meta:
  urn: urn:supercargo:hub:contract:finance-q4-royalty-overrides-internal-overrides_sheet:v1
  data_asset: overrides
`), 0644))

		require.NoError(t, os.WriteFile(filepath.Join(schemasDir, "finance-q4-royalty-overrides_internal.overrides.schema.json"), []byte(`[
  {"name":"_sc_ingested_at","type":"TIMESTAMP","mode":"REQUIRED"},
  {"name":"_sc_editor_email","type":"STRING","mode":"NULLABLE"},
  {"name":"override_id","type":"STRING","mode":"REQUIRED"},
  {"name":"_dlt_load_id","type":"STRING","mode":"REQUIRED"}
]`), 0644))

		require.NoError(t, os.WriteFile(filepath.Join(viewsDir, "overrides_v1.sql"), []byte("CREATE OR REPLACE VIEW `p.finance_q4_royalty_overrides.overrides_v1` AS SELECT override_id FROM `p.finance_q4_royalty_overrides_internal.overrides`;"), 0644))

		cfg, state := createTestConfigWithLockDir(ctx, t, schemaResp.Schema, manifestPath, "")
		req := datasource.ReadRequest{Config: cfg}
		resp := datasource.ReadResponse{State: state}
		ds.Read(ctx, req, &resp)
		require.False(t, resp.Diagnostics.HasError(), "unexpected diagnostics: %v", resp.Diagnostics)

		var resState supercargoDataProductDataSourceModel
		resp.Diagnostics.Append(resp.State.Get(ctx, &resState)...)
		require.False(t, resp.Diagnostics.HasError())

		assert.Equal(t, "urn:supercargo:hub:product:finance-q4-royalty-overrides:v1", resState.URN.ValueString())
		assert.Equal(t, lockDir, resState.LockDir.ValueString())
		assert.Equal(t, "finance_q4_royalty_overrides", resState.PublicDatasetID.ValueString())
		assert.Equal(t, "finance_q4_royalty_overrides_internal", resState.InternalDatasetID.ValueString())

		var inputs map[string]supercargoInputPortModel
		resp.Diagnostics.Append(resState.Inputs.ElementsAs(ctx, &inputs, false)...)
		require.False(t, resp.Diagnostics.HasError())
		inPort := inputs["urn:supercargo:hub:contract:finance-q4-royalty-overrides-internal-overrides_sheet:v1"]
		require.NotNil(t, inPort)
		assert.Equal(t, "overrides", inPort.TableName.ValueString())
		assert.Contains(t, inPort.SchemaJSON.ValueString(), "_sc_editor_email")

		var outputs map[string]supercargoOutputPortModel
		resp.Diagnostics.Append(resState.Outputs.ElementsAs(ctx, &outputs, false)...)
		require.False(t, resp.Diagnostics.HasError())
		require.Contains(t, outputs, "urn:supercargo:hub:contract:finance-q4-royalty-overrides-overrides_v1:v1")
	})
}

func TestModules_DataProduct_GoogleSheetsInputPort(t *testing.T) {
	t.Parallel()
	dpDir := filepath.Join("..", "..", "modules", "data_product")

	parser := hclparse.NewParser()
	for _, fname := range []string{"main.tf", "dlt_ports.tf", "variables.tf", "outputs.tf"} {
		_, diags := parser.ParseHCLFile(filepath.Join(dpDir, fname))
		require.False(t, diags.HasErrors(), "failed parsing %s: %v", fname, diags)
	}

	mainBytes, err := os.ReadFile(filepath.Join(dpDir, "main.tf"))
	require.NoError(t, err)
	mainContent := string(mainBytes)

	dltBytes, err := os.ReadFile(filepath.Join(dpDir, "dlt_ports.tf"))
	require.NoError(t, err)
	dltContent := string(dltBytes)

	varsBytes, err := os.ReadFile(filepath.Join(dpDir, "variables.tf"))
	require.NoError(t, err)
	varsContent := string(varsBytes)

	outBytes, err := os.ReadFile(filepath.Join(dpDir, "outputs.tf"))
	require.NoError(t, err)
	outContent := string(outBytes)

	t.Run("main.tf falls back from input_ports to inputs", func(t *testing.T) {
		assert.Contains(t, mainContent, "manifest_content.input_ports")
		assert.Contains(t, mainContent, "manifest_content.inputs")
	})

	t.Run("variables.tf declares dlt_job_invoker_members and dlt_gsheet_state_bucket_prefix", func(t *testing.T) {
		invBlock := extractHCLBlock(varsContent, `variable "dlt_job_invoker_members"`)
		require.NotEmpty(t, invBlock)
		assert.Contains(t, invBlock, "list(string)")
		assert.Contains(t, invBlock, "default     = []")

		prefixBlock := extractHCLBlock(varsContent, `variable "dlt_gsheet_state_bucket_prefix"`)
		require.NotEmpty(t, prefixBlock)
		assert.Contains(t, prefixBlock, "type        = string")
		assert.Contains(t, prefixBlock, `default     = ""`)
	})

	t.Run("dlt_ports.tf handles gsheet_input_ports, --table, list/string --primary-key, contract_urn fallback, GCS state bucket, and scoped roles/run.invoker", func(t *testing.T) {
		assert.Contains(t, dltContent, "gsheet_input_ports")
		assert.Contains(t, dltContent, `dlt://google_sheets`)

		jobBlock := extractHCLBlock(dltContent, `resource "google_cloud_run_v2_job" "dlt_jobs"`)
		require.NotEmpty(t, jobBlock)
		assert.Contains(t, jobBlock, "google_sheets")
		assert.Contains(t, jobBlock, `"--table"`)
		assert.Contains(t, jobBlock, `"--primary-key"`)
		assert.Contains(t, dltContent, "tolist(")
		assert.Contains(t, dltContent, "join(\",\"")
		assert.Contains(t, jobBlock, "SUPERCARGO_DLT_STATE_URI")
		assert.Contains(t, jobBlock, "urn:supercargo:hub:contract:${local.product_id}-internal-${each.key}:v1")

		bucketBlock := extractHCLBlock(dltContent, `resource "google_storage_bucket" "dlt_gsheet_state"`)
		require.NotEmpty(t, bucketBlock)
		assert.Regexp(t, regexp.MustCompile(`count\s*=\s*length\(local\.gsheet_input_ports\)\s*>\s*0\s*\?\s*1\s*:\s*0`), bucketBlock)
		assert.Regexp(t, regexp.MustCompile(`uniform_bucket_level_access\s*=\s*true`), bucketBlock)
		assert.Regexp(t, regexp.MustCompile(`public_access_prevention\s*=\s*"enforced"`), bucketBlock)
		assert.Contains(t, bucketBlock, "versioning {")
		assert.Regexp(t, regexp.MustCompile(`enabled\s*=\s*true`), bucketBlock)
		assert.Contains(t, bucketBlock, "lifecycle_rule {")
		assert.Regexp(t, regexp.MustCompile(`num_newer_versions\s*=\s*5`), bucketBlock)

		stateIAMBlock := extractHCLBlock(dltContent, `resource "google_storage_bucket_iam_member" "dlt_runner_state_rw"`)
		require.NotEmpty(t, stateIAMBlock)
		assert.Regexp(t, regexp.MustCompile(`role\s*=\s*"roles/storage\.objectUser"`), stateIAMBlock)
		assert.Contains(t, stateIAMBlock, "serviceAccount:${local.dlt_runner_sa_email}")

		customInvBlock := extractHCLBlock(dltContent, `resource "google_cloud_run_v2_job_iam_member" "gsheet_custom_invokers"`)
		require.NotEmpty(t, customInvBlock)
		assert.Regexp(t, regexp.MustCompile(`role\s*=\s*"roles/run\.invoker"`), customInvBlock)
		assert.NotContains(t, dltContent, "roles/run.developer")
		assert.NotContains(t, strings.ToLower(dltContent), "runwithoverrides")
	})

	t.Run("outputs.tf preserves dlt_runner_service_account_email and adds dlt_gsheet_state_bucket_name", func(t *testing.T) {
		runnerBlock := extractHCLBlock(outContent, `output "dlt_runner_service_account_email"`)
		require.NotEmpty(t, runnerBlock)
		assert.Contains(t, runnerBlock, "length(local.dlt_input_ports) > 0 ? local.dlt_runner_sa_email : null")

		bucketOutBlock := extractHCLBlock(outContent, `output "dlt_gsheet_state_bucket_name"`)
		require.NotEmpty(t, bucketOutBlock)
		assert.Contains(t, bucketOutBlock, "length(google_storage_bucket.dlt_gsheet_state) > 0 ? google_storage_bucket.dlt_gsheet_state[0].name : null")
	})

	// Ensure no syntax errors in HCL AST traversal
	_ = hclsyntax.Body{}
}

func extractHCLBlock(content, header string) string {
	idx := strings.Index(content, header)
	if idx == -1 {
		return ""
	}
	braceIdx := strings.Index(content[idx:], "{")
	if braceIdx == -1 {
		return content[idx:]
	}
	start := idx + braceIdx
	depth := 0
	for i := start; i < len(content); i++ {
		if content[i] == '{' {
			depth++
		} else if content[i] == '}' {
			depth--
			if depth == 0 {
				return content[idx : i+1]
			}
		}
	}
	return content[idx:]
}
