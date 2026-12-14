package provider

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclparse"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/zclconf/go-cty/cty"
	"github.com/zclconf/go-cty/cty/function"
	"github.com/zclconf/go-cty/cty/function/stdlib"
)

func TestModules_DataProduct_IcebergSlice1(t *testing.T) {
	t.Parallel()

	dpDir := filepath.Join("..", "..", "modules", "data_product")

	t.Run("variables.tf declares manage_iceberg_buckets, manage_iceberg_connections, and iceberg_archived_retention_days", func(t *testing.T) {
		t.Parallel()
		parser := hclparse.NewParser()
		varsFile, diags := parser.ParseHCLFile(filepath.Join(dpDir, "variables.tf"))
		require.False(t, diags.HasErrors(), "failed parsing variables.tf: %v", diags)
		varsBody := varsFile.Body.(*hclsyntax.Body)

		varsByName := make(map[string]*hclsyntax.Block)
		for _, block := range varsBody.Blocks {
			if block.Type == "variable" && len(block.Labels) == 1 {
				varsByName[block.Labels[0]] = block
			}
		}

		for _, v := range []string{"manage_iceberg_buckets", "manage_iceberg_connections", "iceberg_archived_retention_days"} {
			require.Contains(t, varsByName, v, "variables.tf missing %s", v)
		}
		assert.Equal(t, "true", exprToString(varsFile.Bytes, varsByName["manage_iceberg_buckets"].Body.Attributes["default"].Expr))
		assert.Equal(t, "true", exprToString(varsFile.Bytes, varsByName["manage_iceberg_connections"].Body.Attributes["default"].Expr))
		assert.Equal(t, "30", exprToString(varsFile.Bytes, varsByName["iceberg_archived_retention_days"].Body.Attributes["default"].Expr))
		require.NotEmpty(t, varsByName["iceberg_archived_retention_days"].Body.Blocks, "iceberg_archived_retention_days must define validation")
		retCond := exprToString(varsFile.Bytes, varsByName["iceberg_archived_retention_days"].Body.Blocks[0].Body.Attributes["condition"].Expr)
		assert.Contains(t, retCond, ">= 1")
		assert.Contains(t, retCond, "floor(")
	})

	t.Run("iceberg.tf provisions compaction-safe bucket, connection with preconditions, bucket-scoped IAM, and direct iceberg output tables", func(t *testing.T) {
		t.Parallel()
		parser := hclparse.NewParser()
		icebergPath := filepath.Join(dpDir, "iceberg.tf")
		_, err := os.Stat(icebergPath)
		require.NoError(t, err, "modules/data_product/iceberg.tf must exist")

		iceFile, diags := parser.ParseHCLFile(icebergPath)
		require.False(t, diags.HasErrors(), "failed parsing iceberg.tf: %v", diags)
		iceBody := iceFile.Body.(*hclsyntax.Body)

		locals := make(map[string]string)
		resources := make(map[string]*hclsyntax.Block)
		for _, block := range iceBody.Blocks {
			switch block.Type {
			case "locals":
				for k, attr := range block.Body.Attributes {
					locals[k] = exprToString(iceFile.Bytes, attr.Expr)
				}
			case "resource":
				if len(block.Labels) == 2 {
					assert.NotEqual(t, "google_project_iam_member", block.Labels[0], "iceberg.tf must never declare project-level IAM")
					resources[block.Labels[0]+"."+block.Labels[1]] = block
				}
			}
		}

		for _, lname := range []string{"iceberg_ports", "iceberg_buckets", "iceberg_connections", "iceberg_bucket_connection_pairs", "iceberg_output_tables"} {
			assert.Contains(t, locals, lname, "iceberg.tf missing local.%s", lname)
		}

		bucketBlock := resources["google_storage_bucket.iceberg"]
		require.NotNil(t, bucketBlock, "google_storage_bucket.iceberg must be declared")
		assert.Contains(t, exprToString(iceFile.Bytes, bucketBlock.Body.Attributes["for_each"].Expr), "var.manage_iceberg_buckets")
		assert.Equal(t, "true", exprToString(iceFile.Bytes, bucketBlock.Body.Attributes["uniform_bucket_level_access"].Expr))
		assert.Contains(t, exprToString(iceFile.Bytes, bucketBlock.Body.Attributes["public_access_prevention"].Expr), "enforced")
		assert.Equal(t, "false", exprToString(iceFile.Bytes, bucketBlock.Body.Attributes["force_destroy"].Expr))
		assert.Equal(t, "local.finops_labels", exprToString(iceFile.Bytes, bucketBlock.Body.Attributes["labels"].Expr))

		var hasVersioning, hasArchivedRule bool
		for _, sub := range bucketBlock.Body.Blocks {
			if sub.Type == "versioning" {
				hasVersioning = true
				assert.Equal(t, "true", exprToString(iceFile.Bytes, sub.Body.Attributes["enabled"].Expr))
			}
			if sub.Type == "lifecycle_rule" {
				hasArchivedRule = true
				var condBlock *hclsyntax.Block
				for _, inner := range sub.Body.Blocks {
					if inner.Type == "condition" {
						condBlock = inner
					}
				}
				require.NotNil(t, condBlock)
				assert.Contains(t, exprToString(iceFile.Bytes, condBlock.Body.Attributes["with_state"].Expr), "ARCHIVED")
				assert.NotContains(t, exprToString(iceFile.Bytes, condBlock.Body.Attributes["with_state"].Expr), "LIVE")
				assert.Contains(t, exprToString(iceFile.Bytes, condBlock.Body.Attributes["age"].Expr), "var.iceberg_archived_retention_days")
				assert.Equal(t, "5", exprToString(iceFile.Bytes, condBlock.Body.Attributes["num_newer_versions"].Expr))
			}
		}
		assert.True(t, hasVersioning, "google_storage_bucket.iceberg must enable versioning")
		assert.True(t, hasArchivedRule, "google_storage_bucket.iceberg must define ARCHIVED-only lifecycle_rule")

		connBlock := resources["google_bigquery_connection.iceberg"]
		require.NotNil(t, connBlock, "google_bigquery_connection.iceberg must be declared")
		assert.Contains(t, exprToString(iceFile.Bytes, connBlock.Body.Attributes["for_each"].Expr), "var.manage_iceberg_connections")
		var hasCloudResource, hasProjPrecond, hasLocPrecond bool
		for _, sub := range connBlock.Body.Blocks {
			if sub.Type == "cloud_resource" {
				hasCloudResource = true
			}
			if sub.Type == "lifecycle" {
				for _, pre := range sub.Body.Blocks {
					if pre.Type == "precondition" {
						cond := exprToString(iceFile.Bytes, pre.Body.Attributes["condition"].Expr)
						if assert.NotEmpty(t, cond) {
							if cond == "each.value.connection_project == var.project_id" {
								hasProjPrecond = true
							}
							if cond == "each.value.connection_location == var.region" {
								hasLocPrecond = true
							}
						}
					}
				}
			}
		}
		assert.True(t, hasCloudResource, "google_bigquery_connection.iceberg must declare cloud_resource {}")
		assert.True(t, hasProjPrecond, "google_bigquery_connection.iceberg must fail closed when connection_project != var.project_id")
		assert.True(t, hasLocPrecond, "google_bigquery_connection.iceberg must fail closed when connection_location != var.region")

		iamBlock := resources["google_storage_bucket_iam_member.iceberg_connection_storage"]
		require.NotNil(t, iamBlock, "google_storage_bucket_iam_member.iceberg_connection_storage must be declared")
		assert.Contains(t, exprToString(iceFile.Bytes, iamBlock.Body.Attributes["role"].Expr), "roles/storage.objectAdmin")
		assert.Contains(t, exprToString(iceFile.Bytes, iamBlock.Body.Attributes["for_each"].Expr), "var.manage_iceberg_connections")

		outTblBlock := resources["google_bigquery_table.iceberg_output_tables"]
		require.NotNil(t, outTblBlock, "google_bigquery_table.iceberg_output_tables must be declared")
		assert.Contains(t, exprToString(iceFile.Bytes, outTblBlock.Body.Attributes["dataset_id"].Expr), "google_bigquery_dataset.public.dataset_id")
		assert.Contains(t, exprToString(iceFile.Bytes, outTblBlock.Body.Attributes["schema"].Expr), "each.value.schema_json")
		assert.Contains(t, exprToString(iceFile.Bytes, outTblBlock.Body.Attributes["deletion_protection"].Expr), "var.bigquery_deletion_protection")
		assert.Equal(t, "local.finops_labels", exprToString(iceFile.Bytes, outTblBlock.Body.Attributes["labels"].Expr))
		var hasBigLake bool
		for _, sub := range outTblBlock.Body.Blocks {
			if sub.Type == "biglake_configuration" {
				hasBigLake = true
				assert.Contains(t, exprToString(iceFile.Bytes, sub.Body.Attributes["file_format"].Expr), "PARQUET")
				assert.Contains(t, exprToString(iceFile.Bytes, sub.Body.Attributes["table_format"].Expr), "ICEBERG")
			}
		}
		assert.True(t, hasBigLake, "iceberg_output_tables must configure biglake_configuration")
	})

	t.Run("main.tf inputs table adds dynamic biglake_configuration and outputs remains Authorized Views", func(t *testing.T) {
		t.Parallel()
		parser := hclparse.NewParser()
		mainFile, diags := parser.ParseHCLFile(filepath.Join(dpDir, "main.tf"))
		require.False(t, diags.HasErrors(), "failed parsing main.tf: %v", diags)
		mainBody := mainFile.Body.(*hclsyntax.Body)

		var inputsBlock, outputsBlock *hclsyntax.Block
		for _, block := range mainBody.Blocks {
			if block.Type == "resource" && len(block.Labels) == 2 && block.Labels[0] == "google_bigquery_table" {
				switch block.Labels[1] {
				case "inputs":
					inputsBlock = block
				case "outputs":
					outputsBlock = block
				}
			}
		}
		require.NotNil(t, inputsBlock)
		require.NotNil(t, outputsBlock)

		var hasDynBigLake bool
		for _, sub := range inputsBlock.Body.Blocks {
			if sub.Type == "dynamic" && len(sub.Labels) == 1 && sub.Labels[0] == "biglake_configuration" {
				hasDynBigLake = true
				assert.Contains(t, exprToString(mainFile.Bytes, sub.Body.Attributes["for_each"].Expr), `"iceberg"`)
			}
		}
		assert.True(t, hasDynBigLake, "google_bigquery_table.inputs must include dynamic biglake_configuration")
		require.Contains(t, inputsBlock.Body.Attributes, "depends_on")
		depStr := exprToString(mainFile.Bytes, inputsBlock.Body.Attributes["depends_on"].Expr)
		assert.Contains(t, depStr, "google_storage_bucket.iceberg")
		assert.Contains(t, depStr, "google_storage_bucket_iam_member.iceberg_connection_storage")

		assert.NotContains(t, outputsBlock.Body.Attributes, "schema", "google_bigquery_table.outputs must remain Authorized Views without schema")
	})

	t.Run("outputs.tf exports additive Iceberg outputs", func(t *testing.T) {
		t.Parallel()
		parser := hclparse.NewParser()
		outFile, diags := parser.ParseHCLFile(filepath.Join(dpDir, "outputs.tf"))
		require.False(t, diags.HasErrors(), "failed parsing outputs.tf: %v", diags)
		outBody := outFile.Body.(*hclsyntax.Body)

		outputs := make(map[string]string)
		for _, block := range outBody.Blocks {
			if block.Type == "output" && len(block.Labels) == 1 {
				outputs[block.Labels[0]] = exprToString(outFile.Bytes, block.Body.Attributes["value"].Expr)
			}
		}
		for _, name := range []string{"iceberg_bucket_names", "iceberg_connection_ids", "iceberg_connection_service_accounts", "iceberg_table_ids"} {
			assert.Contains(t, outputs, name, "outputs.tf missing %s", name)
		}
		assert.Contains(t, outputs["iceberg_table_ids"], "google_bigquery_table.iceberg_output_tables")
	})
}

