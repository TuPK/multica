package handler

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/TuPK/multica/server/internal/service"
	"github.com/TuPK/multica/server/internal/testutil"
)

// signoffTestEnv is a workspace with a squad whose template signs off with a tax_agent credential, an issue assigned to
// that squad, and members who hold or lack the credential. The squad template and the register are fixtures (P11).
type signoffTestEnv struct {
	signer string // a member who will hold the credential
	plain  string // a member with no credential
	guest  string // a guest of the workspace
	agent  string // the squad's leader agent, which acts through a task token
	squad  string
	issue  string
}

func setupSignoffTest(t *testing.T) signoffTestEnv {
	t.Helper()
	if testHandler == nil {
		t.Skip("database not available")
	}
	priorFlags := testHandler.FeatureFlags
	priorRules, priorRegisters := squadSignoffRules, squadRegisterIDs
	testHandler.FeatureFlags = regulationFlags(true)
	squadSignoffRules = func() map[string]squadSignoffRule {
		return map[string]squadSignoffRule{
			"tst_squad": {Credential: service.CredentialKindTaxAgent},
			"tst_plain": {Credential: service.CredentialKindTaxAgent},
		}
	}
	squadRegisterIDs = func(key string) []string {
		if key == "tst_squad" {
			return []string{"tst_register"}
		}
		return nil
	}
	useRegulationTestRegister(t)
	t.Cleanup(func() {
		testHandler.FeatureFlags = priorFlags
		squadSignoffRules, squadRegisterIDs = priorRules, priorRegisters
		testPool.Exec(t.Context(), `DELETE FROM member_credential WHERE workspace_id = $1`, testWorkspaceID)
		testPool.Exec(t.Context(), `DELETE FROM governance_event WHERE workspace_id = $1 AND kind = 'signoff'`, testWorkspaceID)
	})

	env := signoffTestEnv{
		signer: dbfx.User(t, "signoff signer", testutil.UniqueEmail("signoff-signer")),
		plain:  dbfx.User(t, "signoff plain", testutil.UniqueEmail("signoff-plain")),
		guest:  dbfx.User(t, "signoff guest", testutil.UniqueEmail("signoff-guest")),
	}
	dbfx.Member(t, testWorkspaceID, env.signer, "member")
	dbfx.Member(t, testWorkspaceID, env.plain, "member")
	dbfx.Member(t, testWorkspaceID, env.guest, "guest")
	runtime := dbfx.Runtime(t, "signoff runtime")
	env.agent = dbfx.Agent(t, "signoff leader", runtime)
	env.squad = dbfx.Squad(t, "signoff squad", env.agent, testutil.Cols{"template_key": "tst_squad"})
	// The guest reaches the issue through its project, which is the only way a guest sees an issue.
	project := dbfx.Project(t, "signoff project")
	dbfx.Exec(t, `INSERT INTO project_member (project_id, workspace_id, user_id) VALUES ($1::uuid, $2::uuid, $3::uuid)`, project, testWorkspaceID, env.guest)
	env.issue = dbfx.Issue(t, "signoff issue", testutil.Cols{"assignee_type": "squad", "assignee_id": env.squad, "status": "in_progress", "project_id": project})
	return env
}

// holdCredential gives the user a confirmed credential of the kind. The number is a fixture (P11).
func holdCredential(t *testing.T, userID, kind string, validUntil any) {
	t.Helper()
	dbfx.Exec(t, `INSERT INTO member_credential (id, workspace_id, user_id, kind, number, confirmed_by, confirmed_at, valid_until)
		VALUES ($1::uuid, $2::uuid, $3::uuid, $4, 'TST-100', $5::uuid, now(), $6)`,
		uuid.NewString(), testWorkspaceID, userID, kind, testUserID, validUntil)
}

// moveAs sets the issue's status as the user, or as the squad's leader agent when asAgent is true.
func moveAs(t *testing.T, asUser, issueID, status string, asAgent string) *testutil.Response {
	t.Helper()
	req := withURLParams(newRequestAs(asUser, http.MethodPut, "/api/issues/"+issueID, map[string]any{"status": status}), "id", issueID)
	if asAgent != "" {
		req.Header.Set("X-Actor-Source", "task_token")
		req.Header.Set("X-Agent-ID", asAgent)
	}
	return testutil.Call(t, testHandler.UpdateIssue, req)
}

