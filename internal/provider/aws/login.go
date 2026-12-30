package aws

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha1" //nolint:gosec // AWS names a file with it, and nothing depends on it being strong
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"time"

	sdk "github.com/aws/aws-sdk-go-v2/aws"
	signer "github.com/aws/aws-sdk-go-v2/aws/signer/v4"

	"github.com/nehemming/credrun/internal/atomicfile"
	"github.com/nehemming/credrun/internal/provider/web"
)

var (
	errProfile = errors.New("there is no AWS profile with this name")
	errNoLogin = errors.New("there is no AWS login (use aws configure sso, or aws configure)")
	errExpired = errors.New("the AWS login has expired (use aws sso login)")
	errLoop    = errors.New("the AWS profile takes its login from itself")
	errProcess = errors.New("the AWS profile uses credential_process, which runs another program. credrun does not " +
		"allow that, so use a profile with another kind of login")
	errKind = errors.New("credrun does not support this kind of login in an AWS profile")
	errMFA  = errors.New("the AWS profile needs a code from a device (mfa_serial), which credrun does not support")
)

// login finds the user's keys, in the way that AWS's own tools do.
type login struct {
	profiles map[string]profile
	name     string // the profile to use, or "" for keys in the environment
	region   string
}

func newLogin(region, name string) (*login, error) {
	profiles, err := readFiles()
	if err != nil {
		return nil, err
	}

	name = cmp.Or(name, os.Getenv("AWS_PROFILE"))
	if name != "" && profiles[name] == nil {
		return nil, fmt.Errorf("%w: %s", errProfile, name)
	}

	// A profile that the user chose wins over keys in the environment.
	if name == "" && !environmentKeys().HasKeys() {
		name = "default"
	}

	region = cmp.Or(region, os.Getenv("AWS_REGION"), os.Getenv("AWS_DEFAULT_REGION"),
		profiles[cmp.Or(name, "default")]["region"])

	return &login{profiles: profiles, name: name, region: region}, nil
}

func environmentKeys() sdk.Credentials {
	return sdk.Credentials{
		AccessKeyID: os.Getenv("AWS_ACCESS_KEY_ID"), SecretAccessKey: os.Getenv("AWS_SECRET_ACCESS_KEY"),
		SessionToken: os.Getenv("AWS_SESSION_TOKEN"),
	}
}

func (l *login) keys(ctx context.Context) (sdk.Credentials, error) {
	if l.name == "" {
		return environmentKeys(), nil
	}

	return l.profileKeys(ctx, l.name, nil)
}

// profileKeys returns the keys of a profile. The users are the profiles that take theirs from it.
func (l *login) profileKeys(ctx context.Context, name string, users map[string]bool) (sdk.Credentials, error) {
	settings := l.profiles[name]
	source, role := settings["source_profile"], settings["role_arn"]

	keys := sdk.Credentials{
		AccessKeyID: settings["aws_access_key_id"], SecretAccessKey: settings["aws_secret_access_key"],
		SessionToken: settings["aws_session_token"],
	}

	switch {
	// A profile can name itself as the source of the keys for its role.
	case keys.HasKeys() && (role == "" || len(users) > 0):
		return keys, nil
	case role != "" && source != "":
		if users[name] {
			return sdk.Credentials{}, errLoop
		}

		if l.profiles[source] == nil {
			return sdk.Credentials{}, fmt.Errorf("%w: %s", errProfile, source)
		}

		if settings["mfa_serial"] != "" {
			return sdk.Credentials{}, errMFA
		}

		chain := map[string]bool{name: true}
		for user := range users {
			chain[user] = true
		}

		keys, err := l.profileKeys(ctx, source, chain)
		if err != nil {
			return sdk.Credentials{}, err
		}

		return assume(ctx, keys, cmp.Or(settings["region"], l.region), settings)
	case settings["sso_account_id"] != "":
		return l.singleSignOn(ctx, settings)
	case settings["credential_process"] != "":
		return sdk.Credentials{}, errProcess
	case role != "" || settings["login_session"] != "":
		return sdk.Credentials{}, errKind
	}

	return sdk.Credentials{}, errNoLogin
}

// send signs a request, and sends it.
func send(
	ctx context.Context, keys sdk.Credentials, service, region, address string, headers http.Header, body []byte,
) ([]byte, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, address+"/", bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("make request: %w", err)
	}

	request.Header = headers
	hash := sha256.Sum256(body)

	err = signer.NewSigner().SignHTTP(ctx, keys, request, hex.EncodeToString(hash[:]), service, region, time.Now())
	if err != nil {
		return nil, fmt.Errorf("sign request: %w", err)
	}

	return web.Send(request)
}

// assume exchanges keys for those of a role:
// https://docs.aws.amazon.com/STS/latest/APIReference/API_AssumeRole.html
func assume(ctx context.Context, keys sdk.Credentials, region string, settings profile) (sdk.Credentials, error) {
	address, err := endpoint("sts", region)
	if err != nil {
		return sdk.Credentials{}, err
	}

	form := url.Values{
		"Action": {"AssumeRole"}, "Version": {"2011-06-15"}, "RoleArn": {settings["role_arn"]},
		"RoleSessionName": {cmp.Or(settings["role_session_name"], "credrun")},
	}

	for setting, name := range map[string]string{"external_id": "ExternalId", "duration_seconds": "DurationSeconds"} {
		if settings[setting] != "" {
			form.Set(name, settings[setting])
		}
	}

	data, err := send(ctx, keys, "sts", region, address,
		http.Header{"Content-Type": {"application/x-www-form-urlencoded; charset=utf-8"}}, []byte(form.Encode()))
	if err != nil {
		return sdk.Credentials{}, fmt.Errorf("use role: %w", explainXML(err))
	}

	var answer struct {
		Keys struct{ AccessKeyId, SecretAccessKey, SessionToken string } `xml:"AssumeRoleResult>Credentials"`
	}

	if xml.Unmarshal(data, &answer) != nil {
		return sdk.Credentials{}, errAnswer
	}

	return checkKeys(answer.Keys.AccessKeyId, answer.Keys.SecretAccessKey, answer.Keys.SessionToken)
}

