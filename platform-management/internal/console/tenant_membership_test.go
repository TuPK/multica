package console

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/TuPK/multica/platform-management/audit"
)

// Spec R6 section 3c.10 (TM1-TM5): system_admin links workspaces and users to a
// tenant, moves a workspace between tenants, and sets the status of several
// workspaces or users at once. Tenant admins and other roles get the flat 404.

const (
	freeWSID   = "bbbbbbbb-0000-0000-0000-0000000000c1"
	freeUserID = "dddddddd-0000-0000-0000-0000000000c2"
	freeMail   = "free@example.com"
)

// setupMembership adds a workspace with no tenant and a user with no tenant to
// the environment. The user belongs to a workspace of otherTenantID when inOther.
func setupMembership(e *env, inOther bool) {
	e.reader.tenantDetails[otherTenantID] = TenantDetail{TenantRow: TenantRow{ID: otherTenantID, Name: "Other tenant", Status: "active", CreatedAt: t0, LastActivityAt: t0}}
	e.reader.details[freeWSID] = WorkspaceDetail{WorkspaceRow: WorkspaceRow{ID: freeWSID, Name: "Free", Slug: "free", Status: "active", CreatedAt: t0}}
	e.reader.userDets[freeUserID] = UserDetail{UserRow: UserRow{ID: freeUserID, Email: freeMail, Name: "Free", Status: "active", CreatedAt: t0}}
	e.dir.emails[freeUserID] = freeMail
	e.store.users[freeUserID] = freeMail
	e.reader.tenantUsers = append(e.reader.tenantUsers, TenantUser{
		ID: custID, Email: custMail, AccountStatus: "active",
		Workspaces: []TenantUserWorkspace{{ID: wsID, Name: wsName, Role: "member"}},
	})
	if inOther {
		e.reader.userTenant[freeUserID] = otherTenantID
		e.reader.tenantUsers = append(e.reader.tenantUsers, TenantUser{
			ID: freeUserID, Email: freeMail, AccountStatus: "active",
			Workspaces: []TenantUserWorkspace{{ID: "bbbbbbbb-0000-0000-0000-0000000000c3", Name: "Elsewhere", Role: "member"}},
		})
	}
}

func auditActionsOf(e *env) []string {
	var out []string
	for _, a := range e.store.audits {
		out = append(out, a.Action)
	}
	return out
}

func TestMoveWorkspaceKeepsOneLink(t *testing.T) {
	e := newEnv(t)
	setupMembership(e, false)
	path := "/api/platform/tenants/" + tenantID + "/workspaces/" + wsID + "/move"
	wantStatus(t, e.do(adminID, "POST", path, `{"target_tenant_id":"`+otherTenantID+`"}`), http.StatusOK)
	if got := e.store.links[wsID]; got != otherTenantID {
		t.Fatalf("link after move = %q, want %q", got, otherTenantID)
	}
	if !slices.Contains(auditActionsOf(e), audit.ActionTenantWorkspaceMoved) {
		t.Fatalf("no %s audit row: %v", audit.ActionTenantWorkspaceMoved, auditActionsOf(e))
	}
	// The source tenant no longer lists the workspace; the move is not repeatable from it.
	wantUnknownRouteOrNotFound(t, e.do(adminID, "POST", path, `{"target_tenant_id":"`+tenantID+`"}`))
}

func TestMoveWorkspaceRefusesSameTenantAndUnknownTarget(t *testing.T) {
	e := newEnv(t)
	setupMembership(e, false)
	path := "/api/platform/tenants/" + tenantID + "/workspaces/" + wsID + "/move"
	wantCode(t, e.do(adminID, "POST", path, `{"target_tenant_id":"`+tenantID+`"}`), 400, "same_tenant")
	wantStatus(t, e.do(adminID, "POST", path, `{"target_tenant_id":"eeeeeeee-0000-0000-0000-00000000ffff"}`), http.StatusNotFound)
	if e.store.links[wsID] != tenantID {
		t.Fatalf("a refused move changed the link to %q", e.store.links[wsID])
	}
}

