package config

import (
	"fmt"
	"path/filepath"
	"reflect"
	"strings"
	"text/template"
	"text/template/parse"
)

// Template makes the text of a file that a program reads.
//
// It is a Go template with one extra function: {{ secret "github" }}. The name of the
// secret has to be written out, so that credrun can find the names without running the
// template. A project's template could do harm before the user approves it.
type Template struct {
	Path string
	Text string
	// Secrets are the names of the secrets that the template asks for.
	Secrets []string
	parsed  *template.Template
}

func newTemplate(path, text string) (Template, error) {
	placeholder := template.FuncMap{"secret": func(string) string { return "" }}

	parsed, err := template.New(filepath.Base(path)).Funcs(placeholder).Parse(text)
	if err != nil {
		return Template{}, fmt.Errorf("%w: %w", ErrInvalid, err)
	}

	result := Template{Path: path, Text: text, parsed: parsed}

	for _, part := range parsed.Templates() {
		if err := result.findSecrets(reflect.ValueOf(part.Root)); err != nil {
			return Template{}, fmt.Errorf("template %s: %w", path, err)
		}
	}

	return result, nil
}

// findSecrets collects the names of secrets from a part of a parsed template. It looks
// inside every kind of part, so that none can be missed.
func (t *Template) findSecrets(part reflect.Value) error {
	if !part.IsValid() || (part.Kind() == reflect.Pointer || part.Kind() == reflect.Interface) && part.IsNil() {
		return nil
	}

	if part.CanInterface() {
		switch node := part.Interface().(type) {
		case *parse.Tree: // the way back up to the whole template
			return nil
		case *parse.CommandNode:
			if name, ok := node.Args[0].(*parse.IdentifierNode); ok && name.Ident == "secret" {
				return t.addSecret(node)
			}
		case *parse.IdentifierNode:
			if node.Ident == "secret" {
				return errSecretCall
			}
		case *parse.FieldNode:
			return fmt.Errorf("%w: there is no data for %s", ErrInvalid, node)
		}
	}

	for _, inner := range partsOf(part) {
		if err := t.findSecrets(inner); err != nil {
			return err
		}
	}

	return nil
}

// partsOf returns what a part of a parsed template is made of.
func partsOf(part reflect.Value) []reflect.Value {
	var parts []reflect.Value

	switch part.Kind() { //nolint:exhaustive // the other kinds hold no parts
	case reflect.Pointer, reflect.Interface:
		parts = append(parts, part.Elem())
	case reflect.Struct:
		for i := range part.NumField() {
			if part.Type().Field(i).IsExported() {
				parts = append(parts, part.Field(i))
			}
		}
	case reflect.Slice:
		for i := range part.Len() {
			parts = append(parts, part.Index(i))
		}
	}

	return parts
}

var errSecretCall = fmt.Errorf(`%w: write each secret as {{ secret "name" }}`, ErrInvalid)

func (t *Template) addSecret(call *parse.CommandNode) error {
	if len(call.Args) != 2 {
		return errSecretCall
	}

	name, ok := call.Args[1].(*parse.StringNode)
	if !ok {
		return errSecretCall
	}

	if err := checkSecretName(name.Text); err != nil {
		return err
	}

	t.Secrets = append(t.Secrets, name.Text)

	return nil
}

// FileName returns the name for the finished file: the template's name without .tmpl.
func (t Template) FileName() string {
	return strings.TrimSuffix(filepath.Base(t.Path), ".tmpl")
}

// Render returns the finished text. It calls lookup for each secret.
func (t Template) Render(lookup func(name string) string) (string, error) {
	// A clone keeps the function out of the shared template. Clone fails only for a
	// template that has already run, and this one never does.
	clone := template.Must(t.parsed.Clone())

	var text strings.Builder
	if err := clone.Funcs(template.FuncMap{"secret": lookup}).Execute(&text, nil); err != nil {
		return "", fmt.Errorf("%w: template %s failed (the cause is not shown, because it could include a secret)",
			ErrInvalid, t.Path)
	}

	return text.String(), nil
}
