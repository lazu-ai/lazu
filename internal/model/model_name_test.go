package model

import (
	"encoding/json"
	"os"
	"testing"
)

func TestCatalogModelSpellingsAreUnique(t *testing.T) {
	raw, err := os.ReadFile("../publicsite/testdata/models.json")
	if err != nil {
		t.Fatal(err)
	}
	var catalog struct{ Data []struct{ ID string } }
	if err := json.Unmarshal(raw, &catalog); err != nil || len(catalog.Data) == 0 {
		t.Fatalf("invalid catalog fixture: %v", err)
	}
	seen := make(map[string]string)
	for _, m := range catalog.Data {
		key := normalizeModelName(m.ID)
		if other, ok := seen[key]; ok || key == "" {
			t.Errorf("invalid or ambiguous catalog names %q and %q", other, m.ID)
		}
		seen[key] = m.ID
	}
}

func TestNormalizeModelName(t *testing.T) {
	for name, want := range map[string]string{
		" Example-X.1-2.3 ": "example-x.1-2-3",
		"v.1.2.3-x":         "v.1-2-3-x",
		"1.alpha-2.beta":    "1.alpha-2.beta",
		"BAAI/bge-m3":       "baai/bge-m3",
	} {
		if got := normalizeModelName(name); got != want {
			t.Errorf("normalizeModelName(%q) = %q, want %q", name, got, want)
		}
	}
}
