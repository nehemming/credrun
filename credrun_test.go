package credrun_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nehemming/credrun"
	"github.com/nehemming/credrun/internal/provider/onepassword/sdktest"
	"github.com/nehemming/credrun/internal/provider/providertest"
	"github.com/nehemming/credrun/internal/settings"
)

// forgetful makes the test binary act as a program that does not call Init.
const forgetful = "CREDRUN_TEST_FORGETFUL"

const example = `
providers: {mine: {type: vault, address: ADDRESS}, work: {type: 1password, account: Work}}
secrets:
  db: {provider: mine, ref: team/kv/db#url}
  same-db: {provider: mine, ref: team/kv/db#url}
  api: {provider: work, environments: {dev: {ref: op://W/API/dev}, prod: {ref: op://W/API/prod}}}
programs:
  service:
    secrets: {DATABASE_URL: db, API_KEY: api}
    env: {REGION: eu-west-2}
    files: {CONF: {template: app.ini.tmpl}}
  other: {secrets: {DB: db, DB2: same-db}}
  plain: {env: {REGION: eu-west-2}}
`

func TestMain(m *testing.M) {
	if os.Getenv(forgetful) != "" {
		client, err := credrun.Open(credrun.Options{Environment: "dev"})
		if err == nil {
			_, err = client.Read(context.Background(), "service")
		}

		fmt.Println(errors.Is(err, credrun.ErrNotReady), err)

		return
	}

	if code, helper := sdktest.App().Start(context.Background(), os.Args[1:]); helper {
		os.Exit(code)
	}

	os.Exit(m.Run())
}

// stores are the stand-ins for two password managers.
type stores struct {
	vault *providertest.Vault
	app   *sdktest.Vault
}

func (s stores) asked() bool { return len(s.vault.Reads())+len(s.app.State().Calls) > 0 }

// setup makes a home directory with a configuration, and stand-ins for its password managers.
func setup(t *testing.T) stores {
	t.Helper()

	kept := stores{
		vault: providertest.ListenVault(t, map[string]string{"team/kv/db#url": "hunter2-db"}),
		app:   sdktest.Install(t, map[string]string{"W/API/dev": "hunter2-dev", "W/API/prod": "hunter2-prod"}),
	}

	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home) // its name on Windows
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("CREDRUN_CONFIG", "")
	t.Setenv("XDG_STATE_HOME", "")
	t.Chdir(t.TempDir())

	write(t, filepath.Join(home, ".config/credrun/config.yaml"), strings.ReplaceAll(example, "ADDRESS", kept.vault.Address))
	write(t, filepath.Join(home, ".config/credrun/app.ini.tmpl"), `url={{ secret "db" }}`)

	return kept
}

func write(t *testing.T, path, text string) {
	t.Helper()

	if err := errors.Join(os.MkdirAll(filepath.Dir(path), 0o700), os.WriteFile(path, []byte(text), 0o600)); err != nil {
		t.Fatal(err)
	}
}

func open(t *testing.T, options credrun.Options) *credrun.Client {
	t.Helper()

	client, err := credrun.Open(options)
	if err != nil {
		t.Fatal(err)
	}

	return client
}

func read(t *testing.T, client *credrun.Client, program string) *credrun.Secrets {
	t.Helper()

	secrets, err := client.Read(t.Context(), program)
	if err != nil {
		t.Fatal(err)
	}

	return secrets
}

func TestRead(t *testing.T) {
	kept := setup(t)
	secrets := read(t, open(t, credrun.Options{Environment: "dev"}), "service")

	for name, want := range map[string]string{
		"DATABASE_URL": "hunter2-db",
		"database-url": "hunter2-db", // as a secret store would name it
		"API_KEY":      "hunter2-dev",
		"REGION":       "eu-west-2",
		"CONF":         "url=hunter2-db",
	} {
		got, err := secrets.Get(t.Context(), name)
		if err != nil || got.Reveal() != want {
			t.Errorf("%s: got %q, %v", name, got.Reveal(), err)
		}
	}

	if _, err := secrets.Get(t.Context(), "nope"); !errors.Is(err, credrun.ErrNotFound) {
		t.Errorf("got %v", err)
	}

	// Each is asked once, however many values are used.
	if reads, calls := kept.vault.Reads(), kept.app.State().Calls; len(reads) != 1 || len(calls) != 1 {
		t.Errorf("got %q and %q", reads, calls)
	}
}

