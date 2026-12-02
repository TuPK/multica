package managedagent

import (
	"encoding/json"
	"errors"
	"math"
	"math/big"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
)

// Pure rules of Phase 2: no database. Every value is a test value.

func ptr[T any](v T) *T { return &v }

func TestProfitAndMarginFormula(t *testing.T) {
	// Revenue 10, model cost 4, infra 1: profit 5, margin 5/10.
	p := Profit(10, 4, ptr(int64(1)))
	if p == nil || *p != 5 {
		t.Fatalf("profit = %v, want 5", p)
	}
	m := MarginOf(10, p)
	if m == nil || *m != 0.5 {
		t.Fatalf("margin = %v, want 0.5", m)
	}

	// No infra cost yet: profit and margin are not computed.
	if p := Profit(10, 4, nil); p != nil {
		t.Errorf("profit without infra = %d, want nil", *p)
	}
	if m := MarginOf(10, Profit(10, 4, nil)); m != nil {
		t.Errorf("margin without profit = %v, want nil", *m)
	}

	// Zero revenue: the margin is null even though the profit is computed.
	zero := Profit(0, 4, ptr(int64(1)))
	if zero == nil || *zero != -5 {
		t.Fatalf("profit at zero revenue = %v, want -5", zero)
	}
	if m := MarginOf(0, zero); m != nil {
		t.Errorf("margin at zero revenue = %v, want nil", *m)
	}
}

func TestMonthlyFeeAppliesOnlyWhenMeteredInThePeriod(t *testing.T) {
	start := time.Date(2001, 3, 1, 0, 0, 0, 0, time.UTC)
	end := start.AddDate(0, 1, 0)
	at := func(ts time.Time) *time.Time { return &ts }

	cases := []struct {
		name string
		from *time.Time
		want bool
	}{
		{"free: never metered", nil, false},
		{"metered before the period", at(start.AddDate(0, -2, 0)), true},
		{"metered during the period", at(start.AddDate(0, 0, 10)), true},
		{"metered on the last instant", at(end.Add(-time.Nanosecond)), true},
		{"metered at the end of the period", at(end), false},
		{"metered after the period", at(end.AddDate(0, 0, 1)), false},
	}
	for _, c := range cases {
		if got := MonthlyFeeApplies(c.from, end); got != c.want {
			t.Errorf("%s: MonthlyFeeApplies = %v, want %v", c.name, got, c.want)
		}
	}
}

