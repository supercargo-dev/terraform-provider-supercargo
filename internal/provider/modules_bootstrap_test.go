package provider

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclparse"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	hubv1 "github.com/supercargo-dev/core/gen/go/hub/v1"
	platformv1 "github.com/supercargo-dev/core/gen/go/platform/v1"
	"github.com/supercargo-dev/terraform-provider-supercargo/internal/manifest"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"gopkg.in/yaml.v3"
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
		gwNullable, ok := bootstrapAttrExpr(file, gwBlock.Body, "nullable")
		require.True(t, ok, "gateway_service_account_email must set nullable = false")
		assert.Equal(t, "false", gwNullable)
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

		repoBlk := findBootstrapBlock(varBody, "variable", "github_repository")
		require.NotNil(t, repoBlk)
		repoSrc := bootstrapBlockSource(varFile, repoBlk)
		assert.Contains(t, repoSrc, `^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)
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
		assert.Contains(t, dsSrc, `lower(trimprefix(trimspace(var.platform_trust_team), "serviceAccount:"))`)
		assert.Contains(t, dsSrc, `lower(trimprefix(trimspace(sa), "serviceAccount:"))`)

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

	assert.Equal(t, "trimspace(var.control_project_id)", locals["control_project_id"])
	assert.Contains(t, locals["resolved_data_project_id"], "var.data_project_id")
	assert.Contains(t, locals["resolved_data_project_id"], "local.control_project_id")
	assert.Equal(t, "local.resolved_data_project_id != local.control_project_id", locals["is_split_project"])
	assert.Equal(t, "toset(distinct([local.control_project_id, local.resolved_data_project_id]))", locals["wif_target_projects"])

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

func TestModules_Bootstrap_Stage2Contracts_AST(t *testing.T) {
	t.Parallel()

	expectedOutputs := []string{
		"team_urn",
		"kms_connection_id",
		"kms_connection_service_account",
		"product_urn",
		"gateway_url",
		"gateway_service_name",
		"gateway_service_account_email",
		"raw_topic_id",
		"clean_topic_id",
		"dlq_topic_id",
		"internal_dataset_id",
		"public_dataset_id",
	}

	t.Run("ApplicationModuleWiringAndSecurity", func(t *testing.T) {
		t.Parallel()

		verFile, verBody := parseBootstrapHCLFile(t, "../../modules/bootstrap_application/versions.tf")
		tfBlk := findBootstrapBlock(verBody, "terraform")
		require.NotNil(t, tfBlk)
		tfSrc := bootstrapBlockSource(verFile, tfBlk)
		assert.Contains(t, tfSrc, "supercargo-dev/supercargo")
		assert.Contains(t, tfSrc, "hashicorp/google")

		mainFile, mainBody := parseBootstrapHCLFile(t, "../../modules/bootstrap_application/main.tf")

		teamBlk := findBootstrapBlock(mainBody, "resource", "supercargo_team", "initial")
		require.NotNil(t, teamBlk)
		teamSrc := bootstrapBlockSource(mainFile, teamBlk)
		assert.Contains(t, teamSrc, "distinct(compact(concat([")
		assert.Contains(t, teamSrc, "var.wif_service_account")
		assert.Contains(t, teamSrc, "var.team_members")
		assert.Contains(t, teamSrc, "precondition")

		bqConnAPI := findBootstrapBlock(mainBody, "resource", "google_project_service", "bigqueryconnection_api")
		require.NotNil(t, bqConnAPI)
		svcExpr, ok := bootstrapAttrExpr(mainFile, bqConnAPI.Body, "service")
		require.True(t, ok)
		assert.Equal(t, `"bigqueryconnection.googleapis.com"`, svcExpr)

		kmsConn := findBootstrapBlock(mainBody, "resource", "google_bigquery_connection", "kms_conn")
		require.NotNil(t, kmsConn)

		kmsDecrypter := findBootstrapBlock(mainBody, "resource", "google_kms_crypto_key_iam_member", "kms_conn_decrypter")
		require.NotNil(t, kmsDecrypter)
		decRole, ok := bootstrapAttrExpr(mainFile, kmsDecrypter.Body, "role")
		require.True(t, ok)
		assert.Equal(t, `"roles/cloudkms.cryptoKeyDecrypter"`, decRole)

		dpBlk := findBootstrapBlock(mainBody, "module", "starter_data_product")
		require.NotNil(t, dpBlk)
		dpSrcExpr, ok := bootstrapAttrExpr(mainFile, dpBlk.Body, "source")
		require.True(t, ok)
		assert.Equal(t, `"../data_product"`, dpSrcExpr)
		_, hasDPDeps := bootstrapAttrExpr(mainFile, dpBlk.Body, "depends_on")
		assert.False(t, hasDPDeps, "module.starter_data_product must not set depends_on (prevents plan-time deferral of data.supercargo_data_product.this)")
		dpAuth, ok := bootstrapAttrExpr(mainFile, dpBlk.Body, "auth_enforce")
		require.True(t, ok)
		assert.Equal(t, "true", dpAuth)
		dpKey, ok := bootstrapAttrExpr(mainFile, dpBlk.Body, "master_key_uri")
		require.True(t, ok)
		assert.Equal(t, "var.master_key_id", dpKey)

		hubInvoker := findBootstrapBlock(mainBody, "resource", "google_cloud_run_v2_service_iam_member", "gateway_hub_invoker")
		require.NotNil(t, hubInvoker)
		hubInvRole, _ := bootstrapAttrExpr(mainFile, hubInvoker.Body, "role")
		assert.Equal(t, `"roles/run.invoker"`, hubInvRole)
		hubInvProj, _ := bootstrapAttrExpr(mainFile, hubInvoker.Body, "project")
		assert.Equal(t, "var.control_project_id", hubInvProj)

		vaultInvoker := findBootstrapBlock(mainBody, "resource", "google_cloud_run_v2_service_iam_member", "gateway_vault_invoker")
		require.NotNil(t, vaultInvoker)
		vaultInvSrc := bootstrapBlockSource(mainFile, vaultInvoker)
		assert.Contains(t, vaultInvSrc, "precondition")
		assert.Contains(t, vaultInvSrc, "var.expected_gateway_sa_email")
		assert.Contains(t, vaultInvSrc, "module.starter_data_product.service_account_email")

		kmsUser := findBootstrapBlock(mainBody, "resource", "google_kms_crypto_key_iam_member", "gateway_kms_user")
		require.NotNil(t, kmsUser)
		kmsUserRole, _ := bootstrapAttrExpr(mainFile, kmsUser.Body, "role")
		assert.Equal(t, `"roles/cloudkms.cryptoKeyEncrypterDecrypter"`, kmsUserRole)

		for _, target := range []struct {
			name string
			blk  *hclsyntax.Block
		}{
			{name: "gateway_hub_invoker", blk: hubInvoker},
			{name: "gateway_vault_invoker", blk: vaultInvoker},
			{name: "gateway_kms_user", blk: kmsUser},
		} {
			depsExpr, ok := bootstrapAttrExpr(mainFile, target.blk.Body, "depends_on")
			require.True(t, ok, "%s must declare depends_on", target.name)
			assert.Contains(t, depsExpr, "module.starter_data_product", "%s must wait for module.starter_data_product", target.name)
			assert.Contains(t, depsExpr, "supercargo_team.initial", "%s must depend on supercargo_team.initial", target.name)
		}

		_, outBody := parseBootstrapHCLFile(t, "../../modules/bootstrap_application/outputs.tf")
		declared := make(map[string]bool)
		for _, b := range outBody.Blocks {
			if b.Type == "output" && len(b.Labels) == 1 {
				declared[b.Labels[0]] = true
			}
		}
		for _, name := range expectedOutputs {
			assert.True(t, declared[name], "modules/bootstrap_application/outputs.tf missing output %q", name)
		}
	})

	t.Run("ApplicationExampleRemoteStateAndStarterBundle", func(t *testing.T) {
		t.Parallel()

		_, verBody := parseBootstrapHCLFile(t, "../../examples/bootstrap/application/versions.tf")
		tfBlk := findBootstrapBlock(verBody, "terraform")
		require.NotNil(t, tfBlk)
		backendBlk := findBootstrapBlock(tfBlk.Body, "backend", "gcs")
		require.NotNil(t, backendBlk)

		mainFile, mainBody := parseBootstrapHCLFile(t, "../../examples/bootstrap/application/main.tf")
		remoteState := findBootstrapBlock(mainBody, "data", "terraform_remote_state", "platform")
		require.NotNil(t, remoteState)
		rsCount, ok := bootstrapAttrExpr(mainFile, remoteState.Body, "count")
		require.True(t, ok)
		assert.Contains(t, rsCount, "var.platform_state_bucket")

		scProvider := findBootstrapBlock(mainBody, "provider", "supercargo")
		require.NotNil(t, scProvider)
		hubAddrExpr, ok := bootstrapAttrExpr(mainFile, scProvider.Body, "hub_address")
		require.True(t, ok)
		assert.Equal(t, "local.hub_url", hubAddrExpr)
		audExpr, ok := bootstrapAttrExpr(mainFile, scProvider.Body, "audience")
		require.True(t, ok)
		assert.Equal(t, "local.hub_oidc_audience", audExpr)

		appMod := findBootstrapBlock(mainBody, "module", "bootstrap_application")
		require.NotNil(t, appMod)
		srcExpr, ok := bootstrapAttrExpr(mainFile, appMod.Body, "source")
		require.True(t, ok)
		assert.Equal(t, `"../../../modules/bootstrap_application"`, srcExpr)
		manifestExpr, ok := bootstrapAttrExpr(mainFile, appMod.Body, "manifest_file")
		require.True(t, ok)
		assert.Contains(t, manifestExpr, "starter-orders.product.sc.yaml")

		locals := bootstrapLocalsMap(mainFile, mainBody)
		for _, key := range []string{"control_project_id", "data_project_id", "hub_url", "vault_url", "master_key_id", "wif_service_account"} {
			assert.Contains(t, locals[key], "data.terraform_remote_state.platform[0].outputs")
		}

		varFile, varBody := parseBootstrapHCLFile(t, "../../examples/bootstrap/application/variables.tf")
		for name, want := range map[string]string{
			"team_name":           `"platform-starter"`,
			"team_data_asset":     `"starter"`,
			"bigquery_dataset_id": `"starter_orders"`,
		} {
			blk := findBootstrapBlock(varBody, "variable", name)
			require.NotNil(t, blk)
			defExpr, ok := bootstrapAttrExpr(varFile, blk.Body, "default")
			require.True(t, ok)
			assert.Equal(t, want, defExpr)
		}

		_, exOutBody := parseBootstrapHCLFile(t, "../../examples/bootstrap/application/outputs.tf")
		exDeclared := make(map[string]bool)
		for _, b := range exOutBody.Blocks {
			if b.Type == "output" && len(b.Labels) == 1 {
				exDeclared[b.Labels[0]] = true
			}
		}
		for _, name := range expectedOutputs {
			assert.True(t, exDeclared[name], "examples/bootstrap/application/outputs.tf missing output %q", name)
		}

		// Verify starter bundle YAML + contract + BigQuery schema JSON
		manifestPath := "../../examples/bootstrap/application/starter-orders.product.sc.yaml"
		rawBytes, err := os.ReadFile(manifestPath)
		require.NoError(t, err)

		var rawDoc struct {
			APIVersion string `yaml:"apiVersion"`
			Kind       string `yaml:"kind"`
			Meta       struct {
				URN   string `yaml:"urn"`
				Owner struct {
					TeamName string `yaml:"team_name"`
				} `yaml:"owner"`
			} `yaml:"meta"`
			OutputPorts []struct {
				Name     string `yaml:"name"`
				Contract struct {
					URN     string `yaml:"urn"`
					Version string `yaml:"version"`
					Path    string `yaml:"path"`
				} `yaml:"contract"`
			} `yaml:"output_ports"`
		}
		require.NoError(t, yaml.Unmarshal(rawBytes, &rawDoc))
		assert.Equal(t, "supercargo.dev/v1", rawDoc.APIVersion)
		assert.Equal(t, "DataProduct", rawDoc.Kind)
		assert.Equal(t, "urn:supercargo:hub:product:starter-orders", rawDoc.Meta.URN)
		assert.Equal(t, "platform-starter", rawDoc.Meta.Owner.TeamName)
		require.Len(t, rawDoc.OutputPorts, 1)
		assert.Equal(t, "contracts/starter_orders.yaml", rawDoc.OutputPorts[0].Contract.Path)

		loadedManifest, err := manifest.Load(manifestPath)
		require.NoError(t, err)
		contracts, err := manifest.ResolveContracts(manifestPath, loadedManifest)
		require.NoError(t, err)
		require.Contains(t, contracts, "urn:supercargo:hub:contract:starter-orders")
		schemaJSON := contracts["urn:supercargo:hub:contract:starter-orders"].SchemaJSON
		var cols []map[string]any
		require.NoError(t, json.Unmarshal([]byte(schemaJSON), &cols))
		require.Len(t, cols, 4)
	})
}

func TestModules_Bootstrap_TerraformFmtAndValidate(t *testing.T) {
	tfBin, err := exec.LookPath("terraform")
	if err != nil {
		if os.Getenv("TF_BOOTSTRAP_VALIDATE") != "1" {
			t.Skip("terraform CLI not found in PATH and TF_BOOTSTRAP_VALIDATE != 1; skipping terraform fmt/validate")
		}
		require.NoError(t, err, "terraform CLI must be installed in PATH")
	}

	targets := []string{
		"../../modules/vault",
		"../../modules/bootstrap_platform",
		"../../modules/bootstrap_application",
		"../../examples/bootstrap/platform",
		"../../examples/bootstrap/application",
	}

	for _, dir := range targets {
		dir := dir
		t.Run("FmtCheck/"+filepath.Base(dir), func(t *testing.T) {
			cmd := exec.Command(tfBin, "fmt", "-check", "-recursive", dir)
			out, err := cmd.CombinedOutput()
			require.NoError(t, err, "terraform fmt -check failed for %s:\n%s", dir, string(out))
		})
	}

	if os.Getenv("TF_BOOTSTRAP_VALIDATE") != "1" {
		t.Skip("TF_BOOTSTRAP_VALIDATE != 1; skipping terraform init/validate (requires provider plugin cache or registry access)")
	}

	for _, dir := range targets {
		dir := dir
		t.Run("Validate/"+filepath.Base(dir), func(t *testing.T) {
			initCmd := exec.Command(tfBin, "init", "-backend=false", "-input=false")
			initCmd.Dir = dir
			initOut, err := initCmd.CombinedOutput()
			require.NoError(t, err, "terraform init -backend=false failed for %s:\n%s", dir, string(initOut))

			valCmd := exec.Command(tfBin, "validate")
			valCmd.Dir = dir
			valOut, err := valCmd.CombinedOutput()
			require.NoError(t, err, "terraform validate failed for %s:\n%s", dir, string(valOut))
		})
	}
}

func TestModules_Bootstrap_Stage2_SubcutaneousBufconn(t *testing.T) {
	ctx := context.Background()

	t.Run("StarterTeamCreateAndStarterManifestRead", func(t *testing.T) {
		mockSrv, providerData, _ := startMockHubServer(t)

		var capturedTeam *platformv1.Team
		mockSrv.mu.Lock()
		mockSrv.RegisterTeamHook = func(ctx context.Context, req *hubv1.RegisterTeamRequest) (*hubv1.RegisterTeamResponse, error) {
			capturedTeam = req.Team
			return &hubv1.RegisterTeamResponse{Team: req.Team}, nil
		}
		mockSrv.GetProductHook = func(ctx context.Context, req *hubv1.GetProductRequest) (*hubv1.GetProductResponse, error) {
			return nil, status.Error(codes.NotFound, "starter product not yet applied to Hub")
		}
		mockSrv.mu.Unlock()

		// 1. supercargo_team.initial creation over bufconn
		teamRes := &supercargoTeamResource{client: providerData}
		var teamSchemaResp resource.SchemaResponse
		teamRes.Schema(ctx, resource.SchemaRequest{}, &teamSchemaResp)

		membersVal, diags := types.ListValueFrom(ctx, types.StringType, []string{"github-actions-wif@proj-ctrl.iam.gserviceaccount.com"})
		require.False(t, diags.HasError())

		planModel := supercargoTeamResourceModel{
			Name:      types.StringValue("platform-starter"),
			DataAsset: types.StringValue("starter"),
			Members:   membersVal,
			Metadata:  types.MapNull(types.StringType),
		}
		var createResp resource.CreateResponse
		createResp.State = newTestState(ctx, t, teamSchemaResp.Schema, planModel)
		teamRes.Create(ctx, resource.CreateRequest{
			Plan: newTestPlan(ctx, t, teamSchemaResp.Schema, planModel),
		}, &createResp)
		require.False(t, createResp.Diagnostics.HasError(), "unexpected create diagnostics: %v", createResp.Diagnostics)
		require.NotNil(t, capturedTeam)
		assert.Equal(t, "platform-starter", capturedTeam.Name)
		assert.Equal(t, "urn:supercargo:hub:team:platform-starter", capturedTeam.Urn)
		assert.Equal(t, "starter", capturedTeam.DataAsset)

		// 2. supercargo_data_product read on starter-orders.product.sc.yaml
		ds := &supercargoDataProductDataSource{}
		ds.Configure(ctx, datasource.ConfigureRequest{ProviderData: providerData}, &datasource.ConfigureResponse{})
		var dsSchemaResp datasource.SchemaResponse
		ds.Schema(ctx, datasource.SchemaRequest{}, &dsSchemaResp)

		cfgModel := newTestConfigModel("../../examples/bootstrap/application/starter-orders.product.sc.yaml", "", "", "test-data-project")
		var readResp datasource.ReadResponse
		readResp.State = newTestDataSourceState(ctx, t, dsSchemaResp.Schema, cfgModel)
		ds.Read(ctx, datasource.ReadRequest{
			Config: newTestDataSourceConfig(ctx, t, dsSchemaResp.Schema, cfgModel),
		}, &readResp)
		require.False(t, readResp.Diagnostics.HasError(), "unexpected read diagnostics: %v", readResp.Diagnostics)

		var state supercargoDataProductDataSourceModel
		readResp.Diagnostics.Append(readResp.State.Get(ctx, &state)...)
		require.False(t, readResp.Diagnostics.HasError())
		assert.Equal(t, "urn:supercargo:hub:product:starter-orders", state.URN.ValueString())
		assert.Equal(t, "test-data-project", state.Project.ValueString())

		var identities map[string]string
		readResp.Diagnostics.Append(state.ServiceIdentities.ElementsAs(ctx, &identities, false)...)
		require.False(t, readResp.Diagnostics.HasError())
		assert.Equal(t, "serviceAccount:gateway-starter-orders@test-data-project.iam.gserviceaccount.com", identities["gateway"])

		var contracts map[string]supercargoContractModel
		readResp.Diagnostics.Append(state.Contracts.ElementsAs(ctx, &contracts, false)...)
		require.False(t, readResp.Diagnostics.HasError())
		require.Contains(t, contracts, "urn:supercargo:hub:contract:starter-orders")
		assert.Contains(t, contracts["urn:supercargo:hub:contract:starter-orders"].SchemaJSON.ValueString(), "order_id")
		assert.Contains(t, contracts["urn:supercargo:hub:contract:starter-orders"].SchemaJSON.ValueString(), "order_total_cents")
	})

	t.Run("UnauthenticatedDualAssertionAndBearerRedaction", func(t *testing.T) {
		mockSrv, providerData, _ := startMockHubServer(t)

		var teamCalls atomic.Int64
		var productCalls atomic.Int64
		secretToken := "secret-stage2-jwt-token-98765"

		mockSrv.mu.Lock()
		mockSrv.RegisterTeamHook = func(ctx context.Context, req *hubv1.RegisterTeamRequest) (*hubv1.RegisterTeamResponse, error) {
			teamCalls.Add(1)
			return nil, status.Errorf(codes.Unauthenticated, "rejected credential Bearer %s", secretToken)
		}
		mockSrv.GetProductHook = func(ctx context.Context, req *hubv1.GetProductRequest) (*hubv1.GetProductResponse, error) {
			productCalls.Add(1)
			return nil, status.Errorf(codes.Unauthenticated, "rejected credential Bearer %s", secretToken)
		}
		mockSrv.mu.Unlock()

		// 1. supercargo_team fails closed on Unauthenticated
		teamRes := &supercargoTeamResource{client: providerData}
		var teamSchemaResp resource.SchemaResponse
		teamRes.Schema(ctx, resource.SchemaRequest{}, &teamSchemaResp)
		teamPlan := supercargoTeamResourceModel{
			Name:      types.StringValue("platform-starter"),
			DataAsset: types.StringValue("starter"),
			Members:   types.ListNull(types.StringType),
			Metadata:  types.MapNull(types.StringType),
		}
		var teamCreateResp resource.CreateResponse
		teamCreateResp.State = newTestState(ctx, t, teamSchemaResp.Schema, teamPlan)
		teamRes.Create(ctx, resource.CreateRequest{
			Plan: newTestPlan(ctx, t, teamSchemaResp.Schema, teamPlan),
		}, &teamCreateResp)
		require.True(t, teamCreateResp.Diagnostics.HasError())
		assert.Equal(t, int64(1), teamCalls.Load())
		assert.Contains(t, teamCreateResp.Diagnostics.Errors()[0].Summary(), "Error Creating Team")

		// 2. supercargo_data_product fails closed on Unauthenticated (does NOT fall back to local manifest) and masks Bearer token
		ds := &supercargoDataProductDataSource{}
		ds.Configure(ctx, datasource.ConfigureRequest{ProviderData: providerData}, &datasource.ConfigureResponse{})
		var dsSchemaResp datasource.SchemaResponse
		ds.Schema(ctx, datasource.SchemaRequest{}, &dsSchemaResp)

		cfgModel := newTestConfigModel("../../examples/bootstrap/application/starter-orders.product.sc.yaml", "", "", "test-data-project")
		var dsReadResp datasource.ReadResponse
		dsReadResp.State = newTestDataSourceState(ctx, t, dsSchemaResp.Schema, cfgModel)
		ds.Read(ctx, datasource.ReadRequest{
			Config: newTestDataSourceConfig(ctx, t, dsSchemaResp.Schema, cfgModel),
		}, &dsReadResp)
		require.True(t, dsReadResp.Diagnostics.HasError(), "Unauthenticated must fail closed even when manifest_file is provided")
		assert.Equal(t, int64(1), productCalls.Load())
		detail := dsReadResp.Diagnostics.Errors()[0].Detail()
		assert.Contains(t, detail, "Bearer [REDACTED]")
		assert.NotContains(t, detail, secretToken)
	})

	t.Run("CanonicalZeroValuesAndMissingInputs", func(t *testing.T) {
		// Empty/zero-value team members & metadata allowed by schema and rejected cleanly when HubClient is nil
		teamRes := &supercargoTeamResource{}
		var teamSchemaResp resource.SchemaResponse
		teamRes.Schema(ctx, resource.SchemaRequest{}, &teamSchemaResp)
		emptyMembers, diags := types.ListValueFrom(ctx, types.StringType, []string{})
		require.False(t, diags.HasError())
		zeroTeam := supercargoTeamResourceModel{
			Name:      types.StringValue(""),
			DataAsset: types.StringValue(""),
			Members:   emptyMembers,
			Metadata:  types.MapNull(types.StringType),
		}
		var createResp resource.CreateResponse
		teamRes.Create(ctx, resource.CreateRequest{
			Plan: newTestPlan(ctx, t, teamSchemaResp.Schema, zeroTeam),
		}, &createResp)
		require.True(t, createResp.Diagnostics.HasError())
		assert.Contains(t, createResp.Diagnostics.Errors()[0].Summary(), "Provider Not Configured")

		// Missing both id and manifest_file on supercargo_data_product fails closed
		ds := NewSupercargoDataProductDataSource()
		var dsSchemaResp datasource.SchemaResponse
		ds.Schema(ctx, datasource.SchemaRequest{}, &dsSchemaResp)
		emptyDS := newTestConfigModel("", "", "", "")
		var readResp datasource.ReadResponse
		readResp.State = newTestDataSourceState(ctx, t, dsSchemaResp.Schema, emptyDS)
		ds.Read(ctx, datasource.ReadRequest{
			Config: newTestDataSourceConfig(ctx, t, dsSchemaResp.Schema, emptyDS),
		}, &readResp)
		require.True(t, readResp.Diagnostics.HasError())
		assert.Contains(t, readResp.Diagnostics.Errors()[0].Summary(), "Missing Required Attribute")
	})
}
