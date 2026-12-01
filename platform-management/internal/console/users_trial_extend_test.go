package console

import (
	"net/http"
	"testing"
	"time"

	"github.com/TuPK/multica/platform-management/audit"
)

// Matrix action users.trial_extend: system_admin only. An account with a trial is
// extended, an account with none starts one that ends the days from now, an id
// that matches no account is skipped, and every account that changed gets one
// audit row.

const (
	trialAccountA = "aaaaaaaa-0000-4000-8000-000000000001"
	trialAccountB = "aaaaaaaa-0000-4000-8000-000000000002"
	trialMissing  = "aaaaaaaa-0000-4000-8000-0000000000ff"
)

func seedTrials(e *env) {
	// Both accounts exist. A has a trial that ended an hour before the fake clock; B has none.
	e.store.users[trialAccountA] = "trial-a@example.test"
	e.store.users[trialAccountB] = "trial-b@example.test"
	e.store.trialEnds = map[string]time.Time{trialAccountA: t0.Add(-time.Hour)}
}

func TestSystemAdminExtendsATrialAndStartsOneWhereThereIsNone(t *testing.T) {
	e := newEnv(t)
	seedTrials(e)

	rec := e.do(adminID, "POST", "/api/platform/users/trial-extensions",
		`{"user_ids":["`+trialAccountA+`","`+trialAccountB+`","`+trialMissing+`"],"days":7}`)
	wantStatus(t, rec, http.StatusOK)
	m := decode(t, rec)

	updated, _ := m["updated"].([]any)
	if len(updated) != 2 {
		t.Fatalf("updated = %v, want the account with a trial and the account without one", m["updated"])
	}
	wantEnd := t0.Add(7 * 24 * time.Hour).UTC().Format(time.RFC3339)
	byID := map[string]map[string]any{}
	for _, u := range updated {
		row := u.(map[string]any)
		byID[row["user_id"].(string)] = row
	}
	a, b := byID[trialAccountA], byID[trialAccountB]
	if a == nil || a["trial_ends_at"] != wantEnd || a["new_trial"] != false {
		t.Fatalf("account with an ended trial = %v, want it to end %s and new_trial false (an ended trial counts from now)", a, wantEnd)
	}
	if b == nil || b["trial_ends_at"] != wantEnd || b["new_trial"] != true {
		t.Fatalf("account without a trial = %v, want a new trial ending %s with new_trial true", b, wantEnd)
	}
	if skipped, _ := m["skipped"].([]any); len(skipped) != 1 || skipped[0] != trialMissing {
		t.Fatalf("skipped = %v, want only the id with no account", m["skipped"])
	}
	if got := e.store.trialEnds[trialAccountB]; !got.Equal(t0.Add(7 * 24 * time.Hour)) {
		t.Fatalf("stored trial of the account without one = %v, want %v", got, t0.Add(7*24*time.Hour))
	}
}

func TestExtendingTrialsWritesOneAuditRowPerAccountChanged(t *testing.T) {
	e := newEnv(t)
	seedTrials(e)

	wantStatus(t, e.do(adminID, "POST", "/api/platform/users/trial-extensions",
		`{"user_ids":["`+trialAccountA+`","`+trialAccountB+`","`+trialMissing+`"],"days":3}`), http.StatusOK)

	if len(e.store.audits) != 2 {
		t.Fatalf("audit rows = %d, want 2 (both accounts that changed, not the missing id)", len(e.store.audits))
	}
	byTarget := map[string]audit.Entry{}
	for _, a := range e.store.audits {
		if a.Action != audit.ActionUserTrialExtended || a.TargetType != targetUser {
			t.Fatalf("entry = %+v", a)
		}
		byTarget[a.TargetID] = a
	}
	a, okA := byTarget[trialAccountA]
	b, okB := byTarget[trialAccountB]
	if !okA || !okB {
		t.Fatalf("audit targets = %v, want %s and %s", byTarget, trialAccountA, trialAccountB)
	}
	if a.Detail["days"] != 3 || a.Detail["new_trial"] != false {
		t.Fatalf("detail of the extended account = %v, want days 3 and new_trial false", a.Detail)
	}
	if b.Detail["days"] != 3 || b.Detail["new_trial"] != true {
		t.Fatalf("detail of the account that started a trial = %v, want days 3 and new_trial true", b.Detail)
	}
}

func TestDuplicateAccountIdsAreExtendedOnce(t *testing.T) {
	e := newEnv(t)
	seedTrials(e)

	rec := e.do(adminID, "POST", "/api/platform/users/trial-extensions",
		`{"user_ids":["`+trialAccountA+`","`+trialAccountA+`"],"days":1}`)
	wantStatus(t, rec, http.StatusOK)
	if got := len(decode(t, rec)["updated"].([]any)); got != 1 {
		t.Fatalf("updated rows = %d, want 1", got)
	}
	if len(e.store.audits) != 1 {
		t.Fatalf("audit rows = %d, want 1", len(e.store.audits))
	}
}

func TestTrialExtensionIsNotOpenToAdminSupportOrBilling(t *testing.T) {
	for _, who := range []string{tadminID, suppID, billID} {
		e := newEnv(t)
		seedTrials(e)
		rec := e.do(who, "POST", "/api/platform/users/trial-extensions",
			`{"user_ids":["`+trialAccountA+`"],"days":7}`)
		wantUnknownRouteOrNotFound(t, rec)
		if got := e.store.trialEnds[trialAccountA]; !got.Equal(t0.Add(-time.Hour)) {
			t.Fatalf("%s moved a trial to %v", who, got)
		}
		if len(e.store.audits) != 0 {
			t.Fatalf("%s wrote audit rows: %+v", who, e.store.audits)
		}
	}
}

func TestTrialExtensionRejectsBadInputAndWritesNothing(t *testing.T) {
	cases := map[string]string{
		"zero days":         `{"user_ids":["` + trialAccountA + `"],"days":0}`,
		"too many days":     `{"user_ids":["` + trialAccountA + `"],"days":366}`,
		"no accounts":       `{"user_ids":[],"days":7}`,
		"malformed account": `{"user_ids":["not-a-uuid"],"days":7}`,
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			seedTrials(e)
			wantStatus(t, e.do(adminID, "POST", "/api/platform/users/trial-extensions", body), http.StatusBadRequest)
			if got := e.store.trialEnds[trialAccountA]; !got.Equal(t0.Add(-time.Hour)) {
				t.Fatalf("a rejected request moved a trial to %v", got)
			}
			if len(e.store.audits) != 0 {
				t.Fatalf("a rejected request wrote audit rows: %+v", e.store.audits)
			}
		})
	}
}