func TestParsePeriod(t *testing.T) {
	p, err := ParsePeriod("2001-03")
	if err != nil {
		t.Fatalf("ParsePeriod: %v", err)
	}
	if p.Key != "2001-03" || !p.Start.Equal(time.Date(2001, 3, 1, 0, 0, 0, 0, time.UTC)) ||
		!p.End.Equal(time.Date(2001, 4, 1, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("period = %+v", p)
	}
	for _, bad := range []string{"", "2001-3", "2001-13", "2001-00", "2001-03-01", " 2001-03", "03-2001", "2001/03", "2001-03\n"} {
		_, err := ParsePeriod(bad)
		var me *Error
		if !errors.As(err, &me) || me.Code != CodeInvalidRequest || me.Status != 400 {
			t.Errorf("ParsePeriod(%q) = %v, want 400 invalid_request", bad, err)
		}
	}
}

func TestPricingValidation(t *testing.T) {
	valid := func() PricingInput {
		return PricingInput{EffectiveFrom: time.Date(2001, 1, 1, 0, 0, 0, 0, time.UTC)}
	}
	if err := valid().Validate(); err != nil {
		t.Fatalf("a row with only effective_from is valid: %v", err)
	}

	cases := []struct {
		name   string
		mutate func(*PricingInput)
	}{
		{"no effective_from", func(in *PricingInput) { in.EffectiveFrom = time.Time{} }},
		{"fx with five places", func(in *PricingInput) { in.FxVNDPerUSD = ptr("1.23456") }},
		{"k with five places", func(in *PricingInput) { in.K = ptr("1.00001") }},
		{"zero fx", func(in *PricingInput) { in.FxVNDPerUSD = ptr("0") }},
		{"zero fx with places", func(in *PricingInput) { in.FxVNDPerUSD = ptr("0.0000") }},
		{"zero k", func(in *PricingInput) { in.K = ptr("0") }},
		{"zero k with places", func(in *PricingInput) { in.K = ptr("0.00") }},
		{"negative fx", func(in *PricingInput) { in.FxVNDPerUSD = ptr("-1") }},
		{"negative k", func(in *PricingInput) { in.K = ptr("-0.5") }},
		{"exponent form", func(in *PricingInput) { in.K = ptr("1e3") }},
		{"leading zero", func(in *PricingInput) { in.K = ptr("01") }},
		{"quoted decimal", func(in *PricingInput) { in.FxVNDPerUSD = ptr(`"1.5"`) }},
		{"fx too many integer digits", func(in *PricingInput) { in.FxVNDPerUSD = ptr("10000000000") }},
		{"k too many integer digits", func(in *PricingInput) { in.K = ptr("1000000") }},
		{"negative floor", func(in *PricingInput) { in.FloorVND = ptr(int64(-1)) }},
		{"negative monthly fee", func(in *PricingInput) { in.MonthlyFeeVND = ptr(int64(-1)) }},
		{"negative notice days", func(in *PricingInput) { in.NoticeDays = ptr(int64(-1)) }},
		{"notice days beyond int32", func(in *PricingInput) { in.NoticeDays = ptr(int64(math.MaxInt32) + 1) }},
	}
	for _, c := range cases {
		in := valid()
		c.mutate(&in)
		var me *Error
		if err := in.Validate(); !errors.As(err, &me) || me.Code != CodeInvalidRequest {
			t.Errorf("%s: Validate = %v, want invalid_request", c.name, err)
		}
	}

	// Zero is a value for the whole-number columns, not a missing one, and exact
	// decimals at the column limits pass. The rate and the multiplier must be above zero.
	ok := valid()
	ok.FxVNDPerUSD = ptr("9999999999.9999")
	ok.K = ptr("999999.9999")
	ok.FloorVND = ptr(int64(0))
	ok.MonthlyFeeVND = ptr(int64(0))
	ok.NoticeDays = ptr(int64(math.MaxInt32))
	if err := ok.Validate(); err != nil {
		t.Errorf("values at the limits: %v", err)
	}
}

// Metering needs every value of the pricing row in force. A missing row or a null
// value refuses with 409 pricing_not_configured, and nothing is defaulted.
func TestMeteringRefusesAMissingValue(t *testing.T) {
	full := Pricing{
		FxVNDPerUSD: ptr("1.5"), K: ptr("2"), FloorVND: ptr(int64(1)),
		MonthlyFeeVND: ptr(int64(2)), NoticeDays: ptr(int64(3)),
	}
	days, err := meteringNoticeDays(full, true)
	if err != nil || days != 3 {
		t.Fatalf("complete row: days %d, err %v", days, err)
	}

	if _, err := meteringNoticeDays(Pricing{}, false); !isPricingNotConfigured(err) {
		t.Errorf("no row: err = %v, want pricing_not_configured", err)
	}
	gaps := map[string]func(*Pricing){
		"fx":          func(p *Pricing) { p.FxVNDPerUSD = nil },
		"k":           func(p *Pricing) { p.K = nil },
		"floor":       func(p *Pricing) { p.FloorVND = nil },
		"monthly fee": func(p *Pricing) { p.MonthlyFeeVND = nil },
		"notice days": func(p *Pricing) { p.NoticeDays = nil },
	}
	for name, clear := range gaps {
		p := full
		clear(&p)
		days, err := meteringNoticeDays(p, true)
		if !isPricingNotConfigured(err) {
			t.Errorf("%s missing: err = %v, want pricing_not_configured", name, err)
		}
		if days != 0 {
			t.Errorf("%s missing: days = %d, a missing value must not become a number", name, days)
		}
	}
}

func isPricingNotConfigured(err error) bool {
	var me *Error
	return errors.As(err, &me) && me.Status == 409 && me.Code == CodePricingNotConfigured
}

func TestPricingStateFollowsEffectiveFrom(t *testing.T) {
	now := time.Date(2001, 6, 1, 12, 0, 0, 0, time.UTC)
	if got := stateAt(now.Add(time.Second), now); got != StateScheduled {
		t.Errorf("a later effective_from = %q, want scheduled", got)
	}
	if got := stateAt(now, now); got != StateActive {
		t.Errorf("an effective_from equal to now = %q, want active", got)
	}
	if got := stateAt(now.Add(-time.Hour), now); got != StateActive {
		t.Errorf("an earlier effective_from = %q, want active", got)
	}
}

// numericText and numericParam keep the exact digits of a decimal.
func TestNumericTextIsTheExactDecimal(t *testing.T) {
	cases := []struct {
		in   pgtype.Numeric
		want string
	}{
		{pgtype.Numeric{Int: big.NewInt(15000), Exp: -4, Valid: true}, "1.5"},
		{pgtype.Numeric{Int: big.NewInt(5), Exp: -4, Valid: true}, "0.0005"},
		{pgtype.Numeric{Int: big.NewInt(0), Exp: -4, Valid: true}, "0"},
		{pgtype.Numeric{Int: big.NewInt(12), Exp: 0, Valid: true}, "12"},
		{pgtype.Numeric{Int: big.NewInt(3), Exp: 2, Valid: true}, "300"},
	}
	for _, c := range cases {
		got := numericText(c.in)
		if got == nil || *got != c.want {
			t.Errorf("numericText(%v) = %v, want %q", c.in.Int, got, c.want)
		}
	}
	if numericText(pgtype.Numeric{}) != nil {
		t.Error("a NULL numeric has text")
	}

	for _, text := range []string{"1.5", "0.0005", "2", "1234.5678"} {
		n, err := numericParam(&text)
		if err != nil {
			t.Fatalf("numericParam(%q): %v", text, err)
		}
		if got := numericText(n); got == nil || *got != text {
			t.Errorf("round trip of %q = %v", text, got)
		}
	}
	if n, err := numericParam(nil); err != nil || n.Valid {
		t.Errorf("numericParam(nil) = %+v, %v; want NULL", n, err)
	}
}

// The response objects: decimals are JSON numbers with their exact digits, values
// that are not set are null, and the report lists its agents.
func TestPricingJSONShape(t *testing.T) {
	p := Pricing{
		ID: "fefefe00-0000-4000-8000-000000000001", EffectiveFrom: time.Date(2001, 1, 1, 0, 0, 0, 0, time.UTC),
		FxVNDPerUSD: ptr("1.5"), State: StateActive, CreatedAt: time.Date(2000, 12, 1, 0, 0, 0, 0, time.UTC),
	}
	raw, err := json.Marshal(PricingJSON(p))
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	if got["fx_vnd_per_usd"] != 1.5 || got["k"] != nil || got["floor_vnd"] != nil || got["state"] != StateActive {
		t.Errorf("pricing json = %s", raw)
	}
	if got["effective_from"] != "2001-01-01T00:00:00Z" {
		t.Errorf("effective_from = %v", got["effective_from"])
	}
}

func TestMarginReportJSONShape(t *testing.T) {
	p, _ := ParsePeriod("2001-03")
	row := MarginRow{AgentID: "ababab00-0000-4000-8000-000000000001", Status: StatusOpen, RevenueVND: 3, ModelCostVND: 2}
	raw, err := json.Marshal(MarginReportJSON(p, []MarginRow{row}))
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Period string           `json:"period"`
		Agents []map[string]any `json:"agents"`
	}
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	if got.Period != "2001-03" || len(got.Agents) != 1 {
		t.Fatalf("report = %s", raw)
	}
	var keys []string
	for k := range got.Agents[0] {
		keys = append(keys, k)
	}
	want := []string{"agent_id", "infra_cost_vnd", "margin", "model_cost_vnd", "profit_vnd", "revenue_vnd", "status", "workspace_id", "workspace_name"}
	if len(keys) != len(want) {
		t.Errorf("row keys = %v, want %v", keys, want)
	}
	for _, k := range want {
		if _, ok := got.Agents[0][k]; !ok {
			t.Errorf("row lacks %q", k)
		}
	}
	if got.Agents[0]["margin"] != nil || got.Agents[0]["infra_cost_vnd"] != nil {
		t.Errorf("unset values are not null: %v", got.Agents[0])
	}
}

func TestMarginReportJSONIsAnEmptyArrayWithNoRows(t *testing.T) {
	p, _ := ParsePeriod("2001-03")
	raw, _ := json.Marshal(MarginReportJSON(p, nil))
	if !reflect.DeepEqual(string(raw), `{"agents":[],"period":"2001-03"}`) {
		t.Errorf("empty report = %s", raw)
	}
}

// The usage line is named for the agent by a key that does not say it is managed:
// the customer sees the meter on the invoice.
func TestUsageMeterDoesNotCallTheAgentManaged(t *testing.T) {
	m := usageMeter("ababab00-0000-4000-8000-000000000001")
	if m != "agent:ababab00-0000-4000-8000-000000000001" {
		t.Errorf("meter = %q", m)
	}
	if strings.Contains(strings.ToLower(m), "managed") {
		t.Errorf("meter %q names the agent as managed", m)
	}
}
