package aws_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/nehemming/credrun/internal/provider"
	"github.com/nehemming/credrun/internal/provider/aws"
	"github.com/nehemming/credrun/internal/provider/providertest"
)

const (
	keys    = "aws_access_key_id = " + providertest.AWSKeyID + "\naws_secret_access_key = " + providertest.AWSSecret + "\n"
	region  = "region = " + providertest.AWSRegion + "\n"
	role    = "role_arn = " + providertest.AWSRole + "\nexternal_id = " + providertest.AWSExternal + "\n"
	account = "sso_account_id = " + providertest.AWSAccount + "\nsso_role_name = developer\n"
	session = "[sso-session corp]\nsso_region = " + providertest.AWSSSORegion + "\nsso_start_url = https://example.awsapps.com/start\n"
	start   = "https://example.awsapps.com/start"
)

// read reads one secret, and returns the error for it.
func read(t *testing.T, region, profile string) error {
	t.Helper()

	source, err := aws.New(region, profile)
	if err != nil {
		t.Fatal(err)
	}

	results, err := source.Resolve(t.Context(), []string{"app/plain"})
	if err != nil {
		return err
	}

	if results[0].Err == nil && results[0].Value != providertest.Password {
		t.Errorf("got %q", results[0].Value)
	}

	return results[0].Err
}

func TestResolve(t *testing.T) {
	fake := providertest.ServeAWS(t)
	fake.Write("config", "[default]\n"+region+keys)

	source, err := aws.Driver().New(provider.Settings{})
	if err != nil {
		t.Fatal(err)
	}

	refs := []string{
		"app/plain", "app/json#password", "app/json#port", "app/binary",
		"arn:aws:secretsmanager:eu-west-2:123456789012:secret:app/plain",
	}
	want := []string{providertest.Password, providertest.Password, "5432", providertest.Password, providertest.Password}
	wrong := map[string]string{
		"gone": "ResourceNotFoundException: Secrets Manager can't find", "app/denied": "AccessDeniedException: User is not", "a b": "has a space",
	}

	for ref := range wrong {
		refs = append(refs, ref)
	}

	results, err := source.Resolve(t.Context(), refs)
	if err != nil {
		t.Fatal(err)
	}

	for i, result := range results {
		if i < len(want) {
			if result.Value != want[i] || result.Err != nil {
				t.Errorf("%s: got %q, %v", refs[i], result.Value, result.Err)
			}
		} else if result.Err == nil || !strings.Contains(result.Err.Error(), wrong[refs[i]]) {
			t.Errorf("%s: got %v, want %q", refs[i], result.Err, wrong[refs[i]])
		}
	}
}

