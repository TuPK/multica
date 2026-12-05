package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/TuPK/multica/server/internal/connectedapps"
	"github.com/TuPK/multica/server/internal/service"
	"github.com/jackc/pgx/v5/pgtype"
)

const testIntentID = "d2e439a3-a39e-4e2a-a47e-15f167fc5ede"

func TestParseCommentDecision(t *testing.T) {
	cases := []struct {
		name    string
		content string
		wantID  string
		wantRef string
		wantOK  bool
	}{
		{"vietnamese verb", "duyệt " + testIntentID + " 4347f36", testIntentID, "4347f36", true},
		{"ascii verb, capitalised", "Duyet " + testIntentID + " 4347f36", testIntentID, "4347f36", true},
		{"english verb", "approve " + testIntentID + " 4347f36", testIntentID, "4347f36", true},
		{"reply after the first line", "duyệt " + testIntentID + " 4347f36\nOK, ship it", testIntentID, "4347f36", true},
		{"surrounding spaces", "  duyệt " + testIntentID + "   4347f36  ", testIntentID, "4347f36", true},
		{"mentions the id only", "tôi đang xem " + testIntentID + " 4347f36", "", "", false},
		{"id on a later line", "ok\nduyệt " + testIntentID + " 4347f36", "", "", false},
		{"no ref", "duyệt " + testIntentID, "", "", false},
		{"short id is not accepted", "duyệt d2e439a3 4347f36", "", "", false},
		{"ordinary comment", "tôi duyệt phương án 1 nhé", "", "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			id, ref, ok := parseCommentDecision(tc.content)
			if ok != tc.wantOK || id != tc.wantID || ref != tc.wantRef {
				t.Fatalf("parseCommentDecision(%q) = (%q, %q, %v), want (%q, %q, %v)",
					tc.content, id, ref, ok, tc.wantID, tc.wantRef, tc.wantOK)
			}
		})
	}
}

func TestDeclaredCallCarriesRef(t *testing.T) {
	if got := declaredCall(""); got.Args != nil {
		t.Fatalf("no ref should leave the call empty, got args %v", got.Args)
	}
	call := declaredCall("4347f36")
	raw, err := json.Marshal(call)
	if err != nil {
		t.Fatal(err)
	}
	if got := declaredRef(raw); got != "4347f36" {
		t.Fatalf("declaredRef round trip = %q, want 4347f36", got)
	}
	if got := declaredRef([]byte(`{"tool":"","args":null}`)); got != "" {
		t.Fatalf("a call without a ref must read as empty, got %q", got)
	}
}

// TestCommentDecisionApprovesDeclaredIntent: a declared action is approved from the issue
// by a comment whose first line quotes the intent id and the declared ref. A wrong ref, an
// ordinary mention and a second approval change nothing, and each refusal says why.
func TestCommentDecisionApprovesDeclaredIntent(t *testing.T) {
	clearAppsFixtureIssues()
	f, _ := intentFixture(t)
	f.h.FeatureFlags = effectFlagsOn()
	f.h.durable.Effects = &service.EffectService{Queries: testHandler.Queries, Flags: effectFlagsOn()}
	ctx := context.Background()

	w := httptest.NewRecorder()
	f.h.DeclareEffect(w, effectAPIRequest(t, http.MethodPost, "/api/effects/declare", testUserID, f.taskID, map[string]any{
		"class": connectedapps.EffectShare, "target": "github:TuPK/mua_ngon_ecommerce:main",
		"summary": "Fast-forward origin/main to 4347f36", "ref": "4347f36",
	}))
	if w.Code != http.StatusOK {
		t.Fatalf("declare: %d %s", w.Code, w.Body.String())
	}
	var out DeclareEffectResponse
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if out.Decision != connectedapps.PolicyRehearse || out.IntentID == nil {
		t.Fatalf("share at L1 = %+v, want rehearse with an intent", out)
	}
	intentID := *out.IntentID

	if n := dbfx.Count(t, `SELECT count(*) FROM effect_intent WHERE id = $1 AND issue_id = $2`, intentID, f.issueID); n != 1 {
		t.Fatalf("intent is not on the task's issue (count %d): the approval would wake nobody", n)
	}
	issue, err := testHandler.Queries.GetIssue(ctx, parseUUID(f.issueID))
	if err != nil {
		t.Fatalf("load issue: %v", err)
	}
	author := parseUUID(testUserID)
	decide := func(content string) {
		t.Helper()
		f.h.decideIntentFromComment(httptest.NewRequest(http.MethodPost, "/", nil), issue, content, author, pgtype.Timestamptz{Time: time.Now(), Valid: true})
	}
	state := func() string {
		t.Helper()
		var s string
		if err := testPool.QueryRow(ctx, `SELECT state FROM effect_intent WHERE id = $1`, intentID).Scan(&s); err != nil {
			t.Fatalf("read state: %v", err)
		}
		return s
	}
	replies := func(fragment string) int {
		return dbfx.Count(t, `SELECT count(*) FROM comment WHERE issue_id = $1 AND type = 'system' AND content LIKE $2`, f.issueID, "%"+fragment+"%")
	}

	decide("duyệt " + intentID + " 9999999")
	if state() != "pending" || replies("không khớp") != 1 {
		t.Fatalf("wrong ref: state %q, refusals %d; want pending and one refusal", state(), replies("không khớp"))
	}

	decide("tôi đang xem " + intentID + " 4347f36")
	if state() != "pending" {
		t.Fatalf("an ordinary mention approved the intent: state %q", state())
	}

	decide("duyệt " + intentID + " 4347f36\nĐồng ý, đẩy đi.")
	if state() != "approved" {
		t.Fatalf("matching approval: state %q, want approved", state())
	}

	decide("duyệt " + intentID + " 4347f36")
	if replies("đã được xử lý") != 1 {
		t.Fatalf("a second approval should be refused as already decided, refusals: %d", replies("đã được xử lý"))
	}
}

