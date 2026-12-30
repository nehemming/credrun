// Package sdktest stands in for the 1Password SDK in tests.
//
// It implements the SDK's own interfaces, so everything above them is credrun's real
// code, including the helper process. The helper is the test binary itself, which has to
// call [App] when it is started as the helper. A file holds the items, because the test
// and the helper are separate processes.
package sdktest

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	sdk "github.com/1password/onepassword-sdk-go"

	"github.com/nehemming/credrun/internal/atomicfile"
	"github.com/nehemming/credrun/internal/provider/onepassword"
)

const variable = "CREDRUN_TEST_SDK"

// State is what the fake 1Password holds and how it behaves.
type State struct {
	// Values holds secrets by address, without op://, such as Private/GitHub/token. The
	// first part of each is also the name of a vault.
	Values map[string]string
	// Error makes every request fail.
	Error string
	// Hang makes every request wait for ever, and ignore cancellation, as a call into
	// 1Password's library would.
	Hang bool
	// Calls lists the requests, each with the account and what was asked for.
	Calls []string
	// Helpers lists the process IDs that made requests.
	Helpers []int
	// Created is the last new item.
	Created *sdk.ItemCreateParams
}

// Vault is the state in a file.
type Vault struct {
	t    testing.TB
	path string
}

// Install creates a vault for the test, and for the helpers it starts.
func Install(t testing.TB, values map[string]string) *Vault {
	t.Helper()

	vault := &Vault{t: t, path: filepath.Join(t.TempDir(), "vault.json")}
	if err := save(vault.path, State{Values: values}); err != nil {
		t.Fatal(err)
	}

	t.Setenv(variable, vault.path)

	return vault
}

// State returns the current state.
func (v *Vault) State() State {
	v.t.Helper()

	state, err := load(v.path)
	if err != nil {
		v.t.Fatal(err)
	}

	return state
}

// Change changes the state.
func (v *Vault) Change(change func(*State)) {
	v.t.Helper()

	state := v.State()
	change(&state)

	if err := save(v.path, state); err != nil {
		v.t.Fatal(err)
	}
}

// App returns a 1Password app whose client is the fake.
func App() onepassword.App {
	return onepassword.App{
		FindLibrary: func() (string, error) { return "", nil },
		Verify:      func(string) error { return nil },
		NewClient: func(_ context.Context, account string) (*sdk.Client, error) {
			fake := &client{path: os.Getenv(variable), account: account}

			return &sdk.Client{
				SecretsAPI: secrets{client: fake}, VaultsAPI: vaults{client: fake}, ItemsAPI: items{client: fake},
			}, nil
		},
	}
}

type client struct {
	path    string
	account string
}

// request records a call and returns the state for it to use.
func (c *client) request(call string) (State, error) {
	state, err := load(c.path)
	if err != nil {
		return state, err
	}

	state.Calls = append(state.Calls, c.account+": "+call)
	state.Helpers = append(state.Helpers, os.Getpid())

	if err := save(c.path, state); err != nil {
		return state, err
	}

	if state.Hang {
		select {}
	}

	if state.Error != "" {
		return state, errors.New(state.Error) //nolint:err113 // the test chooses the text
	}

	return state, nil
}

// Each type embeds the SDK's interface, so a method that is not here panics.
type (
	secrets struct {
		sdk.SecretsAPI
		*client
	}
	vaults struct {
		sdk.VaultsAPI
		*client
	}
	items struct {
		sdk.ItemsAPI
		*client
	}
)

// ResolveAll implements [sdk.SecretsAPI].
func (s secrets) ResolveAll(_ context.Context, addresses []string) (sdk.ResolveAllResponse, error) {
	answers := map[string]sdk.Response[sdk.ResolvedReference, sdk.ResolveReferenceError]{}

	state, err := s.request("read " + strings.Join(addresses, " "))
	for _, address := range addresses {
		name := strings.TrimPrefix(address, "op://")
		if value, found := state.Values[name]; found {
			answers[address] = sdk.Response[sdk.ResolvedReference, sdk.ResolveReferenceError]{
				Content: &sdk.ResolvedReference{Secret: value},
			}

			continue
		}

		answers[address] = sdk.Response[sdk.ResolvedReference, sdk.ResolveReferenceError]{
			Error: &sdk.ResolveReferenceError{Type: missing(state, name)},
		}
	}

	return sdk.ResolveAllResponse{IndividualResponses: answers}, err
}

// missing returns which part of an address does not exist.
func missing(state State, name string) sdk.ResolveReferenceErrorTypes {
	parts := strings.SplitN(name, "/", 3)
	problem := sdk.ResolveReferenceErrorTypeVariantVaultNotFound

	for existing := range state.Values {
		if strings.HasPrefix(existing, parts[0]+"/"+parts[1]+"/") {
			return sdk.ResolveReferenceErrorTypeVariantFieldNotFound
		}

		if strings.HasPrefix(existing, parts[0]+"/") {
			problem = sdk.ResolveReferenceErrorTypeVariantItemNotFound
		}
	}

	return problem
}

// List implements [sdk.VaultsAPI]. The ID of a vault is its name with -id after it.
func (v vaults) List(context.Context, ...sdk.VaultListParams) ([]sdk.VaultOverview, error) {
	state, err := v.request("list vaults")

	var found []sdk.VaultOverview

	seen := map[string]bool{}

	for name := range state.Values {
		title, _, _ := strings.Cut(name, "/")
		if !seen[title] {
			found = append(found, sdk.VaultOverview{ID: title + "-id", Title: title})
		}

		seen[title] = true
	}

	return found, err
}

// Create implements [sdk.ItemsAPI]. The new fields can then be read.
func (i items) Create(_ context.Context, item sdk.ItemCreateParams) (sdk.Item, error) {
	state, err := i.request("create " + item.Title)
	if err != nil {
		return sdk.Item{}, err
	}

	state.Created = &item
	for _, field := range item.Fields {
		state.Values[strings.TrimSuffix(item.VaultID, "-id")+"/"+item.Title+"/"+field.Title] = field.Value
	}

	return sdk.Item{}, save(i.path, state)
}

func load(path string) (State, error) {
	var state State

	data, err := os.ReadFile(path) //nolint:gosec // the test's own file
	if err != nil {
		return state, err //nolint:wrapcheck // only tests see it
	}

	return state, json.Unmarshal(data, &state) //nolint:wrapcheck // only tests see it
}

func save(path string, state State) error {
	data, err := json.Marshal(state)
	if err != nil {
		return err //nolint:wrapcheck // only tests see it
	}

	// A test can read the file while the helper process writes it.
	return atomicfile.Write(path, data)
}
