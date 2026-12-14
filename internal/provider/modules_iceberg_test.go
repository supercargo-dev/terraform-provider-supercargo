package provider

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/hashicorp/hcl/v2/hclparse"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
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
