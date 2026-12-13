package provider_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclparse"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func parseBootstrapHCLFile(t *testing.T, path string) (*hcl.File, *hclsyntax.Body) {
	t.Helper()
	parser := hclparse.NewParser()
	file, diags := parser.ParseHCLFile(path)
	require.False(t, diags.HasErrors(), "HCL parse errors in %s: %s", path, diags.Error())
	require.NotNil(t, file)
	body, ok := file.Body.(*hclsyntax.Body)
	require.True(t, ok, "expected *hclsyntax.Body for %s", path)
	return file, body
}

func findBootstrapBlock(body *hclsyntax.Body, blockType string, labels ...string) *hclsyntax.Block {
	for _, b := range body.Blocks {
		if b.Type != blockType {
			continue
		}
		if len(b.Labels) != len(labels) {
			continue
		}
		matched := true
		for i := range labels {
			if b.Labels[i] != labels[i] {
				matched = false
				break
			}
		}
		if matched {
			return b
		}
	}
	return nil
}

func bootstrapAttrExpr(file *hcl.File, body *hclsyntax.Body, name string) (string, bool) {
	attr, ok := body.Attributes[name]
	if !ok {
		return "", false
	}
	r := attr.Expr.Range()
	return strings.TrimSpace(string(file.Bytes[r.Start.Byte:r.End.Byte])), true
}

func bootstrapBlockSource(file *hcl.File, block *hclsyntax.Block) string {
	r := block.Range()
	return string(file.Bytes[r.Start.Byte:r.End.Byte])
}

func bootstrapLocalsMap(file *hcl.File, body *hclsyntax.Body) map[string]string {
	out := make(map[string]string)
	for _, b := range body.Blocks {
		if b.Type != "locals" {
			continue
		}
		for name, attr := range b.Body.Attributes {
			r := attr.Expr.Range()
			out[name] = strings.TrimSpace(string(file.Bytes[r.Start.Byte:r.End.Byte]))
		}
	}
	return out
}

func TestModules_Bootstrap_VaultToggle_AST(t *testing.T) {
	t.Parallel()

	t.Run("VariablesAndDefaults", func(t *testing.T) {
		t.Parallel()
		file, body := parseBootstrapHCLFile(t, "../../modules/vault/variables.tf")

		createBlock := findBootstrapBlock(body, "variable", "create_gateway_bindings")
		require.NotNil(t, createBlock, "modules/vault/variables.tf must declare variable create_gateway_bindings")
		typeExpr, ok := bootstrapAttrExpr(file, createBlock.Body, "type")
		require.True(t, ok)
		assert.Equal(t, "bool", typeExpr)
		defaultExpr, ok := bootstrapAttrExpr(file, createBlock.Body, "default")
		require.True(t, ok)
		assert.Equal(t, "true", defaultExpr)

		gwBlock := findBootstrapBlock(body, "variable", "gateway_service_account_email")
		require.NotNil(t, gwBlock, "modules/vault/variables.tf must declare variable gateway_service_account_email")
		gwDefault, ok := bootstrapAttrExpr(file, gwBlock.Body, "default")
		require.True(t, ok, "gateway_service_account_email must have a default value")
		assert.Equal(t, `""`, gwDefault)
	})

	t.Run("ConditionalGatewayBindingsAndEnvPreserved", func(t *testing.T) {
		t.Parallel()
		file, body := parseBootstrapHCLFile(t, "../../modules/vault/main.tf")

		for _, target := range []struct {
			resType string
			resName string
		}{
			{resType: "google_kms_crypto_key_iam_member", resName: "gateway_sa_binding"},
			{resType: "google_cloud_run_v2_service_iam_member", resName: "gateway_invoker"},
		} {
			blk := findBootstrapBlock(body, "resource", target.resType, target.resName)
			require.NotNil(t, blk, "missing resource %s.%s", target.resType, target.resName)

			countExpr, ok := bootstrapAttrExpr(file, blk.Body, "count")
			require.True(t, ok, "%s.%s must declare count", target.resType, target.resName)
			assert.Contains(t, countExpr, "var.create_gateway_bindings")
			assert.Contains(t, countExpr, `trimspace(var.gateway_service_account_email) != ""`)

			memberExpr, ok := bootstrapAttrExpr(file, blk.Body, "member")
			require.True(t, ok, "%s.%s must declare member", target.resType, target.resName)
			assert.Contains(t, memberExpr, "trimspace(var.gateway_service_account_email)")
		}

		vaultSvc := findBootstrapBlock(body, "resource", "google_cloud_run_v2_service", "vault")
		require.NotNil(t, vaultSvc)
		vaultSrc := bootstrapBlockSource(file, vaultSvc)
		assert.Contains(t, vaultSrc, `VAULT_AUTHORIZED_TOKENIZER_SA`)
		assert.Contains(t, vaultSrc, `var.authorized_tokenizer_sa != "" ? var.authorized_tokenizer_sa : var.gateway_service_account_email`)
	})
}

