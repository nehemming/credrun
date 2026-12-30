package cli

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"

	"github.com/nehemming/credrun"
	"github.com/nehemming/credrun/internal/coredump"
	"github.com/nehemming/credrun/internal/launch"
	"github.com/nehemming/credrun/internal/settings"
)

func (a *App) run(ctx context.Context, opts options, args []string) (int, error) {
	flags := newFlags("run")
	envFlag(flags, &opts)
	timeoutFlag(flags, &opts)
	flags.StringVar(&opts.profile, "profile", opts.profile, "use the settings of another `program`")

	const synopsis = "run [--env NAME] [--profile NAME] [--timeout TIME] PROGRAM [ARGUMENTS]"

	// What follows the program's name is for the program, even if it looks like an option.
	args, _, err := a.parseOptions(flags, args, synopsis)
	if err != nil {
		return 0, err
	}

	if len(args) == 0 {
		return 0, fmt.Errorf("%w: credrun %s", ErrUsage, synopsis)
	}

	return a.launch(ctx, opts, args)
}

// launch runs the program args[0] with the secrets it needs.
func (a *App) launch(ctx context.Context, opts options, args []string) (int, error) {
	if args[0] == dockerProgram {
		cfg, err := settings.Load(opts.config)
		if err != nil {
			return 0, err
		}

		// Someone can still set up docker as a program, to give docker itself a variable.
		_, err = settings.Program(cfg, cmp.Or(opts.profile, dockerProgram), true)
		if errors.Is(err, settings.ErrNoProgram) {
			return a.launchDocker(ctx, cfg, opts, args)
		}
	}

	client, err := opts.open()
	if err != nil {
		return 0, err
	}

	program, err := client.Program(cmp.Or(opts.profile, args[0]))
	if err != nil {
		return 0, fmt.Errorf("find settings: %w", err)
	}

	// With a profile, the user has said which program to start.
	if opts.profile == "" && len(program.Run) > 0 {
		args = append(slices.Clone(program.Run), args[1:]...)
	}

	// Look for the program first, so that a typing mistake does not unlock anything.
	path, err := exec.LookPath(args[0])
	if err != nil {
		return 0, fmt.Errorf("find program: %w", err)
	}

	if a.filesDir == "" && slices.ContainsFunc(program.Variables, func(v credrun.Variable) bool { return v.File != "" }) {
		return a.supervise()
	}

	allowCoreDump := coredump.Forbid()

	secrets, err := readOrCancel(ctx, client, opts, program.Name)
	if err != nil {
		return 0, err
	}

	start, err := prepare(ctx, program, secrets)
	if err != nil {
		return 0, err
	}

	start.Path, start.Args = path, args

	if err := launch.Replace(start, a.filesDir, func(path string, args, env []string) error {
		allowCoreDump()

		return a.Exec(path, args, env)
	}); err != nil {
		return 0, fmt.Errorf("launch: %w", err)
	}

	return 0, nil
}

// supervise runs credrun again with the same arguments, to read the secrets, write the
// files and become the program. This process waits, and then deletes the files.
func (a *App) supervise() (int, error) {
	self, err := os.Executable()
	if err != nil {
		return 0, fmt.Errorf("find credrun: %w", err)
	}

	code, err := launch.Supervise(func(dir string) *exec.Cmd {
		cmd := exec.Command(self, append([]string{FilesCommand, dir}, a.args...)...) //nolint:gosec,noctx // this same program, which handles signals itself
		cmd.Stdin, cmd.Stdout, cmd.Stderr = a.Stdin, a.Stdout, a.Stderr

		return cmd
	})
	if err != nil {
		return 0, fmt.Errorf("launch: %w", err)
	}

	return code, nil
}

// readOrCancel reads a program's secrets, but stops when the user presses Ctrl-C, or when the time
// for it is over. When it returns, signals have their usual effect again, ready for the program to start.
func readOrCancel(ctx context.Context, client *credrun.Client, opts options, name string) (*credrun.Secrets, error) {
	ctx, stop := opts.limit(ctx)
	defer stop()

	secrets, err := client.Read(ctx, name)
	if ctx.Err() != nil {
		return nil, context.Cause(ctx) //nolint:wrapcheck // Run looks for this cause
	}

	return secrets, err
}

// prepare puts a program's values in its variables and files.
func prepare(ctx context.Context, program credrun.Program, secrets *credrun.Secrets) (launch.Program, error) {
	start := launch.Program{Env: map[string]string{}}

	for _, variable := range program.Variables {
		value, err := secrets.Get(ctx, variable.Name)
		if err != nil {
			return launch.Program{}, fmt.Errorf("the configuration has changed: %w", err)
		}

		if variable.File == "" {
			start.Env[variable.Name] = value.Reveal()

			continue
		}

		start.Files = append(start.Files, launch.File{
			Variable: variable.Name, Name: variable.File, Content: value.Reveal(),
		})
	}

	return start, nil
}

// open reads the configuration for a command that uses secrets.
func (o options) open() (*credrun.Client, error) {
	return credrun.Open(credrun.Options{Config: o.config, Environment: o.env, Project: true})
}