func TestAddWorkspaceToOtherTenantNeedsConfirmation(t *testing.T) {
	e := newEnv(t)
	setupMembership(e, false)
	path := "/api/platform/tenants/" + otherTenantID + "/workspaces"
	rec := e.do(adminID, "POST", path, `{"workspace_id":"`+wsID+`","confirm_move":false}`)
	wantCode(t, rec, http.StatusConflict, "workspace_in_other_tenant")
	body := decodeJSON(t, rec)
	if body["tenant_id"] != tenantID || body["tenant_name"] != "Acme tenant" {
		t.Fatalf("409 names %v, want the current tenant", body)
	}
	if e.store.links[wsID] != tenantID || len(e.store.audits) != 0 {
		t.Fatalf("a 409 wrote: link %q, audits %v", e.store.links[wsID], auditActionsOf(e))
	}

	wantStatus(t, e.do(adminID, "POST", path, `{"workspace_id":"`+wsID+`","confirm_move":true}`), http.StatusOK)
	if e.store.links[wsID] != otherTenantID {
		t.Fatalf("confirmed add left the link at %q", e.store.links[wsID])
	}
	if !slices.Contains(auditActionsOf(e), audit.ActionTenantWorkspaceMoved) {
		t.Fatalf("confirmed move wrote no %s row: %v", audit.ActionTenantWorkspaceMoved, auditActionsOf(e))
	}
}

func TestAddUnlinkedWorkspaceLinksIt(t *testing.T) {
	e := newEnv(t)
	setupMembership(e, false)
	path := "/api/platform/tenants/" + tenantID + "/workspaces"
	wantStatus(t, e.do(adminID, "POST", path, `{"workspace_id":"`+freeWSID+`"}`), http.StatusOK)
	if e.store.links[freeWSID] != tenantID {
		t.Fatalf("link = %q, want %q", e.store.links[freeWSID], tenantID)
	}
	if !slices.Contains(auditActionsOf(e), audit.ActionTenantWorkspaceAdded) {
		t.Fatalf("no %s row: %v", audit.ActionTenantWorkspaceAdded, auditActionsOf(e))
	}
	// Adding it again to the same tenant changes nothing.
	rec := e.do(adminID, "POST", path, `{"workspace_id":"`+freeWSID+`"}`)
	wantStatus(t, rec, http.StatusOK)
	if got := decodeJSON(t, rec)["changed"]; got != false {
		t.Fatalf("second add changed = %v, want false", got)
	}
}

func TestRemoveWorkspaceFromTenant(t *testing.T) {
	e := newEnv(t)
	path := "/api/platform/tenants/" + tenantID + "/workspaces/" + wsID + "/remove"
	wantStatus(t, e.do(adminID, "POST", path, ""), http.StatusOK)
	if _, ok := e.store.links[wsID]; ok {
		t.Fatal("the link survived the removal")
	}
	wantUnknownRouteOrNotFound(t, e.do(adminID, "POST", path, ""))
}

func TestAddUserToOtherTenantNeedsConfirmationAndMovesIt(t *testing.T) {
	e := newEnv(t)
	setupMembership(e, true)
	path := "/api/platform/tenants/" + tenantID + "/users"
	rec := e.do(adminID, "POST", path, `{"user_id":"`+freeUserID+`","confirm_move":false}`)
	wantCode(t, rec, http.StatusConflict, "user_in_other_tenant")
	if body := decodeJSON(t, rec); body["tenant_id"] != otherTenantID {
		t.Fatalf("409 names %v, want the other tenant", body)
	}
	if len(e.member.creates) != 0 || len(e.store.memberChanges) != 0 {
		t.Fatalf("a 409 queued work: creates %d, removals %d", len(e.member.creates), len(e.store.memberChanges))
	}

	wantStatus(t, e.do(adminID, "POST", path, `{"user_id":"`+freeUserID+`","confirm_move":true}`), http.StatusAccepted)
	if len(e.member.creates) != 1 || e.member.creates[0].workspaceID != wsID || e.member.creates[0].in.Email != freeMail {
		t.Fatalf("add request = %+v, want the tenant's workspace and the user's email", e.member.creates)
	}
	if len(e.store.memberChanges) != 1 || e.store.memberChanges[0].Kind != memberKindRemove {
		t.Fatalf("removal requests = %+v, want one remove in the other tenant", e.store.memberChanges)
	}
}

