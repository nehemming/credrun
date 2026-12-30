package cli

import (
	"cmp"
	"context"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/nehemming/credrun/internal/config"
	"github.com/nehemming/credrun/internal/scan"
)

// scan lists what looks like a secret in files. With a provider, it prints a configuration to start
// from instead.
func (a *App) scan(ctx context.Context, opts options, args []string) (int, error) {
	var source string

	flags := newFlags("scan")
	flags.StringVar(&source, "provider", "", "print a configuration for what it finds, for this `provider` or type")

	args, err := a.parse(flags, args, "scan [--provider NAME] PATH...", 1, -1)
	if err != nil {
		return 0, err
	}

	var chosen named

	if source != "" {
		if chosen, err = chooseDriver(opts.config, source); err != nil {
			return 0, err
		}
	}

	found, err := scan.Files(ctx, args, func(path string, err error) {
		a.warn("credrun: skipped " + oneLine(path) + ": " + err.Error())
	})
	if err != nil && found == nil {
		return 0, err
	}

	switch {
	case len(found) == 0:
		a.warn("credrun: found nothing that looks like a secret")
	case source != "":
		text, failed := scannedConfig(found, chosen)
		if failed != nil {
			return 0, failed
		}

		a.print(text)
	default:
		rows := [][]string{{"WHERE", "VARIABLE", "WHY"}}
		for _, next := range found {
			rows = append(rows, []string{place(next), cmp.Or(next.Variable, "(none)"), next.Why})
		}

		a.table(rows)
	}

	return 0, err
}

func place(found scan.Finding) string {
	return oneLine(found.Path) + ":" + strconv.Itoa(found.Line)
}

// oneLine makes a file's name safe to show, and to have in a comment.
func oneLine(text string) string {
	return strings.ReplaceAll(printable(text), "\n", `\n`)
}

const scannedHeader = `# This is a start, from credrun scan. It has the names of what looks like a secret, and no values.
#
# 1. Delete the entries that are not secrets.
# 2. Store each value in the password manager, at its ref. Or change the ref to where it is.
# 3. Give each program its real name: it is the name of the file here.
# 4. Copy the entries to the sections of the same names in the file that "credrun edit" opens.
# 5. Try it with "credrun check -v", and then delete the values from the files. They have been on
#    disk, where copies can remain, so replace them with new ones too.

`

// scannedConfig returns the entries for what was found, with a program for each file.
func scannedConfig(found []scan.Finding, source named) (string, error) {
	var secrets, programs strings.Builder

	items, names := unique{}, unique{}
	item, path := "", ""
	variables := map[string]bool{}

	for _, next := range found {
		if next.Path != path {
			full, err := filepath.Abs(next.Path)
			if err != nil {
				return "", fmt.Errorf("find file: %w", err)
			}

			path, item = next.Path, items.name(itemName(full))
			variables = map[string]bool{}

			programs.WriteString("  " + config.Quote(item) + ": # " + oneLine(path) + "\n    secrets:\n")
		}

		variable := cmp.Or(next.Variable, "SECRET_LINE_"+strconv.Itoa(next.Line))
		if variables[variable] { // a file can set it several times
			continue
		}

		variables[variable] = true
		want := strings.TrimSuffix(item+"-"+plainName(variable), "-")
		name := names.name(want)
		// Names that differ only in capital letters can be the same address, so that gets the number too.
		field := variable + strings.ReplaceAll(strings.TrimPrefix(name, want), "-", "_")

		secrets.WriteString("  " + config.Quote(name) + ": # " + place(next) + "\n" +
			"    provider: " + config.Quote(source.name) + "\n" +
			"    ref: " + config.Quote(source.driver.Recipe.Suggest(item, field)) + "\n")
		programs.WriteString("      " + config.Quote(variable) + ": " + config.Quote(name) + "\n")
	}

	return scannedHeader + "secrets:\n" + secrets.String() + "\nprograms:\n" + programs.String(), nil
}

// itemName returns a name for the secrets of a file. A name such as .env says nothing, so then it is
// that of the directory.
func itemName(path string) string {
	base := filepath.Base(path)

	if rest, isEnv := strings.CutPrefix(base, ".env"); isEnv {
		base = filepath.Base(filepath.Dir(path)) + strings.TrimPrefix(rest, "rc")
	} else if ext := filepath.Ext(base); ext != base {
		base = strings.TrimSuffix(base, ext)
	}

	// Programs and secrets have a longest name, and the name of a variable or a number can follow this.
	const longest = 50

	name := plainName(base)
	if len(name) > longest {
		name = strings.TrimRight(name[:longest], "-")
	}

	return cmp.Or(name, "secrets")
}

// unique gives a name that it has given before a number.
type unique map[string]bool

func (u unique) name(want string) string {
	name := want
	for i := 2; u[name]; i++ {
		name = want + "-" + strconv.Itoa(i)
	}

	u[name] = true

	return name
}