func checkKeys(id, secret, session string) (sdk.Credentials, error) {
	if id == "" || secret == "" || session == "" {
		return sdk.Credentials{}, errAnswer
	}

	return sdk.Credentials{AccessKeyID: id, SecretAccessKey: secret, SessionToken: session}, nil
}

func explainXML(err error) error {
	var status *web.Status
	if !errors.As(err, &status) {
		return err
	}

	var answer struct {
		Error struct{ Code, Message string }
	}
	if xml.Unmarshal(status.Body, &answer) != nil || answer.Error.Code == "" {
		return err
	}

	return refused(answer.Error.Code, answer.Error.Message)
}

// singleSignOn gets keys with the token that "aws sso login" keeps:
// https://docs.aws.amazon.com/singlesignon/latest/PortalAPIReference/API_GetRoleCredentials.html
func (l *login) singleSignOn(ctx context.Context, settings profile) (sdk.Credentials, error) {
	// The older form has these settings in the profile itself.
	name, region := settings["sso_start_url"], settings["sso_region"]
	if session := settings["sso_session"]; session != "" {
		name, region = session, l.profiles["sso-session "+session]["sso_region"]
	}

	address, err := endpoint("portal.sso", region)
	if err != nil {
		return sdk.Credentials{}, fmt.Errorf("sso_region: %w", err)
	}

	token, err := ssoToken(ctx, name, region)
	if err != nil {
		return sdk.Credentials{}, err
	}

	query := url.Values{"account_id": {settings["sso_account_id"]}, "role_name": {settings["sso_role_name"]}}

	data, err := web.Call(ctx, http.MethodGet, address+"/federation/credentials?"+query.Encode(),
		http.Header{"X-Amz-Sso_bearer_token": {token}}, nil)
	if err != nil {
		return sdk.Credentials{}, fmt.Errorf("use aws sso login if this lasts: %w", explain(err))
	}

	var answer struct {
		RoleCredentials struct{ AccessKeyID, SecretAccessKey, SessionToken string }
	}

	if json.Unmarshal(data, &answer) != nil {
		return sdk.Credentials{}, errAnswer
	}

	return checkKeys(answer.RoleCredentials.AccessKeyID, answer.RoleCredentials.SecretAccessKey, answer.RoleCredentials.SessionToken)
}

// ssoToken returns the token from the file that AWS's tools share. It lasts for an hour, so this
// gets a new one if it can, and keeps that in the same file, as those tools do.
func ssoToken(ctx context.Context, name, region string) (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("find home directory: %w", err)
	}

	sum := sha1.Sum([]byte(name)) //nolint:gosec // see the import
	path := filepath.Join(home, ".aws", "sso", "cache", hex.EncodeToString(sum[:])+".json")

	data, err := os.ReadFile(path) //nolint:gosec // the user's own AWS file
	if err != nil {
		return "", fmt.Errorf("%w: %w", errNoLogin, err)
	}

	var (
		all   map[string]any // the file has more than credrun knows, and that has to stay
		saved struct {
			AccessToken, RefreshToken, ClientID, ClientSecret string
			ExpiresAt                                         time.Time
		}
	)

	if json.Unmarshal(data, &saved) != nil || json.Unmarshal(data, &all) != nil {
		return "", errExpired
	}

	const margin = 5 * time.Minute

	left := time.Until(saved.ExpiresAt)
	if left > margin {
		return saved.AccessToken, nil
	}

	if saved.RefreshToken == "" {
		if left > 0 {
			return saved.AccessToken, nil
		}

		return "", errExpired
	}

	fresh, err := refresh(ctx, region, map[string]string{
		"clientId": saved.ClientID, "clientSecret": saved.ClientSecret,
		"grantType": "refresh_token", "refreshToken": saved.RefreshToken,
	})
	if err != nil {
		return "", err
	}

	all["accessToken"] = fresh.AccessToken
	all["expiresAt"] = time.Now().Add(time.Duration(fresh.ExpiresIn) * time.Second).UTC().Format(time.RFC3339)

	if fresh.RefreshToken != "" {
		all["refreshToken"] = fresh.RefreshToken
	}

	if data, err = json.Marshal(all); err == nil {
		err = atomicfile.Write(path, data)
	}

	if err != nil {
		return "", fmt.Errorf("keep the AWS login: %w", err)
	}

	return fresh.AccessToken, nil
}

type freshToken struct {
	AccessToken, RefreshToken string
	ExpiresIn                 int
}

// refresh exchanges a token:
// https://docs.aws.amazon.com/singlesignon/latest/OIDCAPIReference/API_CreateToken.html
func refresh(ctx context.Context, region string, request map[string]string) (freshToken, error) {
	var fresh freshToken

	address, err := endpoint("oidc", region)
	if err != nil {
		return fresh, err
	}

	body, _ := json.Marshal(request) // cannot fail, because it has only text

	data, err := web.Call(ctx, http.MethodPost, address+"/token", http.Header{"Content-Type": {"application/json"}}, body)

	var status *web.Status
	if errors.As(err, &status) {
		return fresh, errExpired
	}

	if err != nil {
		return fresh, err
	}

	if json.Unmarshal(data, &fresh) != nil || fresh.AccessToken == "" {
		return fresh, errAnswer
	}

	return fresh, nil
}
