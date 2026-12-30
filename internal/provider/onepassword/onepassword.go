// Package onepassword reads secrets from 1Password through its official SDK, which asks
// the 1Password app on this Mac.
//
// 1Password approves a process, and the approval covers the whole account for several
// minutes. credrun later turns into the program that the user runs, which would keep the
// approved process ID. So the driver works in a helper: a second credrun process that
// makes one request to 1Password and ends. See [App.Serve].
package onepassword

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/nehemming/credrun/internal/provider"
)

// Driver describes 1Password.
func Driver() provider.Driver {
	return provider.Driver{
		Type: "1password", Title: "1Password", Address: "op://VAULT/ITEM/FIELD",
		Settings: []provider.Setting{
			{Name: "account", Needed: true, Describe: "the account's name, at the top left of the 1Password app"},
		},
		Recipe: provider.Recipe{
			Store:    "in the 1Password app, as a field of an item",
			Settings: []string{"account=My Family"},
			Ref:      "op://Private/Database/password", Means: "what Copy Secret Reference gives, beside the field in the app",
			Suggest: func(item, field string) string { return scheme + "Private/" + item + "/" + field },
		},
		New: func(settings provider.Settings) (provider.Provider, error) {
			return New(settings.Values["account"]), nil
		},
	}
}

// scheme starts every secret reference.
const scheme = "op://"

// supported matches the names 1Password allows in a secret reference. An item with any
// other name has to be referred to by its ID.
var supported = regexp.MustCompile(`^[A-Za-z0-9_.-]([A-Za-z0-9_. -]*[A-Za-z0-9_.-])?$`)

// timeout limits how long 1Password has to answer, which includes the time the user
// takes to approve.
const timeout = 2 * time.Minute

var errTimeout = errors.New("1Password did not answer in time")

// Provider reads from and writes to 1Password.
type Provider struct {
	account string
	timeout time.Duration
}

// New returns a provider for the 1Password account with this name.
func New(account string) *Provider {
	return &Provider{account: account, timeout: timeout}
}

// CheckReference implements [provider.Provider].
func (p *Provider) CheckReference(ref string) error {
	return checkReference(ref)
}

// Resolve implements [provider.Provider]. An address is a 1Password secret
// reference: op://vault/item/field or op://vault/item/section/field.
func (p *Provider) Resolve(ctx context.Context, refs []string) ([]provider.Result, error) {
	return p.read(ctx, refs, false)
}

// Check implements [provider.Provider].
func (p *Provider) Check(ctx context.Context, refs []string) ([]error, error) {
	results, err := p.read(ctx, refs, true)
	if err != nil {
		return nil, err
	}

	problems := make([]error, len(results))
	for i, result := range results {
		problems[i] = result.Err
	}

	return problems, nil
}

func (p *Provider) read(ctx context.Context, refs []string, checkOnly bool) ([]provider.Result, error) {
	results := make([]provider.Result, len(refs))
	asked := request{Account: p.account, CheckOnly: checkOnly}

	var positions []int

	for i, ref := range refs {
		if err := checkReference(ref); err != nil {
			results[i].Err = err

			continue
		}

		asked.Addresses = append(asked.Addresses, ref)
		positions = append(positions, i)
	}

	if len(positions) == 0 {
		return results, nil
	}

	answer, err := p.ask(ctx, asked)
	if err != nil {
		return nil, err
	}

	for n, i := range positions {
		address := asked.Addresses[n]
		value, found := answer.Values[address]
		problem, failed := answer.Problems[address]

		if failed || (!found && !checkOnly) {
			results[i].Err = fmt.Errorf("1Password: %w: %s", provider.ErrFailed, cmp.Or(problem, "no answer"))
		}

		results[i].Value = value
	}

	return results, nil
}

