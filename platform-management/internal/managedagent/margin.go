package managedagent

import (
	"regexp"
	"time"
)

// The profit report. Amounts are before VAT:
// VAT is added when the usage invoice is issued, never here.

// Period status values of the report.
const (
	StatusOpen   = "open"
	StatusClosed = "closed"
)

// Period is one UTC calendar month. Key is YYYY-MM, Start is its first instant and
// End is the first instant of the next month.
type Period struct {
	Key   string
	Start time.Time
	End   time.Time
}

var periodPattern = regexp.MustCompile(`^[0-9]{4}-(0[1-9]|1[0-2])$`)

// ParsePeriod reads a period written as YYYY-MM. Any other text is a 400.
func ParsePeriod(s string) (Period, error) {
	if !periodPattern.MatchString(s) {
		return Period{}, invalid("period must be a UTC month written as YYYY-MM")
	}
	start, err := time.Parse("2006-01", s)
	if err != nil {
		return Period{}, invalid("period must be a UTC month written as YYYY-MM")
	}
	start = start.UTC()
	return Period{Key: s, Start: start, End: start.AddDate(0, 1, 0)}, nil
}

// MarginRow is one managed agent in the profit report of one period.
type MarginRow struct {
	AgentID       string
	WorkspaceID   string
	WorkspaceName string
	Status        string
	RevenueVND    int64
	ModelCostVND  int64
	InfraCostVND  *int64
	ProfitVND     *int64
	Margin        *float64
}

// MonthlyFeeApplies reports whether an agent was metered at some point in a period,
// which is when metered_from is before the period ends. A free agent has no
// metered_from, so it owes no fee.
func MonthlyFeeApplies(meteredFrom *time.Time, periodEnd time.Time) bool {
	return meteredFrom != nil && meteredFrom.Before(periodEnd)
}

// Profit is the revenue less the model cost and the infra cost. It is nil while the
// infra cost is not set, because a profit without it would overstate the margin.
func Profit(revenue, modelCost int64, infra *int64) *int64 {
	if infra == nil {
		return nil
	}
	p := revenue - modelCost - *infra
	return &p
}

// MarginOf is the profit as a share of the revenue. It is nil when the revenue is 0
// or the profit is not computed.
func MarginOf(revenue int64, profit *int64) *float64 {
	if profit == nil || revenue <= 0 {
		return nil
	}
	m := float64(*profit) / float64(revenue)
	return &m
}
