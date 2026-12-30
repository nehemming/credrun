//go:build unix

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// These each complete the arguments of a script, and print what a shell would show.
var completers = map[string]string{
	"bash": `eval "$(credrun completion bash)"
COMP_LINE=$1 COMP_POINT=${#1}
read -ra COMP_WORDS <<<"$1"
[[ $1 == *" " ]] && COMP_WORDS+=("")
COMP_CWORD=$((${#COMP_WORDS[@]} - 1))
_credrun
printf '%s\n' "${COMPREPLY[@]}"`,
	"fish": `credrun completion fish | source
complete -C "$argv[1]" | string replace -r '\t.*' ''`,
	"pwsh": `credrun completion powershell | Out-String | Invoke-Expression
$line = $args[0]
[System.Management.Automation.CommandCompletion]::CompleteInput($line, $line.Length, $null).CompletionMatches | ForEach-Object CompletionText`,
	// The Tab key of zsh works only in a terminal, so this replaces the function that shows the words.
	"zsh": `compdef() { :; }
compset() { :; }
eval "$(credrun completion zsh)"
_describe() { print -rl -- "${(@)${(P)4}%%:*}"; }
_files() { print -rl -- ${~PREFIX}*(N); }
words=("${(@s: :)1}") CURRENT=${#words} PREFIX=$words[-1]
_credrun`,
}

// TestShells completes words in each shell that this computer has.
func TestShells(t *testing.T) {
	dir := t.TempDir()
	config := filepath.Join(dir, "config", "credrun", "config.yaml")

	if err := os.MkdirAll(filepath.Join(dir, "config", "credrun"), 0o700); err != nil {
		t.Fatal(err)
	}

	const text = `
providers: {vault: {address: 'https://example.com'}}
default_provider: vault
secrets: {api: {environments: {dev: {ref: a/b#c}, prod: {ref: a/b#d}}}, github: {ref: a/b#c}}
programs: {gh: {secrets: {TOKEN: github}}}
`
	if err := os.WriteFile(config, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(dir, "values.env"), nil, 0o600); err != nil {
		t.Fatal(err)
	}

	if err := os.Symlink(os.Args[0], filepath.Join(dir, "credrun")); err != nil {
		t.Fatal(err)
	}

	for shell, script := range completers {
		t.Run(shell, func(t *testing.T) {
			path, err := exec.LookPath(shell)
			if err != nil {
				t.Skip("this computer does not have it")
			}

			extension := ""
			if shell == "pwsh" {
				extension = ".ps1"
			}

			file := filepath.Join(t.TempDir(), "script"+extension)
			if err := os.WriteFile(file, []byte(script), 0o600); err != nil {
				t.Fatal(err)
			}

			for line, want := range map[string]string{
				"credrun provider en":            "enable",
				"credrun add gh --secret T=":     "T=api T=github",
				"credrun --env=p":                "--env=prod",
				"credrun --env ":                 "dev prod",
				"credrun import " + dir + "/val": dir + "/values.env",
			} {
				cmd := exec.Command(path, file, line)
				cmd.Env = append(os.Environ(), asProgram+"=1", "PATH="+dir+":"+os.Getenv("PATH"),
					"CREDRUN_CONFIG=", "XDG_CONFIG_HOME="+filepath.Join(dir, "config"), "HOME="+dir)

				out, err := cmd.CombinedOutput()
				if err != nil {
					t.Errorf("%s: %v", line, err)
				}

				// Bash replaces only what follows the last "=".
				if got := strings.Join(strings.Fields(string(out)), " "); got != want && got != strings.NewReplacer("T=", "", "--env=", "").Replace(want) {
					t.Errorf("%q: got %q, want %q", line, got, want)
				}
			}
		})
	}
}
