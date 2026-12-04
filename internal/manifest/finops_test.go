package manifest

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/supercargo-dev/core/pkg/validation"
)

func TestExtractViewQuery_OptionsAndQuotes(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		sql  string
		want string
	}{
		{
			name: "options with labels array before AS and CTE with AS inside string literal",
			sql: "CREATE OR REPLACE VIEW `analytics-prod.commerce_orders.orders_v2`\n" +
				"OPTIONS(\n" +
				"  labels = [\n" +
				"    (\"sc_archetype\", \"sadp\"),\n" +
				"    (\"sc_cost_center\", \"cc-4199\"),\n" +
				"    (\"sc_domain\", \"commerce\"),\n" +
				"    (\"sc_product\", \"orders\"),\n" +
				"    (\"sc_team\", \"revenue-ops\")\n" +
				"  ]\n" +
				") AS\n" +
				"WITH ranked AS (\n" +
				"  SELECT 'foo AS bar' AS label_col, id FROM `analytics-prod.orders_internal.raw_orders`\n" +
				")\n" +
				"SELECT * FROM ranked;\n",
			want: "WITH ranked AS (\n" +
				"  SELECT 'foo AS bar' AS label_col, id FROM `analytics-prod.orders_internal.raw_orders`\n" +
				")\n" +
				"SELECT * FROM ranked",
		},
		{
			name: "options with single-quoted AS literal and nested parens",
			sql:  "CREATE OR REPLACE VIEW `p.d.v` OPTIONS(description = 'alpha ''AS'' beta (x AS y)', labels = [(\"a\", \"b\")]) AS SELECT 'x AS y' AS val;",
			want: "SELECT 'x AS y' AS val",
		},
		{
			name: "options with SQL comments containing AS before real AS",
			sql:  "CREATE VIEW `p.d.as_view` /* ignore AS here */\nOPTIONS(\n  -- comment AS inside options\n  labels = [(\"k\", \"v\")]\n) AS SELECT 1 AS ok;",
			want: "SELECT 1 AS ok",
		},
		{
			name: "plain CREATE VIEW without OPTIONS",
			sql:  "CREATE VIEW `p.d.my_view` AS SELECT 'hello AS world' AS greeting;",
			want: "SELECT 'hello AS world' AS greeting",
		},
		{
			name: "already unwrapped SELECT",
			sql:  "  SELECT id, 'a AS b' AS x FROM t ; ",
			want: "SELECT id, 'a AS b' AS x FROM t",
		},
		{
			name: "already unwrapped WITH",
			sql:  "WITH cte AS (SELECT 1) SELECT * FROM cte;",
			want: "WITH cte AS (SELECT 1) SELECT * FROM cte",
		},
	}

	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := ExtractViewQuery(tc.sql)
			assert.Equal(t, tc.want, got)
		})
	}
}

func TestResolveFinOpsLabels_ManifestAndOverrides(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	manifestPath := filepath.Join(dir, "orders.product.sc.yaml")
	manifestYAML := `apiVersion: supercargo.dev/v1
kind: DataProduct
urn: urn:supercargo:hub:product:orders
archetype: PRODUCT_ARCHETYPE_CONSUMER_ALIGNED
meta:
  name: Orders Ledger
  domain: commerce
  archetype: PRODUCT_ARCHETYPE_SOURCE_ALIGNED
  owner:
    team_name: revenue-ops
    email: revenue-ops@example.com
  labels:
    sc_ca_blast_radius: "12"
    sc_ce_dependencies: "4"
    sc_instability_tier: low
  finops:
    cost_center: cc-4199
    domain: fallback-domain
    labels:
      tier_group: core-ledger
sla:
  tier: SLA_TIER_1_MISSION_CRITICAL
  freshness: 15m
outputs:
  - name: orders_v2
    lens: replica
`
	require.NoError(t, os.WriteFile(manifestPath, []byte(manifestYAML), 0644))

	m, err := Load(manifestPath)
	require.NoError(t, err)

	res, err := ResolveFinOpsLabels(m, FinOpsResolveOptions{
		ManifestPath: manifestPath,
	})
	require.NoError(t, err)
	assert.Equal(t, "orders", res.Product)
	assert.Equal(t, "revenue-ops", res.Team)
	assert.Equal(t, "commerce", res.Domain)
	assert.Equal(t, "cc-4199", res.CostCenter)
	assert.Equal(t, "sadp", res.Archetype)
	assert.Equal(t, "tier_1", res.SLATier)
	assert.Equal(t, map[string]string{
		"sc_product":          "orders",
		"sc_team":             "revenue-ops",
		"sc_domain":           "commerce",
		"sc_archetype":        "sadp",
		"sc_sla_tier":         "tier_1",
		"sc_cost_center":      "cc-4199",
		"sc_instability_tier": "low",
		"tier_group":          "core-ledger",
	}, res.Labels)
	assert.NotContains(t, res.Labels, "sc_ca_blast_radius")
	assert.NotContains(t, res.Labels, "sc_ce_dependencies")

	// Overrides normalize through CompileFinOpsLabels with zero HCL drift.
	overridden, err := ResolveFinOpsLabels(m, FinOpsResolveOptions{
		ManifestPath:       manifestPath,
		DomainOverride:     "Finance & Billing",
		CostCenterOverride: "CC-9001",
	})
	require.NoError(t, err)
	assert.Equal(t, "finance_billing", overridden.Domain)
	assert.Equal(t, "cc-9001", overridden.CostCenter)
	assert.Equal(t, "finance_billing", overridden.Labels["sc_domain"])
	assert.Equal(t, "cc-9001", overridden.Labels["sc_cost_center"])
}

