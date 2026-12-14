package provider

import (
	"context"
	"fmt"
	"strings"
	"testing"

	hubv1 "github.com/supercargo-dev/core/gen/go/hub/v1"
	"github.com/supercargo-dev/core/pkg/validation"
)

const fuzzBearerAlphabet = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789._~-"

func fuzzBearerToken(seed string, minLen int) string {
	b := make([]byte, 0, max(len(seed), minLen))
	for i := 0; i < len(seed); i++ {
		b = append(b, fuzzBearerAlphabet[int(seed[i])%len(fuzzBearerAlphabet)])
	}
	for i := 0; len(b) < minLen; i++ {
		b = append(b, fuzzBearerAlphabet[(i*7+13)%len(fuzzBearerAlphabet)])
	}
	return string(b)
}

func FuzzSharedPlaneProducts(f *testing.F) {
	f.Add("payments", "READY", "sc-central-prod", "card-auth", "urn:supercargo:hub:product:card-auth", "mysecretjwt123")
	f.Add("enterprise-payments-platform-eu", "PROVISIONING_STATE_PENDING", "proj-1", "my-slug", "urn:supercargo:hub:product:my-slug:v2", "tok_abc_xyz")
	f.Add("", "", "", "", "", "bearer-payload-999")
	f.Add("INVALID", "BOGUS", "bad proj", "a-b-c", "urn:p", "jwt_token_value")

	f.Fuzz(func(t *testing.T, domain, provState, projectID, slug, urn, secretSeed string) {
		ctx := context.Background()
		secret := fuzzBearerToken(secretSeed, 12)

		// 1. Pre-RPC provisioning state parser must never panic and must mask Bearer tokens on error.
		parsedState, err := parseProvisioningStateFilter(provState)
		if err != nil {
			safe := scrubSharedPlaneError(fmt.Errorf("Authorization: Bearer %s: %w", secret, err))
			if strings.Contains(safe, secret) {
				t.Fatalf("scrubSharedPlaneError leaked secret %q in %q", secret, safe)
			}
			if !strings.Contains(safe, "Bearer [REDACTED]") {
				t.Fatalf("expected Bearer [REDACTED] in %q", safe)
			}
		}

		// 2. Domain validator + scrubber must never panic and must produce deterministic ID.
		if err := validation.ValidateDomainSlug(domain); err != nil {
			safe := scrubSharedPlaneError(fmt.Errorf("Authorization: Bearer %s: %w", secret, err))
			if strings.Contains(safe, secret) {
				t.Fatalf("domain scrubber leaked secret %q in %q", secret, safe)
			}
			if !strings.Contains(safe, "Bearer [REDACTED]") {
				t.Fatalf("expected Bearer [REDACTED] in %q", safe)
			}
		} else if domain != "" {
			id := buildSharedPlaneDataSourceID(domain, parsedState)
			if !strings.HasPrefix(id, "shared-plane:") {
				t.Fatalf("unexpected data source id %q", id)
			}
		}

		// 3. Product model building + sorting invariance under reverse permutation.
		pA := &hubv1.SharedPlaneProduct{
			Domain:      domain,
			ProductSlug: slug,
			Manifest: &hubv1.ProductManifest{
				Meta: &hubv1.ProductMeta{Urn: urn + ":a"},
			},
			InternalTables: []*hubv1.SharedPlaneTableSpec{
				{InputPortName: "port_z", ContractUrn: "urn:c:2", RecordName: "rec_z"},
				{InputPortName: "port_a", ContractUrn: "urn:c:1", RecordName: "rec_a"},
			},
		}
		pB := &hubv1.SharedPlaneProduct{
			Domain:      "alpha",
			ProductSlug: "alpha-slug",
			Manifest: &hubv1.ProductManifest{
				Meta: &hubv1.ProductMeta{Urn: urn + ":b"},
			},
			InternalTables: []*hubv1.SharedPlaneTableSpec{
				{InputPortName: "port_m", ContractUrn: "urn:c:1", RecordName: "rec_m"},
			},
		}

		mA, err := buildSharedPlaneProductModel(ctx, pA, projectID)
		if err != nil {
			t.Fatalf("unexpected buildSharedPlaneProductModel error for pA: %v", err)
		}
		mB, err := buildSharedPlaneProductModel(ctx, pB, projectID)
		if err != nil {
			t.Fatalf("unexpected buildSharedPlaneProductModel error for pB: %v", err)
		}

		order1 := []sharedPlaneProductModel{mA, mB}
		order2 := []sharedPlaneProductModel{mB, mA}
		sortSharedPlaneProducts(order1)
		sortSharedPlaneProducts(order2)

		if len(order1) != len(order2) {
			t.Fatalf("sorted length mismatch")
		}
		for i := range order1 {
			if order1[i].Domain.ValueString() != order2[i].Domain.ValueString() ||
				order1[i].Slug.ValueString() != order2[i].Slug.ValueString() ||
				order1[i].URN.ValueString() != order2[i].URN.ValueString() {
				t.Fatalf("sort invariance violated at index %d: %+v vs %+v", i, order1[i], order2[i])
			}
		}
	})
}
