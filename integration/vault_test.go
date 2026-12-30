// Package integration tests the finished credrun program with real servers in containers. It is a
// module of its own, so that what it needs is never a dependency of credrun.
package integration

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"
)

// startTimeout allows for a busy computer that has to download the image first.
const startTimeout = 3 * time.Minute

// policy is what the README tells people to use, for both versions of the KV engine.
const policy = `
path "secret/data/myapp/*" { capabilities = ["create", "read"] }
path "old/myapp" { capabilities = ["read"] }`

// server is a real Vault or OpenBao in a container.
type server struct {
	t *testing.T
	// address is on this computer, wherever Docker is.
	address string
	root    string
}

func start(t *testing.T, image string) server {
	t.Helper()

	// Docker chooses the name and the port, and nobody else can know the token, so that several of
	// these can run on one computer.
	root := rand.Text()

	container, err := testcontainers.Run(t.Context(), image,
		testcontainers.WithExposedPorts("8200/tcp"),
		testcontainers.WithEnv(map[string]string{
			"VAULT_DEV_ROOT_TOKEN_ID": root, "BAO_DEV_ROOT_TOKEN_ID": root, "SKIP_SETCAP": "1",
		}),
		testcontainers.WithWaitStrategy(wait.ForHTTP("/v1/sys/health").WithPort("8200/tcp").WithStartupTimeout(startTimeout)),
	)
	testcontainers.CleanupContainer(t, container)

	if err != nil {
		t.Fatal(err)
	}

	endpoint, err := container.PortEndpoint(t.Context(), "8200/tcp", "")
	if err != nil {
		t.Fatal(err)
	}

	return server{t: t, address: "http://" + relay(t, endpoint), root: root}
}

// relay passes connections on from this computer. credrun refuses an unencrypted server anywhere
// else, and on a build server Docker can be on another computer.
func relay(t *testing.T, target string) string {
	t.Helper()

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = listener.Close() })

	go func() {
		for {
			near, err := listener.Accept()
			if err != nil {
				return
			}

			go func() {
				defer func() { _ = near.Close() }()

				far, err := net.Dial("tcp", target)
				if err != nil {
					return
				}

				defer func() { _ = far.Close() }()

				go func() { _, _ = io.Copy(far, near) }()

				_, _ = io.Copy(near, far)
			}()
		}
	}()

	return listener.Addr().String()
}

// call uses the server's own API as its administrator, and returns the answer.
func (s server) call(method, path string, body any) map[string]any {
	s.t.Helper()

	sent, err := json.Marshal(body)
	if err != nil {
		s.t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(s.t.Context(), time.Minute)
	defer cancel()

	request, err := http.NewRequestWithContext(ctx, method, s.address+"/v1/"+path, bytes.NewReader(sent))
	if err != nil {
		s.t.Fatal(err)
	}

	request.Header.Set("X-Vault-Token", s.root)

	response, err := http.DefaultClient.Do(request)
	if err != nil {
		s.t.Fatal(err)
	}

	defer func() { _ = response.Body.Close() }()

	data, err := io.ReadAll(response.Body)
	if err != nil || response.StatusCode >= http.StatusBadRequest {
		s.t.Fatalf("%s %s: %s %s %v", method, path, response.Status, data, err)
	}

	answer := map[string]any{}
	if len(data) > 0 {
		if err := json.Unmarshal(data, &answer); err != nil {
			s.t.Fatal(err)
		}
	}

	return answer
}

// login returns a token that allows only what the policy does.
func (s server) login() string {
	s.t.Helper()
	s.call(http.MethodPut, "sys/policies/acl/credrun", map[string]any{"policy": policy})

	answer := s.call(http.MethodPost, "auth/token/create", map[string]any{"policies": []string{"credrun"}, "ttl": "10m"})
	auth, _ := answer["auth"].(map[string]any)

	token, _ := auth["client_token"].(string)
	if token == "" {
		s.t.Fatal("the server gave no token")
	}

	return token
}

// user is someone with credrun and a new home directory. Nothing from the computer's own
// environment reaches credrun, such as the logins of a build server.
type user struct {
	t                    *testing.T
	program, home, token string
}

func (u *user) run(args ...string) (code int, output string) {
	u.t.Helper()

	cmd := exec.Command(u.program, args...)
	cmd.Dir = u.home
	cmd.Env = []string{"HOME=" + u.home, "PATH=" + os.Getenv("PATH"), "TMPDIR=" + u.home, "VAULT_TOKEN=" + u.token}

	out, err := cmd.CombinedOutput()
	if cmd.ProcessState == nil {
		u.t.Fatal(err)
	}

	return cmd.ProcessState.ExitCode(), string(out)
}

// want runs credrun, and expects an exit code and text.
func (u *user) want(code int, text string, args ...string) {
	u.t.Helper()

	got, output := u.run(args...)
	if got != code || !strings.Contains(output, text) {
		u.t.Errorf("credrun %q: exit code %d, want %d with %q:\n%s", args, got, code, text, output)
	}
}

func TestVault(t *testing.T) {
	program := os.Getenv("CREDRUN")
	if program == "" {
		t.Fatal("this needs a finished program: use make test-integration")
	}

	for name, image := range map[string]string{
		"Vault":   "hashicorp/vault:2.2.3",
		"OpenBao": "openbao/openbao:2.7.4",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			s := start(t, image)
			s.call(http.MethodPost, "sys/mounts/old", map[string]any{"type": "kv", "options": map[string]string{"version": "1"}})
			s.call(http.MethodPost, "secret/data/myapp/db", map[string]any{"data": map[string]any{"password": "pass word\n'\"$é", "port": 5432}})
			s.call(http.MethodPost, "secret/data/other", map[string]any{"data": map[string]any{"password": "hidden"}})
			s.call(http.MethodPost, "old/myapp", map[string]any{"token": "from version 1"})

			u := &user{t: t, program: program, home: t.TempDir(), token: s.login()}
			testReading(u, s)
			testImport(u, s)
			testLogins(u, s)
		})
	}
}

