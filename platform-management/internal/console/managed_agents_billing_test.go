package console

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/TuPK/multica/platform-management/internal/managedagent"
)

// Phase 2 routes: pricing rows, the switch to metering, the profit report, the infra
// cost and the close of a period. Fake UUIDs and test values only. The fake answers
// with canned rows; the rules are tested in internal/managedagent.

const (
	billPricingID = "fefefe00-0000-4000-8000-000000000001"
	billPeriod    = "2030-06"
	billPath      = managedPath + "/margin"
)

// fakeBilling records the Phase 2 calls and holds their canned results.
type fakeBilling struct {
	pricing       []managedagent.Pricing
	pricingIn     []managedagent.PricingInput
	metering      []string
	margin        []managedagent.MarginRow
	marginPeriods []string
	infra         []string // "<period> <agent id> <value>"
	closes        []string // period keys
	closed        int
	err           error
}

// writes counts the Phase 2 writes that reached the fake.
func (b *fakeBilling) writes() int {
	return len(b.pricingIn) + len(b.metering) + len(b.infra) + len(b.closes)
}

func billingRow(status string) managedagent.MarginRow {
	return managedagent.MarginRow{
		AgentID: managedAgentID, WorkspaceID: wsID, WorkspaceName: wsName, Status: status,
		RevenueVND: 3, ModelCostVND: 2,
	}
}

func (f *fakeManagedAgents) ListPricing(_ context.Context) ([]managedagent.Pricing, error) {
	return f.bill.pricing, f.bill.err
}

func (f *fakeManagedAgents) CreatePricing(_ context.Context, in managedagent.PricingInput) (managedagent.Pricing, error) {
	f.bill.pricingIn = append(f.bill.pricingIn, in)
	if f.bill.err != nil {
		return managedagent.Pricing{}, f.bill.err
	}
	return managedagent.Pricing{ID: billPricingID, EffectiveFrom: in.EffectiveFrom, State: managedagent.StateScheduled, CreatedAt: t0}, nil
}

func (f *fakeManagedAgents) SwitchToMetering(_ context.Context, by managedagent.Actor, agentID string) (managedagent.Agent, error) {
	f.bill.metering = append(f.bill.metering, agentID)
	f.actors = append(f.actors, by)
	if f.bill.err != nil {
		return managedagent.Agent{}, f.bill.err
	}
	row := fakeManagedRow(managedagent.StatusActive)
	row.BillingMode = managedagent.BillingMetered
	return row, nil
}

func (f *fakeManagedAgents) Margin(_ context.Context, p managedagent.Period) ([]managedagent.MarginRow, error) {
	f.bill.marginPeriods = append(f.bill.marginPeriods, p.Key)
	if f.bill.err != nil {
		return nil, f.bill.err
	}
	return f.bill.margin, nil
}

func (f *fakeManagedAgents) SetInfra(_ context.Context, p managedagent.Period, agentID string, infra int64) (managedagent.MarginRow, error) {
	f.bill.infra = append(f.bill.infra, p.Key+" "+agentID+" "+itoa(infra))
	if f.bill.err != nil {
		return managedagent.MarginRow{}, f.bill.err
	}
	return billingRow(managedagent.StatusOpen), nil
}

func (f *fakeManagedAgents) ClosePeriod(_ context.Context, by managedagent.Actor, p managedagent.Period) (int, error) {
	f.bill.closes = append(f.bill.closes, p.Key)
	f.actors = append(f.actors, by)
	if f.bill.err != nil {
		return 0, f.bill.err
	}
	return f.bill.closed, nil
}

func itoa(v int64) string {
	b, _ := json.Marshal(v)
	return string(b)
}

// responseList returns the one array of a response body, whatever its key.
func responseList(t *testing.T, body map[string]any) []any {
	t.Helper()
	for _, v := range body {
		if arr, ok := v.([]any); ok {
			return arr
		}
	}
	t.Fatalf("no list in the response: %v", body)
	return nil
}

