package providertest

import (
	"bytes"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	sdk "github.com/aws/aws-sdk-go-v2/aws"
	signer "github.com/aws/aws-sdk-go-v2/aws/signer/v4"
)

// These are the names that the AWS stand-in knows. Everything is in Region, except for single
// sign-on.
const (
	AWSRegion    = "eu-west-2"
	AWSSSORegion = "eu-west-1"
	AWSRole      = "arn:aws:iam::123456789012:role/reader"
	AWSExternal  = "external"
	AWSAccount   = "123456789012"
	AWSKeyID     = "AKIDUSER"
	AWSSecret    = "hunter2-user"
)

// AWS stands in for Secrets Manager, the Security Token Service and IAM Identity Center:
//
//   - https://docs.aws.amazon.com/secretsmanager/latest/apireference/API_GetSecretValue.html
//   - https://docs.aws.amazon.com/STS/latest/APIReference/API_AssumeRole.html
//   - https://docs.aws.amazon.com/singlesignon/latest/PortalAPIReference/API_GetRoleCredentials.html
//   - https://docs.aws.amazon.com/singlesignon/latest/OIDCAPIReference/API_CreateToken.html
type AWS struct {
	t    *testing.T
	home string
	// Token is what single sign-on accepts, and Refresh is what gets a new one.
	Token, Refresh string
	keys           map[string]sdk.Credentials
	// Used has the ID of the key of each request for a secret.
	Used []string
}

// ServeAWS starts the stand-in, with an empty home directory and environment.
func ServeAWS(t *testing.T) *AWS {
	t.Helper()

	a := &AWS{t: t, home: t.TempDir(), Token: "hunter2-token", Refresh: "hunter2-refresh", keys: map[string]sdk.Credentials{
		AWSKeyID: {AccessKeyID: AWSKeyID, SecretAccessKey: AWSSecret},
	}}

	t.Setenv("HOME", a.home)
	t.Setenv("USERPROFILE", a.home)

	for _, name := range []string{
		"AWS_CONFIG_FILE", "AWS_SHARED_CREDENTIALS_FILE", "AWS_PROFILE", "AWS_REGION", "AWS_DEFAULT_REGION",
		"AWS_ACCESS_KEY_ID", "AWS_SECRET_ACCESS_KEY", "AWS_SESSION_TOKEN",
	} {
		t.Setenv(name, "")
	}

	Serve(t, map[string]http.Handler{
		"secretsmanager." + AWSRegion + ".amazonaws.com": http.HandlerFunc(a.secret),
		"sts." + AWSRegion + ".amazonaws.com":            http.HandlerFunc(a.assume),
		"portal.sso." + AWSSSORegion + ".amazonaws.com":  http.HandlerFunc(a.role),
		"oidc." + AWSSSORegion + ".amazonaws.com":        http.HandlerFunc(a.refresh),
	})

	return a
}

// Write writes a file in the directory .aws of the user.
func (a *AWS) Write(name, text string) {
	a.t.Helper()

	path := a.Path(name)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		a.t.Fatal(err)
	}

	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		a.t.Fatal(err)
	}
}

// Path returns the path of a file in the directory .aws of the user.
func (a *AWS) Path(name string) string {
	return filepath.Join(a.home, ".aws", filepath.FromSlash(name))
}

// TokenFile returns the path of the file, under .aws, where "aws sso login" keeps a token. The
// name is that of a session, or the start URL of a profile without one.
func TokenFile(name string) string {
	return fmt.Sprintf("sso/cache/%x.json", sha1.Sum([]byte(name)))
}

// SignIn writes the token file as "aws sso login" does. The token expires after a time.
func (a *AWS) SignIn(name string, left time.Duration, canRefresh bool) {
	a.t.Helper()

	file := map[string]string{
		"startUrl": "https://example.awsapps.com/start", "region": AWSSSORegion, "accessToken": a.Token,
		"expiresAt": time.Now().Add(left).UTC().Format(time.RFC3339), "registrationExpiresAt": "2044-04-04T07:00:01Z",
	}
	if canRefresh {
		file["clientId"], file["clientSecret"], file["refreshToken"] = "client", "hunter2-client", a.Refresh
	}

	data, err := json.Marshal(file)
	if err != nil {
		a.t.Fatal(err)
	}

	a.Write(TokenFile(name), string(data))
}

