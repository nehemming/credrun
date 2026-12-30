package drivers_test

import (
	"errors"
	"testing"

	"github.com/nehemming/credrun/internal/config"
	"github.com/nehemming/credrun/internal/drivers"
	"github.com/nehemming/credrun/internal/provider"
)

func TestOpen(t *testing.T) {
	cfg := &config.Config{Providers: map[string]config.Provider{
		"good":          {Type: "vault", Settings: map[string]string{"address": "https://example.com"}},
		"no project":    {Type: "google"},
		"wrong setting": {Type: "aws", Settings: map[string]string{"regoin": "x"}},
		"refused":       {Type: "vault", Settings: map[string]string{"address": "http://example.com"}},
		"off":           {Type: "vault", Disabled: true, Settings: map[string]string{"address": "https://example.com"}},
		"unknown":       {Type: "other"},
	}}

	source, err := drivers.Open(cfg, "good")
	if err != nil {
		t.Fatal(err)
	}

	if _, err = drivers.Creator(source, "good"); err != nil {
		t.Error(err)
	}

	for name, want := range map[string]error{
		"no project": provider.ErrSettings, "wrong setting": provider.ErrSettings, "refused": provider.ErrSettings, "unknown": drivers.ErrProvider, "missing": drivers.ErrProvider, "off": drivers.ErrProvider,
	} {
		if _, err := drivers.Open(cfg, name); !errors.Is(err, want) {
			t.Errorf("%s: got %v, want %v", name, err, want)
		}
	}
}

func TestCreatorOfReadOnly(t *testing.T) {
	readOnly := struct{ provider.Provider }{}
	if _, err := drivers.Creator(readOnly, "x"); !errors.Is(err, drivers.ErrProvider) {
		t.Errorf("got %v", err)
	}
}

func TestCheck(t *testing.T) {
	cfg := &config.Config{Providers: map[string]config.Provider{"k": {Type: "keeper"}, "a": {Type: "aws"}}}

	if err := drivers.Check(cfg); err != nil {
		t.Error(err)
	}

	source, err := drivers.Open(cfg, "k")
	if err != nil {
		t.Fatal(err)
	}

	if _, err = drivers.Authenticator(source, "k"); err != nil {
		t.Error(err)
	}

	if source, err = drivers.Open(cfg, "a"); err != nil {
		t.Fatal(err)
	}

	if _, err = drivers.Authenticator(source, "a"); !errors.Is(err, drivers.ErrProvider) {
		t.Errorf("got %v", err)
	}

	// One that is off can be incomplete, but not wrong.
	cfg.Providers["x"] = config.Provider{Type: "vault", Disabled: true}

	if err := drivers.Check(cfg); err != nil {
		t.Error(err)
	}

	for want, wrong := range map[error]config.Provider{
		drivers.ErrProvider:  {Disabled: true},
		provider.ErrSettings: {Type: "vault", Disabled: true, Settings: map[string]string{"server": "x"}},
	} {
		cfg.Providers["x"] = wrong

		if err := drivers.Check(cfg); !errors.Is(err, want) {
			t.Errorf("got %v, want %v", err, want)
		}
	}
}

// TestDriversDescribed makes sure that "credrun provider types" can explain each driver.
func TestDriversDescribed(t *testing.T) {
	types := map[string]bool{}

	for _, driver := range drivers.All() {
		if driver.Type == "" || driver.Title == "" || driver.Address == "" || types[driver.Type] {
			t.Errorf("incomplete, or there twice: %+v", driver)
		}

		types[driver.Type] = true

		for _, setting := range driver.Settings {
			if setting.Name == "" || setting.Name == "type" || setting.Describe == "" {
				t.Errorf("%s: %+v", driver.Type, setting)
			}
		}
	}
}
