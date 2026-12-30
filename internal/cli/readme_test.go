//go:build unix

package cli_test

import (
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/nehemming/credrun/internal/drivers"
)

const reference = "../../docs/commands.md"

func read(t *testing.T, path string) string {
	t.Helper()

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	return string(data)
}

// TestDocumentedCommands runs every command in the documentation that changes the configuration, in
// the order in which they are there.
func TestDocumentedCommands(t *testing.T) {
	guides := []string{"README.md", "docs/password-managers.md", "docs/practice.md", "docs/common-tasks.md", "docs/docker.md", "docs/go.md"}

	for name, least := range map[string]int{"guides": 20, "reference": 9} {
		t.Run(name, func(t *testing.T) {
			text := read(t, reference)

			if name == "guides" {
				text = ""
				for _, guide := range guides {
					text += read(t, "../../"+guide)
				}
			}

			f := setup(t)
			f.remove(f.config)
			f.want(0, []string{"init"})

			if name == "guides" {
				// The README leaves these to the reader, because they depend on the password manager.
				f.want(0, []string{"provider", "enable", "aws"})
				f.want(0, []string{"secret", "add", "github", "--ref=github"})
				f.want(0, []string{"secret", "add", "github-work", "--ref=github-work"})
			}

			word := regexp.MustCompile(`[^\s"]*"[^"]*"|\S+`)
			ran := 0

			for _, block := range regexp.MustCompile("(?s)```bash\n(.*?)```").FindAllStringSubmatch(text, -1) {
				args := word.FindAllString(strings.ReplaceAll(block[1], "$PWD", f.project), -1)
				for i, arg := range args {
					args[i] = strings.ReplaceAll(arg, `"`, "")
				}

				if len(args) < 4 || args[0] != "credrun" || args[1] != "add" && args[2] != "add" && args[2] != "configure" {
					continue
				}

				f.want(0, args[1:])

				ran++
			}

			if ran < least {
				t.Errorf("ran only %d commands", ran)
			}
		})
	}
}

// TestGuidesAreComplete makes sure that the guides have every provider and setting.
func TestGuidesAreComplete(t *testing.T) {
	readme, guide, settings := read(t, "../../README.md"), read(t, "../../docs/password-managers.md"), read(t, "../../docs/configuration.md")

	need := func(text, what string) {
		if !strings.Contains(text, what) {
			t.Errorf("the documentation does not have %q", what)
		}
	}

	for _, driver := range drivers.All() {
		need(readme, "| `"+driver.Type+"` |")
		need(guide, "credrun provider configure "+driver.Type)
		need(settings, "| [`"+driver.Type+"`]")

		for _, setting := range driver.Settings {
			if !regexp.MustCompile("`" + setting.Name + "`|[ \"]" + setting.Name + "=").MatchString(guide) {
				t.Errorf("the guide does not have the setting %q of %s", setting.Name, driver.Type)
			}

			need(settings, "`"+setting.Name+"`")
		}
	}
}

// commandNames returns the commands that the help lists, such as "provider ls".
func commandNames(f *fixture) []string {
	f.t.Helper()

	_, list, _ := strings.Cut(f.want(0, []string{"help"}), "Commands:\n")
	list, _, _ = strings.Cut(list, "Options:")

	var names []string
	for _, match := range regexp.MustCompile(`(?m)^  ([a-z]+(?: [a-z]+)?)(?:  | [A-Z[]|$)`).FindAllStringSubmatch(list, -1) {
		names = append(names, match[1])
	}

	const least = 24
	if len(names) < least {
		f.t.Fatalf("found only %q", names)
	}

	return names
}

// TestReferenceIsComplete makes sure that the reference describes every command and option.
func TestReferenceIsComplete(t *testing.T) {
	text, f := read(t, reference), setup(t)
	option := regexp.MustCompile(`(?m)^  (--?[a-z]+)`)

	sections := map[string]string{}

	for _, section := range strings.Split(text, "\n## ")[1:] {
		name, body, _ := strings.Cut(section, "\n")
		sections[name] = body
	}

	check := func(name, help string) {
		section, found := sections[name]
		delete(sections, name)

		if !found || !strings.Contains(section, "```text\n"+name) {
			t.Errorf("the reference does not have %q, or its synopsis", name)
		}

		for _, part := range []string{"**Description**", "**Examples**"} {
			if !strings.Contains(section, part) {
				t.Errorf("%q has no %s", name, part)
			}
		}

		for _, match := range option.FindAllStringSubmatch(help, -1) {
			if !strings.Contains(section, "| `"+match[1]) {
				t.Errorf("%q does not have the option %s", name, match[1])
			}
		}
	}

	check("credrun", f.want(0, []string{"--help"}))

	for _, command := range commandNames(f) {
		name := "credrun " + command
		help := f.want(0, append(strings.Fields(command), "--help"), "Usage: "+name, "#"+strings.ReplaceAll(name, " ", "-"))
		check(name, help)

		if again := f.want(0, append([]string{"help"}, strings.Fields(command)...)); again != help {
			t.Errorf("help %s differs from --help", command)
		}

		if synopsis, _, _ := strings.Cut(strings.TrimPrefix(help, "Usage: "), "\n"); !strings.Contains(text, synopsis+"\n") {
			t.Errorf("the reference does not have the synopsis %q", synopsis)
		}
	}

	if len(sections) != 0 {
		t.Errorf("the reference has commands that do not exist: %v", slices.Collect(maps.Keys(sections)))
	}
}

// TestLinks makes sure that every link from one document to another leads somewhere.
func TestLinks(t *testing.T) {
	const root = "../../"

	documents := []string{"README.md", "CONTRIBUTING.md", "SECURITY.md", "CHANGELOG.md", "docs/README.md", "docs/commands.md", "docs/configuration.md",
		"docs/install.md", "docs/practice.md", "docs/password-managers.md", "docs/common-tasks.md", "docs/docker.md", "docs/go.md", "docs/security.md"}
	anchors := map[string]bool{}
	notInAnchor := regexp.MustCompile(`[^\pL\pN _-]`)

	for _, document := range documents {
		for _, match := range regexp.MustCompile(`(?m)^#+ (.*)$`).FindAllStringSubmatch(read(t, root+document), -1) {
			anchor := notInAnchor.ReplaceAllString(strings.ToLower(match[1]), "")
			anchors[document+"#"+strings.ReplaceAll(anchor, " ", "-")] = true
		}
	}

	for _, document := range documents {
		for _, match := range regexp.MustCompile(`\]\(([^)\s]+)\)`).FindAllStringSubmatch(read(t, root+document), -1) {
			if strings.Contains(match[1], "://") {
				continue
			}

			file, anchor, hasAnchor := strings.Cut(match[1], "#")

			target := document
			if file != "" {
				target = filepath.Join(filepath.Dir(document), file)
			}

			if _, err := os.Stat(root + target); err != nil || hasAnchor && !anchors[target+"#"+anchor] {
				t.Errorf("%s: %s leads nowhere", document, match[1])
			}
		}
	}
}