// Read returns a file in the directory .aws of the user.
func (a *AWS) Read(name string) string {
	a.t.Helper()

	data, err := os.ReadFile(a.Path(name))
	if err != nil {
		a.t.Fatal(err)
	}

	return string(data)
}

// signed returns the body of a request, and the ID of the key that signed it. It signs the
// request again, to see whether the result is the same. If not, the ID is empty.
func (a *AWS) signed(r *http.Request, service string) ([]byte, string) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		a.t.Error(err)
	}

	given := r.Header.Get("Authorization")
	_, rest, _ := strings.Cut(given, "Credential=")
	id, _, _ := strings.Cut(rest, "/")
	keys := a.keys[id]

	date, err := time.Parse("20060102T150405Z", r.Header.Get("X-Amz-Date"))
	if err != nil || !keys.HasKeys() || r.Header.Get("X-Amz-Security-Token") != keys.SessionToken {
		return body, ""
	}

	again, err := http.NewRequestWithContext(r.Context(), r.Method, r.URL.String(), bytes.NewReader(body))
	if err != nil {
		a.t.Error(err)

		return body, ""
	}

	for name, values := range r.Header {
		if name != "Authorization" {
			again.Header[name] = values
		}
	}

	hash := sha256.Sum256(body)

	err = signer.NewSigner().SignHTTP(r.Context(), keys, again, hex.EncodeToString(hash[:]), service, AWSRegion, date)
	if err != nil || again.Header.Get("Authorization") != given || time.Since(date) > time.Minute {
		return body, ""
	}

	return body, id
}

func (a *AWS) secret(w http.ResponseWriter, r *http.Request) {
	refuse := func(kind, message string) {
		reply(w, http.StatusBadRequest, map[string]string{"__type": kind, "Message": message})
	}

	body, id := a.signed(r, "secretsmanager")

	if r.Method != http.MethodPost || r.URL.Path != "/" || r.Header.Get("X-Amz-Target") != "secretsmanager.GetSecretValue" ||
		r.Header.Get("Content-Type") != "application/x-amz-json-1.1" {
		refuse("com.amazon.coral.service#UnknownOperationException", "")

		return
	}

	if id == "" {
		refuse("UnrecognizedClientException", "The security token included in the request is invalid.")

		return
	}

	a.Used = append(a.Used, id)

	var request struct{ SecretId string }
	if err := json.Unmarshal(body, &request); err != nil {
		a.t.Error(err)
	}

	answer := map[string]any{"ARN": "arn:aws:secretsmanager:" + AWSRegion + ":" + AWSAccount + ":secret:" + request.SecretId, "Name": request.SecretId}

	switch strings.TrimPrefix(request.SecretId, "arn:aws:secretsmanager:"+AWSRegion+":"+AWSAccount+":secret:") {
	case "app/plain":
		answer["SecretString"] = Password
	case "app/json":
		answer["SecretString"] = `{"password": "` + Password + `", "port": 5432}`
	case "app/binary":
		answer["SecretBinary"] = []byte(Password)
	case "app/denied":
		refuse("AccessDeniedException", "User is not authorized to perform: secretsmanager:GetSecretValue")

		return
	default:
		refuse("ResourceNotFoundException", "Secrets Manager can't find the specified secret.")

		return
	}

	reply(w, http.StatusOK, answer)
}