func TestModules_DataProduct_Iceberg_4CellBrownfieldMatrix(t *testing.T) {
	t.Parallel()

	dpDir := filepath.Join("..", "..", "modules", "data_product")

	t.Run("versions.tf pins hashicorp/google >= 6.13.0 and README documents Iceberg contract", func(t *testing.T) {
		t.Parallel()
		parser := hclparse.NewParser()
		versionsFile, diags := parser.ParseHCLFile(filepath.Join(dpDir, "versions.tf"))
		require.False(t, diags.HasErrors(), "failed parsing versions.tf: %v", diags)
		assert.Contains(t, string(versionsFile.Bytes), ">= 6.13.0")

		readmeBytes, err := os.ReadFile(filepath.Join(dpDir, "README.md"))
		require.NoError(t, err)
		readme := string(readmeBytes)
		assert.Contains(t, readme, ">= 6.13.0")
		for _, tok := range []string{
			"manage_iceberg_buckets",
			"manage_iceberg_connections",
			"iceberg_archived_retention_days",
			"iceberg_bucket_names",
			"iceberg_connection_ids",
			"iceberg_connection_service_accounts",
			"iceberg_table_ids",
		} {
			assert.Contains(t, readme, tok, "README.md missing %s", tok)
		}
	})

	t.Run("zero google_project_iam_member for Iceberg across all data_product terraform files", func(t *testing.T) {
		t.Parallel()
		parser := hclparse.NewParser()
		tfFiles, err := filepath.Glob(filepath.Join(dpDir, "*.tf"))
		require.NoError(t, err)
		for _, tfPath := range tfFiles {
			f, diags := parser.ParseHCLFile(tfPath)
			require.False(t, diags.HasErrors(), "failed parsing %s: %v", tfPath, diags)
			body := f.Body.(*hclsyntax.Body)
			isIcebergFile := filepath.Base(tfPath) == "iceberg.tf"
			for _, block := range body.Blocks {
				if block.Type == "resource" && len(block.Labels) >= 1 && block.Labels[0] == "google_project_iam_member" {
					assert.False(t, isIcebergFile, "project-level IAM prohibited in iceberg.tf")
					if roleAttr, ok := block.Body.Attributes["role"]; ok {
						assert.NotContains(t, exprToString(f.Bytes, roleAttr.Expr), "storage.objectAdmin", "Iceberg storage IAM must be bucket-scoped in %s", tfPath)
					}
					if memberAttr, ok := block.Body.Attributes["member"]; ok {
						assert.NotContains(t, exprToString(f.Bytes, memberAttr.Expr), "google_bigquery_connection.iceberg", "Iceberg connection IAM must be bucket-scoped in %s", tfPath)
					}
				}
			}
		}
	})

	tryFunc := function.New(&function.Spec{
		VarParam: &function.Parameter{Name: "expressions", Type: cty.DynamicPseudoType, AllowNull: true},
		Type: func(args []cty.Value) (cty.Type, error) {
			if len(args) > 0 {
				return args[0].Type(), nil
			}
			return cty.DynamicPseudoType, nil
		},
		Impl: func(args []cty.Value, retType cty.Type) (cty.Value, error) {
			if len(args) == 0 {
				return cty.NullVal(cty.DynamicPseudoType), nil
			}
			return args[0], nil
		},
	})

	evalIcebergCell := func(t *testing.T, manageBuckets, manageConnections, nativeOnly bool) {
		t.Helper()
		parser := hclparse.NewParser()
		iceFile, diags := parser.ParseHCLFile(filepath.Join(dpDir, "iceberg.tf"))
		require.False(t, diags.HasErrors(), "failed parsing iceberg.tf: %v", diags)
		iceBody := iceFile.Body.(*hclsyntax.Body)

		mainFile, diags := parser.ParseHCLFile(filepath.Join(dpDir, "main.tf"))
		require.False(t, diags.HasErrors(), "failed parsing main.tf: %v", diags)
		mainBody := mainFile.Body.(*hclsyntax.Body)

		outFile, diags := parser.ParseHCLFile(filepath.Join(dpDir, "outputs.tf"))
		require.False(t, diags.HasErrors(), "failed parsing outputs.tf: %v", diags)
		outBody := outFile.Body.(*hclsyntax.Body)

		var inputsMap, outputsMap cty.Value
		if nativeOnly {
			inputsMap = cty.MapVal(map[string]cty.Value{
				"urn:native:in1": cty.ObjectVal(map[string]cty.Value{
					"name":                cty.StringVal("raw_in"),
					"storage_format":      cty.StringVal("native"),
					"connection_id":       cty.StringVal(""),
					"connection_short_id": cty.StringVal(""),
					"connection_project":  cty.StringVal(""),
					"connection_location": cty.StringVal(""),
					"storage_uri":         cty.StringVal(""),
					"iceberg_bucket":      cty.StringVal(""),
				}),
			})
			outputsMap = cty.MapVal(map[string]cty.Value{
				"urn:native:out1": cty.ObjectVal(map[string]cty.Value{
					"name":                cty.StringVal("public_view"),
					"materialization":     cty.StringVal("view"),
					"storage_format":      cty.StringVal("native"),
					"connection_id":       cty.StringVal(""),
					"connection_short_id": cty.StringVal(""),
					"connection_project":  cty.StringVal(""),
					"connection_location": cty.StringVal(""),
					"storage_uri":         cty.StringVal(""),
					"iceberg_bucket":      cty.StringVal(""),
					"schema_json":         cty.StringVal(""),
				}),
			})
		} else {
			inputsMap = cty.MapVal(map[string]cty.Value{
				"urn:ice:in1": cty.ObjectVal(map[string]cty.Value{
					"name":                cty.StringVal("orders_raw"),
					"storage_format":      cty.StringVal("iceberg"),
					"connection_id":       cty.StringVal("projects/p1/locations/europe-west1/connections/conn1"),
					"connection_short_id": cty.StringVal("conn1"),
					"connection_project":  cty.StringVal("p1"),
					"connection_location": cty.StringVal("europe-west1"),
					"storage_uri":         cty.StringVal("gs://lake-bucket/orders_raw"),
					"iceberg_bucket":      cty.StringVal("lake-bucket"),
				}),
			})
			outputsMap = cty.MapVal(map[string]cty.Value{
				"urn:ice:view1": cty.ObjectVal(map[string]cty.Value{
					"name":                cty.StringVal("orders_replica"),
					"materialization":     cty.StringVal("view"),
					"storage_format":      cty.StringVal("iceberg"),
					"connection_id":       cty.StringVal("projects/p1/locations/europe-west1/connections/conn1"),
					"connection_short_id": cty.StringVal("conn1"),
					"connection_project":  cty.StringVal("p1"),
					"connection_location": cty.StringVal("europe-west1"),
					"storage_uri":         cty.StringVal("gs://lake-bucket/orders_raw"),
					"iceberg_bucket":      cty.StringVal("lake-bucket"),
					"schema_json":         cty.StringVal(""),
				}),
				"urn:ice:direct1": cty.ObjectVal(map[string]cty.Value{
					"name":                cty.StringVal("orders_mart"),
					"materialization":     cty.StringVal("table"),
					"storage_format":      cty.StringVal("iceberg"),
					"connection_id":       cty.StringVal("projects/p1/locations/europe-west1/connections/conn1"),
					"connection_short_id": cty.StringVal("conn1"),
					"connection_project":  cty.StringVal("p1"),
					"connection_location": cty.StringVal("europe-west1"),
					"storage_uri":         cty.StringVal("gs://mart-bucket/orders_mart"),
					"iceberg_bucket":      cty.StringVal("mart-bucket"),
					"schema_json":         cty.StringVal(`[{"name":"id","type":"STRING"}]`),
				}),
			})
		}

		ctx := &hcl.EvalContext{
			Variables: map[string]cty.Value{
				"var": cty.ObjectVal(map[string]cty.Value{
					"project_id":                      cty.StringVal("p1"),
					"region":                          cty.StringVal("europe-west1"),
					"manage_iceberg_buckets":          cty.BoolVal(manageBuckets),
					"manage_iceberg_connections":      cty.BoolVal(manageConnections),
					"iceberg_archived_retention_days": cty.NumberIntVal(30),
				}),
				"data": cty.ObjectVal(map[string]cty.Value{
					"supercargo_data_product": cty.ObjectVal(map[string]cty.Value{
						"this": cty.ObjectVal(map[string]cty.Value{
							"inputs":  inputsMap,
							"outputs": outputsMap,
						}),
					}),
				}),
			},
			Functions: map[string]function.Function{
				"lookup":    stdlib.LookupFunc,
				"merge":     stdlib.MergeFunc,
				"trimspace": stdlib.TrimSpaceFunc,
				"try":       tryFunc,
			},
		}

		localsVal := map[string]cty.Value{
			"internal_input_tables": inputsMap,
		}
		ctx.Variables["local"] = cty.ObjectVal(localsVal)

		for _, block := range iceBody.Blocks {
			if block.Type != "locals" {
				continue
			}
			for _, name := range []string{
				"iceberg_input_ports",
				"iceberg_output_tables",
				"iceberg_ports",
				"iceberg_buckets",
				"iceberg_connections",
				"iceberg_bucket_connection_pairs",
			} {
				attr, ok := block.Body.Attributes[name]
				require.True(t, ok, "missing local.%s", name)
				val, evalDiags := attr.Expr.Value(ctx)
				require.False(t, evalDiags.HasErrors(), "failed evaluating local.%s: %v", name, evalDiags)
				localsVal[name] = val
				ctx.Variables["local"] = cty.ObjectVal(localsVal)
			}
		}

		resources := make(map[string]*hclsyntax.Block)
		for _, block := range iceBody.Blocks {
			if block.Type == "resource" && len(block.Labels) == 2 {
				resources[block.Labels[0]+"."+block.Labels[1]] = block
			}
		}

		bucketForEach, bDiags := resources["google_storage_bucket.iceberg"].Body.Attributes["for_each"].Expr.Value(ctx)
		require.False(t, bDiags.HasErrors(), "bucket for_each eval error: %v", bDiags)
		connForEach, cDiags := resources["google_bigquery_connection.iceberg"].Body.Attributes["for_each"].Expr.Value(ctx)
		require.False(t, cDiags.HasErrors(), "connection for_each eval error: %v", cDiags)
		iamForEach, iDiags := resources["google_storage_bucket_iam_member.iceberg_connection_storage"].Body.Attributes["for_each"].Expr.Value(ctx)
		require.False(t, iDiags.HasErrors(), "iam for_each eval error: %v", iDiags)
		outTblForEach, oDiags := resources["google_bigquery_table.iceberg_output_tables"].Body.Attributes["for_each"].Expr.Value(ctx)
		require.False(t, oDiags.HasErrors(), "iceberg_output_tables for_each eval error: %v", oDiags)

		if nativeOnly {
			assert.Equal(t, 0, bucketForEach.LengthInt())
			assert.Equal(t, 0, connForEach.LengthInt())
			assert.Equal(t, 0, iamForEach.LengthInt())
			assert.Equal(t, 0, outTblForEach.LengthInt())
			return
		}

		if manageBuckets {
			assert.Equal(t, 2, bucketForEach.LengthInt(), "expected 2 managed buckets for lake-bucket and mart-bucket")
		} else {
			assert.Equal(t, 0, bucketForEach.LengthInt(), "expected 0 managed buckets in brownfield bucket mode")
		}

		if manageConnections {
			assert.Equal(t, 1, connForEach.LengthInt(), "expected 1 managed connection")
			assert.Equal(t, 2, iamForEach.LengthInt(), "expected 2 bucket-scoped IAM bindings")
		} else {
			assert.Equal(t, 0, connForEach.LengthInt(), "expected 0 managed connections in brownfield connection mode")
			assert.Equal(t, 0, iamForEach.LengthInt(), "expected 0 managed bucket IAM bindings in brownfield connection mode")
		}
		assert.Equal(t, 1, outTblForEach.LengthInt(), "expected only direct TABLE output in iceberg_output_tables, never Authorized View")

		// Verify brownfield bucket IAM expression points to each.value.bucket when manage_iceberg_buckets == false.
		iamBucketAttr := resources["google_storage_bucket_iam_member.iceberg_connection_storage"].Body.Attributes["bucket"]
		assert.Contains(t, exprToString(iceFile.Bytes, iamBucketAttr.Expr), "var.manage_iceberg_buckets ? google_storage_bucket.iceberg[each.value.bucket].name : each.value.bucket")

		// Verify BigLake connection_id falls back to canonical each.value.connection_id when manage_iceberg_connections == false.
		for _, tblSub := range resources["google_bigquery_table.iceberg_output_tables"].Body.Blocks {
			if tblSub.Type == "biglake_configuration" {
				connExpr := exprToString(iceFile.Bytes, tblSub.Body.Attributes["connection_id"].Expr)
				assert.Contains(t, connExpr, "var.manage_iceberg_connections ? google_bigquery_connection.iceberg[each.value.connection_id].name : each.value.connection_id")
			}
		}

		// Verify main.tf inputs dynamic biglake_configuration evaluates to 1 element for iceberg input.
		for _, block := range mainBody.Blocks {
			if block.Type == "resource" && len(block.Labels) == 2 && block.Labels[0] == "google_bigquery_table" && block.Labels[1] == "inputs" {
				for _, sub := range block.Body.Blocks {
					if sub.Type == "dynamic" && len(sub.Labels) == 1 && sub.Labels[0] == "biglake_configuration" {
						ctx.Variables["each"] = cty.ObjectVal(map[string]cty.Value{
							"value": inputsMap.Index(cty.StringVal("urn:ice:in1")),
						})
						dynVal, dDiags := sub.Body.Attributes["for_each"].Expr.Value(ctx)
						require.False(t, dDiags.HasErrors())
						assert.Equal(t, 1, dynVal.LengthInt())
					}
				}
			}
		}

		// Verify outputs.tf iceberg_connection_service_accounts evaluates to {} when manage_iceberg_connections == false.
		if !manageConnections {
			ctx.Variables["google_bigquery_connection"] = cty.ObjectVal(map[string]cty.Value{
				"iceberg": cty.EmptyObjectVal,
			})
			for _, block := range outBody.Blocks {
				if block.Type == "output" && len(block.Labels) == 1 && block.Labels[0] == "iceberg_connection_service_accounts" {
					saOut, saDiags := block.Body.Attributes["value"].Expr.Value(ctx)
					require.False(t, saDiags.HasErrors())
					assert.Equal(t, 0, saOut.LengthInt())
				}
			}
		}
	}

	t.Run("cell manage_buckets=true manage_connections=true", func(t *testing.T) {
		t.Parallel()
		evalIcebergCell(t, true, true, false)
	})
	t.Run("cell manage_buckets=false manage_connections=true", func(t *testing.T) {
		t.Parallel()
		evalIcebergCell(t, false, true, false)
	})
	t.Run("cell manage_buckets=true manage_connections=false", func(t *testing.T) {
		t.Parallel()
		evalIcebergCell(t, true, false, false)
	})
	t.Run("cell manage_buckets=false manage_connections=false", func(t *testing.T) {
		t.Parallel()
		evalIcebergCell(t, false, false, false)
	})
	t.Run("native product zero-drift", func(t *testing.T) {
		t.Parallel()
		evalIcebergCell(t, true, true, true)
	})
}
