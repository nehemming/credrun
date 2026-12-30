// Package keeper reads secrets from Keeper through its official SDK, Keeper Secrets Manager.
//
// Keeper gives an application a one-time token. The SDK exchanges it for a key of its own,
// which credrun keeps in a private file. That key can read only the folders that the user has
// shared with the application.
package keeper

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"strings"

	"github.com/keeper-security/secrets-manager-go/core"
	"github.com/keeper-security/secrets-manager-go/core/logger"

	"github.com/nehemming/credrun/internal/atomicfile"
	"github.com/nehemming/credrun/internal/interrupt"
	"github.com/nehemming/credrun/internal/privatefile"
	"github.com/nehemming/credrun/internal/provider"
	"github.com/nehemming/credrun/internal/provider/web"
)

const title = "Keeper"

var (
	errPath    = errors.New("is not RECORD/field/NAME or RECORD/custom_field/NAME")
	errLogin   = errors.New("credrun has no access yet (use credrun provider login)")
	errFile    = errors.New("the login that credrun keeps is not valid (use credrun provider login)")
	errToken   = errors.New("write the token as Keeper shows it, such as US:TOKEN")
	errRefused = errors.New("the login was not accepted")
	errSeveral = errors.New("the field has several values, so end the address with [0] for the first")
	errNone    = errors.New("the field is empty")
	errSet     = errors.New("is set in the environment, and Keeper's SDK would use it instead of your login, so unset it")
)

// These variables have priority in the SDK over what credrun gives it.
const (
	tokenVariable = "KSM_TOKEN"
	hostVariable  = "KSM_HOSTNAME"
)

// Driver describes Keeper.
func Driver() provider.Driver {
	return provider.Driver{
		Type: "keeper", Title: "Keeper Secrets Manager", Address: "RECORD/field/NAME or RECORD/custom_field/NAME",
		Recipe: provider.Recipe{
			Store: "in a record, in a shared folder that the application in Secrets Manager can view",
			Login: "credrun provider login NAME",
			Ref:   "AbCdEfGhIjKlMnOpQrStUv/field/password", Means: "the password of a record, by its Record UID",
			Suggest: func(item, field string) string { return item + "/custom_field/" + field },
		},
		New: func(settings provider.Settings) (provider.Provider, error) { return New(settings.State, nil), nil },
	}
}

// Provider reads from Keeper.
type Provider struct {
	web.Provider
	state   string
	context **core.Context
}

// New returns a provider that keeps its login in the file state. The context is the SDK's own way
// for a test to answer in Keeper's place. Without one, it is nil.
func New(state string, context **core.Context) *Provider {
	p := &Provider{state: state, context: context}
	p.Provider = web.Provider{Title: title, CheckPath: checkPath, Open: p.open}

	return p
}

func checkPath(path string) error {
	sections, err := core.ParseNotation(path)
	if err != nil || len(sections) < 3 || sections[2].Text == nil || sections[2].Parameter == nil {
		return errPath
	}

	if record := sections[1].Text; record == nil || record.Text == "" {
		return errPath
	}

	if kind := sections[2].Text.Text; kind != "field" && kind != "custom_field" {
		return errPath
	}

	return nil
}

// checkUnset returns an error if one of the variables is set.
func checkUnset(variables ...string) error {
	for _, name := range variables {
		if strings.TrimSpace(os.Getenv(name)) != "" {
			return fmt.Errorf("%s %w", name, errSet)
		}
	}

	return nil
}

// connect starts the SDK. It returns nil if the SDK does not accept what storage holds.
func (p *Provider) connect(token string, storage core.IKeyValueStorage) *core.SecretsManager {
	// The SDK writes to its log what it is given, even a token.
	logger.SetOutput(io.Discard)

	client := core.NewSecretsManager(&core.ClientOptions{Token: token, Config: storage}, p.context)
	if client != nil {
		// Without this, the variable KSM_SKIP_VERIFY would let anyone answer in Keeper's place.
		client.VerifySslCerts = true
	}

	return client
}

func (p *Provider) open(context.Context) (web.Read, error) {
	if err := checkUnset(hostVariable); err != nil {
		return nil, err
	}

	data, err := privatefile.Read(p.state)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, errLogin
	}

	if err != nil {
		return nil, fmt.Errorf("read login: %w", err)
	}

	var saved map[string]string
	if json.Unmarshal(data, &saved) != nil || saved[string(core.KEY_CLIENT_ID)] == "" {
		return nil, errFile
	}

	storage := core.NewMemoryKeyValueStorage(maps.Clone(saved))

	client := p.connect("", storage)
	if client == nil {
		return nil, errFile
	}

	return func(ctx context.Context, path string) (string, error) {
		// The SDK cannot be stopped, so this leaves it behind if the user cancels.
		values, err := interrupt.Wait(ctx, func() ([]string, error) { return client.GetNotationResults(path) })

		switch {
		case err != nil:
			return "", fmt.Errorf("read secret: %w", err)
		case len(values) == 0:
			return "", errNone
		case len(values) > 1:
			return "", errSeveral
		}

		return values[0], nil
	}, nil
}

// Login implements [provider.Authenticator]. It exchanges a one-time token for a key.
func (p *Provider) Login(ctx context.Context, token string) error {
	region, secret, found := strings.Cut(token, ":")
	if !found || region == "" || secret == "" || strings.Contains(secret, ":") {
		return fmt.Errorf("%s: %w: %w", title, provider.ErrSettings, errToken)
	}

	if err := checkUnset(tokenVariable, hostVariable); err != nil {
		return fmt.Errorf("%s: %w", title, err)
	}

	storage := core.NewMemoryKeyValueStorage()

	client := p.connect(token, storage)
	if client == nil {
		return fmt.Errorf("%s: %w", title, errRefused)
	}

	ctx, cancel := context.WithTimeout(ctx, web.Timeout)
	defer cancel()

	// The first request is what makes the exchange.
	_, err := interrupt.Wait(ctx, func() ([]*core.Record, error) { return client.GetSecrets(nil) })
	if err != nil {
		return fmt.Errorf("%s: %w: %w", title, errRefused, err)
	}

	data, _ := json.Marshal(storage.ReadStorage()) // cannot fail, because it has only text

	if err := atomicfile.Write(p.state, data); err != nil {
		return fmt.Errorf("%s: keep the login: %w", title, err)
	}

	return nil
}
