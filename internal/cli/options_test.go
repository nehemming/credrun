package cli

import (
	"errors"
	"flag"
	"slices"
	"strings"
	"testing"
)

// testFlags has an option of every kind.
func testFlags(t *testing.T) (*flag.FlagSet, func() string) {
	t.Helper()

	flags := newFlags("test")
	verbose, all := flags.Bool("v", false, ""), flags.Bool("all", false, "")
	file, env := flags.String("o", "", ""), flags.String("env", "", "")
	flags.Func("var", "", func(string) error { return errors.New("is not NAME=VALUE") })

	return flags, func() string {
		var set []string
		if *verbose {
			set = append(set, "v")
		}

		if *all {
			set = append(set, "all")
		}

		return strings.Join(append(set, "o:"+*file, "env:"+*env), " ")
	}
}

func TestReadOptions(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		args, set, rest string
		ended           bool
	}{
		{args: "", set: "o: env:"},
		{args: "-v a -v", set: "v o: env:", rest: "a -v"},
		{args: "--all --env prod a", set: "all o: env:prod", rest: "a"},
		{args: "--env=a=b", set: "o: env:a=b"},
		{args: "--env= a", set: "o: env:", rest: "a"},
		{args: "-o x -v", set: "v o:x env:"},
		{args: "-vox a", set: "v o:x env:", rest: "a"},
		{args: "-vo x a", set: "v o:x env:", rest: "a"},
		{args: "-v -- --all", set: "v o: env:", rest: "--all", ended: true},
		{args: "--env -- a", set: "o: env:--", rest: "a"}, // the value, and not the end
		{args: "-o --all", set: "o:--all env:"},
		{args: "- -v", set: "o: env:", rest: "- -v"},
	} {
		flags, set := testFlags(t)

		rest, ended, err := readOptions(flags, strings.Fields(test.args))
		if err != nil || ended != test.ended || set() != test.set || !slices.Equal(rest, strings.Fields(test.rest)) {
			t.Errorf("%q: got %q, %q, %v, %v", test.args, set(), rest, ended, err)
		}
	}
}

func TestReadOptionsErrors(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		args, message string
		want          error
	}{
		{"-env hunter2", "-env needs two dashes: --env", errOneDash},
		{"-env=hunter2", "-env needs two dashes: --env", errOneDash},
		{"-all", "-all needs two dashes: --all", errOneDash},
		{"-help", "-help needs two dashes: --help", errOneDash},
		{"-x", "unknown option -x", errUnknownOption},
		{"-vhunter2", "", flag.ErrHelp}, // -v and -h
		{"-vé", "unknown option -é", errUnknownOption},
		{"--v", "unknown option --v", errUnknownOption},
		{"--other=hunter2", "unknown option --other", errUnknownOption},
		{"--help=hunter2", "unknown option --help", errUnknownOption},
		{"--all=hunter2", "--all does not take a value", errNoValue},
		{"--env", "--env needs a value", errNeedsValue},
		{"-vo", "-o needs a value", errNeedsValue},
		{"--var hunter2", "--var: is not NAME=VALUE", nil},
		{"-h", "", flag.ErrHelp},
		{"--help", "", flag.ErrHelp},
	} {
		flags, _ := testFlags(t)

		_, _, err := readOptions(flags, strings.Fields(test.args))
		if err == nil || test.want != nil && !errors.Is(err, test.want) || test.message != "" && err.Error() != test.message {
			t.Errorf("%q: got %v, want %s", test.args, err, test.message)
		}
	}
}
