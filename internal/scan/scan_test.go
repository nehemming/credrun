package scan_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/nehemming/credrun/internal/scan"
)

func TestText(t *testing.T) {
	for line, want := range map[string]string{
		// Shells and .env files.
		`API_KEY=abcd1234`:                       "API_KEY",
		`export API_KEY="abcd 1234"`:             "API_KEY",
		`  export A=b TOKEN='$literal'`:          "TOKEN",
		`# export TOKEN=abcd`:                    "TOKEN",
		`#TOKEN=abcd`:                            "TOKEN",
		`PASSWORD = abcd`:                        "PASSWORD",
		`A_TOKEN=abcd B_TOKEN=efgh`:              "A_TOKEN B_TOKEN",
		`URL=postgres://me:abcd@host/db`:         "URL",
		`HEADER="Bearer ghp_abcdefghijklmnop"`:   "HEADER",
		`AWS_ACCESS_KEY_ID=AKIAABCDEFGHIJKLMNOP`: "AWS_ACCESS_KEY_ID",
		`curl -u x https://me:abcd@example.com`:  "-",
		`curl -H "X: sk-abcdefghijklmnop"`:       "-",
		`-----BEGIN OPENSSH PRIVATE KEY-----`:    "-",
		`set -gx NPM_TOKEN abcd`:                 "NPM_TOKEN",
		`set -g -x NPM_TOKEN 'ab cd'`:            "NPM_TOKEN",
		`set DB_PASSWORD=ab cd`:                  "DB_PASSWORD",
		`SET "DB_PASSWORD=ab cd"`:                "DB_PASSWORD",
		`setx DB_PASSWORD abcd`:                  "DB_PASSWORD",
		`$env:DB_PASSWORD = "abcd"`:              "DB_PASSWORD",
		`$password = 'abcd'`:                     "password",
		"TOKEN=abcd\r":                           "TOKEN",
		`SECRET=/abcd+/efgh`:                     "SECRET",
		// These are not secrets.
		`REGION=eu-west-2`:                         "",
		`TOKEN=`:                                   "",
		`TOKEN=""`:                                 "",
		`TOKEN=$(credrun x)`:                       "",
		`TOKEN="$(cat "$FILE")"`:                   "",
		"TOKEN=`cat x`":                            "",
		`TOKEN="${OTHER:-}"`:                       "",
		`set TOKEN=%OTHER%`:                        "",
		`set TOKEN=!OTHER!`:                        "",
		`if [ "$TOKEN" = "abcd" ]; then`:           "",
		`if TOKEN == abcd`:                         "",
		`SSH_KEY=~/.ssh/id`:                        "",
		`SSH_KEY=/home/me/key`:                     "",
		`SSH_KEY=C:\keys\id`:                       "",
		`TOKEN=op://Private/a/b`:                   "",
		`TOKEN=changeme`:                           "",
		`TOKEN=<your token>`:                       "",
		`USE_KEY=true`:                             "",
		`URL=https://example.com/a@b`:              "",
		`URL=https://me:$TOKEN@example.com`:        "",
		`git clone https://me:${TOKEN}@github.com`: "",
		`task-list sk-short`:                       "",
	} {
		var names []string

		for _, next := range scan.Text("f", "\n"+line+"\n") {
			if next.Variable == "" {
				next.Variable = "-"
			}

			if next.Line != 2 || next.Path != "f" || next.Why == "" {
				t.Errorf("%s: got %+v", line, next)
			}

			names = append(names, next.Variable)
		}

		if got := strings.Join(names, " "); got != want {
			t.Errorf("%s: got %q, want %q", line, got, want)
		}
	}
}

func write(t *testing.T, path, text string) {
	t.Helper()

	if err := errors.Join(os.MkdirAll(filepath.Dir(path), 0o700), os.WriteFile(path, []byte(text), 0o600)); err != nil {
		t.Fatal(err)
	}
}