func validPricingBody() string {
	return `{"effective_from":"2030-01-01T00:00:00Z","fx_vnd_per_usd":1.5,"k":2,"floor_vnd":1,"monthly_fee_vnd":2,"notice_days":3}`
}

func TestBillingReadsAreSupportAndSystemAdminOnly(t *testing.T) {
	e := newEnv(t)
	e.managed.bill.pricing = []managedagent.Pricing{{ID: billPricingID, EffectiveFrom: t0, State: managedagent.StateActive, CreatedAt: t0}}
	e.managed.bill.margin = []managedagent.MarginRow{billingRow(managedagent.StatusOpen)}
	for _, u := range []string{adminID, suppID} {
		wantStatus(t, e.do(u, "GET", managedPath+"/pricing", ""), http.StatusOK)
		wantStatus(t, e.do(u, "GET", billPath+"?period="+billPeriod, ""), http.StatusOK)
	}
	for _, u := range []string{tadminID, billID} {
		wantUnknownRoute(t, e.do(u, "GET", managedPath+"/pricing", ""))
		wantUnknownRoute(t, e.do(u, "GET", billPath+"?period="+billPeriod, ""))
	}
}

func TestBillingPricingListShape(t *testing.T) {
	e := newEnv(t)
	e.managed.bill.pricing = []managedagent.Pricing{{
		ID: billPricingID, EffectiveFrom: t0, State: managedagent.StateActive, CreatedAt: t0,
	}}
	rec := e.do(suppID, "GET", managedPath+"/pricing", "")
	wantStatus(t, rec, http.StatusOK)
	rows := responseList(t, decode(t, rec))
	row := rows[0].(map[string]any)
	if row["fx_vnd_per_usd"] != nil || row["monthly_fee_vnd"] != nil || row["state"] != "active" || row["id"] != billPricingID {
		t.Errorf("row = %v", row)
	}
}

func TestBillingPricingListEmptyIsAnArray(t *testing.T) {
	e := newEnv(t)
	rec := e.do(adminID, "GET", managedPath+"/pricing", "")
	wantStatus(t, rec, http.StatusOK)
	if !strings.Contains(rec.Body.String(), `"pricing":[]`) {
		t.Fatalf("body = %s", rec.Body.String())
	}
}

func TestBillingPricingCreatePassesTheExactValues(t *testing.T) {
	e := newEnv(t)
	rec := e.do(adminID, "POST", managedPath+"/pricing", validPricingBody())
	wantStatus(t, rec, http.StatusCreated)
	if len(e.managed.bill.pricingIn) != 1 {
		t.Fatalf("creates = %d", len(e.managed.bill.pricingIn))
	}
	in := e.managed.bill.pricingIn[0]
	if in.FxVNDPerUSD == nil || *in.FxVNDPerUSD != "1.5" || in.K == nil || *in.K != "2" {
		t.Errorf("decimals = %v %v, want the exact text", in.FxVNDPerUSD, in.K)
	}
	if in.FloorVND == nil || *in.FloorVND != 1 || in.MonthlyFeeVND == nil || *in.MonthlyFeeVND != 2 ||
		in.NoticeDays == nil || *in.NoticeDays != 3 {
		t.Errorf("integers = %+v", in)
	}
	if !in.EffectiveFrom.Equal(time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("effective_from = %v", in.EffectiveFrom)
	}
	if got := decode(t, rec)["pricing"].(map[string]any)["id"]; got != billPricingID {
		t.Errorf("created id = %v", got)
	}
}

func TestBillingPricingCreateAcceptsAnAbsentOrNullValue(t *testing.T) {
	e := newEnv(t)
	wantStatus(t, e.do(adminID, "POST", managedPath+"/pricing", `{"effective_from":"2030-01-01T00:00:00Z","k":null}`), http.StatusCreated)
	in := e.managed.bill.pricingIn[0]
	if in.K != nil || in.FxVNDPerUSD != nil || in.FloorVND != nil || in.NoticeDays != nil {
		t.Errorf("unset values are not nil: %+v", in)
	}
}

