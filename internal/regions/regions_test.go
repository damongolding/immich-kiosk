package regions

import (
	"testing"
	"testing/fstest"
)

func TestAbbreviate(t *testing.T) {
	Init(fstest.MapFS{
		"regions/ca.toml": {Data: []byte("countries = ['Canada', 'CA']\n[regions]\nOntario = 'ON'")},
		"regions/au.toml": {Data: []byte("countries = ['Australia']\n[regions]\nVictoria = 'VIC'")},
	})

	tests := []struct {
		name    string
		country string
		region  string
		want    string
	}{
		{"country name", "Canada", "Ontario", "ON"},
		{"country alias", "CA", "Ontario", "ON"},
		{"second country", "Australia", "Victoria", "VIC"},
		{"region in another country", "CA", "Victoria", "Victoria"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Abbreviate(tt.country, tt.region); got != tt.want {
				t.Errorf("Abbreviate(%q, %q) = %q, want %q", tt.country, tt.region, got, tt.want)
			}
		})
	}
}