func TestFiles(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{
		".env", "a/.env.local", "a/prod.env", "a/.envrc", ".zshrc", "b.sh", "b.CMD", "b.bat", "b.ps1", "c.fish",
		"main.go", "notes.txt", "vendor/x.sh", "node_modules/x.sh", ".git/x.sh",
	} {
		write(t, filepath.Join(dir, name), "TOKEN=abcd\n")
	}

	write(t, filepath.Join(dir, "big.sh"), strings.Repeat("TOKEN=abcd\n", 100_000))
	write(t, filepath.Join(dir, "binary.sh"), "TOKEN=abcd\x00")

	var skipped []string

	files := func(ctx context.Context, paths ...string) (names []string, err error) {
		skipped = nil
		found, err := scan.Files(ctx, paths, func(path string, err error) {
			skipped = append(skipped, fmt.Sprintf("%s: %v", filepath.Base(path), err))
		})

		for _, next := range found {
			name, _ := filepath.Rel(dir, next.Path)
			names = append(names, filepath.ToSlash(name))
		}

		return names, err
	}

	got, err := files(t.Context(), dir)
	want := []string{".env", ".zshrc", "a/.env.local", "a/.envrc", "a/prod.env", "b.CMD", "b.bat", "b.ps1", "b.sh", "c.fish"}

	if !slices.Equal(got, want) || !errors.Is(err, scan.ErrIncomplete) {
		t.Errorf("got %q, %v", got, err)
	}

	if !slices.Equal(skipped, []string{"big.sh: it is larger than 1 MiB", "binary.sh: it is not plain text"}) {
		t.Errorf("skipped %q", skipped)
	}

	// A file or directory that the user names is always read.
	got, err = files(t.Context(), filepath.Join(dir, "notes.txt"), filepath.Join(dir, "vendor"))
	if !slices.Equal(got, []string{"notes.txt", "vendor/x.sh"}) || err != nil {
		t.Errorf("got %q, %v", got, err)
	}

	// One that is missing does not hide what is in the others.
	got, err = files(t.Context(), filepath.Join(dir, "b.sh"), filepath.Join(dir, "none"), filepath.Join(dir, "c.fish"))
	if !slices.Equal(got, []string{"b.sh", "c.fish"}) || !errors.Is(err, scan.ErrIncomplete) || len(skipped) != 1 {
		t.Errorf("got %q, %v, skipped %q", got, err, skipped)
	}

	stopped, stop := context.WithCancel(t.Context())
	stop()

	if _, err = files(stopped, dir); !errors.Is(err, context.Canceled) {
		t.Errorf("got %v", err)
	}
}

func TestFilesUnusual(t *testing.T) {
	dir := t.TempDir()
	real := filepath.Join(dir, "real")
	write(t, filepath.Join(real, "x.sh"), "TOKEN=abcd\n")

	link := filepath.Join(dir, "link")
	if err := os.Symlink(real, link); err != nil {
		t.Skip("cannot make a link:", err)
	}

	ignore := func(string, error) {}

	// A link that the user names is followed, and others are not.
	for path, want := range map[string]int{link: 1, dir: 1} {
		if found, err := scan.Files(t.Context(), []string{path}, ignore); len(found) != want || err != nil {
			t.Errorf("%s: got %v, %v", path, found, err)
		}
	}

	if _, err := scan.Files(t.Context(), []string{os.DevNull}, ignore); !errors.Is(err, scan.ErrIncomplete) {
		t.Errorf("got %v", err)
	}

	if os.PathSeparator == '\\' {
		return // the permissions mean something else
	}

	if err := errors.Join(os.Chmod(filepath.Join(real, "x.sh"), 0), os.MkdirAll(filepath.Join(real, "closed"), 0)); err != nil {
		t.Fatal(err)
	}

	count := 0
	if _, err := scan.Files(t.Context(), []string{real}, func(string, error) { count++ }); count != 2 || !errors.Is(err, scan.ErrIncomplete) {
		t.Errorf("skipped %d, %v", count, err)
	}
}
