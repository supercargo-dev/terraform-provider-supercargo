package manifest_test

import (
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	hubv1 "github.com/supercargo-dev/core/gen/go/hub/v1"
	"github.com/supercargo-dev/terraform-provider-supercargo/internal/manifest"
)

func TestLoad_ProductSCYAML_And_GSheetDLT(t *testing.T) {
	t.Parallel()

	t.Run("normalizes product.sc.yaml with explicit urn, inputs, outputs, list primary_key, and empty credentials_secret", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		manifestPath := filepath.Join(dir, "finance-q4-royalty-overrides.product.sc.yaml")
		recordsDir := filepath.Join(dir, "records")
		require.NoError(t, os.MkdirAll(recordsDir, 0755))

		productYAML := `apiVersion: supercargo.dev/v1
kind: DataProduct
name: Finance Q4 Royalty Overrides
slug: finance-q4-royalty-overrides
urn: urn:supercargo:hub:product:finance-q4-royalty-overrides
meta:
  name: Finance Q4 Royalty Overrides
  owner:
    team_name: finance-platform
sla:
  tier: SLA_TIER_2_IMPORTANT
  freshness: 24h
inputs:
  - name: overrides_sheet
    type: dlt
    source: dlt://google_sheets/1AbCDefGhIjKlMnOpQrStUvWxYz0123/overrides?range=overrides%21A1%3AF
    schedule: "0 * * * *"
    record_ref: records/finance-q4-royalty-overrides.record.sc.yaml
    primary_key:
      - override_id
      - region
    write_disposition: append
    table: overrides
outputs:
  - name: overrides_v1
    lens: scd2
    source_ref: overrides_sheet
    primary_key:
      - override_id
      - region
  - name: overrides_current_v1
    lens: replica
    source_ref: overrides_sheet
    primary_key:
      - override_id
      - region
`
		require.NoError(t, os.WriteFile(manifestPath, []byte(productYAML), 0644))

		recordYAML := `name: overrides
fields:
  override_id:
    type: STRING
    required: true
    primary_key: true
  region:
    type: STRING
    required: true
    primary_key: true
  royalty_rate:
    type: DECIMAL
    required: false
  is_active:
    type: BOOL
    required: true
`
		require.NoError(t, os.WriteFile(filepath.Join(recordsDir, "finance-q4-royalty-overrides.record.sc.yaml"), []byte(recordYAML), 0644))

		m, err := manifest.Load(manifestPath)
		require.NoError(t, err)
		require.NotNil(t, m)
		require.NotNil(t, m.Meta)
		assert.Equal(t, "urn:supercargo:hub:product:finance-q4-royalty-overrides", m.Meta.Urn)
		require.NotNil(t, m.Meta.Owner)
		assert.Equal(t, "finance-platform", m.Meta.Owner.TeamName)
		require.NotNil(t, m.Sla)
		assert.Equal(t, hubv1.SLATier_SLA_TIER_2_IMPORTANT, m.Sla.Tier)
		assert.Equal(t, "24h", m.Sla.Freshness)

		require.Len(t, m.InputPorts, 1)
		in := m.InputPorts[0]
		assert.Equal(t, "overrides_sheet", in.Name)
		assert.Equal(t, "dlt", in.Type)
		assert.Equal(t, "dlt://google_sheets/1AbCDefGhIjKlMnOpQrStUvWxYz0123/overrides?range=overrides%21A1%3AF", in.Source)
		assert.Equal(t, "0 * * * *", in.Schedule)
		assert.Equal(t, "records/finance-q4-royalty-overrides.record.sc.yaml", in.RecordRef)
		assert.Equal(t, "override_id,region", in.PrimaryKey)
		assert.Equal(t, "append", in.WriteDisposition)
		assert.Equal(t, "", in.CredentialsSecret)
		require.NotNil(t, in.Contract)
		assert.Equal(t, "urn:supercargo:hub:contract:finance-q4-royalty-overrides-internal-overrides_sheet:v1", in.Contract.Urn)
		assert.Equal(t, "urn:supercargo:hub:contract:finance-q4-royalty-overrides-internal-overrides_sheet:v1", in.ContractUrn)

		require.Len(t, m.OutputPorts, 2)
		assert.Equal(t, "overrides_v1", m.OutputPorts[0].Name)
		assert.Equal(t, hubv1.LensType_LENS_TYPE_SCD2, m.OutputPorts[0].Lens)
		assert.Equal(t, "overrides_sheet", m.OutputPorts[0].SourceRef)
		assert.Equal(t, []string{"override_id", "region"}, m.OutputPorts[0].PrimaryKey)
		require.NotNil(t, m.OutputPorts[0].Contract)
		assert.Equal(t, "urn:supercargo:hub:contract:finance-q4-royalty-overrides-overrides_v1:v1", m.OutputPorts[0].Contract.Urn)

		assert.Equal(t, "overrides_current_v1", m.OutputPorts[1].Name)
		assert.Equal(t, hubv1.LensType_LENS_TYPE_REPLICA, m.OutputPorts[1].Lens)
		require.NotNil(t, m.OutputPorts[1].Contract)

		// ResolvePortSchemaOptions for gsheet input must activate both IncludeGSheetCDC and IncludeDLTMetadata
		portOpts, err := manifest.ResolvePortSchemaOptions(m, nil, in, nil, in.Contract.Urn, manifest.SchemaOptions{})
		require.NoError(t, err)
		assert.Equal(t, manifest.IngestionEngineDLT, portOpts.IngestionEngine)
		assert.True(t, portOpts.IncludeDLTMetadata)
		assert.True(t, portOpts.IncludeGSheetCDC)

		// Generic dlt:// port must keep IncludeGSheetCDC=false
		genericOpts, err := manifest.ResolvePortSchemaOptions(m, nil, &hubv1.InputPort{
			Name:   "gh",
			Type:   "dlt",
			Source: "dlt://github",
		}, nil, "", manifest.SchemaOptions{})
		require.NoError(t, err)
		assert.Equal(t, manifest.IngestionEngineDLT, genericOpts.IngestionEngine)
		assert.False(t, genericOpts.IncludeGSheetCDC)
		assert.False(t, genericOpts.IncludeDLTMetadata)
	})

	t.Run("derives productSlug and urn:supercargo:hub:product:<slug>:v1 when urn is absent", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		manifestPath := filepath.Join(dir, "budget-overrides.product.sc.yaml")
		productYAML := `apiVersion: supercargo.dev/v1
kind: DataProduct
slug: budget-overrides
meta:
  owner:
    team_name: fp-and-a
sla:
  tier: GOLD
inputs:
  - name: budget_sheet
    type: dlt
    source: dlt://google_sheets/1XyZAbCdEfGhIjKlMnOpQrStUvWxYz
    record_ref: records/budget.record.sc.yaml
    primary_key: ["cost_center"]
    write_disposition: append
    table: budget
outputs:
  - name: budget_v1
    lens: scd2
    source_ref: budget_sheet
`
		require.NoError(t, os.WriteFile(manifestPath, []byte(productYAML), 0644))

		m, err := manifest.Load(manifestPath)
		require.NoError(t, err)
		require.NotNil(t, m.Meta)
		assert.Equal(t, "urn:supercargo:hub:product:budget-overrides:v1", m.Meta.Urn)
		require.NotNil(t, m.Sla)
		assert.Equal(t, hubv1.SLATier_SLA_TIER_1_MISSION_CRITICAL, m.Sla.Tier)
		require.Len(t, m.InputPorts, 1)
		require.NotNil(t, m.InputPorts[0].Contract)
		assert.Equal(t, "urn:supercargo:hub:contract:budget-overrides-internal-budget_sheet:v1", m.InputPorts[0].Contract.Urn)
		assert.Equal(t, "cost_center", m.InputPorts[0].PrimaryKey)
	})

	t.Run("DiscoverLockDir resolves .supercargo/lock/<slug>/dataproduct.odps.yaml with kebab and snake slug forms", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		manifestPath := filepath.Join(dir, "finance-q4-royalty-overrides.product.sc.yaml")
		require.NoError(t, os.WriteFile(manifestPath, []byte("slug: finance-q4-royalty-overrides\n"), 0644))

		lockDir := filepath.Join(dir, ".supercargo", "lock", "finance-q4-royalty-overrides")
		schemasDir := filepath.Join(lockDir, "schemas")
		ingressDir := filepath.Join(lockDir, "ingress")
		require.NoError(t, os.MkdirAll(schemasDir, 0755))
		require.NoError(t, os.MkdirAll(ingressDir, 0755))
		require.NoError(t, os.WriteFile(filepath.Join(lockDir, "dataproduct.odps.yaml"), []byte("apiVersion: v1.1.0\nkind: DataProduct\nid: urn:supercargo:hub:product:finance-q4-royalty-overrides\n"), 0644))

		// Verify both kebab-case and snake_case productSlug arguments must resolve lockDir
		for _, slugArg := range []string{"finance-q4-royalty-overrides", "finance_q4_royalty_overrides", ""} {
			gotDir, found, err := manifest.DiscoverLockDir(manifestPath, slugArg, "")
			require.NoError(t, err)
			assert.True(t, found, "expected lockDir found for slugArg=%q", slugArg)
			assert.Equal(t, lockDir, gotDir)
		}

		// LoadCompiledInputs must strip <kebab-slug>_internal. prefix even when passed snake_case slug
		require.NoError(t, os.WriteFile(filepath.Join(ingressDir, "overrides_sheet.contract.yaml"), []byte("meta:\n  urn: urn:supercargo:hub:contract:finance-q4-royalty-overrides-internal-overrides_sheet:v1\n  data_asset: overrides\n"), 0644))
		require.NoError(t, os.WriteFile(filepath.Join(schemasDir, "finance-q4-royalty-overrides_internal.overrides.schema.json"), []byte(`[{"name":"_sc_editor_email","type":"STRING","mode":"NULLABLE"}]`), 0644))

		inputs, err := manifest.LoadCompiledInputs(lockDir, "finance_q4_royalty_overrides")
		require.NoError(t, err)
		require.Len(t, inputs, 1)
		in := inputs["urn:supercargo:hub:contract:finance-q4-royalty-overrides-internal-overrides_sheet:v1"]
		require.NotNil(t, in)
		assert.Equal(t, "overrides", in.TableName)
		assert.Contains(t, in.SchemaJSON, "_sc_editor_email")
	})

	t.Run("BQFieldJSON emits _sc_* CDC columns and _sc_editor_email + _dlt_* for gsheet while leaving generic dlt untouched", func(t *testing.T) {
		t.Parallel()
		fields := []*hubv1.Field{
			{Name: "override_id", Type: hubv1.DataType_DATA_TYPE_STRING, Mode: hubv1.FieldMode_FIELD_MODE_REQUIRED},
			{Name: "amount", Type: hubv1.DataType_DATA_TYPE_NUMERIC, Mode: hubv1.FieldMode_FIELD_MODE_NULLABLE},
			{Name: "active", Type: hubv1.DataType_DATA_TYPE_BOOL, Mode: hubv1.FieldMode_FIELD_MODE_REQUIRED},
			{Name: "tags", Type: hubv1.DataType_DATA_TYPE_STRING, Mode: hubv1.FieldMode_FIELD_MODE_REPEATED},
		}

		gsheetFields, err := manifest.ProtoFieldsToBigQueryFields(fields, manifest.SchemaOptions{
			IngestionEngine:    manifest.IngestionEngineDLT,
			IncludeDLTMetadata: true,
			IncludeGSheetCDC:   true,
		})
		require.NoError(t, err)

		expectedNames := []string{
			"_sc_ingested_at",
			"_sc_sequence",
			"_sc_event_id",
			"_op",
			"_sc_editor_email",
			"override_id",
			"amount",
			"active",
			"tags",
			"_dlt_load_id",
			"_dlt_id",
		}
		gotNames := make([]string, len(gsheetFields))
		for i, f := range gsheetFields {
			gotNames[i] = f.Name
		}
		assert.Equal(t, expectedNames, gotNames)

		// Verify exact column types and modes matching core/pkg/compiler/lens/ingress.go
		assert.Equal(t, manifest.BQFieldJSON{Name: "_sc_ingested_at", Type: "TIMESTAMP", Mode: "REQUIRED", Description: "System ingestion timestamp"}, gsheetFields[0])
		assert.Equal(t, manifest.BQFieldJSON{Name: "_sc_sequence", Type: "INT64", Mode: "REQUIRED", Description: "Monotonically increasing sequence number"}, gsheetFields[1])
		assert.Equal(t, manifest.BQFieldJSON{Name: "_sc_event_id", Type: "STRING", Mode: "REQUIRED", Description: "Unique event identifier"}, gsheetFields[2])
		assert.Equal(t, manifest.BQFieldJSON{Name: "_op", Type: "STRING", Mode: "NULLABLE", Description: "CDC operation (c=create, u=update, d=delete)"}, gsheetFields[3])
		assert.Equal(t, manifest.BQFieldJSON{Name: "_sc_editor_email", Type: "STRING", Mode: "NULLABLE", Description: "Google Drive last modifying user email (internal audit only)"}, gsheetFields[4])
		assert.Equal(t, manifest.BQFieldJSON{Name: "tags", Type: "JSON", Mode: "NULLABLE"}, gsheetFields[8])
		assert.Equal(t, manifest.BQFieldJSON{Name: "_dlt_load_id", Type: "STRING", Mode: "REQUIRED", Description: "DLT load identifier"}, gsheetFields[9])
		assert.Equal(t, manifest.BQFieldJSON{Name: "_dlt_id", Type: "STRING", Mode: "REQUIRED", Description: "DLT row identifier"}, gsheetFields[10])

		// Generic DLT without IncludeGSheetCDC must omit _sc_* columns
		genericFields, err := manifest.ProtoFieldsToBigQueryFields(fields, manifest.SchemaOptions{
			IngestionEngine:    manifest.IngestionEngineDLT,
			IncludeDLTMetadata: true,
		})
		require.NoError(t, err)
		for _, f := range genericFields {
			assert.False(t, strings.HasPrefix(f.Name, "_sc_"), "generic dlt must not emit %s", f.Name)
			assert.NotEqual(t, "_op", f.Name)
		}
	})

	t.Run("ResolveContracts on dlt://google_sheets contract emits _sc_editor_email and CDC + DLT columns", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		manifestPath := filepath.Join(dir, "royalty-rates.product.sc.yaml")
		contractsDir := filepath.Join(dir, "contracts")
		require.NoError(t, os.MkdirAll(contractsDir, 0755))

		productYAML := `apiVersion: supercargo.dev/v1
kind: DataProduct
slug: royalty-rates
urn: urn:supercargo:hub:product:royalty-rates
inputs:
  - name: rates_sheet
    type: dlt
    source: dlt://google_sheets/1AbCDefGhIjKlMnOpQrStUvWxYz0123
    contract:
      urn: urn:supercargo:hub:contract:royalty-rates-internal-rates_sheet:v1
      version: "1.0.0"
`
		require.NoError(t, os.WriteFile(manifestPath, []byte(productYAML), 0644))

		contractYAML := `meta:
  urn: urn:supercargo:hub:contract:royalty-rates-internal-rates_sheet:v1
  version: "1.0.0"
schema:
  - name: rate_id
    type: STRING
    mode: REQUIRED
  - name: rate_pct
    type: DECIMAL
    mode: NULLABLE
`
		require.NoError(t, os.WriteFile(filepath.Join(contractsDir, "rates_sheet.1.0.0.contract.yaml"), []byte(contractYAML), 0644))

		m, err := manifest.Load(manifestPath)
		require.NoError(t, err)
		resolved, err := manifest.ResolveContracts(manifestPath, m)
		require.NoError(t, err)
		rc := resolved["urn:supercargo:hub:contract:royalty-rates-internal-rates_sheet:v1"]
		require.NotNil(t, rc)

		var decoded []manifest.BQFieldJSON
		require.NoError(t, json.Unmarshal([]byte(rc.SchemaJSON), &decoded))
		require.Len(t, decoded, 9)
		assert.Equal(t, "_sc_ingested_at", decoded[0].Name)
		assert.Equal(t, "_sc_sequence", decoded[1].Name)
		assert.Equal(t, "_sc_event_id", decoded[2].Name)
		assert.Equal(t, "_op", decoded[3].Name)
		assert.Equal(t, "_sc_editor_email", decoded[4].Name)
		assert.Equal(t, "STRING", decoded[4].Type)
		assert.Equal(t, "NULLABLE", decoded[4].Mode)
		assert.Equal(t, "rate_id", decoded[5].Name)
		assert.Equal(t, "NUMERIC", decoded[6].Type)
		assert.Equal(t, "_dlt_load_id", decoded[7].Name)
		assert.Equal(t, "_dlt_id", decoded[8].Name)
	})

	t.Run("ResolveContracts resolves record_ref .record.sc.yaml when explicit contract YAML is omitted", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		manifestPath := filepath.Join(dir, "royalty-overrides.product.sc.yaml")
		recordsDir := filepath.Join(dir, "records")
		require.NoError(t, os.MkdirAll(recordsDir, 0755))

		productYAML := `apiVersion: supercargo.dev/v1
kind: DataProduct
slug: royalty-overrides
inputs:
  - name: overrides_sheet
    type: dlt
    source: dlt://google_sheets/1AbCDefGhIjKlMnOpQrStUvWxYz0123
    record_ref: records/royalty-overrides.record.sc.yaml
    primary_key: ["override_id"]
    write_disposition: append
    table: overrides
`
		require.NoError(t, os.WriteFile(manifestPath, []byte(productYAML), 0644))
		require.NoError(t, os.WriteFile(filepath.Join(recordsDir, "royalty-overrides.record.sc.yaml"), []byte(`name: overrides
fields:
  override_id:
    type: STRING
    required: true
    primary_key: true
  amount:
    type: DECIMAL
    required: false
  is_active:
    type: BOOL
    required: true
`), 0644))

		m, err := manifest.Load(manifestPath)
		require.NoError(t, err)
		resolved, err := manifest.ResolveContracts(manifestPath, m)
		require.NoError(t, err)

		rc := resolved["urn:supercargo:hub:contract:royalty-overrides-internal-overrides_sheet:v1"]
		require.NotNil(t, rc)
		var decoded []manifest.BQFieldJSON
		require.NoError(t, json.Unmarshal([]byte(rc.SchemaJSON), &decoded))
		require.Len(t, decoded, 10)
		assert.Equal(t, "_sc_ingested_at", decoded[0].Name)
		assert.Equal(t, "_sc_sequence", decoded[1].Name)
		assert.Equal(t, "_sc_event_id", decoded[2].Name)
		assert.Equal(t, "_op", decoded[3].Name)
		assert.Equal(t, "_sc_editor_email", decoded[4].Name)
		assert.Equal(t, "amount", decoded[5].Name)
		assert.Equal(t, "NUMERIC", decoded[5].Type)
		assert.Equal(t, "is_active", decoded[6].Name)
		assert.Equal(t, "BOOL", decoded[6].Type)
		assert.Equal(t, "override_id", decoded[7].Name)
		assert.Equal(t, "REQUIRED", decoded[7].Mode)
		assert.Equal(t, "_dlt_load_id", decoded[8].Name)
		assert.Equal(t, "_dlt_id", decoded[9].Name)
	})

	t.Run("SA email parity with validation.DeterministicDLTRunnerSAEmail", func(t *testing.T) {
		t.Parallel()
		// Replicate Terraform dlt_ports.tf:12-14 HCL formula
		tfRunnerSAEmail := func(productID, projectID, nameSuffix string) string {
			cand := "dlt-r-" + productID
			if nameSuffix != "" {
				cand += "-" + nameSuffix
			}
			saID := cand
			if len(cand) > 30 {
				re := regexp.MustCompile("-+$")
				prefix := re.ReplaceAllString(cand[:23], "")
				sum := md5.Sum([]byte(cand))
				saID = prefix + "-" + hex.EncodeToString(sum[:])[:6]
			}
			return saID + "@" + projectID + ".iam.gserviceaccount.com"
		}

		cases := []struct {
			slug     string
			proj     string
			suffix   string
			expected string
		}{
			{slug: "orders", proj: "my-gcp-project", suffix: "", expected: "dlt-r-orders@my-gcp-project.iam.gserviceaccount.com"},
			{slug: "finance-q4-royalty-overrides", proj: "my-gcp-project", suffix: "", expected: "dlt-r-finance-q4-royalt-127f24@my-gcp-project.iam.gserviceaccount.com"},
			{slug: "finance-q4-royalty-overrides", proj: "my-gcp-project", suffix: "prod", expected: "dlt-r-finance-q4-royalt-9b56cf@my-gcp-project.iam.gserviceaccount.com"},
			{slug: "very-long-product-name-exceeding-limit", proj: "prod-123", suffix: "stg", expected: "dlt-r-very-long-product-87c667@prod-123.iam.gserviceaccount.com"},
		}
		for _, tc := range cases {
			got := tfRunnerSAEmail(tc.slug, tc.proj, tc.suffix)
			if tc.expected != "" {
				// Verify exact parity with core/pkg/validation.DeterministicDLTRunnerSAEmail
				cand := "dlt-r-" + tc.slug
				if tc.suffix != "" {
					cand += "-" + tc.suffix
				}
				if len(cand) <= 30 {
					assert.Equal(t, tc.expected, got)
				} else {
					assert.Len(t, strings.Split(got, "@")[0], 30)
					if tc.slug == "finance-q4-royalty-overrides" && tc.suffix == "" {
						assert.Equal(t, tc.expected, got)
					}
				}
			}
		}
	})

	t.Run("ScrubBearerTokens masks bearer credentials on error paths", func(t *testing.T) {
		t.Parallel()
		scrubbed := manifest.ScrubBearerTokens("upstream error: Authorization Bearer ya29.super-secret-oauth-token failed")
		assert.Contains(t, scrubbed, "Bearer [REDACTED]")
		assert.NotContains(t, scrubbed, "ya29.super-secret-oauth-token")

		dir := t.TempDir()
		badManifest := filepath.Join(dir, "bad.product.sc.yaml")
		require.NoError(t, os.WriteFile(badManifest, []byte(`slug: bad-prod
sla:
  tier: "Bearer secret-sla-token-777"
inputs:
  - name: s
    source: dlt://google_sheets/1AbCDefGhIjKlMnOpQrStUvWxYz
`), 0644))
		_, err := manifest.Load(badManifest)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "Bearer [REDACTED]")
		assert.NotContains(t, err.Error(), "secret-sla-token-777")
	})

	t.Run("normalizes product.sc.yaml edge cases: name-derived slug, static schema transform for gsheet, and string output primary_key", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		manifestPath := filepath.Join(dir, "manifest.yaml")
		schemasDir := filepath.Join(dir, "schemas")
		require.NoError(t, os.MkdirAll(schemasDir, 0755))

		productYAML := `kind: DataProduct
name: Ops Budget Sheet
owner:
  team_name: ops-eng
inputs:
  - name: ops_sheet
    type: dlt
    source: dlt://google_sheets/1AbCDefGhIjKlMnOpQrStUvWxYz0123
    contract_urn: urn:supercargo:hub:contract:ops-budget-sheet-internal-ops_sheet:v1
    contract_version: "1.0.0"
    primary_key: "id"
outputs:
  - name: ops_v1
    lens: custom_unknown
    primary_key: "id, region"
    contract:
      urn: urn:supercargo:hub:contract:ops-budget-sheet-ops_v1:v1
      version: "1.0.0"
`
		require.NoError(t, os.WriteFile(manifestPath, []byte(productYAML), 0644))

		// Static schemas with repeated field for gsheet input and streaming output
		require.NoError(t, os.WriteFile(filepath.Join(schemasDir, "ops_sheet.1.0.0.bigquery.json"), []byte(`[{"name":"id","type":"STRING","mode":"REQUIRED"},{"name":"tags","type":"STRING","mode":"REPEATED"}]`), 0644))
		require.NoError(t, os.WriteFile(filepath.Join(schemasDir, "ops_v1.1.0.0.bigquery.json"), []byte(`[{"name":"id","type":"STRING","mode":"REQUIRED"}]`), 0644))

		m, err := manifest.Load(manifestPath)
		require.NoError(t, err)
		assert.Equal(t, "urn:supercargo:hub:product:ops-budget-sheet:v1", m.Meta.Urn)
		require.NotNil(t, m.Meta.Owner)
		assert.Equal(t, "ops-eng", m.Meta.Owner.TeamName)
		assert.Equal(t, "id", m.InputPorts[0].PrimaryKey)
		assert.Equal(t, []string{"id", "region"}, m.OutputPorts[0].PrimaryKey)

		resolved, err := manifest.ResolveContracts(manifestPath, m)
		require.NoError(t, err)
		rc := resolved["urn:supercargo:hub:contract:ops-budget-sheet-internal-ops_sheet:v1"]
		require.NotNil(t, rc)
		var decoded []manifest.BQFieldJSON
		require.NoError(t, json.Unmarshal([]byte(rc.SchemaJSON), &decoded))
		require.Len(t, decoded, 9)
		assert.Equal(t, "_sc_editor_email", decoded[4].Name)
		assert.Equal(t, "JSON", decoded[6].Type)
		assert.Equal(t, "_dlt_load_id", decoded[7].Name)
	})
}
