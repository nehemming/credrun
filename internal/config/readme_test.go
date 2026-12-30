package config_test

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/nehemming/credrun/internal/config"
	"github.com/nehemming/credrun/internal/drivers"
)

// TestDocumentation makes sure that every configuration in the documentation is valid.
func TestDocumentation(t *testing.T) {
	var text strings.Builder

	paths := []string{"../../README.md"}

	for _, pattern := range []string{"../../docs/*.md", "../../docs/providers/*.md"} {
		found, err := filepath.Glob(pattern)
		if err != nil {
			t.Fatal(err)
		}

		paths = append(paths, found...)
	}

	for _, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}

		text.Write(data)
	}

	blocks := regexp.MustCompile("(?s)```yaml\n(.*?)```").FindAllStringSubmatch(text.String(), -1)
	whole, parts := 0, 0

	for _, block := range blocks {
		text := block[1]
		if strings.HasPrefix(text, "# compose.yaml") {
			continue
		}

		dir := writeFiles(t, map[string]string{"app.ini.tmpl": `{{ secret "database" }}`, config.ProjectFile: text})

		var err error

		if strings.Contains(text, "providers:") {
			whole++

			var cfg *config.Config
			if cfg, err = config.Parse(filepath.Join(dir, "config.yaml"), []byte(text)); err == nil {
				err = drivers.Check(cfg)
			}
		} else {
			// A part of a file names secrets that it does not define, as a project file does.
			parts++

			_, err = config.LoadProject(filepath.Join(dir, config.ProjectFile))
		}

		if err != nil {
			t.Errorf("%v in:\n%s", err, text)
		}
	}

	if whole < 11 || parts < 7 {
		t.Errorf("found only %d whole files and %d parts", whole, parts)
	}
}
