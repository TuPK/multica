package middleware

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/TuPK/multica/server/internal/util"
)

const approvalTestUserID = "11111111-1111-1111-1111-111111111111"

type fakeApprovalLookup struct {
	status string
	err    error
	calls  int
}

func (f *fakeApprovalLookup) GetUserApprovalStatus(_ context.Context, id pgtype.UUID) (string, error) {
	f.calls++
	if util.UUIDToString(id) != approvalTestUserID {
		return "", pgx.ErrNoRows
	}
	return f.status, f.err
}

// runApprovalGate sends one request through RequireApprovedUser as an
// authenticated user, and reports the status code and whether the handler ran.
func runApprovalGate(t *testing.T, lookup approvalStatusLookup, method, path string, withUser bool) (int, string, bool) {
	t.Helper()
	reached := false
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reached = true
		w.WriteHeader(http.StatusOK)
	})
	req := httptest.NewRequest(method, path, nil)
	if withUser {
		req.Header.Set("X-User-ID", approvalTestUserID)
	}
	rec := httptest.NewRecorder()
	RequireApprovedUser(lookup)(next).ServeHTTP(rec, req)
	return rec.Code, rec.Body.String(), reached
}

func TestRequireApprovedUser_ApprovedUserPassesEverywhere(t *testing.T) {
	lookup := &fakeApprovalLookup{status: "approved"}
	for _, tc := range []struct{ method, path string }{
		{http.MethodGet, "/api/workspaces/abc/issues"},
		{http.MethodPost, "/api/workspaces"},
		{http.MethodGet, "/api/me"},
	} {
		code, _, reached := runApprovalGate(t, lookup, tc.method, tc.path, true)
		if code != http.StatusOK || !reached {
			t.Fatalf("%s %s: approved user got status %d reached=%v", tc.method, tc.path, code, reached)
		}
	}
}

func TestRequireApprovedUser_PendingUserIsRefusedWorkspaceAndAPIRoutes(t *testing.T) {
	lookup := &fakeApprovalLookup{status: "pending"}
	for _, tc := range []struct{ method, path string }{
		{http.MethodGet, "/api/workspaces/abc/issues"},
		{http.MethodPost, "/api/workspaces"},
		{http.MethodPost, "/api/invitations/abc/accept"},
		{http.MethodGet, "/api/workspaces/abc/members"},
	} {
		code, body, reached := runApprovalGate(t, lookup, tc.method, tc.path, true)
		if code != http.StatusForbidden || reached {
			t.Fatalf("%s %s: pending user got status %d reached=%v", tc.method, tc.path, code, reached)
		}
		if !strings.Contains(body, "account_pending_approval") {
			t.Fatalf("%s %s: body %q lacks the pending code", tc.method, tc.path, body)
		}
	}
}

func TestRequireApprovedUser_PendingUserCanReadOwnProfileAndWorkspaceList(t *testing.T) {
	lookup := &fakeApprovalLookup{status: "pending"}
	for _, path := range []string{"/api/me", "/api/workspaces"} {
		code, _, reached := runApprovalGate(t, lookup, http.MethodGet, path, true)
		if code != http.StatusOK || !reached {
			t.Fatalf("GET %s: pending user got status %d reached=%v", path, code, reached)
		}
	}
	// The allowlist is method-specific: a pending user cannot create a workspace
	// through the list path.
	code, _, reached := runApprovalGate(t, lookup, http.MethodPost, "/api/workspaces", true)
	if code != http.StatusForbidden || reached {
		t.Fatalf("POST /api/workspaces: pending user got status %d reached=%v", code, reached)
	}
}

func TestRequireApprovedUser_RejectedUserIsRefusedWithRejectedCode(t *testing.T) {
	lookup := &fakeApprovalLookup{status: "rejected"}
	code, body, reached := runApprovalGate(t, lookup, http.MethodGet, "/api/workspaces/abc/issues", true)
	if code != http.StatusForbidden || reached {
		t.Fatalf("rejected user got status %d reached=%v", code, reached)
	}
	if !strings.Contains(body, "account_rejected") {
		t.Fatalf("body %q lacks the rejected code", body)
	}
	// A rejected user still sees its own status, so the app can show the rejection.
	if code, _, reached := runApprovalGate(t, lookup, http.MethodGet, "/api/me", true); code != http.StatusOK || !reached {
		t.Fatalf("rejected user cannot read /api/me: status %d reached=%v", code, reached)
	}
}

func TestRequireApprovedUser_MissingUserIsUnauthorized(t *testing.T) {
	lookup := &fakeApprovalLookup{status: "approved"}
	code, _, reached := runApprovalGate(t, lookup, http.MethodGet, "/api/workspaces", false)
	if code != http.StatusUnauthorized || reached || lookup.calls != 0 {
		t.Fatalf("no user header: status %d reached=%v calls=%d", code, reached, lookup.calls)
	}
}

func TestRequireApprovedUser_UnknownUserIsUnauthorized(t *testing.T) {
	lookup := &fakeApprovalLookup{err: pgx.ErrNoRows}
	req := httptest.NewRequest(http.MethodGet, "/api/workspaces", nil)
	req.Header.Set("X-User-ID", "22222222-2222-2222-2222-222222222222")
	rec := httptest.NewRecorder()
	reached := false
	RequireApprovedUser(lookup)(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached = true })).ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized || reached {
		t.Fatalf("unknown user: status %d reached=%v", rec.Code, reached)
	}
}

func TestRequireApprovedUser_LookupFailureFailsClosed(t *testing.T) {
	lookup := &fakeApprovalLookup{status: "approved", err: errors.New("connection reset")}
	code, _, reached := runApprovalGate(t, lookup, http.MethodGet, "/api/workspaces", true)
	if code != http.StatusInternalServerError || reached {
		t.Fatalf("lookup failure: status %d reached=%v", code, reached)
	}
}

// The refusal body's error field is a sentence, and the code is in its own field.
// The web client shows err.message, so a code in the error field reaches the user raw.
func TestRequireApprovedUser_RefusalBodyCarriesASentenceNotTheCode(t *testing.T) {
	for _, status := range []string{ApprovalStatusPending, ApprovalStatusRejected} {
		lookup := &fakeApprovalLookup{status: status}
		_, body, _ := runApprovalGate(t, lookup, http.MethodGet, "/api/workspaces/abc/issues", true)
		var got struct {
			Error string `json:"error"`
			Code  string `json:"code"`
		}
		if err := json.Unmarshal([]byte(body), &got); err != nil {
			t.Fatalf("%s: body %q is not JSON: %v", status, body, err)
		}
		if got.Error == "" || got.Error == got.Code {
			t.Fatalf("%s: error field %q must be a sentence, not the code %q", status, got.Error, got.Code)
		}
		if got.Code == "" {
			t.Fatalf("%s: code field is empty", status)
		}
	}
}
