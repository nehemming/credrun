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
	guides := []string{"README.md", "docs/password-managers.md"}
	for _, driver := range drivers.All() {
		guides = append(guides, page(driver.Type))
	}

	guides = append(guides, "docs/practice.md", "docs/common-tasks.md", "docs/docker.md", "docs/go.md")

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

			f.stdin = "https://vault.example.com:8200\n" // the answer for the one that asks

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

// TestFirstSecret follows the steps in the README with each row of its table.
func TestFirstSecret(t *testing.T) {
	readme := read(t, "../../README.md")

	for _, driver := range drivers.All() {
		_, row, found := strings.Cut(readme, "]("+page(driver.Type)+") | `"+driver.Type+"` |")
		row, _, _ = strings.Cut(row, "\n")
		cells := strings.Split(row, " | ")

		if !found || len(cells) != 3 {
			t.Errorf("the table does not have %s: %q", driver.Type, cells)

			continue
		}

		login := strings.ReplaceAll(driver.Recipe.Login, "NAME", driver.Type)
		if !strings.Contains(cells[1], login) || (login == "") != strings.HasPrefix(cells[1], "Nothing") {
			t.Errorf("%s: the table has the login %q, want %q", driver.Type, cells[1], login)
		}

		f := setup(t)
		f.remove(f.config)
		f.want(0, []string{"init"})

		for _, setting := range driver.Settings {
			for _, given := range driver.Recipe.Settings {
				if value, isThis := strings.CutPrefix(given, setting.Name+"="); isThis {
					f.stdin += value
				}
			}

			f.stdin += "\n"
		}

		address := strings.Trim(cells[2], "` |")
		f.want(0, []string{"provider", "configure", driver.Type})
		f.want(0, []string{"secret", "add", "github", "--ref", address})
		f.want(0, []string{"add", "gh", "--secret", "GH_TOKEN=github"})
		f.want(0, []string{"show", "gh"}, driver.Type+": "+address)
	}

	f := setup(t)
	f.remove(f.config)

	if out := f.want(0, []string{"cookbook", "vault"}); !strings.Contains(readme, "$ credrun cookbook vault\n"+out+"```") {
		t.Error("the README shows another cookbook")
	}
}

// TestGuidesAreComplete makes sure that the guides have every provider and setting.
func TestGuidesAreComplete(t *testing.T) {
	readme, settings := read(t, "../../README.md"), read(t, "../../docs/configuration.md")

	need := func(text, what string) {
		if !strings.Contains(text, what) {
			t.Errorf("the documentation does not have %q", what)
		}
	}

	for _, driver := range drivers.All() {
		guide := read(t, "../../"+page(driver.Type))

		need(readme, "]("+page(driver.Type)+")")
		need(guide, "credrun provider configure "+driver.Type)
		need(settings, "| [`"+driver.Type+"`]")

		for _, setting := range driver.Settings {
			need(guide, "| `"+setting.Name+"` |")
			need(settings, "`"+setting.Name+"`")
		}
	}
}

// page returns the path of the page about a type of password manager.
func page(driver string) string {
	return "docs/providers/" + driver + ".md"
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

	var documents []string

	for _, pattern := range []string{"*.md", "docs/*.md", "docs/providers/*.md"} {
		paths, err := filepath.Glob(root + pattern)
		if err != nil || len(paths) == 0 {
			t.Fatalf("no documents in %s: %v", pattern, err)
		}

		for _, path := range paths {
			documents = append(documents, strings.TrimPrefix(path, root))
		}
	}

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
