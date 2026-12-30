package config_test

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/nehemming/credrun/internal/config"
	"github.com/nehemming/credrun/internal/privatefile"
)

const example = `
providers:
  personal: {type: azure, vault: my-vault}
  work: {type: other}
secrets:
  github: {provider: personal, ref: github-token/0123}
  aws:
    provider: personal
    environments:
      dev: {ref: dev-address}
      prod: {provider: work, ref: prod address}
shared:
  aws:
    secrets: {KEY: aws}
    env: {REGION: eu-west-2, DEBUG: true, PORT: 8080}
  other:
    env: {KEY: replaced, EXTRA: x}
programs:
  gh:
    secrets: {GH_TOKEN: github}
  terraform:
    include: [aws, other]
    env: {REGION: us-east-1}
`

func writeFiles(t *testing.T, files map[string]string) string {
	t.Helper()

	dir := t.TempDir()

	for name, text := range files {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}

		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	return dir
}

func parse(t *testing.T, text string) *config.Config {
	t.Helper()

	cfg, err := config.Parse("/c/config.yaml", []byte(text))
	if err != nil {
		t.Fatal(err)
	}

	return cfg
}

func TestLoad(t *testing.T) {
	path := filepath.Join(writeFiles(t, map[string]string{"c.yaml": example}), "c.yaml")

	cfg, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}

	if cfg.Path != path || cfg.Providers["personal"].Type != "azure" || cfg.Providers["personal"].Settings["vault"] != "my-vault" {
		t.Errorf("got %+v", cfg)
	}

	want := []config.Variable{{Name: "GH_TOKEN", Secret: "github"}}
	if got := cfg.Programs["gh"].Variables; !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v", got)
	}
}

func TestProviders(t *testing.T) {
	cfg := parse(t, "providers: {a: {type: x}, b: {enabled: true}, c: {enabled: false, account: }, d: }")

	want := map[string]config.Provider{
		"a": {Type: "x"}, "b": {Type: "b"}, "c": {Type: "c", Disabled: true, Settings: map[string]string{"account": ""}}, "d": {Type: "d"},
	}
	if !reflect.DeepEqual(cfg.Providers, want) {
		t.Errorf("got %+v", cfg.Providers)
	}
}

func TestLoadErrors(t *testing.T) {
	dir := writeFiles(t, map[string]string{"open": "", "secret": ""})

	if _, err := config.Load(filepath.Join(dir, "missing")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("missing: got %v", err)
	}

	if runtime.GOOS == "windows" {
		return // it has access lists, which the tests of privatefile change
	}

	open := filepath.Join(dir, "open")
	if err := os.Chmod(open, 0o620); err != nil {
		t.Fatal(err)
	}

	if _, err := config.Load(open); !errors.Is(err, privatefile.ErrPermissions) {
		t.Errorf("open to others: got %v", err)
	}

	unreadable := filepath.Join(dir, "secret")
	if err := os.Chmod(unreadable, 0); err != nil {
		t.Fatal(err)
	}

	if _, err := config.Load(unreadable); !errors.Is(err, os.ErrPermission) {
		t.Errorf("unreadable: got %v", err)
	}
}

func TestSharedBlocks(t *testing.T) {
	got := map[string]string{}
	for _, v := range parse(t, example).Programs["terraform"].Variables {
		got[v.Name] = v.Value
	}

	// The program wins over its blocks, and a later block wins over an earlier one.
	want := map[string]string{"KEY": "replaced", "REGION": "us-east-1", "DEBUG": "true", "PORT": "8080", "EXTRA": "x"}
	for name, value := range want {
		if got[name] != value {
			t.Errorf("%s is %q, want %q", name, got[name], value)
		}
	}
}

func TestLocate(t *testing.T) {
	cfg := parse(t, example)

	for _, test := range []struct{ secret, env, want string }{
		{"github", "", "personal: github-token/0123"},
		{"github", "prod", "personal: github-token/0123"},
		{"aws", "dev", "personal: dev-address"},
		{"aws", "prod", "work: prod address"},
	} {
		got, err := cfg.Locate(test.secret, test.env)
		if err != nil || got.String() != test.want {
			t.Errorf("%s in %q: got %q, %v", test.secret, test.env, got, err)
		}
	}

	for _, env := range []string{"", "staging"} {
		_, err := cfg.Locate("aws", env)
		if !errors.Is(err, config.ErrEnvironment) || !strings.Contains(err.Error(), "dev, prod") {
			t.Errorf("env %q: got %v", env, err)
		}
	}

	if _, err := cfg.Locate("nope", ""); !errors.Is(err, config.ErrUnknownSecret) {
		t.Errorf("unknown: got %v", err)
	}
}

