//go:build unix

package main

import (
	"crypto/rand"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nehemming/credrun/internal/provider/onepassword/sdktest"
	"github.com/nehemming/credrun/internal/provider/providertest"
)

const (
	token   = "hunter2-token"
	live    = "hunter2-live"
	staging = "hunter2-staging"
)

// dockerTest uses the real docker, and a credrun that is configured only with its own commands.
type dockerTest struct {
	t           *testing.T
	config, dir string
	// name is for the image, the containers and the Compose project, and nobody else has it.
	name string
}

func newDockerTest(t *testing.T) dockerTest {
	t.Helper()

	// A build server can have its own Compose settings.
	for _, name := range []string{"COMPOSE_FILE", "COMPOSE_PROFILES", "COMPOSE_ENV_FILES"} {
		t.Setenv(name, "") // so that the test puts it back

		if err := os.Unsetenv(name); err != nil {
			t.Fatal(err)
		}
	}

	if os.Getenv("CREDRUN_TEST_DOCKER") == "" {
		t.Skip("this needs Docker: use make test-docker")
	}

	// Two password managers have the secrets.
	sdktest.Install(t, map[string]string{"V/app/token": token, "V/app/live": live})
	vault := providertest.ListenVault(t, map[string]string{"team/kv/app#password": staging})

	// Compose runs in a copy, because credrun recognizes a project by its directory.
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS("testdata/docker")); err != nil {
		t.Fatal(err)
	}

	d := dockerTest{
		t: t, config: filepath.Join(t.TempDir(), "config.yaml"), dir: dir,
		name: "credrun-test-" + strings.ToLower(rand.Text()),
	}
	t.Setenv("COMPOSE_PROJECT_NAME", d.name)

	d.credrun("init")
	d.credrun("provider", "configure", "vault", "--set", "address="+vault.Address)
	d.credrun("provider", "configure", "1password", "--set", "account=Mine")
	d.credrun("secret", "add", "staging", "--provider", "vault", "--ref", "team/kv/app#password")

	for _, name := range []string{"token", "live"} {
		d.credrun("secret", "add", name, "--provider", "1password", "--ref", "op://V/app/"+name)
	}

	return d
}

func (d dockerTest) credrun(args ...string) string {
	d.t.Helper()

	return d.run(append([]string{os.Args[0], "--config", d.config}, args...)...)
}

// run returns what a command prints, without its messages.
func (d dockerTest) run(args ...string) string {
	d.t.Helper()

	cmd := exec.Command(args[0], args[1:]...)
	cmd.Env = append(os.Environ(), asProgram+"=1")
	cmd.Dir = d.dir

	var stderr strings.Builder

	cmd.Stderr = &stderr

	out, err := cmd.Output()
	if err != nil {
		d.t.Fatalf("%q: %v\n%s", args, err, stderr.String())
	}

	return strings.TrimSpace(string(out))
}

// absent fails if Docker shows any of the secrets.
func (d dockerTest) absent(shown string) {
	d.t.Helper()

	if shown == "" || strings.Contains(shown, "hunter2") {
		d.t.Errorf("Docker shows a secret, or nothing: %s", shown)
	}
}

// TestDockerfile builds an image from a Dockerfile, and runs it with two configurations.
func TestDockerfile(t *testing.T) {
	d := newDockerTest(t)

	d.credrun("add", "build-app", "--run", "docker build", "--secret", "APP_TOKEN=token")
	d.credrun("build-app", "--secret", "id=token,env=APP_TOKEN", "--tag", d.name, ".")
	t.Cleanup(func() { d.run("docker", "image", "rm", d.name) })
	d.absent(d.run("docker", "image", "inspect", d.name))
	d.absent(d.run("docker", "history", "--no-trunc", d.name))

	for _, mode := range []string{"live", "staging"} {
		d.credrun("container", "add", mode, "--image", d.name, "--secret", "password="+mode, "--var", "APP_MODE="+mode)
	}

	for mode, password := range map[string]string{"live": live, "staging": staging} {
		container := d.name + "-" + mode
		got := d.credrun("--profile", mode, "docker", "run", "--name", container, d.name)
		inspected := d.run("docker", "container", "inspect", container)
		d.run("docker", "container", "rm", container)

		if want := fmt.Sprintf("%s nobody %d %s", mode, len(token), password); got != want {
			t.Errorf("got %q, want %q", got, want)
		}

		d.absent(inspected)

		if !strings.Contains(inspected, "APP_MODE="+mode) {
			t.Error("the container does not have its variable")
		}
	}
}

// TestDockerCompose builds and runs the same image from a Compose file.
func TestDockerCompose(t *testing.T) {
	d := newDockerTest(t)

	d.credrun("container", "add", "app", "--compose", d.dir, "--secret", "password=live", "--secret", "token=token")
	t.Cleanup(func() { d.run("docker", "compose", "down", "--rmi", "local") })
	d.credrun("docker", "compose", "up", "--build", "--detach")

	container := d.run("docker", "compose", "ps", "--all", "--quiet", "app")
	d.run("docker", "wait", container)
	d.absent(d.run("docker", "container", "inspect", container))

	want := fmt.Sprintf("compose nobody %d %s", len(token), live)
	if got := d.run("docker", "logs", container); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}
