package middleware

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/TuPK/multica/server/internal/util"
)

// Signup approval (operator approval of accounts created by public signup).
//
// A user created by public signup has approval_status 'pending' until an
// operator approves it in platform-management. The operator approval is
// required by the owner's product rule: it is the only human wait in the
// signup path, and nothing else may add one. The gate below is the one place
// that enforces the rule for authenticated requests: it runs after Auth on
// every user-scoped route group, so no handler repeats the check.

const (
	ApprovalStatusPending  = "pending"
	ApprovalStatusApproved = "approved"
	ApprovalStatusRejected = "rejected"

	// CodeAccountPendingApproval and CodeAccountRejected are the error codes the
	// web and desktop clients switch on to show the waiting or rejected screen.
	CodeAccountPendingApproval = "account_pending_approval"
	CodeAccountRejected        = "account_rejected"
)

// approvalStatusLookup reads one user's approval status. *db.Queries satisfies it.
type approvalStatusLookup interface {
	GetUserApprovalStatus(ctx context.Context, id pgtype.UUID) (string, error)
}

// approvalExemptRoutes are the only requests a pending or rejected user may
// make: reading its own profile (to learn its status) and listing workspaces
// (which is empty for a user with no approved membership, so the app can boot
// without an error). Everything else, including creating or joining a
// workspace, is refused until approval.
func approvalExempt(r *http.Request) bool {
	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/api/me":
		return true
	case r.Method == http.MethodGet && r.URL.Path == "/api/workspaces":
		return true
	}
	return false
}

// RequireApprovedUser refuses an authenticated request whose user is not approved.
// It must be placed after Auth, which sets X-User-ID for every user-bearing auth
// path. A failed lookup fails closed.
func RequireApprovedUser(queries approvalStatusLookup) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			userID := r.Header.Get("X-User-ID")
			if userID == "" {
				http.Error(w, `{"error":"missing authorization"}`, http.StatusUnauthorized)
				return
			}
			uid, err := util.ParseUUID(userID)
			if err != nil {
				http.Error(w, `{"error":"invalid token"}`, http.StatusUnauthorized)
				return
			}
			status, err := queries.GetUserApprovalStatus(r.Context(), uid)
			if errors.Is(err, pgx.ErrNoRows) {
				http.Error(w, `{"error":"invalid token"}`, http.StatusUnauthorized)
				return
			}
			if err != nil {
				slog.Error("signup approval lookup failed", "error", err, "path", r.URL.Path)
				http.Error(w, `{"error":"failed to check account approval"}`, http.StatusInternalServerError)
				return
			}
			if status == ApprovalStatusApproved || approvalExempt(r) {
				next.ServeHTTP(w, r)
				return
			}
			// The error field is a sentence for a reader of the raw body; the
			// clients switch on code and translate it.
			code, msg := CodeAccountPendingApproval, "this account is waiting for approval"
			if status == ApprovalStatusRejected {
				code, msg = CodeAccountRejected, "this account was not approved"
			}
			writeCodedError(w, http.StatusForbidden, code, msg)
		})
	}
}
