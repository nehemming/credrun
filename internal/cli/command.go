package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// reference is where every command is described in full.
const reference = "https://github.com/nehemming/credrun/blob/main/docs/commands.md"

type action func(a *App, ctx context.Context, opts options, args []string) (int, error)

// command is one of credrun's commands. The help and the completion are made from these.
type command struct {
	name string
	// args is a short form of its arguments, for the list of commands.
	args  string
	about string
	run   action
	// parts are the commands of a group, such as "credrun provider ls". A group has no run.
	parts []command
	// suggest completes an argument, and many says that there can be more than one.
	suggest func(c *completer) completion
	many    bool
	// examples returns lines that the help of the command ends with.
	examples func() string
}

// commands returns every command, in the order in which the help lists them.
func commands() []command {
	return []command{
		{name: "init", about: "create the configuration file, with no password manager enabled", run: (*App).setup},
		{name: "provider", about: "set up the password managers that you use", parts: providerCommands()},
		{name: "secret", about: "name the secrets that you use", parts: []command{{
			name: "add", args: "NAME --ref ADDRESS", about: "name a secret, and say where it is kept", run: (*App).addSecret,
			examples: secretExamples,
		}}},
		{
			name: "add", args: "NAME --secret VARIABLE=SECRET --var VARIABLE=VALUE",
			about: "give a program secrets, and values that are not secret", run: (*App).add, suggest: (*completer).programs,
		},
		{name: "container", about: "set up Docker containers", parts: []command{{
			name: "add", args: "NAME --image IMAGE --secret FILE=SECRET", about: "give a Docker container secrets",
			run: (*App).addContainer, suggest: (*completer).containers,
		}}},
		{
			name: "run", args: "PROGRAM", about: "run a program, even if its name is also a command listed here",
			run: (*App).run, suggest: (*completer).programs, many: true,
		},
		{name: "ls", about: "list the configured programs and the secrets they use", run: (*App).list},
		{
			name: "show", args: "NAME", about: "show what a program is given, without secret values",
			run: (*App).show, suggest: (*completer).configured,
		},
		{
			name: "check", args: "[NAME...]", about: "check that secrets can be read, without showing them",
			run: cancellable((*App).check), suggest: (*completer).configured, many: true,
		},
		{
			name: "where", args: "TEXT", about: "list the programs that use a secret or an item",
			run: (*App).where, suggest: (*completer).secrets,
		},
		{name: "edit", args: "[EDITOR]", about: "open the configuration file in an editor", run: (*App).edit},
		{name: "config", about: "find the configuration file", parts: []command{
			{name: "location", about: "print the path of the configuration file", run: (*App).configLocation},
			{name: "show", about: "print the configuration file", run: (*App).configShow},
		}},
		{
			name: "cookbook", args: "[PROVIDER]", about: "show the commands to add a secret, for each password manager",
			run: (*App).cookbook, suggest: (*completer).providersAndTypes,
		},
		{
			name: "scan", args: "PATH...", about: "find secrets in scripts and .env files, without showing them",
			run: cancellable((*App).scan), suggest: (*completer).files, many: true,
		},
		{
			name: "import", args: "FILE", about: "store the values of a .env file as a new item",
			run: cancellable((*App).importFile), suggest: (*completer).files,
		},
		{name: "trust", about: "approve the project file for the current directory", run: cancellable((*App).trust)},
		{
			name: "aliases", args: "SHELL", about: "print aliases that make programs run through credrun",
			run: (*App).aliases, suggest: (*completer).aliasShells,
		},
		{
			name: "completion", args: "SHELL", about: "print or install completion for the Tab key",
			run: (*App).completion, suggest: (*completer).shells,
		},
		{name: "version", about: "print the version, commit and checksum of this copy", run: (*App).version},
		{name: "verify", about: "compare this copy with its release on GitHub", run: cancellable((*App).verify)},
		{
			name: "help", args: "[COMMAND]", about: "describe a command, or list them all",
			run: (*App).help, suggest: (*completer).commandNames, many: true,
		},
	}
}

func find(from []command, name string) (command, bool) {
	for _, next := range from {
		if next.name == name {
			return next, true
		}
	}

	return command{}, false
}

// start runs a command, or the part of a group that the arguments name.
func (c command) start(a *App, ctx context.Context, opts options, args []string) (int, error) {
	if len(c.parts) == 0 {
		return c.run(a, ctx, opts, args)
	}

	if len(args) > 0 {
		if part, found := find(c.parts, args[0]); found {
			return part.start(a, ctx, opts, args[1:])
		}

		if isHelp(args[0]) {
			a.print("Usage: credrun " + c.name + " COMMAND\n\n" + sentence(c.about) + "\n\nCommands:\n" +
				listCommands(c.parts, "") + "\nMore: " + reference + "\n")

			return 0, nil
		}
	}

	names := make([]string, len(c.parts))
	for i, part := range c.parts {
		names[i] = part.name
	}

	return 0, fmt.Errorf("%w: credrun %s %s", ErrUsage, c.name, strings.Join(names, "|"))
}

// help describes a command in the same way as its option --help.
func (a *App) help(ctx context.Context, opts options, args []string) (int, error) {
	args, err := a.parse(newFlags("help"), args, "help [COMMAND]", 0, -1)
	if err != nil {
		return 0, err
	}

	if len(args) == 0 {
		a.print(usage())

		return 0, nil
	}

	group := commands()

	for i, name := range args {
		found, ok := find(group, name)
		if !ok {
			return 0, fmt.Errorf("%w: credrun has no command %q (see credrun --help)", ErrUsage, strings.Join(args, " "))
		}

		if group = found.parts; i == len(args)-1 {
			return found.start(a, ctx, opts, []string{"--help"})
		}
	}

	return 0, nil
}

