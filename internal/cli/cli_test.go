//go:build unix

package cli_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"testing"

	"github.com/nehemming/credrun/internal/cli"
	"github.com/nehemming/credrun/internal/config"
	"github.com/nehemming/credrun/internal/provider/onepassword/sdktest"
	"github.com/nehemming/credrun/internal/provider/providertest"
	"github.com/nehemming/credrun/internal/release"
)

// example has secrets in two password managers. ADDRESS is where the first one is.
const example = `# my notes
providers:
  personal: {type: vault, address: ADDRESS}
  work: {type: 1password, account: Work}
secrets:
  github:
    provider: personal
    ref: team/kv/github#token
  jira:
    provider: work
    ref: op://Work/Jira/password
  aws:
    provider: personal
    environments:
      dev: {ref: team/kv/aws#key}
      prod: {provider: work, ref: op://Prod/AWS/key}
programs:
  sh:
    secrets: {GH_TOKEN: github, JIRA: jira}
    env: {REGION: eu-west-2}
  env:
    secrets: {AWS_KEY: aws}
  cat:
    files: {CONF: {template: app.ini.tmpl}}
  ./odd/name:
    env: {A: b}
`

// These are the values in the two password managers. No command may ever show one.
var (
	vaultValues = map[string]string{"team/kv/github#token": "hunter2-github", "team/kv/aws#key": "hunter2-dev"}
	appValues   = map[string]string{"Work/Jira/password": "hunter2-jira", "Prod/AWS/key": "hunter2-prod"}
)

// TestMain lets the test binary act as credrun when credrun starts itself again.
func TestMain(m *testing.M) {
	if code, helper := sdktest.App().Start(context.Background(), os.Args[1:]); helper {
		os.Exit(code)
	}

	if len(os.Args) > 1 && os.Args[1] == cli.FilesCommand {
		app := &cli.App{Stdin: os.Stdin, Stdout: os.Stdout, Stderr: os.Stderr, Exec: syscall.Exec}
		os.Exit(app.Run(context.Background(), os.Args[1:]))
	}

	os.Exit(m.Run())
}

type started struct {
	path      string
	args, env []string
}

type fixture struct {
	t *testing.T
	// These stand in for the password managers.
	vault *providertest.Vault
	app   *sdktest.Vault

	config  string
	project string
	stdin   string
	// input is used in place of stdin, if there is one.
	input   io.Reader
	started *started
	execErr error
	// releases is the address of a fake GitHub.
	releases string
	official bool
}

func setup(t *testing.T) *fixture {
	t.Helper()

	home := t.TempDir()
	f := &fixture{
		t:       t,
		vault:   providertest.ListenVault(t, vaultValues),
		app:     sdktest.Install(t, appValues),
		config:  filepath.Join(home, ".config", "credrun", "config.yaml"),
		project: t.TempDir(),
	}

	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("CREDRUN_CONFIG", "")
	t.Setenv("XDG_STATE_HOME", "")
	t.Setenv("VISUAL", "")
	t.Setenv("EDITOR", "")
	t.Chdir(f.project)

	f.write(f.config, f.example())
	f.write(filepath.Join(filepath.Dir(f.config), "app.ini.tmpl"), `pw={{ secret "github" }}`)

	return f
}

func (f *fixture) example() string { return strings.ReplaceAll(example, "ADDRESS", f.vault.Address) }

// asked returns what the password managers were asked for.
func (f *fixture) asked() []string {
	f.t.Helper()

	return append(f.vault.Reads(), f.app.State().Calls...)
}

func (f *fixture) write(path, text string) {
	f.t.Helper()

	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		f.t.Fatal(err)
	}

	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixture) read(path string) string {
	f.t.Helper()

	data, err := os.ReadFile(path)
	if err != nil {
		f.t.Fatal(err)
	}

	return string(data)
}

func (f *fixture) writeProject(text string) {
	f.t.Helper()
	f.write(filepath.Join(f.project, config.ProjectFile), text)
}