func TestResolveFinOpsLabels_PreBuildTeamDiscoveryAndLockfileParity(t *testing.T) {
	t.Parallel()

	t.Run("pre-build sibling team discovery matches post-build lockfile", func(t *testing.T) {
		t.Parallel()
		wsRoot := t.TempDir()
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
  api_token: "Bearer ya29.team-secret-should-not-leak"
`
		require.NoError(t, os.WriteFile(filepath.Join(wsRoot, "teams", "revenue-ops.yaml"), []byte(teamYAML), 0644))

		manifestPath := filepath.Join(wsRoot, "products", "revenue", "orders.product.sc.yaml")
		manifestYAML := `apiVersion: supercargo.dev/v1
kind: DataProduct
urn: urn:supercargo:hub:product:orders
meta:
  name: Orders Ledger
  archetype: sadp
  owner:
    team_name: revenue-ops
sla:
  tier: tier_2
`
		require.NoError(t, os.WriteFile(manifestPath, []byte(manifestYAML), 0644))

		m, err := Load(manifestPath)
		require.NoError(t, err)

		// Pre-build: no .supercargo/lock exists yet.
		preBuild, err := ResolveFinOpsLabels(m, FinOpsResolveOptions{
			ManifestPath: manifestPath,
		})
		require.NoError(t, err)
		assert.Equal(t, "revenue", preBuild.Domain)
		assert.Equal(t, "cc-4100", preBuild.CostCenter)
		assert.Equal(t, "revenue-ops", preBuild.Team)
		assert.Equal(t, "sadp", preBuild.Archetype)
		assert.Equal(t, "tier_2", preBuild.SLATier)

		// Post-build: write compiled ODPS lockfile and remove sibling team dir to prove ODPS enrichment works.
		lockDir := filepath.Join(wsRoot, ".supercargo", "lock", "orders")
		require.NoError(t, os.MkdirAll(lockDir, 0755))
		odpsYAML := `apiVersion: v1.1.0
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
    sc_sla_tier: tier_2
    sc_team: revenue-ops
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
        sc_sla_tier: tier_2
        sc_team: revenue-ops
`
		require.NoError(t, os.WriteFile(filepath.Join(lockDir, "dataproduct.odps.yaml"), []byte(odpsYAML), 0644))
		require.NoError(t, os.RemoveAll(filepath.Join(wsRoot, "teams")))

		postBuild, err := ResolveFinOpsLabels(m, FinOpsResolveOptions{
			ManifestPath: manifestPath,
			LockDir:      lockDir,
		})
		require.NoError(t, err)
		assert.Equal(t, preBuild.Domain, postBuild.Domain)
		assert.Equal(t, preBuild.CostCenter, postBuild.CostCenter)
		assert.Equal(t, preBuild.Team, postBuild.Team)
		assert.Equal(t, preBuild.Labels, postBuild.Labels)
	})

	t.Run("discovers all team file patterns without workspace marker", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		require.NoError(t, os.MkdirAll(filepath.Join(root, "products"), 0755))
		teamYAML := `name: platform-data
metadata:
  domain: core-platform
  cost_center: "1234"
`
		require.NoError(t, os.WriteFile(filepath.Join(root, "platform-data.team.sc.yaml"), []byte(teamYAML), 0644))
		manifestPath := filepath.Join(root, "products", "ledger.product.sc.yaml")
		require.NoError(t, os.WriteFile(manifestPath, []byte(`apiVersion: supercargo.dev/v1
kind: DataProduct
urn: urn:supercargo:hub:product:ledger
meta:
  name: Ledger
  owner:
    team_name: platform-data
`), 0644))

		m, err := Load(manifestPath)
		require.NoError(t, err)
		res, err := ResolveFinOpsLabels(m, FinOpsResolveOptions{ManifestPath: manifestPath})
		require.NoError(t, err)
		assert.Equal(t, "core-platform", res.Domain)
		assert.Equal(t, "1234", res.CostCenter)
	})

	t.Run("rejects symlink escaping workspace boundary (RC-01)", func(t *testing.T) {
		t.Parallel()
		outsideDir := t.TempDir()
		outsideTeam := filepath.Join(outsideDir, "evil.yaml")
		require.NoError(t, os.WriteFile(outsideTeam, []byte("name: evil\nmetadata:\n  domain: pwned\n"), 0644))

		wsRoot := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(wsRoot, "supercargo.workspace.yaml"), []byte("apiVersion: supercargo.dev/v1\nkind: Workspace\n"), 0644))
		require.NoError(t, os.MkdirAll(filepath.Join(wsRoot, "teams"), 0755))
		if err := os.Symlink(outsideTeam, filepath.Join(wsRoot, "teams", "evil.yaml")); err != nil {
			t.Skipf("symlinks unavailable: %v", err)
		}

		manifestPath := filepath.Join(wsRoot, "orders.product.sc.yaml")
		require.NoError(t, os.WriteFile(manifestPath, []byte(`apiVersion: supercargo.dev/v1
kind: DataProduct
urn: urn:supercargo:hub:product:orders
meta:
  name: Orders
  owner:
    team_name: evil
`), 0644))

		m, err := Load(manifestPath)
		require.NoError(t, err)
		_, err = ResolveFinOpsLabels(m, FinOpsResolveOptions{ManifestPath: manifestPath})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "escapes")
	})

	t.Run("rejects symlinked dataproduct.odps.yaml escaping lock_dir (RC-01)", func(t *testing.T) {
		t.Parallel()
		outside := t.TempDir()
		outsideODPS := filepath.Join(outside, "dataproduct.odps.yaml")
		require.NoError(t, os.WriteFile(outsideODPS, []byte("apiVersion: v1.1.0\nkind: DataProduct\nid: urn:supercargo:hub:product:orders\n"), 0644))

		wsRoot := t.TempDir()
		lockDir := filepath.Join(wsRoot, ".supercargo", "lock", "orders")
		require.NoError(t, os.MkdirAll(lockDir, 0755))
		if err := os.Symlink(outsideODPS, filepath.Join(lockDir, "dataproduct.odps.yaml")); err != nil {
			t.Skipf("symlinks unavailable: %v", err)
		}

		manifestPath := filepath.Join(wsRoot, "orders.product.sc.yaml")
		require.NoError(t, os.WriteFile(manifestPath, []byte(`apiVersion: supercargo.dev/v1
kind: DataProduct
urn: urn:supercargo:hub:product:orders
meta:
  name: Orders
`), 0644))
		m, err := Load(manifestPath)
		require.NoError(t, err)
		_, err = ResolveFinOpsLabels(m, FinOpsResolveOptions{ManifestPath: manifestPath, LockDir: lockDir})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "escapes")
	})
}

func TestResolveFinOpsLabels_FailClosedAndSecretMasking(t *testing.T) {
	t.Parallel()

	t.Run("high cardinality commit SHA fails closed", func(t *testing.T) {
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
      release_ref: 4e1c9d0a771b238a991c
`), 0644))
		m, err := Load(manifestPath)
		require.NoError(t, err)
		_, err = ResolveFinOpsLabels(m, FinOpsResolveOptions{ManifestPath: manifestPath})
		require.Error(t, err)
		assert.Contains(t, err.Error(), validation.CodeFinOpsHighCardinality)
	})

	t.Run("reserved key override fails closed", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		manifestPath := filepath.Join(dir, "orders.product.sc.yaml")
		require.NoError(t, os.WriteFile(manifestPath, []byte(`apiVersion: supercargo.dev/v1
kind: DataProduct
urn: urn:supercargo:hub:product:orders
meta:
  name: Orders
  finops:
    labels:
      sc_domain: hijacked
`), 0644))
		m, err := Load(manifestPath)
		require.NoError(t, err)
		_, err = ResolveFinOpsLabels(m, FinOpsResolveOptions{ManifestPath: manifestPath})
		require.Error(t, err)
		assert.Contains(t, err.Error(), validation.CodeFinOpsReservedOverride)
	})

	t.Run("exceeding 64 GCP labels fails closed", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		manifestPath := filepath.Join(dir, "orders.product.sc.yaml")
		var b strings.Builder
		b.WriteString("apiVersion: supercargo.dev/v1\nkind: DataProduct\nurn: urn:supercargo:hub:product:orders\nmeta:\n  name: Orders\n  domain: commerce\n  finops:\n    labels:\n")
		for i := 0; i < 61; i++ {
			b.WriteString(fmt.Sprintf("      custom_k_%02d: val_%02d\n", i, i))
		}
		require.NoError(t, os.WriteFile(manifestPath, []byte(b.String()), 0644))
		m, err := Load(manifestPath)
		require.NoError(t, err)
		_, err = ResolveFinOpsLabels(m, FinOpsResolveOptions{ManifestPath: manifestPath})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "exceed GCP maximum of 64")
	})

	t.Run("secret values fail closed and scrub Bearer tokens", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		manifestPath := filepath.Join(dir, "orders.product.sc.yaml")
		require.NoError(t, os.WriteFile(manifestPath, []byte(`apiVersion: supercargo.dev/v1
kind: DataProduct
urn: urn:supercargo:hub:product:orders
meta:
  name: Orders
  domain: commerce
`), 0644))
		m, err := Load(manifestPath)
		require.NoError(t, err)

		_, err = ResolveFinOpsLabels(m, FinOpsResolveOptions{
			ManifestPath:   manifestPath,
			DomainOverride: "Bearer ya29.super-secret-oauth-token",
		})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "Bearer [REDACTED]")
		assert.NotContains(t, err.Error(), "ya29.super-secret-oauth-token")
	})
}