func TestBillingPricingCreateRejectsBadBodies(t *testing.T) {
	bodies := map[string]string{
		"no effective_from":   `{"k":1}`,
		"effective_from text": `{"effective_from":"yesterday"}`,
		"unknown field":       `{"effective_from":"2030-01-01T00:00:00Z","bogus":1}`,
		"quoted decimal":      `{"effective_from":"2030-01-01T00:00:00Z","fx_vnd_per_usd":"1.5"}`,
		"fraction in integer": `{"effective_from":"2030-01-01T00:00:00Z","floor_vnd":1.5}`,
		"string integer":      `{"effective_from":"2030-01-01T00:00:00Z","notice_days":"3"}`,
		"not json":            `not json`,
		"two values":          validPricingBody() + ` {}`,
	}
	for name, body := range bodies {
		e := newEnv(t)
		rec := e.do(adminID, "POST", managedPath+"/pricing", body)
		if rec.Code != http.StatusBadRequest || decode(t, rec)["code"] != "invalid_request" {
			t.Errorf("%s: %d %s, want 400 invalid_request", name, rec.Code, rec.Body.String())
		}
		if e.managed.bill.writes() != 0 {
			t.Errorf("%s reached the service", name)
		}
	}
}

func TestBillingPricingCreateMapsServiceRefusals(t *testing.T) {
	cases := []struct {
		err    *managedagent.Error
		status int
		code   string
	}{
		{&managedagent.Error{Status: 409, Code: managedagent.CodePricingExists, Message: "exists"}, 409, "pricing_exists"},
		{&managedagent.Error{Status: 400, Code: managedagent.CodeInvalidRequest, Message: "bad"}, 400, "invalid_request"},
	}
	for _, c := range cases {
		e := newEnv(t)
		e.managed.bill.err = c.err
		wantCode(t, e.do(adminID, "POST", managedPath+"/pricing", validPricingBody()), c.status, c.code)
	}
}

func TestBillingPricingWritesAreSystemAdminOnly(t *testing.T) {
	e := newEnv(t)
	wantCode(t, e.do(suppID, "POST", managedPath+"/pricing", validPricingBody()), http.StatusForbidden, "forbidden")
	if e.managed.bill.writes() != 0 {
		t.Fatalf("a support write reached the service: %+v", e.managed.bill)
	}
}

func TestBillingMeteringRoute(t *testing.T) {
	e := newEnv(t)
	rec := e.do(adminID, "POST", managedPath+"/"+managedAgentID+"/metering", "")
	wantStatus(t, rec, http.StatusOK)
	row := decode(t, rec)["managed_agent"].(map[string]any)
	if row["billing_mode"] != managedagent.BillingMetered {
		t.Errorf("billing_mode = %v", row["billing_mode"])
	}
	if len(e.managed.bill.metering) != 1 || e.managed.bill.metering[0] != managedAgentID {
		t.Fatalf("metering calls = %v", e.managed.bill.metering)
	}
	if a := e.managed.actors[len(e.managed.actors)-1]; a.ID != adminID {
		t.Errorf("actor = %+v, want the system_admin", a)
	}
}

func TestBillingMeteringRefusals(t *testing.T) {
	cases := []struct {
		err    *managedagent.Error
		status int
		code   string
	}{
		{&managedagent.Error{Status: 404, Code: managedagent.CodeNotFound, Message: "no row"}, 404, "managed_agent_not_found"},
		{&managedagent.Error{Status: 409, Code: managedagent.CodeAlreadyMetered, Message: "metered"}, 409, "already_metered"},
		{&managedagent.Error{Status: 409, Code: managedagent.CodePricingNotConfigured, Message: "no value"}, 409, "pricing_not_configured"},
		{&managedagent.Error{Status: 502, Code: managedagent.CodeNoticeNotSent, Message: "not sent"}, 502, "notice_not_sent"},
	}
	for _, c := range cases {
		e := newEnv(t)
		e.managed.bill.err = c.err
		wantCode(t, e.do(adminID, "POST", managedPath+"/"+managedAgentID+"/metering", ""), c.status, c.code)
	}
}

