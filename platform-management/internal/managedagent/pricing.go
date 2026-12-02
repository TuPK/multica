package managedagent

import (
	"errors"
	"math"
	"regexp"
	"strings"
	"time"
)

// Pricing rows. The operator
// enters the commercial values through the API; none is in the code. A row holds
// the values from its effective_from on. A value that is not set is nil: it
// blocks metering and is never read as zero.

// Pricing states, computed from effective_from when a row is read.
const (
	StateScheduled = "scheduled"
	StateActive    = "active"
)

// Pricing is one managed_agent_pricing row. A decimal value is its exact text,
// such as "1.5". A nil value is not set.
type Pricing struct {
	ID            string
	EffectiveFrom time.Time
	FxVNDPerUSD   *string
	K             *string
	FloorVND      *int64
	MonthlyFeeVND *int64
	NoticeDays    *int64
	State         string
	CreatedAt     time.Time
}

// PricingInput is a new pricing row. A nil value is not set.
type PricingInput struct {
	EffectiveFrom time.Time
	FxVNDPerUSD   *string
	K             *string
	FloorVND      *int64
	MonthlyFeeVND *int64
	NoticeDays    *int64
}

// decimalPattern accepts a non-negative decimal with at most four places, written
// as a plain JSON number.
var decimalPattern = regexp.MustCompile(`^(0|[1-9][0-9]*)(\.[0-9]{1,4})?$`)

// The integer digits the database columns hold: numeric(14,4) for the exchange
// rate and numeric(10,4) for the multiplier.
const (
	fxIntegerDigits = 10
	kIntegerDigits  = 6
)

// Validate checks a new row. effective_from is required. Each value that is set
// is non-negative, and the decimals have at most four places. The exchange rate
// and the multiplier are above zero: a zero would price every task at nothing.
func (in PricingInput) Validate() error {
	if in.EffectiveFrom.IsZero() {
		return invalid("effective_from is required")
	}
	if err := checkDecimal("fx_vnd_per_usd", in.FxVNDPerUSD, fxIntegerDigits); err != nil {
		return err
	}
	if err := checkDecimal("k", in.K, kIntegerDigits); err != nil {
		return err
	}
	if err := checkPositive("fx_vnd_per_usd", in.FxVNDPerUSD); err != nil {
		return err
	}
	if err := checkPositive("k", in.K); err != nil {
		return err
	}
	for _, f := range []struct {
		name  string
		value *int64
	}{{"floor_vnd", in.FloorVND}, {"monthly_fee_vnd", in.MonthlyFeeVND}, {"notice_days", in.NoticeDays}} {
		if f.value != nil && *f.value < 0 {
			return invalid(f.name + " must not be negative")
		}
	}
	if in.NoticeDays != nil && *in.NoticeDays > math.MaxInt32 {
		return invalid("notice_days is too large")
	}
	return nil
}

func checkDecimal(name string, v *string, integerDigits int) error {
	if v == nil {
		return nil
	}
	if !decimalPattern.MatchString(*v) {
		return invalid(name + " must be a non-negative number with at most four decimal places")
	}
	whole, _, _ := strings.Cut(*v, ".")
	if len(whole) > integerDigits {
		return invalid(name + " is too large")
	}
	return nil
}

// checkPositive refuses a decimal that is zero. v has passed checkDecimal, so it
// is digits with at most one point.
func checkPositive(name string, v *string) error {
	if v != nil && strings.Trim(strings.ReplaceAll(*v, ".", ""), "0") == "" {
		return invalid(name + " must be greater than zero")
	}
	return nil
}

// stateAt returns the state of a row at now: active from its effective_from on,
// scheduled before it.
func stateAt(effectiveFrom, now time.Time) string {
	if effectiveFrom.After(now) {
		return StateScheduled
	}
	return StateActive
}

// meteringNoticeDays returns the notice days of the pricing row in force, once
// metering has every value it needs. A missing row, or a null value, refuses with
// pricing_not_configured. No value is defaulted.
func meteringNoticeDays(p Pricing, found bool) (int64, error) {
	if !found {
		return 0, refusal(409, CodePricingNotConfigured, "no pricing is in force")
	}
	var missing string
	switch {
	case p.FxVNDPerUSD == nil:
		missing = "fx_vnd_per_usd"
	case p.K == nil:
		missing = "k"
	case p.FloorVND == nil:
		missing = "floor_vnd"
	case p.MonthlyFeeVND == nil:
		missing = "monthly_fee_vnd"
	case p.NoticeDays == nil:
		missing = "notice_days"
	}
	if missing != "" {
		return 0, refusal(409, CodePricingNotConfigured, "the pricing in force has no "+missing)
	}
	return *p.NoticeDays, nil
}

// invalid is a 400 refusal for a value that fails validation.
func invalid(message string) error {
	return refusal(400, CodeInvalidRequest, message)
}

// errIsRefusal reports whether err is a refusal with an HTTP status.
func errIsRefusal(err error) bool {
	var me *Error
	return errors.As(err, &me)
}
