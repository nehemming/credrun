package onepassword

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"sync/atomic"

	sdk "github.com/1password/onepassword-sdk-go"

	"github.com/nehemming/credrun/internal/coredump"
	"github.com/nehemming/credrun/internal/interrupt"
	"github.com/nehemming/credrun/internal/provider"
)

// HelperCommand is the argument that makes credrun act as the helper.
const HelperCommand = "__1password-helper"

// request is what credrun asks its helper to do: read or check addresses, or create an item.
type request struct {
	Account   string
	Addresses []string
	// CheckOnly leaves the values out of the response, so that they stay in the helper.
	CheckOnly bool
	Create    *newItem
}

type newItem struct {
	Vault  string
	Title  string
	Fields []provider.Field
}

// response is the helper's answer. Each address that could not be read is in Problems,
// unless Error says that nothing worked.
type response struct {
	Values   map[string]string
	Problems map[string]string
	Error    string
}

var (
	errRequest   = errors.New("the request is not valid")
	errCreate    = errors.New("create item: failed (the cause is not shown, because it includes a secret)")
	errVault     = errors.New("cannot choose a vault")
	errAbandoned = errors.New("credrun ended before its helper")
)

// ErrNotReady reports that this program cannot start itself as the helper.
var ErrNotReady = errors.New("the program does not call credrun.Init when it starts")

// ready says that a copy of this program would act as the helper. Without it, starting a
// copy would run the whole program again, which would start another, and so on.
var ready atomic.Bool

// Start has to be called before a program does anything else, with its arguments. If they
// ask for the helper, it does the work and returns true, with the exit code. The program
// must then end.
func (a App) Start(ctx context.Context, args []string) (code int, helper bool) {
	ready.Store(true)

	if len(args) != 1 || args[0] != HelperCommand {
		return 0, false
	}

	// The helper holds secrets, so a crash must not write its memory to a file.
	coredump.Forbid()

	if err := a.Serve(ctx, os.Stdin, os.Stdout); err != nil {
		return 1, true
	}

	return 0, true
}

// Serve is the helper: it reads one request, carries it out and writes the response. It
// gives up if in is closed first, because then nobody is waiting for the response. The
// caller must end the process when Serve returns, as a call to the SDK can be left behind.
func (a App) Serve(ctx context.Context, in io.Reader, out io.Writer) error {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)

	answer, err := response{}, errRequest

	var asked request
	if json.NewDecoder(in).Decode(&asked) == nil { // its error could quote a secret
		go func() {
			_, _ = io.Copy(io.Discard, in)

			cancel(errAbandoned)
		}()

		answer, err = interrupt.Wait(ctx, func() (response, error) { return a.handle(ctx, asked) })
	}

	if ctx.Err() != nil {
		return context.Cause(ctx) //nolint:wrapcheck // the caller sees its own cause
	}

	if err != nil {
		answer = response{Error: err.Error()}
	}

	if err := json.NewEncoder(out).Encode(answer); err != nil {
		return fmt.Errorf("write response: %w", err)
	}

	return nil
}

func (a App) handle(ctx context.Context, asked request) (response, error) {
	client, err := a.connect(ctx, asked.Account)
	if err != nil {
		return response{}, err
	}

	if asked.Create != nil {
		return response{}, create(ctx, client, asked.Create)
	}

	answer, err := read(ctx, client, asked.Addresses)
	if asked.CheckOnly {
		answer.Values = nil
	}

	return answer, err
}

func read(ctx context.Context, client *sdk.Client, addresses []string) (response, error) {
	found, err := client.Secrets().ResolveAll(ctx, addresses)
	if err != nil {
		return response{}, fmt.Errorf("read secrets: %w", err)
	}

	answer := response{Values: map[string]string{}, Problems: map[string]string{}}

	for _, address := range addresses {
		result := found.IndividualResponses[address]

		switch {
		case result.Content != nil && result.Content.Secret == "":
			// This usually means the wrong field, and a program would report it in a
			// confusing way.
			answer.Problems[address] = address + ": the field is empty"
		case result.Content != nil:
			answer.Values[address] = result.Content.Secret
		case result.Error != nil:
			answer.Problems[address] = address + ": " + explain(result.Error.Type)
		default:
			answer.Problems[address] = address + ": 1Password gave no answer"
		}
	}

	return answer, nil
}

// explain puts the most likely problems in plain words.
func explain(problem sdk.ResolveReferenceErrorTypes) string {
	switch problem {
	case sdk.ResolveReferenceErrorTypeVariantVaultNotFound:
		return "there is no such vault"
	case sdk.ResolveReferenceErrorTypeVariantItemNotFound:
		return "there is no such item in the vault"
	case sdk.ResolveReferenceErrorTypeVariantNoMatchingSections:
		return "the item has no such section"
	case sdk.ResolveReferenceErrorTypeVariantFieldNotFound:
		return "the item has no such field"
	case sdk.ResolveReferenceErrorTypeVariantTooManyVaults,
		sdk.ResolveReferenceErrorTypeVariantTooManyItems,
		sdk.ResolveReferenceErrorTypeVariantTooManyMatchingFields:
		return "several have this name, use an ID (" + string(problem) + ")"
	default:
		return string(problem)
	}
}

func create(ctx context.Context, client *sdk.Client, item *newItem) error {
	vaultID, err := findVault(ctx, client, item.Vault)
	if err != nil {
		return err
	}

	// Fields that are not built in to an item have to be in a section. This one has no
	// name, so that references do not need it either.
	section := sdk.ItemSection{}
	params := sdk.ItemCreateParams{
		Category: sdk.ItemCategoryAPICredentials,
		VaultID:  vaultID,
		Title:    item.Title,
		Sections: []sdk.ItemSection{section},
	}

	for _, field := range item.Fields {
		params.Fields = append(params.Fields, sdk.ItemField{
			ID: field.Name, Title: field.Name, SectionID: &section.ID,
			FieldType: sdk.ItemFieldTypeConcealed, Value: field.Value,
		})
	}

	if _, err := client.Items().Create(ctx, params); err != nil {
		// The SDK writes this message, so make sure that it does not quote a value.
		for _, field := range item.Fields {
			if strings.Contains(err.Error(), field.Value) {
				return errCreate
			}
		}

		return fmt.Errorf("create item: %w", err)
	}

	return nil
}

// findVault returns the ID of the vault with this name or ID.
func findVault(ctx context.Context, client *sdk.Client, name string) (string, error) {
	all, err := client.Vaults().List(ctx)
	if err != nil {
		return "", fmt.Errorf("list vaults: %w", err)
	}

	var found []string

	for _, candidate := range all {
		if candidate.ID == name {
			return name, nil
		}

		if candidate.Title == name {
			found = append(found, candidate.ID)
		}
	}

	switch len(found) {
	case 0:
		return "", fmt.Errorf("%w: there is none called %q", errVault, name)
	case 1:
		return found[0], nil
	default:
		return "", fmt.Errorf("%w: several are called %q, use an ID", errVault, name)
	}
}