func TestParseEmpty(t *testing.T) {
	if cfg := parse(t, ""); len(cfg.Programs) != 0 {
		t.Errorf("got %+v", cfg)
	}
}

func TestParseErrors(t *testing.T) {
	const providers = "providers: {p: {type: x}}\n"

	for name, text := range map[string]string{
		"not YAML":             "a: [",
		"wrong shape":          "programs: 3",
		"misspelled section":   "secret: {}",
		"misspelled setting":   "programs: {a: {secret: {}}}",
		"two documents":        "programs: {}\n---\nprograms: {}",
		"provider name":        "providers: {a b: {type: x}}",
		"provider enabled":     "providers: {p: {enabled: perhaps}}",
		"secret name":          providers + "secrets: {a.b: {provider: p, ref: i}}",
		"secret provider":      providers + "secrets: {s: {ref: i}}",
		"secret bad provider":  providers + "secrets: {s: {provider: q, ref: i}}",
		"secret ref":           providers + "secrets: {s: {provider: p}}",
		"ref and environments": providers + "secrets: {s: {provider: p, ref: i, environments: {d: {ref: j}}}}",
		"environment name":     providers + "secrets: {s: {provider: p, environments: {a b: {ref: j}}}}",
		"environment ref":      providers + "secrets: {s: {provider: p, environments: {d: {}}}}",
		"program name empty":   `programs: {"": {}}`,
		"program name long":    "programs: {" + strings.Repeat("a", 101) + ": {}}",
		"program name dash":    "programs: {-x: {}}",
		"program name space":   "programs: {a b: {}}",
		"program name control": `programs: {"a\x1b": {}}`,
		"unknown secret":       "programs: {a: {secrets: {A: s}}}",
		"address as a name":    "programs: {a: {secrets: {A: s.f}}}",
		"unprintable ref":      providers + `secrets: {s: {provider: p, ref: "a\x1b"}}`,
		"bad variable":         "programs: {a: {env: {A-B: x}}}",
		"bad secret variable":  providers + "secrets: {s: {provider: p, ref: i}}\nprograms: {a: {secrets: {1A: s}}}",
		"variable set twice":   "programs: {a: {secrets: {A: s}, env: {A: x}}}",
		"unknown block":        "programs: {a: {include: [b]}}",
		"nested block":         "shared: {a: {include: [b]}, b: {}}",
		"mistake in block":     "shared: {a: {env: {A-B: x}}}",
		"no template":          "programs: {a: {files: {A: {}}}}",
	} {
		t.Run(name, func(t *testing.T) {
			_, err := config.Parse("/c/config.yaml", []byte(text))
			if !errors.Is(err, config.ErrInvalid) || !strings.Contains(err.Error(), "/c/config.yaml") {
				t.Errorf("got %v", err)
			}
		})
	}
}

func TestTemplates(t *testing.T) {
	const providers = "providers: {p: {type: x}}\nsecrets: {user: {provider: p, ref: i}, password: {provider: p, ref: j}}\n"

	load := func(t *testing.T, template string) (*config.Config, error) {
		t.Helper()

		dir := writeFiles(t, map[string]string{
			"c.yaml":       providers + "programs: {app: {files: {CONF: {template: app.ini.tmpl}}}}",
			"app.ini.tmpl": template,
		})

		return config.Load(filepath.Join(dir, "c.yaml"))
	}

	t.Run("render", func(t *testing.T) {
		cfg, err := load(t, `user={{ secret "user" }} pw={{ secret "password" | printf "%q" }}`)
		if err != nil {
			t.Fatal(err)
		}

		if names := cfg.Programs["app"].Secrets(); !reflect.DeepEqual(names, []string{"password", "user"}) {
			t.Errorf("got %v", names)
		}

		template := cfg.Programs["app"].Variables[0].Template
		if template.FileName() != "app.ini" {
			t.Errorf("file name %q", template.FileName())
		}

		// Rendering twice shows that a run does not change the template.
		for range 2 {
			got, err := template.Render(func(name string) string { return "<" + name + ">" })
			if err != nil || got != `user=<user> pw="<password>"` {
				t.Errorf("got %q, %v", got, err)
			}
		}
	})

	for name, template := range map[string]string{
		"syntax":         "{{",
		"bad reference":  `{{ secret "a.b" }}`,
		"unknown secret": `{{ secret "nope" }}`,
		"no such data":   "{{ .Vars.x }}",
		"chosen name":    `{{ secret (printf "us%s" "er") }}`,
		"variable name":  `{{ $n := "user" }}{{ secret $n }}`,
		"piped name":     `{{ "user" | secret }}`,
		"no name":        `{{ secret }}`,
		"as a value":     `{{ printf "%s" secret }}`,
		"called":         `{{ call secret "user" }}`,
		"inside if":      `{{ if eq (secret "nope") "" }}{{ end }}`,
		"inside else":    `{{ if true }}{{ else }}{{ secret "nope" }}{{ end }}`,
		"inside with":    `{{ with "x" }}{{ secret . }}{{ end }}`,
		"unused define":  `{{ define "x" }}{{ secret "nope" }}{{ end }}`,
		"template input": `{{ define "x" }}{{ end }}{{ template "x" (secret "nope") }}`,
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := load(t, template); !errors.Is(err, config.ErrInvalid) {
				t.Errorf("got %v", err)
			}
		})
	}

	t.Run("does not run early", func(t *testing.T) {
		// Running this would take far longer than the test may.
		if _, err := load(t, `{{ range 9000000000000 }}{{ secret "user" }}{{ end }}`); err != nil {
			t.Error(err)
		}
	})

	t.Run("failure hides the secret", func(t *testing.T) {
		cfg, err := load(t, `{{ with secret "user" }}{{ range . }}{{ end }}{{ end }}`)
		if err != nil {
			t.Fatal(err)
		}

		_, err = cfg.Programs["app"].Variables[0].Template.Render(func(string) string { return "hunter2" })
		if !errors.Is(err, config.ErrInvalid) || strings.Contains(err.Error(), "hunter2") {
			t.Errorf("got %v", err)
		}
	})

	t.Run("missing", func(t *testing.T) {
		text := "programs: {app: {files: {CONF: {template: /no/such/file}}}}"
		if _, err := config.Parse("/c.yaml", []byte(text)); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("got %v", err)
		}
	})
}