func TestAddUserWithoutTenantQueuesOnlyTheAdd(t *testing.T) {
	e := newEnv(t)
	setupMembership(e, false)
	path := "/api/platform/tenants/" + tenantID + "/users"
	wantStatus(t, e.do(adminID, "POST", path, `{"user_id":"`+freeUserID+`"}`), http.StatusAccepted)
	if len(e.member.creates) != 1 || len(e.store.memberChanges) != 0 {
		t.Fatalf("creates %d, removals %d", len(e.member.creates), len(e.store.memberChanges))
	}
}

func TestAddUserToTenantWithoutWorkspaceIsRefused(t *testing.T) {
	e := newEnv(t)
	setupMembership(e, false)
	e.reader.tenantDetails[otherTenantID] = TenantDetail{TenantRow: TenantRow{ID: otherTenantID, Name: "Other tenant"}}
	path := "/api/platform/tenants/" + otherTenantID + "/users"
	wantCode(t, e.do(adminID, "POST", path, `{"user_id":"`+freeUserID+`"}`), http.StatusConflict, "tenant_has_no_workspace")
}

func TestBulkWorkspaceStatusReturnsPerItemResults(t *testing.T) {
	e := newEnv(t)
	setupMembership(e, false)
	path := "/api/platform/tenants/" + tenantID + "/bulk-status"
	body := `{"target":"workspaces","ids":["` + wsID + `","` + freeWSID + `","` + wsID + `"],"status":"suspended","reason":"abuse review"}`
	rec := e.do(adminID, "POST", path, body)
	wantStatus(t, rec, http.StatusOK)
	results := decodeResults(t, rec)
	if len(results) != 2 {
		t.Fatalf("results = %v, want one per distinct id", results)
	}
	if results[0]["id"] != wsID || results[0]["ok"] != true || results[0]["changed"] != true {
		t.Errorf("in-tenant result = %v", results[0])
	}
	if results[1]["id"] != freeWSID || results[1]["ok"] != false || results[1]["code"] != "not_in_tenant" {
		t.Errorf("out-of-tenant result = %v", results[1])
	}
	if len(e.tstat.batches) != 1 || e.tstat.batches[0] != tenantID+" suspended "+wsID+","+freeWSID {
		t.Fatalf("batches = %v", e.tstat.batches)
	}
}

func TestBulkWorkspaceStatusRefusesDeletionAndBadIDs(t *testing.T) {
	e := newEnv(t)
	path := "/api/platform/tenants/" + tenantID + "/bulk-status"
	wantCode(t, e.do(adminID, "POST", path, `{"target":"workspaces","ids":["`+wsID+`"],"status":"pending_deletion","reason":"r"}`), 400, "invalid_status")
	wantCode(t, e.do(adminID, "POST", path, `{"target":"workspaces","ids":["nope"],"status":"suspended","reason":"r"}`), 400, "invalid_ids")
	wantCode(t, e.do(adminID, "POST", path, `{"target":"workspaces","ids":[],"status":"suspended","reason":"r"}`), 400, "invalid_ids")
	wantCode(t, e.do(adminID, "POST", path, `{"target":"tenants","ids":["`+wsID+`"],"status":"suspended","reason":"r"}`), 400, "invalid_target")
	if len(e.tstat.batches) != 0 {
		t.Fatalf("a refused batch reached the service: %v", e.tstat.batches)
	}
}

func TestBulkUserStatusReturnsPerItemResults(t *testing.T) {
	e := newEnv(t)
	setupMembership(e, false)
	e.store.accounts[custID] = "active"
	path := "/api/platform/tenants/" + tenantID + "/bulk-status"
	body := `{"target":"users","ids":["` + custID + `","` + freeUserID + `","` + adminID + `"],"status":"suspended","reason":"fraud review"}`
	rec := e.do(adminID, "POST", path, body)
	wantStatus(t, rec, http.StatusOK)
	results := decodeResults(t, rec)
	if len(results) != 3 {
		t.Fatalf("results = %v", results)
	}
	if results[0]["ok"] != true || results[0]["changed"] != true {
		t.Errorf("member result = %v", results[0])
	}
	if results[1]["code"] != "not_in_tenant" || results[2]["code"] != "self_target" {
		t.Errorf("outside results = %v, %v; the caller's own id is self_target", results[1], results[2])
	}
	if e.store.accounts[custID] != "suspended" {
		t.Fatalf("account status = %q, want suspended", e.store.accounts[custID])
	}
	if _, ok := e.store.accounts[freeUserID]; ok {
		t.Fatal("a user outside the tenant was written")
	}
	if len(e.pub.sent) != 1 || e.pub.sent[0].user != custID {
		t.Errorf("published account changes = %v, want one for the changed user", e.pub.sent)
	}
	if !slices.Contains(auditActionsOf(e), audit.ActionTenantBulkStatusChanged) {
		t.Fatalf("no %s row: %v", audit.ActionTenantBulkStatusChanged, auditActionsOf(e))
	}
}