// run runs credrun and returns its exit code, standard output and standard error.
func (f *fixture) run(args ...string) (code int, stdout, stderr string) {
	f.t.Helper()

	var (
		out, errs bytes.Buffer
		input     io.Reader = strings.NewReader(f.stdin)
	)

	if f.input != nil {
		input = f.input
	}

	f.started = nil
	app := &cli.App{
		Stdin: input, Stdout: &out, Stderr: &errs,
		Version: "v1.0.0", Commit: "abc", Releases: f.releases, Official: f.official,
		Exec: func(path string, args, env []string) error {
			f.started = &started{path: path, args: args, env: env}

			return f.execErr
		},
	}

	code = app.Run(context.Background(), args)

	return code, out.String(), errs.String()
}

// want runs credrun, expects an exit code, and expects text in what it writes.
func (f *fixture) want(code int, args []string, parts ...string) string {
	f.t.Helper()

	got, stdout, stderr := f.run(args...)
	if got != code {
		f.t.Errorf("%q: exit code %d, want %d\n%s%s", args, got, code, stdout, stderr)
	}

	for _, part := range parts {
		if !strings.Contains(stdout+stderr, part) {
			f.t.Errorf("%q: %q is missing from:\n%s%s", args, part, stdout, stderr)
		}
	}

	if strings.Contains(stdout+stderr, "hunter2") {
		f.t.Errorf("%q shows a secret:\n%s%s", args, stdout, stderr)
	}

	return stdout + stderr
}

func (f *fixture) wantEnv(entries ...string) {
	f.t.Helper()

	if f.started == nil {
		f.t.Fatal("nothing was started")
	}

	for _, entry := range entries {
		if !slices.Contains(f.started.env, entry) {
			f.t.Errorf("%s is missing from the environment", entry)
		}
	}
}

func TestLaunch(t *testing.T) {
	f := setup(t)

	for _, args := range [][]string{{"sh", "-c", "x", "--env"}, {"run", "sh", "-c", "x", "--env"}} {
		f.want(0, args)
		f.wantEnv("GH_TOKEN=hunter2-github", "JIRA=hunter2-jira", "REGION=eu-west-2")

		if !slices.Equal(f.started.args, []string{"sh", "-c", "x", "--env"}) || !filepath.IsAbs(f.started.path) {
			t.Errorf("started %q %q", f.started.path, f.started.args)
		}
	}
}

func TestLaunchEnvironments(t *testing.T) {
	f := setup(t)

	f.want(0, []string{"--env", "dev", "env"})
	f.wantEnv("AWS_KEY=hunter2-dev")

	f.want(0, []string{"run", "--env=prod", "env"})
	f.wantEnv("AWS_KEY=hunter2-prod")

	f.want(1, []string{"env"}, "needs --env", "dev, prod")
	f.want(1, []string{"--env", "nope", "env"}, "dev, prod")

	if f.started != nil {
		t.Error("the program was started without its secrets")
	}
}

func TestLaunchProfile(t *testing.T) {
	f := setup(t)

	f.want(0, []string{"--profile", "sh", "ls"})
	f.wantEnv("GH_TOKEN=hunter2-github")

	f.want(0, []string{"run", "--profile", "sh", "ls"})
	f.wantEnv("GH_TOKEN=hunter2-github")
}

func TestLaunchWithFile(t *testing.T) {
	f := setup(t)

	code, stdout, stderr := f.run("--profile", "cat", "sh", "-c", `cat "$CONF"; exit 5`)
	if code != 5 || stdout != "pw=hunter2-github" || stderr != "" {
		t.Errorf("got %d, %q, %q", code, stdout, stderr)
	}
}

// TestLaunchUnsafeDirectory makes sure that nothing is read if there is no safe place for
// the files.
func TestLaunchUnsafeDirectory(t *testing.T) {
	f := setup(t)

	open := filepath.Join(f.project, "open")
	if err := errors.Join(os.Mkdir(open, 0o700), os.Chmod(open, 0o777)); err != nil {
		t.Fatal(err)
	}

	t.Setenv("TMPDIR", open)
	f.want(1, []string{"cat"}, "cannot use the temporary directory", "other users")

	if len(f.asked()) != 0 {
		t.Error("asked a password manager")
	}
}