// TestLogins reads a secret with each kind of login.
func TestLogins(t *testing.T) {
	for name, test := range map[string]struct {
		config, credentials string
		env                 map[string]string
		profile, region     string
		used                string
	}{
		"environment": {
			env:  map[string]string{"AWS_ACCESS_KEY_ID": "AKIDUSER", "AWS_SECRET_ACCESS_KEY": "hunter2-user", "AWS_REGION": "eu-west-2"},
			used: "AKIDUSER",
		},
		"environment, with the region of the usual profile": {
			config: "[default]\n" + region,
			env:    map[string]string{"AWS_ACCESS_KEY_ID": "AKIDUSER", "AWS_SECRET_ACCESS_KEY": "hunter2-user"},
			used:   "AKIDUSER",
		},
		"credentials file wins": {
			config:      "[profile work]\n" + region + "aws_access_key_id = old\naws_secret_access_key = old\n",
			credentials: "[work]\n" + keys, profile: "work", used: "AKIDUSER",
		},
		"only a credentials file": {credentials: "[default]\n" + keys, region: "eu-west-2", used: "AKIDUSER"},
		"a profile wins over the environment": {
			config: "[profile work]\n" + region + keys, used: "AKIDUSER",
			env: map[string]string{"AWS_PROFILE": "work", "AWS_ACCESS_KEY_ID": "other", "AWS_SECRET_ACCESS_KEY": "x", "AWS_SESSION_TOKEN": "x"},
		},
		"single sign-on": {
			config: "[profile dev]\n" + region + "sso_session = corp\n" + account + session, profile: "dev", used: "ASIASSO",
		},
		"older single sign-on": {
			config:  "[profile dev]\n" + region + account + "sso_region = " + providertest.AWSSSORegion + "\nsso_start_url = " + start + "\n",
			profile: "dev", used: "ASIASSO",
		},
		"role": {
			config:  "[profile base]\n" + keys + "[profile admin]\n" + region + role + "source_profile = base\nduration_seconds = 900\n",
			profile: "admin", used: "ASIAROLE900",
		},
		"role from single sign-on": {
			config:  "[profile dev]\nsso_session = corp\n" + account + session + "[profile admin]\n" + region + role + "source_profile = dev\n",
			profile: "admin", used: "ASIAROLE",
		},
		"role from the same profile": {
			config: "[default]\n" + region + role + "source_profile = default\n" + keys, used: "ASIAROLE",
		},
		"file with everything odd that AWS allows": {
			config: "stray = 1\n# note\n\t[ profile  'my work' ] ; note\n\tREGION=eu-west-2 # note\nnonsense\ns3 =\n  region = nested\n" +
				"aws_access_key_id : AKIDUSER\n  aws_secret_access_key = hunter2-user\t; note\n",
			profile: "my work", used: "AKIDUSER",
		},
	} {
		t.Run(name, func(t *testing.T) {
			fake := providertest.ServeAWS(t)
			fake.SignIn("corp", time.Hour, false)
			fake.SignIn(start, time.Minute, false)

			if test.config != "" {
				fake.Write("config", test.config)
			}

			if test.credentials != "" {
				fake.Write("credentials", test.credentials)
			}

			for variable, value := range test.env {
				t.Setenv(variable, value)
			}

			if err := read(t, test.region, test.profile); err != nil {
				t.Fatal(err)
			}

			if !slices.Equal(fake.Used, []string{test.used}) {
				t.Errorf("used %q", fake.Used)
			}
		})
	}
}

// TestRefresh gets a new token for single sign-on when the old one has expired, and shares it.
func TestRefresh(t *testing.T) {
	fake := providertest.ServeAWS(t)
	fake.Write("config", "[default]\n"+region+"sso_session = corp\n"+account+session)
	fake.SignIn("corp", -time.Hour, true)

	if err := read(t, "", ""); err != nil {
		t.Fatal(err)
	}

	var saved struct {
		AccessToken, RefreshToken, StartURL, RegistrationExpiresAt string
		ExpiresAt                                                  time.Time
	}
	if err := json.Unmarshal([]byte(fake.Read(providertest.TokenFile("corp"))), &saved); err != nil {
		t.Fatal(err)
	}

	if saved.AccessToken != "hunter2-token-new" || saved.RefreshToken != "hunter2-refresh-new" || saved.StartURL != start ||
		saved.RegistrationExpiresAt == "" || time.Until(saved.ExpiresAt) < 50*time.Minute {
		t.Errorf("saved %+v", saved)
	}

	// The new token is used until it expires.
	if err := read(t, "", ""); err != nil || fake.Token != "hunter2-token-new" {
		t.Errorf("got %v, and the token is %s", err, fake.Token)
	}

	fake.SignIn("corp", -time.Hour, true)
	fake.Refresh = "revoked"

	if err := read(t, "", ""); err == nil || !strings.Contains(err.Error(), "aws sso login") {
		t.Errorf("got %v", err)
	}
}

