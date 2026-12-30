//go:build unix

package onepassword_test

import (
	"context"
	"errors"
	"io"
	"os"
	"strings"
	"syscall"
	"testing"
	"time"

	sdk "github.com/1password/onepassword-sdk-go"

	"github.com/nehemming/credrun/internal/provider"
	"github.com/nehemming/credrun/internal/provider/onepassword"
	"github.com/nehemming/credrun/internal/provider/onepassword/sdktest"
)

const (
	// helperMode makes the test binary misbehave when it is started as the helper.
	helperMode = "CREDRUN_TEST_HELPER"

	// These run TestContract against the real 1Password app. It may read only the one secret, and never prints it.
	liveAccount   = "CREDRUN_LIVE_ACCOUNT"
	liveReference = "CREDRUN_LIVE_REFERENCE"
)

func TestMain(m *testing.M) {
	app := sdktest.App()
	if os.Getenv(liveAccount) != "" {
		app = onepassword.NewApp()
	}

	if len(os.Args) == 2 && os.Args[1] == onepassword.HelperCommand {
		switch mode := os.Getenv(helperMode); mode {
		case "":
		case "crash":
			os.Exit(1)
		default:
			_, _ = os.Stdout.WriteString(mode)

			return
		}
	}

	if code, helper := app.Start(context.Background(), os.Args[1:]); helper {
		os.Exit(code)
	}

	os.Exit(m.Run())
}

func open(t *testing.T, account string) *onepassword.Provider {
	t.Helper()

	return onepassword.New(account)
}

// TestContract checks what credrun relies on 1Password to do. It normally uses the fake
// SDK. With liveAccount and liveReference it uses the real one, which shows whether the fake is right.
func TestContract(t *testing.T) {
	account, reference := os.Getenv(liveAccount), os.Getenv(liveReference)
	if account == "" {
		account, reference = "Mine", "Private/GitHub/token"
		sdktest.Install(t, map[string]string{reference: "hunter2"})
	}

	parts := strings.SplitN(reference, "/", 3)
	if len(parts) != 3 {
		t.Fatalf("%s must be vault/item/field", liveReference)
	}

	vault, item, field := parts[0], parts[1], parts[2]
	refs := []string{
		"op://" + reference,
		"op://" + vault + "/" + item + "/credrun-no-such-field",
		"op://" + vault + "/credrun-no-such-item/" + field,
		"op://credrun-no-such-vault/" + item + "/" + field,
	}
	want := []string{"", "no such field", "no such item", "no such vault"}

	results, err := open(t, account).Resolve(t.Context(), refs)
	if err != nil {
		t.Fatal(err)
	}

	problems, err := open(t, account).Check(t.Context(), refs)
	if err != nil {
		t.Fatal(err)
	}

	// Never print a result: with the real 1Password it is a real secret.
	if results[0].Value == "" {
		t.Error("the secret was not read")
	}

	for i, text := range want {
		for name, err := range map[string]error{"resolve": results[i].Err, "check": problems[i]} {
			if text == "" && err != nil || text != "" && (err == nil || !strings.Contains(err.Error(), text)) {
				t.Errorf("%s %s: got %v, want %q", name, refs[i], err, text)
			}
		}
	}
}

func TestDriver(t *testing.T) {
	source, err := onepassword.Driver().New(provider.Settings{Values: map[string]string{"account": "Mine"}})
	if err != nil {
		t.Fatal(err)
	}

	if source.CheckReference("op://a/b/c") != nil || source.CheckReference("a/b/c") == nil {
		t.Error("wrong addresses are accepted")
	}
}

func TestResolve(t *testing.T) {
	vault := sdktest.Install(t, map[string]string{
		"Private/GitHub/token": "hunter2", "Private/My App/keys/api key": "with space\n", "Private/GitHub/empty": "",
	})

	got, err := open(t, "Mine").Resolve(t.Context(), []string{
		"op://Private/GitHub/token",
		"op://NoVault/token",
		"op://Private/GitHub/empty",
		"op://Private/My App/keys/api key",
	})
	if err != nil {
		t.Fatal(err)
	}

	// The values must be exact, including any new line at the end.
	if got[0].Value != "hunter2" || got[3].Value != "with space\n" {
		t.Errorf("got %+v", got)
	}

	if !errors.Is(got[1].Err, provider.ErrReference) || !strings.Contains(got[2].Err.Error(), "field is empty") {
		t.Errorf("got %v and %v", got[1].Err, got[2].Err)
	}

	// Everything is asked for together, by another process, which has ended.
	state := vault.State()
	if len(state.Calls) != 1 || !strings.HasPrefix(state.Calls[0], "Mine: read op://Private/GitHub/token ") {
		t.Errorf("calls: %q", state.Calls)
	}

	if state.Helpers[0] == os.Getpid() || running(state.Helpers[0]) {
		t.Errorf("the helper was %d, and this is %d", state.Helpers[0], os.Getpid())
	}
}