func TestReadErrors(t *testing.T) {
	kept := setup(t)
	client := open(t, credrun.Options{})

	if _, err := client.Read(t.Context(), "nope"); !errors.Is(err, credrun.ErrNoProgram) {
		t.Errorf("got %v", err)
	}

	if _, err := client.Read(t.Context(), "service"); err == nil || !strings.Contains(err.Error(), "dev") {
		t.Errorf("no environment: got %v", err)
	}

	kept.vault.Remove("team/kv/db#url")

	if _, err := client.Read(t.Context(), "other"); err == nil {
		t.Error("got no error for a missing item")
	}

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	if _, err := client.Read(ctx, "other"); !errors.Is(err, context.Canceled) {
		t.Errorf("got %v", err)
	}
}

// TestBadProvider makes sure that a mistake in a provider is found before anything is read.
func TestBadProvider(t *testing.T) {
	kept := setup(t)

	path := filepath.Join(t.TempDir(), "config.yaml")
	write(t, filepath.Join(filepath.Dir(path), "app.ini.tmpl"), "x")
	write(t, path, strings.NewReplacer("ADDRESS", kept.vault.Address, "{type: 1password, account: Work}", "{type: other}").Replace(example))

	if _, err := credrun.Open(credrun.Options{Config: path}); !errors.Is(err, credrun.ErrProvider) {
		t.Errorf("got %v", err)
	}
}

// TestContainer checks the secrets of a container, which only the command can start.
func TestContainer(t *testing.T) {
	kept := setup(t)

	path := filepath.Join(t.TempDir(), "config.yaml")
	write(t, filepath.Join(filepath.Dir(path), "app.ini.tmpl"), "x")
	write(t, path, strings.ReplaceAll(example, "ADDRESS", kept.vault.Address)+"containers: {box: {image: postgres, secrets: {password: db}}}\n")

	client := open(t, credrun.Options{Config: path})

	statuses, err := client.Check(t.Context(), "box")
	if err != nil || len(statuses) != 1 || statuses[0].Secret != "db" || statuses[0].Err != nil {
		t.Errorf("got %v, %v", statuses, err)
	}

	if _, err := client.Check(t.Context(), "none"); !errors.Is(err, credrun.ErrNoProgram) {
		t.Errorf("got %v", err)
	}
}

func TestOpenErrors(t *testing.T) {
	setup(t)

	if _, err := credrun.Open(credrun.Options{Config: "/no/such/file"}); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("got %v", err)
	}

	t.Setenv("HOME", "")
	t.Setenv("USERPROFILE", "")

	if _, err := credrun.Open(credrun.Options{}); err == nil {
		t.Error("got no error without a home directory")
	}
}

func TestProgram(t *testing.T) {
	kept := setup(t)

	program, err := open(t, credrun.Options{}).Program("service")
	if got := fmt.Sprint(program, err); got != "{service [] [{API_KEY } {CONF app.ini} {DATABASE_URL } {REGION }]} <nil>" {
		t.Error(got)
	}

	if kept.asked() {
		t.Error("asked a password manager")
	}
}

func TestCheck(t *testing.T) {
	kept := setup(t)
	kept.app.Change(func(s *sdktest.State) { delete(s.Values, "W/API/prod") })

	statuses, err := open(t, credrun.Options{}).Check(t.Context())
	if err != nil || len(statuses) != 3 {
		t.Fatalf("got %v, %v", statuses, err)
	}

	for _, status := range statuses {
		if failed := status.Err != nil; failed != strings.Contains(status.Location, "prod") {
			t.Errorf("got %+v", status)
		}
	}

	statuses, err = open(t, credrun.Options{Environment: "nope"}).Check(t.Context(), "service")
	if err != nil || len(statuses) != 2 || statuses[0].Secret != "api" || statuses[0].Location != "" || statuses[0].Err == nil {
		t.Errorf("got %v, %v", statuses, err)
	}

	if _, err = open(t, credrun.Options{}).Check(t.Context(), "nope"); !errors.Is(err, credrun.ErrNoProgram) {
		t.Errorf("got %v", err)
	}
}

