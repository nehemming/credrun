package web

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"golang.org/x/oauth2"
)

var errLogin = errors.New("the login was refused")

// ExplainLogin returns what a server says about a login that it refuses. The error of the OAuth
// package has the whole answer.
func ExplainLogin(err error) error {
	var refused *oauth2.RetrieveError
	if !errors.As(err, &refused) {
		return err
	}

	// The package reads the answer itself for some kinds of login, and not for others.
	answer := struct {
		Error       string `json:"error"`
		Description string `json:"error_description"`
	}{refused.ErrorCode, refused.ErrorDescription}

	if answer.Error == "" && (json.Unmarshal(refused.Body, &answer) != nil || answer.Error == "") {
		return fmt.Errorf("%w: status %d", errLogin, refused.Response.StatusCode)
	}

	return RefusedLogin(answer.Error, answer.Description)
}

// RefusedLogin makes an error from the code and description that OAuth servers use.
func RefusedLogin(code, description string) error {
	first, _, _ := strings.Cut(description, "\n") // Microsoft adds numbers for its own use

	return fmt.Errorf("%w: %s: %s", errLogin, code, strings.TrimSpace(first))
}
