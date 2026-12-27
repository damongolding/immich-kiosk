package regions

import (
	"testing"
	"testing/fstest"
)

func TestLoadCountries(t *testing.T) {
	data := load(fstest.MapFS{
		"ca.toml": {Data: []byte("countries = ['Canada', 'CA']\n[regions]\nOntario = 'ON'")},
		"au.toml": {Data: []byte("countries = ['Australia']\n[regions]\nVictoria = 'VIC'")},
	})
	if data["canada"]["ontario"] != "ON" || data["ca"]["ontario"] != "ON" ||
		data["australia"]["victoria"] != "VIC" || data["ca"]["victoria"] != "" {
		t.Errorf("unexpected country mappings: %v", data)
	}
}
