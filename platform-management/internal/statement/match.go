package statement

import "sort"

// Order is a billing order as the matcher needs it.
type Order struct {
	Code   string
	Amount int64
	Status string // pending, paid, refunded, ...
	Paid   bool   // the order was paid (status paid or refunded)
	PaidOn string // YYYY-MM-DD in Location; set when Paid
}

// Notice is a payment notice as the matcher needs it.
type Notice struct {
	Code       string
	Amount     int64
	ReceivedOn string // YYYY-MM-DD in Location
}

// DayTotals compares one day across the three sources.
type DayTotals struct {
	Day       string
	Statement int64
	Notices   int64
	Paid      int64
}

// Mismatch reports whether the three totals are not all equal.
func (d DayTotals) Mismatch() bool { return d.Statement != d.Notices || d.Notices != d.Paid }

// Report holds the three lists.
type Report struct {
	// Unmatched: statement rows with a code and neither a paid order nor a
	// payment notice with that code.
	Unmatched []Txn
	// StuckPending: pending orders whose code and amount appear in the statement.
	StuckPending []Stuck
	// Days: every day with a different total in any source, ascending.
	Days []DayTotals
	// Ambiguous: statement rows whose description holds two different codes.
	Ambiguous []Txn
}

// Stuck pairs a pending order with the statement row that pays it.
type Stuck struct {
	Order Order
	Txn   Txn
}

// Sum adds the amounts of the rows.
func Sum(txns []Txn) (n int64) {
	for _, t := range txns {
		n += t.Amount
	}
	return n
}

// Match builds the report. orders and notices are read for the statement's
// codes (lists a and b) and for the whole period (list c); the matcher only
// looks at the days from..to (YYYY-MM-DD, inclusive).
func Match(txns []Txn, orders []Order, notices []Notice, from, to string) Report {
	inRange := func(day string) bool { return day >= from && day <= to }
	paid := map[string]bool{}
	noticed := map[string]bool{}
	pending := map[string][]Order{}
	for _, o := range orders {
		switch {
		case o.Paid:
			paid[o.Code] = true
		case o.Status == "pending":
			pending[o.Code] = append(pending[o.Code], o)
		}
	}
	for _, n := range notices {
		if n.Code != "" {
			noticed[n.Code] = true
		}
	}

	var rep Report
	days := map[string]*DayTotals{}
	day := func(d string) *DayTotals {
		if days[d] == nil {
			days[d] = &DayTotals{Day: d}
		}
		return days[d]
	}
	seenStuck := map[string]bool{}
	for _, t := range txns {
		if !inRange(t.Day) {
			continue
		}
		day(t.Day).Statement += t.Amount
		if t.CodeErr != nil {
			rep.Ambiguous = append(rep.Ambiguous, t)
			continue
		}
		if t.Code == "" {
			continue
		}
		if !paid[t.Code] && !noticed[t.Code] {
			rep.Unmatched = append(rep.Unmatched, t)
		}
		for _, o := range pending[t.Code] {
			if o.Amount == t.Amount && !seenStuck[o.Code] {
				seenStuck[o.Code] = true
				rep.StuckPending = append(rep.StuckPending, Stuck{Order: o, Txn: t})
			}
		}
	}
	for _, n := range notices {
		if inRange(n.ReceivedOn) {
			day(n.ReceivedOn).Notices += n.Amount
		}
	}
	for _, o := range orders {
		if o.Paid && inRange(o.PaidOn) {
			day(o.PaidOn).Paid += o.Amount
		}
	}
	for _, d := range days {
		if d.Mismatch() {
			rep.Days = append(rep.Days, *d)
		}
	}
	sort.Slice(rep.Days, func(i, j int) bool { return rep.Days[i].Day < rep.Days[j].Day })
	return rep
}
