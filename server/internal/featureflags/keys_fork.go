package featureflags

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"sort"

	"github.com/TuPK/multica/server/pkg/featureflag"
)

// Feature flags of the durable platform program (docs/specs/durable-platform,
// spec 14.1). Each one gates one phase and is off until an operator turns it on.
const (
	DurableOutcomes  = "durable_outcomes"
	DurableEffects   = "durable_effects"
	DurablePrincipal = "durable_principal"
	DurableSeats     = "durable_seats"
	DurableOpen      = "durable_open"

	// DurableBatchChecks moves agent-judgment checks off the done transition into hourly
	// batches (durable plan Phase 1). Off by default; removed in Phase 6.
	DurableBatchChecks = "durable_batch_checks"
)

// durableFrontendFlags are published to the web and desktop clients so their
// views can gate the durable screens. A missing key reads as off on the client.
var durableFrontendFlags = []string{DurableOutcomes, DurableEffects, DurablePrincipal, DurableSeats, DurableOpen}

// durableDependencyTable is read-only; DurableDependencies exposes it.
//
// durable_principal depends on nothing: F6 works without F5, and only its
// prediction part needs F5.
var durableDependencyTable = map[string][]string{
	DurableOutcomes:  nil,
	DurableEffects:   nil,
	DurablePrincipal: nil,
	DurableSeats:     {DurableOutcomes, DurableEffects},
	DurableOpen:      {DurableEffects, DurableOutcomes},
}

// DurableDependencies maps each durable flag to the flags it needs on. Callers
// must not mutate the result.
func DurableDependencies() map[string][]string {
	return durableDependencyTable
}

// The Enabled helpers are the read path every durable gate uses. They evaluate
// the flag and its dependencies, so a flag reads as off while any flag it needs
// is off. Startup already refuses that configuration (ValidateDurableFlags);
// this check also covers a per-request rule (EvalContext, for example an allow
// list by workspace) that turns a dependent flag on for one request only.
func DurableOutcomesEnabled(ctx context.Context, flags *featureflag.Service) bool {
	return durableFlagEnabled(ctx, flags, DurableOutcomes)
}

func DurableEffectsEnabled(ctx context.Context, flags *featureflag.Service) bool {
	return durableFlagEnabled(ctx, flags, DurableEffects)
}

func DurablePrincipalEnabled(ctx context.Context, flags *featureflag.Service) bool {
	return durableFlagEnabled(ctx, flags, DurablePrincipal)
}

func DurableSeatsEnabled(ctx context.Context, flags *featureflag.Service) bool {
	return durableFlagEnabled(ctx, flags, DurableSeats)
}

func DurableOpenEnabled(ctx context.Context, flags *featureflag.Service) bool {
	return durableFlagEnabled(ctx, flags, DurableOpen)
}

func DurableBatchChecksEnabled(ctx context.Context, flags *featureflag.Service) bool {
	return durableFlagEnabled(ctx, flags, DurableBatchChecks)
}

// durableFlagEnabled reports whether key and every flag it transitively depends
// on are on. The dependency table is acyclic, so the recursion terminates.
func durableFlagEnabled(ctx context.Context, flags *featureflag.Service, key string) bool {
	if !flags.IsEnabled(ctx, key, false) {
		return false
	}
	for _, dep := range durableDependencyTable[key] {
		if !durableFlagEnabled(ctx, flags, dep) {
			return false
		}
	}
	return true
}

// ValidateDurableFlags refuses a configuration that turns a durable flag on
// while one of its dependencies is off. The server calls it once at startup:
// flags are read from configuration, not written by an API, so the refusal is
// a startup error like any other misconfigured flag file.
func ValidateDurableFlags(ctx context.Context, flags *featureflag.Service) error {
	return CheckDurableDependencies(func(key string) bool {
		return flags.IsEnabled(ctx, key, false)
	})
}

// CheckDurableDependencies is ValidateDurableFlags over a plain lookup, so the
// rule can be tested without a flag service. Keys are visited in sorted order so
// the first error is the same on every start.
func CheckDurableDependencies(enabled func(key string) bool) error {
	deps := DurableDependencies()
	keys := make([]string, 0, len(deps))
	for k := range deps {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, key := range keys {
		if !enabled(key) {
			continue
		}
		for _, dep := range deps[key] {
			if !enabled(dep) {
				return fmt.Errorf("feature flag %s is on but its dependency %s is off", key, dep)
			}
		}
	}
	return nil
}

// RequireDurableDependencies is the startup form of ValidateDurableFlags: a
// refused configuration logs the reason and exits, as a malformed flag file does.
func RequireDurableDependencies(ctx context.Context, flags *featureflag.Service) {
	if err := ValidateDurableFlags(ctx, flags); err != nil {
		slog.Error("durable feature flags refused", "error", err)
		os.Exit(1)
	}
}

// applyDurableFrontendDependencies reports each durable flag the clients read as
// the read helpers do: on only while every flag it depends on is on (spec 14.1).
// The raw flag alone would show a dependent screen with its prerequisite off.
func applyDurableFrontendDependencies(ctx context.Context, flags *featureflag.Service, out map[string]bool) {
	for _, key := range durableFrontendFlags {
		out[key] = durableFlagEnabled(ctx, flags, key)
	}
}

// ManagedMachineEnabled reports whether the managed_machine flag is on. It is
// off unless an operator turns it on.
func ManagedMachineEnabled(ctx context.Context, flags *featureflag.Service) bool {
	return flags.IsEnabled(ctx, ManagedMachine, false)
}

// ZaloChannelEnabled reports whether the zalo_channel flag is on. It is off
// unless an operator turns it on.
func ZaloChannelEnabled(ctx context.Context, flags *featureflag.Service) bool {
	return flags.IsEnabled(ctx, ZaloChannel, false)
}
