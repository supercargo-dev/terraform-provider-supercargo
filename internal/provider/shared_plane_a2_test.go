package provider_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclparse"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/supercargo-dev/core/pkg/validation"
	"gopkg.in/yaml.v3"
)

func TestModules_SharedRepairRelay_AST(t *testing.T) {
	t.Parallel()

	files := parseSharedPlaneModuleFiles(t, "shared_repair_relay", []string{
		"versions.tf",
		"variables.tf",
		"main.tf",
		"outputs.tf",
	})

	t.Run("versions_and_variables", func(t *testing.T) {
		t.Parallel()
		verStr := string(files["versions.tf"].Bytes)
		assert.Contains(t, verStr, `required_version = ">= 1.5.0"`)
		assert.Contains(t, verStr, "hashicorp/google")
		assert.Contains(t, verStr, ">= 6.0.0, < 8.0.0")

		vars := spVariablesMap(files["variables.tf"])
		expectedVars := []string{
			"project_id", "region", "domain", "shared_gateway_url", "repair_bucket",
			"image", "push_invoker_sa_email", "create_push_invoker_sa",
			"shared_gateway_audience", "bento_config_path", "service_name",
			"container_cpu", "container_memory", "max_instances", "ingress_type",
			"deletion_protection", "authorized_invokers", "labels",
		}
		for _, v := range expectedVars {
			assert.Contains(t, vars, v, "shared_repair_relay/variables.tf missing %s", v)
		}

		domainVal := spFindNestedBlock(vars["domain"].Body, "validation")
		require.NotNil(t, domainVal)
		assert.Contains(t, spExprString(files["variables.tf"].Bytes, domainVal.Body.Attributes["condition"].Expr), "^[a-z0-9][a-z0-9-]{0,30}[a-z0-9]$")

		gwVal := spFindNestedBlock(vars["shared_gateway_url"].Body, "validation")
		require.NotNil(t, gwVal)
		assert.Contains(t, spExprString(files["variables.tf"].Bytes, gwVal.Body.Attributes["condition"].Expr), "^https://")

		bucketVal := spFindNestedBlock(vars["repair_bucket"].Body, "validation")
		require.NotNil(t, bucketVal)
		assert.Contains(t, spExprString(files["variables.tf"].Bytes, bucketVal.Body.Attributes["condition"].Expr), "^[a-z0-9][a-z0-9._-]{1,220}[a-z0-9]$")

		maxInstVal := spFindNestedBlock(vars["max_instances"].Body, "validation")
		require.NotNil(t, maxInstVal)
		assert.Contains(t, spExprString(files["variables.tf"].Bytes, maxInstVal.Body.Attributes["condition"].Expr), "> 0")

		ingressVal := spFindNestedBlock(vars["ingress_type"].Body, "validation")
		require.NotNil(t, ingressVal)
		ingressCond := spExprString(files["variables.tf"].Bytes, ingressVal.Body.Attributes["condition"].Expr)
		for _, allowed := range []string{"INGRESS_TRAFFIC_ALL", "INGRESS_TRAFFIC_INTERNAL_ONLY", "INGRESS_TRAFFIC_INTERNAL_LOAD_BALANCER"} {
			assert.Contains(t, ingressCond, allowed)
		}

		invokersVal := spFindNestedBlock(vars["authorized_invokers"].Body, "validation")
		require.NotNil(t, invokersVal)
		invokersCond := spExprString(files["variables.tf"].Bytes, invokersVal.Body.Attributes["condition"].Expr)
		assert.Contains(t, invokersCond, "allUsers")
		assert.Contains(t, invokersCond, "allAuthenticatedUsers")

		saEmailVal := spFindNestedBlock(vars["push_invoker_sa_email"].Body, "validation")
		require.NotNil(t, saEmailVal, "push_invoker_sa_email must declare validation")
		assert.Contains(t, spExprString(files["variables.tf"].Bytes, saEmailVal.Body.Attributes["condition"].Expr), `iam\\.gserviceaccount\\.com`)

		svcNameVal := spFindNestedBlock(vars["service_name"].Body, "validation")
		require.NotNil(t, svcNameVal, "service_name must declare validation")
		assert.Contains(t, spExprString(files["variables.tf"].Bytes, svcNameVal.Body.Attributes["condition"].Expr), "^[a-z]([a-z0-9-]{0,61}[a-z0-9])?$")

		spAssertLabelsValidation(t, "shared_repair_relay", files["variables.tf"])
	})

	t.Run("cloud_run_repair_relay_and_iam", func(t *testing.T) {
		t.Parallel()
		mainFile := files["main.tf"]
		mainBody := mainFile.Body.(*hclsyntax.Body)
		mainStr := string(mainFile.Bytes)

		assert.NotContains(t, mainStr, "google_project_iam_member", "must not grant project-wide IAM roles")
		assert.NotContains(t, mainStr, "allUsers", "must never bind allUsers")
		assert.NotContains(t, mainStr, "google_service_account.push_invoker.email", "must use deterministic local SA email")
		assert.NotContains(t, mainStr, "google_service_account.push_invoker[0].email", "must use deterministic local SA email")

		locals := spLocalsMap(mainFile)
		assert.Contains(t, locals["candidate_push_sa_id"], "sc-push-${var.domain}")
		assert.Contains(t, locals["computed_push_invoker_sa_id"], `replace(substr(local.candidate_push_sa_id, 0, 23), "/-+$/", "")`)
		assert.Contains(t, locals["computed_push_invoker_sa_id"], "substr(sha256(local.candidate_push_sa_id), 0, 6)")
		assert.Contains(t, locals["computed_push_invoker_sa_email"], "${local.computed_push_invoker_sa_id}@${var.project_id}.iam.gserviceaccount.com")
		assert.Contains(t, locals["push_invoker_sa_email"], "var.push_invoker_sa_email")
		assert.Contains(t, locals["push_invoker_sa_email"], "local.computed_push_invoker_sa_email")
		assert.Contains(t, locals["push_invoker_sa_id"], "local.push_invoker_sa_email")
		assert.Contains(t, locals["gateway_audience"], "var.shared_gateway_audience")
		assert.Contains(t, locals["gateway_audience"], "var.shared_gateway_url")
		assert.Contains(t, locals["service_name"], "sc-repair-relay-${var.domain}")

		pushSA := spFindBlock(mainBody, "resource", "google_service_account", "push_invoker")
		require.NotNil(t, pushSA)
		assert.Contains(t, spExprString(mainFile.Bytes, pushSA.Body.Attributes["count"].Expr), "var.create_push_invoker_sa ? 1 : 0")
		assert.Equal(t, "local.computed_push_invoker_sa_id", strings.TrimSpace(spExprString(mainFile.Bytes, pushSA.Body.Attributes["account_id"].Expr)))

		viewerIAM := spFindBlock(mainBody, "resource", "google_storage_bucket_iam_member", "repair_domain_viewer")
		require.NotNil(t, viewerIAM)
		assert.Equal(t, "var.repair_bucket", strings.TrimSpace(spExprString(mainFile.Bytes, viewerIAM.Body.Attributes["bucket"].Expr)))
		assert.Contains(t, spExprString(mainFile.Bytes, viewerIAM.Body.Attributes["role"].Expr), "roles/storage.objectViewer")
		assert.Contains(t, spExprString(mainFile.Bytes, viewerIAM.Body.Attributes["member"].Expr), "local.push_invoker_sa_email")
		assert.Contains(t, spExprString(mainFile.Bytes, viewerIAM.Body.Attributes["depends_on"].Expr), "google_service_account.push_invoker")

		condBlk := spFindNestedBlock(viewerIAM.Body, "condition")
		require.NotNil(t, condBlk, "repair_domain_viewer must enforce domain prefix IAM condition")
		condExpr := spExprString(mainFile.Bytes, condBlk.Body.Attributes["expression"].Expr)
		assert.Contains(t, condExpr, `resource.name.startsWith(\"projects/_/buckets/${var.repair_bucket}/objects/${var.domain}/\")`)
		assert.Contains(t, condExpr, `resource.type == \"storage.googleapis.com/Bucket\"`)
		assert.Contains(t, condExpr, `api.getAttribute(\"storage.googleapis.com/objectListPrefix\", \"\").startsWith(\"${var.domain}/\")`)

		relay := spFindBlock(mainBody, "resource", "google_cloud_run_v2_service", "repair_relay")
		require.NotNil(t, relay)
		assert.Equal(t, "local.service_name", strings.TrimSpace(spExprString(mainFile.Bytes, relay.Body.Attributes["name"].Expr)))
		assert.Equal(t, "var.region", strings.TrimSpace(spExprString(mainFile.Bytes, relay.Body.Attributes["location"].Expr)))
		assert.Equal(t, "var.project_id", strings.TrimSpace(spExprString(mainFile.Bytes, relay.Body.Attributes["project"].Expr)))
		assert.Equal(t, "var.ingress_type", strings.TrimSpace(spExprString(mainFile.Bytes, relay.Body.Attributes["ingress"].Expr)))
		assert.Equal(t, "var.deletion_protection", strings.TrimSpace(spExprString(mainFile.Bytes, relay.Body.Attributes["deletion_protection"].Expr)))
		assert.Equal(t, "var.labels", strings.TrimSpace(spExprString(mainFile.Bytes, relay.Body.Attributes["labels"].Expr)))

		depsExpr := spExprString(mainFile.Bytes, relay.Body.Attributes["depends_on"].Expr)
		assert.Contains(t, depsExpr, "google_service_account.push_invoker")
		assert.Contains(t, depsExpr, "google_storage_bucket_iam_member.repair_domain_viewer")

		topScaling := spFindNestedBlock(relay.Body, "scaling")
		require.NotNil(t, topScaling, "repair_relay must declare top-level scaling block")
		assert.Equal(t, "0", strings.TrimSpace(spExprString(mainFile.Bytes, topScaling.Body.Attributes["min_instance_count"].Expr)))
		assert.Equal(t, "var.max_instances", strings.TrimSpace(spExprString(mainFile.Bytes, topScaling.Body.Attributes["max_instance_count"].Expr)))

		tmpl := spFindNestedBlock(relay.Body, "template")
		require.NotNil(t, tmpl)
		assert.Equal(t, "local.push_invoker_sa_email", strings.TrimSpace(spExprString(mainFile.Bytes, tmpl.Body.Attributes["service_account"].Expr)))
		assert.Equal(t, "var.labels", strings.TrimSpace(spExprString(mainFile.Bytes, tmpl.Body.Attributes["labels"].Expr)))

		tmplScaling := spFindNestedBlock(tmpl.Body, "scaling")
		require.NotNil(t, tmplScaling)
		assert.Equal(t, "0", strings.TrimSpace(spExprString(mainFile.Bytes, tmplScaling.Body.Attributes["min_instance_count"].Expr)))
		assert.Equal(t, "var.max_instances", strings.TrimSpace(spExprString(mainFile.Bytes, tmplScaling.Body.Attributes["max_instance_count"].Expr)))

		cont := spFindNestedBlock(tmpl.Body, "containers")
		require.NotNil(t, cont)
		assert.Equal(t, "var.image", strings.TrimSpace(spExprString(mainFile.Bytes, cont.Body.Attributes["image"].Expr)))
		argsExpr := spExprString(mainFile.Bytes, cont.Body.Attributes["args"].Expr)
		assert.Contains(t, argsExpr, `"-c"`)
		assert.Contains(t, argsExpr, "var.bento_config_path")

		ports := spFindNestedBlock(cont.Body, "ports")
		require.NotNil(t, ports)
		assert.Equal(t, "8080", strings.TrimSpace(spExprString(mainFile.Bytes, ports.Body.Attributes["container_port"].Expr)))

		res := spFindNestedBlock(cont.Body, "resources")
		require.NotNil(t, res)
		assert.Equal(t, "true", strings.TrimSpace(spExprString(mainFile.Bytes, res.Body.Attributes["cpu_idle"].Expr)))
		limitsExpr := spExprString(mainFile.Bytes, res.Body.Attributes["limits"].Expr)
		assert.Contains(t, limitsExpr, "var.container_cpu")
		assert.Contains(t, limitsExpr, "var.container_memory")

		envMap := make(map[string]string)
		for _, b := range cont.Body.Blocks {
			if b.Type == "env" {
				nameExpr := strings.Trim(spExprString(mainFile.Bytes, b.Body.Attributes["name"].Expr), `"`)
				valExpr := spExprString(mainFile.Bytes, b.Body.Attributes["value"].Expr)
				envMap[nameExpr] = valExpr
			}
		}
		assert.Equal(t, "var.domain", strings.TrimSpace(envMap["ALLOWED_DOMAIN"]))
		assert.Equal(t, "var.shared_gateway_url", strings.TrimSpace(envMap["SHARED_GATEWAY_URL"]))
		assert.Equal(t, "var.repair_bucket", strings.TrimSpace(envMap["REPAIR_BUCKET"]))
		assert.Equal(t, "local.gateway_audience", strings.TrimSpace(envMap["SHARED_GATEWAY_AUDIENCE"]))

		startup := spFindNestedBlock(cont.Body, "startup_probe")
		require.NotNil(t, startup)
		startupHTTP := spFindNestedBlock(startup.Body, "http_get")
		require.NotNil(t, startupHTTP)
		assert.Contains(t, spExprString(mainFile.Bytes, startupHTTP.Body.Attributes["path"].Expr), "/healthz")

		liveness := spFindNestedBlock(cont.Body, "liveness_probe")
		require.NotNil(t, liveness)
		livenessHTTP := spFindNestedBlock(liveness.Body, "http_get")
		require.NotNil(t, livenessHTTP)
		assert.Contains(t, spExprString(mainFile.Bytes, livenessHTTP.Body.Attributes["path"].Expr), "/healthz")

		traffic := spFindNestedBlock(relay.Body, "traffic")
		require.NotNil(t, traffic)
		assert.Contains(t, spExprString(mainFile.Bytes, traffic.Body.Attributes["type"].Expr), "TRAFFIC_TARGET_ALLOCATION_TYPE_LATEST")
		assert.Equal(t, "100", strings.TrimSpace(spExprString(mainFile.Bytes, traffic.Body.Attributes["percent"].Expr)))

		lifecycleBlk := spFindNestedBlock(relay.Body, "lifecycle")
		require.NotNil(t, lifecycleBlk, "repair_relay must declare lifecycle precondition")
		precond := spFindNestedBlock(lifecycleBlk.Body, "precondition")
		require.NotNil(t, precond)
		precondExpr := spExprString(mainFile.Bytes, precond.Body.Attributes["condition"].Expr)
		assert.Contains(t, precondExpr, "var.create_push_invoker_sa")
		assert.Contains(t, precondExpr, "var.push_invoker_sa_email")

		authInvokers := spFindBlock(mainBody, "resource", "google_cloud_run_v2_service_iam_member", "authorized_invokers")
		require.NotNil(t, authInvokers)
		assert.Contains(t, spExprString(mainFile.Bytes, authInvokers.Body.Attributes["for_each"].Expr), "var.authorized_invokers")
		assert.Contains(t, spExprString(mainFile.Bytes, authInvokers.Body.Attributes["role"].Expr), "roles/run.invoker")

		outputs := spOutputsMap(files["outputs.tf"])
		for _, outName := range []string{
			"service_name", "service_id", "service_url",
			"service_account_email", "service_account_id",
			"repair_bucket", "repair_prefix", "repair_gs_uri_prefix",
		} {
			assert.Contains(t, outputs, outName, "shared_repair_relay/outputs.tf missing %s", outName)
		}
		assert.Equal(t, "local.push_invoker_sa_email", strings.TrimSpace(outputs["service_account_email"]))
		assert.Equal(t, "local.push_invoker_sa_id", strings.TrimSpace(outputs["service_account_id"]))
		assert.Contains(t, outputs["repair_prefix"], "${var.domain}/")
		assert.Contains(t, outputs["repair_gs_uri_prefix"], "gs://${var.repair_bucket}/${var.domain}/")
	})
}

