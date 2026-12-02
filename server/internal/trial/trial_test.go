package trial

import (
	"net/http"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
)

var now = time.Date(2026, 3, 10, 12, 0, 0, 0, time.UTC)

func at(t time.Time) pgtype.Timestamptz { return pgtype.Timestamptz{Time: t, Valid: true} }

func TestEnded(t *testing.T) {
	for _, tc := range []struct {
		name string
		end  pgtype.Timestamptz
		want bool
	}{
		{"no trial never ends", pgtype.Timestamptz{}, false},
		{"future end is active", at(now.Add(time.Second)), false},
		{"end at now has ended", at(now), true},
		{"past end has ended", at(now.Add(-time.Hour)), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := Ended(tc.end, now); got != tc.want {
				t.Fatalf("Ended = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestExempt(t *testing.T) {
	const ws = "/api/workspaces/11111111-1111-1111-1111-111111111111"
	const order = ws + "/orders/22222222-2222-2222-2222-222222222222"
	for _, tc := range []struct {
		method string
		path   string
		want   bool
	}{
		// The account and the workspace list.
		{http.MethodGet, "/api/me", true},
		{http.MethodPatch, "/api/me", false},
		{http.MethodGet, "/api/workspaces", true},
		{http.MethodPost, "/api/workspaces", true},
		{http.MethodDelete, "/api/workspaces", false},
		// Onboarding completion for the workspace the expired account just created.
		{http.MethodPost, "/api/me/onboarding/complete-expired", true},
		{http.MethodGet, "/api/me/onboarding/complete-expired", false},
		{http.MethodPost, "/api/me/onboarding/complete", false},
		{http.MethodPatch, "/api/me/onboarding", false},
		// The upgrade flow, workspace side.
		{http.MethodGet, ws + "/permissions/me", true},
		{http.MethodGet, ws + "/plans", true},
		{http.MethodGet, ws + "/orders", true},
		{http.MethodGet, order, true},
		{http.MethodPut, order + "/buyer", true},
		{http.MethodPut, order + "/invoice-buyer", true},
		// The upgrade flow, billing side.
		{http.MethodGet, "/api/cloud-subscriptions/summary", true},
		{http.MethodGet, "/api/cloud-subscriptions/prices", true},
		{http.MethodGet, "/api/cloud-subscriptions/billing-profile", true},
		{http.MethodPut, "/api/cloud-subscriptions/billing-profile", true},
		{http.MethodPost, "/api/cloud-subscriptions/checkout-sessions", true},
		{http.MethodPost, "/api/cloud-subscriptions/plan-changes/preview", true},
		{http.MethodPost, "/api/cloud-subscriptions/plan-changes", true},
		// Not part of the upgrade: refused.
		{http.MethodGet, "/api/cloud-subscriptions/usage", false},
		{http.MethodPost, "/api/cloud-subscriptions/seats/purchase-preview", false},
		{http.MethodPost, "/api/cloud-subscriptions/seats/purchases", false},
		{http.MethodPost, "/api/cloud-subscriptions/seats/reconcile", false},
		{http.MethodPost, "/api/cloud-subscriptions/portal-sessions", false},
		{http.MethodDelete, "/api/cloud-subscriptions/plan-changes/scheduled", false},
		{http.MethodPost, "/api/cloud-subscriptions/cancel", false},
		{http.MethodPost, "/api/cloud-subscriptions/resume", false},
		{http.MethodGet, order + "/usage", false},
		{http.MethodPut, order, false},
		{http.MethodGet, ws + "/quota-requests", false},
		{http.MethodPost, ws + "/quota-requests", false},
		{http.MethodGet, ws + "/app-call-usage", false},
		{http.MethodGet, ws + "/members", false},
		{http.MethodGet, ws + "/issues", false},
		{http.MethodGet, "/api/issues/limit-usage", false},
		{http.MethodPost, "/api/trial-extensions", false},
		{http.MethodGet, "/api/issues", false},
		{http.MethodGet, "/api/workspaces/plans", false},
		{http.MethodGet, "/api/cloud-subscriptionsx/summary", false},
	} {
		t.Run(tc.method+" "+tc.path, func(t *testing.T) {
			if got := Exempt(tc.method, tc.path); got != tc.want {
				t.Fatalf("Exempt(%s %s) = %v, want %v", tc.method, tc.path, got, tc.want)
			}
		})
	}
}

func TestExtensionRefusal(t *testing.T) {
	for _, tc := range []struct {
		name       string
		c          ExtensionCase
		wantStatus int
		wantCode   string
		wantRefuse bool
	}{
		{
			name: "system admin extends any account without a workspace",
			c:    ExtensionCase{SystemAdmin: true},
		},
		{
			name: "system admin extends accounts outside its workspace",
			c:    ExtensionCase{SystemAdmin: true, WorkspaceGiven: true, ActorRole: "member"},
		},
		{
			name:       "individual account without a workspace is refused",
			c:          ExtensionCase{},
			wantStatus: http.StatusForbidden, wantCode: CodeExtensionForbidden, wantRefuse: true,
		},
		{
			name:       "plain member of a business workspace is refused",
			c:          ExtensionCase{WorkspaceGiven: true, ActorRole: "member", BusinessVerified: true, AllTargetsMembers: true},
			wantStatus: http.StatusForbidden, wantCode: CodeExtensionForbidden, wantRefuse: true,
		},
		{
			name:       "non member is refused",
			c:          ExtensionCase{WorkspaceGiven: true, ActorRole: "", BusinessVerified: true, AllTargetsMembers: true},
			wantStatus: http.StatusForbidden, wantCode: CodeExtensionForbidden, wantRefuse: true,
		},
		{
			name:       "owner of an individual workspace is refused",
			c:          ExtensionCase{WorkspaceGiven: true, ActorRole: "owner", BusinessVerified: false, AllTargetsMembers: true},
			wantStatus: http.StatusForbidden, wantCode: CodeExtensionNeedsBusiness, wantRefuse: true,
		},
		{
			name:       "admin of an unverified business workspace is refused",
			c:          ExtensionCase{WorkspaceGiven: true, ActorRole: "admin", BusinessVerified: false},
			wantStatus: http.StatusForbidden, wantCode: CodeExtensionNeedsBusiness, wantRefuse: true,
		},
		{
			name:       "tenant admin cannot extend an account outside the workspace",
			c:          ExtensionCase{WorkspaceGiven: true, ActorRole: "admin", BusinessVerified: true, AllTargetsMembers: false},
			wantStatus: http.StatusBadRequest, wantCode: CodeTargetNotInWorkspace, wantRefuse: true,
		},
		{
			name: "tenant owner extends members of a verified business workspace",
			c:    ExtensionCase{WorkspaceGiven: true, ActorRole: "owner", BusinessVerified: true, AllTargetsMembers: true},
		},
		{
			name: "tenant admin extends members of a verified business workspace",
			c:    ExtensionCase{WorkspaceGiven: true, ActorRole: "admin", BusinessVerified: true, AllTargetsMembers: true},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			status, code, refused := ExtensionRefusal(tc.c)
			if refused != tc.wantRefuse {
				t.Fatalf("refused=%v, want %v", refused, tc.wantRefuse)
			}
			if refused && (status != tc.wantStatus || code != tc.wantCode) {
				t.Fatalf("status=%d code=%q, want status=%d code=%q", status, code, tc.wantStatus, tc.wantCode)
			}
		})
	}
}

func TestParseUserIDs(t *testing.T) {
	const a = "11111111-1111-1111-1111-111111111111"
	const b = "22222222-2222-2222-2222-222222222222"

	ids, err := ParseUserIDs([]string{a, b, a})
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(ids) != 2 {
		t.Fatalf("got %d ids, want 2 after dropping the duplicate", len(ids))
	}
	if ids[0].Bytes[0] != 0x11 || ids[1].Bytes[0] != 0x22 {
		t.Fatalf("order not kept: %x %x", ids[0].Bytes[0], ids[1].Bytes[0])
	}
	if _, err := ParseUserIDs([]string{a, "not-a-uuid"}); err == nil {
		t.Fatal("malformed id accepted, want error")
	}
}
