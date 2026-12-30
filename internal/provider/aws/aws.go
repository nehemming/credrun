// Package aws reads secrets from AWS Secrets Manager through its web API:
// https://docs.aws.amazon.com/secretsmanager/latest/apireference/API_GetSecretValue.html
//
// It uses only one part of AWS's official SDK, which signs requests. The rest of the SDK would
// be more than half of all the code that credrun gets from others.
package aws

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"

	"github.com/nehemming/credrun/internal/provider"
	"github.com/nehemming/credrun/internal/provider/web"
)

const title = "AWS"

var (
	errName    = errors.New("has a space in the name of the secret")
	errRegion  = errors.New("set region, here or in the AWS profile")
	errBadName = errors.New("the name of the region is not valid")
	errAnswer  = errors.New("the server's answer is not valid")

	regionName = regexp.MustCompile(`^[a-z]+(-[a-z]+)+-[0-9]+$`)
)

// Driver describes AWS Secrets Manager.
func Driver() provider.Driver {
	return provider.Driver{
		Type: "aws", Title: "AWS Secrets Manager", Address: "NAME, or NAME#FIELD for a field of a JSON secret",
		Settings: []provider.Setting{
			{Name: "region", Describe: "the region, if the profile does not say"},
			{Name: "profile", Describe: "the profile in your AWS configuration, if it is not the usual one"},
		},
		Recipe: provider.Recipe{
			Store:    "in the Secrets Manager console, choose Store a new secret, and Other type of secret",
			Settings: []string{"region=eu-west-2", "profile=dev"},
			Login:    "aws sso login --profile dev",
			Ref:      "myapp/database#password", Means: "the field password of the secret myapp/database",
			Suggest: func(item, field string) string { return item + "#" + field },
		},
		New: func(settings provider.Settings) (provider.Provider, error) {
			return New(settings.Values["region"], settings.Values["profile"])
		},
	}
}

// New returns a provider for one region and one profile. Either can be empty.
func New(region, profile string) (*web.Provider, error) {
	if region != "" && !regionName.MatchString(region) {
		return nil, fmt.Errorf("%s: %w: %w", title, provider.ErrSettings, errBadName)
	}

	return &web.Provider{
		Title: title, Fields: web.CanHaveField, CheckPath: checkName,
		Open: func(ctx context.Context) (web.Read, error) { return open(ctx, region, profile) },
	}, nil
}

func checkName(name string) error {
	if strings.ContainsAny(name, " \t\n") {
		return errName
	}

	return nil
}

func open(ctx context.Context, region, profile string) (web.Read, error) {
	login, err := newLogin(region, profile)
	if err != nil {
		return nil, err
	}

	keys, err := login.keys(ctx)
	if err != nil {
		return nil, err
	}

	address, err := endpoint("secretsmanager", login.region)
	if err != nil {
		return nil, err
	}

	return func(ctx context.Context, name string) (string, error) {
		body, _ := json.Marshal(map[string]string{"SecretId": name}) // cannot fail, because it has only text

		data, err := send(ctx, keys, "secretsmanager", login.region, address, http.Header{
			"Content-Type": {"application/x-amz-json-1.1"}, "X-Amz-Target": {"secretsmanager.GetSecretValue"},
		}, body)
		if err != nil {
			return "", explain(err)
		}

		var secret struct {
			SecretString *string
			SecretBinary []byte
		}

		if json.Unmarshal(data, &secret) != nil { // its error could quote the secret
			return "", errAnswer
		}

		if secret.SecretString == nil {
			return string(secret.SecretBinary), nil
		}

		return *secret.SecretString, nil
	}, nil
}

// endpoint returns the address of a service. The region can come from a file, so this makes sure
// that it cannot lead anywhere but to AWS.
func endpoint(service, region string) (string, error) {
	if region == "" {
		return "", errRegion
	}

	if !regionName.MatchString(region) {
		return "", errBadName
	}

	domain := "amazonaws.com"

	switch {
	case strings.HasPrefix(region, "cn-"):
		domain = "amazonaws.com.cn"
	case strings.HasPrefix(region, "eusc-"):
		domain = "amazonaws.eu"
	}

	return "https://" + service + "." + region + "." + domain, nil
}

// explain adds AWS's own words to an error.
func explain(err error) error {
	var status *web.Status
	if !errors.As(err, &status) {
		return err
	}

	// Go ignores case in names, and AWS writes "message" in both ways.
	var answer struct {
		Type    string `json:"__type"`
		Message string
	}

	if json.Unmarshal(status.Body, &answer) != nil || answer.Type == "" {
		return err
	}

	return refused(answer.Type[strings.LastIndex(answer.Type, "#")+1:], answer.Message)
}

var errRefused = errors.New("AWS refused")

func refused(code, message string) error {
	return fmt.Errorf("%w: %s: %s", errRefused, code, message)
}