func TestModules_SharedRepairRelay_SAParity(t *testing.T) {
	t.Parallel()

	files := parseSharedPlaneModuleFiles(t, "shared_repair_relay", []string{"main.tf"})
	locals := spLocalsMap(files["main.tf"])
	assert.Contains(t, locals["computed_push_invoker_sa_id"], `replace(substr(local.candidate_push_sa_id, 0, 23), "/-+$/", "")`)
	assert.Contains(t, locals["computed_push_invoker_sa_id"], `substr(sha256(local.candidate_push_sa_id), 0, 6)`)
	assert.Contains(t, locals["computed_push_invoker_sa_email"], `${local.computed_push_invoker_sa_id}@${var.project_id}.iam.gserviceaccount.com`)

	cases := []struct {
		name      string
		domain    string
		projectID string
	}{
		{name: "short_domain", domain: "payments", projectID: "proj-123"},
		{name: "exact_22_char_domain", domain: "aaaaaaaaaaaaaaaaaaaaaa", projectID: "proj-123"},
		{name: "long_23_char_domain", domain: "aaaaaaaaaaaaaaaaaaaaaaa", projectID: "proj-123"},
		{name: "long_trailing_hyphen_at_23", domain: "core-platform--billing-ops", projectID: "proj-123"},
		{name: "max_32_char_domain", domain: "enterprise-customer-billing-core", projectID: "proj-prod"},
	}

	re := regexp.MustCompile(`^[a-z0-9-]+@proj-[a-z0-9]+\.iam\.gserviceaccount\.com$`)
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			goEmail := validation.SharedPushInvokerSAEmail(tc.domain, tc.projectID)
			hclEmail := hclEquivalentPushInvokerSAEmail(tc.domain, tc.projectID)
			require.NotEmpty(t, goEmail)
			assert.Equal(t, goEmail, hclEmail)
			saPart := strings.Split(goEmail, "@")[0]
			assert.LessOrEqual(t, len(saPart), 30)
			assert.False(t, strings.HasSuffix(saPart, "-"))
			assert.Regexp(t, re, goEmail)
		})
	}
}

