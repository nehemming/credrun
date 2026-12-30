package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestInjectedLibrary tries to load other code into credrun. macOS has to refuse, because
// the code could then use 1Password's approval of credrun.
func TestInjectedLibrary(t *testing.T) {
	dir := t.TempDir()
	source, library := filepath.Join(dir, "evil.c"), filepath.Join(dir, "evil.dylib")

	const evil = `#include <stdio.h>
__attribute__((constructor)) static void start(void) { fprintf(stderr, "INJECTED"); }`
	if err := os.WriteFile(source, []byte(evil), 0o600); err != nil {
		t.Fatal(err)
	}

	plain, hardened := filepath.Join(dir, "plain"), built(t)

	for _, args := range [][]string{
		{"cc", "-dynamiclib", "-o", library, source},
		{"go", "build", "-o", plain, "."},
	} {
		if out, err := exec.Command(args[0], args[1:]...).CombinedOutput(); err != nil {
			t.Fatalf("%q: %v\n%s", args, err, out)
		}
	}

	// Without this flag, macOS would let the library in.
	if out, err := exec.Command("codesign", "--display", "--verbose", hardened).CombinedOutput(); err != nil || !strings.Contains(string(out), "runtime)") {
		t.Errorf("the hardened runtime is off: %v\n%s", err, out)
	}

	// GitHub's computers have this protection turned off, and then macOS lets every library in.
	if out, _ := exec.Command("csrutil", "status").Output(); strings.Contains(string(out), "disabled") {
		t.Skip("this Mac has System Integrity Protection turned off")
	}

	// The plain build shows that the attack is real.
	for binary, want := range map[string]bool{plain: true, hardened: false} {
		cmd := exec.Command(binary, "--help")
		cmd.Env = append(os.Environ(), "DYLD_INSERT_LIBRARIES="+library)

		out, err := cmd.CombinedOutput()
		if err != nil || strings.Contains(string(out), "INJECTED") != want {
			t.Errorf("%s: injected should be %t: %v\n%s", filepath.Base(binary), want, err, out)
		}
	}
}
