package web_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/nehemming/credrun/internal/provider"
	"github.com/nehemming/credrun/internal/provider/web"
)

var errPath = errors.New("has a bad path")

// open returns a provider with secrets in memory. It counts how often each path is read.
func open(fields web.Fields, secrets map[string]string, reads map[string]int) *web.Provider {
	return &web.Provider{
		Title: "Test", Fields: fields,
		CheckPath: func(path string) error {
			if path == "bad" {
				return errPath
			}

			return nil
		},
		Open: func(context.Context) (web.Read, error) {
			reads["open"]++

			return func(_ context.Context, path string) (string, error) {
				reads[path]++

				value, found := secrets[path]
				if !found {
					return "", io.ErrUnexpectedEOF
				}

				return value, nil
			}, nil
		},
	}
}

func TestResolve(t *testing.T) {
	const object = `{"text": "hunter2", "number": 1.50, "list": [1, "b"], "nothing": null, "empty": ""}`

	reads := map[string]int{}
	source := open(web.CanHaveField, map[string]string{"plain": "hunter2-plain", "json": object}, reads)

	refs := []string{"plain", "json", "json#text", "json#number", "json#list"}
	values := []string{"hunter2-plain", object, "hunter2", "1.50", `[1, "b"]`}
	wrong := map[string]string{
		"json#nothing": "it is empty", "json#empty": "it is empty", "json#other": "no such field", "plain#x": "not a JSON object",
		"gone": "unexpected EOF", "json#": "name of a field", "": "address is empty", "bad": "has a bad path",
	}

	for ref := range wrong {
		refs = append(refs, ref)
	}

	results, err := source.Resolve(t.Context(), refs)
	if err != nil {
		t.Fatal(err)
	}

	for i, result := range results {
		if i < len(values) {
			if result.Err != nil || result.Value != values[i] {
				t.Errorf("%s: got %q, %v", refs[i], result.Value, result.Err)
			}

			continue
		}

		if result.Err == nil || !strings.Contains(result.Err.Error(), wrong[refs[i]]) || strings.Contains(result.Err.Error(), "hunter2") {
			t.Errorf("%s: got %v, want %q", refs[i], result.Err, wrong[refs[i]])
		}
	}

	if reads["open"] != 1 || reads["json"] != 1 {
		t.Errorf("read too often: %v", reads)
	}

	problems, err := source.Check(t.Context(), []string{"plain", "gone"})
	if err != nil || problems[0] != nil || problems[1] == nil {
		t.Errorf("got %v, %v", problems, err)
	}
}

func TestCheckReference(t *testing.T) {
	for _, test := range []struct {
		fields web.Fields
		ref    string
		valid  bool
	}{
		{web.NoFields, "a#", true},
		{web.CanHaveField, "a", true},
		{web.CanHaveField, "a#", false},
		{web.NeedsField, "a", false},
		{web.NeedsField, "a#b", true},
		{web.NeedsField, "#b", false},
	} {
		err := open(test.fields, nil, map[string]int{}).CheckReference(test.ref)
		if (err == nil) != test.valid || err != nil && !errors.Is(err, provider.ErrReference) {
			t.Errorf("%v %q: got %v", test.fields, test.ref, err)
		}
	}
}

func TestCannotOpen(t *testing.T) {
	source := open(web.NoFields, nil, map[string]int{})
	source.Open = func(context.Context) (web.Read, error) { return nil, io.ErrClosedPipe }

	if _, err := source.Check(t.Context(), []string{"a"}); !errors.Is(err, provider.ErrFailed) || !errors.Is(err, io.ErrClosedPipe) {
		t.Errorf("got %v", err)
	}

	// Nothing to read means that there is no need to connect.
	if _, err := source.Check(t.Context(), []string{"bad"}); err != nil {
		t.Error(err)
	}
}

func TestCanceled(t *testing.T) {
	ctx, cancel := context.WithCancelCause(t.Context())
	cancel(io.ErrNoProgress)

	if _, err := open(web.NoFields, nil, map[string]int{}).Resolve(ctx, []string{"a"}); !errors.Is(err, io.ErrNoProgress) {
		t.Errorf("got %v", err)
	}
}

func TestCheckAddress(t *testing.T) {
	for address, valid := range map[string]bool{
		"https://vault.example.com:8200": true, "http://127.0.0.1:8200": true, "http://localhost": true, "http://[::1]:1": true,
		"http://vault.example.com": false, "ftp://localhost": false, "vault.example.com": false, "https://": false,
		"https://user:pw@example.com": false, "http://127.0.0.1.example.com": false, ":": false,
	} {
		if err := web.CheckAddress(address); (err == nil) != valid {
			t.Errorf("%s: got %v", address, err)
		}
	}
}

func TestCall(t *testing.T) {
	stolen := false

	thief := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { stolen = true }))
	defer thief.Close()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/moved":
			http.Redirect(w, r, thief.URL, http.StatusTemporaryRedirect)
		case "/refused":
			http.Error(w, "why", http.StatusTeapot)
		case "/long":
			_, _ = w.Write(make([]byte, 11<<20))
		case "/broken":
			w.Header().Set("Content-Length", "10")
			_, _ = io.WriteString(w, "short")
		default:
			_, _ = io.Copy(w, r.Body)
			_, _ = io.WriteString(w, r.Method+r.Header.Get("Login"))
		}
	}))
	defer server.Close()

	call := func(path string) ([]byte, error) {
		return web.Call(t.Context(), http.MethodPost, server.URL+path, http.Header{"Login": {"me"}}, []byte("body "))
	}

	if data, err := call("/"); err != nil || string(data) != "body POSTme" {
		t.Errorf("got %q, %v", data, err)
	}

	var status *web.Status
	if _, err := call("/refused"); !errors.As(err, &status) || status.Code != http.StatusTeapot || string(status.Body) != "why\n" {
		t.Errorf("got %v", err)
	}

	for path, want := range map[string]string{
		"/moved": "to another address", "/long": "too long", "/broken": "read answer", "\n": "make request",
	} {
		if _, err := call(path); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: got %v, want %q", path, err, want)
		}
	}

	if stolen {
		t.Error("the login went to another server")
	}
}