func parseExampleA2Files(t *testing.T, files []string) map[string]*hcl.File {
	t.Helper()
	// Fresh parser per parallel test invocation (hclparse.Parser.files is unsynchronized under -race).
	parser := hclparse.NewParser()
	parsed := make(map[string]*hcl.File, len(files))
	for _, f := range files {
		full := filepath.Join("..", "..", "examples", "shared_plane_a2_workflow", f)
		hf, diags := parser.ParseHCLFile(full)
		require.False(t, diags.HasErrors(), "failed parsing examples/shared_plane_a2_workflow/%s: %v", f, diags)
		parsed[f] = hf
	}
	return parsed
}

func TestExamples_SharedPlaneA2Workflow_AST(t *testing.T) {
	t.Parallel()

	files := parseExampleA2Files(t, []string{
		"versions.tf",
		"variables.tf",
		"main.tf",
		"outputs.tf",
	})

	t.Run("terraform_root_composition", func(t *testing.T) {
		t.Parallel()
		verStr := string(files["versions.tf"].Bytes)
		assert.Contains(t, verStr, `required_version = ">= 1.5.0"`)
		assert.Contains(t, verStr, "supercargo-dev/supercargo")
		assert.Contains(t, verStr, ">= 0.1.0")
		assert.Contains(t, verStr, "hashicorp/google")
		assert.Contains(t, verStr, ">= 6.0.0, < 8.0.0")

		vars := spVariablesMap(files["variables.tf"])
		for _, reqVar := range []string{
			"project_id", "region", "domain", "hub_address", "hub_oidc_audience",
			"shared_gateway_service_name", "shared_gateway_uri", "repair_bucket",
		} {
			assert.Contains(t, vars, reqVar, "examples/shared_plane_a2_workflow/variables.tf missing %s", reqVar)
		}

		mainFile := files["main.tf"]
		mainBody := mainFile.Body.(*hclsyntax.Body)

		googleProv := spFindBlock(mainBody, "provider", "google")
		require.NotNil(t, googleProv, "must configure provider google")
		assert.Equal(t, "var.project_id", strings.TrimSpace(spExprString(mainFile.Bytes, googleProv.Body.Attributes["project"].Expr)))
		assert.Equal(t, "var.region", strings.TrimSpace(spExprString(mainFile.Bytes, googleProv.Body.Attributes["region"].Expr)))

		scProv := spFindBlock(mainBody, "provider", "supercargo")
		require.NotNil(t, scProv, "must configure provider supercargo")
		assert.Equal(t, "var.hub_address", strings.TrimSpace(spExprString(mainFile.Bytes, scProv.Body.Attributes["hub_address"].Expr)))

		dsProducts := spFindBlock(mainBody, "data", "supercargo_shared_plane_products", "this")
		require.NotNil(t, dsProducts, "must query data.supercargo_shared_plane_products.this")
		assert.Equal(t, "var.domain", strings.TrimSpace(spExprString(mainFile.Bytes, dsProducts.Body.Attributes["domain"].Expr)))
		assert.Equal(t, "var.project_id", strings.TrimSpace(spExprString(mainFile.Bytes, dsProducts.Body.Attributes["project_id"].Expr)))

		modDomain := spFindBlock(mainBody, "module", "shared_domain")
		require.NotNil(t, modDomain, "must instantiate module.shared_domain")
		assert.Contains(t, spExprString(mainFile.Bytes, modDomain.Body.Attributes["source"].Expr), "../../modules/shared_domain")
		assert.Equal(t, "data.supercargo_shared_plane_products.this.products", strings.TrimSpace(spExprString(mainFile.Bytes, modDomain.Body.Attributes["products"].Expr)))
		assert.Equal(t, "var.shared_gateway_service_name", strings.TrimSpace(spExprString(mainFile.Bytes, modDomain.Body.Attributes["shared_gateway_service_name"].Expr)))
		assert.Equal(t, "var.shared_gateway_uri", strings.TrimSpace(spExprString(mainFile.Bytes, modDomain.Body.Attributes["shared_gateway_uri"].Expr)))

		modRelay := spFindBlock(mainBody, "module", "shared_repair_relay")
		require.NotNil(t, modRelay, "must instantiate module.shared_repair_relay")
		assert.Contains(t, spExprString(mainFile.Bytes, modRelay.Body.Attributes["source"].Expr), "../../modules/shared_repair_relay")
		assert.Equal(t, "module.shared_domain.push_invoker_service_account_email", strings.TrimSpace(spExprString(mainFile.Bytes, modRelay.Body.Attributes["push_invoker_sa_email"].Expr)))
		assert.Equal(t, "false", strings.TrimSpace(spExprString(mainFile.Bytes, modRelay.Body.Attributes["create_push_invoker_sa"].Expr)))
		assert.Contains(t, spExprString(mainFile.Bytes, modRelay.Body.Attributes["depends_on"].Expr), "module.shared_domain")

		outputs := spOutputsMap(files["outputs.tf"])
		for _, outName := range []string{
			"domain", "product_urns", "push_invoker_service_account_email",
			"raw_topic_name", "repair_relay_service_name", "repair_relay_service_url", "repair_gs_uri_prefix",
		} {
			assert.Contains(t, outputs, outName, "examples/shared_plane_a2_workflow/outputs.tf missing %s", outName)
		}
		assert.Contains(t, outputs["product_urns"], "data.supercargo_shared_plane_products.this.products")
	})

	t.Run("github_actions_workflow_contract", func(t *testing.T) {
		t.Parallel()
		wfPath := filepath.Join("..", "..", "examples", "shared_plane_a2_workflow", "shared-plane-converge.yml")
		raw, err := os.ReadFile(wfPath)
		require.NoError(t, err)

		var wf struct {
			On struct {
				WorkflowDispatch struct {
					Inputs map[string]any `yaml:"inputs"`
				} `yaml:"workflow_dispatch"`
				RepositoryDispatch struct {
					Types []string `yaml:"types"`
				} `yaml:"repository_dispatch"`
			} `yaml:"on"`
			Permissions map[string]string `yaml:"permissions"`
			Concurrency struct {
				Group            string `yaml:"group"`
				CancelInProgress bool   `yaml:"cancel-in-progress"`
			} `yaml:"concurrency"`
			Jobs map[string]struct {
				Steps []struct {
					Name string            `yaml:"name"`
					If   string            `yaml:"if"`
					Uses string            `yaml:"uses"`
					With map[string]any    `yaml:"with"`
					Env  map[string]string `yaml:"env"`
					Run  string            `yaml:"run"`
				} `yaml:"steps"`
			} `yaml:"jobs"`
		}
		require.NoError(t, yaml.Unmarshal(raw, &wf))

		assert.Contains(t, wf.On.WorkflowDispatch.Inputs, "domain")
		assert.Contains(t, wf.On.WorkflowDispatch.Inputs, "product_urn")
		assert.Contains(t, wf.On.WorkflowDispatch.Inputs, "allow_destructive_apply")
		assert.Contains(t, wf.On.WorkflowDispatch.Inputs, "break_glass_audit_note")
		assert.Contains(t, wf.On.RepositoryDispatch.Types, "supercargo-product-converge")

		assert.Equal(t, "read", wf.Permissions["contents"])
		assert.Equal(t, "write", wf.Permissions["id-token"])
		assert.False(t, wf.Concurrency.CancelInProgress, "cancel-in-progress must be false per domain")
		assert.Contains(t, wf.Concurrency.Group, "domain")

		convergeJob, ok := wf.Jobs["converge"]
		require.True(t, ok, "workflow must define jobs.converge")
		steps := convergeJob.Steps
		require.NotEmpty(t, steps)

		var authFound, setupFound bool
		var gateIdx, applyIdx, readyIdx, failedIdx = -1, -1, -1, -1
		for idx, st := range steps {
			if strings.HasPrefix(st.Uses, "google-github-actions/auth@") {
				authFound = true
			}
			if strings.HasPrefix(st.Uses, "hashicorp/setup-terraform@") {
				setupFound = true
				assert.Equal(t, false, st.With["terraform_wrapper"], "setup-terraform must set terraform_wrapper: false")
			}
			// Enforce zero direct ${{ inputs.* }} or ${{ github.event.client_payload.* }} injection inside run blocks
			assert.NotContains(t, st.Run, "${{ inputs.", "step %q must bind inputs via env: rather than inline interpolation", st.Name)
			assert.NotContains(t, st.Run, "${{ github.event.client_payload.", "step %q must bind client_payload via env: rather than inline interpolation", st.Name)

			if strings.Contains(st.Run, "./plan_gate.sh") {
				gateIdx = idx
				assert.NotContains(t, st.Run, "2> >(", "plan_gate step must capture stderr synchronously without async tee")
			}
			if strings.Contains(st.Run, "terraform apply") {
				applyIdx = idx
			}
			if strings.Contains(st.Run, "sc ops report-provisioning-state") && strings.Contains(st.Run, "--state READY") {
				readyIdx = idx
				assert.Contains(t, st.Env, "SUPERCARGO_HUB_URI", "READY step must bind SUPERCARGO_HUB_URI for sc CLI")
				assert.Contains(t, st.Env, "SUPERCARGO_HUB_IAP_CLIENT_ID", "READY step must bind optional SUPERCARGO_HUB_IAP_CLIENT_ID")
				assert.Contains(t, st.Run, "--product-urn")
				assert.Contains(t, st.Run, "--apply-run-id")
			}
			if strings.Contains(st.Run, "sc ops report-provisioning-state") && strings.Contains(st.Run, "--state FAILED") {
				failedIdx = idx
				assert.Contains(t, st.If, "failure()")
				assert.Contains(t, st.Env, "SUPERCARGO_HUB_URI", "FAILED step must bind SUPERCARGO_HUB_URI for sc CLI")
				assert.Contains(t, st.Env, "SUPERCARGO_HUB_IAP_CLIENT_ID", "FAILED step must bind optional SUPERCARGO_HUB_IAP_CLIENT_ID")
				assert.Contains(t, st.Run, "--product-urn")
				assert.Contains(t, st.Run, "--error")
				assert.Contains(t, st.Run, "--apply-run-id")
				assert.Contains(t, st.Run, "Bearer [REDACTED]")
				assert.Contains(t, st.Run, "planned_values.outputs.product_urns.value")
			}
		}

		assert.True(t, authFound, "workflow must authenticate via google-github-actions/auth")
		assert.True(t, setupFound, "workflow must configure hashicorp/setup-terraform")
		require.NotEqual(t, -1, gateIdx, "workflow must run ./plan_gate.sh")
		require.NotEqual(t, -1, applyIdx, "workflow must run terraform apply")
		assert.Less(t, gateIdx, applyIdx, "./plan_gate.sh must execute strictly before terraform apply")
		assert.NotEqual(t, -1, readyIdx, "workflow must report READY provisioning state")
		assert.NotEqual(t, -1, failedIdx, "workflow must report FAILED provisioning state on failure")
	})
}