func running(pid int) bool {
	return syscall.Kill(pid, 0) == nil
}

func TestResolveRejectsReferences(t *testing.T) {
	vault := sdktest.Install(t, nil)
	refs := []string{
		"", "Private/GitHub/token", "op://Private/GitHub", "op://a/b/c/d/e", "op:///GitHub/token", "op://Private//token",
		"op://Private/Git?Hub/token", "op://Private/GitHub/", "op://Private/GitHub/token?attribute=otp",
		"op://Private/GitHub/new\nline", "op://Private/GitHub /token",
	}

	got, err := open(t, "Mine").Resolve(t.Context(), refs)
	if err != nil {
		t.Fatal(err)
	}

	for i, ref := range refs {
		if !errors.Is(got[i].Err, provider.ErrReference) {
			t.Errorf("%q: got %v", ref, got[i].Err)
		}
	}

	if calls := vault.State().Calls; len(calls) != 0 {
		t.Errorf("1Password was asked for nothing: %q", calls)
	}
}

func TestHelperFails(t *testing.T) {
	vault := sdktest.Install(t, nil)
	refs := []string{"op://V/I/f"}

	for mode, want := range map[string]string{"crash": "helper", "hunter2": "not valid"} {
		t.Setenv(helperMode, mode)

		_, err := open(t, "Mine").Check(t.Context(), refs)
		if !errors.Is(err, provider.ErrFailed) || !strings.Contains(err.Error(), want) || strings.Contains(err.Error(), "hunter2") {
			t.Errorf("%s: got %v", mode, err)
		}
	}

	// A response that leaves out a secret must not look like an empty secret.
	t.Setenv(helperMode, "{}")

	if got, err := open(t, "Mine").Resolve(t.Context(), refs); err != nil || !errors.Is(got[0].Err, provider.ErrFailed) {
		t.Errorf("no answer: got %+v, %v", got, err)
	}

	t.Setenv(helperMode, "")
	vault.Change(func(s *sdktest.State) { s.Error = "the app is locked" })

	if _, err := open(t, "Mine").Resolve(t.Context(), refs); err == nil || !strings.Contains(err.Error(), "the app is locked") {
		t.Errorf("locked: got %v", err)
	}
}

// TestHang makes the SDK hang, in a way that a context cannot stop.
func TestHang(t *testing.T) {
	refs := []string{"op://V/I/f"}
	errStop := errors.New("stop")

	for name, test := range map[string]struct {
		limit time.Duration
		want  string
	}{
		"canceled": {time.Minute, "stop"},
		"too long": {time.Second, "did not answer in time"},
	} {
		t.Run(name, func(t *testing.T) {
			vault := sdktest.Install(t, nil)
			vault.Change(func(s *sdktest.State) { s.Hang = true })

			ctx, cancel := context.WithCancelCause(t.Context())
			defer cancel(nil)

			if name == "canceled" {
				go func() {
					for len(vault.State().Helpers) == 0 {
						time.Sleep(10 * time.Millisecond)
					}

					cancel(errStop)
				}()
			}

			source := open(t, "Mine")
			source.SetTimeout(test.limit)

			started := time.Now()
			if _, err := source.Resolve(ctx, refs); err == nil || !strings.Contains(err.Error(), test.want) {
				t.Errorf("got %v", err)
			}

			if time.Since(started) > 10*time.Second || running(vault.State().Helpers[0]) {
				t.Error("the helper is still running")
			}
		})
	}
}

func TestCreate(t *testing.T) {
	vault := sdktest.Install(t, map[string]string{"Private/x/y": "z"})
	source := open(t, "Mine")
	fields := []provider.Field{{Name: "API_KEY", Value: "hunter2"}}

	// The vault can be given by name or by ID.
	for _, name := range []string{"Private", "Private-id"} {
		if err := source.Create(t.Context(), name+"/My App", fields); err != nil {
			t.Fatal(err)
		}

		item := vault.State().Created
		if item.VaultID != "Private-id" || item.Title != "My App" || item.Category != sdk.ItemCategoryAPICredentials {
			t.Errorf("got %+v", item)
		}

		if len(item.Fields) != 1 || len(item.Sections) != 1 {
			t.Fatalf("got %+v", item)
		}

		if f := item.Fields[0]; f.FieldType != sdk.ItemFieldTypeConcealed || *f.SectionID != item.Sections[0].ID {
			t.Errorf("got %+v", f)
		}
	}

	got, err := source.Resolve(t.Context(), []string{"op://Private/My App/API_KEY"})
	if err != nil || got[0].Value != "hunter2" {
		t.Errorf("got %+v, %v", got, err)
	}

	for item, want := range map[string]string{"NoVault": "vault/item", "Nope/x": `none called "Nope"`} {
		if err := source.Create(t.Context(), item, fields); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: got %v", item, err)
		}
	}

	if err := source.Create(t.Context(), "V/I", []provider.Field{{Name: "a/b"}}); !errors.Is(err, provider.ErrReference) {
		t.Errorf("field name: got %v", err)
	}
}