func testReading(u *user, s server) {
	u.t.Helper()

	for _, args := range [][]string{
		{"init"},
		{"provider", "configure", "vault", "--set", "address=" + s.address},
		{"secret", "add", "password", "--ref", "secret/myapp/db#password"},
		{"secret", "add", "port", "--ref", "secret/myapp/db#port"},
		{"secret", "add", "token", "--ref", "old/myapp#token"},
		{"add", "sh", "--secret", "PASSWORD=password", "--secret", "PORT=port", "--secret", "TOKEN=token"},
		{"check"},
	} {
		if code, output := u.run(args...); code != 0 || output != "" {
			u.t.Fatalf("credrun %q: exit code %d:\n%s", args, code, output)
		}
	}

	show := []string{"sh", "-c", `printf '%s|%s|%s' "$PASSWORD" "$PORT" "$TOKEN"; exit 7`}
	u.want(7, "pass word\n'\"$é|5432|from version 1", show...)

	// The next run has a new value.
	s.call(http.MethodPost, "secret/data/myapp/db", map[string]any{"data": map[string]any{"password": "changed", "port": 1}})
	u.want(7, "changed|1|from version 1", show...)

	for name, test := range map[string]struct{ ref, problem string }{
		"no-secret":   {"secret/myapp/none#x", "there is no such secret"},
		"no-field":    {"secret/myapp/db#none", "no such field"},
		"not-allowed": {"secret/other#password", "does not allow this"},
		"no-mount":    {"nothing/here#x", "does not allow this"},
	} {
		u.want(0, "", "secret", "add", name, "--ref", test.ref)
		u.want(0, "", "add", name, "--run", "true", "--secret", "X="+name)
		u.want(1, test.problem, "check", name)
		u.want(1, test.problem, name)
	}
}

func testImport(u *user, s server) {
	u.t.Helper()

	file := filepath.Join(u.home, "new.env")
	if err := os.WriteFile(file, []byte("API_KEY=imported\n"), 0o600); err != nil {
		u.t.Fatal(err)
	}

	u.want(0, "", "import", "--item", "secret/myapp/new", "--name", "new", "--program", "printenv", file)
	u.want(0, "imported\n", "printenv", "API_KEY")

	// An item that exists is never replaced.
	u.want(1, "exists already", "import", "--item", "secret/myapp/new", "--name", "again", file)

	answer := fmt.Sprint(s.call(http.MethodGet, "secret/metadata/myapp/new", nil))
	if !strings.Contains(answer, "current_version:1 ") {
		u.t.Errorf("the item was replaced: %s", answer)
	}
}

func testLogins(u *user, s server) {
	u.t.Helper()

	token := u.token

	u.token = "wrong"
	u.want(1, "has expired", "check", "sh")

	// Without the variable, the login is in the file that "vault login" writes.
	u.token = ""
	u.want(1, "you are not logged in", "check", "sh")

	if err := os.WriteFile(filepath.Join(u.home, ".vault-token"), []byte(token), 0o600); err != nil {
		u.t.Fatal(err)
	}

	u.want(0, "", "check", "sh")

	s.call(http.MethodPost, "auth/token/revoke", map[string]any{"token": token})
	u.want(1, "has expired", "check", "sh")
	u.want(1, "has expired", "sh", "-c", "echo started")

	u.want(0, "", "provider", "disable", "vault")
	u.want(1, "is not enabled", "sh", "-c", "echo started")
}