func TestResolveFinOpsLabels_CanonicalTypeMatrix(t *testing.T) {
	t.Parallel()

	matrix := []struct {
		name           string
		domain         any
		costCenter     any
		team           any
		slaTier        any
		expectErr      bool
		wantDomain     string
		wantCostCenter string
		wantTeam       string
		wantSLATier    string
	}{
		{
			name:           "zero values empty string and nil",
			domain:         "",
			costCenter:     nil,
			team:           "",
			slaTier:        "",
			wantDomain:     "unspecified",
			wantCostCenter: "",
			wantTeam:       "unassigned",
			wantSLATier:    "unspecified",
		},
		{
			name:           "numeric cost_center and SLA tier 4",
			domain:         "Revenue & Ops / EU",
			costCenter:     1234,
			team:           "RevOps",
			slaTier:        "SLA_TIER_4_NON_CRITICAL",
			wantDomain:     "revenue_ops_eu",
			wantCostCenter: "1234",
			wantTeam:       "revops",
			wantSLATier:    "tier_4",
		},
		{
			name:       "punctuation-only team fails closed",
			domain:     "commerce",
			costCenter: "cc-100",
			team:       "---",
			slaTier:    "tier_1",
			expectErr:  true,
		},
		{
			name:       "boolean false domain fails closed or resolves cleanly when non-empty",
			domain:     false,
			costCenter: 0,
			team:       "",
			slaTier:    "",
			// "false" is a valid RFC-1035 token when coerced via fmt, whereas "0" for cost_center is valid numeric org ID
			wantDomain:     "false",
			wantCostCenter: "0",
			wantTeam:       "unassigned",
			wantSLATier:    "unspecified",
		},
	}

	for _, tc := range matrix {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			manifestPath := filepath.Join(dir, "orders.product.sc.yaml")
			var b strings.Builder
			b.WriteString("apiVersion: supercargo.dev/v1\nkind: DataProduct\nurn: urn:supercargo:hub:product:orders\nmeta:\n  name: Orders\n")
			if tc.team != nil && fmt.Sprint(tc.team) != "" {
				b.WriteString(fmt.Sprintf("  owner:\n    team_name: %q\n", fmt.Sprint(tc.team)))
			}
			if tc.slaTier != nil && fmt.Sprint(tc.slaTier) != "" {
				b.WriteString(fmt.Sprintf("sla:\n  tier: %q\n", fmt.Sprint(tc.slaTier)))
			}
			require.NoError(t, os.WriteFile(manifestPath, []byte(b.String()), 0644))

			m, err := Load(manifestPath)
			require.NoError(t, err)

			var domOverride, ccOverride string
			if tc.domain != nil {
				domOverride = fmt.Sprint(tc.domain)
			}
			if tc.costCenter != nil {
				ccOverride = fmt.Sprint(tc.costCenter)
			}

			res, err := ResolveFinOpsLabels(m, FinOpsResolveOptions{
				ManifestPath:       manifestPath,
				DomainOverride:     domOverride,
				CostCenterOverride: ccOverride,
			})
			if tc.expectErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tc.wantDomain, res.Domain)
			assert.Equal(t, tc.wantCostCenter, res.CostCenter)
			assert.Equal(t, tc.wantTeam, res.Team)
			assert.Equal(t, tc.wantSLATier, res.SLATier)
			if tc.wantCostCenter == "" {
				assert.NotContains(t, res.Labels, "sc_cost_center")
			} else {
				assert.Equal(t, tc.wantCostCenter, res.Labels["sc_cost_center"])
			}
		})
	}
}
