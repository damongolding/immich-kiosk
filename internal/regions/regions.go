package regions

import (
	"io/fs"
	"strings"

	"charm.land/log/v2"
	"github.com/pelletier/go-toml/v2"
)

var abbreviations map[string]map[string]string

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

// Init loads the per-country region files at startup.
func Init(fsys fs.FS) {
	paths, globErr := fs.Glob(fsys, "regions/*.toml")
	if globErr != nil {
		log.Error("Failed to list region files", "err", globErr)
		return
	}
	abbreviations = make(map[string]map[string]string)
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
			abbreviations[key(country)] = regions
		}
	}
}