func TestLoginErrors(t *testing.T) {
	sso := "[default]\n" + region + "sso_session = corp\n" + account

	for name, test := range map[string]struct{ config, region, profile, want string }{
		"no region":             {"[default]\n" + keys, "", "", "set region"},
		"bad region":            {"[default]\n" + keys + "region = evil.com/\n", "", "", "region is not valid"},
		"no files":              {"", "eu-west-2", "", "aws configure"},
		"no such profile":       {"[default]\n" + keys, "eu-west-2", "none", "no AWS profile with this name: none"},
		"no source":             {"[default]\nrole_arn = x\nsource_profile = none\n", "eu-west-2", "", "with this name: none"},
		"loop":                  {"[default]\nrole_arn = x\nsource_profile = b\n[profile b]\nrole_arn = x\nsource_profile = default\n", "eu-west-2", "", "itself"},
		"runs a program":        {"[default]\ncredential_process = /bin/evil\n", "eu-west-2", "", "runs another program"},
		"source runs a program": {"[default]\nrole_arn = x\nsource_profile = b\n[profile b]\ncredential_process = /bin/evil\n", "eu-west-2", "", "runs another program"},
		"other login":           {"[default]\nlogin_session = x\n", "eu-west-2", "", "does not support this kind"},
		"needs a code":          {"[default]\n" + role + "source_profile = b\nmfa_serial = x\n[profile b]\n" + keys, "eu-west-2", "", "mfa_serial"},
		"role refused":          {"[default]\nrole_arn = x\nsource_profile = b\n[profile b]\n" + keys, "eu-west-2", "", "use role: AWS refused: AccessDenied"},
		"role in a bad region":  {"[default]\nregion = x\nrole_arn = x\nsource_profile = b\n[profile b]\n" + keys, "eu-west-2", "", "region is not valid"},
		"wrong keys":            {"[default]\naws_access_key_id = AKIDUSER\naws_secret_access_key = wrong\n", "eu-west-2", "", "UnrecognizedClientException"},
		"no session":            {sso, "", "", "sso_region: set region"},
		"not signed in":         {sso + "[sso-session other]\n" + strings.Replace(session, "corp", "corp", 1), "", "", "aws configure sso"},
	} {
		t.Run(name, func(t *testing.T) {
			fake := providertest.ServeAWS(t)
			fake.Write("config", test.config)

			if err := read(t, test.region, test.profile); err == nil || !strings.Contains(err.Error(), test.want) || strings.Contains(err.Error(), "hunter2") {
				t.Errorf("got %v, want %q", err, test.want)
			}
		})
	}

	fake := providertest.ServeAWS(t)
	fake.Write("config", sso+session)
	fake.Write(providertest.TokenFile("corp"), "hunter2")

	if err := read(t, "", ""); err == nil || !strings.Contains(err.Error(), "aws sso login") {
		t.Errorf("got %v", err)
	}

	fake.SignIn("corp", -time.Hour, false)

	if err := read(t, "", ""); err == nil || !strings.Contains(err.Error(), "has expired") {
		t.Errorf("got %v", err)
	}

	fake.SignIn("corp", time.Hour, false)
	fake.Token = "changed"

	if err := read(t, "", ""); err == nil || !strings.Contains(err.Error(), "UnauthorizedException: Session token") {
		t.Errorf("got %v", err)
	}
}

func TestBrokenAnswers(t *testing.T) {
	expired := "[default]\n" + region + "sso_session = corp\n" + account + session
	assumed := "[default]\n" + region + role + "source_profile = b\n[profile b]\n" + keys

	for _, test := range []struct {
		host, config, text string
		status             int
		want               string
	}{
		{"secretsmanager.eu-west-2", "[default]\n" + region + keys, "hunter2", http.StatusOK, "answer is not valid"},
		{"secretsmanager.eu-west-2", "[default]\n" + region + keys, "hunter2", http.StatusBadGateway, "502"},
		{"sts.eu-west-2", assumed, "hunter2", http.StatusOK, "answer is not valid"},
		{"sts.eu-west-2", assumed, "<a/>", http.StatusOK, "answer is not valid"},
		{"sts.eu-west-2", assumed, "hunter2", http.StatusBadGateway, "502"},
		{"oidc.eu-west-1", expired, "hunter2", http.StatusOK, "answer is not valid"},
		{"oidc.eu-west-1", expired, "", http.StatusTemporaryRedirect, "expired"},
		{"portal.sso.eu-west-1", expired, "hunter2", http.StatusOK, "answer is not valid"},
	} {
		fake := providertest.ServeAWS(t)
		fake.Write("config", test.config)
		fake.SignIn("corp", -time.Hour, true)
		providertest.Serve(t, map[string]http.Handler{test.host + ".amazonaws.com": providertest.Broken(test.status, test.text)})

		if err := read(t, "", ""); err == nil || !strings.Contains(err.Error(), test.want) || strings.Contains(err.Error(), "hunter2") {
			t.Errorf("%s: got %v, want %q", test.host, err, test.want)
		}
	}
}

