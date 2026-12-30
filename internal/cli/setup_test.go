//go:build unix

package cli_test

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/nehemming/credrun/internal/provider/onepassword/sdktest"
)

func (f *fixture) remove(path string) {
	f.t.Helper()

	if err := os.Remove(path); err != nil {
		f.t.Fatal(err)
	}
}

// allOff is what the configuration begins with: every provider, with nothing that favors one.
const allOff = `  aws:
    enabled: false
    region: # the region, if the profile does not say (optional)
    profile: # the profile in your AWS configuration, if it is not the usual one (optional)
  azure:
    enabled: false
    vault: # the vault's name, or its whole address
    tenant: # the ID of the Microsoft Entra tenant to sign in to (optional)
    client_id: # the ID of your organization's own app registration, to sign in with (optional)
  google:
    enabled: false
    project: # the ID of the Google Cloud project
  keeper:
    enabled: false
  1password:
    enabled: false
    account: # the account's name, at the top left of the 1Password app
  vault:
    enabled: false
    address: # the server's address, such as https://vault.example.com:8200
    namespace: # the namespace to use (optional)
`

// TestInit follows a new user from nothing to a working program. Nothing is printed when there
// is no problem, and nothing asks a question.
func TestInit(t *testing.T) {
	f := setup(t)
	f.remove(f.config)

	f.want(2, nil, "credrun init")
	f.want(1, []string{"add", "sh", "--var", "A=b"}, "credrun init")

	for _, args := range [][]string{
		{"init"},
		{"ls"},
		{"provider", "configure", "personal", "--type", "vault", "--set", "address=" + f.vault.Address},
		{"provider", "configure", "--type=1password", "--set=account=Work", "work"},
		{"secret", "add", "github", "--ref", `"team/kv/github#token"`},
		{"secret", "add", "--provider=work", "--ref=op://Work/Jira/password", "issues"},
		{"add", "sh", "--secret", "GH_TOKEN=github", "--var", "NETWORK=a=b: #1", "--secret=ISSUES=issues", "--var=EMPTY="},
		{"add", "sh", "--secret", "SAME=github"},
		{"add", "shell", "--run", "sh -c", "--var", "A=b"},
		{"init", "--project"},
		{"trust", "--yes"},
		{"trust"},
		{"trust", "--revoke"},
		{"check"},
		{"sh"},
	} {
		if code, stdout, stderr := f.run(args...); code != 0 || (stdout+stderr != "" && args[0] != "ls") {
			t.Fatalf("%q: exit code %d, printed %q and %q", args, code, stdout, stderr)
		}
	}

	f.wantEnv("GH_TOKEN=hunter2-github", "SAME=hunter2-github", "ISSUES=hunter2-jira", "NETWORK=a=b: #1", "EMPTY=")

	f.want(0, []string{"shell", "true"})

	if got := strings.Join(f.started.args, " "); got != "sh -c true" {
		t.Errorf("started %q", got)
	}

	var got strings.Builder

	for line := range strings.Lines(f.read(f.config)) {
		if text := strings.TrimSpace(line); text != "" && !strings.HasPrefix(text, "#") {
			got.WriteString(line)
		}
	}

	want := `providers:
  work:
    enabled: true
    type: 1password
    account: Work
  personal:
    enabled: true
    type: vault
    address: ` + f.vault.Address + `
` + allOff + `default_provider: personal
secrets:
  issues:
    provider: work
    ref: op://Work/Jira/password
  github:
    ref: team/kv/github#token
programs:
  shell:
    run: [sh, -c]
    env:
      A: b
  sh:
    secrets:
      SAME: github
      GH_TOKEN: github
      ISSUES: issues
    env:
      NETWORK: 'a=b: #1'
      EMPTY: ""
`
	if got.String() != want {
		t.Errorf("got:\n%s", got.String())
	}

	// Running it again changes nothing.
	before := f.read(f.config)
	f.want(1, []string{"init"}, "already exists")
	f.want(1, []string{"init", "--project"}, "already exists")
	f.want(1, []string{"add", "sh", "--var", "NETWORK=other"}, "credrun: sh already has NETWORK")
	f.want(1, []string{"add", "sh", "--secret", "NETWORK=github"}, "sh already has NETWORK")
	f.want(1, []string{"add", "shell", "--run", "other"}, `already has "run"`)
	f.want(1, []string{"secret", "add", "github", "--ref", "a/b#c"}, `already has "github"`)
	f.want(2, []string{"provider", "configure", "work", "--type=keeper"}, "has the type 1password already")

	if f.read(f.config) != before {
		t.Error("the file was changed")
	}
}

func TestInitCannotCreate(t *testing.T) {
	f := setup(t)
	locked := t.TempDir()
	lock(t, locked)

	f.want(1, []string{"--config", filepath.Join(locked, "c.yaml"), "init"}, "create file")
	f.want(1, []string{"--config", filepath.Join(f.config, "x"), "init"}, "create file")
}

