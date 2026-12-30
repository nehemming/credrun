// Package docker works out what a docker command line does, and puts secrets into the
// containers that it makes. It runs the docker program that the user would have run.
//
// Docker shows a container's environment variables to anyone who can inspect it. So secrets go
// into files in /run/secrets, where Docker's own secrets are, and never on a command line.
package docker

import (
	"errors"
	"fmt"
	"slices"
	"strings"
)

// ErrOption reports an option of docker run that credrun cannot use with secrets.
var ErrOption = errors.New("docker run")

// Kind says what a command does, as far as secrets matter.
type Kind int

const (
	// Other is a command that gives no container its secrets, such as docker ps.
	Other Kind = iota
	// Run is docker run.
	Run
	// Compose is a docker compose command that makes containers.
	Compose
)

// Command is a docker command line.
type Command struct {
	Kind Kind
	// Global are the options before the command.
	Global []string
	// Image is the image that docker run uses.
	Image string
	// Files are the Compose files that the command line names.
	Files []string

	create      []string // the arguments for docker create
	compose     []string // the options of docker compose itself
	detached    bool
	interactive bool
}

// An options says which options have no value. All others have one, either after "=" or as the
// next argument.
type options struct {
	short string
	long  []string
}

var (
	globalOptions  = options{short: "Dv", long: []string{"debug", "tls", "tlsverify", "version", "help", "cloud"}}
	composeOptions = options{long: []string{"all-resources", "compatibility", "dry-run", "help", "verbose"}}
	runOptions     = options{short: "ditPq", long: []string{
		"detach", "disable-content-trust", "help", "init", "interactive", "no-healthcheck", "oom-kill-disable",
		"privileged", "publish-all", "quiet", "read-only", "rm", "sig-proxy", "tty", "use-api-socket",
	}}
)

// option is one option as it was typed.
type option struct {
	names []string // more than one for short options together, such as -it
	value string
	words []string
}

func (o option) has(names ...string) bool {
	return slices.ContainsFunc(o.names, func(name string) bool { return slices.Contains(names, name) })
}

// parse splits args into the options at the start, and the rest.
func (known options) parse(args []string) (found []option, rest []string) {
	for len(args) > 0 {
		word := args[0]
		if word == "--" {
			return append(found, option{words: args[:1]}), args[1:]
		}

		if len(word) < 2 || word[0] != '-' {
			break
		}

		next, needsValue := known.split(word)
		used := 1

		if needsValue && len(args) > 1 {
			next.value, used = args[1], 2
		}

		next.words = args[:used]
		found, args = append(found, next), args[used:]
	}

	return found, args
}

// split reads one word of options, and says whether the next word is its value.
func (known options) split(word string) (found option, needsValue bool) {
	if long, isLong := strings.CutPrefix(word, "--"); isLong {
		name, value, hasValue := strings.Cut(long, "=")

		return option{names: []string{name}, value: value}, !hasValue && !slices.Contains(known.long, name)
	}

	for i, letter := range word[1:] {
		found.names = append(found.names, string(letter))

		if !strings.ContainsRune(known.short, letter) {
			found.value = strings.TrimPrefix(word[i+2:], "=")

			return found, found.value == ""
		}
	}

	return found, false
}

// withoutDetach returns the first word of an option without the letter d. A value that is part
// of the word stays as it is.
func withoutDetach(o option) string {
	word := o.words[0]
	if strings.HasPrefix(word, "--") {
		return "-"
	}

	letters := 1 + len(o.names)

	return strings.ReplaceAll(word[:letters], "d", "") + word[letters:]
}

func words(all []option) []string {
	var joined []string
	for _, next := range all {
		joined = append(joined, next.words...)
	}

	return joined
}

// Parse reads the arguments that follow "docker".
func Parse(args []string) (Command, error) {
	global, rest := globalOptions.parse(args)
	command := Command{Global: words(global)}

	if len(rest) > 1 && rest[0] == "container" {
		rest = rest[1:]
	}

	switch {
	case len(rest) == 0:
		return command, nil
	case rest[0] == "run":
		return command, command.parseRun(rest[1:])
	case rest[0] == "compose":
		command.parseCompose(rest[1:])
	}

	return command, nil
}

func (c *Command) parseRun(args []string) error {
	given, rest := runOptions.parse(args)

	for _, next := range given {
		switch {
		case next.has("help"):
			return nil
		case next.has("sig-proxy", "detach-keys"):
			return fmt.Errorf("%w: credrun cannot give a container secrets with --%s", ErrOption, next.names[0])
		}

		c.interactive = c.interactive || next.has("i", "interactive") && next.value != "false"

		if !next.has("d", "detach") {
			c.create = append(c.create, next.words...)

			continue
		}

		c.detached = next.value != "false"

		// Docker create does not have this option, so keep only the ones that came with it.
		if others := withoutDetach(next); others != "-" {
			c.create = append(append(c.create, others), next.words[1:]...)
		}
	}

	if len(rest) > 0 {
		c.Kind, c.Image, c.create = Run, rest[0], append(c.create, rest...)
	}

	return nil
}

func (c *Command) parseCompose(args []string) {
	given, rest := composeOptions.parse(args)
	c.compose = words(given)

	for _, next := range given {
		if next.has("f", "file") {
			c.Files = append(c.Files, next.value)
		}
	}

	if len(rest) > 0 && slices.Contains([]string{"up", "run", "create", "watch"}, rest[0]) {
		c.Kind = Compose
	}
}

// Matches reports whether a pattern from the configuration is for an image. A pattern without a
// tag or a digest is for them all.
func Matches(pattern, image string) bool {
	pattern, image = fullName(pattern), fullName(image)
	if pattern == image {
		return true
	}

	return pattern == repository(pattern) && pattern == repository(image)
}

// repository returns the name of an image without its tag and digest.
func repository(image string) string {
	image, _, _ = strings.Cut(image, "@")
	if colon := strings.LastIndex(image, ":"); colon > strings.LastIndex(image, "/") {
		image = image[:colon]
	}

	return image
}

// fullName adds the parts that Docker lets people leave out of an image's name.
func fullName(image string) string {
	image = strings.TrimPrefix(image, "index.")
	first, _, found := strings.Cut(image, "/")

	switch {
	case !found:
		return "docker.io/library/" + image
	case !strings.ContainsAny(first, ".:") && first != "localhost":
		return "docker.io/" + image
	default:
		return image
	}
}
