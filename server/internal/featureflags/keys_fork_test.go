package featureflags

import (
	"context"
	"reflect"
	"sort"
	"testing"

	"github.com/multica-ai/multica/server/pkg/featureflag"
)

// The five durable flags are off until an operator turns them on, and each
// key is the name the spec gives it.
func TestDurableFlagsDefaultOff(t *testing.T) {
	ctx := context.Background()
	flags := featureflag.NewService(featureflag.NewStaticProvider())

	cases := []struct {
		key     string
		want    string
		enabled func(context.Context, *featureflag.Service) bool
	}{
		{DurableOutcomes, "durable_outcomes", DurableOutcomesEnabled},
		{DurableEffects, "durable_effects", DurableEffectsEnabled},
		{DurablePrincipal, "durable_principal", DurablePrincipalEnabled},
		{DurableSeats, "durable_seats", DurableSeatsEnabled},
		{DurableOpen, "durable_open", DurableOpenEnabled},
	}
	for _, c := range cases {
		if c.key != c.want {
			t.Errorf("key = %q, want %q", c.key, c.want)
		}
		if c.enabled(ctx, flags) {
			t.Errorf("%s is on by default", c.want)
		}
	}
}

// The dependency table mirrors spec 14.1. Order within a dependency list does
// not matter, so both sides are sorted before comparing.
func TestDurableFlagDependencies(t *testing.T) {
	want := map[string][]string{
		DurableOutcomes:  {},
		DurableEffects:   {},
		DurablePrincipal: {},
		DurableSeats:     {DurableOutcomes, DurableEffects},
		DurableOpen:      {DurableEffects, DurableOutcomes},
	}

	got := DurableDependencies()
	if len(got) != len(want) {
		t.Errorf("table has %d flags, want %d: %v", len(got), len(want), got)
	}
	for key, wantDeps := range want {
		gotDeps, ok := got[key]
		if !ok {
			t.Errorf("%s missing from the dependency table", key)
			continue
		}
		g := append([]string{}, gotDeps...)
		w := append([]string{}, wantDeps...)
		sort.Strings(g)
		sort.Strings(w)
		if !reflect.DeepEqual(g, w) {
			t.Errorf("%s depends on %v, want %v", key, g, w)
		}
	}
}

// A flag cannot be on while a flag it depends on is off.
func TestCheckDurableDependencies(t *testing.T) {
	on := func(keys ...string) func(string) bool {
		set := map[string]bool{}
		for _, k := range keys {
			set[k] = true
		}
		return func(k string) bool { return set[k] }
	}
	cases := []struct {
		name    string
		enabled func(string) bool
		wantErr bool
	}{
		{"all off", on(), false},
		{"outcomes and effects on enable seats", on(DurableOutcomes, DurableEffects, DurableSeats), false},
		{"seats on without effects refused", on(DurableOutcomes, DurableSeats), true},
		{"seats on without outcomes refused", on(DurableEffects, DurableSeats), true},
		{"open needs both", on(DurableEffects, DurableOpen), true},
		{"principal needs nothing", on(DurablePrincipal), false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := CheckDurableDependencies(c.enabled)
			if (err != nil) != c.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, c.wantErr)
			}
		})
	}
}

// The flag-service form reads the same rule from the flag provider.
func TestValidateDurableFlagsFromService(t *testing.T) {
	sp := featureflag.NewStaticProvider()
	sp.Set(DurableSeats, featureflag.Rule{Default: true})
	flags := featureflag.NewService(sp)
	if err := ValidateDurableFlags(context.Background(), flags); err == nil {
		t.Fatal("durable_seats on with both dependencies off must be refused")
	}
}

// The read helpers apply the dependency table: a dependent flag reads as off
// while a flag it needs is off, even when the flag itself is on.
func TestDurableEnabledHelpersApplyDependencies(t *testing.T) {
	ctx := context.Background()
	cases := []struct {
		name    string
		on      []string
		seats   bool
		open    bool
		outcome bool
	}{
		{"nothing on", nil, false, false, false},
		{"outcomes alone", []string{DurableOutcomes}, false, false, true},
		{"seats without effects reads off", []string{DurableOutcomes, DurableSeats}, false, false, true},
		{"seats without outcomes reads off", []string{DurableEffects, DurableSeats}, false, false, false},
		{"seats with both prerequisites", []string{DurableOutcomes, DurableEffects, DurableSeats}, true, false, true},
		{"open without outcomes reads off", []string{DurableEffects, DurableOpen}, false, false, false},
		{"open with both prerequisites", []string{DurableOutcomes, DurableEffects, DurableOpen}, false, true, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			sp := featureflag.NewStaticProvider()
			for _, k := range c.on {
				sp.Set(k, featureflag.Rule{Default: true})
			}
			flags := featureflag.NewService(sp)
			if got := DurableSeatsEnabled(ctx, flags); got != c.seats {
				t.Errorf("DurableSeatsEnabled = %v, want %v", got, c.seats)
			}
			if got := DurableOpenEnabled(ctx, flags); got != c.open {
				t.Errorf("DurableOpenEnabled = %v, want %v", got, c.open)
			}
			if got := DurableOutcomesEnabled(ctx, flags); got != c.outcome {
				t.Errorf("DurableOutcomesEnabled = %v, want %v", got, c.outcome)
			}
		})
	}
}

