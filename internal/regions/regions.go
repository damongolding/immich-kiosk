package regions

import (
	"errors"
	"fmt"
	"io/fs"
	"strings"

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

// Init loads the per-country region files, keeping valid mappings if a file fails.
func Init(fsys fs.FS) error {
	paths, globErr := fs.Glob(fsys, "regions/*.toml")
	if globErr != nil {
		return globErr
	}

	var errs []error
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
			errs = append(errs, fmt.Errorf("%s: %w", path, err))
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
	return errors.Join(errs...)
}