func TestBillingMeteringWritesAreSystemAdminOnly(t *testing.T) {
	e := newEnv(t)
	wantCode(t, e.do(suppID, "POST", managedPath+"/"+managedAgentID+"/metering", ""), http.StatusForbidden, "forbidden")
	wantUnknownRoute(t, e.do(billID, "POST", managedPath+"/"+managedAgentID+"/metering", ""))
	if len(e.managed.bill.metering) != 0 {
		t.Fatalf("a refused switch reached the service: %v", e.managed.bill.metering)
	}
	wantCode(t, e.do(adminID, "POST", managedPath+"/not-a-uuid/metering", ""), http.StatusNotFound, "not_found")
	if len(e.managed.bill.metering) != 0 {
		t.Fatal("a malformed id reached the service")
	}
}

func TestBillingMarginReportShape(t *testing.T) {
	e := newEnv(t)
	e.managed.bill.margin = []managedagent.MarginRow{billingRow(managedagent.StatusOpen)}
	rec := e.do(suppID, "GET", billPath+"?period="+billPeriod, "")
	wantStatus(t, rec, http.StatusOK)
	body := decode(t, rec)
	if body["period"] != billPeriod {
		t.Errorf("period = %v", body["period"])
	}
	row := responseList(t, body)[0].(map[string]any)
	if row["status"] != "open" || row["revenue_vnd"] != float64(3) || row["profit_vnd"] != nil || row["margin"] != nil ||
		row["workspace_name"] != wsName {
		t.Errorf("row = %v", row)
	}
	if e.managed.bill.marginPeriods[0] != billPeriod {
		t.Errorf("period passed = %v", e.managed.bill.marginPeriods)
	}
}

func TestBillingMarginRejectsABadPeriod(t *testing.T) {
	e := newEnv(t)
	for _, q := range []string{"", "?period=2030-6", "?period=2030-13", "?period=202406", "?period=2030-06-01"} {
		wantCode(t, e.do(adminID, "GET", billPath+q, ""), http.StatusBadRequest, "invalid_request")
	}
	if len(e.managed.bill.marginPeriods) != 0 {
		t.Fatalf("a bad period reached the service: %v", e.managed.bill.marginPeriods)
	}
}

func TestBillingClosePeriodRoute(t *testing.T) {
	e := newEnv(t)
	e.managed.bill.closed = 2
	rec := e.do(adminID, "POST", billPath+"/"+billPeriod+"/close", "")
	wantStatus(t, rec, http.StatusOK)
	if got := decode(t, rec)["closed"]; got != float64(2) {
		t.Errorf("closed = %v", got)
	}
	if len(e.managed.bill.closes) != 1 || e.managed.bill.closes[0] != billPeriod {
		t.Fatalf("closes = %v", e.managed.bill.closes)
	}
	wantCode(t, e.do(adminID, "POST", billPath+"/2030-6/close", ""), http.StatusBadRequest, "invalid_request")
	if len(e.managed.bill.closes) != 1 {
		t.Fatal("a bad period reached the service")
	}
}

func TestBillingClosePeriodIsSystemAdminOnly(t *testing.T) {
	e := newEnv(t)
	wantCode(t, e.do(suppID, "POST", billPath+"/"+billPeriod+"/close", ""), http.StatusForbidden, "forbidden")
	if len(e.managed.bill.closes) != 0 {
		t.Fatal("a support close reached the service")
	}
}

