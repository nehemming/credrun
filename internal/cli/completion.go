package cli

import (
	"cmp"
	"context"
	"embed"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"

	"github.com/nehemming/credrun/internal/config"
	"github.com/nehemming/credrun/internal/drivers"
	"github.com/nehemming/credrun/internal/settings"
)

// completeCommand is what the scripts run when the user presses Tab. Its arguments are the words
// after "credrun", up to the cursor. The last one can be empty, and has a colon before it, because
// some shells leave out an empty argument.
//
// The first line of the answer says what can follow:
//
//	words        the words on the next lines, each with a tab and a description
//	parts        the same, but the user has more to add to the word
//	files        a file
//	directories  a directory
//	command N    whatever suits the command that begins after N words, with credrun as the first
const completeCommand = "__complete"

const (
	kindWords       = "words"
	kindParts       = "parts"
	kindFiles       = "files"
	kindDirectories = "directories"
	kindCommand     = "command"
)

//go:embed completion
var scripts embed.FS

// shellNames are the shells that credrun has a script for.
func shellNames() []string { return []string{"bash", "fish", "powershell", "zsh"} }

// completion prints the script for a shell, or makes the shell load it.
func (a *App) completion(_ context.Context, _ options, args []string) (int, error) {
	var install bool

	flags := newFlags("completion")
	flags.BoolVar(&install, "install", false, "add a line to the shell's startup file, instead of printing the script")

	args, err := a.parse(flags, args, "completion bash|fish|powershell|zsh [--install]", 1, 1)
	if err != nil {
		return 0, err
	}

	if !slices.Contains(shellNames(), args[0]) {
		return 0, fmt.Errorf("%w: completion supports %s, not %q", ErrUsage, strings.Join(shellNames(), ", "), args[0])
	}

	if install {
		return 0, installCompletion(args[0])
	}

	script, err := scripts.ReadFile("completion/" + args[0])
	if err != nil {
		return 0, fmt.Errorf("read script: %w", err)
	}

	a.print(string(script))

	return 0, nil
}

// installCompletion adds a line to a file that the shell reads. The line asks credrun for the
// script, so that it is always the one for the installed version.
func installCompletion(shell string) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return fmt.Errorf("find home directory: %w", err)
	}

	var path, line string

	switch shell {
	case "bash":
		path = filepath.Join(home, bashStartup(home))
		line = `if command -v credrun >/dev/null; then eval "$(credrun completion bash)"; fi`
	case "zsh":
		path = filepath.Join(cmp.Or(os.Getenv("ZDOTDIR"), home), ".zshrc")
		line = `if command -v credrun >/dev/null; then eval "$(credrun completion zsh)"; fi`
	case "fish":
		path = filepath.Join(cmp.Or(os.Getenv("XDG_CONFIG_HOME"), filepath.Join(home, ".config")), "fish", "completions", "credrun.fish")
		line = `if command -q credrun; credrun completion fish | source; end`
	default:
		return fmt.Errorf("%w: --install does not support %s. Add this to the file that $PROFILE names: "+
			"credrun completion powershell | Out-String | Invoke-Expression", ErrUsage, shell)
	}

	if err := appendLine(path, line); err != nil {
		return fmt.Errorf("install completion: %w", err)
	}

	return nil
}

// bashStartup returns the file that bash reads in a new terminal. On macOS a terminal starts a login
// shell, which reads only the first of its files that exists.
func bashStartup(home string) string {
	if runtime.GOOS != "darwin" {
		return ".bashrc"
	}

	names := []string{".bash_profile", ".bash_login", ".profile"}
	for _, name := range names {
		if _, err := os.Stat(filepath.Join(home, name)); err == nil {
			return name
		}
	}

	return names[0]
}

// appendLine adds a line to a file, unless the file has it. It does not replace the file, which could
// be a link to somewhere else.
func appendLine(path, line string) error {
	const (
		private  = 0o700
		readable = 0o644
	)

	data, err := os.ReadFile(path) //nolint:gosec // the user's own startup file
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("read startup file: %w", err)
	}

	if slices.Contains(strings.Split(string(data), "\n"), line) {
		return nil
	}

	if len(data) > 0 && !strings.HasSuffix(string(data), "\n") {
		line = "\n" + line
	}

	if err = os.MkdirAll(filepath.Dir(path), private); err != nil { //nolint:gosec // the user's own directory
		return fmt.Errorf("make directory: %w", err)
	}

	file, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, readable) //nolint:gosec // it holds no secret, and others can read such files
	if err != nil {
		return fmt.Errorf("open startup file: %w", err)
	}

	_, err = file.WriteString(line + "\n")
	if err = errors.Join(err, file.Close()); err != nil {
		return fmt.Errorf("write startup file: %w", err)
	}

	return nil
}