// TestRegions makes sure that keys go only to AWS, wherever a region's name comes from.
func TestRegions(t *testing.T) {
	for region, host := range map[string]string{
		"cn-north-1": "secretsmanager.cn-north-1.amazonaws.com.cn", "us-gov-west-1": "secretsmanager.us-gov-west-1.amazonaws.com",
		"eusc-de-east-1": "secretsmanager.eusc-de-east-1.amazonaws.eu",
	} {
		fake := providertest.ServeAWS(t)
		fake.Write("config", "[default]\n"+keys)
		providertest.Serve(t, map[string]http.Handler{host: providertest.Broken(http.StatusTeapot, "")})

		if err := read(t, region, ""); err == nil || !strings.Contains(err.Error(), "418") {
			t.Errorf("%s: got %v", region, err)
		}
	}

	for _, region := range []string{"evil.com/", "eu-west-2.evil.com", "eu-west-2@evil", "EU-WEST-2"} {
		if _, err := aws.New(region, ""); !errors.Is(err, provider.ErrSettings) {
			t.Errorf("%s: got %v", region, err)
		}
	}
}

func TestCancel(t *testing.T) {
	fake := providertest.ServeAWS(t)
	fake.Write("config", "[default]\n"+region+keys)
	providertest.Serve(t, map[string]http.Handler{"secretsmanager.eu-west-2.amazonaws.com": providertest.Hanging()})

	source, err := aws.New("", "")
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancelCause(t.Context())
	time.AfterFunc(20*time.Millisecond, func() { cancel(io.ErrNoProgress) })

	if _, err := source.Check(ctx, []string{"app/plain"}); !errors.Is(err, io.ErrNoProgress) {
		t.Errorf("got %v", err)
	}
}

func TestUnreadableFiles(t *testing.T) {
	for _, name := range []string{"config", "credentials"} {
		fake := providertest.ServeAWS(t)
		fake.Write(filepath.Join(name, "x"), "")

		if err := read(t, "eu-west-2", ""); err == nil || !strings.Contains(err.Error(), "read AWS configuration") {
			t.Errorf("got %v", err)
		}
	}

	t.Setenv("HOME", "")
	t.Setenv("USERPROFILE", "")

	if err := read(t, "eu-west-2", ""); err == nil || !strings.Contains(err.Error(), "home directory") {
		t.Errorf("got %v", err)
	}
}

// TestLockedToken cannot keep a new token, so it must say so: the old one no longer works.
func TestLockedToken(t *testing.T) {
	fake := providertest.ServeAWS(t)
	fake.Write("config", "[default]\n"+region+"sso_session = corp\n"+account+session)
	fake.SignIn("corp", -time.Hour, true)

	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}

	directory := filepath.Join(home, ".aws", "sso", "cache")
	if err := os.Chmod(directory, 0o500); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = os.Chmod(directory, 0o700) })

	if file, err := os.CreateTemp(directory, "x"); err == nil {
		_ = file.Close()

		t.Skip("this user can write anywhere")
	}

	if err := read(t, "", ""); err == nil || !strings.Contains(err.Error(), "keep the AWS login") {
		t.Errorf("got %v", err)
	}
}
