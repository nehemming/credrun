package aws

import (
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"strings"
)

// profile has the settings of one section in the AWS files.
type profile map[string]string

// readFiles returns the profiles of the user. Sections that are not profiles keep their whole
// name, such as "sso-session work". The format is in
// https://docs.aws.amazon.com/sdkref/latest/guide/file-format.html
func readFiles() (map[string]profile, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, fmt.Errorf("find home directory: %w", err)
	}

	config, err := readSections(cmp.Or(os.Getenv("AWS_CONFIG_FILE"), filepath.Join(home, ".aws", "config")))
	if err != nil {
		return nil, err
	}

	all := map[string]profile{}

	for name, settings := range config {
		all[strings.TrimPrefix(name, "profile ")] = settings
	}

	credentials, err := readSections(cmp.Or(os.Getenv("AWS_SHARED_CREDENTIALS_FILE"), filepath.Join(home, ".aws", "credentials")))
	if err != nil {
		return nil, err
	}

	// A setting in the credentials file wins over the same one in the other.
	for name, settings := range credentials {
		if all[name] == nil {
			all[name] = profile{}
		}

		maps.Copy(all[name], settings)
	}

	return all, nil
}

// readSections reads one file. A file that does not exist has no sections.
func readSections(path string) (map[string]profile, error) {
	data, err := os.ReadFile(path) //nolint:gosec // the user's own AWS file
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil //nolint:nilnil // no file is the same as an empty one
	}

	if err != nil {
		return nil, fmt.Errorf("read AWS configuration: %w", err)
	}

	sections := map[string]profile{}

	var (
		current profile
		nested  bool // the last setting has no value, so the lines under it that are indented belong to it
	)

	for line := range strings.Lines(string(data)) {
		text := strings.TrimSpace(line)

		if text == "" || text[0] == '#' || text[0] == ';' {
			continue
		}

		if text[0] == '[' {
			name, _, _ := strings.Cut(text[1:], "]")
			name = sectionName(name)

			if sections[name] == nil {
				sections[name] = profile{}
			}

			current, nested = sections[name], false

			continue
		}

		key, value, found := splitSetting(text)
		if !found || current == nil || nested && line[0] != text[0] {
			continue
		}

		current[key], nested = value, value == ""
	}

	return sections, nil
}

// sectionName takes the quotes and the extra spaces out of a name such as: profile "my work".
func sectionName(text string) string {
	kind, name, found := strings.Cut(strings.TrimSpace(text), " ")
	if !found {
		return kind
	}

	return kind + " " + strings.Trim(strings.TrimSpace(name), `"'`)
}

func splitSetting(text string) (key, value string, found bool) {
	at := strings.IndexAny(text, "=:")
	if at < 0 {
		return "", "", false
	}

	key, value = strings.ToLower(strings.TrimSpace(text[:at])), text[at+1:]

	for _, comment := range []string{" #", " ;", "\t#", "\t;"} {
		value, _, _ = strings.Cut(value, comment)
	}

	return key, strings.TrimSpace(value), true
}
