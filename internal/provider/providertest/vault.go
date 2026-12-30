package providertest

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
)

// VaultAddress is where the Vault stand-in is.
const VaultAddress = "https://vault.example.com:8200"

// Vault stands in for HashiCorp Vault or OpenBao, with version 2 of the KV engine at team/kv/
// and version 1 at old/:
//
//   - https://developer.hashicorp.com/vault/api-docs/secret/kv/kv-v2
//   - https://developer.hashicorp.com/vault/api-docs/secret/kv/kv-v1
//   - https://openbao.org/api-docs/secret/kv/
type Vault struct {
	t       *testing.T
	lock    sync.Mutex
	secrets map[string]map[string]any
	reads   []string
	problem string
	// Address is where the server is.
	Address string
	// Namespace is the one that every request has to name.
	Namespace string
	// Broken is what to answer instead, for paths that have data.
	Broken string
	// Late means that someone else makes each secret just before credrun does.
	Late bool
}

// ServeVault starts the stand-in, for a user who has logged in.
func ServeVault(t *testing.T) *Vault {
	t.Helper()

	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("BAO_TOKEN", "")
	t.Setenv("VAULT_TOKEN", "")

	if err := os.WriteFile(filepath.Join(home, ".vault-token"), []byte("login\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	v := &Vault{t: t, secrets: map[string]map[string]any{
		"team/kv/data/app/db": {"password": Password, "port": 5432},
		"old/app":             {"token": Older},
	}}

	Serve(t, map[string]http.Handler{strings.TrimPrefix(VaultAddress, "https://"): v})

	return v
}

// ListenVault starts a server that other processes can reach too, for a user who has logged in. The
// values are by address, such as team/kv/github#token.
func ListenVault(t *testing.T, values map[string]string) *Vault {
	t.Helper()
	t.Setenv("BAO_TOKEN", "")
	t.Setenv("VAULT_TOKEN", "login")

	v := &Vault{t: t, secrets: map[string]map[string]any{}}
	for address, value := range values {
		v.Set(address, value)
	}

	server := httptest.NewServer(v)
	t.Cleanup(server.Close)
	v.Address = server.URL

	return v
}

// Set changes one value.
func (v *Vault) Set(address, value string) {
	v.lock.Lock()
	defer v.lock.Unlock()

	path, field := parts(address)
	if v.secrets[path] == nil {
		v.secrets[path] = map[string]any{}
	}

	v.secrets[path][field] = value
}

// Value returns one value, or nil.
func (v *Vault) Value(address string) any {
	v.lock.Lock()
	defer v.lock.Unlock()

	path, field := parts(address)

	return v.secrets[path][field]
}

// Remove deletes the secret that has this value.
func (v *Vault) Remove(address string) {
	v.lock.Lock()
	defer v.lock.Unlock()

	path, _ := parts(address)
	delete(v.secrets, path)
}

// Fail makes every request fail from now on.
func (v *Vault) Fail(problem string) {
	v.lock.Lock()
	defer v.lock.Unlock()

	v.problem = problem
}

// Reads returns the path of each secret that was read, as often as it was.
func (v *Vault) Reads() []string {
	v.lock.Lock()
	defer v.lock.Unlock()

	return slices.Clone(v.reads)
}

// parts returns where version 2 of the KV engine keeps an address.
func parts(address string) (path, field string) {
	path, field, _ = strings.Cut(address, "#")

	return strings.Replace(path, "team/kv/", "team/kv/data/", 1), field
}

// ServeHTTP implements [http.Handler].
func (v *Vault) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	v.lock.Lock()
	defer v.lock.Unlock()

	path := strings.TrimPrefix(r.URL.Path, "/v1/")

	if v.problem != "" {
		reply(w, http.StatusServiceUnavailable, map[string]any{"errors": []string{v.problem}})

		return
	}

	if r.Header.Get("X-Vault-Token") != "login" || r.Header.Get("X-Vault-Namespace") != v.Namespace {
		w.WriteHeader(http.StatusForbidden)

		return
	}

	if mounted, found := strings.CutPrefix(path, "sys/internal/ui/mounts/"); found {
		for _, mount := range []map[string]any{
			{"path": "team/kv/", "type": "kv", "options": map[string]string{"version": "2"}},
			{"path": "old/", "type": "kv", "options": nil},
			{"path": "ssh/", "type": "ssh"},
			{"path": "odd/", "type": "kv"},
		} {
			if prefix, ok := mount["path"].(string); ok && strings.HasPrefix(mounted, prefix) {
				if prefix == "odd/" {
					mount["path"] = "elsewhere/"
				}

				reply(w, http.StatusOK, map[string]any{"data": mount})

				return
			}
		}

		w.WriteHeader(http.StatusForbidden)

		return
	}

	if r.Method == http.MethodPost {
		v.save(w, r, path)

		return
	}

	secret, found := v.secrets[path]
	v.reads = append(v.reads, path)

	switch {
	case v.Broken != "":
		_, _ = io.WriteString(w, v.Broken)
	case !found:
		w.WriteHeader(http.StatusNotFound)
	case strings.HasPrefix(path, "team/"):
		reply(w, http.StatusOK, map[string]any{"data": map[string]any{"data": secret, "metadata": map[string]any{"version": 3}}})
	default:
		reply(w, http.StatusOK, map[string]any{"data": secret})
	}
}

func (v *Vault) save(w http.ResponseWriter, r *http.Request, path string) {
	var body map[string]any
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		v.t.Error(err)
	}

	if strings.HasPrefix(path, "team/") {
		options, _ := body["options"].(map[string]any)
		if cas, found := options["cas"]; !found || cas != 0.0 {
			v.t.Errorf("a new secret could replace another: %v", options)
		}

		if v.Late {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, `{"errors": ["check-and-set parameter did not match"]}`)

			return
		}

		body, _ = body["data"].(map[string]any)
	}

	v.secrets[path] = body
}
