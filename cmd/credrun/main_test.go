//go:build unix

package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/nehemming/credrun/internal/provider/onepassword"
	"github.com/nehemming/credrun/internal/provider/onepassword/sdktest"
	"github.com/nehemming/credrun/internal/provider/providertest"
)

// asProgram makes the test binary act as credrun, with a fake 1Password SDK.
const asProgram = "CREDRUN_TEST_AS_PROGRAM"

func TestMain(m *testing.M) {
	if os.Getenv(asProgram) == "" {
		os.Exit(m.Run())
	}

	os.Exit(run(context.Background(), sdktest.App(), os.Args[1:]))
}

// program returns a command that runs credrun with a configuration for sh. Its secret x is in the
// fake 1Password, and y in a Vault server, because these tests are about credrun's processes.
func program(t *testing.T, needs string, script string) *exec.Cmd {
	t.Helper()

	vault := providertest.ListenVault(t, map[string]string{"team/kv/app#two": "second"})

	dir := t.TempDir()
	for name, text := range map[string]string{
		"config.yaml": `
providers: {a: {type: 1password, account: Mine}, b: {type: vault, address: '` + vault.Address + `'}}
secrets: {x: {provider: a, ref: 'op://V/I/one'}, y: {provider: b, ref: 'team/kv/app#two'}}
programs: {sh: ` + needs + `}
`,
		"file.tmpl": `file {{ secret "x" }}`,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	cmd := exec.Command(os.Args[0], "--config", filepath.Join(dir, "config.yaml"), "sh", "-c", script)
	cmd.Env = append(os.Environ(), asProgram+"=1")
	cmd.Dir = t.TempDir()

	return cmd
}

func TestNewApp(t *testing.T) {
	app := newApp()
	if app.Version == "" || app.Commit == "" || app.Releases == "" || app.Exec == nil {
		t.Errorf("got %+v", app)
	}
}

// TestProgram starts a real program, through everything except the SDK itself.
func TestProgram(t *testing.T) {
	vault := sdktest.Install(t, map[string]string{"V/I/one": "first"})

	cmd := program(t, "{secrets: {ONE: x, TWO: y}}", `echo "$ONE, $TWO, $(cat), pid $$"; exit 3`)
	cmd.Stdin = strings.NewReader("input")

	out, err := cmd.Output()
	if cmd.ProcessState.ExitCode() != 3 {
		t.Errorf("exit code %d: %v", cmd.ProcessState.ExitCode(), err)
	}

	// The program has credrun's process ID, so credrun has gone. 1Password never saw that
	// process, so its approval does not extend to the program.
	pid := cmd.ProcessState.Pid()
	if want := fmt.Sprintf("first, second, input, pid %d\n", pid); string(out) != want {
		t.Errorf("got %q, want %q", out, want)
	}

	if state := vault.State(); len(state.Helpers) != 1 || slices.Contains(state.Helpers, pid) {
		t.Errorf("helpers %v, program %d", state.Helpers, pid)
	}
}

func TestProgramWithFile(t *testing.T) {
	sdktest.Install(t, map[string]string{"V/I/one": "hunter2"})

	temp := t.TempDir()
	t.Setenv("TMPDIR", temp)

	// The parent is the credrun that waits. Its arguments and
	// environment must not have the secret.
	cmd := program(t, "{files: {CONF: {template: file.tmpl}}}", `cat "$CONF"; ps -E -o command= -p $PPID | grep -c 'hunter[2]'; exit 4`)

	out, err := cmd.Output()
	if cmd.ProcessState.ExitCode() != 4 || string(out) != "file hunter20\n" {
		t.Errorf("got %q, %v", out, err)
	}

	if left, _ := os.ReadDir(temp); len(left) != 0 {
		t.Errorf("files are left: %v", left)
	}
}

// TestHangingSDK stops credrun while the SDK hangs. Nothing may be left running.
func TestHangingSDK(t *testing.T) {
	for name, test := range map[string]struct {
		needs  string
		signal syscall.Signal
		code   int
	}{
		"Ctrl-C":           {"{secrets: {ONE: x}}", syscall.SIGINT, 130},
		"killed":           {"{secrets: {ONE: x}}", syscall.SIGKILL, -1},
		"ended with files": {"{files: {CONF: {template: file.tmpl}}}", syscall.SIGTERM, 143},
	} {
		t.Run(name, func(t *testing.T) {
			vault := sdktest.Install(t, map[string]string{"V/I/one": "first"})
			vault.Change(func(s *sdktest.State) { s.Hang = true })

			cmd := program(t, test.needs, "echo started")

			var out strings.Builder
			cmd.Stdout = &out

			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}

			waitFor(t, "the helper to start", func() bool { return len(vault.State().Helpers) == 1 })

			if err := cmd.Process.Signal(test.signal); err != nil {
				t.Fatal(err)
			}

			if err := cmd.Wait(); cmd.ProcessState.ExitCode() != test.code {
				t.Errorf("got %v, want exit code %d", err, test.code)
			}

			helper := vault.State().Helpers[0]
			waitFor(t, "the helper to end", func() bool { return syscall.Kill(helper, 0) != nil })

			if out.String() != "" {
				t.Errorf("got %q", out.String())
			}
		})
	}
}