func runPlanGate(t testing.TB, scriptPath string, args []string, envOverrides []string, stdinData string) (int, string, string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	cmd := exec.CommandContext(ctx, scriptPath, args...)
	if len(envOverrides) > 0 {
		cmd.Env = append(os.Environ(), envOverrides...)
	}
	if stdinData != "" {
		cmd.Stdin = strings.NewReader(stdinData)
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()
	if err == nil {
		return 0, stdout.String(), stderr.String()
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return exitErr.ExitCode(), stdout.String(), stderr.String()
	}
	t.Fatalf("failed executing %s: %v (stderr=%s)", scriptPath, err, stderr.String())
	return -1, stdout.String(), stderr.String()
}

func TestPlanGate_Script(t *testing.T) {
	t.Parallel()

	scriptPath, err := filepath.Abs(filepath.Join("..", "..", "examples", "shared_plane_a2_workflow", "plan_gate.sh"))
	require.NoError(t, err)

	info, err := os.Stat(scriptPath)
	require.NoError(t, err, "plan_gate.sh must exist")
	assert.NotZero(t, info.Mode()&0o111, "plan_gate.sh must have executable permission bits")

	syntaxCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	syntaxOut, syntaxErr := exec.CommandContext(syntaxCtx, "bash", "-n", scriptPath).CombinedOutput()
	require.NoError(t, syntaxErr, "bash -n failed: %s", string(syntaxOut))

	syntheticToken := "Bear" + "er " + "eyJsynthetic_test_token_12345"
	syntheticUpperToken := "BEAR" + "ER " + "eyJsynthetic_upper_token_67890"

	type planCase struct {
		name           string
		planBody       *string
		args           []string
		env            []string
		stdin          string
		wantExit       int
		wantStdoutSub  string
		wantStderrSub  string
		forbidTokenOut string
	}

	strPtr := func(s string) *string { return &s }

	cases := []planCase{
		{
			name:          "add_only_passes",
			planBody:      strPtr(`{"resource_changes":[{"address":"google_pubsub_topic.raw","change":{"actions":["create"]}}]}`),
			wantExit:      0,
			wantStdoutSub: "[PLAN-GATE] PASS: 0 destructive or replacement actions across 1 resource_changes",
		},
		{
			name:          "update_in_place_passes",
			planBody:      strPtr(`{"resource_changes":[{"address":"google_cloud_run_v2_service.repair_relay","change":{"actions":["update"]}},{"address":"google_storage_bucket_iam_member.repair_domain_viewer","change":{"actions":["no-op"]}}]}`),
			wantExit:      0,
			wantStdoutSub: "[PLAN-GATE] PASS: 0 destructive or replacement actions across 2 resource_changes",
		},
		{
			name:          "empty_resource_changes_passes",
			planBody:      strPtr(`{"resource_changes":[]}`),
			wantExit:      0,
			wantStdoutSub: "[PLAN-GATE] PASS: 0 destructive or replacement actions across 0 resource_changes",
		},
		{
			name:          "delete_rejected",
			planBody:      strPtr(`{"resource_changes":[{"address":"google_bigquery_table.dlq","change":{"actions":["delete"]}}]}`),
			wantExit:      1,
			wantStderrSub: "google_bigquery_table.dlq",
		},
		{
			name:          "replace_delete_create_rejected",
			planBody:      strPtr(`{"resource_changes":[{"address":"google_pubsub_subscription.raw_push","change":{"actions":["delete","create"]}}]}`),
			wantExit:      1,
			wantStderrSub: "delete,create",
		},
		{
			name:          "replace_create_delete_rejected",
			planBody:      strPtr(`{"resource_changes":[{"address":"google_service_account.push_invoker","change":{"actions":["create","delete"]}}]}`),
			wantExit:      1,
			wantStderrSub: "create,delete",
		},
		{
			name:          "missing_file_rejected",
			args:          []string{filepath.Join(t.TempDir(), "does-not-exist.json")},
			wantExit:      2,
			wantStderrSub: "[PLAN-GATE] ERROR:",
		},
		{
			name:          "empty_file_rejected",
			planBody:      strPtr(""),
			wantExit:      2,
			wantStderrSub: "[PLAN-GATE] ERROR:",
		},
		{
			name:          "invalid_json_rejected",
			planBody:      strPtr("{not valid json"),
			wantExit:      2,
			wantStderrSub: "[PLAN-GATE] ERROR:",
		},
		{
			name:          "missing_resource_changes_rejected",
			planBody:      strPtr(`{"format_version":"1.2"}`),
			wantExit:      2,
			wantStderrSub: "resource_changes",
		},
		{
			name:          "non_array_resource_changes_rejected",
			planBody:      strPtr(`{"resource_changes":{"bad":"object"}}`),
			wantExit:      2,
			wantStderrSub: "resource_changes",
		},
		{
			name:          "invalid_change_actions_missing",
			planBody:      strPtr(`{"resource_changes":[{"address":"x","change":{}}]}`),
			wantExit:      2,
			wantStderrSub: "change.actions",
		},
		{
			name:          "invalid_change_actions_non_string",
			planBody:      strPtr(`{"resource_changes":[{"address":"x","change":{"actions":[123]}}]}`),
			wantExit:      2,
			wantStderrSub: "change.actions",
		},
		{
			name:          "break_glass_missing_audit_note_rejected",
			planBody:      strPtr(`{"resource_changes":[{"address":"google_bigquery_table.dlq","change":{"actions":["delete"]}}]}`),
			args:          []string{"--allow-destructive", "true"},
			wantExit:      2,
			wantStderrSub: "[PLAN-GATE] ERROR:",
		},
		{
			name:          "break_glass_whitespace_audit_note_rejected",
			planBody:      strPtr(`{"resource_changes":[{"address":"google_bigquery_table.dlq","change":{"actions":["delete"]}}]}`),
			args:          []string{"--allow-destructive", "true", "--audit-note", "   \t  "},
			wantExit:      2,
			wantStderrSub: "[PLAN-GATE] ERROR:",
		},
		{
			name:          "break_glass_uppercase_TRUE_rejected",
			planBody:      strPtr(`{"resource_changes":[{"address":"google_bigquery_table.dlq","change":{"actions":["delete"]}}]}`),
			args:          []string{"--allow-destructive", "TRUE", "--audit-note", "INC-1"},
			wantExit:      2,
			wantStderrSub: "[PLAN-GATE] ERROR:",
		},
		{
			name:          "break_glass_malformed_json_still_fails",
			planBody:      strPtr("{broken"),
			args:          []string{"--allow-destructive", "true", "--audit-note", "INC-999"},
			wantExit:      2,
			wantStderrSub: "[PLAN-GATE] ERROR:",
		},
		{
			name:          "break_glass_valid_override_passes",
			planBody:      strPtr(`{"resource_changes":[{"address":"google_pubsub_subscription.raw_push","change":{"actions":["delete","create"]}}]}`),
			args:          []string{"--allow-destructive", "true", "--audit-note", "INC-4242 approved schema migration"},
			wantExit:      0,
			wantStdoutSub: "[PLAN-GATE] PASS (break-glass): 1 destructive action(s) approved with audit note.",
			wantStderrSub: "[PLAN-GATE] BREAK-GLASS OVERRIDE:",
		},
		{
			name:          "stdin_input_passes",
			args:          []string{"-"},
			stdin:         `{"resource_changes":[{"address":"google_cloud_run_v2_service.repair_relay","change":{"actions":["create"]}}]}`,
			wantExit:      0,
			wantStdoutSub: "[PLAN-GATE] PASS: 0 destructive or replacement actions across 1 resource_changes",
		},
		{
			name:           "bearer_scrubbed_in_break_glass_audit_note",
			planBody:       strPtr(`{"resource_changes":[{"address":"google_bigquery_table.dlq","change":{"actions":["delete"]}}]}`),
			env:            []string{"ALLOW_DESTRUCTIVE_APPLY=true", "BREAK_GLASS_AUDIT_NOTE=retry auth " + syntheticToken + " done"},
			wantExit:       0,
			wantStdoutSub:  "[PLAN-GATE] PASS (break-glass):",
			wantStderrSub:  "Bearer [REDACTED]",
			forbidTokenOut: syntheticToken,
		},
		{
			name:           "uppercase_BEARER_scrubbed_in_break_glass_audit_note",
			planBody:       strPtr(`{"resource_changes":[{"address":"google_bigquery_table.dlq","change":{"actions":["delete"]}}]}`),
			env:            []string{"ALLOW_DESTRUCTIVE_APPLY=true", "BREAK_GLASS_AUDIT_NOTE=retry auth " + syntheticUpperToken + " done"},
			wantExit:       0,
			wantStdoutSub:  "[PLAN-GATE] PASS (break-glass):",
			wantStderrSub:  "Bearer [REDACTED]",
			forbidTokenOut: syntheticUpperToken,
		},
		{
			name:           "bearer_scrubbed_in_error_path",
			args:           []string{filepath.Join(t.TempDir(), "missing_"+syntheticToken+".json")},
			wantExit:       2,
			wantStderrSub:  "Bearer [REDACTED]",
			forbidTokenOut: syntheticToken,
		},
	}

	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			args := append([]string{}, tc.args...)
			if tc.planBody != nil {
				planPath := filepath.Join(t.TempDir(), "tfplan.json")
				require.NoError(t, os.WriteFile(planPath, []byte(*tc.planBody), 0o600))
				args = append(args, planPath)
			}

			code, stdout, stderr := runPlanGate(t, scriptPath, args, tc.env, tc.stdin)
			assert.Equal(t, tc.wantExit, code, "stdout=%q stderr=%q", stdout, stderr)
			if tc.wantStdoutSub != "" {
				assert.Contains(t, stdout, tc.wantStdoutSub)
			}
			if tc.wantStderrSub != "" {
				assert.Contains(t, stderr, tc.wantStderrSub)
			}
			if tc.forbidTokenOut != "" {
				assert.NotContains(t, stdout, tc.forbidTokenOut)
				assert.NotContains(t, stderr, tc.forbidTokenOut)
			}
		})
	}
}