func TestTemplateVariableErrors(t *testing.T) {
	dir := writeFiles(t, map[string]string{"c.yaml": "programs: {a: {files: {A-B: {template: t}}}}", "t": "x"})

	if _, err := config.Load(filepath.Join(dir, "c.yaml")); !errors.Is(err, config.ErrInvalid) {
		t.Errorf("got %v", err)
	}
}

func TestFindProject(t *testing.T) {
	dir := writeFiles(t, map[string]string{config.ProjectFile: "", "a/b/x": "", "file": ""})

	for _, from := range []string{"", "a", "a/b"} {
		got, err := config.FindProject(filepath.Join(dir, from))
		if err != nil || got != filepath.Join(dir, config.ProjectFile) {
			t.Errorf("from %q: got %q, %v", from, got, err)
		}
	}

	if got, err := config.FindProject(t.TempDir()); err != nil || got != "" {
		t.Errorf("no project: got %q, %v", got, err)
	}

	// Windows says only that there is no such file in it.
	if _, err := config.FindProject(filepath.Join(dir, "file")); err == nil && runtime.GOOS != "windows" {
		t.Error("a file is not a directory")
	}
}

func TestLoadProject(t *testing.T) {
	const text = "programs: {app: {secrets: {A: db}, files: {F: {template: conf/t.tmpl}}}}"

	load := func(text, template string) *config.Project {
		dir := writeFiles(t, map[string]string{config.ProjectFile: text, "conf/t.tmpl": template})

		project, err := config.LoadProject(filepath.Join(dir, config.ProjectFile))
		if err != nil {
			t.Fatal(err)
		}

		return project
	}

	first := load(text, "one")
	if !first.Programs["app"].Project || first.Digest == "" {
		t.Errorf("got %+v", first)
	}

	if load(text, "one").Digest != first.Digest {
		t.Error("the same content must have the same digest")
	}

	if load(text+"\n", "one").Digest == first.Digest || load(text, "two").Digest == first.Digest {
		t.Error("a change to the file or a template must change the digest")
	}
}

func TestLoadProjectErrors(t *testing.T) {
	outside := filepath.Join(writeFiles(t, map[string]string{"private": "x"}), "private")

	for name, text := range map[string]string{
		"defines providers": "providers: {p: {type: x}}",
		"defines secrets":   "secrets: {s: {provider: p, ref: i}}",
		"mistake":           "programs: {a: {env: {A-B: x}}}",
		"absolute template": "programs: {a: {files: {F: {template: " + outside + "}}}}",
		"parent template":   "programs: {a: {files: {F: {template: ../x}}}}",
		"unclean template":  "programs: {a: {files: {F: {template: a/../t}}}}",
		"large template":    "programs: {a: {files: {F: {template: big}}}}",
		"template is a dir": "programs: {a: {files: {F: {template: a}}}}",
		"pipe":              "programs: {a: {files: {F: {template: pipe}}}}",
		"linked template":   "programs: {a: {files: {F: {template: link}}}}",
	} {
		t.Run(name, func(t *testing.T) {
			dir := writeFiles(t, map[string]string{
				config.ProjectFile: text, "t": "x", "a/x": "x", "big": strings.Repeat("x", 1<<20+1),
			})
			makePipe(t, filepath.Join(dir, "pipe"))

			if err := os.Symlink(outside, filepath.Join(dir, "link")); err != nil {
				t.Fatal(err)
			}

			if _, err := config.LoadProject(filepath.Join(dir, config.ProjectFile)); err == nil {
				t.Error("no error")
			}
		})
	}

	if _, err := config.LoadProject(filepath.Join(t.TempDir(), "no", "file")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("missing: got %v", err)
	}
}

