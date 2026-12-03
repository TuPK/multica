// Package modelgateway forwards the model calls of managed nodes to the model
// provider. It authenticates a node by its token, puts the provider key on the
// outbound request only, refuses calls over the spending caps, and records what
// each call used. It never stores request or response content.
package modelgateway

import (
	"context"
	"math"
	"time"
)

// microPerUSD is how many micro-USD make one US dollar.
const microPerUSD = 1_000_000

// Caps are the spending limits in US dollars. WorkspaceMonthlyUSD limits one
// workspace per UTC month; GlobalDailyUSD limits all workspaces per UTC day.
// A cap that is zero, negative or not a finite number counts as not
// configured, and the gateway refuses every request until both are set.
type Caps struct {
	WorkspaceMonthlyUSD, GlobalDailyUSD float64
}

// CapSource returns the caps that apply to a workspace. A cap that has no
// setting comes back as zero, which counts as not configured.
type CapSource interface {
	Caps(ctx context.Context, workspaceID string) (Caps, error)
}

func validCap(v float64) bool { return v > 0 && !math.IsInf(v, 0) && !math.IsNaN(v) }

// Configured reports whether both caps are set.
func (c Caps) Configured() bool { return validCap(c.WorkspaceMonthlyUSD) && validCap(c.GlobalDailyUSD) }

func (c Caps) workspaceMonthlyMicro() int64 { return usdToMicro(c.WorkspaceMonthlyUSD) }
func (c Caps) globalDailyMicro() int64      { return usdToMicro(c.GlobalDailyUSD) }

func usdToMicro(usd float64) int64 {
	v := math.Round(usd * microPerUSD)
	if v >= math.MaxInt64 {
		return math.MaxInt64
	}
	return int64(v)
}

// Price is what one model costs, in US dollars per million tokens. The
// operator sets it in the configuration; the code carries no prices.
type Price struct {
	Input, Output, CacheRead, CacheWrite float64
}

// Prices maps a model name, as a request names it, to its price.
type Prices map[string]Price

// tokenUsage is what one call used.
type tokenUsage struct {
	Input, Output, CacheRead, CacheWrite int64
}

// costMicroUSD returns the cost of the usage in micro-USD, rounded up so the
// metered total never falls below the true cost. A price in dollars per million
// tokens equals micro-USD per token.
func (p Price) costMicroUSD(u tokenUsage) int64 {
	f := float64(u.Input)*p.Input + float64(u.Output)*p.Output +
		float64(u.CacheRead)*p.CacheRead + float64(u.CacheWrite)*p.CacheWrite
	if f <= 0 || math.IsNaN(f) {
		return 0
	}
	if f >= math.MaxInt64 {
		return math.MaxInt64
	}
	return int64(math.Ceil(f))
}

// monthRange returns the first day of the UTC month of t and of the next month.
func monthRange(t time.Time) (from, to time.Time) {
	t = t.UTC()
	from = time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, time.UTC)
	return from, from.AddDate(0, 1, 0)
}

// dayOf returns midnight UTC of t's UTC day.
func dayOf(t time.Time) time.Time {
	t = t.UTC()
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}
