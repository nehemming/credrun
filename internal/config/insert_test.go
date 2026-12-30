package config_test

import (
	"errors"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/nehemming/credrun/internal/config"
)

func TestInsert(t *testing.T) {
	const added = "  new:\n    item: x\n"

	for name, test := range map[string]struct{ before, after string }{
		"empty file":      {"", "secrets:\n" + added},
		"no section":      {"# note\nproviders: {}\n", "# note\nproviders: {}\n\nsecrets:\n" + added},
		"no last newline": {"providers: {}", "providers: {}\n\nsecrets:\n" + added},
		"empty section":   {"secrets:\n  # note\n\nprograms:\n", "secrets:\n" + added + "  # note\n\nprograms:\n"},
		"section last":    {"secrets:", "secrets:\n" + added},
		"entries": {
			"secrets: # mine\n\n    # note\n    old:   {item: y}\n\nprograms:\n",
			"secrets: # mine\n    new:\n      item: x\n\n    # note\n    old:   {item: y}\n\nprograms:\n",
		},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := config.Insert([]byte(test.before), "secrets", "new", []string{"item: x"})
			if err != nil || string(got) != test.after {
				t.Errorf("got:\n%s\nerror: %v\nwant:\n%s", got, err, test.after)
			}
		})
	}
}

func TestInsertErrors(t *testing.T) {
	for name, text := range map[string]string{
		"not YAML":    "a: [",
		"exists":      "secrets:\n  new: {item: y}\n",
		"on one line": "secrets: {old: {item: y}}\n",
		"not a map":   "secrets: 3\n",
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := config.Insert([]byte(text), "secrets", "new", nil); !errors.Is(err, config.ErrInvalid) {
				t.Errorf("got %v", err)
			}
		})
	}
}

func TestInsertVariable(t *testing.T) {
	for name, test := range map[string]struct{ before, after string }{
		"new program": {"programs:\n  # note\n", "programs:\n  gh:\n    env:\n      A: b\n  # note\n"},
		"new kind": {
			"programs:\n  gh:\n    secrets:\n      T: x.y\n",
			"programs:\n  gh:\n    env:\n      A: b\n    secrets:\n      T: x.y\n",
		},
		"same kind": {
			"programs:\n    gh:\n        env: # mine\n            B: c\n",
			"programs:\n    gh:\n        env: # mine\n            A: b\n            B: c\n",
		},
		"empty program": {"programs:\n  gh:\n", "programs:\n  gh:\n    env:\n      A: b\n"},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := config.InsertVariable([]byte(test.before), "gh", "env", "A", "b")
			if err != nil || string(got) != test.after {
				t.Errorf("got:\n%s\nerror: %v\nwant:\n%s", got, err, test.after)
			}
		})
	}

	for text, want := range map[string]error{
		"programs:\n  gh:\n    env:\n      A: x\n":       config.ErrExists,
		"programs:\n  gh:\n    secrets:\n      A: x.y\n": config.ErrExists,
		"programs:\n  gh: {env: {B: x}}\n":               config.ErrInvalid,
		"a: [":                                           config.ErrInvalid,
	} {
		if _, err := config.InsertVariable([]byte(text), "gh", "env", "A", "b"); !errors.Is(err, want) {
			t.Errorf("%s: got %v", text, err)
		}
	}
}

func TestQuote(t *testing.T) {
	for _, text := range []string{"", "a", "true", "a: b #c", " x ", "a\nb: c\n", "secrets:\n  EVIL: x", "\x1b\r\t\"\\", "é\n"} {
		var got string

		quoted := config.Quote(text)
		if err := yaml.Unmarshal([]byte(quoted), &got); err != nil || got != text || strings.Contains(quoted, "\n") {
			t.Errorf("%q became %s, which is %q, %v", text, quoted, got, err)
		}
	}
}

func TestSet(t *testing.T) {
	for before, want := range map[string]string{
		"":                               "a:\n  b: x\n",
		"# note\nc: d":                   "# note\nc: d\n\na:\n  b: x\n",
		"a:\n  c: d\n":                   "a:\n  b: x\n  c: d\n",
		"a:\n  b:\n  c: d\n":             "a:\n  b: x\n  c: d\n",
		"a:\n    b: old # why\n    c: d": "a:\n    b: x # why\n    c: d",
		"a:\n  b: # why\nc: d\n":         "a:\n  b: x # why\nc: d\n",
		"a:\n  b: 'o # x' # why\n":       "a:\n  b: x # why\n",
	} {
		if got, err := config.Set([]byte(before), "x", "a", "b"); err != nil || string(got) != want {
			t.Errorf("%q: got %q, %v", before, got, err)
		}
	}

	if got, err := config.Set([]byte("b:\nc: d\n"), "x", "b"); err != nil || string(got) != "b: x\nc: d\n" {
		t.Errorf("at the top: got %q, %v", got, err)
	}

	for _, bad := range []string{
		"a: [", "a: {b: c}", "{a: {\n  b: c}}", "a:\n  b:\n    c", "a:\n  b: c\n    d\n", "a:\n  b: |\n    c\n", "a:\n  b: {c: d}\n", "{a: {b: }, c: d}", "a: 1",
	} {
		if got, err := config.Set([]byte(bad), "x", "a", "b"); !errors.Is(err, config.ErrInvalid) {
			t.Errorf("%q: no error, but %q", bad, got)
		}
	}
}

func TestInsertRun(t *testing.T) {
	data := []byte("programs:\n  x:\n    env:\n      A: b\n")

	got, err := config.InsertRun(data, "x", []string{"docker", "a: b"})
	if err != nil || string(got) != "programs:\n  x:\n    run: [docker, 'a: b']\n    env:\n      A: b\n" {
		t.Errorf("got %q, %v", got, err)
	}

	if _, err = config.InsertRun(got, "x", []string{"other"}); err == nil {
		t.Error("run was replaced")
	}
}
