package config

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"
)

// ErrExists reports a variable that a program has already.
var ErrExists = errors.New("already set")

// Insert adds an entry to a section of a configuration file, and keeps the rest of the
// file exactly as it was, comments and layout included. The section is created if
// it is missing. The body holds the lines of the entry below its name.
func Insert(data []byte, section, name string, body []string) ([]byte, error) {
	return insert(data, []string{section}, name, entry(name, body))
}

// InsertVariable gives a program one more variable, in the same way. The kind is secrets
// or env. The program is created if it is missing. The error is [ErrExists] if the program
// has the variable already, of any kind.
func InsertVariable(data []byte, program, kind, name, value string) ([]byte, error) {
	var document yaml.Node
	if err := yaml.Unmarshal(data, &document); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalid, err)
	}

	if len(document.Content) > 0 {
		_, programs := find(document.Content[0], "programs")
		_, settings := find(programs, program)

		for _, other := range []string{"secrets", "env", "files"} {
			_, variables := find(settings, other)
			if found, _ := find(variables, name); found != nil {
				return nil, fmt.Errorf("%w: %s in %s", ErrExists, name, program)
			}
		}
	}

	return insert(data, []string{"programs", program, kind}, name, []string{Quote(name) + ": " + Quote(value)})
}

// InsertRun says which program an entry of the programs section starts, with its first arguments.
func InsertRun(data []byte, program string, words []string) ([]byte, error) {
	quoted := make([]string, len(words))
	for i, word := range words {
		quoted[i] = Quote(word)
	}

	value := quoted[0]
	if len(quoted) > 1 {
		value = "[" + strings.Join(quoted, ", ") + "]"
	}

	return insert(data, []string{"programs", program}, "run", []string{"run: " + value})
}

// Set gives a setting a value, and keeps the rest of the file, with any comment on the same line. The
// path leads to the setting, which is created if it is missing.
func Set(data []byte, value string, path ...string) ([]byte, error) {
	last := len(path) - 1

	key, old, err := lookUp(data, path)
	if err != nil {
		return nil, err
	}

	if key == nil {
		return insert(data, path[:last], path[last], []string{Quote(path[last]) + ": " + value})
	}

	lines := strings.SplitAfter(string(data), "\n")
	line := &lines[key.Line-1]

	comment := cmp.Or(old.LineComment, key.LineComment)
	if comment != "" {
		comment = " " + comment
	}

	*line = strings.Repeat(" ", key.Column-1) + Quote(path[last]) + ": " + value + comment + "\n"
	changed := []byte(strings.Join(lines, ""))

	// A value can have an unusual form, such as several lines. Then the result means something else.
	var want yaml.Node

	_, now, err := lookUp(changed, path)
	if old.Kind != yaml.ScalarNode || err != nil || now == nil || yaml.Unmarshal([]byte(value), &want) != nil || now.Value != want.Content[0].Value {
		return nil, fmt.Errorf("%w: write %s on a line of its own", ErrInvalid, strings.Join(path, "."))
	}

	return changed, nil
}

// lookUp returns the setting that path leads to, or nil.
func lookUp(data []byte, path []string) (key, value *yaml.Node, err error) {
	var document yaml.Node
	if err := yaml.Unmarshal(data, &document); err != nil {
		return nil, nil, fmt.Errorf("%w: %w", ErrInvalid, err)
	}

	if len(document.Content) == 0 {
		return nil, nil, nil
	}

	value = document.Content[0]
	for _, part := range path {
		if value != nil && value.Style&yaml.FlowStyle != 0 {
			return nil, nil, fmt.Errorf("%w: cannot change %s unless each entry is on its own line", ErrInvalid, strings.Join(path, "."))
		}

		key, value = find(value, part)
	}

	return key, value, nil
}

// insert adds lines at the start of the section that path leads to.
func insert(data []byte, path []string, name string, added []string) ([]byte, error) {
	var document yaml.Node
	if err := yaml.Unmarshal(data, &document); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalid, err)
	}

	text := string(data)
	if text != "" && !strings.HasSuffix(text, "\n") {
		text += "\n"
	}

	var section *yaml.Node
	if len(document.Content) > 0 {
		section = document.Content[0]
	}

	line, indent := 0, 0

	for i, part := range path {
		key, value := find(section, part)
		if key == nil {
			// Make the sections that are missing, from the innermost one outwards.
			for _, missing := range slices.Backward(path[i:]) {
				added = entry(missing, added)
			}

			break
		}

		line, indent = key.Line, key.Column+1
		section = value

		switch {
		case value.Kind == yaml.ScalarNode && value.Tag == "!!null" && value.Value == "":
		case value.Kind == yaml.MappingNode && value.Style&yaml.FlowStyle == 0:
			indent = value.Content[0].Column - 1
		default:
			return nil, fmt.Errorf("%w: cannot add to %s unless each entry is on its own line",
				ErrInvalid, strings.Join(path[:i+1], "."))
		}

		if found, _ := find(value, name); found != nil && i == len(path)-1 {
			return nil, fmt.Errorf("%w: %s already has %q", ErrInvalid, strings.Join(path, "."), name)
		}
	}

	block := ""
	for _, next := range added {
		block += strings.Repeat(" ", indent) + next + "\n"
	}

	if line == 0 { // a new section goes at the end
		return []byte(strings.TrimPrefix(text+"\n"+block, "\n")), nil
	}

	return []byte(strings.Join(slices.Insert(strings.SplitAfter(text, "\n"), line, block), "")), nil
}

// Quote returns text as a YAML value that reads back as the same string. It is always one line.
func Quote(text string) string {
	// A string always has a YAML form, so Marshal cannot fail.
	data, _ := yaml.Marshal(text)

	if quoted := string(bytes.TrimSpace(data)); !strings.Contains(quoted, "\n") {
		return quoted
	}

	// More than one line would become part of the file around it.
	data, _ = yaml.Marshal(&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Style: yaml.DoubleQuotedStyle, Value: text})

	return string(bytes.TrimSpace(data))
}

// find returns an entry of a mapping, or nil.
func find(mapping *yaml.Node, name string) (key, value *yaml.Node) {
	if mapping == nil || mapping.Kind != yaml.MappingNode {
		return nil, nil
	}

	for i := 0; i < len(mapping.Content); i += 2 {
		if mapping.Content[i].Value == name {
			return mapping.Content[i], mapping.Content[i+1]
		}
	}

	return nil, nil
}

func entry(name string, body []string) []string {
	lines := make([]string, 0, 1+len(body))
	lines = append(lines, Quote(name)+":")

	for _, line := range body {
		lines = append(lines, "  "+line)
	}

	return lines
}
