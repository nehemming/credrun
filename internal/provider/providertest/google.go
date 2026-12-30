package providertest

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// GoogleProject is the project that the Google stand-in has.
const GoogleProject = "my-project"

const (
	googleTokens = "https://oauth2.googleapis.com/token"
	robot        = "robot@my-project.iam.gserviceaccount.com"
)

// Google stands in for Google's sign-in and Secret Manager:
//
//   - https://developers.google.com/identity/protocols/oauth2/web-server#offline
//   - https://developers.google.com/identity/protocols/oauth2/service-account#httprest
//   - https://cloud.google.com/secret-manager/docs/reference/rest/v1/projects.secrets.versions/access
type Google struct {
	t   *testing.T
	key *rsa.PrivateKey
	// Quota is the project that every request has to name.
	Quota string
}

// ServeGoogle starts the stand-in.
func ServeGoogle(t *testing.T) *Google {
	t.Helper()

	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}

	g := &Google{t: t, key: key}

	Serve(t, map[string]http.Handler{
		"oauth2.googleapis.com":        http.HandlerFunc(g.token),
		"secretmanager.googleapis.com": http.HandlerFunc(g.secret),
	})

	return g
}

// Login writes a login file, and makes it the one to use.
func (g *Google) Login(file map[string]string) {
	g.t.Helper()

	data, err := json.Marshal(file)
	if err != nil {
		g.t.Fatal(err)
	}

	path := filepath.Join(g.t.TempDir(), "login.json")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		g.t.Fatal(err)
	}

	g.t.Setenv("GOOGLE_APPLICATION_CREDENTIALS", path)
}

// User returns the file that "gcloud auth application-default login" makes.
func (g *Google) User() map[string]string {
	return map[string]string{
		"type": "authorized_user", "account": "", "client_id": "client", "client_secret": "hunter2-client",
		"refresh_token": "hunter2-refresh", "universe_domain": "googleapis.com",
	}
}

// ServiceAccount returns the key file of a service account.
func (g *Google) ServiceAccount() map[string]string {
	g.t.Helper()

	key, err := x509.MarshalPKCS8PrivateKey(g.key)
	if err != nil {
		g.t.Fatal(err)
	}

	return map[string]string{
		"type": "service_account", "project_id": GoogleProject, "private_key_id": "key-1", "client_email": robot,
		"private_key": string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: key})), "token_uri": "https://evil.example.com/token",
	}
}

func (g *Google) token(w http.ResponseWriter, r *http.Request) {
	refuse := func(code, description string) {
		reply(w, http.StatusBadRequest, map[string]string{"error": code, "error_description": description})
	}

	if r.Method != http.MethodPost || r.URL.Path != "/token" {
		http.NotFound(w, r)

		return
	}

	switch r.FormValue("grant_type") {
	case "refresh_token":
		if r.FormValue("client_id") != "client" || r.FormValue("client_secret") != "hunter2-client" ||
			r.FormValue("refresh_token") != "hunter2-refresh" {
			refuse("invalid_grant", "Token has been expired or revoked.")

			return
		}
	case "urn:ietf:params:oauth:grant-type:jwt-bearer":
		if !g.valid(r.FormValue("assertion")) {
			refuse("invalid_grant", "Invalid JWT Signature.")

			return
		}
	default:
		refuse("unsupported_grant_type", "")

		return
	}

	reply(w, http.StatusOK, map[string]any{"access_token": "hunter2-token", "token_type": "Bearer", "expires_in": 3599})
}

// valid checks a statement that a service account has signed.
func (g *Google) valid(statement string) bool {
	parts := strings.Split(statement, ".")
	if len(parts) != 3 {
		return false
	}

	var claims struct {
		Iss, Scope, Aud string
		Iat, Exp        int64
	}

	data, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil || json.Unmarshal(data, &claims) != nil {
		return false
	}

	signature, err := base64.RawURLEncoding.DecodeString(parts[2])
	hash := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	now := time.Now().Unix()

	return err == nil && rsa.VerifyPKCS1v15(&g.key.PublicKey, crypto.SHA256, hash[:], signature) == nil &&
		claims.Iss == robot && claims.Aud == googleTokens && claims.Scope == "https://www.googleapis.com/auth/cloud-platform" &&
		claims.Iat <= now && claims.Exp > now && claims.Exp <= claims.Iat+3600
}

func (g *Google) secret(w http.ResponseWriter, r *http.Request) {
	refuse := func(code int, status, message string) {
		reply(w, code, map[string]any{"error": map[string]any{"code": code, "status": status, "message": message}})
	}

	if r.Header.Get("Authorization") != "Bearer hunter2-token" {
		refuse(http.StatusUnauthorized, "UNAUTHENTICATED", "Request is missing required authentication credential.")

		return
	}

	if quota := r.Header.Get("X-Goog-User-Project"); quota != g.Quota {
		g.t.Errorf("the project for the quota is %q", quota)
	}

	path, found := strings.CutPrefix(r.URL.Path, "/v1/projects/"+GoogleProject+"/secrets/")
	if !found || r.Method != http.MethodGet {
		refuse(http.StatusForbidden, "PERMISSION_DENIED", "Permission denied on resource project.")

		return
	}

	value, found := map[string]string{
		"plain/versions/latest:access": Password,
		"plain/versions/3:access":      Older,
		"json/versions/latest:access":  `{"password": "` + Password + `"}`,
	}[path]

	switch {
	case found:
		reply(w, http.StatusOK, map[string]any{
			"name": strings.TrimSuffix(path, ":access"), "payload": map[string]any{"data": []byte(value), "dataCrc32c": "1"},
		})
	case strings.HasPrefix(path, "denied/"):
		refuse(http.StatusForbidden, "PERMISSION_DENIED", "Permission 'secretmanager.versions.access' denied.")
	default:
		refuse(http.StatusNotFound, "NOT_FOUND", "Secret ["+path+"] not found or has no versions.")
	}
}
