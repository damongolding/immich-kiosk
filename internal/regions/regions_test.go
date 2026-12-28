package regions

import (
	"strings"
	"testing"
	"testing/fstest"
)

func TestInitInvalidFile(t *testing.T) {
	err := Init(fstest.MapFS{
		"regions/bad.toml": {Data: []byte("[regions")},
		"regions/ca.toml":  {Data: []byte("countries = ['Canada']\n[regions]\nOntario = 'ON'")},
	})
	if err == nil || !strings.Contains(err.Error(), "regions/bad.toml") {
		t.Fatalf("expected error identifying regions/bad.toml, got %v", err)
	}
	if got := Abbreviate("Canada", "Ontario"); got != "ON" {
		t.Errorf("Abbreviate() = %q, want ON", got)
	}
}
