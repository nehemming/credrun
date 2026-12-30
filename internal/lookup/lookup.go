// Package lookup reads secrets from the providers that hold them.
package lookup

import (
	"cmp"
	"context"
	"fmt"
	"iter"
	"maps"
	"slices"

	"github.com/nehemming/credrun/internal/config"
	"github.com/nehemming/credrun/internal/drivers"
)

// Secrets returns the values of the secrets with these names, in the environment that the
// user chose. If one cannot be read, it returns none.
func Secrets(ctx context.Context, cfg *config.Config, names []string, environment string) (map[string]string, error) {
	places := map[string]config.Place{}

	for _, name := range names {
		var err error
		if places[name], err = cfg.Locate(name, environment); err != nil {
			return nil, err
		}
	}

	found, err := Values(ctx, cfg, slices.Collect(maps.Values(places)))
	if err != nil {
		return nil, err
	}

	values := map[string]string{}
	for name, place := range places {
		values[name] = found[place]
	}

	return values, nil
}

// Values reads secret values, asking each provider once for everything it holds.
func Values(ctx context.Context, cfg *config.Config, places []config.Place) (map[config.Place]string, error) {
	values := map[config.Place]string{}

	for name, wanted := range ByProvider(slices.Values(places)) {
		source, err := drivers.Open(cfg, name)
		if err != nil {
			return nil, err
		}

		results, err := source.Resolve(ctx, References(wanted))
		if err != nil {
			return nil, fmt.Errorf("provider %q: %w", name, err)
		}

		for i, place := range wanted {
			if err := results[i].Err; err != nil {
				return nil, fmt.Errorf("provider %q: %w", name, err)
			}

			values[place] = results[i].Value
		}
	}

	return values, nil
}

// ByProvider returns the places that each provider holds, without repeats. The order is
// always the same.
func ByProvider(places iter.Seq[config.Place]) iter.Seq2[string, []config.Place] {
	groups := map[string][]config.Place{}
	for _, place := range slices.Compact(slices.SortedFunc(places, comparePlaces)) {
		groups[place.Provider] = append(groups[place.Provider], place)
	}

	return func(yield func(string, []config.Place) bool) {
		for _, name := range slices.Sorted(maps.Keys(groups)) {
			if !yield(name, groups[name]) {
				return
			}
		}
	}
}

func comparePlaces(a, b config.Place) int {
	return cmp.Or(cmp.Compare(a.Provider, b.Provider), cmp.Compare(a.Ref, b.Ref))
}

// References returns the address of each place.
func References(places []config.Place) []string {
	refs := make([]string, len(places))
	for i, place := range places {
		refs[i] = place.Ref
	}

	return refs
}
