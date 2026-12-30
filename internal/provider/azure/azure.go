// Package azure reads secrets from Azure Key Vault through its web API:
// https://learn.microsoft.com/en-us/rest/api/keyvault/secrets/get-secret
//
// The user signs in with their browser. credrun does not borrow a login from Azure's command
// line tool, because it would have to run it.
package azure

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"github.com/nehemming/credrun/internal/provider"
	"github.com/nehemming/credrun/internal/provider/web"
)

const (
	title      = "Azure"
	apiVersion = "2025-07-01"
	// developer is the app that Microsoft provides for developer tools to sign in with. Its own
	// libraries use the same one.
	developer = "04b07795-8ddb-461a-bbee-02f9e1bf7b46"
	// anyTenant lets the user choose any account of an organization.
	anyTenant = "organizations"
)

// cloud is one of the separate clouds that Microsoft runs. credrun sends a login only to these.
type cloud struct{ vaults, login string }

var clouds = []cloud{
	{"vault.azure.net", "https://login.microsoftonline.com"},
	{"vault.azure.cn", "https://login.chinacloudapi.cn"},
	{"vault.usgovcloudapi.net", "https://login.microsoftonline.us"},
}

var (
	errPath   = errors.New("is not NAME or NAME/VERSION")
	errVault  = errors.New("write vault as its name, or as an address such as https://NAME.vault.azure.net")
	errTenant = errors.New("write tenant as an ID or a domain name")
	errClient = errors.New("write client_id as an ID, such as 00000000-0000-0000-0000-000000000000")
	errAnswer = errors.New("the server's answer has no value")

	vaultName  = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9-]+$`)
	secretPath = regexp.MustCompile(`^[A-Za-z0-9-]+(/[A-Za-z0-9]+)?$`)
	tenantName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9.-]*$`)
	appID      = regexp.MustCompile(`^[0-9A-Fa-f]{8}(-[0-9A-Fa-f]{4}){3}-[0-9A-Fa-f]{12}$`)
)

// Driver describes Azure Key Vault.
func Driver() provider.Driver {
	return provider.Driver{
		Type: "azure", Title: "Azure Key Vault",
		Address: "NAME or NAME/VERSION, with #FIELD for a field of a JSON secret",
		Settings: []provider.Setting{
			{Name: "vault", Needed: true, Describe: "the vault's name, or its whole address"},
			{Name: "tenant", Describe: "the ID of the Microsoft Entra tenant to sign in to"},
			{Name: "client_id", Describe: "the ID of your organization's own app registration, to sign in with"},
		},
		Recipe: provider.Recipe{
			Store:    "in the Azure portal, open the key vault, and choose Objects > Secrets > Generate/Import",
			Settings: []string{"vault=my-vault"},
			Ref:      "database-password", Means: "the secret database-password in the vault",
			Suggest: provider.PlainName,
		},
		New: func(settings provider.Settings) (provider.Provider, error) {
			return New(settings.Values["vault"], settings.Values["tenant"], settings.Values["client_id"], openBrowser)
		},
	}
}

// New returns a provider for one vault. The tenant and client ID can be empty. The browser is
// what opens the address of the page to sign in on.
func New(vault, tenant, clientID string, browser func(address string) error) (*web.Provider, error) {
	address, home, err := findVault(vault)

	switch {
	case err != nil:
	case tenant != "" && !tenantName.MatchString(tenant):
		err = errTenant
	case clientID != "" && !appID.MatchString(clientID):
		err = errClient
	}

	if err != nil {
		return nil, fmt.Errorf("%s: %w: %w", title, provider.ErrSettings, err)
	}

	login := signIn{cloud: home, tenant: tenant, clientID: clientID, browser: browser}

	return &web.Provider{
		Title: title, Fields: web.CanHaveField,
		CheckPath: func(path string) error {
			if !secretPath.MatchString(path) {
				return errPath
			}

			return nil
		},
		Open: func(ctx context.Context) (web.Read, error) {
			token, err := login.run(ctx)
			if err != nil {
				return nil, fmt.Errorf("sign in: %w", err)
			}

			return func(ctx context.Context, path string) (string, error) { return read(ctx, address, token, path) }, nil
		},
	}, nil
}

// findVault returns the address of a vault, and the cloud that it is in.
func findVault(vault string) (string, cloud, error) {
	if vaultName.MatchString(vault) {
		vault = "https://" + vault + "." + clouds[0].vaults
	}

	name, isHTTPS := strings.CutPrefix(strings.TrimSuffix(vault, "/"), "https://")

	for _, next := range clouds {
		if short, found := strings.CutSuffix(name, "."+next.vaults); found && isHTTPS && vaultName.MatchString(short) {
			return "https://" + name, next, nil
		}
	}

	return "", cloud{}, errVault
}

func read(ctx context.Context, address, token, path string) (string, error) {
	target := address + "/secrets/" + path + "?" + url.Values{"api-version": {apiVersion}}.Encode()

	data, err := web.Call(ctx, http.MethodGet, target, http.Header{"Authorization": {"Bearer " + token}}, nil)
	if err != nil {
		return "", explain(err)
	}

	var secret struct{ Value *string }
	if json.Unmarshal(data, &secret) != nil || secret.Value == nil { // its error could quote the secret
		return "", errAnswer
	}

	return *secret.Value, nil
}

// explain adds Azure's own words to an error.
func explain(err error) error {
	var status *web.Status
	if !errors.As(err, &status) {
		return err
	}

	var answer struct {
		Error struct{ Code, Message string }
	}
	if json.Unmarshal(status.Body, &answer) != nil || answer.Error.Code == "" {
		return err
	}

	first, _, _ := strings.Cut(answer.Error.Message, "\n")

	return fmt.Errorf("%w: %s: %s", err, answer.Error.Code, strings.TrimSpace(first))
}
