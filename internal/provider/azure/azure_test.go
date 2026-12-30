package azure_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/nehemming/credrun/internal/provider"
	"github.com/nehemming/credrun/internal/provider/azure"
	"github.com/nehemming/credrun/internal/provider/providertest"
	"github.com/nehemming/credrun/internal/provider/web"
)

const (
	login  = "login.microsoftonline.com"
	vaults = "vault.azure.net"
)

func open(t *testing.T, vault, tenant, client string, browser func(string) error) *web.Provider {
	t.Helper()

	source, err := azure.New(vault, tenant, client, browser)
	if err != nil {
		t.Fatal(err)
	}

	return source
}

func TestResolve(t *testing.T) {
	fake := providertest.ServeAzure(t, login, vaults)
	source := open(t, providertest.AzureVault, "", "", fake.Browser)

	refs := []string{"plain", "plain/0123abcd", "json#password"}
	want := []string{providertest.Password, providertest.Older, providertest.Password}
	wrong := map[string]string{
		"gone": "SecretNotFound: A secret", "denied": "does not have secrets get permission.", "none": "no value", "a_b": "NAME/VERSION",
	}

	for ref := range wrong {
		refs = append(refs, ref)
	}

	results, err := source.Resolve(t.Context(), refs)
	if err != nil {
		t.Fatal(err)
	}

	for i, result := range results {
		if i < len(want) {
			if result.Value != want[i] || result.Err != nil {
				t.Errorf("%s: got %q, %v", refs[i], result.Value, result.Err)
			}
		} else if text := result.Err.Error(); !strings.Contains(text, wrong[refs[i]]) || strings.Contains(text, "Caller") {
			t.Errorf("%s: got %s, want %q", refs[i], text, wrong[refs[i]])
		}
	}

	if page := fake.Page(); !strings.Contains(page, "You are signed in") {
		t.Errorf("the browser shows %q", page)
	}
}

// TestClouds signs in to each of Microsoft's clouds, and with an organization's own settings.
func TestClouds(t *testing.T) {
	const client = "00000000-1111-2222-3333-444444444444"

	for vaults, login := range map[string]string{
		"vault.azure.net": login, "vault.azure.cn": "login.chinacloudapi.cn", "vault.usgovcloudapi.net": "login.microsoftonline.us",
	} {
		fake := providertest.ServeAzure(t, login, vaults)
		fake.Tenant, fake.Client = "example.com", client

		source := open(t, "https://"+providertest.AzureVault+"."+vaults+"/", "example.com", client, fake.Browser)

		if results, err := source.Resolve(t.Context(), []string{"plain"}); err != nil || results[0].Value != providertest.Password {
			t.Errorf("%s: got %v, %v", vaults, results, err)
		}
	}
}

func TestSignInErrors(t *testing.T) {
	fake := providertest.ServeAzure(t, login, vaults)

	check := func(browser func(string) error, want string) {
		t.Helper()

		_, err := open(t, providertest.AzureVault, "", "", browser).Check(t.Context(), []string{"plain"})
		if err == nil || !strings.Contains(err.Error(), want) || strings.Contains(err.Error(), "hunter2") || strings.Contains(err.Error(), "Trace") {
			t.Errorf("got %v, want %q", err, want)
		}
	}

	check(func(string) error { return io.ErrNoProgress }, "open the browser")

	fake.Refuse = "access_denied"
	check(fake.Browser, "access_denied: AADSTS1: why")

	if page := fake.Page(); !strings.Contains(page, "You are not signed in") {
		t.Errorf("the browser shows %q", page)
	}

	fake.Refuse = ""

	fake.Code = "other"
	check(fake.Browser, "invalid_grant: AADSTS70000")

	fake = providertest.ServeAzure(t, login, vaults)
	providertest.Serve(t, map[string]http.Handler{login: providertest.Broken(http.StatusBadGateway, "hunter2")})
	check(fake.Browser, "status 502")
}

func TestBrokenVault(t *testing.T) {
	for text, want := range map[string]string{"hunter2": "no value", `{"value": 1}`: "no value"} {
		fake := providertest.ServeAzure(t, login, vaults)
		providertest.Serve(t, map[string]http.Handler{providertest.AzureVault + "." + vaults: providertest.Broken(http.StatusOK, text)})

		problems, err := open(t, providertest.AzureVault, "", "", fake.Browser).Check(t.Context(), []string{"plain"})
		if err != nil || problems[0] == nil || !strings.Contains(problems[0].Error(), want) || strings.Contains(problems[0].Error(), "hunter2") {
			t.Errorf("%s: got %v, %v", text, problems, err)
		}
	}

	fake := providertest.ServeAzure(t, login, vaults)
	providertest.Serve(t, map[string]http.Handler{providertest.AzureVault + "." + vaults: providertest.Broken(http.StatusBadGateway, "hunter2")})

	problems, err := open(t, providertest.AzureVault, "", "", fake.Browser).Check(t.Context(), []string{"plain"})
	if err != nil || problems[0] == nil || !strings.HasSuffix(problems[0].Error(), "502 Bad Gateway") {
		t.Errorf("got %v, %v", problems, err)
	}
}

// TestCancel stops while the user has the page to sign in on open.
func TestCancel(t *testing.T) {
	providertest.ServeAzure(t, login, vaults)

	ctx, cancel := context.WithCancelCause(t.Context())
	source := open(t, providertest.AzureVault, "", "", func(string) error {
		cancel(io.ErrNoProgress)

		return nil
	})

	started := time.Now()
	if _, err := source.Check(ctx, []string{"plain"}); !errors.Is(err, io.ErrNoProgress) || time.Since(started) > time.Minute {
		t.Errorf("got %v", err)
	}
}

func TestSettings(t *testing.T) {
	const client = "00000000-1111-2222-3333-444444444444"

	for _, test := range []struct {
		vault, tenant, client string
		valid                 bool
	}{
		{"my-vault", "", "", true},
		{"https://my-vault.vault.azure.cn", "example.com", client, true},
		{"http://my-vault.vault.azure.net", "", "", false},
		{"https://my-vault.vault.azure.net.example.com", "", "", false},
		{"https://example.com/.vault.azure.net", "", "", false},
		{"https://me@evil.vault.azure.net", "", "", false},
		{"my vault", "", "", false},
		{"my-vault", "../x", "", false},
		{"my-vault", "", "x", false},
	} {
		_, err := azure.Driver().New(provider.Settings{Values: map[string]string{
			"vault": test.vault, "tenant": test.tenant, "client_id": test.client,
		}})
		if (err == nil) != test.valid || err != nil && !errors.Is(err, provider.ErrSettings) {
			t.Errorf("%v: got %v", test, err)
		}
	}
}