// serve runs the helper in this process, with an SDK client that a test can shape.
func serve(client *sdk.Client, request string) (string, error) {
	app := sdktest.App()
	app.NewClient = func(context.Context, string) (*sdk.Client, error) { return client, nil }

	in, keepOpen := io.Pipe()
	defer func() { _ = keepOpen.Close() }()

	go func() { _, _ = io.WriteString(keepOpen, request) }()

	var out strings.Builder

	err := app.Serve(context.Background(), in, &out)

	return out.String(), err
}

type (
	oddSecrets struct {
		sdk.SecretsAPI
		problem *sdk.ResolveReferenceError
	}
	oddVaults struct {
		sdk.VaultsAPI
		err error
	}
	oddItems struct {
		sdk.ItemsAPI
		problem string
	}
)

func (o oddSecrets) ResolveAll(context.Context, []string) (sdk.ResolveAllResponse, error) {
	return sdk.ResolveAllResponse{
		IndividualResponses: map[string]sdk.Response[sdk.ResolvedReference, sdk.ResolveReferenceError]{"a": {Error: o.problem}},
	}, nil
}

func (o oddVaults) List(context.Context, ...sdk.VaultListParams) ([]sdk.VaultOverview, error) {
	return []sdk.VaultOverview{{ID: "1", Title: "Twice"}, {ID: "2", Title: "Twice"}, {ID: "3", Title: "Once"}}, o.err
}

func (o oddItems) Create(context.Context, sdk.ItemCreateParams) (sdk.Item, error) {
	return sdk.Item{}, errors.New(o.problem)
}

func TestServeExplainsProblems(t *testing.T) {
	for _, test := range []struct {
		problem *sdk.ResolveReferenceError
		want    string
	}{
		{&sdk.ResolveReferenceError{Type: sdk.ResolveReferenceErrorTypeVariantNoMatchingSections}, "no such section"},
		{&sdk.ResolveReferenceError{Type: sdk.ResolveReferenceErrorTypeVariantTooManyItems}, "use an ID"},
		{&sdk.ResolveReferenceError{Type: sdk.ResolveReferenceErrorTypeVariantParsing}, "parsing"},
		{nil, "no answer"},
	} {
		got, err := serve(&sdk.Client{SecretsAPI: oddSecrets{problem: test.problem}}, `{"Addresses": ["a"]}`)
		if err != nil || !strings.Contains(got, test.want) {
			t.Errorf("got %s, %v, want %q", got, err, test.want)
		}
	}
}

func TestServeCreateErrors(t *testing.T) {
	for _, test := range []struct {
		vault   string
		list    error
		problem string
		want    string
	}{
		{"Twice", nil, "", "use an ID"},
		{"Once", nil, "read only", "read only"},
		{"Once", nil, "bad value hunter2", "the cause is not shown"},
		{"Once", errors.New("locked"), "", "locked"},
	} {
		client := &sdk.Client{VaultsAPI: oddVaults{err: test.list}, ItemsAPI: oddItems{problem: test.problem}}

		got, err := serve(client, `{"Create": {"Vault": "`+test.vault+`", "Fields": [{"Name": "A", "Value": "hunter2"}]}}`)
		if err != nil || !strings.Contains(got, test.want) || strings.Contains(got, "hunter2") {
			t.Errorf("got %s, %v, want %q", got, err, test.want)
		}
	}
}

func TestServeStops(t *testing.T) {
	if got, err := serve(nil, "hunter2"); err != nil || !strings.Contains(got, "not valid") || strings.Contains(got, "hunter2") {
		t.Errorf("bad request: got %s, %v", got, err)
	}

	err := sdktest.App().Serve(t.Context(), strings.NewReader("x"), brokenWriter{})
	if !errors.Is(err, os.ErrClosed) {
		t.Errorf("broken output: got %v", err)
	}
}

type brokenWriter struct{}

func (brokenWriter) Write([]byte) (int, error) { return 0, os.ErrClosed }