func FuzzParse(f *testing.F) {
	f.Add(example)
	f.Add("programs: {a: {include: [b]}}")
	f.Fuzz(func(t *testing.T, text string) {
		cfg, err := config.Parse("/no/such/directory/c.yaml", []byte(text))
		if (cfg == nil) == (err == nil) {
			t.Errorf("got %v, %v", cfg, err)
		}
	})
}

const accounts = "providers: {a: {type: x}, b: {type: x}}\n"

func TestDefaultProvider(t *testing.T) {
	cfg := parse(t, accounts+`
default_provider: a
secrets:
  one: {ref: r1}
  two: {provider: b, ref: r2}
  three: {environments: {dev: {ref: r3}, prod: {provider: b, ref: r4}}}
`)

	for want, asked := range map[config.Place][2]string{
		{Provider: "a", Ref: "r1"}: {"one", ""},
		{Provider: "b", Ref: "r2"}: {"two", ""},
		{Provider: "a", Ref: "r3"}: {"three", "dev"},
		{Provider: "b", Ref: "r4"}: {"three", "prod"},
	} {
		if got, err := cfg.Locate(asked[0], asked[1]); err != nil || got != want {
			t.Errorf("%v: got %v, %v", asked, got, err)
		}
	}
}

func TestRun(t *testing.T) {
	cfg := parse(t, "programs: {a: {run: terraform}, b: {run: [docker, compose]}, c: {}}")

	for name, want := range map[string]string{"a": "terraform", "b": "docker compose", "c": ""} {
		if got := strings.Join(cfg.Programs[name].Run, " "); got != want {
			t.Errorf("%s: got %q", name, got)
		}
	}
}

func TestContainers(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	cfg := parse(t, accounts+`
default_provider: a
secrets: {db: {ref: r}, api: {ref: s}}
containers:
  image: {image: "postgres:17", secrets: {password: db, other: api, again: db}, env: {A: b}}
  home: {compose: ~/src/app, secrets: {password: db}}
  near: {compose: app/, secrets: {password: db}}
`)

	if got := cfg.Containers["image"]; got.Name != "image" || got.Image != "postgres:17" || got.Env["A"] != "b" ||
		strings.Join(got.SecretNames(), " ") != "api db" {
		t.Errorf("got %+v", got)
	}

	if got := cfg.Containers["home"].Compose; got != filepath.Join(home, "src", "app") {
		t.Errorf("got %q", got)
	}

	if got := cfg.Containers["near"].Compose; got != filepath.Join(filepath.Dir(cfg.Path), "app") {
		t.Errorf("got %q", got)
	}
}

func TestNewSettingsErrors(t *testing.T) {
	for text, want := range map[string]string{
		"default_provider: c":                             "not in the providers section",
		"secrets: {x: {ref: r}}":                          "no default_provider",
		"programs: {x: {run: docker compose}}":            "write run as a list",
		"programs: {x: {run: []}}":                        "needs the name of a program",
		"programs: {x: {run: --evil}}":                    "needs the name of a program",
		"programs: {x: {run: {a: b}}}":                    "cannot unmarshal",
		"containers: {x: {}}":                             "either image or compose",
		"containers: {x: {image: a, compose: b}}":         "either image or compose",
		"containers: {x: {image: --privileged}}":          "not a valid name",
		"containers: {x y: {image: a}}":                   "letters, digits",
		"containers: {x: {compose: a, env: {A: b}}}":      "in the Compose file",
		"containers: {x: {image: a, env: {A-B: b}}}":      "letters, digits",
		"containers: {x: {image: a, secrets: {../b: c}}}": "not a valid file name",
		"containers: {x: {image: a, secrets: {b: c d}}}":  "letters, digits",
		"containers: {x: {image: a, secrets: {b: none}}}": "not in the secrets section",
	} {
		if _, err := config.Parse("c.yaml", []byte(accounts+text)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: got %v, want %q", text, err, want)
		}
	}

	dir := writeFiles(t, map[string]string{config.ProjectFile: "containers: {x: {compose: ../other, secrets: {a: b}}}"})
	if _, err := config.LoadProject(filepath.Join(dir, config.ProjectFile)); err == nil || !strings.Contains(err.Error(), "inside the project") {
		t.Errorf("got %v", err)
	}
}
