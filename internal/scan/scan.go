// Package scan finds text that looks like a secret, in the files where people often leave one. It
// says where, and never what the value is.
package scan

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// ErrIncomplete reports that some files could not be read, so there can be more to find.
var ErrIncomplete = errors.New("some files could not be scanned")

var (
	errNotFile = errors.New("it is not an ordinary file")
	errTooBig  = errors.New("it is larger than 1 MiB")
	errNotText = errors.New("it is not plain text")
)

// maxFile is more than any file that somebody writes by hand.
const maxFile = 1 << 20

// Finding is a place that seems to have a secret.
type Finding struct {
	Path string
	Line int
	// Variable is what the value is given to, or empty if it is not given to anything.
	Variable string
	Why      string
}

const (
	whyName  = "the name is like that of a secret"
	whyValue = "the value is like a secret"
	whyKey   = "a private key"
)

// secretName matches the names that variables with secrets usually have.
var secretName = regexp.MustCompile(`(?i)((TOKEN|SECRET|PASSWORD|PASSWD|PASSPHRASE|CREDENTIALS?|KEY|COOKIE|DSN)|(^|_)(PAT|PWD|PASS|AUTH))$`)

// secretValue matches a web address with a password, and how well-known tokens begin.
var secretValue = regexp.MustCompile(`://[^/\s:@]*:[^/\s@]+@|^(gh[pousr]_|github_pat_|glpat-|sk-|tskey-|xox[a-z]-|AKIA|ops_|hv[sbr]\.)`)

// IsSecretName says whether a variable's name is like that of a secret.
func IsSecretName(name string) bool { return secretName.MatchString(name) }

// IsSecretValue says whether a whole value is like a secret.
func IsSecretValue(value string) bool { return secretValue.MatchString(value) }

var (
	// token matches a well-known token inside other text. It wants more of it than secretValue does,
	// because words can begin in the same way.
	token = regexp.MustCompile(`(^|[^A-Za-z0-9_-])(gh[pousr]_|github_pat_|glpat-|sk-|tskey-|xox[a-z]-|AKIA|ops_|hv[sbr]\.)[A-Za-z0-9_-]{12,}`)
	// address matches a web address with a password, which is the group.
	address    = regexp.MustCompile(`://[^/\s:@]*:([^/\s@]+)@`)
	privateKey = regexp.MustCompile(`-----BEGIN [A-Z ]*PRIVATE KEY-----`)
)

const value = `("[^"]*"?|'[^']*'?|[^\s"';]+)`

var (
	// assignment matches NAME=value in shells, .env files, cmd and PowerShell.
	assignment = regexp.MustCompile(`(?:^|[\s;&"'({#$]|(?i:\$env:))([A-Za-z_][A-Za-z0-9_]*)[ \t]*=[ \t]*` + value)
	// setting matches "set -gx NAME value" in fish, and "setx NAME value" in Windows.
	setting = regexp.MustCompile(`(?:^|[\s;&#])(?i:setx?)[ \t]+(?:-\S+[ \t]+)*([A-Za-z_][A-Za-z0-9_]*)[ \t]+` + value)
)

var (
	// reference matches a value that the shell gets from somewhere else.
	reference = regexp.MustCompile("^(\\$|`|%[^%]+%$|![A-Za-z0-9_]+!$)")
	// harmless matches a path, the address of a secret, a switch, and what people write in examples.
	harmless = regexp.MustCompile(`(?i)^(~|\.{0,2}/(usr|etc|home|users|opt|var|tmp|run|mnt|root|bin|dev|srv|private|library|applications)/|\.{1,2}/|[a-z]:\\|op://|` +
		`(true|false|yes|no|on|off|none|null|[0-9]{1,3}|x+|\*+|\.+|<.*|change[-_ ]?me|your[-_ ].*|example|todo|password|secret)$)`)
)

// isLiteral says whether a value, with its quotes, is written out and could be a secret.
func isLiteral(quoted string) bool {
	text := strings.Trim(quoted, `"'`)

	// In single quotes, a dollar sign is only a dollar sign.
	if !strings.HasPrefix(quoted, "'") && reference.MatchString(text) {
		return false
	}

	return text != "" && !strings.HasPrefix(text, "=") && !harmless.MatchString(text)
}