func TestModules_Bootstrap_Stage1Contracts_AST(t *testing.T) {
	t.Parallel()

	lockedInputs := map[string]string{
		"control_project_id":           "",
		"data_project_id":              `""`,
		"region":                       `"europe-west1"`,
		"github_repository":            "",
		"environment":                  `"dev"`,
		"starter_product_slug":         `"starter-orders"`,
		"supercargo_image_project_id":  `"supercargo-admin"`,
		"hub_image_tag":                `"latest"`,
		"vault_image_tag":              `"latest"`,
		"shovel_image_tag":             `"latest"`,
		"hub_oidc_audience":            `""`,
		"vault_oidc_audience":          `""`,
		"hub_ingress_type":             `"INGRESS_TRAFFIC_ALL"`,
		"vault_ingress_type":           `"INGRESS_TRAFFIC_ALL"`,
		"platform_trust_team":          `"platform-trust"`,
		"additional_hub_invokers":      `[]`,
		"additional_tokenizer_sas":     `[]`,
		"telemetry_identity_salt":      `""`,
		"bigquery_deletion_protection": `false`,
		"enable_monitoring":            `true`,
	}

	lockedOutputs := []string{
		"control_project_id",
		"data_project_id",
		"is_split_project",
		"region",
		"environment",
		"hub_url",
		"hub_service_name",
		"hub_oidc_audience",
		"vault_url",
		"vault_service_name",
		"vault_oidc_audience",
		"master_key_id",
		"wif_provider_name",
		"wif_service_account",
		"starter_gateway_sa_email",
		"vault_dataset_id",
		"token_mappings_table_id",
		"control_plane_topic",
	}

	t.Run("ZeroSupercargoProvidersInStage1", func(t *testing.T) {
		t.Parallel()
		for _, dir := range []string{"../../modules/bootstrap_platform", "../../examples/bootstrap/platform"} {
			entries, err := os.ReadDir(dir)
			require.NoError(t, err, "directory %s must exist", dir)
			for _, e := range entries {
				if e.IsDir() || !strings.HasSuffix(e.Name(), ".tf") {
					continue
				}
				file, body := parseBootstrapHCLFile(t, filepath.Join(dir, e.Name()))
				for _, b := range body.Blocks {
					if b.Type == "provider" && len(b.Labels) > 0 {
						assert.NotEqual(t, "supercargo", b.Labels[0], "Stage 1 %s/%s must not declare provider supercargo", dir, e.Name())
					}
					if b.Type == "terraform" {
						tfSrc := bootstrapBlockSource(file, b)
						assert.NotContains(t, tfSrc, "supercargo", "Stage 1 %s/%s terraform block must not require supercargo provider", dir, e.Name())
					}
				}
			}
		}
	})

	t.Run("ModuleLockedInputsAndOutputs", func(t *testing.T) {
		t.Parallel()
		varFile, varBody := parseBootstrapHCLFile(t, "../../modules/bootstrap_platform/variables.tf")

		declaredVars := make(map[string]*hclsyntax.Block)
		for _, b := range varBody.Blocks {
			if b.Type == "variable" && len(b.Labels) == 1 {
				declaredVars[b.Labels[0]] = b
			}
		}
		assert.Len(t, declaredVars, len(lockedInputs), "modules/bootstrap_platform/variables.tf must expose exact 20 locked inputs")

		for name, wantDefault := range lockedInputs {
			blk, ok := declaredVars[name]
			require.True(t, ok, "missing locked input %q", name)
			defExpr, hasDefault := bootstrapAttrExpr(varFile, blk.Body, "default")
			if wantDefault == "" {
				assert.False(t, hasDefault, "required input %q must not have a default", name)
			} else {
				require.True(t, hasDefault, "optional input %q must have a default", name)
				assert.Equal(t, wantDefault, defExpr, "unexpected default for %q", name)
			}
		}

		_, outBody := parseBootstrapHCLFile(t, "../../modules/bootstrap_platform/outputs.tf")
		declaredOutputs := make(map[string]bool)
		for _, b := range outBody.Blocks {
			if b.Type == "output" && len(b.Labels) == 1 {
				declaredOutputs[b.Labels[0]] = true
			}
		}
		assert.Len(t, declaredOutputs, len(lockedOutputs), "modules/bootstrap_platform/outputs.tf must expose exact 18 locked outputs")
		for _, name := range lockedOutputs {
			assert.True(t, declaredOutputs[name], "missing locked output %q", name)
		}
	})

	t.Run("ExampleLockedInputsOutputsAndBackend", func(t *testing.T) {
		t.Parallel()
		verFile, verBody := parseBootstrapHCLFile(t, "../../examples/bootstrap/platform/versions.tf")
		tfBlk := findBootstrapBlock(verBody, "terraform")
		require.NotNil(t, tfBlk)
		backendBlk := findBootstrapBlock(tfBlk.Body, "backend", "gcs")
		require.NotNil(t, backendBlk, "examples/bootstrap/platform/versions.tf must declare backend \"gcs\" {}")
		_ = verFile

		mainFile, mainBody := parseBootstrapHCLFile(t, "../../examples/bootstrap/platform/main.tf")
		modBlk := findBootstrapBlock(mainBody, "module", "bootstrap_platform")
		require.NotNil(t, modBlk, "examples/bootstrap/platform/main.tf must instantiate module bootstrap_platform")
		srcExpr, ok := bootstrapAttrExpr(mainFile, modBlk.Body, "source")
		require.True(t, ok)
		assert.Equal(t, `"../../../modules/bootstrap_platform"`, srcExpr)

		_, exOutBody := parseBootstrapHCLFile(t, "../../examples/bootstrap/platform/outputs.tf")
		exOutputs := make(map[string]bool)
		for _, b := range exOutBody.Blocks {
			if b.Type == "output" && len(b.Labels) == 1 {
				exOutputs[b.Labels[0]] = true
			}
		}
		for _, name := range lockedOutputs {
			assert.True(t, exOutputs[name], "examples/bootstrap/platform/outputs.tf missing output %q", name)
		}
	})
}