// usage is the help for credrun itself.
func usage() string {
	return `credrun runs a program with secrets from your password manager.

Usage:
  credrun [OPTIONS] PROGRAM [ARGUMENTS]
  credrun COMMAND

Commands:
` + listCommands(commands(), "") + `
Options:
` + listOptions(globalFlags(&options{}, new(bool))) + `
"credrun help COMMAND" describes a command. In full: ` + reference + `
`
}

// listCommands has the commands of a group in place of the group.
func listCommands(from []command, group string) string {
	var text strings.Builder

	for _, next := range from {
		if len(next.parts) > 0 {
			text.WriteString(listCommands(next.parts, next.name+" "))
		} else {
			text.WriteString(entry(strings.TrimSpace(group+next.name+" "+next.args), next.about))
		}
	}

	return text.String()
}

func listOptions(flags *flag.FlagSet) string {
	var text strings.Builder

	flags.VisitAll(func(option *flag.Flag) {
		value, about := flag.UnquoteUsage(option)
		text.WriteString(entry(strings.TrimSpace(optionName(option)+" "+strings.ToUpper(value)), about))
	})

	return text.String()
}

// entry is a line of help. The text goes below a name that is too long to have it beside it.
func entry(name, about string) string {
	const width = 18

	if len(name) > width {
		return fmt.Sprintf("  %s\n  %*s  %s\n", name, width, "", about)
	}

	return fmt.Sprintf("  %-*s  %s\n", width, name, about)
}

func sentence(text string) string {
	return strings.ToUpper(text[:1]) + text[1:] + "."
}

// describe is the help for one command, whose name is that of its options.
func (a *App) describe(flags *flag.FlagSet, synopsis string) {
	text := "Usage: credrun " + synopsis + "\n"
	group := commands()
	examples := ""

	for name := range strings.FieldsSeq(flags.Name()) {
		found, _ := find(group, name)
		if group = found.parts; found.run != nil {
			text += "\n" + sentence(found.about) + "\n"

			if found.examples != nil {
				examples = "\nExamples:\n" + found.examples()
			}
		}
	}

	if options := listOptions(flags); options != "" {
		text += "\nOptions:\n" + options
	}

	a.print(text + examples + "\nMore: " + reference + "#credrun-" + strings.ReplaceAll(flags.Name(), " ", "-") + "\n")
}

// parse reads a command's own options and checks how many arguments there are. The options can be
// before the arguments, after them, or both. A maximum below zero means there is no limit.
func (a *App) parse(flags *flag.FlagSet, args []string, synopsis string, minimum, maximum int) ([]string, error) {
	var found []string

	for {
		rest, ended, err := a.parseOptions(flags, args, synopsis)
		if err != nil {
			return nil, err
		}

		// Everything that follows "--" is an argument.
		if ended {
			found = append(found, rest...)

			break
		}

		if len(rest) == 0 {
			break
		}

		found, args = append(found, rest[0]), rest[1:]
	}

	// What is left over could be a secret, so this does not show it.
	if len(found) < minimum || (maximum >= 0 && len(found) > maximum) {
		return nil, fmt.Errorf("%w: credrun %s", ErrUsage, synopsis)
	}

	return found, nil
}

// parseOptions reads options up to the first argument, and returns what follows them. Ended says
// that there can be no more options in that.
func (a *App) parseOptions(flags *flag.FlagSet, args []string, synopsis string) (rest []string, ended bool, err error) {
	if a.inspect != nil {
		a.inspect(flags)

		return nil, false, flag.ErrHelp
	}

	rest, ended, err = readOptions(flags, args)
	if errors.Is(err, flag.ErrHelp) {
		a.describe(flags, synopsis)

		return nil, false, flag.ErrHelp
	} else if err != nil {
		return nil, false, fmt.Errorf("%w: %w (see credrun %s --help)", ErrUsage, err, flags.Name())
	}

	return rest, ended, nil
}

// flagsOf returns the options of a command. Every command starts by reading them, so this runs it
// only up to there.
func (a *App) flagsOf(ctx context.Context, c command) *flag.FlagSet {
	var found *flag.FlagSet

	stopped := *a
	stopped.inspect = func(flags *flag.FlagSet) { found = flags }

	_, _ = c.run(&stopped, ctx, options{}, nil) // always stops, with flag.ErrHelp

	return found
}

func globalFlags(opts *options, version *bool) *flag.FlagSet {
	flags := newFlags("credrun")
	envFlag(flags, opts)
	flags.StringVar(&opts.profile, "profile", "", "use the settings of another program or container, by its `name`")
	flags.StringVar(&opts.config, "config", "", "the configuration `file` (default $CREDRUN_CONFIG, or ~/.config/credrun/config.yaml)")
	timeoutFlag(flags, opts)
	flags.BoolVar(version, "version", false, "print the version")

	return flags
}

func newFlags(name string) *flag.FlagSet {
	return flag.NewFlagSet(name, flag.ContinueOnError)
}

func envFlag(flags *flag.FlagSet, opts *options) {
	flags.StringVar(&opts.env, "env", opts.env, "the `environment` to use, for secrets that have several")
}

var errTime = errors.New("needs a time, such as 30s or 2m")

func timeoutFlag(flags *flag.FlagSet, opts *options) {
	flags.Func("timeout", "the `time` to wait for secrets, or for an answer, such as 30s or 2m", func(text string) error {
		// Like the command timeout, a number alone is in seconds.
		if _, err := strconv.ParseUint(text, 10, 32); err == nil {
			text += "s"
		}

		limit, err := time.ParseDuration(text)
		if err != nil || limit <= 0 {
			return errTime
		}

		opts.timeout = limit

		return nil
	})
}
