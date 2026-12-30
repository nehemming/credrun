package google_test

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/nehemming/credrun/internal/provider"
	"github.com/nehemming/credrun/internal/provider/google"
	"github.com/nehemming/credrun/internal/provider/providertest"
)

func TestResolve(t *testing.T) {
	fake := providertest.ServeGoogle(t)

	source, err := google.New(providertest.GoogleProject)
	if err != nil {
		t.Fatal(err)
	}

	refs := []string{"plain", "plain/3", "json#password"}
	want := []string{providertest.Password, providertest.Older, providertest.Password}
	wrong := map[string]string{
		"gone": "not found or has no versions", "denied": "secretmanager.versions.access", "a/b/c": "NAME/VERSION", "a:b": "NAME/VERSION",
	}

	for ref := range wrong {
		refs = append(refs, ref)
	}

	billed := fake.User()
	billed["quota_project_id"] = "billing"

	for _, file := range []map[string]string{fake.User(), fake.ServiceAccount(), billed} {
		fake.Quota = file["quota_project_id"]
		fake.Login(file)

		results, err := source.Resolve(t.Context(), refs)
		if err != nil {
			t.Fatalf("%s: %v", file["type"], err)
		}

		for i, result := range results {
			if i < len(want) {
				if result.Value != want[i] || result.Err != nil {
					t.Errorf("%s: got %q, %v", refs[i], result.Value, result.Err)
				}
			} else if result.Err == nil || !strings.Contains(result.Err.Error(), wrong[refs[i]]) {
				t.Errorf("%s: got %v, want %q", refs[i], result.Err, wrong[refs[i]])
			}
		}
	}
}

func TestLoginErrors(t *testing.T) {
	fake := providertest.ServeGoogle(t)

	source, err := google.New(providertest.GoogleProject)
	if err != nil {
		t.Fatal(err)
	}

	expired, stolen, badKey := fake.User(), fake.ServiceAccount(), fake.ServiceAccount()
	expired["refresh_token"] = "hunter2-old"
	stolen["client_email"] = "other@example.com"
	badKey["private_key"] = "hunter2"

	for want, file := range map[string]map[string]string{
		"expired or revoked":           expired,
		"Invalid JWT Signature":        stolen,
		"private key":                  badKey,
		"not one that credrun can use": {"type": "external_account", "token_url": "https://evil.example.com"},
	} {
		fake.Login(file)

		_, err := source.Resolve(t.Context(), []string{"plain"})
		if err == nil || !strings.Contains(err.Error(), want) || strings.Contains(err.Error(), "hunter2") {
			t.Errorf("%s: got %v, want %q", file["type"], err, want)
		}
	}

	path := filepath.Join(t.TempDir(), "login.json")
	if err := os.WriteFile(path, []byte("hunter2"), 0o600); err != nil {
		t.Fatal(err)
	}

	t.Setenv("GOOGLE_APPLICATION_CREDENTIALS", path)

	if _, err := source.Resolve(t.Context(), []string{"plain"}); err == nil || strings.Contains(err.Error(), "hunter2") {
		t.Errorf("got %v", err)
	}
}

// TestBrokenAnswers makes sure that an answer that nobody expects is not shown.
func TestBrokenAnswers(t *testing.T) {
	for _, test := range []struct {
		status     int
		text, want string
	}{
		{http.StatusOK, "hunter2", "not valid"},
		{http.StatusOK, `{"payload": {"data": "hunter2!"}}`, "not valid"},
		{http.StatusBadGateway, "hunter2", "502"},
		{http.StatusTemporaryRedirect, "hunter2", "307"},
	} {
		fake := providertest.ServeGoogle(t)
		fake.Login(fake.User())
		providertest.Serve(t, map[string]http.Handler{"secretmanager.googleapis.com": providertest.Broken(test.status, test.text)})

		source, err := google.New(providertest.GoogleProject)
		if err != nil {
			t.Fatal(err)
		}

		problems, err := source.Check(t.Context(), []string{"plain"})
		if err != nil || problems[0] == nil || !strings.Contains(problems[0].Error(), test.want) || strings.Contains(problems[0].Error(), "hunter2") {
			t.Errorf("%s: got %v, %v", test.text, problems, err)
		}
	}
}

func TestUsualLoginFile(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("APPDATA", home)
	t.Setenv("GOOGLE_APPLICATION_CREDENTIALS", "")

	source, err := google.Driver().New(provider.Settings{Values: map[string]string{"project": "my-project"}})
	if err != nil {
		t.Fatal(err)
	}

	if _, err = source.Resolve(t.Context(), []string{"plain"}); err == nil || !strings.Contains(err.Error(), home) {
		t.Errorf("got %v", err)
	}

	if runtime.GOOS == "windows" {
		return
	}

	t.Setenv("HOME", "")

	if _, err = source.Resolve(t.Context(), []string{"plain"}); err == nil || !strings.Contains(err.Error(), "home directory") {
		t.Errorf("got %v", err)
	}
}

func TestProject(t *testing.T) {
	if _, err := google.New("../x"); !errors.Is(err, provider.ErrSettings) {
		t.Errorf("got %v", err)
	}
}
