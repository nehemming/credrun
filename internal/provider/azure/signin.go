package azure

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"time"

	"golang.org/x/oauth2"

	"github.com/nehemming/credrun/internal/provider/web"
)

// signIn gets a token in the way that Microsoft describes for programs on a computer:
// https://learn.microsoft.com/en-us/entra/identity-platform/v2-oauth2-auth-code-flow
//
// The browser sends a code back to a small web server on this computer. Another program could
// see that code, or send one of its own. Neither is of use: to get a token takes a number that
// only this process knows (PKCE), and an answer has to repeat another one (state).
type signIn struct {
	cloud            cloud
	tenant, clientID string
	browser          func(address string) error
}

// answer is what the browser brings back.
type answer struct {
	code string
	err  error
}

func (s signIn) run(ctx context.Context) (string, error) {
	listener, err := new(net.ListenConfig).Listen(ctx, "tcp", "127.0.0.1:0")
	if err != nil {
		return "", fmt.Errorf("wait for the browser: %w", err)
	}

	address, _ := listener.Addr().(*net.TCPAddr)
	app := s.app("http://localhost:" + strconv.Itoa(address.Port))
	verifier, state := oauth2.GenerateVerifier(), oauth2.GenerateVerifier()
	answers := make(chan answer, 1)

	server := &http.Server{Handler: receive(state, answers), ReadHeaderTimeout: 10 * time.Second}
	defer func() {
		// This lets the browser have its page before credrun goes on.
		short, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Second)
		defer cancel()

		_ = server.Shutdown(short)
	}()

	go func() { _ = server.Serve(listener) }()

	page := app.AuthCodeURL(state, oauth2.S256ChallengeOption(verifier), oauth2.SetAuthURLParam("prompt", "select_account"))

	go func() {
		if err := s.browser(page); err != nil {
			send(answers, answer{err: fmt.Errorf("open the browser: %w", err)})
		}
	}()

	select {
	case <-ctx.Done():
		return "", context.Cause(ctx) //nolint:wrapcheck // the caller looks for this cause
	case got := <-answers:
		if got.err != nil {
			return "", got.err
		}

		token, err := app.Exchange(context.WithValue(ctx, oauth2.HTTPClient, web.Client()), got.code, oauth2.VerifierOption(verifier))
		if err != nil {
			return "", web.ExplainLogin(err)
		}

		return token.AccessToken, nil
	}
}

func (s signIn) app(redirect string) *oauth2.Config {
	tenant, clientID := s.tenant, s.clientID
	if tenant == "" {
		tenant = anyTenant
	}

	if clientID == "" {
		clientID = developer
	}

	base := s.cloud.login + "/" + tenant + "/oauth2/v2.0/"

	return &oauth2.Config{
		ClientID: clientID, RedirectURL: redirect, Scopes: []string{"https://" + s.cloud.vaults + "/.default"},
		Endpoint: oauth2.Endpoint{AuthURL: base + "authorize", TokenURL: base + "token", AuthStyle: oauth2.AuthStyleInParams},
	}
}

var errNoCode = errors.New("the browser came back without a code")

// receive handles what the browser sends. It ignores anything without the right state, which
// did not come from the page that credrun opened.
func receive(state string, answers chan<- answer) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		values := r.URL.Query()
		if subtle.ConstantTimeCompare([]byte(values.Get("state")), []byte(state)) != 1 {
			http.NotFound(w, r)

			return
		}

		got := answer{code: values.Get("code")}

		switch {
		case values.Get("error") != "":
			got.err = web.RefusedLogin(values.Get("error"), values.Get("error_description"))
		case got.code == "":
			got.err = errNoCode
		}

		text := "You are signed in. You can close this page, and go back to credrun."
		if got.err != nil {
			text = "You are not signed in. credrun says why. You can close this page."
		}

		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = io.WriteString(w, text)

		send(answers, got)
	})
}

// send keeps only the first answer.
func send(answers chan<- answer, got answer) {
	select {
	case answers <- got:
	default:
	}
}
