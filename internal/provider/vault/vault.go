// Package vault reads secrets from HashiCorp Vault, and from OpenBao, which has the same web
// API. It uses the login that "vault login" or "bao login" keeps for the user.
package vault

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/nehemming/credrun/internal/privatefile"
	"github.com/nehemming/credrun/internal/provider"
	"github.com/nehemming/credrun/internal/provider/web"
)

const title = "Vault"

var (
	errPath    = errors.New("is not a mount, a / and the path of a secret")
	errLogin   = errors.New("you are not logged in (use vault login or bao login, or set VAULT_TOKEN)")
	errAnswer  = errors.New("the server's answer is not valid")
	errEngine  = errors.New("credrun reads only the KV secrets engine")
	errMissing = errors.New("there is no such secret")
	errDenied  = errors.New("the login does not allow this, or has expired")
	errExists  = errors.New("the secret exists already, and was not changed")
)

// Driver describes Vault and OpenBao.
func Driver() provider.Driver {
	return provider.Driver{
		Type: "vault", Title: "HashiCorp Vault and OpenBao", Address: "MOUNT/PATH#FIELD",
		Settings: []provider.Setting{
			{Name: "address", Needed: true, Describe: "the server's address, such as https://vault.example.com:8200"},
			{Name: "namespace", Describe: "the namespace to use"},
		},
		Recipe: provider.Recipe{
			Store:    "vault kv put kv/myapp/database password=-",
			Settings: []string{"address=https://vault.example.com:8200"},
			Login:    "vault login",
			Ref:      "kv/myapp/database#password", Means: "the field password of myapp/database, in the mount kv",
			Suggest: func(item, field string) string { return "kv/" + item + "#" + field },
		},
		New: func(settings provider.Settings) (provider.Provider, error) {
			return New(settings.Values["address"], settings.Values["namespace"])
		},
	}
}

// Provider reads from and writes to Vault.
type Provider struct {
	web.Provider
	address   string
	namespace string
}

// New returns a provider for the server at this address.
func New(address, namespace string) (*Provider, error) {
	if err := web.CheckAddress(address); err != nil {
		return nil, fmt.Errorf("%s: %w", title, err)
	}

	p := &Provider{address: strings.TrimSuffix(address, "/"), namespace: namespace}
	p.Provider = web.Provider{Title: title, Fields: web.NeedsField, CheckPath: checkPath, Open: p.open}

	return p, nil
}

func checkPath(path string) error {
	parts := strings.Split(path, "/")
	if len(parts) < 2 || slices.ContainsFunc(parts, func(p string) bool { return p == "" || p == "." || p == ".." }) {
		return errPath
	}

	return nil
}

func (p *Provider) open(context.Context) (web.Read, error) {
	session, err := p.connect()
	if err != nil {
		return nil, err
	}

	return session.read, nil
}

// session is a login to a server.
type session struct {
	address string
	headers http.Header
}

func (p *Provider) connect() (*session, error) {
	token := cmp.Or(os.Getenv("VAULT_TOKEN"), os.Getenv("BAO_TOKEN"))

	if token == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, fmt.Errorf("find home directory: %w", err)
		}

		data, err := privatefile.Read(filepath.Join(home, ".vault-token"))
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, fmt.Errorf("read login: %w", err)
		}

		token = strings.TrimSpace(string(data))
	}

	if token == "" {
		return nil, errLogin
	}

	headers := http.Header{"X-Vault-Token": {token}, "X-Vault-Request": {"true"}}
	if p.namespace != "" {
		headers.Set("X-Vault-Namespace", p.namespace)
	}

	return &session{address: p.address, headers: headers}, nil
}

