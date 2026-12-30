// Package providertest stands in for the web APIs of password managers, so that tests need no
// account, server or network. Each stand-in follows the documentation of the real API, at its
// real address, and refuses a request that the real one would refuse.
package providertest

import (
	"encoding/json"
	"errors"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"testing"
)

// These are values for tests to look for. A message must never have one.
const (
	Password = "hunter2-password"
	Older    = "hunter2-older"
)

var errNoHost = errors.New("nothing stands in for this address")

// network answers for hosts, in place of the real network.
type network struct {
	t     *testing.T
	hosts map[string]http.Handler
}

// Serve puts handlers in place of hosts until the test ends. Requests to any other host fail,
// so a test cannot reach the real network by mistake.
func Serve(t *testing.T, hosts map[string]http.Handler) {
	t.Helper()

	usual := http.DefaultTransport
	all := maps.Clone(hosts)

	if outer, nested := usual.(*network); nested {
		for host, handler := range outer.hosts {
			if all[host] == nil {
				all[host] = handler
			}
		}
	}

	http.DefaultTransport = &network{t: t, hosts: all}

	t.Cleanup(func() { http.DefaultTransport = usual })
}

// RoundTrip implements [http.RoundTripper].
func (n *network) RoundTrip(r *http.Request) (*http.Response, error) {
	handler := n.hosts[r.URL.Host]
	if handler == nil {
		n.t.Errorf("credrun connected to %s", r.URL.Host)

		return nil, errNoHost
	}

	if r.URL.Scheme != "https" {
		n.t.Errorf("credrun connected to %s without encryption", r.URL.Host)
	}

	if err := r.Context().Err(); err != nil {
		return nil, err
	}

	received := r.Clone(r.Context())
	received.Host = r.URL.Host

	if received.Body == nil {
		received.Body = http.NoBody
	}

	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, received)

	if err := r.Context().Err(); err != nil {
		return nil, err
	}

	response := recorder.Result()
	response.Request = r

	return response, nil
}

// Broken answers every request with the same text.
func Broken(status int, text string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, text)
	})
}

// Hanging never answers.
func Hanging() http.Handler {
	return http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() })
}

func reply(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)

	_ = json.NewEncoder(w).Encode(body)
}