// TestCommentDecisionExecutesAppActionByCallHash: an action the platform runs is approved
// from the issue by a comment quoting its call hash. A wrong hash runs nothing; the matching
// hash runs the call once.
func TestCommentDecisionExecutesAppActionByCallHash(t *testing.T) {
	clearAppsFixtureIssues()
	f, _ := intentFixture(t)
	f.h.durable.Effects = &service.EffectService{Queries: testHandler.Queries, Flags: effectFlagsOn()}
	ctx := context.Background()

	id := rehearsedSend(t, f, "Here is the quote.")
	// The apps gate reads the fixture's flags, so the comment decision's flags are set after it.
	f.h.FeatureFlags = effectFlagsOn()
	var hash, issueID string
	if err := testPool.QueryRow(ctx, `SELECT call_sha256, COALESCE(issue_id::text, '') FROM effect_intent WHERE id = $1`, id).Scan(&hash, &issueID); err != nil {
		t.Fatalf("read intent: %v", err)
	}
	if issueID == "" || issueID != f.issueID {
		t.Fatalf("app intent issue = %q, want the task's issue %q", issueID, f.issueID)
	}
	issue, err := testHandler.Queries.GetIssue(ctx, parseUUID(f.issueID))
	if err != nil {
		t.Fatalf("load issue: %v", err)
	}
	decide := func(content string) {
		t.Helper()
		f.h.decideIntentFromComment(httptest.NewRequest(http.MethodPost, "/", nil), issue, content, parseUUID(testUserID), pgtype.Timestamptz{Time: time.Now(), Valid: true})
	}
	state := func() string {
		t.Helper()
		var s string
		if err := testPool.QueryRow(ctx, `SELECT state FROM effect_intent WHERE id = $1`, id).Scan(&s); err != nil {
			t.Fatalf("read state: %v", err)
		}
		return s
	}

	decide("duyệt " + id + " " + strings.Repeat("0", 64))
	if state() != "pending" || len(f.sdk.executions()) != 0 {
		t.Fatalf("a wrong hash ran the action: state %q, calls %d", state(), len(f.sdk.executions()))
	}

	decide("duyệt " + id + " " + hash)
	if state() != "executed" {
		t.Fatalf("matching hash: state %q, want executed", state())
	}
	if n := len(f.sdk.executions()); n != 1 {
		t.Fatalf("provider calls = %d, want 1", n)
	}
}

// clearAppsFixtureIssues removes issues an earlier test left under the apps fixture's fixed
// title. The fixture's create answers 409 while one exists, so the order of the run would
// otherwise decide which tests fail.
func clearAppsFixtureIssues() {
	if testPool == nil {
		return
	}
	testPool.Exec(context.Background(), `DELETE FROM issue WHERE workspace_id = $1 AND title = 'apps confirmation test'`, testWorkspaceID)
}
