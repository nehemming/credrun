package docker

import (
	"archive/tar"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// Client runs the docker program at Path.
type Client struct {
	Path   string
	Stderr io.Writer
}

var errOutput = errors.New("docker gave an answer that credrun does not understand")

// Create makes the container of a docker run command, without starting it, and returns its ID.
// The env values are not secret: Docker shows them to anyone who can inspect the container.
func (c Client) Create(ctx context.Context, command Command, env map[string]string) (string, error) {
	args := make([]string, 0, 1+2*len(env)+len(command.create))
	args = append(args, "create")

	for _, name := range slices.Sorted(maps.Keys(env)) {
		args = append(args, "--env", name+"="+env[name])
	}

	output, err := c.output(ctx, nil, command.Global, append(args, command.create...))
	if err != nil {
		return "", fmt.Errorf("create container: %w", err)
	}

	lines := strings.Fields(string(output))
	if len(lines) == 0 {
		return "", fmt.Errorf("create container: %w", errOutput)
	}

	return lines[len(lines)-1], nil
}

// Copy puts secrets in a container that has not started, as files in /run/secrets. It sends
// them through a pipe, so they are never in a file or on a command line of this computer.
func (c Client) Copy(ctx context.Context, command Command, id string, secrets map[string]string) error {
	const directoryMode, fileMode = 0o755, 0o444 // the program in the container can be any user

	var archive bytes.Buffer

	writer := tar.NewWriter(&archive)
	now := time.Now()
	headers := make([]tar.Header, 0, 1+len(secrets))
	headers = append(headers, tar.Header{Typeflag: tar.TypeDir, Name: "run/secrets/", Mode: directoryMode, ModTime: now})

	for _, name := range slices.Sorted(maps.Keys(secrets)) {
		headers = append(headers, tar.Header{
			Typeflag: tar.TypeReg, Name: "run/secrets/" + name, Mode: fileMode, Size: int64(len(secrets[name])), ModTime: now,
		})
	}

	for _, header := range headers {
		// Writing to memory cannot fail, and Close reports any mistake in the headers.
		_ = writer.WriteHeader(&header)
		_, _ = io.WriteString(writer, secrets[strings.TrimPrefix(header.Name, "run/secrets/")])
	}

	if err := writer.Close(); err != nil {
		return fmt.Errorf("pack secrets: %w", err)
	}

	if _, err := c.output(ctx, &archive, command.Global, []string{"cp", "-", id + ":/"}); err != nil {
		return fmt.Errorf("copy secrets into the container: %w", err)
	}

	return nil
}

// Remove deletes a container that credrun made and could not finish.
func (c Client) Remove(ctx context.Context, command Command, id string) error {
	if _, err := c.output(ctx, nil, command.Global, []string{"rm", id}); err != nil {
		return fmt.Errorf("delete the unfinished container %s: %w", id, err)
	}

	return nil
}

// StartArgs returns the arguments that start a container in the way that docker run does.
func (c Command) StartArgs(id string) []string {
	args := append(slices.Clone(c.Global), "start")

	if !c.detached {
		args = append(args, "--attach")

		if c.interactive {
			args = append(args, "--interactive")
		}
	}

	return append(args, id)
}

// Variables returns the environment variables that a Compose file takes its secrets from, by
// the name of the secret.
func (c Client) Variables(ctx context.Context, command Command) (map[string]string, error) {
	args := append(append([]string{"compose"}, command.compose...), "config", "--format", "json")

	output, err := c.output(ctx, nil, command.Global, args)
	if err != nil {
		return nil, fmt.Errorf("read the Compose file: %w", err)
	}

	var project struct {
		Secrets map[string]struct {
			Environment string `json:"environment"`
		} `json:"secrets"`
	}

	if json.Unmarshal(output, &project) != nil { // its error could quote a value
		return nil, fmt.Errorf("read the Compose file: %w", errOutput)
	}

	variables := map[string]string{}

	for name, secret := range project.Secrets {
		if secret.Environment != "" {
			variables[name] = secret.Environment
		}
	}

	return variables, nil
}

func (c Client) output(ctx context.Context, input io.Reader, global, args []string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, c.Path, append(slices.Clone(global), args...)...) //nolint:gosec // the user's own docker
	cmd.Stdin = input
	cmd.Stderr = c.Stderr

	output, err := cmd.Output()
	if ctx.Err() != nil {
		return nil, context.Cause(ctx) //nolint:wrapcheck // the caller sees its own cause
	}

	if err != nil {
		return nil, fmt.Errorf("docker %s: %w", args[0], err)
	}

	return output, nil
}

// ComposeDirectory returns the directory of the Compose file that a command uses, without
// symbolic links. It looks where docker compose does. The result is "" if there is none.
func (c Command) ComposeDirectory() (string, error) {
	files := c.Files
	if len(files) == 0 {
		files = filepath.SplitList(os.Getenv("COMPOSE_FILE"))
	}

	if len(files) > 0 {
		path, err := filepath.Abs(files[0])
		if err != nil {
			return "", fmt.Errorf("find the Compose file: %w", err)
		}

		return RealPath(filepath.Dir(path)), nil
	}

	dir, err := os.Getwd()
	if err != nil {
		return "", fmt.Errorf("find current directory: %w", err)
	}

	for {
		for _, name := range []string{"compose.yaml", "compose.yml", "docker-compose.yml", "docker-compose.yaml"} {
			if _, err := os.Stat(filepath.Join(dir, name)); err == nil {
				return RealPath(dir), nil
			}
		}

		if filepath.Dir(dir) == dir {
			return "", nil
		}

		dir = filepath.Dir(dir)
	}
}

// RealPath returns a path without symbolic links, or the path itself if it does not exist.
func RealPath(path string) string {
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		return resolved
	}

	return path
}
