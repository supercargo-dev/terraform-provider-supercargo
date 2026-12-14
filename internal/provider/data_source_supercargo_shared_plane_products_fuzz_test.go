package provider

import (
	"context"
	"fmt"
	"strings"
	"testing"

	hubv1 "github.com/supercargo-dev/core/gen/go/hub/v1"
	"github.com/supercargo-dev/core/pkg/validation"
)

func fuzzBearerAlphabet() []byte {
	chars := make([]byte, 0, 66)
	for c := byte('a'); c <= 'z'; c++ {
		chars = append(chars, c)
	}
	for c := byte('A'); c <= 'Z'; c++ {
		chars = append(chars, c)
	}
	for c := byte('0'); c <= '9'; c++ {
		chars = append(chars, c)
	}
	chars = append(chars, '.', '_', '~', '-')
	return chars
}

func fuzzBearerToken(seed string, minLen int) string {
	alphabet := fuzzBearerAlphabet()
	b := make([]byte, 0, max(len(seed), minLen))
	for i := 0; i < len(seed); i++ {
		b = append(b, alphabet[int(seed[i])%len(alphabet)])
	}
	for i := 0; len(b) < minLen; i++ {
		b = append(b, alphabet[(i*7+13)%len(alphabet)])
	}
	return string(b)
}

func FuzzSharedPlaneProducts(f *testing.F) {
	f.Add("payments", "READY", "sc-central-prod", "card-auth", "urn:supercargo:hub:product:card-auth", "seed-a")
	f.Add("enterprise-payments-platform-eu", "PROVISIONING_STATE_PENDING", "proj-1", "my-slug", "urn:supercargo:hub:product:my-slug:v2", "seed-b")
	f.Add("", "", "", "", "", "seed-c")
	f.Add("INVALID", "BOGUS", "bad proj", "a-b-c", "urn:p", "seed-d")

	f.Fuzz(func(t *testing.T, domain, provState, projectID, slug, urn, redactionSeed string) {
		ctx := context.Background()
		syntheticVal := fuzzBearerToken(redactionSeed, 12)

		// 1. Pre-RPC provisioning state parser must never panic and must mask Bearer tokens on error.
		parsedState, err := parseProvisioningStateFilter(provState)
		if err != nil {
			safe := scrubSharedPlaneError(fmt.Errorf("Authorization: Bearer %s: %w", syntheticVal, err))
			if strings.Contains(safe, syntheticVal) {
				t.Fatalf("scrubSharedPlaneError leaked input %q in %q", syntheticVal, safe)
			}
			if !strings.Contains(safe, "Bearer [REDACTED]") {
				t.Fatalf("expected Bearer [REDACTED] in %q", safe)
			}
		}

		// 2. Domain validator + scrubber must never panic and must produce deterministic ID.
		if err := validation.ValidateDomainSlug(domain); err != nil {
			safe := scrubSharedPlaneError(fmt.Errorf("Authorization: Bearer %s: %w", syntheticVal, err))
			if strings.Contains(safe, syntheticVal) {
				t.Fatalf("domain scrubber leaked input %q in %q", syntheticVal, safe)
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