func TestModules_Bootstrap_Stage1Security_AST(t *testing.T) {
	t.Parallel()

	t.Run("SaltAndInvokerValidations", func(t *testing.T) {
		t.Parallel()
		varFile, varBody := parseBootstrapHCLFile(t, "../../modules/bootstrap_platform/variables.tf")

		saltBlk := findBootstrapBlock(varBody, "variable", "telemetry_identity_salt")
		require.NotNil(t, saltBlk)
		sensExpr, ok := bootstrapAttrExpr(varFile, saltBlk.Body, "sensitive")
		require.True(t, ok)
		assert.Equal(t, "true", sensExpr)
		saltSrc := bootstrapBlockSource(varFile, saltBlk)
		assert.Contains(t, saltSrc, "supercargo-default-salt")

		invokersBlk := findBootstrapBlock(varBody, "variable", "additional_hub_invokers")
		require.NotNil(t, invokersBlk)
		invokersSrc := bootstrapBlockSource(varFile, invokersBlk)
		assert.Contains(t, invokersSrc, "allUsers")
		assert.Contains(t, invokersSrc, "allAuthenticatedUsers")
	})

	t.Run("MainSecurityWiringAndIsolation", func(t *testing.T) {
		t.Parallel()
		mainFile, mainBody := parseBootstrapHCLFile(t, "../../modules/bootstrap_platform/main.tf")
		locals := bootstrapLocalsMap(mainFile, mainBody)

		// Non-prod random_password salt generation
		randBlk := findBootstrapBlock(mainBody, "resource", "random_password", "telemetry_identity_salt")
		require.NotNil(t, randBlk)
		randCount, ok := bootstrapAttrExpr(mainFile, randBlk.Body, "count")
		require.True(t, ok)
		assert.Contains(t, randCount, "!local.is_prod_env")
		assert.Contains(t, randCount, `trimspace(var.telemetry_identity_salt) == ""`)

		// Prod fail-closed lifecycle.precondition & WIF non-contamination on supercargo_vault dataset
		dsBlk := findBootstrapBlock(mainBody, "resource", "google_bigquery_dataset", "supercargo_vault")
		require.NotNil(t, dsBlk)
		dsSrc := bootstrapBlockSource(mainFile, dsBlk)
		assert.Contains(t, dsSrc, "precondition")
		assert.Contains(t, dsSrc, "is_prod_env")
		assert.Contains(t, dsSrc, "supercargo-default-salt")

		// token_mappings clustering and schema
		tblBlk := findBootstrapBlock(mainBody, "resource", "google_bigquery_table", "token_mappings")
		require.NotNil(t, tblBlk)
		clustExpr, ok := bootstrapAttrExpr(mainFile, tblBlk.Body, "clustering")
		require.True(t, ok)
		assert.Equal(t, `["token", "id_search_hash"]`, clustExpr)
		tblSrc := bootstrapBlockSource(mainFile, tblBlk)
		for _, field := range []string{"token", "ciphertext", "id_search_hash", "entity_urn", "created_at"} {
			assert.Contains(t, tblSrc, field)
		}

		// Hub and Vault symmetric OIDC + auth_enforce = true + ingress_type
		hubBlk := findBootstrapBlock(mainBody, "module", "hub")
		require.NotNil(t, hubBlk)
		hubAuth, ok := bootstrapAttrExpr(mainFile, hubBlk.Body, "auth_enforce")
		require.True(t, ok)
		assert.Equal(t, "true", hubAuth)
		hubAud, ok := bootstrapAttrExpr(mainFile, hubBlk.Body, "oidc_audience")
		require.True(t, ok)
		assert.Equal(t, "local.hub_oidc_audience", hubAud)
		hubCustomAud, ok := bootstrapAttrExpr(mainFile, hubBlk.Body, "custom_audiences")
		require.True(t, ok)
		assert.Equal(t, "[local.hub_oidc_audience]", hubCustomAud)
		hubTrust, ok := bootstrapAttrExpr(mainFile, hubBlk.Body, "platform_trust_team")
		require.True(t, ok)
		assert.Equal(t, "var.platform_trust_team", hubTrust)
		assert.NotContains(t, hubTrust, "wif_sa_email")

		vaultBlk := findBootstrapBlock(mainBody, "module", "vault")
		require.NotNil(t, vaultBlk)
		vaultAuth, ok := bootstrapAttrExpr(mainFile, vaultBlk.Body, "auth_enforce")
		require.True(t, ok)
		assert.Equal(t, "true", vaultAuth)
		vaultAud, ok := bootstrapAttrExpr(mainFile, vaultBlk.Body, "oidc_audience")
		require.True(t, ok)
		assert.Equal(t, "local.vault_oidc_audience", vaultAud)
		vaultCustomAud, ok := bootstrapAttrExpr(mainFile, vaultBlk.Body, "custom_audiences")
		require.True(t, ok)
		assert.Equal(t, "[local.vault_oidc_audience]", vaultCustomAud)
		vaultToggle, ok := bootstrapAttrExpr(mainFile, vaultBlk.Body, "create_gateway_bindings")
		require.True(t, ok)
		assert.Equal(t, "false", vaultToggle)
		vaultInvokers, ok := bootstrapAttrExpr(mainFile, vaultBlk.Body, "authorized_invokers")
		require.True(t, ok)
		assert.Equal(t, "[]", vaultInvokers)

		// WIF SA never added to vault_authorized_tokenizer_sa or KMS encrypter/decrypter
		assert.NotContains(t, locals["vault_authorized_tokenizer_sa"], "wif_sa_email")
		for _, b := range mainBody.Blocks {
			if b.Type == "resource" && len(b.Labels) >= 1 && b.Labels[0] == "google_kms_crypto_key_iam_member" {
				src := bootstrapBlockSource(mainFile, b)
				if strings.Contains(src, "wif_sa_email") {
					roleExpr, _ := bootstrapAttrExpr(mainFile, b.Body, "role")
					assert.Equal(t, `"roles/cloudkms.admin"`, roleExpr, "WIF SA KMS binding must only grant roles/cloudkms.admin")
					assert.NotContains(t, roleExpr, "cryptoKeyEncrypterDecrypter")
				}
			}
		}
	})
}

