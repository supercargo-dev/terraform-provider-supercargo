package provider_test

import (
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/supercargo-dev/core/pkg/validation"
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
		assert.Contains(t, locals["computed_push_invoker_sa_id"], "regexreplace(substr(local.candidate_push_sa_id, 0, 23)")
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
	assert.Contains(t, locals["computed_push_invoker_sa_id"], `regexreplace(substr(local.candidate_push_sa_id, 0, 23), "-+$", "")`)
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
