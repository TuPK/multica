package middleware

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

type fakeTrialLookup struct {
	endsAt    pgtype.Timestamptz
	endsErr   error
	paid      bool
	paidErr   error
	paidCalls int
}

func (f *fakeTrialLookup) GetUserTrialEndsAt(context.Context, pgtype.UUID) (pgtype.Timestamptz, error) {
	return f.endsAt, f.endsErr
}

func (f *fakeTrialLookup) HasPaidWorkspaceMembership(context.Context, pgtype.UUID) (bool, error) {
	f.paidCalls++
	return f.paid, f.paidErr
}

var (
	trialNow      = time.Date(2026, 3, 10, 12, 0, 0, 0, time.UTC)
	trialUserUUID = "11111111-1111-1111-1111-111111111111"
)

func ts(t time.Time) pgtype.Timestamptz { return pgtype.Timestamptz{Time: t, Valid: true} }

// serveGate runs one request through RequireTrialActive and reports the status and whether next ran.
func serveGate(t *testing.T, lookup trialLookup, method, path string) (status int, reached bool) {
	t.Helper()
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reached = true
		w.WriteHeader(http.StatusOK)
	})
	req := httptest.NewRequest(method, path, nil)
	req.Header.Set("X-User-ID", trialUserUUID)
	rec := httptest.NewRecorder()
	RequireTrialActive(lookup, func() time.Time { return trialNow })(next).ServeHTTP(rec, req)
	return rec.Code, reached
}

func TestRequireTrialActive(t *testing.T) {
	past := ts(trialNow.Add(-time.Hour))
	future := ts(trialNow.Add(time.Hour))
	for _, tc := range []struct {
		name       string
		lookup     *fakeTrialLookup
		method     string
		path       string
		wantStatus int
		wantNext   bool
	}{
		{"no trial passes", &fakeTrialLookup{}, http.MethodGet, "/api/issues", http.StatusOK, true},
		{"active trial passes", &fakeTrialLookup{endsAt: future}, http.MethodGet, "/api/issues", http.StatusOK, true},
		{"expired trial without paid plan is refused", &fakeTrialLookup{endsAt: past}, http.MethodGet, "/api/issues", http.StatusForbidden, false},
		{"expired trial with paid plan passes", &fakeTrialLookup{endsAt: past, paid: true}, http.MethodGet, "/api/issues", http.StatusOK, true},
		{"expired trial may read its profile", &fakeTrialLookup{endsAt: past}, http.MethodGet, "/api/me", http.StatusOK, true},
		{"expired trial may open billing", &fakeTrialLookup{endsAt: past}, http.MethodGet, "/api/cloud-subscriptions/summary", http.StatusOK, true},
		{"expired trial may not extend trials", &fakeTrialLookup{endsAt: past}, http.MethodPost, "/api/trial-extensions", http.StatusForbidden, false},
		{"expired trial may choose a plan", &fakeTrialLookup{endsAt: past}, http.MethodPost, "/api/cloud-subscriptions/checkout-sessions", http.StatusOK, true},
		{"expired trial may read its own permissions", &fakeTrialLookup{endsAt: past}, http.MethodGet, "/api/workspaces/11111111-1111-1111-1111-111111111111/permissions/me", http.StatusOK, true},
		{"expired trial may complete onboarding for its new workspace", &fakeTrialLookup{endsAt: past}, http.MethodPost, "/api/me/onboarding/complete-expired", http.StatusOK, true},
		{"expired trial may not use the regular onboarding completion", &fakeTrialLookup{endsAt: past}, http.MethodPost, "/api/me/onboarding/complete", http.StatusForbidden, false},
		{"expired trial may not read cloud usage", &fakeTrialLookup{endsAt: past}, http.MethodGet, "/api/cloud-subscriptions/usage", http.StatusForbidden, false},
		{"expired trial may not cancel a subscription", &fakeTrialLookup{endsAt: past}, http.MethodPost, "/api/cloud-subscriptions/cancel", http.StatusForbidden, false},
		{"lookup failure fails closed", &fakeTrialLookup{endsErr: errors.New("db down")}, http.MethodGet, "/api/issues", http.StatusInternalServerError, false},
		{"paid lookup failure fails closed", &fakeTrialLookup{endsAt: past, paidErr: errors.New("db down")}, http.MethodGet, "/api/issues", http.StatusInternalServerError, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			status, reached := serveGate(t, tc.lookup, tc.method, tc.path)
			if status != tc.wantStatus || reached != tc.wantNext {
				t.Fatalf("status=%d reached=%v, want status=%d reached=%v", status, reached, tc.wantStatus, tc.wantNext)
			}
		})
	}
}

func TestRequireTrialActiveRefusesUnknownUser(t *testing.T) {
	lookup := &fakeTrialLookup{endsErr: pgx.ErrNoRows}
	status, reached := serveGate(t, lookup, http.MethodGet, "/api/issues")
	if status != http.StatusUnauthorized || reached {
		t.Fatalf("status=%d reached=%v, want 401 and no pass-through", status, reached)
	}
}

func TestRequireTrialActiveSkipsPaidLookupWhileActive(t *testing.T) {
	lookup := &fakeTrialLookup{endsAt: ts(trialNow.Add(time.Hour))}
	serveGate(t, lookup, http.MethodGet, "/api/issues")
	if lookup.paidCalls != 0 {
		t.Fatalf("paid lookup ran %d times for an active trial, want 0", lookup.paidCalls)
	}
}
