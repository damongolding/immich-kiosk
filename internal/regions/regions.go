package regions

import (
	"embed"
	"io/fs"
	"strings"

	"charm.land/log/v2"
	"github.com/pelletier/go-toml/v2"
)

//go:embed *.toml
var files embed.FS

var abbreviations = load(files)

// Abbreviate returns the original region unless both country and region match.
func Abbreviate(country, region string) string {
	if short := abbreviations[key(country)][key(region)]; short != "" {
		return short
	}
	return region
}

func key(s string) string {
	return strings.ToLower(strings.TrimSpace(s))
}

func load(fsys fs.FS) map[string]map[string]string {
	byCountry := make(map[string]map[string]string)
	paths, globErr := fs.Glob(fsys, "*.toml")
	if globErr != nil {
		log.Error("Failed to list region files", "err", globErr)
		return byCountry
	}
	for _, path := range paths {
		var data struct {
			Countries []string          `toml:"countries"`
			Regions   map[string]string `toml:"regions"`
		}
		b, err := fs.ReadFile(fsys, path)
		if err == nil {
			err = toml.Unmarshal(b, &data)
		}
		if err != nil {
			log.Error("Failed to load region file", "path", path, "err", err)
			continue
		}

		regions := make(map[string]string, len(data.Regions))
		for name, short := range data.Regions {
			regions[key(name)] = short
		}
		for _, country := range data.Countries {
			byCountry[key(country)] = regions
		}
	}
	return byCountry
}