func TestLaunchErrors(t *testing.T) {
	f := setup(t)

	f.want(1, []string{"unknown"}, "not configured", "credrun add")
	f.want(1, []string{"--profile", "sh", "credrun-no-such-program"}, "not found")

	// A program in the current directory must not get the secrets of its namesake.
	f.write(filepath.Join(f.project, "sh"), "#!/bin/sh\n")
	f.want(1, []string{"./sh"}, "not configured")

	if asked := f.asked(); len(asked) != 0 {
		t.Errorf("asked for nothing: %q", asked)
	}

	f.execErr = os.ErrPermission
	f.want(1, []string{"sh"}, "permission denied")

	f.app.Change(func(s *sdktest.State) { s.Values["Work/Jira/password"] = "" })
	f.want(1, []string{"sh"}, "Work/Jira/password: the field is empty")

	f.app.Change(func(s *sdktest.State) { s.Error = "the app is locked" })
	f.want(1, []string{"sh"}, `provider "work"`, "the app is locked")

	f.vault.Remove("team/kv/github#token")
	f.want(1, []string{"sh"}, "team/kv/github#token: there is no such secret")
}

// TestLaunchTemplateWithCondition reads every secret that the template names, because it
// cannot know which ones the condition will choose.
func TestLaunchTemplateWithCondition(t *testing.T) {
	f := setup(t)
	f.write(filepath.Join(filepath.Dir(f.config), "app.ini.tmpl"), `{{ if secret "github" }}{{ secret "jira" }}{{ end }}`)
	f.want(0, []string{"show", "cat"}, "using github, jira")
	f.want(0, []string{"check", "-v", "cat"}, "team/kv/github", "Work/Jira")
}

func TestProviderErrors(t *testing.T) {
	f := setup(t)

	f.write(f.config, strings.Replace(example, "ADDRESS", "''", 1))
	f.want(1, []string{"sh"}, "invalid provider settings", "needs address")
	f.want(1, []string{"check", "sh"}, "needs address")

	f.write(f.config, strings.Replace(example, "type: vault", "type: other", 1))
	f.want(1, []string{"sh"}, `type "other"`, "aws, azure, google")
}

func TestUsage(t *testing.T) {
	f := setup(t)

	f.want(0, []string{"--help"}, "Usage:", "Commands:")
	f.want(0, []string{"--version"}, "credrun v1.0.0")
	f.want(0, []string{"check", "--help"}, "Usage: credrun check", "--env")
	f.want(0, []string{"help"}, "Usage:", "Commands:")
	f.want(0, []string{"provider", "--help"}, "Usage: credrun provider COMMAND", "configure NAME")
	f.want(2, []string{"help", "nope"}, `no command "nope"`)
	f.want(2, []string{"help", "--nope"}, "unknown option --nope", "credrun help --help")
	f.want(1, []string{"check", "--", "--env"}, `not configured: "--env"`)
	f.want(2, nil, "name a program")
	f.want(2, []string{"--nope"}, "--help")
	f.want(2, []string{"ls", "--nope"}, "unknown option --nope")
	f.want(0, []string{"-h"}, "Usage:", "Commands:")
	f.want(0, []string{"check", "-h"}, "Usage: credrun check")
	f.want(2, []string{"-version"}, "-version needs two dashes: --version")
	f.want(2, []string{"-env", "dev", "env"}, "-env needs two dashes: --env")
	f.want(2, []string{"run", "-env=dev", "env"}, "-env needs two dashes: --env", "credrun run --help")
	f.want(2, []string{"provider", "-help"}, "credrun provider ls")
	f.want(1, []string{"check", "--env", "--", "nope"}, `not configured: "nope"`)

	for _, args := range [][]string{
		{"run"}, {"ls", "x"}, {"show"}, {"show", "a", "b"}, {"where"}, {"edit", "x", "y"}, {"config"}, {"config", "location", "x"}, {"config", "show", "x"}, {"cookbook", "x", "y"}, {"scan"},
		{"trust", "x"}, {"init", "x"}, {"aliases"}, {"aliases", "tcsh"}, {"completion"}, {"completion", "tcsh"}, {"completion", "--nope"}, {"run", "--nope"}, {"import"}, {"import", "file"}, {"check", "--nope"}, {"version", "x"}, {"verify", "x"},
	} {
		f.want(2, args)
	}
}

