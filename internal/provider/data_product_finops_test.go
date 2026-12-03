package provider

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func buildNullObjectAttrMap(objType tftypes.Object) map[string]tftypes.Value {
	vals := make(map[string]tftypes.Value, len(objType.AttributeTypes))
	for k, t := range objType.AttributeTypes {
		vals[k] = tftypes.NewValue(t, nil)
	}
	return vals
}

func buildDataProductProtoConfig(t *testing.T, dsType tftypes.Object, manifestFile, project, lockDir, domain, costCenter string) *tfprotov6.DynamicValue {
	t.Helper()
	vals := buildNullObjectAttrMap(dsType)
	if manifestFile != "" {
		vals["manifest_file"] = tftypes.NewValue(tftypes.String, manifestFile)
	}
	if project != "" {
		vals["project"] = tftypes.NewValue(tftypes.String, project)
	}
	if lockDir != "" {
		vals["lock_dir"] = tftypes.NewValue(tftypes.String, lockDir)
	}
	if domain != "" {
		vals["domain"] = tftypes.NewValue(tftypes.String, domain)
	}
	if costCenter != "" {
		vals["cost_center"] = tftypes.NewValue(tftypes.String, costCenter)
	}
	dv, err := tfprotov6.NewDynamicValue(dsType, tftypes.NewValue(dsType, vals))
	require.NoError(t, err)
	return &dv
}

func writeFinOpsTestWorkspace(t *testing.T) (wsRoot, manifestPath, lockDir, odpsYAML string) {
	t.Helper()
	wsRoot = t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(wsRoot, "supercargo.workspace.yaml"), []byte("apiVersion: supercargo.dev/v1\nkind: Workspace\n"), 0644))
	require.NoError(t, os.MkdirAll(filepath.Join(wsRoot, "teams"), 0755))
	require.NoError(t, os.MkdirAll(filepath.Join(wsRoot, "products", "revenue"), 0755))

	teamYAML := `name: revenue-ops
data_asset: urn:supercargo:hub:team:revenue-ops
members:
  - group:revenue-ops@example.com
metadata:
  cost_center: "cc-4100"
  domain: "revenue"
`
	require.NoError(t, os.WriteFile(filepath.Join(wsRoot, "teams", "revenue-ops.team.yaml"), []byte(teamYAML), 0644))

	manifestPath = filepath.Join(wsRoot, "products", "revenue", "orders.product.sc.yaml")
	manifestYAML := `apiVersion: supercargo.dev/v1
kind: DataProduct
urn: urn:supercargo:hub:product:orders
meta:
  name: Orders Ledger
  archetype: PRODUCT_ARCHETYPE_SOURCE_ALIGNED
  owner:
    team_name: revenue-ops
    email: revenue-ops@example.com
  finops:
    labels:
      tier_group: core-ledger
sla:
  tier: SLA_TIER_1_MISSION_CRITICAL
  freshness: 15m
output_ports:
  - name: orders_v2
    urn: urn:supercargo:hub:port:orders_v2
    physical:
      bigquery:
        project: analytics-prod
        dataset: commerce_orders
        location: US
`
	require.NoError(t, os.WriteFile(manifestPath, []byte(manifestYAML), 0644))

	lockDir = filepath.Join(wsRoot, ".supercargo", "lock", "orders")
	odpsYAML = `apiVersion: v1.1.0
kind: DataProduct
id: urn:supercargo:hub:product:orders
info:
  title: Orders Ledger
  ownerTeam: revenue-ops
  archetype: PRODUCT_ARCHETYPE_SOURCE_ALIGNED
  domain: revenue
  labels:
    sc_archetype: sadp
    sc_cost_center: cc-4100
    sc_domain: revenue
    sc_product: orders
    sc_sla_tier: tier_1
    sc_team: revenue-ops
    tier_group: core-ledger
team:
  name: revenue-ops
  metadata:
    cost_center: cc-4100
    domain: revenue
customProperties:
  - property: x-sc-finops
    value:
      domain: revenue
      cost_center: cc-4100
      labels:
        sc_archetype: sadp
        sc_cost_center: cc-4100
        sc_domain: revenue
        sc_product: orders
        sc_sla_tier: tier_1
        sc_team: revenue-ops
        tier_group: core-ledger
`
	return wsRoot, manifestPath, lockDir, odpsYAML
}

