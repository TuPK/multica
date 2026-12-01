package middleware

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/TuPK/multica/server/internal/auth"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

// approvalFake answers the approval lookup with a fixed status or error.
type approvalFake struct {
	status string
	err    error
}

func (f approvalFake) GetUserApprovalStatus(context.Context, pgtype.UUID) (string, error) {
	return f.status, f.err
}

// renewalWindowClaims are the claims of a session inside its renewal window.
// They are signed and parsed back, so the exp claim has the type the
// middleware reads from a verified token.
func renewalWindowClaims(t *testing.T, sub string) jwt.MapClaims {
	t.Helper()
	sid, err := auth.NewSessionID()
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	signed := generateToken(jwt.MapClaims{
		"sub":              sub,
		"email":            "renewal@delegora.io.vn",
		"sid":              sid,
		"exp":              now.Add(auth.AuthTokenTTL() / 4).Unix(),
		"iat":              now.Unix(),
		auth.AuthTimeClaim: now.Unix(),
		auth.AMRClaim:      []string{auth.AMROTP},
	}, auth.JWTSecret())
	claims, err := auth.ParseSessionToken(signed)
	if err != nil {
		t.Fatal(err)
	}
	return claims
}

// A pending account keeps its cookie but is not renewed. An approved or
// rejected account renews, so a rejected account can still read its notice.
// A failed lookup refuses renewal and so does not extend the session.
func TestSessionRenewalFollowsApprovalStatus(t *testing.T) {
	tests := []struct {
		name      string
		approvals approvalStatusLookup
		renewed   bool
	}{
		{"approved account renews", approvalFake{status: "approved"}, true},
		{"rejected account renews", approvalFake{status: "rejected"}, true},
		{"pending account is not renewed", approvalFake{status: ApprovalStatusPending}, false},
		{"failed lookup is not renewed", approvalFake{err: errors.New("database unavailable")}, false},
		{"no lookup renews", nil, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			sub := uuid.NewString()
			r := httptest.NewRequest(http.MethodGet, "/api/me", nil)
			w := httptest.NewRecorder()

			out := renewCookieSession(w, r, renewalWindowClaims(t, sub), true, nil, tt.approvals)

			if got := SessionRenewed(out); got != tt.renewed {
				t.Fatalf("SessionRenewed = %v, want %v", got, tt.renewed)
			}
			if got := w.Header().Get("Set-Cookie") != ""; got != tt.renewed {
				t.Fatalf("Set-Cookie written = %v, want %v", got, tt.renewed)
			}
		})
	}
}