// hasSecret says whether there is something like a secret anywhere in the text.
func hasSecret(text string) bool {
	return token.MatchString(text) || slices.ContainsFunc(address.FindAllStringSubmatch(text, -1),
		func(match []string) bool { return isLiteral(match[1]) })
}

// Text finds secrets in the text of a file. It includes lines that are comments, because a secret in
// one is no safer.
func Text(path, text string) []Finding {
	var found []Finding

	number := 0

	for line := range strings.Lines(text) {
		number++
		before := len(found)

		for _, match := range slices.Concat(assignment.FindAllStringSubmatch(line, -1), setting.FindAllStringSubmatch(line, -1)) {
			next := Finding{Path: path, Line: number, Variable: match[1]}

			switch {
			case hasSecret(strings.Trim(match[2], `"'`)):
				next.Why = whyValue
			case IsSecretName(match[1]) && isLiteral(match[2]):
				next.Why = whyName
			default:
				continue
			}

			found = append(found, next)
		}

		if len(found) > before {
			continue
		}

		if privateKey.MatchString(line) {
			found = append(found, Finding{Path: path, Line: number, Why: whyKey})
		} else if hasSecret(line) {
			found = append(found, Finding{Path: path, Line: number, Why: whyValue})
		}
	}

	return found
}

// Files finds secrets in files, and in the files of directories that [IsLikely] accepts. It calls
// skipped for each one that it cannot read, goes on, and returns [ErrIncomplete] at the end.
func Files(ctx context.Context, paths []string, skipped func(path string, err error)) ([]Finding, error) {
	var (
		found      []Finding
		incomplete error
	)

	skip := func(path string, err error) {
		skipped(path, err)

		incomplete = ErrIncomplete
	}

	read := func(path string) {
		text, err := readText(path)
		if err != nil {
			skip(path, err)

			return
		}

		found = append(found, Text(path, text)...)
	}

	for _, path := range paths {
		info, err := os.Stat(path)
		if err != nil {
			return nil, fmt.Errorf("scan: %w", err)
		}

		if !info.IsDir() {
			read(path)

			continue
		}

		// The separator makes this follow a link to a directory, if that is what the user names.
		root := filepath.Clean(path)
		if link, failed := os.Lstat(root); failed == nil && !link.IsDir() {
			root += string(filepath.Separator)
		}

		err = filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
			switch {
			case ctx.Err() != nil:
				return context.Cause(ctx)
			case err != nil:
				skip(path, err)
			case entry.IsDir() && path != root && isOthers(entry.Name()):
				return fs.SkipDir
			case entry.Type().IsRegular() && IsLikely(entry.Name()):
				read(path)
			}

			return nil
		})
		if err != nil {
			return nil, fmt.Errorf("scan: %w", err)
		}
	}

	return found, incomplete
}

// isOthers says whether a directory has the code of other people, or of git itself.
func isOthers(directory string) bool {
	return slices.Contains([]string{".git", "node_modules", "vendor", ".venv"}, directory)
}

// IsLikely says whether a file is of a kind that sets variables: a .env file, a script, or a file
// that a shell reads when it starts.
func IsLikely(name string) bool {
	name = strings.ToLower(name)

	if strings.HasPrefix(name, ".env") || slices.Contains([]string{
		".bashrc", ".bash_profile", ".bash_login", ".bash_aliases", ".kshrc", ".profile",
		".zshrc", ".zshenv", ".zprofile", ".zlogin",
	}, name) {
		return true
	}

	return slices.Contains([]string{
		".env", ".sh", ".bash", ".zsh", ".ksh", ".fish", ".bat", ".cmd", ".ps1", ".psm1",
	}, filepath.Ext(name))
}

func readText(path string) (string, error) {
	// Look first, because opening a named pipe would wait for ever.
	info, err := os.Stat(path)
	if err != nil {
		return "", fmt.Errorf("look at file: %w", err)
	}

	if !info.Mode().IsRegular() {
		return "", errNotFile
	}

	if info.Size() > maxFile {
		return "", errTooBig
	}

	data, err := os.ReadFile(path) //nolint:gosec // the user names what to scan
	if err != nil {
		return "", fmt.Errorf("read file: %w", err)
	}

	if bytes.IndexByte(data, 0) >= 0 {
		return "", errNotText
	}

	return string(data), nil
}
