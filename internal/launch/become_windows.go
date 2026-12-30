package launch

import (
	"os"
	"os/exec"
	"os/signal"
)

// Become runs another program and then ends this process with its exit code. It is an
// [Exec]. Windows cannot turn one process into another, so this one has to wait.
func Become(path string, args, env []string) error {
	// Windows sends Ctrl-C to the program as well, which decides what it means.
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, os.Interrupt)

	code, err := wait(&exec.Cmd{
		Path: path, Args: args, Env: env, Stdin: os.Stdin, Stdout: os.Stdout, Stderr: os.Stderr,
	}, signals)
	if err != nil {
		return err
	}

	os.Exit(code)

	return nil
}