func issueStatus(t *testing.T, issueID string) string {
	t.Helper()
	var status string
	dbfx.QueryRow(t, `SELECT status FROM issue WHERE id = $1::uuid`, issueID).Scan(&status)
	return status
}

// TestDoneRequiresSignoff: the squad's agent and a member without a credential are refused; a credentialed member completes the
// work, and the completion is recorded with its governance entry and label comment.
func TestDoneRequiresSignoff(t *testing.T) {
	env := setupSignoffTest(t)
	if code := moveAs(t, testUserID, env.issue, "done", env.agent).Want(http.StatusForbidden).Map()["code"]; code != "signoff_required" {
		t.Fatalf("agent refused with code %v, want signoff_required", code)
	}
	if code := moveAs(t, env.plain, env.issue, "done", "").Want(http.StatusForbidden).Map()["code"]; code != "signoff_required" {
		t.Fatalf("member without a credential refused with code %v, want signoff_required", code)
	}
	if got := issueStatus(t, env.issue); got != "in_progress" {
		t.Fatalf("refused moves left the issue %q, want in_progress", got)
	}

	holdCredential(t, env.signer, service.CredentialKindTaxAgent, nil)
	moveAs(t, env.signer, env.issue, "done", "").Want(http.StatusOK)
	if got := issueStatus(t, env.issue); got != "done" {
		t.Fatalf("status = %q, want done", got)
	}
	if n := dbfx.Count(t, `SELECT count(*) FROM governance_event WHERE workspace_id = $1 AND kind = 'signoff' AND subject_id = $2`, testWorkspaceID, env.issue); n != 1 {
		t.Fatalf("sign-off governance entries = %d, want 1", n)
	}
	var label string
	dbfx.QueryRow(t, `SELECT content FROM comment WHERE issue_id = $1 AND author_type = 'system' ORDER BY created_at DESC LIMIT 1`, env.issue).Scan(&label)
	for _, want := range []string{"Sổ quy định chuẩn tst_register v1.1.0", "đã soát và hoàn tất bởi signoff signer, đại lý thuế"} {
		if !strings.Contains(label, want) {
			t.Fatalf("label %q does not contain %q", label, want)
		}
	}
	if strings.Contains(label, "TST-100") {
		t.Fatalf("the label carries the credential number")
	}
}

// TestWrongKindRefused: a credential of another kind does not sign a move the squad's kind requires.
func TestWrongKindRefused(t *testing.T) {
	env := setupSignoffTest(t)
	holdCredential(t, env.signer, service.CredentialKindAccountant, nil)
	if code := moveAs(t, env.signer, env.issue, "done", "").Want(http.StatusForbidden).Map()["code"]; code != "signoff_required" {
		t.Fatalf("code = %v, want signoff_required", code)
	}
}

// TestExpiredCredentialRefused: a credential of the right kind that ended yesterday does not sign.
func TestExpiredCredentialRefused(t *testing.T) {
	env := setupSignoffTest(t)
	yesterday := time.Now().UTC().AddDate(0, 0, -1).Format("2006-01-02")
	holdCredential(t, env.signer, service.CredentialKindTaxAgent, yesterday)
	if code := moveAs(t, env.signer, env.issue, "done", "").Want(http.StatusForbidden).Map()["code"]; code != "signoff_required" {
		t.Fatalf("code = %v, want signoff_required", code)
	}
}

// TestGuestCannotSignoff: a guest holds the right credential and still cannot complete the work. The guest reaches the
// issue through its project, the only way a guest sees an issue.
func TestGuestCannotSignoff(t *testing.T) {
	env := setupSignoffTest(t)
	holdCredential(t, env.guest, service.CredentialKindTaxAgent, nil)
	if code := moveAs(t, env.guest, env.issue, "done", "").Want(http.StatusForbidden).Map()["code"]; code != "signoff_required" {
		t.Fatalf("code = %v, want signoff_required", code)
	}
	if got := issueStatus(t, env.issue); got != "in_progress" {
		t.Fatalf("a refused guest left the issue %q", got)
	}
}

