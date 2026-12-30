// Package cli implements the credrun command line.
package cli

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/nehemming/credrun/internal/interrupt"
	"github.com/nehemming/credrun/internal/launch"
	"github.com/nehemming/credrun/internal/settings"
)

const (
	exitFailure = 1
	exitUsage   = 2
	// exitTimeout is what the command timeout uses.
	exitTimeout = 124
	// exitSignal is what shells add to a signal number to make an exit code.
	exitSignal = 128
)

var (
	// ErrUsage reports a mistake on the command line.
	ErrUsage = errors.New("usage")
	// ErrCheck reports that some secrets could not be read.
	ErrCheck = errors.New("some secrets could not be read")
	// ErrTimeout reports that there was no answer in the time that --timeout allows.
	ErrTimeout = errors.New("no answer in time")
)

// App is the credrun program.
type App struct {
	Stdin   io.Reader
	Stdout  io.Writer
	Stderr  io.Writer
	Exec    launch.Exec
	Version string
	Commit  string
	// Official says that this copy was built for a release, so it has to match that.
	Official bool
	// Releases is the address of the published releases.
	Releases string

	input *bufio.Reader
	args  []string
	// filesDir is where to put a program's files, if another credrun will delete them.
	filesDir string
	// inspect is given the options of a command, which then ends.
	inspect func(flags *flag.FlagSet)
}

// FilesCommand is the argument that makes credrun prepare and become a program with
// files. Another credrun process, which holds no secrets, waits for it to end and deletes
// the files. The directory for the files follows, and then the user's own arguments.
const FilesCommand = "__with-files"

// options are the settings that several commands share.
type options struct {
	config  string
	env     string
	profile string
	// timeout is how long to wait for secrets and for the user, or 0.
	timeout time.Duration
}

// limit makes work stop when the user presses Ctrl-C, or when the time for it is over. The caller
// must call stop when the work is done.
func (o options) limit(parent context.Context) (ctx context.Context, stop func()) {
	ctx, release := interrupt.Context(parent)
	if o.timeout == 0 {
		return ctx, release
	}

	ctx, cancel := context.WithTimeoutCause(ctx, o.timeout, fmt.Errorf("%w: stopped after %s", ErrTimeout, o.timeout))

	return ctx, func() {
		cancel()
		release()
	}
}

// cancellable makes a command stop when the user presses Ctrl-C, or when the time for it is over. The commands that start
// another program do without it, because Ctrl-C is then for that program.
func cancellable(run action) action {
	return func(a *App, ctx context.Context, opts options, args []string) (int, error) {
		ctx, stop := opts.limit(ctx)
		defer stop()

		code, err := run(a, ctx, opts, args)
		if err != nil && ctx.Err() != nil {
			err = context.Cause(ctx)
		}

		return code, err //nolint:wrapcheck // Run looks for this cause
	}
}

// Run runs credrun with command line arguments and returns its exit code.
func (a *App) Run(ctx context.Context, args []string) int {
	a.input = bufio.NewReader(a.Stdin)

	if len(args) > 1 && args[0] == FilesCommand {
		a.filesDir, args = args[1], args[2:]
	}

	a.args = args
	code, err := a.dispatch(ctx, args)

	var canceled *interrupt.Error

	switch {
	case err == nil:
		return code
	case errors.Is(err, flag.ErrHelp):
		return 0
	case errors.As(err, &canceled):
		a.report(err)

		return exitSignal + int(canceled.Signal)
	case errors.Is(err, ErrTimeout):
		a.report(err)

		return exitTimeout
	case errors.Is(err, ErrUsage):
		a.report(err)

		return exitUsage
	default:
		a.report(err)

		return exitFailure
	}
}

func (a *App) dispatch(ctx context.Context, args []string) (int, error) {
	var (
		opts    options
		version bool
	)

	// This reads no secrets and starts nothing, so it needs no check of the release, which would make
	// the Tab key slow.
	if len(args) > 0 && args[0] == completeCommand {
		a.complete(ctx, args[1:])

		return 0, nil
	}

	args, _, err := readOptions(globalFlags(&opts, &version), args)
	if errors.Is(err, flag.ErrHelp) {
		a.print(usage())

		return 0, nil
	} else if err != nil {
		return 0, fmt.Errorf("%w: %w (see credrun --help)", ErrUsage, err)
	}

	if version {
		a.print("credrun " + a.Version + "\n")

		return 0, nil
	}

	if len(args) == 0 {
		return 0, fmt.Errorf("%w: name a program to run, or start with: credrun init (see credrun --help)", ErrUsage)
	}

	if opts.config == "" {
		path, err := settings.Path()
		if err != nil {
			return 0, err
		}

		opts.config = path
	}

	// These two still work in a copy that is wrong, to find out what it is. A credrun that
	// was started by another has been checked by that one.
	name := args[0]
	if name != "version" && name != "verify" && a.filesDir == "" {
		if err := a.requireRelease(ctx); err != nil {
			return 0, err
		}
	}

	// A profile is only for running programs, so a name that follows one is a program.
	if next, found := find(commands(), name); found && (opts.profile == "" || name == "run") {
		return next.start(a, ctx, opts, args[1:])
	}

	return a.launch(ctx, opts, args)
}

// print writes to standard output. A failed write has nowhere to be reported.
func (a *App) print(text string) {
	_, _ = io.WriteString(a.Stdout, text)
}

func (a *App) report(err error) {
	a.warn("credrun: " + err.Error())
}

// warn writes a line to standard error. The text can quote files that the user has not
// approved, so it makes any terminal commands in them harmless.
func (a *App) warn(text string) {
	_, _ = io.WriteString(a.Stderr, printable(text)+"\n")
}

// printable replaces characters that could control a terminal, except new lines.
func printable(text string) string {
	var clean strings.Builder

	for _, r := range text {
		if r == '\n' || unicode.IsPrint(r) {
			clean.WriteRune(r)
		} else {
			clean.WriteString(strings.Trim(strconv.QuoteRuneToASCII(r), "'"))
		}
	}

	return clean.String()
}
