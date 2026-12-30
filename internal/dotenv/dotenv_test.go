package dotenv_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/nehemming/credrun/internal/dotenv"
)

func TestParse(t *testing.T) {
	const text = "\ufeff# comment\n\nA=1\r\nexport B = two words # note\nC='single $x \\n' # note\n" +
		`D="double \"q\" \\ \$ \n\r\t \z"` + "\nE=\nF=a#b=c\nG=\"\""

	got, err := dotenv.Parse(text)
	if err != nil {
		t.Fatal(err)
	}

	want := []dotenv.Entry{
		{Name: "A", Value: "1"},
		{Name: "B", Value: "two words"},
		{Name: "C", Value: `single $x \n`},
		{Name: "D", Value: "double \"q\" \\ $ \n\r\t \\z"},
		{Name: "E", Value: ""},
		{Name: "F", Value: "a#b=c"},
		{Name: "G", Value: ""},
	}
	if !slices.Equal(got, want) {
		t.Errorf("got  %q\nwant %q", got, want)
	}
}

func TestParseErrors(t *testing.T) {
	for _, line := range []string{
		"hunter2", "=hunter2", "1A=hunter2", "A B=hunter2",
		`A="hunter2`, `A='hunter2`, `A="hunter2\`, `A="x" hunter2`, "A=x\nA=hunter2",
	} {
		_, err := dotenv.Parse("OK=1\n" + line)
		if !errors.Is(err, dotenv.ErrSyntax) || !strings.Contains(err.Error(), "line ") {
			t.Errorf("%q: got %v", line, err)
		} else if strings.Contains(err.Error(), "hunter2") {
			t.Errorf("the error shows a value: %v", err)
		}
	}
}

func FuzzParse(f *testing.F) {
	f.Add("A=1\nB=\"x\\n\"")
	f.Add("export A='b' # c")
	f.Fuzz(func(t *testing.T, text string) {
		entries, err := dotenv.Parse(text)
		if err != nil && entries != nil {
			t.Error("entries were returned with an error")
		}
	})
}