// complete answers a script. It never fails, and never asks a password manager.
func (a *App) complete(ctx context.Context, words []string) {
	if len(words) == 0 {
		return
	}

	last := len(words) - 1
	c := &completer{app: a, ctx: ctx, current: strings.TrimPrefix(words[last], ":")}
	answer := c.complete(words[:last])

	a.print(answer.kind + "\n")

	for _, next := range answer.words {
		// A name can come from a project file. This leaves out any that a shell could take for more
		// than a word.
		if strings.HasPrefix(next.text, c.current) && plainWord.MatchString(next.text) {
			a.print(next.text + "\t" + strings.ReplaceAll(printable(next.about), "\n", " ") + "\n")
		}
	}
}

var plainWord = regexp.MustCompile(`^[\pL\pN_./:@%+,=-]+$`)

// completion is what can follow the words so far.
type completion struct {
	kind  string
	words []word
}

type word struct{ text, about string }

func wordsOf(names []string) completion {
	found := completion{kind: kindWords}
	for _, name := range names {
		found.words = append(found.words, word{text: name})
	}

	return found
}

// completer works out what can follow. Linters dislike a context in a struct, but this one lives
// only as long as one call.
type completer struct {
	app *App
	ctx context.Context //nolint:containedctx // see above
	// current is the word at the cursor, as far as it is written.
	current string
	cfg     *config.Config
	// command is the name of the command that the words belong to.
	command string
	// before are the words that a command has already, without the options.
	before scanned
}

func (c *completer) complete(words []string) completion {
	var opts options

	flags := globalFlags(&opts, new(bool))
	global := scanWords(flags, words, false)
	c.load(global.options["config"])

	if found, isOption := c.option(flags, global); isOption {
		return found
	}

	// Everything from the program's name onward is for that program's own completion.
	program := completion{kind: fmt.Sprintf("%s %d", kindCommand, 1+len(words)-len(global.args))}
	_, profile := global.options["profile"]

	if len(global.args) == 0 {
		if profile {
			return program
		}

		return c.beginning()
	}

	name, args := global.args[0], global.args[1:]

	next, found := find(commands(), name)
	if !found || (profile && name != "run") {
		return program
	}

	for len(next.parts) > 0 {
		if len(args) == 0 {
			return listed(next.parts)
		}

		if next, found = find(next.parts, args[0]); !found {
			return completion{kind: kindWords}
		}

		args = args[1:]
	}

	return c.arguments(next, args, len(words))
}

// arguments completes the options and arguments of a command.
func (c *completer) arguments(next command, args []string, total int) completion {
	isRun := next.name == "run"
	flags := c.app.flagsOf(c.ctx, next)
	c.command = next.name
	c.before = scanWords(flags, args, !isRun)

	if found, isOption := c.option(flags, c.before); isOption {
		return found
	}

	if isRun && len(c.before.args) > 0 {
		return completion{kind: fmt.Sprintf("%s %d", kindCommand, 1+total-len(c.before.args))}
	}

	if next.suggest == nil || (len(c.before.args) > 0 && !next.many) {
		return completion{kind: kindWords}
	}

	return next.suggest(c)
}

// scanned is what readOptions would make of some words.
type scanned struct {
	options map[string]string
	args    []string
	// waiting is an option that still needs its value.
	waiting *flag.Flag
	// ended says that there can be no more options.
	ended bool
}

// scanWords reads words without setting anything. If options can be mixed with arguments, it does not
// stop at the first argument.
func scanWords(flags *flag.FlagSet, words []string, mixed bool) scanned {
	found := scanned{options: map[string]string{}}

	for i := 0; i < len(words); i++ {
		isArgument := !isOption(words[i])

		switch {
		case words[i] == "--":
			found.args = append(found.args, words[i+1:]...)
			found.ended = true

			return found
		case isArgument && !mixed:
			found.args = append(found.args, words[i:]...)
			found.ended = true

			return found
		case isArgument:
			found.args = append(found.args, words[i])

			continue
		}

		// A mistake is for the command to report, when it runs.
		options, _ := splitOption(flags, words[i])

		for _, next := range options {
			if next.needsValue() {
				if i++; i == len(words) {
					found.waiting = next.option

					return found
				}

				next.value = words[i]
			}

			found.options[next.option.Name] = next.value
		}
	}

	return found
}

// option completes the name or the value of an option, if there is one at the cursor.
func (c *completer) option(flags *flag.FlagSet, before scanned) (found completion, isOption bool) {
	if before.waiting != nil {
		return c.value(before.waiting.Name, ""), true
	}

	if before.ended || !strings.HasPrefix(c.current, "-") {
		return completion{}, false
	}

	if name, _, hasValue := strings.Cut(c.current, "="); hasValue {
		word, isWord := strings.CutPrefix(name, twoDash)
		if !isWord {
			return completion{kind: kindWords}, true
		}

		return c.value(word, name+"="), true
	}

	found.kind = kindWords

	flags.VisitAll(func(option *flag.Flag) {
		_, about := flag.UnquoteUsage(option)
		found.words = append(found.words, word{optionName(option), about})
	})

	return found, true
}

