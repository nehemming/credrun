//go:build unix

package cli_test

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/nehemming/credrun/internal/config"
	"github.com/nehemming/credrun/internal/drivers"
	"github.com/nehemming/credrun/internal/provider/onepassword/sdktest"
)

func TestConfigVariable(t *testing.T) {
	f := setup(t)
	other := filepath.Join(f.project, "other.yaml")
	f.write(other, "programs: {other: {env: {A: b}}}")

	if out := f.want(0, []string{"config", "location"}); out != f.config+"\n" {
		t.Errorf("got %q", out)
	}

	t.Setenv("CREDRUN_CONFIG", other)
	f.want(0, []string{"ls"}, "other")
	f.want(0, []string{"config", "location"}, other)

	// The option wins.
	f.want(0, []string{"--config", f.config, "config", "location"}, f.config)
}

func TestConfigLocationAndShow(t *testing.T) {
	f := setup(t)

	// A broken file has to be easy to find and to look at.
	f.write(f.config, "nope: 1\n# end")

	if out := f.want(0, []string{"config", "show"}); out != "nope: 1\n# end" {
		t.Errorf("got %q", out)
	}

	f.remove(f.config)
	f.want(0, []string{"config", "location"}, f.config)
	f.want(1, []string{"config", "show"}, "credrun init")
	f.want(1, []string{"--config", f.project, "config", "show"}, "read configuration")

	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}

	if out := f.want(0, []string{"--config", "x.yaml", "config", "location"}); out != filepath.Join(dir, "x.yaml")+"\n" {
		t.Errorf("got %q", out)
	}
}

// TestTimeout has a password manager that never answers, and ignores cancellation.
func TestTimeout(t *testing.T) {
	for _, args := range [][]string{
		{"--timeout", "300ms", "sh"}, {"run", "--timeout=300ms", "sh"}, {"--timeout=300ms", "check"}, {"check", "--timeout=300ms"},
	} {
		f := setup(t)
		f.app.Change(func(s *sdktest.State) { s.Hang = true })

		started := time.Now()
		if out := f.want(124, args, "no answer in time: stopped after 300ms"); strings.Contains(out, "FAILED") {
			t.Errorf("got:\n%s", out)
		}

		if f.started != nil || time.Since(started) > 5*time.Second {
			t.Errorf("%q did not stop", args)
		}
	}
}

func TestTimeoutNotReached(t *testing.T) {
	f := setup(t)
	f.want(0, []string{"--timeout", "60", "sh"})
	f.wantEnv("GH_TOKEN=hunter2-github")

	for _, wrong := range []string{"0", "-1s", "soon", "", "99999999999999999999"} {
		f.want(2, []string{"--timeout=" + wrong, "sh"}, "--timeout: needs a time, such as 30s")
	}
}

// TestTimeoutOfCheck makes sure that the option of the command wins, even if it allows more time.
func TestTimeoutOfCheck(t *testing.T) {
	f := setup(t)
	f.app.Change(func(s *sdktest.State) { s.Hang = true })
	f.want(124, []string{"--timeout=100ms", "check", "--timeout=400ms"}, "stopped after 400ms")
}

// TestTimeoutQuestion has nobody to answer a question.
func TestTimeoutQuestion(t *testing.T) {
	f := setup(t)

	nobody, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _, _ = writer.Close(), nobody.Close() })

	f.input = nobody
	f.writeProject("programs: {sh: {env: {A: b}}}")
	f.want(124, []string{"--timeout=100ms", "trust"}, "[y/N]", "stopped after 100ms")
	f.want(124, []string{"--timeout=100ms", "provider", "configure", "new", "--type=google"}, "stopped after 100ms")

	f.write(f.config, "providers: {keeper: {}}")
	f.want(124, []string{"--timeout=100ms", "provider", "login", "keeper"}, "One-time token", "stopped after 100ms")
}

// TestTimeoutDocker makes sure that no container is left behind.
func TestTimeoutDocker(t *testing.T) {
	f, log := setupDocker(t)
	f.app.Change(func(s *sdktest.State) { s.Hang = true })

	f.want(124, []string{"--timeout=300ms", "docker", "run", "postgres"}, "stopped after 300ms")

	if f.started != nil || !strings.HasSuffix(f.read(log), "\nrm abc123\n") {
		t.Errorf("the container was left behind:\n%s", f.read(log))
	}

	f.want(124, []string{"--timeout=300ms", "--env=prod", "docker", "compose", "up"}, "stopped after 300ms")
}