// References implements [provider.Creator]. An item is written as vault/item.
func (p *Provider) References(item string, fields []provider.Field) ([]string, error) {
	refs := make([]string, len(fields))

	for i, field := range fields {
		refs[i] = scheme + item + "/" + field.Name
		if strings.Count(refs[i], "/") != strings.Count(scheme, "/")+2 {
			return nil, fmt.Errorf("1Password: %w: write item %q as vault/item", provider.ErrReference, item)
		}

		if err := checkReference(refs[i]); err != nil {
			return nil, err
		}
	}

	return refs, nil
}

// Create implements [provider.Creator]. It stores the fields in a new API Credential item.
func (p *Provider) Create(ctx context.Context, item string, fields []provider.Field) error {
	if _, err := p.References(item, fields); err != nil {
		return err
	}

	vault, title, _ := strings.Cut(item, "/")
	_, err := p.ask(ctx, request{Account: p.account, Create: &newItem{Vault: vault, Title: title, Fields: fields}})

	return err
}

// ask starts the helper, gives it a request and returns its response. Both go through
// pipes that only the two processes can read. If ctx is canceled, or 1Password takes too
// long, it kills the helper: that works even when a call to the SDK hangs.
func (p *Provider) ask(ctx context.Context, asked request) (response, error) {
	if !ready.Load() {
		return response{}, fmt.Errorf("1Password: %w", ErrNotReady)
	}

	ctx, cancel := context.WithTimeoutCause(ctx, p.timeout, errTimeout)
	defer cancel()

	self, err := os.Executable()
	if err != nil {
		return response{}, fmt.Errorf("1Password: find credrun: %w", err)
	}

	var output bytes.Buffer

	cmd := exec.CommandContext(ctx, self, HelperCommand) //nolint:gosec // this same program
	cmd.Env = helperEnvironment(os.Environ())
	cmd.Stdout = &output
	cmd.Stderr = os.Stderr
	// Keep Ctrl-C from reaching the helper directly, so that ctx alone decides.
	cmd.SysProcAttr = detached()

	// This pipe stays open until the helper ends. If credrun is killed, the system closes
	// it, and the helper gives up.
	input, err := cmd.StdinPipe()
	if err != nil {
		return response{}, fmt.Errorf("1Password: start helper: %w", err)
	}

	if err = cmd.Start(); err != nil {
		return response{}, fmt.Errorf("1Password: start helper: %w", err)
	}

	// If the helper has ended already, Wait gives the better error.
	_ = json.NewEncoder(input).Encode(asked)

	err = cmd.Wait()

	if ctx.Err() != nil {
		return response{}, fmt.Errorf("1Password: %w", context.Cause(ctx))
	}

	if err != nil {
		return response{}, fmt.Errorf("1Password: %w: helper: %w", provider.ErrFailed, err)
	}

	var answer response
	if json.Unmarshal(output.Bytes(), &answer) != nil {
		// The cause could quote a part of the output, which can hold secrets.
		return response{}, fmt.Errorf("1Password: %w: the helper's answer is not valid", provider.ErrFailed)
	}

	if answer.Error != "" {
		return response{}, fmt.Errorf("1Password: %w: %s", provider.ErrFailed, answer.Error)
	}

	return answer, nil
}

// helperEnvironment leaves out the variables that change which libraries macOS and Linux load. With
// them, the library that the SDK loads could be another one than credrun has checked.
func helperEnvironment(all []string) []string {
	return slices.DeleteFunc(all, func(entry string) bool {
		return strings.HasPrefix(entry, "DYLD_") || strings.HasPrefix(entry, "LD_")
	})
}

// checkReference finds mistakes that 1Password would report less clearly.
func checkReference(ref string) error {
	path, found := strings.CutPrefix(ref, scheme)
	parts := strings.Split(path, "/")

	if !found || len(parts) < 3 || len(parts) > 4 {
		return fmt.Errorf("1Password: %w: write %q as op://vault/item/field or op://vault/item/section/field",
			provider.ErrReference, ref)
	}

	for _, part := range parts {
		if !supported.MatchString(part) {
			return fmt.Errorf("1Password: %w: %q in %q is empty or has characters that references do not allow (use its ID)",
				provider.ErrReference, part, ref)
		}
	}

	return nil
}
