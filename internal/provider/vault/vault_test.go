package vault_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nehemming/credrun/internal/provider"
	"github.com/nehemming/credrun/internal/provider/providertest"
	"github.com/nehemming/credrun/internal/provider/vault"
)

func open(t *testing.T, address, namespace string) *vault.Provider {
	t.Helper()

	source, err := vault.New(address, namespace)
	if err != nil {
		t.Fatal(err)
	}

	return source
}

func TestResolve(t *testing.T) {
	providertest.ServeVault(t)

	refs := []string{"team/kv/app/db#password", "team/kv/app/db#port", "old/app#token"}
	want := []string{providertest.Password, "5432", providertest.Older}
	wrong := map[string]string{
		"old/app#nope": "no such field", "team/kv/none#x": "no such secret", "ssh/key#x": "only the KV", "odd/x#x": "no such secret",
		"no/access#x": "does not allow", "team/kv/../x#x": "is not a mount", "app#x": "is not a mount", "old/app": "name of a field",
	}

	for ref := range wrong {
		refs = append(refs, ref)
	}

	results, err := open(t, providertest.VaultAddress+"/", "").Resolve(t.Context(), refs)
	if err != nil {
		t.Fatal(err)
	}

	for i, result := range results {
		if i < len(want) {
			if result.Err != nil || result.Value != want[i] {
				t.Errorf("%s: got %q, %v", refs[i], result.Value, result.Err)
			}
		} else if result.Err == nil || !strings.Contains(result.Err.Error(), wrong[refs[i]]) {
			t.Errorf("%s: got %v, want %q", refs[i], result.Err, wrong[refs[i]])
		}
	}
}

func TestLogin(t *testing.T) {
	s := providertest.ServeVault(t)
	s.Namespace = "team-a"

	check := func(namespace string) error {
		problems, err := open(t, providertest.VaultAddress, namespace).Check(t.Context(), []string{"old/app#token"})

		return errors.Join(append(problems, err)...)
	}

	if err := check("team-a"); err != nil {
		t.Error(err)
	}

	if err := check(""); err == nil {
		t.Error("the namespace was not used")
	}

	t.Setenv("VAULT_TOKEN", "expired")

	if err := check("team-a"); err == nil || !strings.Contains(err.Error(), "has expired") {
		t.Errorf("got %v", err)
	}

	t.Setenv("VAULT_TOKEN", "")

	file := filepath.Join(os.Getenv("HOME"), ".vault-token")
	if err := errors.Join(os.Remove(file), os.Mkdir(file, 0o700)); err != nil {
		t.Fatal(err)
	}

	if err := check("team-a"); err == nil || !strings.Contains(err.Error(), "read login") {
		t.Errorf("got %v", err)
	}

	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}

	if err := check("team-a"); err == nil || !strings.Contains(err.Error(), "not logged in") {
		t.Errorf("got %v", err)
	}
}

func TestBrokenAnswers(t *testing.T) {
	s := providertest.ServeVault(t)

	for _, broken := range []string{"hunter2", `{"data": "hunter2"}`} {
		s.Broken = broken

		results, err := open(t, providertest.VaultAddress, "").Resolve(t.Context(), []string{"team/kv/app/db#password"})
		if err != nil {
			t.Fatal(err)
		}

		if got := results[0].Err; got == nil || strings.Contains(got.Error(), "hunter2") {
			t.Errorf("%s: got %v", broken, got)
		}
	}
}

func TestCreate(t *testing.T) {
	s := providertest.ServeVault(t)
	source := open(t, providertest.VaultAddress, "")
	fields := []provider.Field{{Name: "A", Value: "hunter2-a"}, {Name: "B", Value: "hunter2-b"}}

	for _, item := range []string{"team/kv/new/app", "old/new"} {
		refs, err := source.References(item, fields)
		if err != nil {
			t.Fatal(err)
		}

		if err = source.Create(t.Context(), item, fields); err != nil {
			t.Fatal(err)
		}

		results, err := source.Resolve(t.Context(), refs)
		if err != nil || results[0].Value != "hunter2-a" || results[1].Value != "hunter2-b" {
			t.Errorf("%s: got %v, %v", item, results, err)
		}

		if err = source.Create(t.Context(), item, fields); err == nil || !strings.Contains(err.Error(), "exists already") {
			t.Errorf("%s: got %v", item, err)
		}
	}

	if _, err := source.References("new", fields); !errors.Is(err, provider.ErrReference) {
		t.Errorf("got %v", err)
	}

	s.Late = true

	for item, want := range map[string]string{"team/kv/late": "check-and-set", "ssh/x": "only the KV"} {
		if err := source.Create(t.Context(), item, fields); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: got %v, want %q", item, err, want)
		}
	}

	s.Broken = "x"
	t.Setenv("VAULT_TOKEN", "expired")

	if err := source.Create(t.Context(), "old/x", fields); !errors.Is(err, provider.ErrFailed) {
		t.Errorf("got %v", err)
	}
}

func TestDriver(t *testing.T) {
	driver := vault.Driver()

	if _, err := driver.New(provider.Settings{Values: map[string]string{"address": "https://vault.example.com"}}); err != nil {
		t.Error(err)
	}

	if _, err := driver.New(provider.Settings{Values: map[string]string{"address": "http://vault.example.com"}}); !errors.Is(err, provider.ErrSettings) {
		t.Errorf("got %v", err)
	}
}
