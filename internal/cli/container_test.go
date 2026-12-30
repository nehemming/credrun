//go:build unix

package cli_test

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/nehemming/credrun/internal/provider/onepassword/sdktest"
)

// fakeDocker writes down what it is asked to do, and what it gets through a pipe.
const fakeDocker = `#!/bin/sh
echo "$*" >> "$DOCKER_LOG"
if [ "$1" = "$DOCKER_FAILS" ]; then echo "docker is broken" >&2; exit 1; fi
case "$1" in
$DOCKER_SAYS_NOTHING) ;;
$DOCKER_HANGS) touch "$DOCKER_LOG.hangs"; exec sleep 60 ;;
create) echo "pulling"; echo "abc123" ;;
cp) cat > "$DOCKER_LOG.tar" ;;
compose) echo "$DOCKER_COMPOSE" ;;
esac
`

// setupDocker adds container settings to the usual ones, and returns the path of the log.
func setupDocker(t *testing.T) (*fixture, string) {
	t.Helper()

	f := setup(t)
	bin := t.TempDir()
	log := filepath.Join(bin, "log")

	if err := os.WriteFile(filepath.Join(bin, "docker"), []byte(fakeDocker), 0o700); err != nil {
		t.Fatal(err)
	}

	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	t.Setenv("DOCKER_LOG", log)
	t.Setenv("DOCKER_FAILS", "")
	t.Setenv("DOCKER_HANGS", "none")
	t.Setenv("DOCKER_SAYS_NOTHING", "none")
	t.Setenv("COMPOSE_FILE", "")
	t.Setenv("DOCKER_COMPOSE", `{"secrets": {"api": {"environment": "API_SECRET"}, "other": {"file": "x"}}}`)

	f.write(filepath.Join(f.project, "compose.yaml"), "")
	f.want(0, []string{
		"container", "add", "db", "--image=postgres", "--secret=password=github", "--secret=second=jira",
		"--var=PASSWORD_FILE=/run/secrets/password",
	})
	f.want(0, []string{"container", "add", "shop", "--compose", f.project, "--secret=api=aws"})

	return f, log
}

func TestDockerRun(t *testing.T) {
	f, log := setupDocker(t)

	f.want(0, []string{"docker", "run", "--rm", "-it", "-p", "1:2", "postgres:17", "-c", "x"})

	if got := strings.Join(f.started.args, " "); got != "docker start --attach --interactive abc123" {
		t.Errorf("started %q", got)
	}

	want := "create --env PASSWORD_FILE=/run/secrets/password --rm -it -p 1:2 postgres:17 -c x\ncp - abc123:/\n"
	if got := f.read(log); got != want {
		t.Errorf("got:\n%swant:\n%s", got, want)
	}

	archive := f.read(log + ".tar")
	for _, part := range []string{"run/secrets/password", "hunter2-github", "run/secrets/second", "hunter2-jira"} {
		if !strings.Contains(archive, part) {
			t.Errorf("%q is not in the archive", part)
		}
	}

	// Docker itself never has them.
	if env := strings.Join(f.started.env, "\n"); strings.Contains(env, "hunter2") {
		t.Errorf("docker was given a secret: %s", env)
	}
}

// TestDockerDetached makes sure that taking out -d changes nothing else.
func TestDockerDetached(t *testing.T) {
	for given, want := range map[string]string{
		"-d":           "",
		"--detach":     "",
		"-dit":         " -it",
		"-deNAME=dodo": " -eNAME=dodo",
		"-de NAME=dod": " -e NAME=dod",
	} {
		f, log := setupDocker(t)
		f.want(0, append(append([]string{"docker", "run"}, strings.Fields(given)...), "postgres"))

		if line, _, _ := strings.Cut(f.read(log), "\n"); line != "create --env PASSWORD_FILE=/run/secrets/password"+want+" postgres" {
			t.Errorf("%s: got %q", given, line)
		}
	}
}

