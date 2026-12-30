package providertest

import (
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"golang.org/x/oauth2"
)

// AzureVault is the name of the vault that the Azure stand-in has.
const AzureVault = "my-vault"

// Azure stands in for Microsoft Entra ID and Key Vault:
//
//   - https://learn.microsoft.com/en-us/entra/identity-platform/v2-oauth2-auth-code-flow
//   - https://learn.microsoft.com/en-us/rest/api/keyvault/secrets/get-secret
type Azure struct {
	t *testing.T
	// Tenant and Client are what the user has to sign in with.
	Tenant, Client string
	// Refuse is an error for the browser to bring back.
	Refuse string
	// Code is the code that the server knows, which is the one that the browser brings back.
	Code string

	login, vaults string
	redirect      string
	challenge     string
	pages         chan string
}

// ServeAzure starts the stand-in for one of Microsoft's clouds, by the domains of its page to
// sign in on and of its vaults.
func ServeAzure(t *testing.T, login, vaults string) *Azure {
	t.Helper()

	a := &Azure{t: t, Tenant: "organizations", Client: "04b07795-8ddb-461a-bbee-02f9e1bf7b46", Code: "hunter2-code", login: login, vaults: vaults, pages: make(chan string, 1)}

	Serve(t, map[string]http.Handler{
		login:                     http.HandlerFunc(a.token),
		AzureVault + "." + vaults: http.HandlerFunc(a.secret),
	})

	return a
}

// Browser stands in for the user's browser, with a user who signs in.
func (a *Azure) Browser(address string) error {
	start, err := url.Parse(address)
	if err != nil {
		return err
	}

	query := start.Query()

	if start.Scheme != "https" || start.Host != a.login || start.Path != "/"+a.Tenant+"/oauth2/v2.0/authorize" {
		a.t.Errorf("the browser opened %s", address)
	}

	for name, want := range map[string]string{
		"client_id": a.Client, "response_type": "code", "scope": "https://" + a.vaults + "/.default",
		"code_challenge_method": "S256", "prompt": "select_account",
	} {
		if query.Get(name) != want {
			a.t.Errorf("%s is %q", name, query.Get(name))
		}
	}

	a.redirect, a.challenge = query.Get("redirect_uri"), query.Get("code_challenge")

	// Microsoft sends the browser only to this address for programs like credrun.
	if !strings.HasPrefix(a.redirect, "http://localhost:") {
		a.t.Errorf("the browser would go to %s", a.redirect)
	}

	// Another program on the computer can call too, but does not know the state.
	if status, _ := a.visit(url.Values{"code": {"evil"}, "state": {"guess"}}); status != http.StatusNotFound {
		a.t.Errorf("a wrong state got status %d", status)
	}

	back := url.Values{"code": {"hunter2-code"}, "state": {query.Get("state")}}
	if a.Refuse != "" {
		back = url.Values{"error": {a.Refuse}, "error_description": {"AADSTS1: why\r\nTrace ID: 1"}, "state": back["state"]}
	}

	_, page := a.visit(back)
	a.pages <- page

	return nil
}

// Page waits for the browser to come back, and returns what it shows then. credrun can be done
// before that.
func (a *Azure) Page() string { return <-a.pages }

func (a *Azure) visit(query url.Values) (int, string) {
	// This is a real connection, to the server that waits for the browser.
	client := http.Client{Transport: &http.Transport{DisableKeepAlives: true}}

	response, err := client.Get(a.redirect + "/?" + query.Encode())
	if err != nil {
		a.t.Error(err)

		return 0, ""
	}

	defer func() { _ = response.Body.Close() }()

	text, err := io.ReadAll(response.Body)
	if err != nil {
		a.t.Error(err)
	}

	return response.StatusCode, string(text)
}

func (a *Azure) token(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost || r.URL.Path != "/"+a.Tenant+"/oauth2/v2.0/token" {
		http.NotFound(w, r)

		return
	}

	if r.FormValue("grant_type") != "authorization_code" || r.FormValue("client_id") != a.Client ||
		r.FormValue("code") != a.Code || r.FormValue("redirect_uri") != a.redirect ||
		oauth2.S256ChallengeFromVerifier(r.FormValue("code_verifier")) != a.challenge {
		reply(w, http.StatusBadRequest, map[string]any{
			"error": "invalid_grant", "error_description": "AADSTS70000: The provided value is not valid.\r\nTrace ID: 1",
		})

		return
	}

	reply(w, http.StatusOK, map[string]any{
		"token_type": "Bearer", "scope": "https://" + a.vaults + "/user_impersonation", "expires_in": 3600, "access_token": "hunter2-token",
	})
}

func (a *Azure) secret(w http.ResponseWriter, r *http.Request) {
	refuse := func(status int, code, message string) {
		reply(w, status, map[string]any{"error": map[string]string{"code": code, "message": message}})
	}

	if r.Header.Get("Authorization") != "Bearer hunter2-token" {
		w.Header().Set("WWW-Authenticate", `Bearer authorization="https://`+a.login+`/tenant", resource="https://`+a.vaults+`"`)
		refuse(http.StatusUnauthorized, "Unauthorized", "AKV10000: Request is missing a Bearer or PoP token.")

		return
	}

	if r.Method != http.MethodGet || r.URL.Query().Get("api-version") != "2025-07-01" {
		refuse(http.StatusBadRequest, "BadParameter", "")

		return
	}

	answer := map[string]any{"id": "https://" + r.Host + r.URL.Path, "attributes": map[string]any{"enabled": true}}

	switch strings.TrimSuffix(r.URL.Path, "/") {
	case "/secrets/plain":
		answer["value"] = Password
	case "/secrets/plain/0123abcd":
		answer["value"] = Older
	case "/secrets/json":
		answer["value"] = `{"password": "` + Password + `"}`
	case "/secrets/none":
	case "/secrets/denied":
		refuse(http.StatusForbidden, "Forbidden", "The user does not have secrets get permission.\r\nCaller: appid=1")

		return
	default:
		refuse(http.StatusNotFound, "SecretNotFound", "A secret with that name was not found in this key vault.")

		return
	}

	reply(w, http.StatusOK, answer)
}
