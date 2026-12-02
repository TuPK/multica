package middleware

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/TuPK/multica/server/internal/trial"
	"github.com/TuPK/multica/server/internal/util"
)

// Trial gate (a public-signup account whose trial ended).
//
// A public signup account gets a trial end at registration. When the trial has
// ended and no workspace of the account is on a paid plan, the account can use
// only the billing routes, its profile, and the workspace list. The app shows a
// blocking upgrade screen for the same state (user.trial_expired on /api/me).
// The gate runs after Auth and RequireApprovedUser on the user-scoped group. The
// rules are in package trial.

// trialLookup reads one user's trial end and whether a paid plan covers it. *db.Queries satisfies it.
type trialLookup interface {
	GetUserTrialEndsAt(ctx context.Context, id pgtype.UUID) (pgtype.Timestamptz, error)
	HasPaidWorkspaceMembership(ctx context.Context, userID pgtype.UUID) (bool, error)
}

// RequireTrialActive refuses an authenticated request whose account trial has
// ended and no workspace of the account is on a paid plan. It must be placed
// after Auth, which sets X-User-ID. A failed lookup fails closed.
func RequireTrialActive(queries trialLookup, now func() time.Time) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			uid, err := util.ParseUUID(r.Header.Get("X-User-ID"))
			if err != nil {
				http.Error(w, `{"error":"missing authorization"}`, http.StatusUnauthorized)
				return
			}
			endsAt, err := queries.GetUserTrialEndsAt(r.Context(), uid)
			if errors.Is(err, pgx.ErrNoRows) {
				http.Error(w, `{"error":"invalid token"}`, http.StatusUnauthorized)
				return
			}
			if err != nil {
				slog.Error("trial lookup failed", "error", err, "path", r.URL.Path)
				http.Error(w, `{"error":"failed to check trial"}`, http.StatusInternalServerError)
				return
			}
			if !trial.Ended(endsAt, now()) || trial.Exempt(r.Method, r.URL.Path) {
				next.ServeHTTP(w, r)
				return
			}
			paid, err := queries.HasPaidWorkspaceMembership(r.Context(), uid)
			if err != nil {
				slog.Error("paid membership lookup failed", "error", err, "path", r.URL.Path)
				http.Error(w, `{"error":"failed to check trial"}`, http.StatusInternalServerError)
				return
			}
			if paid {
				next.ServeHTTP(w, r)
				return
			}
			writeCodedError(w, http.StatusForbidden, trial.CodeExpired, "the trial has ended; choose a plan to continue")
		})
	}
}