func (a *AWS) assume(w http.ResponseWriter, r *http.Request) {
	refuse := func(code, message string) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = fmt.Fprintf(w, `<ErrorResponse xmlns="https://sts.amazonaws.com/doc/2011-06-15/"><Error><Type>Sender</Type>`+
			`<Code>%s</Code><Message>%s</Message></Error><RequestId>1</RequestId></ErrorResponse>`, code, message)
	}

	body, id := a.signed(r, "sts")
	if id == "" {
		refuse("InvalidClientTokenId", "The security token included in the request is invalid.")

		return
	}

	form, err := url.ParseQuery(string(body))
	if err != nil {
		a.t.Error(err)
	}

	if form.Get("Action") != "AssumeRole" || form.Get("Version") != "2011-06-15" || form.Get("RoleSessionName") == "" {
		refuse("InvalidAction", "")

		return
	}

	if form.Get("RoleArn") != AWSRole || form.Get("ExternalId") != AWSExternal {
		refuse("AccessDenied", "User is not authorized to perform: sts:AssumeRole")

		return
	}

	duration := form.Get("DurationSeconds")
	if duration != "" {
		seconds, err := strconv.Atoi(duration)
		if err != nil {
			a.t.Error(err)
		}

		duration = strconv.Itoa(seconds)
	}

	keys := a.issue("ASIAROLE" + duration)

	_, _ = fmt.Fprintf(w, `<AssumeRoleResponse xmlns="https://sts.amazonaws.com/doc/2011-06-15/"><AssumeRoleResult>`+
		`<AssumedRoleUser><Arn>x</Arn></AssumedRoleUser><Credentials><AccessKeyId>%s</AccessKeyId><SecretAccessKey>%s</SecretAccessKey>`+
		`<SessionToken>%s</SessionToken><Expiration>2044-04-04T07:00:01Z</Expiration></Credentials></AssumeRoleResult></AssumeRoleResponse>`,
		keys.AccessKeyID, keys.SecretAccessKey, keys.SessionToken)
}

// issue makes keys that expire, which need their session token too.
func (a *AWS) issue(id string) sdk.Credentials {
	a.keys[id] = sdk.Credentials{AccessKeyID: id, SecretAccessKey: "hunter2-" + id, SessionToken: "hunter2-session-" + id}

	return a.keys[id]
}

func (a *AWS) role(w http.ResponseWriter, r *http.Request) {
	refuse := func(status int, kind, message string) {
		reply(w, status, map[string]string{"message": message, "__type": "com.amazonaws.switchboard.portal#" + kind})
	}

	query := r.URL.Query()

	switch {
	case r.Method != http.MethodGet || r.URL.Path != "/federation/credentials":
		refuse(http.StatusNotFound, "ResourceNotFoundException", "")
	case r.Header.Get("X-Amz-Sso_bearer_token") != a.Token:
		refuse(http.StatusUnauthorized, "UnauthorizedException", "Session token not found or invalid")
	case query.Get("account_id") != AWSAccount || query.Get("role_name") != "developer":
		refuse(http.StatusForbidden, "ForbiddenException", "No access")
	default:
		keys := a.issue("ASIASSO")

		reply(w, http.StatusOK, map[string]any{"roleCredentials": map[string]any{
			"accessKeyId": keys.AccessKeyID, "secretAccessKey": keys.SecretAccessKey, "sessionToken": keys.SessionToken,
			"expiration": time.Now().Add(time.Hour).UnixMilli(),
		}})
	}
}

func (a *AWS) refresh(w http.ResponseWriter, r *http.Request) {
	var request map[string]string
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		a.t.Error(err)
	}

	if r.Method != http.MethodPost || r.URL.Path != "/token" || request["grantType"] != "refresh_token" ||
		request["clientId"] != "client" || request["clientSecret"] != "hunter2-client" || request["refreshToken"] != a.Refresh {
		reply(w, http.StatusBadRequest, map[string]string{
			"error": "invalid_grant", "error_description": "Invalid refresh token provided",
		})

		return
	}

	a.Token, a.Refresh = a.Token+"-new", a.Refresh+"-new"

	reply(w, http.StatusOK, map[string]any{
		"accessToken": a.Token, "refreshToken": a.Refresh, "tokenType": "Bearer", "expiresIn": 3600,
	})
}