func TestProvider(t *testing.T) {
	f := setup(t)
	add := []string{"provider", "configure", "new"}

	f.want(0, []string{"provider", "types"}, "1password", "aws", "azure", "google", "keeper", "vault", "MOUNT/PATH#FIELD", "(optional)")

	f.want(0, append(add, "--type=vault", "--set=address=https://vault.example.com", "--default"))
	f.want(0, []string{"secret", "add", "db", "--ref=kv/app#password"})
	f.want(0, []string{"where", "kv/app"}, "Nothing uses")
	f.want(0, []string{"provider", "default", "work"})

	if text := f.read(f.config); !strings.Contains(text, "default_provider: work\n") || strings.Count(text, "default_provider") != 1 {
		t.Errorf("got:\n%s", text)
	}

	for want, args := range map[string][]string{
		"provider ls|configure|enable|disable|default|login|types": {"provider"},
		"credrun secret add":           {"secret", "remove"},
		"provider configure NAME":      {"provider", "configure"},
		"provider enable NAME":         {"provider", "enable"},
		"provider disable NAME":        {"provider", "disable"},
		"provider ls":                  {"provider", "ls", "x"},
		"has a secret in it":           {"provider", "configure", "x", "--type=vault", "--set=address=https://a:hunter2@example.com"},
		"write --set as NAME=VALUE":    {"provider", "configure", "x", "--type=aws", "--set=hunter2"},
		"provider types":               {"provider", "types", "x"},
		"provider default NAME":        {"provider", "default"},
		"provider login NAME":          {"provider", "login"},
		"secret add NAME --ref":        {"secret", "add", "x"},
		"secret add NAME":              {"secret", "add", "--ref=a"},
		"looks like the secret itself": {"secret", "add", "x", "--ref=ghp_hunter2"},
		"flag provided but not":        {"secret", "add", "x", "--nope"},
	} {
		f.want(2, args, want)
	}

	for want, args := range map[string][]string{
		"is not one that credrun supports": {"provider", "configure", "other"},
		`aws has no setting "regoin"`:      {"provider", "configure", "aws", "--set=regoin=a"},
		"vault needs address":              {"provider", "configure", "vault"},
		"letters, digits":                  {"provider", "configure", "a b", "--type=aws"},
		`"other" is not in the providers`:  {"provider", "default", "other"},
		`"x" is not in the providers`:      {"provider", "enable", "x"},
		`provider "none" is not in`:        {"secret", "add", "x", "--provider=none", "--ref=a"},
		"write \"wrong\" as op://":         {"secret", "add", "x", "--provider=work", "--ref=wrong"},
		"does not need credrun to log in":  {"provider", "login", "work"},
		`"none" is not in the providers`:   {"provider", "login", "none"},
	} {
		f.want(1, args, want)
	}

	f.write(f.config, "")
	f.want(2, []string{"secret", "add", "x", "--ref=a"}, "there is no default")
	f.want(2, []string{"import", "--item=a/b", "--name=a", "-"}, "there is no default")

	f.write(f.config, "{providers: {aws: }, default_provider: }")
	f.want(1, []string{"provider", "default", "aws"}, "on its own line")
	f.want(1, []string{"provider", "enable", "aws"}, "set up provider", "on its own line")

	f.write(f.config, "providers: {}\nsecrets: {}\n")
	f.want(1, []string{"provider", "configure", "aws", "--set=region=x"}, "set up provider", "on its own line")
	f.want(1, []string{"provider", "configure", "keeper"}, "set up provider", "on its own line")

	f.remove(f.config)
	f.want(1, []string{"provider", "login", "x"}, "credrun init")
	f.want(1, []string{"provider", "ls"}, "credrun init")
}

// TestConfigure sets up providers in a new configuration by answering questions.
func TestConfigure(t *testing.T) {
	f := setup(t)
	f.remove(f.config)
	f.want(0, []string{"init"})

	if text := f.read(f.config); !strings.Contains(text, "default_provider:\n") || strings.Contains(text, "enabled: true") {
		t.Errorf("a provider is preferred:\n%s", text)
	}

	secret := []string{"secret", "add", "x", "--ref=kv/app#password"}
	f.want(2, secret, "there is no default")
	f.want(1, []string{"provider", "default", "vault"}, `"vault" is not enabled`, "credrun provider configure vault")
	f.want(1, []string{"provider", "enable", "vault"}, "vault needs address")

	f.stdin = "https://vault.example.com\n\n"
	f.want(0, []string{"provider", "configure", "vault"}, "address, the server's address", "namespace, the namespace to use (optional): ")

	// Enter keeps the answers from before.
	f.stdin = "\nteam\n"
	f.want(0, []string{"provider", "configure", "vault"}, "[https://vault.example.com]")
	f.want(0, []string{"provider", "enable", "aws"})
	f.want(0, []string{"provider", "ls"}, "vault      vault      yes      yes", "aws        aws        yes      no", "keeper     keeper     no       no")

	for _, want := range []string{
		"  vault:\n    enabled: true\n    address: https://vault.example.com # the server's", "\n    namespace: team # the", "default_provider: vault\n",
	} {
		if text := f.read(f.config); !strings.Contains(text, want) {
			t.Errorf("%q is missing from:\n%s", want, text)
		}
	}

	// The settings of one that is off stay, but nothing can use it.
	f.want(0, secret)
	f.want(0, []string{"add", "sh", "--secret", "X=x"})
	f.want(0, []string{"provider", "disable", "vault"})
	f.want(1, []string{"sh"}, `"vault" is not enabled`)
	f.want(0, []string{"provider", "configure", "aws", "--set", "region=eu-west-2"})

	if text := f.read(f.config); !strings.Contains(text, "address: https://vault.example.com") || !strings.Contains(text, "default_provider: aws\n") {
		t.Errorf("got:\n%s", text)
	}
}