// TestCookbook runs the commands that it shows, for every type, and checks that the guides have them.
func TestCookbook(t *testing.T) {
	word := regexp.MustCompile(`[^\s"]*"[^"]*"|\S+`)

	for _, driver := range drivers.All() {
		t.Run(driver.Type, func(t *testing.T) {
			guide := read(t, "../../"+page(driver.Type))
			f := setup(t)
			f.remove(f.config)

			text := f.want(0, []string{"cookbook", driver.Type}, driver.Title, driver.Address)
			ran := 0

			f.want(0, []string{"init"})

			for _, line := range strings.Split(text, "\n") {
				args := word.FindAllString(line, -1)
				if len(args) < 3 || args[0] != "credrun" || args[1] == "check" || args[2] == "login" {
					continue
				}

				if args[1] == "provider" && !strings.Contains(guide, strings.TrimSpace(line)) {
					t.Errorf("the guide does not have %q", line)
				}

				for i := range args {
					args[i] = strings.ReplaceAll(args[i], `"`, "")
				}

				f.want(0, args[1:])

				ran++
			}

			if ran != 3 {
				t.Errorf("ran %d commands", ran)
			}

			if recipe := driver.Recipe; !strings.Contains(guide, recipe.Ref) || !strings.Contains(guide, strings.ReplaceAll(recipe.Login, "NAME", driver.Type)) {
				t.Error("the guide has another address or login")
			}

			f.want(0, []string{"secret", "add", "--help"}, "--provider "+driver.Type+` --ref "`+driver.Recipe.Ref)
		})
	}
}

func TestCookbookNames(t *testing.T) {
	f := setup(t)

	// Without a name, it has the providers that are enabled, by their own names.
	out := f.want(0, []string{"cookbook"}, "credrun provider configure personal --type vault", "secret add database --provider work", `"account=My Family"`)
	if strings.Contains(out, "Azure") {
		t.Errorf("got:\n%s", out)
	}

	f.want(1, []string{"cookbook", "nope"}, `type "nope"`)

	f.remove(f.config)
	f.want(0, []string{"cookbook"}, "Azure", "Keeper", "credrun provider login keeper")

	f.write(f.config, "nope: 1")
	f.want(1, []string{"cookbook"}, "nope")
}

func TestScan(t *testing.T) {
	f := setup(t)
	f.write("shop/.env", "API_KEY=hunter2-a\nDEBUG=true\nAPI_KEY=hunter2-b\napi_key=hunter2-c\n")
	f.write("other/shop/.env.prod", "API_KEY=hunter2-d\n")
	f.write("more/shop/.env", "API_KEY=hunter2-e\n")
	f.write("run\n.sh", "curl https://me:hunter2@example.com\n")

	f.want(0, []string{"scan", "."}, "shop/.env:1", "API_KEY", "the name is like", `run\n.sh:1`, "(none)")
	f.want(0, []string{"scan", "--provider", "work", "shop/.env"}, "provider: work", "op://Private/shop/API_KEY")

	for _, driver := range drivers.All() {
		text := f.want(0, []string{"scan", "--provider", driver.Type, "."},
			"shop-api-key:", "shop-2-api-key:", "shop-2-api-key-2:", "shop-prod-api-key:", "SECRET_LINE_1:")

		settings := ""
		for _, setting := range driver.Recipe.Settings {
			name, value, _ := strings.Cut(setting, "=")
			settings += "    " + name + ": " + value + "\n"
		}

		f.write("new.yaml", "providers:\n  "+driver.Type+":\n    enabled: true\n"+settings+text)
		f.want(0, []string{"--config", "new.yaml", "ls"}, "shop-prod")

		cfg, err := config.Load("new.yaml")
		if err != nil {
			t.Fatal(err)
		}

		source, err := drivers.Open(cfg, driver.Type)
		if err != nil {
			t.Fatal(err)
		}

		refs := map[string]bool{}

		for name := range cfg.Secrets {
			place, err := cfg.Locate(name, "")
			if err != nil {
				t.Fatal(err)
			}

			if err := source.CheckReference(place.Ref); err != nil {
				t.Errorf("%s: %q: %v", driver.Type, place.Ref, err)
			}

			if refs[strings.ToLower(place.Ref)] {
				t.Errorf("%s: %q is there twice", driver.Type, place.Ref)
			}

			refs[strings.ToLower(place.Ref)] = true
		}
	}
}

// TestScanLongNames makes sure that the names it makes up are not too long for a configuration.
func TestScanLongNames(t *testing.T) {
	f := setup(t)
	long := strings.Repeat("a", 120)
	f.write(long+".sh", "TOKEN=hunter2\n")
	f.write(long+"b.sh", "TOKEN=hunter2\n")

	f.write("new.yaml", "providers: {vault: {address: 'https://example.com'}}\n"+f.want(0, []string{"scan", "--provider", "vault", "."}))
	f.want(0, []string{"--config", "new.yaml", "ls"}, "aaa-2 ")
}

func TestScanErrors(t *testing.T) {
	f := setup(t)
	f.write("empty.sh", "echo hello\n")
	f.write("binary.sh", "TOKEN=hunter2\x00")
	f.write("good.sh", "TOKEN=hunter2\n")

	f.want(0, []string{"scan", "empty.sh"}, "found nothing")
	f.want(1, []string{"scan", "nope"}, "no such file")
	f.want(1, []string{"scan", "good.sh", "nope"}, "good.sh:1", "no such file")
	f.want(1, []string{"scan", "--provider=nope", "."}, `type "nope"`)

	// What can be read is still in the report.
	f.want(1, []string{"scan", "."}, "good.sh:1", "skipped binary.sh: it is not plain text", "could not be scanned")

	f.write(f.config, "nope: 1")
	f.want(1, []string{"scan", "--provider=vault", "."}, "nope")
}