func waitFor(t *testing.T, what string, done func() bool) {
	t.Helper()

	for range 500 {
		if done() {
			return
		}

		time.Sleep(10 * time.Millisecond)
	}

	t.Fatalf("waited too long for %s", what)
}

func TestStamp(t *testing.T) {
	info := &debug.BuildInfo{
		Main:     debug.Module{Version: "v1.0.0"},
		Settings: []debug.BuildSetting{{Key: "vcs", Value: "git"}, {Key: "vcs.revision", Value: "abc"}},
	}

	if v, c := stamp(info); v != "v1.0.0" || c != "abc" {
		t.Errorf("recorded by Go: got %q, %q", v, c)
	}

	if v, c := stamp(nil); v != "unknown" || c != "unknown" {
		t.Errorf("nothing recorded: got %q, %q", v, c)
	}
}

// built returns a copy of credrun that GoReleaser made, as "make build" does.
func built(t *testing.T) string {
	t.Helper()

	dir := t.TempDir()
	config, dist, output := filepath.Join(dir, "config.yaml"), filepath.Join(dir, "dist"), filepath.Join(dir, "credrun")

	text, err := os.ReadFile("../../.goreleaser.yaml")
	if err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(config, append(text, "\ndist: "+dist+"\n"...), 0o600); err != nil {
		t.Fatal(err)
	}

	build := exec.Command("make", "-C", "../..", "build", "CONFIG="+config, "DIST="+dist, "OUTPUT="+output)
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}

	return output
}

// TestLinkerStamp checks that the variable names in .goreleaser.yaml are right.
func TestLinkerStamp(t *testing.T) {
	head, err := exec.Command("git", "rev-parse", "HEAD").Output()
	if err != nil {
		t.Fatal(err)
	}

	out, err := exec.Command(built(t), "version").Output()
	text := string(out)

	if err != nil || !strings.HasPrefix(text, "credrun v") || !strings.Contains(text, "-snapshot-") ||
		!strings.Contains(text, "\ncommit  "+string(head)+"sha256  ") {
		t.Errorf("got %q, %v", text, err)
	}
}

// TestHelper builds credrun and checks that it can act as the 1Password helper. The
// request is not valid, so the helper does not contact 1Password.
func TestHelper(t *testing.T) {
	binary := filepath.Join(t.TempDir(), "credrun")
	if out, err := exec.Command("go", "build", "-o", binary, ".").CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}

	cmd := exec.Command(binary, onepassword.HelperCommand)
	cmd.Stdin = strings.NewReader("hunter2")

	out, err := cmd.Output()
	if err != nil || !strings.Contains(string(out), "request is not valid") || strings.Contains(string(out), "hunter2") {
		t.Errorf("got %q, %v", out, err)
	}
}