func TestBillingInfraRoute(t *testing.T) {
	e := newEnv(t)
	rec := e.do(adminID, "PUT", billPath+"/"+billPeriod+"/"+managedAgentID+"/infra", `{"infra_cost_vnd":5}`)
	wantStatus(t, rec, http.StatusOK)
	if _, ok := decode(t, rec)["margin"]; !ok {
		t.Errorf("no margin in the response: %s", rec.Body.String())
	}
	want := billPeriod + " " + managedAgentID + " 5"
	if len(e.managed.bill.infra) != 1 || e.managed.bill.infra[0] != want {
		t.Errorf("infra calls = %v, want %q", e.managed.bill.infra, want)
	}
}

func TestBillingInfraRejectsBadBodies(t *testing.T) {
	bodies := map[string]string{
		"negative":      `{"infra_cost_vnd":-1}`,
		"missing":       `{}`,
		"fraction":      `{"infra_cost_vnd":1.5}`,
		"string":        `{"infra_cost_vnd":"5"}`,
		"unknown field": `{"infra_cost_vnd":5,"bogus":1}`,
		"not json":      `[`,
	}
	for name, body := range bodies {
		e := newEnv(t)
		rec := e.do(adminID, "PUT", billPath+"/"+billPeriod+"/"+managedAgentID+"/infra", body)
		if rec.Code != http.StatusBadRequest || decode(t, rec)["code"] != "invalid_request" {
			t.Errorf("%s: %d %s, want 400 invalid_request", name, rec.Code, rec.Body.String())
		}
		if e.managed.bill.writes() != 0 {
			t.Errorf("%s reached the service", name)
		}
	}
}

func TestBillingInfraRefusals(t *testing.T) {
	e := newEnv(t)
	wantCode(t, e.do(adminID, "PUT", billPath+"/"+billPeriod+"/not-a-uuid/infra", `{"infra_cost_vnd":5}`), http.StatusNotFound, "not_found")
	if len(e.managed.bill.infra) != 0 {
		t.Fatal("a malformed id reached the service")
	}

	closed := newEnv(t)
	closed.managed.bill.err = &managedagent.Error{Status: 409, Code: managedagent.CodePeriodClosed, Message: "closed"}
	wantCode(t, closed.do(adminID, "PUT", billPath+"/"+billPeriod+"/"+managedAgentID+"/infra", `{"infra_cost_vnd":5}`), http.StatusConflict, "period_closed")

	sup := newEnv(t)
	wantCode(t, sup.do(suppID, "PUT", billPath+"/"+billPeriod+"/"+managedAgentID+"/infra", `{"infra_cost_vnd":5}`), http.StatusForbidden, "forbidden")
	if sup.managed.bill.writes() != 0 {
		t.Fatal("a support write reached the service")
	}
}

// A method a route does not list is a 404, the same as an unknown route.
func TestBillingRoutesAnswer404ForOtherMethods(t *testing.T) {
	cases := []struct{ method, path string }{
		{"PUT", managedPath + "/pricing"},
		{"DELETE", managedPath + "/pricing"},
		{"GET", managedPath + "/" + managedAgentID + "/metering"},
		{"POST", billPath},
		{"DELETE", billPath},
		{"GET", billPath + "/" + billPeriod + "/close"},
		{"POST", billPath + "/" + billPeriod + "/" + managedAgentID + "/infra"},
		{"GET", billPath + "/" + billPeriod + "/" + managedAgentID + "/infra"},
	}
	for _, c := range cases {
		e := newEnv(t)
		wantUnknownRoute(t, e.do(adminID, c.method, c.path, `{}`))
		if e.managed.bill.writes() != 0 {
			t.Errorf("%s %s reached the service", c.method, c.path)
		}
	}
}

// A billing write with no console Origin is refused before the service runs.
func TestBillingWritesNeedTheConsoleOrigin(t *testing.T) {
	e := newEnv(t)
	rec := e.doWith(adminID, "POST", managedPath+"/pricing", validPricingBody(), "")
	if rec.Code == http.StatusCreated || e.managed.bill.writes() != 0 {
		t.Fatalf("a write with no Origin got through: %d", rec.Code)
	}
}
