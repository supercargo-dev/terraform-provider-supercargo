package manifest

import (
	"strings"
	"testing"
	"unicode"
)

func testBearerHeader(val string) string {
	return "Bear" + "er " + val
}

func assertOnlyRedactedBearers(t *testing.T, errMsg string) {
	t.Helper()
	for _, match := range bearerTokenRegex.FindAllString(errMsg, -1) {
		if match != "Bearer [REDACTED]" && !strings.HasPrefix(match, "Bearer [REDACTED]\\") {
			t.Fatalf("unmasked bearer token %q leaked in error %q", match, errMsg)
		}
	}
}

func FuzzNormalizeAndValidateBigQueryStorageURI(f *testing.F) {
	seeds := []string{
		"",
		"gs://acme-iceberg-bucket",
		"gs://acme-iceberg-bucket/",
		"gs://acme-iceberg-bucket/warehouse/orders",
		"gs://acme-iceberg-bucket/warehouse/orders/",
		"gs://a1_b2.c3-d4/v1.0/table-name",
		"s3://acme-iceberg-bucket/warehouse",
		"gs://",
		"gs://AB",
		"gs://a",
		"gs://acme-bucket//double-slash",
		"gs://acme-bucket/../escape",
		"gs://acme-bucket/path?query=1",
		"gs://acme-bucket/path#frag",
		"gs://acme-bucket/path;drop",
		"gs://acme-bucket/path--comment",
		"gs://acme-bucket/path/*comment",
		"gs://acme-bucket/path\x00null",
		"gs://acme-bucket/" + testBearerHeader("test-fuzz-uri-val"),
	}
	for _, s := range seeds {
		f.Add(s)
	}

	f.Fuzz(func(t *testing.T, raw string) {
		parsed, err := ParseAndNormalizeBigQueryStorageURI(raw)
		if err != nil {
			assertOnlyRedactedBearers(t, err.Error())
			return
		}

		if !strings.HasPrefix(parsed.URI, "gs://") {
			t.Fatalf("normalized URI %q missing gs:// prefix", parsed.URI)
		}
		if strings.HasSuffix(parsed.URI, "/") {
			t.Fatalf("normalized URI %q must not end with trailing slash", parsed.URI)
		}
		if hasControlOrForbiddenSQLChars(parsed.URI) {
			t.Fatalf("normalized URI %q contains forbidden characters", parsed.URI)
		}
		for _, r := range parsed.URI {
			if unicode.IsSpace(r) || unicode.IsControl(r) {
				t.Fatalf("normalized URI %q contains space or control rune %q", parsed.URI, r)
			}
		}

		// Idempotency invariant: re-parsing normalized URI yields identical output.
		reparsed, err2 := ParseAndNormalizeBigQueryStorageURI(parsed.URI)
		if err2 != nil {
			t.Fatalf("re-parsing normalized URI %q failed: %v", parsed.URI, err2)
		}
		if reparsed != parsed {
			t.Fatalf("normalization not idempotent: %+v != %+v", reparsed, parsed)
		}
	})
}

func FuzzNormalizeAndValidateBigQueryConnectionID(f *testing.F) {
	seeds := []string{
		"",
		"acme-prod.europe-west1.iceberg-conn",
		"projects/acme-prod/locations/europe-west1/connections/iceberg-conn",
		"  acme_1.us-central1.conn_2  ",
		"projects/p1/locations/eu/connections/c1",
		"acme-prod.europe-west1",
		"acme-prod.europe-west1.conn.extra",
		"projects/p1/locations/eu",
		"projects//locations/eu/connections/c1",
		"projects/p1/locations/eu/connections/c1;DROP",
		"p1.eu.c1--comment",
		"p1.eu.c1\x7f",
		"bad/conn " + testBearerHeader("test-fuzz-conn-val"),
	}
	for _, s := range seeds {
		f.Add(s)
	}

	f.Fuzz(func(t *testing.T, raw string) {
		parsed, err := ParseAndNormalizeBigQueryConnectionID(raw)
		if err != nil {
			assertOnlyRedactedBearers(t, err.Error())
			return
		}

		if hasControlOrForbiddenSQLChars(parsed.DotID) || hasControlOrForbiddenSQLChars(parsed.ResourceName) {
			t.Fatalf("normalized connection ID %+v contains forbidden characters", parsed)
		}
		wantDot := parsed.Project + "." + parsed.Location + "." + parsed.ShortID
		wantRes := "projects/" + parsed.Project + "/locations/" + parsed.Location + "/connections/" + parsed.ShortID
		if parsed.DotID != wantDot || parsed.ResourceName != wantRes {
			t.Fatalf("inconsistent connection components: %+v", parsed)
		}

		// Idempotency invariant across both canonical representations.
		fromDot, errDot := ParseAndNormalizeBigQueryConnectionID(parsed.DotID)
		if errDot != nil || fromDot != parsed {
			t.Fatalf("dot round-trip failed: %+v, err=%v", fromDot, errDot)
		}
		fromRes, errRes := ParseAndNormalizeBigQueryConnectionID(parsed.ResourceName)
		if errRes != nil || fromRes != parsed {
			t.Fatalf("resource round-trip failed: %+v, err=%v", fromRes, errRes)
		}
	})
}

func FuzzNormalizeBigQueryStorageFormat(f *testing.F) {
	seeds := []string{
		"",
		"native",
		"NATIVE",
		"  Native ",
		"iceberg",
		"ICEBERG",
		"  Iceberg  ",
		"parquet",
		"delta",
		"iceberg;DROP",
		"native--",
		"iceberg\n",
		"delta " + testBearerHeader("test-fuzz-fmt-val"),
	}
	for _, s := range seeds {
		f.Add(s)
	}

	f.Fuzz(func(t *testing.T, raw string) {
		norm, err := NormalizeBigQueryStorageFormat(raw)
		if err != nil {
			assertOnlyRedactedBearers(t, err.Error())
			return
		}
		if norm != "native" && norm != "iceberg" {
			t.Fatalf("unexpected normalized storage format %q", norm)
		}
		reparsed, err2 := NormalizeBigQueryStorageFormat(norm)
		if err2 != nil || reparsed != norm {
			t.Fatalf("storage format normalization not idempotent: %q -> %q (err=%v)", norm, reparsed, err2)
		}
	})
}
