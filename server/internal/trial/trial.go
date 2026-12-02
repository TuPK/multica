// Package trial holds the rules of the account trial: when a trial has ended,
// which requests an expired account keeps, and who may extend trials. It does
// no database access, so the rules are tested without a database. The
// middleware and the handlers read the stored state and call these rules.
package trial

import (
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/TuPK/multica/server/internal/util"
)

// SignupDays is the trial length of a public-signup account, counted from registration.
const SignupDays = 7

const (
	// MaxExtensionDays bounds one extension. A longer trial is a plan decision.
	MaxExtensionDays = 365
	// MaxExtensionUsers bounds one request so it stays a single UPDATE.
	MaxExtensionUsers = 100
)

// Error codes the clients switch on.
const (
	// CodeExpired refuses a request of an account whose trial ended without a paid plan.
	CodeExpired = "trial_expired"
	// CodeNotExpired refuses a request only an expired account may make: the account's trial is running, has no end, or a paid plan covers it.
	CodeNotExpired = "trial_not_expired"
	// CodeExtensionForbidden refuses an extension by an actor with no right to extend trials.
	CodeExtensionForbidden = "trial_extension_forbidden"
	// CodeExtensionNeedsBusiness refuses an extension in a workspace that is not a verified business account.
	CodeExtensionNeedsBusiness = "trial_extension_requires_business"
	// CodeTargetNotInWorkspace refuses an extension for an account outside the workspace.
	CodeTargetNotInWorkspace = "trial_target_not_in_workspace"
)

// Ended reports whether a trial that ends at endsAt has ended at now. A NULL end
// means the account has no trial, so it never ends.
func Ended(endsAt pgtype.Timestamptz, now time.Time) bool {
	return endsAt.Valid && !now.Before(endsAt.Time)
}

// ExemptRoutes lists the routes Exempt admits, with their chi patterns. The
// cmd/server test checks each one is registered, so a renamed route cannot leave
// a stale exemption.
var ExemptRoutes = []struct{ Method, Pattern string }{
	{http.MethodGet, "/api/me"},
	{http.MethodGet, "/api/workspaces"},
	{http.MethodPost, "/api/workspaces"},
	{http.MethodPost, "/api/me/onboarding/complete-expired"},
	{http.MethodGet, "/api/workspaces/{id}/permissions/me"},
	{http.MethodGet, "/api/workspaces/{id}/plans"},
	{http.MethodGet, "/api/workspaces/{id}/orders"},
	{http.MethodGet, "/api/workspaces/{id}/orders/{orderId}"},
	{http.MethodPut, "/api/workspaces/{id}/orders/{orderId}/buyer"},
	{http.MethodPut, "/api/workspaces/{id}/orders/{orderId}/invoice-buyer"},
	{http.MethodGet, "/api/cloud-subscriptions/summary"},
	{http.MethodGet, "/api/cloud-subscriptions/prices"},
	{http.MethodGet, "/api/cloud-subscriptions/billing-profile"},
	{http.MethodPut, "/api/cloud-subscriptions/billing-profile"},
	{http.MethodPost, "/api/cloud-subscriptions/checkout-sessions"},
	{http.MethodPost, "/api/cloud-subscriptions/plan-changes/preview"},
	{http.MethodPost, "/api/cloud-subscriptions/plan-changes"},
}

// Exempt reports whether a request may pass an expired account. Only the requests
// the upgrade flow makes are exempt: the account's profile, the workspace list
// and creation (a user with no workspace creates one, then buys a plan in it),
// the onboarding completion for that new workspace (its handler refuses an
// account whose trial has not expired), the workspace's own permissions, and
// the billing reads and writes that choose and pay for a plan. Usage, seats, portal, cancel, resume, and reconcile stay
// refused. Each exempt route is registered in cmd/server (trial exemption test).
func Exempt(method, path string) bool {
	if method == http.MethodGet && path == "/api/me" {
		return true
	}
	if path == "/api/workspaces" && (method == http.MethodGet || method == http.MethodPost) {
		return true
	}
	if method == http.MethodPost && path == "/api/me/onboarding/complete-expired" {
		return true
	}
	parts := strings.Split(strings.Trim(path, "/"), "/")
	if len(parts) >= 3 && parts[0] == "api" && parts[1] == "cloud-subscriptions" {
		return cloudSubscriptionExempt(method, strings.Join(parts[2:], "/"))
	}
	if len(parts) >= 4 && parts[0] == "api" && parts[1] == "workspaces" {
		return workspaceBillingExempt(method, parts[3:])
	}
	return false
}