func FuzzPlanGate_JSONInputs(f *testing.F) {
	f.Add([]byte(`{"resource_changes":[]}`))
	f.Add([]byte(`{"resource_changes":[{"address":"r","change":{"actions":["create"]}}]}`))
	f.Add([]byte(`{"resource_changes":[{"address":"r","change":{"actions":["delete"]}}]}`))
	f.Add([]byte(`{"resource_changes":[{"address":"r","change":{"actions":["delete","create"]}}]}`))
	f.Add([]byte(`{"resource_changes":[{"address":"r","change":{"actions":["create","delete"]}}]}`))
	f.Add([]byte(`{}`))
	f.Add([]byte(`{"resource_changes":null}`))
	f.Add([]byte(`{"resource_changes":[{"address":"r","change":{"actions":[123]}}]}`))
	f.Add([]byte(`not-json`))
	f.Add([]byte(``))

	scriptPath, err := filepath.Abs(filepath.Join("..", "..", "examples", "shared_plane_a2_workflow", "plan_gate.sh"))
	if err != nil {
		f.Fatalf("resolve plan_gate.sh: %v", err)
	}

	f.Fuzz(func(t *testing.T, payload []byte) {
		planPath := filepath.Join(t.TempDir(), "fuzz-tfplan.json")
		if err := os.WriteFile(planPath, payload, 0o600); err != nil {
			t.Fatalf("write fuzz plan: %v", err)
		}

		code, stdout, stderr := runPlanGate(t, scriptPath, []string{planPath}, []string{"ALLOW_DESTRUCTIVE_APPLY=false", "BREAK_GLASS_AUDIT_NOTE="}, "")
		if code != 0 {
			return
		}

		// Invariant: exit 0 without break-glass MUST ONLY happen for valid JSON with an array resource_changes
		// where every element has a string array change.actions containing zero "delete" entries.
		var parsed struct {
			ResourceChanges *[]struct {
				Change *struct {
					Actions *[]string `json:"actions"`
				} `json:"change"`
			} `json:"resource_changes"`
		}
		if err := json.Unmarshal(payload, &parsed); err != nil || parsed.ResourceChanges == nil {
			t.Fatalf("plan_gate exited 0 on non-conforming JSON %q (stdout=%q stderr=%q)", string(payload), stdout, stderr)
		}
		for _, rc := range *parsed.ResourceChanges {
			if rc.Change == nil || rc.Change.Actions == nil || len(*rc.Change.Actions) == 0 {
				t.Fatalf("plan_gate exited 0 with invalid change.actions in %q", string(payload))
			}
			for _, act := range *rc.Change.Actions {
				if act == "delete" {
					t.Fatalf("plan_gate exited 0 despite destructive action in %q", string(payload))
				}
			}
		}
	})
}
