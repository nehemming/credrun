package docker_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/nehemming/credrun/internal/docker"
)

func TestParse(t *testing.T) {
	for line, want := range map[string]struct {
		kind  docker.Kind
		image string
		start string
	}{
		"":                              {docker.Other, "", ""},
		"ps -a":                         {docker.Other, "", ""},
		"-v":                            {docker.Other, "", ""},
		"run":                           {docker.Other, "", ""},
		"run --help":                    {docker.Other, "", ""},
		"run postgres:17":               {docker.Run, "postgres:17", "start --attach ID"},
		"container run postgres":        {docker.Run, "postgres", "start --attach ID"},
		"run -it --rm alpine sh -c x":   {docker.Run, "alpine", "start --attach --interactive ID"},
		"run -d -p 1:2 db":              {docker.Run, "db", "start ID"},
		"run -dp 1:2 db":                {docker.Run, "db", "start ID"},
		"run -p1:2 --name x -e A=b db":  {docker.Run, "db", "start --attach ID"},
		"run --detach=false db":         {docker.Run, "db", "start --attach ID"},
		"run --detach --name=x db -d":   {docker.Run, "db", "start ID"},
		"run -u=1 -- db":                {docker.Run, "db", "start --attach ID"},
		"--context x -D run db":         {docker.Run, "db", "--context x -D start --attach ID"},
		"compose up -d":                 {docker.Compose, "", ""},
		"compose -f a.yaml -p x run db": {docker.Compose, "", ""},
		"compose down":                  {docker.Other, "", ""},
		"compose":                       {docker.Other, "", ""},
		"compose --file=b/c.yaml ps up": {docker.Other, "", ""},
	} {
		command, err := docker.Parse(strings.Fields(line))
		if err != nil || command.Kind != want.kind || command.Image != want.image {
			t.Errorf("%q: got %+v, %v", line, command, err)
		}

		if want.start != "" && strings.Join(command.StartArgs("ID"), " ") != want.start {
			t.Errorf("%q: got %q, want %q", line, command.StartArgs("ID"), want.start)
		}
	}

	for _, line := range []string{"run --sig-proxy=false db", "run --detach-keys x db"} {
		if _, err := docker.Parse(strings.Fields(line)); err == nil {
			t.Errorf("%q: no error", line)
		}
	}
}

func TestMatches(t *testing.T) {
	for _, test := range []struct {
		pattern, image string
		want           bool
	}{
		{"postgres", "postgres", true},
		{"postgres", "postgres:17", true},
		{"postgres", "docker.io/library/postgres:17@sha256:ab", true},
		{"postgres", "index.docker.io/library/postgres", true},
		{"postgres:17", "postgres:17", true},
		{"postgres:17", "postgres:16", false},
		{"postgres:17", "postgres", false},
		{"postgres", "evil/postgres", false},
		{"postgres", "postgres2", false},
		{"me/app", "docker.io/me/app:1", true},
		{"localhost:5000/app", "localhost:5000/app:1", true},
		{"localhost/app", "localhost/app", true},
		{"ghcr.io/me/app", "me/app", false},
	} {
		if got := docker.Matches(test.pattern, test.image); got != test.want {
			t.Errorf("%s for %s: got %v", test.pattern, test.image, got)
		}
	}
}

func TestComposeDirectory(t *testing.T) {
	root := docker.RealPath(t.TempDir())
	inner := filepath.Join(root, "a", "b")

	if err := os.MkdirAll(inner, 0o700); err != nil {
		t.Fatal(err)
	}

	t.Setenv("COMPOSE_FILE", "")
	t.Chdir(inner)

	find := func(args ...string) string {
		command, err := docker.Parse(append([]string{"compose"}, args...))
		if err != nil {
			t.Fatal(err)
		}

		dir, err := command.ComposeDirectory()
		if err != nil {
			t.Fatal(err)
		}

		return dir
	}

	if dir := find("up"); dir != "" {
		t.Skip("there is a Compose file above the temporary directory:", dir)
	}

	if err := os.WriteFile(filepath.Join(root, "compose.yaml"), nil, 0o600); err != nil {
		t.Fatal(err)
	}

	got := []string{find("up"), find("-f", filepath.Join("..", "x.yaml"), "-f", "y.yaml", "up")}

	t.Setenv("COMPOSE_FILE", filepath.Join(root, "none", "c.yaml"))

	got = append(got, find("up"))

	if want := []string{root, filepath.Join(root, "a"), filepath.Join(root, "none")}; !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}