// value completes the value of an option. The prefix is what comes before it in the same word.
func (c *completer) value(option, prefix string) completion {
	found := completion{kind: kindWords}
	written := strings.TrimPrefix(c.current, prefix)

	switch option {
	case "config":
		return completion{kind: kindFiles}
	case "compose":
		return completion{kind: kindDirectories}
	case "env":
		found = c.environments()
	case "profile":
		found = c.configured()
	case "program":
		found = c.programs()
	case "provider":
		found = c.enabledProviders()
		if c.command == "scan" {
			found = c.providersAndTypes()
		}
	case "type":
		found = c.types()
	case "secret":
		if variable, _, hasName := strings.Cut(written, "="); hasName {
			found = c.secrets()
			prefix += variable + "="
		}
	case "set":
		found = c.providerSettings()
	}

	for i := range found.words {
		found.words[i].text = prefix + found.words[i].text
	}

	return found
}

// load reads the configuration. Without one, only the names that credrun knows itself are left.
func (c *completer) load(path string) {
	c.cfg = &config.Config{Programs: map[string]config.Program{}}

	if path == "" {
		var err error
		if path, err = settings.Path(); err != nil {
			return
		}
	}

	if cfg, err := settings.Load(path); err == nil {
		c.cfg = cfg
	}
}

// beginning completes the first word: a program or a command.
func (c *completer) beginning() completion {
	found := c.programs()
	for i := range found.words {
		found.words[i].about = "run " + cmp.Or(found.words[i].about, found.words[i].text)
	}

	_, hasDocker := c.cfg.Programs[dockerProgram]
	if len(c.containers().words) > 0 && !hasDocker {
		found.words = append(found.words, word{dockerProgram, "run docker, with secrets for its containers"})
	}

	found.words = append(found.words, listed(commands()).words...)

	return found
}

func listed(from []command) completion {
	found := completion{kind: kindWords}
	for _, next := range from {
		found.words = append(found.words, word{next.name, next.about})
	}

	return found
}

// commandNames completes the name of a command, after "credrun help".
func (c *completer) commandNames() completion {
	group := commands()

	for _, name := range c.before.args {
		next, _ := find(group, name)
		group = next.parts
	}

	return listed(group)
}

func (c *completer) programs() completion   { return c.entries(true, false) }
func (c *completer) containers() completion { return c.entries(false, true) }
func (c *completer) configured() completion { return c.entries(true, true) }

func (c *completer) entries(programs, containers bool) completion {
	found := completion{kind: kindWords}

	// With a mistake in a project file, there is nothing to suggest.
	entries, _ := all(c.cfg)
	for _, next := range entries {
		if next.source == notTrusted || (next.isContainer && !containers) || (!next.isContainer && !programs) {
			continue
		}

		about := next.target
		if about == next.name {
			about = ""
		}

		found.words = append(found.words, word{next.name, about})
	}

	return found
}

func (c *completer) secrets() completion {
	return wordsOf(slices.Sorted(maps.Keys(c.cfg.Secrets)))
}

func (c *completer) environments() completion {
	names := map[string]bool{}

	for _, secret := range c.cfg.Secrets {
		for name := range secret.Environments {
			names[name] = true
		}
	}

	return wordsOf(slices.Sorted(maps.Keys(names)))
}

func (c *completer) providers() completion {
	found := completion{kind: kindWords}
	for _, name := range slices.Sorted(maps.Keys(c.cfg.Providers)) {
		found.words = append(found.words, word{name, c.cfg.Providers[name].Type})
	}

	return found
}

func (c *completer) enabledProviders() completion {
	found := c.providers()
	found.words = slices.DeleteFunc(found.words, func(w word) bool { return c.cfg.Providers[w.text].Disabled })

	return found
}

func (c *completer) types() completion {
	found := completion{kind: kindWords}
	for _, driver := range drivers.All() {
		found.words = append(found.words, word{driver.Type, driver.Title})
	}

	return found
}

// providersAndTypes completes a provider, or a type that the configuration does not have yet.
func (c *completer) providersAndTypes() completion {
	found := c.enabledProviders()

	for _, next := range c.types().words {
		if !slices.ContainsFunc(found.words, func(w word) bool { return w.text == next.text }) {
			found.words = append(found.words, next)
		}
	}

	return found
}

// providerSettings completes the settings of the provider that the command names.
func (c *completer) providerSettings() completion {
	found := completion{kind: kindParts}

	var name string
	if len(c.before.args) > 0 {
		name = c.before.args[0]
	}

	driver, err := drivers.Find(cmp.Or(c.before.options["type"], c.cfg.Providers[name].Type, name))
	if err != nil {
		return found
	}

	for _, setting := range driver.Settings {
		found.words = append(found.words, word{setting.Name + "=", explain(setting)})
	}

	return found
}

func (c *completer) files() completion       { return completion{kind: kindFiles} }
func (c *completer) shells() completion      { return wordsOf(shellNames()) }
func (c *completer) aliasShells() completion { return wordsOf(aliasShells()) }
