package console

import (
	"net/http"
	"testing"
	"time"

	"github.com/TuPK/multica/platform-management/audit"
)

// Matrix action users.trial_extend: system_admin only. An account with a trial
// moves, an account without one is reported as skipped, and every account that
// moved gets one audit row.

const (
	trialAccountA = "aaaaaaaa-0000-4000-8000-000000000001"
	trialAccountB = "aaaaaaaa-0000-4000-8000-000000000002"
)

func seedTrials(e *env) {
	// A has a trial that ended an hour before the fake clock; B has none.
	e.store.trialEnds = map[string]time.Time{trialAccountA: t0.Add(-time.Hour)}
}

func TestSystemAdminExtendsTrialsAndSkipsAccountsWithoutOne(t *testing.T) {
	e := newEnv(t)
	seedTrials(e)

	rec := e.do(adminID, "POST", "/api/platform/users/trial-extensions",
		`{"user_ids":["`+trialAccountA+`","`+trialAccountB+`"],"days":7}`)
	wantStatus(t, rec, http.StatusOK)
	m := decode(t, rec)

	updated, _ := m["updated"].([]any)
	if len(updated) != 1 {
		t.Fatalf("updated = %v, want only the account with a trial", m["updated"])
	}
	row := updated[0].(map[string]any)
	wantEnd := t0.Add(7 * 24 * time.Hour).UTC().Format(time.RFC3339)
	if row["user_id"] != trialAccountA || row["trial_ends_at"] != wantEnd {
		t.Fatalf("updated row = %v, want %s ending %s (an ended trial counts from now)", row, trialAccountA, wantEnd)
	}
	if skipped, _ := m["skipped"].([]any); len(skipped) != 1 || skipped[0] != trialAccountB {
		t.Fatalf("skipped = %v, want %s", m["skipped"], trialAccountB)
	}
	if _, ok := e.store.trialEnds[trialAccountB]; ok {
		t.Fatal("an account without a trial got one")
	}
}

func TestExtendingTrialsWritesOneAuditRowPerAccountMoved(t *testing.T) {
	e := newEnv(t)
	seedTrials(e)

	wantStatus(t, e.do(adminID, "POST", "/api/platform/users/trial-extensions",
		`{"user_ids":["`+trialAccountA+`","`+trialAccountB+`"],"days":3}`), http.StatusOK)

	if len(e.store.audits) != 1 {
		t.Fatalf("audit rows = %d, want 1 (only the account that moved)", len(e.store.audits))
	}
	a := e.store.audits[0]
	if a.Action != audit.ActionUserTrialExtended || a.TargetID != trialAccountA || a.TargetType != targetUser {
		t.Fatalf("entry = %+v", a)
	}
	if a.Detail["days"] != 3 {
		t.Fatalf("detail = %v, want days 3", a.Detail)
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