func TestDockerCompose(t *testing.T) {
	f, log := setupDocker(t)

	f.want(0, []string{"--env=dev", "docker", "compose", "up", "-d"})
	f.wantEnv("API_SECRET=hunter2-dev")

	if got := strings.Join(f.started.args, " "); got != "docker compose up -d" {
		t.Errorf("started %q", got)
	}

	if got := f.read(log); got != "compose config --format json\n" {
		t.Errorf("got %q", got)
	}

	f.want(1, []string{"docker", "compose", "up"}, `container "shop"`, "needs --env")

	t.Setenv("DOCKER_COMPOSE", `{"secrets": {"api": {"file": "x"}}}`)
	f.want(1, []string{"docker", "compose", "up"}, "the Compose file has no secret of that name")

	t.Setenv("DOCKER_COMPOSE", `hunter2`)
	f.want(1, []string{"docker", "compose", "up"}, "does not understand")

	t.Setenv("DOCKER_COMPOSE", "")
	t.Setenv("DOCKER_FAILS", "compose")
	f.want(1, []string{"docker", "compose", "up"}, "docker is broken", "read the Compose file")

	// Another project gets nothing, whatever it calls its secrets.
	other := t.TempDir()
	f.write(filepath.Join(other, "compose.yaml"), "")
	t.Chdir(other)
	f.want(0, []string{"docker", "compose", "up"}, "gets no secrets", other)
	f.wantNoSecrets()
}

func (f *fixture) wantNoSecrets() {
	f.t.Helper()

	if asked := f.asked(); len(asked) > 1 {
		f.t.Errorf("asked again: %q", asked)
	}

	if strings.Contains(strings.Join(f.started.env, "\n"), "hunter2") {
		f.t.Error("the program was given a secret")
	}
}

// TestDockerAlone runs the commands that have nothing to do with secrets.
func TestDockerAlone(t *testing.T) {
	f, log := setupDocker(t)

	for _, args := range [][]string{{"docker"}, {"docker", "ps"}, {"run", "docker", "compose", "down"}} {
		if code, stdout, stderr := f.run(args...); code != 0 || stdout+stderr != "" {
			t.Errorf("%q: exit code %d, printed %q and %q", args, code, stdout, stderr)
		}
	}

	f.want(0, []string{"docker", "run", "nginx"}, "no container settings for image nginx")

	if _, err := os.Stat(log); err == nil {
		t.Error("credrun ran docker itself")
	}

	if asked := f.asked(); len(asked) != 0 {
		t.Errorf("asked for %q", asked)
	}

	// The user can still give docker itself a variable.
	f.want(0, []string{"add", "docker", "--secret=REGISTRY=github"})
	f.want(0, []string{"docker", "ps"})
	f.wantEnv("REGISTRY=hunter2-github")
}

func TestDockerErrors(t *testing.T) {
	f, log := setupDocker(t)
	run := []string{"docker", "run", "postgres"}

	f.want(1, []string{"docker", "run", "--sig-proxy=false", "postgres"}, "--sig-proxy")

	f.want(0, []string{"container", "add", "db2", "--image=postgres:17", "--secret=password=jira"})
	f.want(1, []string{"docker", "run", "postgres:17"}, "choose one with --profile: db, db2")
	f.want(0, []string{"--profile=db2", "docker", "run", "postgres:17"})
	f.want(1, append([]string{"--profile=shop"}, run...), `none called "shop" for image postgres`)

	t.Setenv("DOCKER_FAILS", "create")
	f.want(1, run, "docker is broken", "create container")

	// A container that credrun cannot finish is deleted.
	t.Setenv("DOCKER_FAILS", "cp")
	f.want(1, run, "copy secrets")

	if !strings.HasSuffix(f.read(log), "\nrm abc123\n") {
		t.Errorf("the container was left behind:\n%s", f.read(log))
	}

	t.Setenv("DOCKER_FAILS", "")
	f.app.Change(func(s *sdktest.State) { s.Error = "locked" })
	f.want(1, run, "locked")

	if !strings.HasSuffix(f.read(log), "\nrm abc123\n") {
		t.Errorf("the container was left behind:\n%s", f.read(log))
	}

	t.Setenv("PATH", t.TempDir())
	f.want(1, run, "find program")
}

