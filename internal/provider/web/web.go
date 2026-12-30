// Package web has what the drivers for password managers on the network share. Each driver
// opens a connection, and reads one path at a time. This package does the rest.
package web

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/nehemming/credrun/internal/provider"
)

// Timeout limits how long a password manager has to answer, which includes the time the user
// takes to log in, if it asks for that.
const Timeout = 2 * time.Minute

var errTimeout = errors.New("no answer in time")

// Read returns the secret at a path.
type Read func(ctx context.Context, path string) (string, error)

// Provider implements [provider.Provider] with the functions of one driver.
type Provider struct {
	// Title names the password manager in messages.
	Title string
	// Open connects, and returns a function that reads secrets.
	Open func(ctx context.Context) (Read, error)
	// CheckPath reports a path that cannot be right.
	CheckPath func(path string) error
	// Fields says how an address chooses one value from a secret with several.
	Fields Fields
}

// Fields says whether an address can end in "#" and the name of a field.
type Fields int

const (
	// NoFields means that the whole address is the path.
	NoFields Fields = iota
	// CanHaveField means that a secret can be JSON, and an address can name a field of it.
	CanHaveField
	// NeedsField means that every secret is JSON, so an address has to name a field.
	NeedsField
)

func (p *Provider) split(ref string) (path, field string, err error) {
	path, hasField := ref, false
	if p.Fields != NoFields {
		path, field, hasField = strings.Cut(ref, "#")
	}

	switch {
	case hasField && field == "", !hasField && p.Fields == NeedsField:
		return "", "", fmt.Errorf("%s: %w: end %q with # and the name of a field", p.Title, provider.ErrReference, ref)
	case path == "":
		return "", "", fmt.Errorf("%s: %w: the address is empty", p.Title, provider.ErrReference)
	}

	if err := p.CheckPath(path); err != nil {
		return "", "", fmt.Errorf("%s: %w: %q %w", p.Title, provider.ErrReference, ref, err)
	}

	return path, field, nil
}

// CheckReference implements [provider.Provider].
func (p *Provider) CheckReference(ref string) error {
	_, _, err := p.split(ref)

	return err
}

// Resolve implements [provider.Provider].
func (p *Provider) Resolve(ctx context.Context, refs []string) ([]provider.Result, error) {
	ctx, cancel := context.WithTimeoutCause(ctx, Timeout, errTimeout)
	defer cancel()

	var read Read

	results := make([]provider.Result, len(refs))
	secrets := map[string]provider.Result{} // several addresses can be in one secret

	for i, ref := range refs {
		path, field, err := p.split(ref)
		if err != nil {
			results[i].Err = err

			continue
		}

		if read == nil {
			if read, err = p.Open(ctx); err != nil {
				return nil, p.failed(ctx, err)
			}
		}

		secret, found := secrets[path]
		if !found {
			secret.Value, secret.Err = read(ctx, path)
			secrets[path] = secret
		}

		if ctx.Err() != nil {
			return nil, p.failed(ctx, secret.Err)
		}

		results[i] = choose(secret, field)
		if results[i].Err != nil {
			results[i].Err = fmt.Errorf("%s: %w: %s: %w", p.Title, provider.ErrFailed, ref, results[i].Err)
		}
	}

	return results, nil
}

func (p *Provider) failed(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return fmt.Errorf("%s: %w", p.Title, context.Cause(ctx))
	}

	return fmt.Errorf("%s: %w: %w", p.Title, provider.ErrFailed, err)
}

// Check implements [provider.Provider].
func (p *Provider) Check(ctx context.Context, refs []string) ([]error, error) {
	results, err := p.Resolve(ctx, refs)
	if err != nil {
		return nil, err
	}

	problems := make([]error, len(results))
	for i, result := range results {
		problems[i] = result.Err
	}

	return problems, nil
}

var (
	errEmpty   = errors.New("it is empty")
	errNotJSON = errors.New("the secret is not a JSON object, so it has no fields")
	errNoField = errors.New("the secret has no such field")
)

// choose returns one field of a secret, or all of it if there is no field.
func choose(secret provider.Result, field string) provider.Result {
	if secret.Err != nil {
		return secret
	}

	value := secret.Value

	if field != "" {
		var fields map[string]json.RawMessage
		if json.Unmarshal([]byte(value), &fields) != nil { // its error could quote the secret
			return provider.Result{Err: errNotJSON}
		}

		raw, found := fields[field]
		if !found {
			return provider.Result{Err: errNoField}
		}

		// Text is without its quotes. Anything else, such as a number, stays as it is written.
		if json.Unmarshal(raw, &value) != nil {
			value = string(raw)
		} else if string(raw) == "null" {
			value = ""
		}
	}

	if value == "" {
		return provider.Result{Err: errEmpty}
	}

	return provider.Result{Value: value}
}

// ErrAddress reports a web address that is not safe to send a login to.
var ErrAddress = errors.New("use an address that starts with https://")

// CheckAddress makes sure that nobody on the network can read what credrun sends. Only an
// address on this computer can do without encryption.
func CheckAddress(address string) error {
	parsed, err := url.Parse(address)
	if err != nil || parsed.Host == "" || parsed.User != nil {
		return fmt.Errorf("%w: %w", provider.ErrSettings, ErrAddress)
	}

	ip := net.ParseIP(parsed.Hostname())
	local := parsed.Hostname() == "localhost" || ip != nil && ip.IsLoopback()

	if parsed.Scheme != "https" && (parsed.Scheme != "http" || !local) {
		return fmt.Errorf("%w: %w", provider.ErrSettings, ErrAddress)
	}

	return nil
}

// Status is the error for an answer that is not a success.
type Status struct {
	Code int
	Body []byte
}

func (s *Status) Error() string {
	return fmt.Sprintf("the server answered %d %s", s.Code, http.StatusText(s.Code))
}

var (
	errRedirect = errors.New("the server sent credrun to another address, which it does not follow with a login")
	errTooLong  = errors.New("the answer is too long")
)

// Client returns what every driver connects with. It does not follow a server that sends it to
// another address, because Go would send the login there too, whoever that belongs to.
func Client() *http.Client {
	return &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return errRedirect }}
}

// Call sends a request with a login in its headers, and returns the body of the answer. The
// error is a [*Status] if the server refuses.
func Call(ctx context.Context, method, address string, headers http.Header, body []byte) ([]byte, error) {
	request, err := http.NewRequestWithContext(ctx, method, address, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("make request: %w", err)
	}

	request.Header = headers

	return Send(request)
}

// Send is [Call] for a request that is ready.
func Send(request *http.Request) ([]byte, error) {
	const longest = 10 << 20

	response, err := Client().Do(request) //nolint:gosec // each driver checks where it connects to
	if err != nil {
		return nil, fmt.Errorf("connect: %w", err)
	}

	defer func() { _ = response.Body.Close() }()

	data, err := io.ReadAll(io.LimitReader(response.Body, longest+1))
	if err != nil {
		return nil, fmt.Errorf("read answer: %w", err)
	}

	if len(data) > longest {
		return nil, errTooLong
	}

	if response.StatusCode >= http.StatusMultipleChoices {
		return nil, &Status{Code: response.StatusCode, Body: data}
	}

	return data, nil
}
