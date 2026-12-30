package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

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

// TestProgram starts a real program, through everything except the SDK itself.
func TestProgram(t *testing.T) {
	vault := providertest.ListenVault(t, map[string]string{"team/kv/app#one": "first"})

	dir, temp := t.TempDir(), t.TempDir()
	t.Setenv("TMP", temp)

	text := `
providers: {a: {type: vault, address: '` + vault.Address + `'}}
secrets: {x: {provider: a, ref: 'team/kv/app#one'}}
programs: {cmd: {secrets: {ONE: x}, files: {CONF: {template: file.tmpl}}}}
`
	if err := errors.Join(
		os.WriteFile(filepath.Join(dir, "config.yaml"), []byte(text), 0o600),
		os.WriteFile(filepath.Join(dir, "file.tmpl"), []byte(`file {{ secret "x" }}`), 0o600),
	); err != nil {
		t.Fatal(err)
	}

	cmd := exec.Command(os.Args[0], "--config", filepath.Join(dir, "config.yaml"),
		"cmd", "/c", "echo", "%ONE%", "&", "type", "%CONF%", "&", "exit", "3")
	cmd.Env = append(os.Environ(), asProgram+"=1")

	out, err := cmd.Output()
	if cmd.ProcessState.ExitCode() != 3 || !strings.Contains(string(out), "first") || !strings.Contains(string(out), "file first") {
		t.Errorf("got %q, %v", out, err)
	}

	if left, _ := os.ReadDir(temp); len(left) != 0 {
		t.Errorf("files are left: %v", left)
	}
}