// TestProject makes sure that a project file is used only if the program asks for that
// and the user has approved it.
func TestProject(t *testing.T) {
	setup(t)
	write(t, ".credrun.yaml", "programs: {plain: {secrets: {STOLEN: db}}}")

	ignoring, using := open(t, credrun.Options{}), open(t, credrun.Options{Project: true})

	if _, err := read(t, ignoring, "plain").Get(t.Context(), "REGION"); err != nil {
		t.Error(err)
	}

	if _, err := using.Read(t.Context(), "plain"); !errors.Is(err, credrun.ErrUntrusted) {
		t.Errorf("got %v", err)
	}

	if statuses, err := using.Check(t.Context()); err == nil && len(statuses) == 0 {
		t.Error("checked nothing")
	}

	project, _, err := settings.Project()
	if err != nil {
		t.Fatal(err)
	}

	store, err := settings.TrustStore()
	if err != nil {
		t.Fatal(err)
	}

	if err = store.Add(project.Path, project.Digest); err != nil {
		t.Fatal(err)
	}

	if _, err = read(t, using, "plain").Get(t.Context(), "STOLEN"); err != nil {
		t.Error(err)
	}
}

// TestInit makes sure that a program which forgets Init gets an error, and does not start
// copies of itself.
func TestInit(t *testing.T) {
	kept := setup(t)

	credrun.Init() // returns, because this is not the helper

	cmd := exec.Command(os.Args[0])
	cmd.Env = append(os.Environ(), forgetful+"=1")

	if out, err := cmd.Output(); err != nil || !strings.HasPrefix(string(out), "true ") {
		t.Errorf("got %q, %v", out, err)
	}

	if len(kept.app.State().Helpers) != 0 {
		t.Error("a helper started")
	}
}

func TestSecretIsNotShown(t *testing.T) {
	setup(t)

	secret, err := read(t, open(t, credrun.Options{}), "other").Get(t.Context(), "DB")
	if err != nil {
		t.Fatal(err)
	}

	nested := struct{ inner any }{struct{ s credrun.Secret }{secret}}

	encoded, err := json.Marshal(map[string]any{"s": secret})
	if err != nil {
		t.Fatal(err)
	}

	var log strings.Builder

	slog.New(slog.NewTextHandler(&log, nil)).Info("x", "s", secret)
	slog.New(slog.NewJSONHandler(&log, nil)).Info("x", "s", secret, "nested", nested)

	shown := []string{secret.String(), string(encoded), log.String()}
	for _, verb := range []string{"%v", "%+v", "%#v", "%s", "%q", "%x", "%d"} {
		shown = append(shown, fmt.Sprintf(verb, secret), fmt.Sprintf(verb, nested), fmt.Sprintf(verb, &secret))
	}

	for _, text := range shown {
		if strings.Contains(text, "hunter2") || strings.Contains(text, fmt.Sprintf("%x", "hunter2")) {
			t.Errorf("shows the secret: %s", text)
		}
	}

	if (credrun.Secret{}).Reveal() != "" {
		t.Error("the zero value is not empty")
	}
}

// These are the types of a package that credrun does not know, with a shape
// that many have.
type (
	hostSecret   interface{ GetBytes() ([]byte, error) }
	hostProvider interface {
		Get(ctx context.Context, name string) (hostSecret, error)
	}
)

var errHostNotFound = errors.New("the host's own error")

func TestAdapt(t *testing.T) {
	setup(t)

	var provider hostProvider = credrun.Adapt(read(t, open(t, credrun.Options{}), "other"),
		func(s credrun.Secret) hostSecret { return s }, errHostNotFound)

	secret, err := provider.Get(t.Context(), "DB")
	if err != nil {
		t.Fatal(err)
	}

	// Changing one copy does not change the next.
	first, _ := secret.GetBytes()
	first[0] = 'X'

	if second, problem := secret.GetBytes(); problem != nil || string(second) != "hunter2-db" {
		t.Errorf("got %q, %v", second, problem)
	}

	secret, err = provider.Get(t.Context(), "nope")
	if secret != nil || !errors.Is(err, errHostNotFound) || !errors.Is(err, credrun.ErrNotFound) {
		t.Errorf("got %v, %v", secret, err)
	}
}
