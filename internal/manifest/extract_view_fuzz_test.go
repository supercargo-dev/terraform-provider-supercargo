package manifest

import (
	"strings"
	"testing"
)

func FuzzExtractViewQuery(f *testing.F) {
	seeds := []string{
		"CREATE OR REPLACE VIEW `p.d.v` OPTIONS(\n  labels = [\n    (\"sc_product\", \"orders\"),\n    (\"desc\", \"foo AS bar\")\n  ]\n) AS\nSELECT 'a AS b' AS col FROM `p.i.raw`;",
		"CREATE VIEW `p.d.as_view` AS WITH cte AS (SELECT 1) SELECT * FROM cte;",
		"CREATE OR REPLACE VIEW `p.d.v` OPTIONS(description='x ''AS'' (y AS z)') AS (SELECT 1);",
		"SELECT 1 AS a;",
		"WITH x AS (SELECT 'AS') SELECT * FROM x;",
		"CREATE OR REPLACE VIEW `p.d.v` OPTIONS(unclosed = (1, 2) AS SELECT 1",
		"",
		"CREATE VIEW",
	}
	for _, s := range seeds {
		f.Add(s)
	}

	f.Fuzz(func(t *testing.T, viewSQL string) {
		got := ExtractViewQuery(viewSQL)
		if strings.HasSuffix(got, ";") {
			t.Fatalf("ExtractViewQuery(%q) retained trailing semicolon: %q", viewSQL, got)
		}
		// Property check: well-formed CREATE OR REPLACE VIEW with OPTIONS(labels=[("k","v")]) AS <body_with_SELECT>
		// must never return the DDL prefix or OPTIONS block.
		if strings.Contains(viewSQL, "CREATE OR REPLACE VIEW `p.d.v` OPTIONS(labels = [(\"k\", \"v\")]) AS ") {
			if strings.Contains(got, "OPTIONS(") || strings.HasPrefix(strings.ToUpper(got), "CREATE") {
				t.Fatalf("ExtractViewQuery leaked DDL header: %q", got)
			}
		}
	})
}