func (s *session) call(ctx context.Context, method, path string, body, into any) error {
	parts := strings.Split(path, "/")
	for i, part := range parts {
		parts[i] = url.PathEscape(part)
	}

	var sent []byte
	if body != nil {
		sent, _ = json.Marshal(body) // cannot fail, because the body has only text and numbers
	}

	data, err := web.Call(ctx, method, s.address+"/v1/"+strings.Join(parts, "/"), s.headers.Clone(), sent)

	var status *web.Status

	switch {
	case errors.As(err, &status):
		return explain(status)
	case err != nil:
		return err
	case into != nil && json.Unmarshal(data, into) != nil: // its error could quote a secret
		return errAnswer
	}

	return nil
}

func explain(status *web.Status) error {
	switch status.Code {
	case http.StatusNotFound:
		return errMissing
	case http.StatusForbidden:
		return errDenied
	}

	var answer struct{ Errors []string }
	if json.Unmarshal(status.Body, &answer) == nil && len(answer.Errors) > 0 {
		return fmt.Errorf("%w: %s", status, strings.Join(answer.Errors, ", "))
	}

	return status
}

// place is where a secret is, once the server has said what kind of engine has it.
type place struct {
	path      string
	versioned bool // version 2 of the engine keeps older values too
}

// find asks where a mount ends and the path in it starts, because both can have a "/".
func (s *session) find(ctx context.Context, path string) (place, error) {
	var mount struct {
		Data struct {
			Path    string
			Type    string
			Options map[string]string
		}
	}

	if err := s.call(ctx, http.MethodGet, "sys/internal/ui/mounts/"+path, nil, &mount); err != nil {
		return place{}, err
	}

	rest, found := strings.CutPrefix(path, mount.Data.Path)

	switch {
	case mount.Data.Type != "kv" && mount.Data.Type != "generic":
		return place{}, errEngine
	case !found || rest == "" || mount.Data.Path == "":
		return place{}, errMissing
	case mount.Data.Options["version"] == "2":
		return place{path: mount.Data.Path + "data/" + rest, versioned: true}, nil
	default:
		return place{path: path}, nil
	}
}

func (s *session) read(ctx context.Context, path string) (string, error) {
	where, err := s.find(ctx, path)
	if err != nil {
		return "", err
	}

	var answer struct{ Data json.RawMessage }
	if err = s.call(ctx, http.MethodGet, where.path, nil, &answer); err != nil {
		return "", err
	}

	if where.versioned {
		if json.Unmarshal(answer.Data, &answer) != nil {
			return "", errAnswer
		}
	}

	return string(answer.Data), nil
}

// References implements [provider.Creator]. An item is written as mount/path.
func (p *Provider) References(item string, fields []provider.Field) ([]string, error) {
	refs := make([]string, len(fields))

	for i, field := range fields {
		refs[i] = item + "#" + field.Name
		if err := p.CheckReference(refs[i]); err != nil {
			return nil, err
		}
	}

	return refs, nil
}

// Create implements [provider.Creator]. It never replaces a secret.
func (p *Provider) Create(ctx context.Context, item string, fields []provider.Field) error {
	ctx, cancel := context.WithTimeout(ctx, web.Timeout)
	defer cancel()

	if err := p.create(ctx, item, fields); err != nil {
		return fmt.Errorf("%s: %w: %s: %w", title, provider.ErrFailed, item, err)
	}

	return nil
}

func (p *Provider) create(ctx context.Context, item string, fields []provider.Field) error {
	session, err := p.connect()
	if err != nil {
		return err
	}

	where, err := session.find(ctx, item)
	if err != nil {
		return err
	}

	switch err := session.call(ctx, http.MethodGet, where.path, nil, nil); {
	case err == nil:
		return errExists
	case !errors.Is(err, errMissing):
		return err
	}

	values := map[string]string{}
	for _, field := range fields {
		values[field.Name] = field.Value
	}

	if !where.versioned {
		return session.call(ctx, http.MethodPost, where.path, values, nil)
	}

	// With this option, the server refuses if someone has made the secret in the meantime.
	body := map[string]any{"data": values, "options": map[string]int{"cas": 0}}

	return session.call(ctx, http.MethodPost, where.path, body, nil)
}