func TestVersionAndVerify(t *testing.T) {
	f := setup(t)

	out := f.want(0, []string{"version"}, "credrun v1.0.0\n", "commit  abc\n", "sha256  ")
	_, rest, _ := strings.Cut(out, "sha256  ")
	checksum, _, _ := strings.Cut(rest, "\n")

	published := checksum
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(published + "  " + release.FileName(runtime.GOOS, runtime.GOARCH) + "\n"))
	}))
	defer server.Close()

	f.releases = server.URL
	f.want(0, []string{"verify"})

	published = "0000"
	f.want(1, []string{"verify"}, "NOT THE PUBLISHED ONE", checksum)
}

// TestOfficial makes sure that a released copy runs nothing unless it is the published one.
func TestOfficial(t *testing.T) {
	f := setup(t)
	f.official = true

	out := f.want(0, []string{"version"}) // works in any copy
	_, rest, _ := strings.Cut(out, "sha256  ")
	checksum, _, _ := strings.Cut(rest, "\n")

	published, requests := "0000", 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests++

		_, _ = w.Write([]byte(published + "  " + release.FileName(runtime.GOOS, runtime.GOARCH) + "\n"))
	}))
	defer server.Close()

	f.releases = server.URL
	for _, args := range [][]string{{"sh"}, {"run", "sh"}, {"ls"}, {"check"}} {
		f.want(1, args, "NOT THE PUBLISHED ONE")
	}

	if f.started != nil || len(f.asked()) != 0 {
		t.Error("a wrong copy started a program, or asked a password manager")
	}

	f.releases = "http://127.0.0.1:1"
	f.want(1, []string{"ls"}, "needs the internet")

	f.releases, published, requests = server.URL, checksum, 0
	f.want(0, []string{"sh"})
	f.wantEnv("GH_TOKEN=hunter2-github")
	f.want(0, []string{"ls"})

	if requests != 1 {
		t.Errorf("asked %d times", requests)
	}

	t.Setenv("HOME", "")
	f.want(1, []string{"--config", f.config, "ls"}, "check this copy")
}

func TestConfigErrors(t *testing.T) {
	f := setup(t)

	commands := [][]string{
		{"sh"}, {"ls"}, {"show", "sh"}, {"check"}, {"where", "x"}, {"aliases", "zsh"}, {"add", "x", "--var=A=b"}, {"docker", "ps"},
		{"import", "--provider=personal", "--item=team/kv/new", "--name=n", "file"},
	}

	f.write(f.config, "nope: 1")

	for _, args := range commands {
		f.want(1, args, "nope")
	}

	if err := os.Remove(f.config); err != nil {
		t.Fatal(err)
	}

	for _, args := range commands {
		f.want(1, args, "credrun init")
	}

	t.Setenv("HOME", "")
	f.want(1, []string{"ls"}, "home directory")
}

func TestConfigPaths(t *testing.T) {
	f := setup(t)
	other := t.TempDir()

	f.write(filepath.Join(other, "credrun", "config.yaml"), "programs: {other: {env: {A: b}}}")
	f.want(0, []string{"--config", filepath.Join(other, "credrun", "config.yaml"), "ls"}, "other")

	t.Setenv("XDG_CONFIG_HOME", other)
	f.want(0, []string{"ls"}, "other")
}

func TestList(t *testing.T) {
	f := setup(t)
	f.writeProject("programs: {sh: {secrets: {A: github}}, tool: {env: {B: c}}}")

	out := f.want(0, []string{"ls"}, "NAME", "aws", "yours", "tool", "project (not trusted)")
	if strings.Contains(out, "JIRA") {
		t.Errorf("the project replaces sh:\n%s", out)
	}

	f.want(0, []string{"trust", "--yes"})

	if out := f.want(0, []string{"ls"}); strings.Contains(out, "not trusted") {
		t.Errorf("got:\n%s", out)
	}
}