// A per-request rule can turn seats on for one workspace while effects is off
// there. The raw flag is on; the read helper must still report seats as off.
func TestDurableSeatsOffWhenDependencyOffForRequest(t *testing.T) {
	sp := featureflag.NewStaticProvider()
	sp.Set(DurableOutcomes, featureflag.Rule{Default: true})
	sp.Set(DurableSeats, featureflag.Rule{Allow: []string{"ws-1"}, AllowBy: "workspace_id"})
	flags := featureflag.NewService(sp)

	ctx := featureflag.WithEvalContext(context.Background(), featureflag.EvalContext{WorkspaceID: "ws-1"})
	if !flags.IsEnabled(ctx, DurableSeats, false) {
		t.Fatal("precondition: the raw durable_seats rule must be on for ws-1")
	}
	if DurableSeatsEnabled(ctx, flags) {
		t.Fatal("durable_seats must read as off while durable_effects is off")
	}
}

// The clients read the durable flags from the published set, off by default.
func TestDurableFlagsPublishedOffByDefault(t *testing.T) {
	out := EvaluateFrontendPublicFlags(context.Background(), featureflag.NewService(featureflag.NewStaticProvider()))
	for _, k := range []string{DurableOutcomes, DurableEffects, DurablePrincipal, DurableSeats, DurableOpen} {
		v, ok := out[k]
		if !ok {
			t.Fatalf("%s not published", k)
		}
		if v {
			t.Fatalf("%s published on by default", k)
		}
	}
}

// The published set follows the dependency table, not the raw flags: a client
// never reads a dependent durable flag as on while a flag it needs is off (spec 14.1).
func TestDurableFlagsPublishedRespectDependencies(t *testing.T) {
	cases := []struct {
		name string
		on   []string
		want map[string]bool
	}{
		{"nothing on", nil,
			map[string]bool{DurableOutcomes: false, DurableEffects: false, DurablePrincipal: false, DurableSeats: false, DurableOpen: false}},
		{"seats raw on without prerequisites", []string{DurableSeats},
			map[string]bool{DurableOutcomes: false, DurableEffects: false, DurablePrincipal: false, DurableSeats: false, DurableOpen: false}},
		{"seats with outcomes only", []string{DurableOutcomes, DurableSeats},
			map[string]bool{DurableOutcomes: true, DurableEffects: false, DurablePrincipal: false, DurableSeats: false, DurableOpen: false}},
		{"seats with both prerequisites", []string{DurableOutcomes, DurableEffects, DurableSeats},
			map[string]bool{DurableOutcomes: true, DurableEffects: true, DurablePrincipal: false, DurableSeats: true, DurableOpen: false}},
		{"open with effects only", []string{DurableEffects, DurableOpen},
			map[string]bool{DurableOutcomes: false, DurableEffects: true, DurablePrincipal: false, DurableSeats: false, DurableOpen: false}},
		{"open with both prerequisites", []string{DurableOutcomes, DurableEffects, DurableOpen},
			map[string]bool{DurableOutcomes: true, DurableEffects: true, DurablePrincipal: false, DurableSeats: false, DurableOpen: true}},
		{"principal needs nothing", []string{DurablePrincipal},
			map[string]bool{DurableOutcomes: false, DurableEffects: false, DurablePrincipal: true, DurableSeats: false, DurableOpen: false}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			sp := featureflag.NewStaticProvider()
			for _, k := range c.on {
				sp.Set(k, featureflag.Rule{Default: true})
			}
			out := EvaluateFrontendPublicFlags(context.Background(), featureflag.NewService(sp))
			for key, want := range c.want {
				if got := out[key]; got != want {
					t.Errorf("published %s = %v, want %v", key, got, want)
				}
			}
		})
	}
}