func TestModules_Bootstrap_Stage1Topology_AST(t *testing.T) {
	t.Parallel()

	mainFile, mainBody := parseBootstrapHCLFile(t, "../../modules/bootstrap_platform/main.tf")
	locals := bootstrapLocalsMap(mainFile, mainBody)

	assert.Contains(t, locals["resolved_data_project_id"], "var.data_project_id")
	assert.Contains(t, locals["resolved_data_project_id"], "var.control_project_id")
	assert.Equal(t, "local.resolved_data_project_id != var.control_project_id", locals["is_split_project"])
	assert.Equal(t, "toset(distinct([var.control_project_id, local.resolved_data_project_id]))", locals["wif_target_projects"])

	splitAPIs := findBootstrapBlock(mainBody, "resource", "google_project_service", "split_data_project_apis")
	require.NotNil(t, splitAPIs)
	splitAPIsForEach, ok := bootstrapAttrExpr(mainFile, splitAPIs.Body, "for_each")
	require.True(t, ok)
	assert.Contains(t, splitAPIsForEach, "local.is_split_project")
	splitAPIsProj, ok := bootstrapAttrExpr(mainFile, splitAPIs.Body, "project")
	require.True(t, ok)
	assert.Equal(t, "local.resolved_data_project_id", splitAPIsProj)

	splitIAM := findBootstrapBlock(mainBody, "resource", "google_project_iam_member", "split_hub_dataplex_lineage_iam")
	require.NotNil(t, splitIAM)
	splitIAMForEach, ok := bootstrapAttrExpr(mainFile, splitIAM.Body, "for_each")
	require.True(t, ok)
	assert.Contains(t, splitIAMForEach, "local.is_split_project")
	splitIAMProj, ok := bootstrapAttrExpr(mainFile, splitIAM.Body, "project")
	require.True(t, ok)
	assert.Equal(t, "local.resolved_data_project_id", splitIAMProj)

	wifIAM := findBootstrapBlock(mainBody, "resource", "google_project_iam_member", "wif_project_roles")
	require.NotNil(t, wifIAM)
	wifForEach, ok := bootstrapAttrExpr(mainFile, wifIAM.Body, "for_each")
	require.True(t, ok)
	assert.Equal(t, "local.wif_project_role_bindings", wifForEach)
	assert.Contains(t, locals["wif_project_role_bindings"], "local.wif_target_projects")

	outFile, outBody := parseBootstrapHCLFile(t, "../../modules/bootstrap_platform/outputs.tf")
	dataOut := findBootstrapBlock(outBody, "output", "data_project_id")
	require.NotNil(t, dataOut)
	dataVal, _ := bootstrapAttrExpr(outFile, dataOut.Body, "value")
	assert.Equal(t, "local.resolved_data_project_id", dataVal)

	splitOut := findBootstrapBlock(outBody, "output", "is_split_project")
	require.NotNil(t, splitOut)
	splitVal, _ := bootstrapAttrExpr(outFile, splitOut.Body, "value")
	assert.Equal(t, "local.is_split_project", splitVal)
}