func TestLogin(t *testing.T) {
	f := setup(t)
	f.want(0, []string{"provider", "configure", "team", "--type=keeper"})

	login := []string{"provider", "login", "team"}
	f.want(1, login, "there was no token")

	f.stdin = "hunter2\n"
	f.want(1, login, "One-time token", `provider "team"`, "US:TOKEN")
}

// TestAddPlain runs a program that has settings and no secrets.
func TestAddPlain(t *testing.T) {
	f := setup(t)

	f.want(0, []string{"add", "true", "--var", "NETWORK=example.net"})
	f.want(0, []string{"check", "true"})
	f.want(0, []string{"true"})
	f.wantEnv("NETWORK=example.net")

	if asked := f.asked(); len(asked) != 0 {
		t.Errorf("asked for %q", asked)
	}
}

// TestAddKeepsSecretsOut makes sure that a secret typed by mistake is not stored or shown.
func TestAddKeepsSecretsOut(t *testing.T) {
	f := setup(t)
	before := f.read(f.config)

	// want fails the test if the output has hunter2.
	for want, args := range map[string][]string{
		"MY_TOKEN looks like a secret": {"new", "--var", "MY_TOKEN=hunter2"},
		"api_key looks like a secret":  {"new", "--var", "api_key=hunter2"},
		"never an address or a value":  {"new", "--secret", "A=hunter2"},
		"write --secret as NAME":       {"new", "--secret", "hunter2"},
		"write --var as NAME":          {"new", "--var", "=hunter2"},
		"credrun add NAME":             {"new", "--var", "A=x", "hunter2"},
		"credrun add NAME [--run":      {"TOKEN=hunter2", "--var", "A=x"},
	} {
		f.want(2, append([]string{"add"}, args...), want)
	}

	if f.read(f.config) != before {
		t.Error("the file was changed")
	}

	f.want(0, []string{"add", "new", "--plain", "--var", "SORT_KEY=name"})
}

func TestAddErrors(t *testing.T) {
	f := setup(t)

	for want, args := range map[string][]string{
		"[--var VARIABLE=VALUE]":  {"new"},
		"credrun add NAME":        {"--var", "A=x"},
		"letters, digits":         {"new", "--var", "A-B=x"},
		"new already has A":       {"new", "--var", "A=x", "--var", "A=y"},
		"needs the name of a sec": {"new", "--secret", "A=op://V/I/f"},
		"not be valid":            {"a b", "--var", "A=x"},
	} {
		if code, _, out := f.run(append([]string{"add"}, args...)...); code == 0 || !strings.Contains(out, want) {
			t.Errorf("%q: got %d, want %q:\n%s", args, code, want, out)
		}
	}

	other := filepath.Join(t.TempDir(), "c.yaml")
	f.write(other, "programs: {}")
	f.want(1, []string{"--config", other, "add", "new", "--var", "A=x"}, "on its own line")
	f.want(1, []string{"--config", other, "add", "new", "--run", "x"}, "on its own line")

	lock(t, filepath.Dir(f.config))
	f.want(1, []string{"add", "new", "--var", "A=x"}, "update configuration")
}

// TestCancel presses Ctrl-C while a password manager hangs in a way that ignores it.
func TestCancel(t *testing.T) {
	for _, args := range [][]string{{"sh"}, {"check"}} {
		f := setup(t)
		f.app.Change(func(s *sdktest.State) { s.Hang = true })

		go func() {
			for len(f.app.State().Helpers) == 0 {
				time.Sleep(10 * time.Millisecond)
			}

			_ = syscall.Kill(os.Getpid(), syscall.SIGINT)
		}()

		started := time.Now()
		if out := f.want(130, args, "canceled"); strings.Contains(out, "FAILED") {
			t.Errorf("got:\n%s", out)
		}

		if f.started != nil || time.Since(started) > 5*time.Second {
			t.Errorf("%q did not stop", args)
		}
	}
}