func TestShow(t *testing.T) {
	f := setup(t)

	f.want(0, []string{"show", "sh"}, "github", "personal: team/kv/github#token", `"eu-west-2"`)
	f.want(0, []string{"show", "cat"}, "CONF", "app.ini.tmpl", "using github")
	f.want(0, []string{"show", "--env", "prod", "env"}, "work: op://Prod/AWS/key")
	f.want(1, []string{"show", "env"}, "needs --env")
	f.want(1, []string{"show", "nope"}, "not configured")

	if asked := f.asked(); len(asked) != 0 {
		t.Errorf("show read secrets: %q", asked)
	}
}

// TestShowAligned makes sure that a row without its last column does not move the others.
func TestShowAligned(t *testing.T) {
	f := setup(t)

	lines := strings.Split(f.want(0, []string{"show", "sh"}), "\n")
	column := strings.Index(lines[0], "KEPT IN")

	for _, line := range lines[1:3] {
		if strings.Index(line, "personal:")+strings.Index(line, "work:")+1 != column {
			t.Errorf("not in line:\n%s", strings.Join(lines, "\n"))
		}
	}
}

func TestWhere(t *testing.T) {
	f := setup(t)
	f.writeProject("programs: {tool: {secrets: {A: mystery}}}")

	if out := f.want(0, []string{"where", "GITHUB"}, "sh", "cat"); strings.Contains(out, "aws") {
		t.Errorf("got:\n%s", out)
	}

	f.want(0, []string{"where", "aws"}, "team/kv/aws#key (dev)", "Prod/AWS/key (prod)")
	f.want(0, []string{"where", "mystery"}, "tool", "not configured")
	f.want(0, []string{"where", "zzz"}, `Nothing uses "zzz"`)
}

func TestCheck(t *testing.T) {
	f := setup(t)

	f.want(0, []string{"check", "-v"}, "ok      personal: team/kv/aws#key", "ok      work: op://Prod/AWS/key", "ok      work: op://Work/Jira/password")

	// The app is asked for everything at once, and the server for each secret.
	if asked := f.asked(); len(asked) != 3 {
		t.Errorf("each must be asked once: %q", asked)
	}

	out := f.want(0, []string{"check", "-v", "--env", "dev", "env"}, "team/kv/aws")
	if strings.Contains(out, "prod") || strings.Contains(out, "Jira") {
		t.Errorf("got:\n%s", out)
	}

	f.want(1, []string{"check", "-v", "--env", "nope"}, "FAILED  aws", "ok      work: op://Work/Jira/password")
	f.want(1, []string{"check", "nope"}, "not configured")

	f.app.Change(func(s *sdktest.State) { s.Values["Work/Jira/password"] = "" })
	f.want(1, []string{"check", "-v"}, "FAILED  work: op://Work/Jira/password", "ok      work: op://Prod/AWS/key", "some secrets could not be read")

	// A failure must not make the user approve again.
	f.app.Change(func(s *sdktest.State) { s.Calls = nil })
	f.want(1, []string{"check", "--env=dev"}, "FAILED  work: op://Work/Jira/password")

	if calls := f.app.State().Calls; len(calls) != 1 {
		t.Errorf("the app must be asked once: %q", calls)
	}

	f.app.Change(func(s *sdktest.State) { s.Error = "the app is locked" })
	f.vault.Fail("the server is sealed")
	f.want(1, []string{"check"}, "FAILED  work: op://Work/Jira/password", "the app is locked",
		"FAILED  personal: team/kv/aws#key", "the server is sealed")
}

func TestCheckProject(t *testing.T) {
	f := setup(t)
	f.writeProject("programs: {tool: {secrets: {A: mystery}}}")

	f.want(0, []string{"check"})
	f.want(1, []string{"check", "tool"}, "not trusted")
	f.want(0, []string{"trust", "--yes"})
	f.want(1, []string{"check"}, "FAILED  mystery", "not in the secrets section")
}

