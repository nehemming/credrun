//go:build unix

package cli_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/nehemming/credrun/internal/provider/providertest"
)

// TestSeveralProviders gives one program secrets from every password manager that needs no
// browser and no app, all in one run. The commands are the ones that a user would type.
func TestSeveralProviders(t *testing.T) {
	f := setup(t)

	aws, google := providertest.ServeAWS(t), providertest.ServeGoogle(t)
	google.Login(google.User())
	providertest.ServeVault(t) // this has to be last, because the login is in the home directory it makes

	f.remove(f.config)
	aws.Write("config", "[profile dev]\nregion = eu-west-2\naws_access_key_id = "+providertest.AWSKeyID+
		"\naws_secret_access_key = "+providertest.AWSSecret+"\n")
	t.Setenv("AWS_CONFIG_FILE", aws.Path("config"))
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())

	for _, line := range []string{
		"init",
		"provider configure aws --set profile=dev",
		"provider configure google --set project=" + providertest.GoogleProject,
		"provider configure vault --set address=" + providertest.VaultAddress,
		"secret add one --ref app/json#password",
		"secret add two --provider google --ref plain/3",
		"secret add three --provider vault --ref team/kv/app/db#port",
		"add sh --secret ONE=one --secret TWO=two --secret THREE=three",
		"check",
		"sh",
	} {
		f.want(0, strings.Fields(line))
	}

	f.wantEnv("ONE="+providertest.Password, "TWO="+providertest.Older, "THREE=5432")

	// One that does not answer stops the program, and the message says which.
	providertest.Serve(t, map[string]http.Handler{"secretmanager.googleapis.com": providertest.Broken(http.StatusBadGateway, "hunter2")})
	f.want(1, []string{"sh"}, `provider "google"`, "502")

	if f.started != nil {
		t.Error("the program was started")
	}
}
