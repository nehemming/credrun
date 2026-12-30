//go:build unix

package cli_test

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

const completeConfig = `
providers:
  vault: {address: 'https://example.com'}
  second: {type: azure, vault: my-vault}
  aws: {enabled: false}
default_provider: vault
secrets:
  github: {ref: a/b#c}
  api: {environments: {dev: {ref: a/b#c}, prod: {ref: a/b#d}}}
programs:
  gh: {secrets: {TOKEN: github}}
  build: {run: [docker, build], secrets: {TOKEN: github}}
containers:
  db: {image: postgres, secrets: {password: github}}
`

// answers returns the first line of a completion, and the words of the others.
func (f *fixture) answers(words ...string) (kind string, found []string) {
	f.t.Helper()

	words[len(words)-1] = ":" + words[len(words)-1]
	lines := strings.Split(strings.TrimSuffix(f.want(0, append([]string{"__complete"}, words...)), "\n"), "\n")

	for _, line := range lines[1:] {
		word, _, _ := strings.Cut(line, "\t")
		found = append(found, word)
	}

	return lines[0], found
}

func TestComplete(t *testing.T) {
	f := setup(t)
	f.write(f.config, completeConfig)

	for _, test := range []struct{ words, kind, want string }{
		// The first word is a program or a command.
		{"g", "words", "gh"},
		{"d", "words", "docker"},
		{"ch", "words", "check"},
		{"--", "words", "--config --env --profile --timeout --version"},
		{"-", "words", "--config --env --profile --timeout --version"},
		// What follows a program is for that program.
		{"gh ", "command 1", ""},
		{"gh pr --e", "command 1", ""},
		{"--env prod gh pr", "command 3", ""},
		{"--env=prod gh pr", "command 2", ""},
		{"-- gh pr", "command 2", ""},
		{"--profile gh ", "command 3", ""},
		{"--profile gh ls ", "command 3", ""},
		{"run ", "words", "build gh"},
		{"run gh ", "command 2", ""},
		{"run --env dev gh pr", "command 4", ""},
		// The values of options.
		{"--env ", "words", "dev prod"},
		{"--env=p", "words", "--env=prod"},
		{"--profile ", "words", "build gh db"},
		{"--config ", "files", ""},
		{"--config=", "files", ""},
		{"--nope=", "words", ""},
		{"-env d", "words", "docker"},
		{"-env=", "words", ""},
		// Commands, with their options before or after their arguments.
		{"provider e", "words", "enable"},
		{"provider nope ", "words", ""},
		{"provider enable ", "words", "aws second vault"},
		{"provider disable ", "words", "second vault"},
		{"provider enable aws ", "words", ""},
		{"provider configure --type a", "words", "aws azure"},
		{"provider configure vault --set ", "parts", "address= namespace="},
		{"provider configure second --set ", "parts", "vault= tenant= client_id="},
		{"provider configure new --type google --set ", "parts", "project="},
		{"provider configure new --set ", "parts", ""},
		{"provider configure --set ", "parts", ""},
		{"secret add x --provider ", "words", "second vault"},
		{"secret add x --ref ", "words", ""},
		{"add gh --secret ", "words", ""},
		{"add gh --secret A=", "words", "A=api A=github"},
		{"add gh --plain --secret=A=g", "words", "--secret=A=github"},
		{"add gh --p", "words", "--plain"},
		{"add gh -- --p", "words", ""},
		{"add ", "words", "build gh"},
		{"container add ", "words", "db"},
		{"container add db --compose ", "directories", ""},
		{"import ", "files", ""},
		{"scan ", "files", ""},
		{"scan a ", "files", ""},
		{"scan --provider ", "words", "second vault aws azure google keeper 1password"},
		{"cookbook ", "words", "second vault aws azure google keeper 1password"},
		{"config ", "words", "location show"},
		{"import --program ", "words", "build gh"},
		{"check gh ", "words", "build gh db"},
		{"show gh ", "words", ""},
		{"where g", "words", "github"},
		{"aliases ", "words", "bash fish zsh"},
		{"completion ", "words", "bash fish powershell zsh"},
		{"help pro", "words", "provider"},
		{"help provider l", "words", "ls login"},
		{"ls ", "words", ""},
	} {
		kind, found := f.answers(strings.Split(test.words, " ")...)
		if kind != test.kind || strings.Join(found, " ") != test.want {
			t.Errorf("%q: got %s %q, want %s %q", test.words, kind, found, test.kind, test.want)
		}
	}

	f.want(0, []string{"__complete"})

	if asked := f.asked(); len(asked) != 0 {
		t.Errorf("asked for %q", asked)
	}
}