func TestTrust(t *testing.T) {
	f := setup(t)
	f.want(2, []string{"trust"}, "there is no .credrun.yaml")

	f.writeProject("programs: {sh: {secrets: {A: jira}, env: {B: \"\\e[2J\"}, files: {F: {template: t}}}}")
	f.write(filepath.Join(f.project, "t"), `{{ secret "github" }}`)

	// The user's own settings for sh must not be used in place of the project's.
	f.want(1, []string{"sh"}, "not trusted", "credrun trust")

	if len(f.asked()) != 0 || f.started != nil {
		t.Error("an unapproved project was used")
	}

	// The summary shows everything the project asks for, and no terminal commands.
	if out := f.want(1, []string{"trust"}, "jira", "github", "[y/N]", "nothing was approved"); strings.Contains(out, "\x1b") {
		t.Errorf("got %q", out)
	}

	f.want(1, []string{"sh"}, "not trusted")

	f.stdin = "y\n"
	f.want(0, []string{"trust"})
	f.want(0, []string{"trust"})

	f.stdin = ""

	if code, stdout, _ := f.run("sh", "-c", `echo "$A"; cat "$F"`); code != 0 || stdout != "hunter2-jira\nhunter2-github" {
		t.Errorf("got %d, %q", code, stdout)
	}

	// Approval follows the content of the template too.
	f.write(filepath.Join(f.project, "t"), `{{ secret "aws" }}`)
	f.want(1, []string{"sh"}, "not trusted")
	f.want(0, []string{"trust", "--yes"})
	f.want(0, []string{"trust", "--revoke"})
	f.want(1, []string{"sh"}, "not trusted")
}

func TestTrustFromSubdirectory(t *testing.T) {
	f := setup(t)
	f.writeProject("programs: {sh: {env: {FROM: project}}}")
	f.want(0, []string{"trust", "--yes"})

	sub := filepath.Join(f.project, "a", "b")
	if err := os.MkdirAll(sub, 0o700); err != nil {
		t.Fatal(err)
	}

	t.Chdir(sub)
	f.want(0, []string{"sh"})
	f.wantEnv("FROM=project")
}

func TestBrokenProject(t *testing.T) {
	f := setup(t)
	f.writeProject("providers: {}")

	for _, args := range [][]string{{"sh"}, {"ls"}, {"check"}, {"where", "x"}, {"trust"}} {
		f.want(1, args, "providers not found")
	}
}

func TestBrokenTrustStore(t *testing.T) {
	f := setup(t)
	f.writeProject("programs: {sh: {env: {A: b}}}")

	state := t.TempDir()
	t.Setenv("XDG_STATE_HOME", state)

	store := filepath.Join(state, "credrun", "trusted.json")
	f.write(store, "{")
	f.want(1, []string{"sh"}, "check approval")

	f.write(store, "{}")

	lock(t, filepath.Dir(store))

	f.want(1, []string{"trust", "--yes"}, "record approval")
	f.want(1, []string{"trust", "--revoke"}, "withdraw approval")

	t.Setenv("XDG_STATE_HOME", "")
	t.Setenv("HOME", "")
	f.want(1, []string{"--config", f.config, "sh"}, "home directory")
}

func TestAliases(t *testing.T) {
	f := setup(t)
	f.writeProject("programs: {evil: {env: {A: b}}}")

	for _, shell := range []string{"zsh", "bash", "fish"} {
		want := "alias cat='credrun run cat'\nalias env='credrun run env'\nalias sh='credrun run sh'\n"
		if out := f.want(0, []string{"aliases", shell}); out != want {
			t.Errorf("%s: got:\n%s", shell, out)
		}
	}
}

func TestEdit(t *testing.T) {
	f := setup(t)

	if err := os.Remove(f.config); err != nil {
		t.Fatal(err)
	}

	editor := filepath.Join(t.TempDir(), "editor")
	f.write(editor, "#!/bin/sh\necho \"flag $1\"\nprintf '%s' \"$ADD\" >> \"$2\"\n")

	if err := os.Chmod(editor, 0o700); err != nil {
		t.Fatal(err)
	}

	// The starter file must be valid as it is.
	t.Setenv("EDITOR", editor+" --wait")
	f.want(0, []string{"edit"}, "flag --wait")

	if got := f.read(f.config); !strings.Contains(got, "providers:") {
		t.Errorf("got:\n%s", got)
	}

	t.Setenv("ADD", "nope: 1\n")
	t.Setenv("VISUAL", editor+" --visual")
	f.want(1, []string{"edit"}, "flag --visual", "your changes are saved", "nope")

	t.Setenv("VISUAL", "false")
	f.want(1, []string{"edit"}, "run editor false")

	// The argument wins, and can have arguments of its own.
	t.Setenv("ADD", "")
	f.write(f.config, "programs: {}\n")
	f.want(0, []string{"edit", editor + " --given"}, "flag --given")
	f.want(1, []string{"edit", "credrun-no-such-editor"}, "run editor credrun-no-such-editor")

	t.Setenv("VISUAL", "")
	t.Setenv("EDITOR", "")
	t.Setenv("PATH", t.TempDir())
	f.want(1, []string{"edit"}, "run editor vi")

	f.want(1, []string{"--config", filepath.Join(f.config, "x", "y"), "edit"})
}