// cloudSubscriptionExempt lists the /api/cloud-subscriptions routes the upgrade
// flow uses: the plan summary and prices, the billing profile the invoice needs,
// a checkout, and a plan change (preview and create).
func cloudSubscriptionExempt(method, sub string) bool {
	switch {
	case method == http.MethodGet && (sub == "summary" || sub == "prices" || sub == "billing-profile"):
		return true
	case method == http.MethodPut && sub == "billing-profile":
		return true
	case method == http.MethodPost && (sub == "checkout-sessions" || sub == "plan-changes" || sub == "plan-changes/preview"):
		return true
	}
	return false
}

// workspaceBillingExempt lists the workspace routes the upgrade flow uses, given
// the path segments after /api/workspaces/{id}: the caller's own permissions, the
// plan list, the orders of a purchase, and the buyer details entered before paying.
// The order usage route is not part of the upgrade and stays refused.
func workspaceBillingExempt(method string, sub []string) bool {
	switch {
	case method == http.MethodGet && equalSegments(sub, "permissions", "me"):
		return true
	case method == http.MethodGet && equalSegments(sub, "plans"):
		return true
	case method == http.MethodGet && equalSegments(sub, "orders"):
		return true
	case method == http.MethodGet && len(sub) == 2 && sub[0] == "orders":
		return true
	case method == http.MethodPut && len(sub) == 3 && sub[0] == "orders" && (sub[2] == "buyer" || sub[2] == "invoice-buyer"):
		return true
	}
	return false
}

func equalSegments(got []string, want ...string) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range want {
		if got[i] != want[i] {
			return false
		}
	}
	return true
}

// ExtensionCase holds the facts the extension decision reads. Facts, not queries,
// so the rules can be tested without a database.
type ExtensionCase struct {
	SystemAdmin       bool
	WorkspaceGiven    bool
	ActorRole         string // the actor's role in the workspace; "" when not a member
	BusinessVerified  bool
	AllTargetsMembers bool
}

// ExtensionRefusal returns the status and code that refuse an extension, and
// refused=false when it is allowed. A system admin may extend any account. A
// tenant admin may extend the members of a verified business workspace where
// the admin is an owner or admin. Every other account gets no extension.
func ExtensionRefusal(c ExtensionCase) (status int, code string, refused bool) {
	if c.SystemAdmin {
		return 0, "", false
	}
	if !c.WorkspaceGiven || (c.ActorRole != "owner" && c.ActorRole != "admin") {
		return http.StatusForbidden, CodeExtensionForbidden, true
	}
	if !c.BusinessVerified {
		return http.StatusForbidden, CodeExtensionNeedsBusiness, true
	}
	if !c.AllTargetsMembers {
		return http.StatusBadRequest, CodeTargetNotInWorkspace, true
	}
	return 0, "", false
}

// Message is the English sentence for a refusal code. Clients translate by code.
func Message(code string) string {
	switch code {
	case CodeExtensionNeedsBusiness:
		return "trials can be extended only in a verified business workspace"
	case CodeTargetNotInWorkspace:
		return "every account must be a member of the workspace"
	default:
		return "only a system administrator or an owner or admin of a business workspace can extend trials"
	}
}

// ParseUserIDs parses the requested account ids and drops duplicates, keeping the
// first occurrence's order. It fails on any malformed id.
func ParseUserIDs(raw []string) ([]pgtype.UUID, error) {
	seen := make(map[string]bool, len(raw))
	ids := make([]pgtype.UUID, 0, len(raw))
	for _, s := range raw {
		if seen[s] {
			continue
		}
		id, err := util.ParseUUID(s)
		if err != nil {
			return nil, err
		}
		seen[s] = true
		ids = append(ids, id)
	}
	return ids, nil
}