// TestCompleteWithoutConfiguration still completes what credrun knows by itself.
func TestCompleteWithoutConfiguration(t *testing.T) {
	f := setup(t)
	f.remove(f.config)

	if _, found := f.answers("ch"); !slices.Equal(found, []string{"check"}) {
		t.Errorf("got %q", found)
	}

	if _, found := f.answers("--config", f.config, "run", ""); len(found) != 0 {
		t.Errorf("got %q", found)
	}

	t.Setenv("HOME", "")
	t.Setenv("XDG_CONFIG_HOME", "")

	if _, found := f.answers("provider", "enable", ""); len(found) != 0 {
		t.Errorf("got %q", found)
	}
}

// TestCompleteInProject has a project that tries to put a command on the user's command line.
func TestCompleteInProject(t *testing.T) {
	f := setup(t)
	f.write(f.config, completeConfig)
	f.writeProject("programs: {good: {env: {A: b}}, 'x;id': {env: {A: b}}, '$(id)': {env: {A: b}}}")

	if _, found := f.answers("run", ""); !slices.Equal(found, []string{"build", "gh"}) {
		t.Errorf("before approval: got %q", found)
	}

	f.want(0, []string{"trust", "--yes"})

	if _, found := f.answers("run", ""); !slices.Equal(found, []string{"build", "gh", "good"}) {
		t.Errorf("after approval: got %q", found)
	}
}

func TestInstallCompletion(t *testing.T) {
	f := setup(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("ZDOTDIR", "")
	t.Setenv("XDG_CONFIG_HOME", "")

	bash := ".bashrc"
	if runtime.GOOS == "darwin" {
		bash = ".profile" // the only one that exists
	}

	// The user's file can be a link, and its last line can be without an end.
	f.write(filepath.Join(home, "dotfiles", "zshrc"), "export A=b")
	f.write(filepath.Join(home, bash), "")

	if err := os.Symlink(filepath.Join("dotfiles", "zshrc"), filepath.Join(home, ".zshrc")); err != nil {
		t.Fatal(err)
	}

	for shell, test := range map[string]struct{ file, before string }{
		"zsh":  {"dotfiles/zshrc", "export A=b\n"},
		"bash": {bash, ""},
		"fish": {".config/fish/completions/credrun.fish", ""},
	} {
		// The second time changes nothing.
		for range 2 {
			if out := f.want(0, []string{"completion", shell, "--install"}); out != "" {
				t.Errorf("%s: printed %q", shell, out)
			}
		}

		got := f.read(filepath.Join(home, test.file))
		if !strings.HasPrefix(got, test.before+"if command ") || strings.Count(got, "credrun completion "+shell) != 1 || !strings.HasSuffix(got, "\n") {
			t.Errorf("%s: got %q", shell, got)
		}

		f.want(0, []string{"completion", shell}, "__complete")
	}

	f.want(2, []string{"completion", "powershell", "--install"}, "$PROFILE")

	f.remove(filepath.Join(home, bash))
	f.want(0, []string{"completion", "bash", "--install"})

	t.Setenv("ZDOTDIR", filepath.Join(home, "dotfiles", "zshrc")) // a file
	f.want(1, []string{"completion", "zsh", "--install"}, "install completion")

	unwritable := t.TempDir()
	if err := os.Chmod(unwritable, 0o500); err != nil {
		t.Fatal(err)
	}

	t.Setenv("ZDOTDIR", unwritable)
	f.want(1, []string{"completion", "zsh", "--install"}, "open startup file")
	t.Setenv("ZDOTDIR", filepath.Join(unwritable, "none"))
	f.want(1, []string{"completion", "zsh", "--install"}, "make directory")

	t.Setenv("HOME", "")
	f.want(1, []string{"completion", "zsh", "--install"}, "home directory")
}
