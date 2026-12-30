package credrun

import (
	"context"
	"fmt"
	"io"
	"strings"
)

// Secrets holds the values that a program is given. Goroutines can share one.
type Secrets struct {
	values map[string]Secret
}

// Get returns the value of a variable. The name can also be in the style of a secret
// store: database-url finds DATABASE_URL. For a file, it returns the content.
// It returns [ErrNotFound] if there is no such variable.
//
// Every value is a [Secret], even one that the configuration file holds as plain text.
// The context is not used, because [Client.Read] has already read them all.
func (s *Secrets) Get(_ context.Context, name string) (Secret, error) {
	if value, found := s.values[name]; found {
		return value, nil
	}

	if value, found := s.values[strings.ToUpper(strings.ReplaceAll(name, "-", "_"))]; found {
		return value, nil
	}

	return Secret{}, fmt.Errorf("%w: %q", ErrNotFound, name)
}

// redacted is what a secret looks like when it is printed.
const redacted = "[secret]"

// Secret is a value that is not shown when it is printed, logged or encoded, even as part
// of something else.
type Secret struct {
	// Package fmt can look inside structs, but it prints an inner pointer as an address.
	value *string
}

// GetBytes returns a new copy of the value. The error is always nil. It is there so that a
// Secret fits the interfaces of other packages.
func (s Secret) GetBytes() ([]byte, error) {
	return []byte(s.Reveal()), nil
}

// Reveal returns the value.
func (s Secret) Reveal() string {
	if s.value == nil {
		return ""
	}

	return *s.value
}

// String returns a fixed text, not the value.
func (Secret) String() string { return redacted }

// Format implements [fmt.Formatter]. It writes a fixed text, whatever the verb.
func (Secret) Format(state fmt.State, _ rune) { _, _ = io.WriteString(state, redacted) }

// MarshalText implements [encoding.TextMarshaler]. It returns a fixed text.
func (Secret) MarshalText() ([]byte, error) { return []byte(redacted), nil }

// Adapter gives [Secrets] the types of another package. See [Adapt].
type Adapter[S any] struct {
	secrets  *Secrets
	convert  func(Secret) S
	notFound error
}

// Adapt makes secrets fit another package's interface for a source of secrets, if that has
// this method, for a type S of its own:
//
//	Get(ctx context.Context, name string) (S, error)
//
// Neither package has to know about the other. A program that uses both says how to turn a
// [Secret] into an S, and which error means that there is no such secret. If S is an
// interface that Secret has the methods for, convert only has to return its argument:
//
//	credrun.Adapt(values, func(s credrun.Secret) secrets.Secret { return s }, secrets.ErrNotFound)
func Adapt[S any](secrets *Secrets, convert func(Secret) S, notFound error) *Adapter[S] {
	return &Adapter[S]{secrets: secrets, convert: convert, notFound: notFound}
}

// Get returns the value of a variable, as [Secrets.Get] does.
func (a *Adapter[S]) Get(ctx context.Context, name string) (S, error) {
	value, err := a.secrets.Get(ctx, name)
	if err != nil {
		var none S

		return none, fmt.Errorf("%w: %w", a.notFound, err)
	}

	return a.convert(value), nil
}