func TestBulkUserStatusReportsLockedAccountAndKeepsTheRest(t *testing.T) {
	e := newEnv(t)
	setupMembership(e, false)
	e.store.accounts[custID] = "pending_deletion"
	e.reader.tenantUsers = append(e.reader.tenantUsers, TenantUser{ID: freeUserID, Email: freeMail, AccountStatus: "active"})
	e.store.accounts[freeUserID] = "active"
	path := "/api/platform/tenants/" + tenantID + "/bulk-status"
	rec := e.do(adminID, "POST", path, `{"target":"users","ids":["`+custID+`","`+freeUserID+`"],"status":"suspended","reason":"r"}`)
	wantStatus(t, rec, http.StatusOK)
	results := decodeResults(t, rec)
	if results[0]["code"] != "account_locked" {
		t.Errorf("locked result = %v", results[0])
	}
	if results[1]["ok"] != true || results[1]["changed"] != true {
		t.Errorf("second result = %v, want applied", results[1])
	}
	if e.store.accounts[custID] != "pending_deletion" || e.store.accounts[freeUserID] != "suspended" {
		t.Fatalf("accounts = %v", e.store.accounts)
	}
}

// Admin of a tenant reads its own tenant but gets the flat 404 on every write
// here, and a tenant that is not its own reads as missing too.
func TestTenantAdminGetsNotFoundOnMembershipWrites(t *testing.T) {
	e := newEnv(t)
	setupMembership(e, false)
	writes := []struct{ path, body string }{
		{"/api/platform/tenants/" + tenantID + "/workspaces", `{"workspace_id":"` + freeWSID + `"}`},
		{"/api/platform/tenants/" + tenantID + "/workspaces/" + wsID + "/remove", ""},
		{"/api/platform/tenants/" + tenantID + "/workspaces/" + wsID + "/move", `{"target_tenant_id":"` + otherTenantID + `"}`},
		{"/api/platform/tenants/" + tenantID + "/users", `{"user_id":"` + freeUserID + `"}`},
		{"/api/platform/tenants/" + tenantID + "/bulk-status", `{"target":"users","ids":["` + custID + `"],"status":"suspended","reason":"r"}`},
		{"/api/platform/tenants/" + tenantID + "/bulk-status", `{"target":"workspaces","ids":["` + wsID + `"],"status":"suspended","reason":"r"}`},
		{"/api/platform/tenants/" + otherTenantID + "/workspaces", `{"workspace_id":"` + freeWSID + `"}`},
		{"/api/platform/tenants/" + otherTenantID + "/bulk-status", `{"target":"users","ids":["` + custID + `"],"status":"suspended","reason":"r"}`},
	}
	for _, w := range writes {
		wantUnknownRouteOrNotFound(t, e.do(tadminID, "POST", w.path, w.body))
	}
	if e.store.links[wsID] != tenantID || len(e.tstat.batches) != 0 || len(e.member.creates) != 0 || len(e.store.memberChanges) != 0 {
		t.Fatal("an admin write reached the store")
	}
	if e.store.accounts[custID] != "" {
		t.Fatalf("an admin bulk status wrote account %q", e.store.accounts[custID])
	}
}

// The billing and support roles are refused the same way.
func TestOtherRolesGetNotFoundOnMembershipWrites(t *testing.T) {
	e := newEnv(t)
	wantUnknownRouteOrNotFound(t, e.do(suppID, "POST", "/api/platform/tenants/"+tenantID+"/workspaces", `{"workspace_id":"`+freeWSID+`"}`))
	wantUnknownRouteOrNotFound(t, e.do(billID, "POST", "/api/platform/tenants/"+tenantID+"/bulk-status", `{"target":"users","ids":["`+custID+`"],"status":"suspended","reason":"r"}`))
}

func decodeResults(t *testing.T, rec *httptest.ResponseRecorder) []map[string]any {
	t.Helper()
	var body struct {
		Results []map[string]any `json:"results"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	return body.Results
}
