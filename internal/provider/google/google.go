// Package google reads secrets from Google Cloud Secret Manager through its web API:
// https://cloud.google.com/secret-manager/docs/reference/rest
//
// The login is the file that "gcloud auth application-default login" makes. Go's own OAuth
// package exchanges it for a token that is valid for a short time.
package google

import (
	"cmp"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"

	"golang.org/x/oauth2"
	"golang.org/x/oauth2/jwt"

	"github.com/nehemming/credrun/internal/privatefile"
	"github.com/nehemming/credrun/internal/provider"
	"github.com/nehemming/credrun/internal/provider/web"
)

const (
	title   = "Google"
	service = "https://secretmanager.googleapis.com"
	tokens  = "https://oauth2.googleapis.com/token" //nolint:gosec // an address, not a secret
	scope   = "https://www.googleapis.com/auth/cloud-platform"
)

var (
	errPath    = errors.New("is not NAME or NAME/VERSION")
	errProject = errors.New("project can have only small letters, digits and -")
	errLogin   = errors.New("the login file is not one that credrun can use (use gcloud auth application-default login)")
	errAnswer  = errors.New("the server's answer is not valid")

	secretPath  = regexp.MustCompile(`^[A-Za-z0-9_-]+(/([0-9]+|[A-Za-z][A-Za-z0-9_-]*))?$`)
	projectName = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)
)

// Driver describes Google Cloud Secret Manager.
func Driver() provider.Driver {
	return provider.Driver{
		Type: "google", Title: "Google Cloud Secret Manager",
		Address: "NAME or NAME/VERSION, with #FIELD for a field of a JSON secret",
		Settings: []provider.Setting{
			{Name: "project", Needed: true, Describe: "the ID of the Google Cloud project"},
		},
		Recipe: provider.Recipe{
			Store:    "in the Google Cloud console, open Secret Manager, and choose Create secret",
			Settings: []string{"project=my-project"},
			Login:    "gcloud auth application-default login",
			Ref:      "database-password", Means: "the latest version of the secret database-password",
			Suggest: provider.PlainName,
		},
		New: func(settings provider.Settings) (provider.Provider, error) {
			return New(settings.Values["project"])
		},
	}
}

// New returns a provider for one project.
func New(project string) (*web.Provider, error) {
	if !projectName.MatchString(project) {
		return nil, fmt.Errorf("%s: %w: %w", title, provider.ErrSettings, errProject)
	}

	return &web.Provider{
		Title: title, Fields: web.CanHaveField,
		CheckPath: func(path string) error {
			if !secretPath.MatchString(path) {
				return errPath
			}

			return nil
		},
		Open: func(ctx context.Context) (web.Read, error) { return open(ctx, project) },
	}, nil
}

func open(ctx context.Context, project string) (web.Read, error) {
	headers, err := login(ctx)
	if err != nil {
		return nil, err
	}

	return func(ctx context.Context, path string) (string, error) {
		name, version, _ := strings.Cut(path, "/")
		url := fmt.Sprintf("%s/v1/projects/%s/secrets/%s/versions/%s:access", service, project, name, cmp.Or(version, "latest"))

		data, err := web.Call(ctx, http.MethodGet, url, headers.Clone(), nil)
		if err != nil {
			return "", explain(err)
		}

		var answer struct{ Payload struct{ Data string } }
		if json.Unmarshal(data, &answer) != nil { // its error could quote the secret
			return "", errAnswer
		}

		value, err := base64.StdEncoding.DecodeString(answer.Payload.Data)
		if err != nil {
			return "", errAnswer
		}

		return string(value), nil
	}, nil
}

// login returns the headers that say who the user is.
func login(ctx context.Context) (http.Header, error) {
	path, err := loginFile()
	if err != nil {
		return nil, err
	}

	data, err := privatefile.Read(path)
	if err != nil {
		return nil, fmt.Errorf("read login (to log in: gcloud auth application-default login): %w", err)
	}

	var file loginData
	if json.Unmarshal(data, &file) != nil { // its error could quote the file
		return nil, errLogin
	}

	source := file.source(context.WithValue(ctx, oauth2.HTTPClient, web.Client()))
	if source == nil {
		return nil, errLogin
	}

	token, err := source.Token()
	if err != nil {
		return nil, fmt.Errorf("log in (if it has expired, use gcloud auth application-default login): %w", web.ExplainLogin(err))
	}

	headers := http.Header{"Authorization": {"Bearer " + token.AccessToken}}
	if file.Quota != "" {
		headers.Set("X-Goog-User-Project", file.Quota)
	}

	return headers, nil
}

// loginData is what a login file holds. It does not have every field. The others include the
// address to log in at, which credrun does not take from a file.
type loginData struct {
	Type  string `json:"type"`
	Quota string `json:"quota_project_id"`

	// These are for a user.
	ClientID     string `json:"client_id"`
	ClientSecret string `json:"client_secret"`
	RefreshToken string `json:"refresh_token"`

	// These are for a service account.
	Email string `json:"client_email"`
	Key   string `json:"private_key"`
	KeyID string `json:"private_key_id"`
}

// source returns nil for the other types of file. Those can get a login from another program,
// or from an address in the file.
func (l *loginData) source(ctx context.Context) oauth2.TokenSource {
	switch l.Type {
	case "authorized_user":
		app := oauth2.Config{
			ClientID: l.ClientID, ClientSecret: l.ClientSecret,
			Endpoint: oauth2.Endpoint{TokenURL: tokens, AuthStyle: oauth2.AuthStyleInParams},
		}

		return app.TokenSource(ctx, &oauth2.Token{RefreshToken: l.RefreshToken})
	case "service_account":
		app := jwt.Config{
			Email: l.Email, PrivateKey: []byte(l.Key), PrivateKeyID: l.KeyID, Scopes: []string{scope}, TokenURL: tokens,
		}

		return app.TokenSource(ctx)
	}

	return nil
}

func loginFile() (string, error) {
	if path := os.Getenv("GOOGLE_APPLICATION_CREDENTIALS"); path != "" {
		return path, nil
	}

	const name = "application_default_credentials.json"

	if runtime.GOOS == "windows" {
		return filepath.Join(os.Getenv("APPDATA"), "gcloud", name), nil
	}

	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("find home directory: %w", err)
	}

	return filepath.Join(home, ".config", "gcloud", name), nil
}

// explain adds Google's own words to an error.
func explain(err error) error {
	var status *web.Status
	if !errors.As(err, &status) {
		return err
	}

	var answer struct{ Error struct{ Message string } }
	if json.Unmarshal(status.Body, &answer) != nil || answer.Error.Message == "" {
		return err
	}

	return fmt.Errorf("%w: %s", err, answer.Error.Message)
}
