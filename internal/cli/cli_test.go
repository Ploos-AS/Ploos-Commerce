package cli

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"
)

func TestRun(t *testing.T) {
	for _, tc := range []struct {
		name string
		args []string
		want string
		fail bool
	}{
		{"default", nil, "Usage: ploos-commerce <help|version|feeds|products|merchant>\n", false},
		{"help", []string{"--help"}, "Usage: ploos-commerce <help|version|feeds|products|merchant>\n", false},
		{"version", []string{"version"}, Version + "\n", false},
		{"invalid", []string{"publish"}, "", true},
		{"extra", []string{"version", "extra"}, "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out bytes.Buffer
			err := Run(tc.args, &out)
			if (err != nil) != tc.fail || out.String() != tc.want {
				t.Fatalf("output=%q error=%v", out.String(), err)
			}
		})
	}
}

func TestCatalogCommands(t *testing.T) {
	env := map[string]string{
		"COMMERCE_CATALOG_DB":    filepath.Join(t.TempDir(), "catalog.sqlite3"),
		"STORE_CATTEES_FEED_URL": "https://store.example.test/feed?key=private",
	}
	for _, tc := range []struct {
		args []string
		want string
		fail bool
	}{
		{[]string{"feeds", "list"}, `"store":"cattees","configured":true,"host":"store.example.test"`, false},
		{[]string{"feeds", "status"}, `"last_attempts":[],"catalogs":[]`, false},
		{[]string{"products", "list", "--store", "cattees"}, "[]", false},
		{[]string{"products", "stats"}, "[]", false},
		{[]string{"products", "integrity"}, "ok", false},
		{[]string{"feeds", "validate-file", "unknown", "../feeds/testdata/spreadshop.xml"}, "", true},
		{[]string{"feeds", "validate-file", "cattees", "../feeds/testdata/spreadshop.xml"}, `"outcome":"validated"`, false},
		{[]string{"feeds", "import-file", "cattees", "../feeds/testdata/spreadshop.xml"}, `"outcome":"imported"`, false},
		{[]string{"feeds", "import-file", "cattees", "../feeds/testdata/malformed.xml"}, `"outcome":"failed"`, true},
		{[]string{"products", "stats"}, `"product_count":2`, false},
		{[]string{"products", "list", "--store", "unknown"}, "", true},
		{[]string{"feeds", "schedule"}, "", true},
		{[]string{"feeds", "validate", "cattees"}, `"code":"untrusted_url"`, true},
	} {
		t.Run(strings.Join(tc.args, " "), func(t *testing.T) {
			var out bytes.Buffer
			err := RunContext(t.Context(), tc.args, &out, func(key string) string { return env[key] })
			if (err != nil) != tc.fail || !strings.Contains(out.String(), tc.want) || strings.Contains(out.String(), "key=private") {
				t.Fatalf("output=%q, error=%v", out.String(), err)
			}
		})
	}
}

func TestMerchantCLIWithoutConfig(t *testing.T) {
	for _, command := range []string{"list", "diagnostics", "validate", "generate"} {
		var out bytes.Buffer
		err := RunContext(t.Context(), []string{"merchant", command}, &out, func(string) string { return "" })
		if command == "list" || command == "diagnostics" {
			if err != nil || out.String() != "[]\n" {
				t.Fatalf("%s output=%q err=%v", command, out.String(), err)
			}
		} else if err == nil {
			t.Fatalf("%s unexpectedly succeeded", command)
		}
	}
}

func TestReadinessCommandFormats(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"merchant", "readiness"}, "BLOCKER"},
		{[]string{"merchant", "readiness", "--json"}, `"level":"BLOCKER"`},
	} {
		var out bytes.Buffer
		err := RunContext(t.Context(), tc.args, &out, func(string) string { return "" })
		if err == nil || !strings.Contains(out.String(), tc.want) {
			t.Fatalf("output=%s err=%v", out.String(), err)
		}
	}
}
