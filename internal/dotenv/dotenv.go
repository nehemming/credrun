// Package dotenv reads .env files.
package dotenv

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
)

// ErrSyntax reports a line that is not a valid assignment.
var ErrSyntax = errors.New("invalid .env file")

// Entry is one assignment.
type Entry struct {
	Name  string
	Value string
}

var name = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// Parse returns the assignments in text, in order. It supports comments, an export
// prefix, and single or double quotes. It does not expand variables. Errors give line
// numbers and never include values.
func Parse(text string) ([]Entry, error) {
	var entries []Entry

	seen := map[string]bool{}
	number := 0

	for line := range strings.Lines(strings.TrimPrefix(text, "\ufeff")) {
		number++

		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}

		key, raw, found := strings.Cut(line, "=")
		key = strings.TrimSpace(key)

		if rest, ok := strings.CutPrefix(key, "export "); ok {
			key = strings.TrimSpace(rest)
		}

		if !found || !name.MatchString(key) {
			return nil, fmt.Errorf("%w: line %d: want NAME=value", ErrSyntax, number)
		}

		if seen[key] {
			return nil, fmt.Errorf("%w: line %d: %s is already set", ErrSyntax, number, key)
		}

		seen[key] = true

		value, err := parseValue(strings.TrimSpace(raw))
		if err != nil {
			return nil, fmt.Errorf("line %d: %w", number, err)
		}

		entries = append(entries, Entry{Name: key, Value: value})
	}

	return entries, nil
}

func parseValue(raw string) (string, error) {
	if raw == "" {
		return "", nil
	}

	if raw[0] != '"' && raw[0] != '\'' {
		// A # starts a comment only after a space, so that it can be part of a value.
		value, _, _ := strings.Cut(raw, " #")

		return strings.TrimSpace(value), nil
	}

	var value strings.Builder

	quote := raw[0]

	for i := 1; i < len(raw); i++ {
		switch {
		case raw[i] == quote:
			if rest := strings.TrimSpace(raw[i+1:]); rest != "" && rest[0] != '#' {
				return "", fmt.Errorf("%w: text after the closing quote", ErrSyntax)
			}

			return value.String(), nil
		case raw[i] == '\\' && quote == '"' && i+1 < len(raw):
			i++
			value.WriteString(unescape(raw[i]))
		default:
			value.WriteByte(raw[i])
		}
	}

	return "", fmt.Errorf("%w: missing closing quote (values must be on one line)", ErrSyntax)
}

func unescape(char byte) string {
	switch char {
	case 'n':
		return "\n"
	case 'r':
		return "\r"
	case 't':
		return "\t"
	case '"', '\\', '$':
		return string(char)
	default:
		return `\` + string(char)
	}
}