func TestEditCannotCreate(t *testing.T) {
	f := setup(t)

	locked := t.TempDir()
	lock(t, locked)

	f.want(1, []string{"--config", filepath.Join(locked, "c.yaml"), "edit"}, "create configuration")
}

func TestImport(t *testing.T) {
	f := setup(t)
	env := filepath.Join(f.project, ".env")
	f.write(env, "API_KEY=hunter2-api\nEMPTY=\nexport OTHER='hunter2 other'\n")

	args := []string{"import", "--provider=personal", "--item=team/kv/my-app", "--name=myapp", "--program=tool", env}
	f.want(0, args, "skipped EMPTY")

	if f.vault.Value("team/kv/my-app#API_KEY") != "hunter2-api" || f.vault.Value("team/kv/my-app#OTHER") != "hunter2 other" {
		t.Error("the values were not stored")
	}

	// What import wrote is enough to use the new item.
	f.want(0, []string{"check", "-v", "tool"}, "team/kv/my-app#API_KEY")

	if f.read(env) == "" {
		t.Error("the .env file must be left for the user to delete")
	}

	updated := f.read(f.config)
	if !strings.HasPrefix(updated, "# my notes\n") || strings.Contains(updated, "hunter2") {
		t.Errorf("got:\n%s", updated)
	}

	f.want(0, []string{"show", "tool"}, "API_KEY", "myapp-api-key", "personal: team/kv/my-app#OTHER")

	// The same name again is refused before anything is stored.
	asked := len(f.asked())
	f.want(1, args, `already has "myapp-other"`)

	if len(f.asked()) != asked {
		t.Error("the password manager was asked")
	}
}

func TestImportFromStdin(t *testing.T) {
	f := setup(t)
	f.stdin = "A=hunter2"
	f.want(0, []string{"import", "--provider=work", "--item=Work/New", "--name=new", "-"})

	if f.app.State().Values["Work/New/A"] != "hunter2" {
		t.Error("the value was not stored")
	}

	f.want(1, []string{"show", "new"}, "not configured")
}

func TestImportErrors(t *testing.T) {
	f := setup(t)
	before := f.read(f.config)

	args := func(change ...string) []string {
		base := []string{"import", "--provider=personal", "--item=team/kv/new", "--name=new"}

		return append(append(base, change...), "-")
	}

	f.stdin = "A=hunter2"
	f.want(1, args("--provider=nope"), "not in the providers section")
	f.want(1, args("--name=a b"), "would not be valid")
	f.want(1, args("--item=nothing"), "store item", "is not a mount")
	f.want(1, args("--program=sh"), `already has "sh"`)
	f.want(1, []string{"import", "--provider=personal", "--item=team/kv/new", "--name=n", "/no/such/file"}, "no such file")

	f.vault.Fail("read only")
	f.want(1, args(), "store item", "read only")

	f.stdin = "hunter2"
	f.want(1, args(), "want NAME=value")

	f.stdin = "A="
	f.want(2, args(), "no values")

	if f.read(f.config) != before {
		t.Error("a failed import changed the configuration")
	}
}

func TestImportCannotSave(t *testing.T) {
	f := setup(t)
	f.stdin = "A=hunter2"

	lock(t, filepath.Dir(f.config))

	f.want(1, []string{"import", "--provider=personal", "--item=team/kv/new", "--name=new", "-"}, "the item was stored, but")
}

// lock makes a directory read-only until the test ends.
func lock(t *testing.T, dir string) {
	t.Helper()

	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
}