func TestContainerAddErrors(t *testing.T) {
	f := setup(t)

	for want, args := range map[string][]string{
		"container add NAME":         {"--image=a", "--secret=b=github"},
		"[--var VARIABLE":            {"x", "--image=a"},
		"either --image or":          {"x", "--image=a", "--compose=b", "--secret=b=github"},
		"needs the name of a secret": {"x", "--image=a", "--secret=b=hunter2"},
		"looks like a secret":        {"x", "--image=a", "--secret=b=github", "--var=PASSWORD=hunter2"},
	} {
		f.want(2, append([]string{"container", "add"}, args...), want)
	}

	f.want(1, []string{"container", "add", "x", "--secret=b=github"}, "either image or compose")

	f.write(f.config, f.example()+"containers: {}\n")
	f.want(1, []string{"container", "add", "x", "--image=a", "--secret=b=github"}, "on its own line")
}

func TestContainersListed(t *testing.T) {
	f, _ := setupDocker(t)

	f.want(0, []string{"ls"}, "image postgres", "compose "+f.project, "PASSWORD_FILE, /run/secrets/password", "github, jira")
	f.want(0, []string{"show", "db"}, "/run/secrets/password", "team/kv/github#token", `"/run/secrets/password"`)
	f.want(0, []string{"where", "jira"}, "db", "sh")
	f.want(0, []string{"check", "-v", "db"}, "op://Work/Jira/password")
	f.want(0, []string{"aliases", "zsh"}, "alias docker='credrun run docker'")
	f.want(1, []string{"show", "nope"}, "not configured")
	f.want(1, []string{"check", "nope"}, "not configured")

	// The project's own settings win, once the user has approved them.
	f.writeProject("programs: {t: {run: [sh, -c]}}\ncontainers: {shop: {compose: ., secrets: {api: github}}}")

	up := []string{"docker", "compose", "up"}
	f.want(1, up, "credrun trust")
	f.want(1, []string{"show", "shop"}, "credrun trust")
	f.want(1, []string{"check", "shop"}, "credrun trust")
	f.want(0, []string{"ls"}, "project (not trusted)")

	f.stdin = "y\n"
	f.want(0, []string{"trust"}, `runs`, `["sh" "-c"]`, "(container)", "/run/secrets/api", "github")
	f.want(0, up)
	f.wantEnv("API_SECRET=hunter2-github")
	f.want(0, []string{"check", "-v"}, "team/kv/github#token")
}

// TestDockerCancel presses Ctrl-C while docker hangs.
func TestDockerCancel(t *testing.T) {
	f, log := setupDocker(t)
	t.Setenv("DOCKER_HANGS", "cp")

	go func() {
		for {
			if _, err := os.Stat(log + ".hangs"); err == nil {
				_ = syscall.Kill(os.Getpid(), syscall.SIGINT)

				return
			}

			time.Sleep(10 * time.Millisecond)
		}
	}()

	started := time.Now()

	f.want(130, []string{"docker", "run", "postgres"}, "canceled")

	if f.started != nil || time.Since(started) > 5*time.Second {
		t.Error("docker did not stop")
	}

	if !strings.HasSuffix(f.read(log), "\nrm abc123\n") {
		t.Errorf("the container was left behind:\n%s", f.read(log))
	}
}

func TestDockerSaysNothing(t *testing.T) {
	f, _ := setupDocker(t)
	t.Setenv("DOCKER_SAYS_NOTHING", "create")
	f.want(1, []string{"docker", "run", "postgres"}, "create container")

	f.writeProject("nope: 1")
	f.want(1, []string{"docker", "run", "postgres"}, "nope")
	f.want(1, []string{"check", "db"}, "nope")
	f.want(1, []string{"show", "db"}, "nope")
	f.want(1, []string{"where", "db"}, "nope")
}
