package keeper_test

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nehemming/credrun/internal/provider"
	"github.com/nehemming/credrun/internal/provider/keeper"
	"github.com/nehemming/credrun/internal/provider/providertest"
)

const record = providertest.KeeperRecord

func start(t *testing.T) (*providertest.Keeper, *keeper.Provider, string) {
	t.Helper()
	t.Setenv("KSM_TOKEN", "")
	t.Setenv("KSM_HOSTNAME", "")

	fake := providertest.ServeKeeper(t)
	state := filepath.Join(t.TempDir(), "login.json")

	return fake, keeper.New(state, &fake.Context), state
}

func TestLoginAndResolve(t *testing.T) {
	// This would turn off the check of who answers.
	t.Setenv("KSM_SKIP_VERIFY", "true")

	f, source, state := start(t)

	if _, err := source.Check(t.Context(), []string{record + "/field/password"}); err == nil || !strings.Contains(err.Error(), "provider login") {
		t.Fatalf("got %v", err)
	}

	if err := source.Login(t.Context(), f.Token("US")); err != nil {
		t.Fatal(err)
	}

	saved, err := os.ReadFile(state)
	if err != nil || strings.Contains(string(saved), f.Secret()) {
		t.Errorf("kept the one-time token, or nothing: %v", err)
	}

	refs := []string{
		record + "/field/password", record + "/custom_field/region", "Database/field/url[1]",
		record + "/field/url", record + "/field/login", record + "/field/none", "Other/field/password", record, record + "/title", "",
	}
	values := []string{providertest.Password, "eu", "two"}

	results, err := source.Resolve(t.Context(), refs)
	if err != nil {
		t.Fatal(err)
	}

	for i, result := range results {
		if i < len(values) && (result.Value != values[i] || result.Err != nil) || i >= len(values) && result.Err == nil {
			t.Errorf("%s: got %q, %v", refs[i], result.Value, result.Err)
		}
	}

	if err := results[3].Err; !strings.Contains(err.Error(), "[0]") {
		t.Errorf("got %v", err)
	}

	f.Fail = io.ErrUnexpectedEOF

	if problems, err := source.Check(t.Context(), refs[:1]); err != nil || problems[0] == nil {
		t.Errorf("got %v, %v", problems, err)
	}
}

func TestLoginErrors(t *testing.T) {
	f, source, state := start(t)

	for _, token := range []string{"", "hunter2", "US:", ":hunter2", "US:hunter2:x"} {
		if err := source.Login(t.Context(), token); !errors.Is(err, provider.ErrSettings) || strings.Contains(err.Error(), "hunter2") {
			t.Errorf("%q: got %v", token, err)
		}
	}

	f.Refuse = true

	if err := source.Login(t.Context(), f.Token("US")); err == nil || !strings.Contains(err.Error(), "Unable to validate") {
		t.Errorf("got %v", err)
	}

	f.Refuse = false

	if err := os.Mkdir(state, 0o700); err != nil {
		t.Fatal(err)
	}

	if err := source.Login(t.Context(), f.Token("US")); err == nil || !strings.Contains(err.Error(), "keep the login") {
		t.Errorf("got %v", err)
	}

	if _, err := source.Check(t.Context(), []string{"a/field/b"}); err == nil || !strings.Contains(err.Error(), "read login") {
		t.Errorf("got %v", err)
	}
}

// TestEnvironment has the variables of someone else's Keeper, as a shared build server can.
func TestEnvironment(t *testing.T) {
	f, source, _ := start(t)
	refs := []string{record + "/field/password"}

	for _, name := range []string{"KSM_TOKEN", "KSM_HOSTNAME"} {
		t.Setenv(name, "other")

		if err := source.Login(t.Context(), f.Token("US")); err == nil || !strings.Contains(err.Error(), name+" is set") {
			t.Errorf("%s: got %v", name, err)
		}

		t.Setenv(name, "")
	}

	if err := source.Login(t.Context(), f.Token("US")); err != nil {
		t.Fatal(err)
	}

	// The token is only for logging in, and the SDK ignores these once there is a login.
	t.Setenv("KSM_TOKEN", "other")
	t.Setenv("KSM_CONFIG", "other")

	if results, err := source.Resolve(t.Context(), refs); err != nil || results[0].Value != providertest.Password {
		t.Errorf("got %v", err)
	}

	t.Setenv("KSM_HOSTNAME", "example.com")

	if _, err := source.Resolve(t.Context(), refs); err == nil || !strings.Contains(err.Error(), "KSM_HOSTNAME is set") {
		t.Errorf("got %v", err)
	}
}

func TestDamagedLogin(t *testing.T) {
	_, source, state := start(t)

	for _, saved := range []string{"hunter2", "{}"} {
		if err := os.WriteFile(state, []byte(saved), 0o600); err != nil {
			t.Fatal(err)
		}

		if _, err := source.Check(t.Context(), []string{"a/field/b"}); err == nil || !strings.Contains(err.Error(), "not valid") {
			t.Errorf("%s: got %v", saved, err)
		}
	}
}

func TestDriver(t *testing.T) {
	source, err := keeper.Driver().New(provider.Settings{State: filepath.Join(t.TempDir(), "none")})
	if err != nil {
		t.Fatal(err)
	}

	if err = source.CheckReference("a/field/b"); err != nil {
		t.Error(err)
	}

	for _, wrong := range []string{"", "a", "a/field", "a/title/b", "/field/b", "a/field/"} {
		if err = source.CheckReference(wrong); !errors.Is(err, provider.ErrReference) {
			t.Errorf("%q: got %v", wrong, err)
		}
	}
}

// TestRegion uses an account in Europe, and a token that does not belong to it.
func TestRegion(t *testing.T) {
	fake, source, _ := start(t)
	fake.Host = "keepersecurity.eu"

	if err := source.Login(t.Context(), "EU:"+strings.Repeat("B", 43)); err == nil || !strings.Contains(err.Error(), "Unable to validate") {
		t.Errorf("got %v", err)
	}

	// Each login starts again, as each run of credrun does.
	fake, source, _ = start(t)
	fake.Host = "keepersecurity.eu"

	if err := source.Login(t.Context(), fake.Token("EU")); err != nil {
		t.Error(err)
	}
}