// TestBatchDoneRequiresSignoff: the batch update runs the same check, refuses the whole batch, and passes for a credentialed member.
func TestBatchDoneRequiresSignoff(t *testing.T) {
	env := setupSignoffTest(t)
	batch := func(asUser string) *testutil.Response {
		req := newRequestAs(asUser, http.MethodPost, "/api/issues/batch-update", map[string]any{
			"issue_ids": []string{env.issue},
			"updates":   map[string]any{"status": "done"},
		})
		return testutil.Call(t, testHandler.BatchUpdateIssues, req)
	}
	if code := batch(env.plain).Want(http.StatusForbidden).Map()["code"]; code != "signoff_required" {
		t.Fatalf("batch code = %v, want signoff_required", code)
	}
	if got := issueStatus(t, env.issue); got != "in_progress" {
		t.Fatalf("refused batch left the issue %q", got)
	}
	holdCredential(t, env.signer, service.CredentialKindTaxAgent, nil)
	batch(env.signer).Want(http.StatusOK)
	if got := issueStatus(t, env.issue); got != "done" {
		t.Fatalf("status after a credentialed batch = %q, want done", got)
	}
}

// TestCancelNeedsNoSignoff: moving a sign-off squad's issue to cancelled is not a completion and passes for anyone who may edit it.
func TestCancelNeedsNoSignoff(t *testing.T) {
	env := setupSignoffTest(t)
	moveAs(t, env.plain, env.issue, "cancelled", "").Want(http.StatusOK)
	if got := issueStatus(t, env.issue); got != "cancelled" {
		t.Fatalf("status = %q, want cancelled", got)
	}
}

// TestOtherSquadUnaffected: an issue of a squad whose template signs nothing completes without a credential.
func TestOtherSquadUnaffected(t *testing.T) {
	env := setupSignoffTest(t)
	otherLeader := dbfx.Agent(t, "unsigned leader", dbfx.Runtime(t, "unsigned runtime"))
	other := dbfx.Squad(t, "unsigned squad", otherLeader, testutil.Cols{"template_key": "tst_unsigned"})
	unsigned := dbfx.Issue(t, "unsigned issue", testutil.Cols{"assignee_type": "squad", "assignee_id": other, "status": "in_progress"})
	moveAs(t, env.plain, unsigned, "done", "").Want(http.StatusOK)
}

// TestNoSignoffWhenFlagOff: with profession_packs off, the sign-off rule does not apply.
func TestNoSignoffWhenFlagOff(t *testing.T) {
	env := setupSignoffTest(t)
	testHandler.FeatureFlags = regulationFlags(false)
	moveAs(t, env.plain, env.issue, "done", "").Want(http.StatusOK)
}

// TestSignerIsTransitionActor: the governance entry names the member who made the move.
func TestSignerIsTransitionActor(t *testing.T) {
	env := setupSignoffTest(t)
	holdCredential(t, env.signer, service.CredentialKindTaxAgent, nil)
	moveAs(t, env.signer, env.issue, "done", "").Want(http.StatusOK)
	var actor string
	dbfx.QueryRow(t, `SELECT actor_id::text FROM governance_event WHERE workspace_id = $1 AND kind = 'signoff' AND subject_id = $2`, testWorkspaceID, env.issue).Scan(&actor)
	if actor != env.signer {
		t.Fatalf("governance actor = %s, want the signer %s", actor, env.signer)
	}
}

// TestLabelWithoutRegulation: a sign-off squad with no register gets a label that names no register.
func TestLabelWithoutRegulation(t *testing.T) {
	env := setupSignoffTest(t)
	holdCredential(t, env.signer, service.CredentialKindTaxAgent, nil)
	leader := dbfx.Agent(t, "plain leader", dbfx.Runtime(t, "plain runtime"))
	squad := dbfx.Squad(t, "plain squad", leader, testutil.Cols{"template_key": "tst_plain"})
	issue := dbfx.Issue(t, "plain issue", testutil.Cols{"assignee_type": "squad", "assignee_id": squad, "status": "in_progress"})
	moveAs(t, env.signer, issue, "done", "").Want(http.StatusOK)
	var label string
	dbfx.QueryRow(t, `SELECT content FROM comment WHERE issue_id = $1 AND author_type = 'system' ORDER BY created_at DESC LIMIT 1`, issue).Scan(&label)
	if strings.Contains(label, "Sổ quy định") {
		t.Fatalf("a squad with no register must not name one: %q", label)
	}
	if !strings.Contains(label, "đã soát và hoàn tất bởi signoff signer, đại lý thuế.") {
		t.Fatalf("label %q lacks the signer and kind", label)
	}
}