func TestSupercargoDataProductDataSource_FinOps_ProtoV6Subcutaneous(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	srv, err := testAccProtoV6ProviderFactories["supercargo"]()
	require.NoError(t, err)

	schemaResp, err := srv.GetProviderSchema(ctx, &tfprotov6.GetProviderSchemaRequest{})
	require.NoError(t, err)
	require.Empty(t, schemaResp.Diagnostics)

	provType, ok := schemaResp.Provider.Block.ValueType().(tftypes.Object)
	require.True(t, ok)
	provVals := buildNullObjectAttrMap(provType)
	// Keep hub_address unknown so Configure skips network dial during local manifest tests.
	provVals["hub_address"] = tftypes.NewValue(tftypes.String, tftypes.UnknownValue)
	provDyn, err := tfprotov6.NewDynamicValue(provType, tftypes.NewValue(provType, provVals))
	require.NoError(t, err)

	cfgResp, err := srv.ConfigureProvider(ctx, &tfprotov6.ConfigureProviderRequest{
		TerraformVersion: "1.5.7",
		Config:           &provDyn,
	})
	require.NoError(t, err)
	require.Empty(t, cfgResp.Diagnostics)

	dsSchema, ok := schemaResp.DataSourceSchemas["supercargo_data_product"]
	require.True(t, ok)
	dsType, ok := dsSchema.Block.ValueType().(tftypes.Object)
	require.True(t, ok)

	_, manifestPath, lockDir, odpsYAML := writeFinOpsTestWorkspace(t)

	readState := func(t *testing.T, cfg *tfprotov6.DynamicValue) (map[string]tftypes.Value, []*tfprotov6.Diagnostic) {
		t.Helper()
		valResp, err := srv.ValidateDataResourceConfig(ctx, &tfprotov6.ValidateDataResourceConfigRequest{
			TypeName: "supercargo_data_product",
			Config:   cfg,
		})
		require.NoError(t, err)
		require.Empty(t, valResp.Diagnostics)

		readResp, err := srv.ReadDataSource(ctx, &tfprotov6.ReadDataSourceRequest{
			TypeName: "supercargo_data_product",
			Config:   cfg,
		})
		require.NoError(t, err)
		for _, d := range readResp.Diagnostics {
			if d.Severity == tfprotov6.DiagnosticSeverityError {
				return nil, readResp.Diagnostics
			}
		}
		require.NotNil(t, readResp.State)
		stateVal, err := readResp.State.Unmarshal(dsType)
		require.NoError(t, err)
		var stateMap map[string]tftypes.Value
		require.NoError(t, stateVal.As(&stateMap))
		return stateMap, readResp.Diagnostics
	}

	extractLabels := func(t *testing.T, stateMap map[string]tftypes.Value) map[string]string {
		t.Helper()
		var raw map[string]tftypes.Value
		require.NoError(t, stateMap["finops_labels"].As(&raw))
		out := make(map[string]string, len(raw))
		for k, v := range raw {
			var s string
			require.NoError(t, v.As(&s))
			out[k] = s
		}
		return out
	}

	var preBuildLabels map[string]string
	t.Run("pre-build sibling teams/*.yaml resolves domain, cost_center, team, and finops_labels", func(t *testing.T) {
		cfg := buildDataProductProtoConfig(t, dsType, manifestPath, "analytics-prod", "", "", "")
		stateMap, diags := readState(t, cfg)
		require.Empty(t, diags)

		var dom, cc, team string
		require.NoError(t, stateMap["domain"].As(&dom))
		require.NoError(t, stateMap["cost_center"].As(&cc))
		require.NoError(t, stateMap["team"].As(&team))
		assert.Equal(t, "revenue", dom)
		assert.Equal(t, "cc-4100", cc)
		assert.Equal(t, "revenue-ops", team)

		preBuildLabels = extractLabels(t, stateMap)
		assert.Equal(t, map[string]string{
			"sc_product":     "orders",
			"sc_team":        "revenue-ops",
			"sc_domain":      "revenue",
			"sc_archetype":   "sadp",
			"sc_sla_tier":    "tier_1",
			"sc_cost_center": "cc-4100",
			"tier_group":     "core-ledger",
		}, preBuildLabels)
	})

	t.Run("optional domain and cost_center overrides normalize via Go CompileFinOpsLabels", func(t *testing.T) {
		cfg := buildDataProductProtoConfig(t, dsType, manifestPath, "analytics-prod", "", "Commerce & Checkout", "CC-4199")
		stateMap, diags := readState(t, cfg)
		require.Empty(t, diags)

		var dom, cc string
		require.NoError(t, stateMap["domain"].As(&dom))
		require.NoError(t, stateMap["cost_center"].As(&cc))
		assert.Equal(t, "commerce_checkout", dom)
		assert.Equal(t, "cc-4199", cc)

		labels := extractLabels(t, stateMap)
		assert.Equal(t, "commerce_checkout", labels["sc_domain"])
		assert.Equal(t, "cc-4199", labels["sc_cost_center"])
	})

	t.Run("post-build ODPS lockfile parity matches pre-build resolution", func(t *testing.T) {
		require.NoError(t, os.MkdirAll(lockDir, 0755))
		require.NoError(t, os.WriteFile(filepath.Join(lockDir, "dataproduct.odps.yaml"), []byte(odpsYAML), 0644))

		cfg := buildDataProductProtoConfig(t, dsType, manifestPath, "analytics-prod", lockDir, "", "")
		stateMap, diags := readState(t, cfg)
		require.Empty(t, diags)

		var dom, cc, team string
		require.NoError(t, stateMap["domain"].As(&dom))
		require.NoError(t, stateMap["cost_center"].As(&cc))
		require.NoError(t, stateMap["team"].As(&team))
		assert.Equal(t, "revenue", dom)
		assert.Equal(t, "cc-4100", cc)
		assert.Equal(t, "revenue-ops", team)
		assert.Equal(t, preBuildLabels, extractLabels(t, stateMap))
	})

	t.Run("secret override fails closed with Bearer [REDACTED]", func(t *testing.T) {
		cfg := buildDataProductProtoConfig(t, dsType, manifestPath, "analytics-prod", "", "Bearer ya29.super-secret-oauth-token", "")
		_, diags := readState(t, cfg)
		require.NotEmpty(t, diags)
		assert.Contains(t, diags[0].Detail, "Bearer [REDACTED]")
		assert.NotContains(t, diags[0].Detail, "ya29.super-secret-oauth-token")
	})
}

func TestAccSupercargoDataProductDataSource_FinOps(t *testing.T) {
	_, manifestPath, lockDir, odpsYAML := writeFinOpsTestWorkspace(t)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: `
provider "supercargo" {}

data "supercargo_data_product" "this" {
  manifest_file = "` + filepath.ToSlash(manifestPath) + `"
  project       = "analytics-prod"
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("data.supercargo_data_product.this", "domain", "revenue"),
					resource.TestCheckResourceAttr("data.supercargo_data_product.this", "cost_center", "cc-4100"),
					resource.TestCheckResourceAttr("data.supercargo_data_product.this", "team", "revenue-ops"),
					resource.TestCheckResourceAttr("data.supercargo_data_product.this", "finops_labels.sc_product", "orders"),
					resource.TestCheckResourceAttr("data.supercargo_data_product.this", "finops_labels.sc_domain", "revenue"),
					resource.TestCheckResourceAttr("data.supercargo_data_product.this", "finops_labels.sc_cost_center", "cc-4100"),
				),
			},
			{
				Config: `
provider "supercargo" {}

data "supercargo_data_product" "this" {
  manifest_file = "` + filepath.ToSlash(manifestPath) + `"
  project       = "analytics-prod"
  domain        = "Commerce & Checkout"
  cost_center   = "CC-4199"
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("data.supercargo_data_product.this", "domain", "commerce_checkout"),
					resource.TestCheckResourceAttr("data.supercargo_data_product.this", "cost_center", "cc-4199"),
				),
			},
			{
				PreConfig: func() {
					require.NoError(t, os.MkdirAll(lockDir, 0755))
					require.NoError(t, os.WriteFile(filepath.Join(lockDir, "dataproduct.odps.yaml"), []byte(odpsYAML), 0644))
				},
				Config: `
provider "supercargo" {}

data "supercargo_data_product" "this" {
  manifest_file = "` + filepath.ToSlash(manifestPath) + `"
  project       = "analytics-prod"
  lock_dir      = "` + filepath.ToSlash(lockDir) + `"
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("data.supercargo_data_product.this", "domain", "revenue"),
					resource.TestCheckResourceAttr("data.supercargo_data_product.this", "cost_center", "cc-4100"),
				),
			},
			{
				Config: `
provider "supercargo" {}

data "supercargo_data_product" "this" {
  manifest_file = "` + filepath.ToSlash(manifestPath) + `"
  project       = "analytics-prod"
  domain        = "Bearer ya29.super-secret-oauth-token"
}
`,
				ExpectError: regexp.MustCompile(`Bearer \[REDACTED\]`),
			},
		},
	})
}

func TestSupercargoDataProductDataSource_FinOps_SecretMaskingAndEmptyCostCenter(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	ds := NewSupercargoDataProductDataSource()
	var schemaResp datasource.SchemaResponse
	ds.Schema(ctx, datasource.SchemaRequest{}, &schemaResp)
	require.False(t, schemaResp.Diagnostics.HasError())

	require.NotNil(t, schemaResp.Schema.Attributes["domain"])
	assert.True(t, schemaResp.Schema.Attributes["domain"].IsOptional())
	assert.True(t, schemaResp.Schema.Attributes["domain"].IsComputed())

	require.NotNil(t, schemaResp.Schema.Attributes["cost_center"])
	assert.True(t, schemaResp.Schema.Attributes["cost_center"].IsOptional())
	assert.True(t, schemaResp.Schema.Attributes["cost_center"].IsComputed())

	require.NotNil(t, schemaResp.Schema.Attributes["team"])
	assert.True(t, schemaResp.Schema.Attributes["team"].IsComputed())

	require.NotNil(t, schemaResp.Schema.Attributes["finops_labels"])
	assert.True(t, schemaResp.Schema.Attributes["finops_labels"].IsComputed())

	t.Run("unset cost_center resolves to empty string and omits sc_cost_center", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		manifestPath := filepath.Join(dir, "orders.product.sc.yaml")
		require.NoError(t, os.WriteFile(manifestPath, []byte(`apiVersion: supercargo.dev/v1
kind: DataProduct
urn: urn:supercargo:hub:product:orders
meta:
  name: Orders
  domain: commerce
  owner:
    team_name: revops
`), 0644))

		cfgModel := newTestConfigModel(manifestPath, "", "", "analytics-prod")
		req := datasource.ReadRequest{Config: newTestDataSourceConfig(ctx, t, schemaResp.Schema, cfgModel)}
		resp := datasource.ReadResponse{State: newTestDataSourceState(ctx, t, schemaResp.Schema, cfgModel)}
		ds.Read(ctx, req, &resp)
		require.False(t, resp.Diagnostics.HasError(), "unexpected diags: %v", resp.Diagnostics)

		var state supercargoDataProductDataSourceModel
		require.False(t, resp.State.Get(ctx, &state).HasError())
		assert.Equal(t, "commerce", state.Domain.ValueString())
		assert.Equal(t, "", state.CostCenter.ValueString())
		assert.Equal(t, "revops", state.Team.ValueString())

		var labels map[string]string
		require.False(t, state.FinOpsLabels.ElementsAs(ctx, &labels, false).HasError())
		assert.NotContains(t, labels, "sc_cost_center")
		assert.Equal(t, "commerce", labels["sc_domain"])
	})

	t.Run("secret KV in FinOps diagnostic is masked", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		manifestPath := filepath.Join(dir, "orders.product.sc.yaml")
		require.NoError(t, os.WriteFile(manifestPath, []byte(`apiVersion: supercargo.dev/v1
kind: DataProduct
urn: urn:supercargo:hub:product:orders
meta:
  name: Orders
  domain: commerce
  finops:
    labels:
      note: "api_key=super-secret-value-12345"
`), 0644))

		cfgModel := newTestConfigModel(manifestPath, "", "", "analytics-prod")
		cfgModel.Domain = types.StringValue("commerce")
		req := datasource.ReadRequest{Config: newTestDataSourceConfig(ctx, t, schemaResp.Schema, cfgModel)}
		resp := datasource.ReadResponse{State: newTestDataSourceState(ctx, t, schemaResp.Schema, cfgModel)}
		ds.Read(ctx, req, &resp)
		require.True(t, resp.Diagnostics.HasError())
		detail := resp.Diagnostics.Errors()[0].Detail()
		assert.NotContains(t, detail, "super-secret-value-12345")
		assert.Contains(t, detail, "[REDACTED]")
	})
}
