package service

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/multica-ai/multica/server/internal/connectedapps"
	"github.com/multica-ai/multica/server/internal/events"
	"github.com/multica-ai/multica/server/internal/featureflags"
	"github.com/multica-ai/multica/server/internal/testutil"
	"github.com/multica-ai/multica/server/internal/util"
	"github.com/multica-ai/multica/server/pkg/featureflag"
)

type fakeIntentExecutor struct {
	calls       []connectedapps.CanonicalCall
	err         error
	result      map[string]any
	emptyResult bool
}

func TestApproveProviderResultWithNUL(t *testing.T) {
	fx := newIntentServiceFixture(t)
	ctx := context.Background()
	if err := json.Unmarshal([]byte(`{"id":"draft\u0000id","nested":[{"bad\u0000key":"a\u0000b","literal":"\\u0000"}]}`), &fx.exec.result); err != nil {
		t.Fatal(err)
	}
	req := connectedapps.EffectRequest{
		WS: fx.ws, TaskID: util.MustParseUUID(fx.task), AgentID: util.MustParseUUID(fx.agent),
		MemberID: fx.user, IssueID: util.MustParseUUID(fx.issue), Source: connectedapps.SourceConnectedApp,
		Target: "gmail/GMAIL_CREATE_DRAFT", Class: connectedapps.EffectWrite,
		Reversibility: connectedapps.ReversibilityReversible, Summary: "Create draft", Prior: connectedapps.PolicyAllow,
	}
	ticket, err := fx.effects.Gate(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	call := connectedapps.CanonicalCall{Tool: "GMAIL_CREATE_DRAFT", AccountID: "acc-1", Args: map[string]any{}}
	id, err := fx.intents.Rehearse(ctx, ticket.EventID, req, call, "")
	if err != nil {
		t.Fatal(err)
	}
	it, err := fx.intents.Approve(ctx, fx.ws, fx.user, id, nil, "")
	if err != nil || it.State != "executed" {
		t.Fatalf("Approve state=%q err=%v", it.State, err)
	}
	var status string
	var rawResult, rawUndo []byte
	if err := fx.Pool.QueryRow(ctx, `SELECT status, result, undo FROM effect_event WHERE workspace_id=$1 AND intent_id=$2`, fx.ws, id).Scan(&status, &rawResult, &rawUndo); err != nil {
		t.Fatal(err)
	}
	var result, undo map[string]any
	if err := json.Unmarshal(rawResult, &result); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(rawUndo, &undo); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{"id": "draftid", "nested": []any{map[string]any{"badkey": "ab", "literal": `\u0000`}}}
	if status != "executed" || !reflect.DeepEqual(result, want) {
		t.Fatalf("event status=%q result=%#v", status, result)
	}
	args, ok := undo["args"].(map[string]any)
	if !ok || undo["tool"] != "GMAIL_DELETE_DRAFT" || args["draft_id"] != "draftid" {
		t.Fatalf("undo=%#v", undo)
	}
}

func (f *fakeIntentExecutor) ExecuteIntent(_ context.Context, _, _ pgtype.UUID, _ string, call connectedapps.CanonicalCall) (map[string]any, error) {
	f.calls = append(f.calls, call)
	if f.err != nil {
		return nil, f.err
	}
	if f.emptyResult {
		return nil, nil
	}
	if f.result != nil {
		return f.result, nil
	}
	return map[string]any{"ok": true}, nil
}

type intentServiceFixture struct {
	principalFixture
	ws      pgtype.UUID
	user    pgtype.UUID
	runtime string
	agent   string
	issue   string
	task    string
	effects *EffectService
	intents *IntentService
	exec    *fakeIntentExecutor
	now     time.Time
}

func newIntentServiceFixture(t *testing.T) *intentServiceFixture {
	t.Helper()
	f, _ := companyWorkspace(t)
	f.Cleanup(t, `DELETE FROM effect_intent WHERE workspace_id = $1`, f.WorkspaceID)
	f.Cleanup(t, `DELETE FROM effect_event WHERE workspace_id = $1`, f.WorkspaceID)
	f.Cleanup(t, `DELETE FROM comment WHERE workspace_id = $1`, f.WorkspaceID)

	provider := featureflag.NewStaticProvider()
	provider.Set(featureflags.DurableEffects, featureflag.Rule{Default: true})
	flags := featureflag.NewService(provider)

	runtimeID := f.Runtime(t, "intent runtime")
	agentID := f.Agent(t, "intent agent", runtimeID)
	issueID := f.Issue(t, "intent issue")
	taskID := f.Task(t, agentID, testutil.Cols{"issue_id": issueID, "runtime_id": runtimeID, "status": "running"})

	fx := &intentServiceFixture{
		principalFixture: f,
		ws:               util.MustParseUUID(f.WorkspaceID),
		user:             util.MustParseUUID(f.UserID),
		runtime:          runtimeID,
		agent:            agentID,
		issue:            issueID,
		task:             taskID,
		exec:             &fakeIntentExecutor{},
		now:              time.Date(2026, 11, 27, 10, 0, 0, 0, time.UTC),
	}
	fx.effects = &EffectService{Queries: f.q, Flags: flags, Now: func() time.Time { return fx.now }}
	fx.intents = &IntentService{
		Queries:   f.q,
		TxStarter: f.Pool,
		Flags:     flags,
		Apps:      fx.exec,
		Tasks:     &TaskService{Queries: f.q, TxStarter: f.Pool, Bus: events.New()},
		Now:       func() time.Time { return fx.now },
	}
	return fx
}

func (fx *intentServiceFixture) rehearseEmail(t *testing.T, body string) (pgtype.UUID, connectedapps.CanonicalCall) {
	t.Helper()
	ctx := context.Background()
	req := connectedapps.EffectRequest{
		WS:            fx.ws,
		TaskID:        util.MustParseUUID(fx.task),
		AgentID:       util.MustParseUUID(fx.agent),
		MemberID:      fx.user,
		IssueID:       util.MustParseUUID(fx.issue),
		Source:        connectedapps.SourceConnectedApp,
		Target:        "gmail/GMAIL_SEND_EMAIL",
		Class:         connectedapps.EffectSend,
		Reversibility: connectedapps.ReversibilityIrreversible,
		Summary:       "Send quote",
		Prior:         connectedapps.PolicyAllow,
	}
	ticket, err := fx.effects.Gate(ctx, req)
	if err != nil {
		t.Fatalf("Gate: %v", err)
	}
	call := connectedapps.CanonicalCall{
		Tool:      "GMAIL_SEND_EMAIL",
		AccountID: "acc-1",
		Args:      map[string]any{"to": "customer@example.com", "subject": "Quote", "body": body},
	}
	id, err := fx.intents.Rehearse(ctx, ticket.EventID, req, call, "customer requested the quote")
	if err != nil {
		t.Fatalf("Rehearse: %v", err)
	}
	return id, call
}

// TestEditedApproveRehashesAndComments: editing an intent's message text before approving
// recomputes call_sha256, executes the edited call once, and posts a system comment on the
// issue noting "đã sửa trước khi gửi" (durable spec 5.3, 5.6 item 2, plan B4).
func TestEditedApproveRehashesAndComments(t *testing.T) {
	fx := newIntentServiceFixture(t)
	ctx := context.Background()

	id, call := fx.rehearseEmail(t, "Original draft body.")
	before, err := fx.intents.Get(ctx, fx.ws, id)
	if err != nil {
		t.Fatalf("Get before approve: %v", err)
	}
	if before.CallSha256 != CallSHA256(call) {
		t.Fatalf("initial sha = %q, want %q", before.CallSha256, CallSHA256(call))
	}

	edited := connectedapps.CanonicalCall{
		Tool:      call.Tool,
		AccountID: call.AccountID,
		Args:      map[string]any{"to": "customer@example.com", "subject": "Quote", "body": "Edited final body."},
	}
	after, err := fx.intents.Approve(ctx, fx.ws, fx.user, id, &edited, "adjusted wording")
	if err != nil {
		t.Fatalf("Approve edited: %v", err)
	}
	if after.State != "executed" {
		t.Fatalf("state = %q, want executed", after.State)
	}
	wantSHA := CallSHA256(edited)
	if after.CallSha256 == before.CallSha256 || after.CallSha256 != wantSHA {
		t.Fatalf("call_sha256 after edit = %q, want %q (different from %q)", after.CallSha256, wantSHA, before.CallSha256)
	}
	if len(fx.exec.calls) != 1 || fx.exec.calls[0].Args["body"] != "Edited final body." {
		t.Fatalf("executed calls = %+v, want 1 call with edited body", fx.exec.calls)
	}

	var content string
	if err := fx.Pool.QueryRow(ctx,
		`SELECT content FROM comment WHERE issue_id = $1 AND author_type = 'system' ORDER BY created_at DESC LIMIT 1`,
		fx.issue).Scan(&content); err != nil {
		t.Fatalf("read system comment: %v", err)
	}
	if !strings.Contains(content, "đã sửa trước khi gửi") {
		t.Fatalf("system comment = %q, want it to note %q", content, "đã sửa trước khi gửi")
	}
}

func TestApproveProviderErrorWarnsAndCannotRunAgain(t *testing.T) {
	fx := newIntentServiceFixture(t)
	ctx := context.Background()
	id, _ := fx.rehearseEmail(t, "Send once")
	fx.exec.err = errors.New("provider response lost")

	it, err := fx.intents.Approve(ctx, fx.ws, fx.user, id, nil, "approved by user")
	if err != nil {
		t.Fatalf("Approve: %v", err)
	}
	if it.State != "failed" || !strings.Contains(it.DecisionNote, "action may or may not have run") || !strings.Contains(it.DecisionNote, "verify the account before retrying") || !strings.Contains(it.DecisionNote, "approved by user") {
		t.Fatalf("intent state = %q, decision note = %q", it.State, it.DecisionNote)
	}
	if n := fx.Count(t, `SELECT count(*) FROM effect_event WHERE intent_id = $1 AND workspace_id = $2 AND status = 'awaiting'`, id, fx.ws); n != 1 {
		t.Fatalf("awaiting events = %d, want 1", n)
	}
	var comment string
	if err := fx.Pool.QueryRow(ctx, `SELECT content FROM comment WHERE issue_id = $1 AND workspace_id = $2 AND author_type = 'system' ORDER BY created_at DESC LIMIT 1`, fx.issue, fx.ws).Scan(&comment); err != nil {
		t.Fatalf("read system comment: %v", err)
	}
	if !strings.Contains(comment, "verify the account before retrying") {
		t.Fatalf("system comment = %q, missing warning", comment)
	}
	if _, err := fx.intents.Approve(ctx, fx.ws, fx.user, id, nil, ""); !errors.Is(err, ErrIntentNotPending) {
		t.Fatalf("re-approve error = %v, want ErrIntentNotPending", err)
	}
	if len(fx.exec.calls) != 1 {
		t.Fatalf("provider calls = %d, want 1", len(fx.exec.calls))
	}
}

func TestApproveChangedAccountFailsBeforeProvider(t *testing.T) {
	fx := newIntentServiceFixture(t)
	ctx := context.Background()
	id, _ := fx.rehearseEmail(t, "Send once")
	fx.exec.err = connectedapps.ErrIntentAccountChanged

	it, err := fx.intents.Approve(ctx, fx.ws, fx.user, id, nil, "")
	if err != nil || it.State != "failed" || strings.Contains(it.DecisionNote, "action may or may not have run") {
		t.Fatalf("intent state = %q, decision note = %q, error = %v", it.State, it.DecisionNote, err)
	}
	if n := fx.Count(t, `SELECT count(*) FROM effect_event WHERE intent_id = $1 AND workspace_id = $2 AND status = 'failed'`, id, fx.ws); n != 1 {
		t.Fatalf("failed events = %d, want 1", n)
	}
}

func TestApprovePreSendErrorFailsEvent(t *testing.T) {
	fx := newIntentServiceFixture(t)
	ctx := context.Background()
	id, _ := fx.rehearseEmail(t, "Send once")
	fx.exec.err = connectedapps.ErrIntentNotSent

	it, err := fx.intents.Approve(ctx, fx.ws, fx.user, id, nil, "")
	if err != nil || it.State != "failed" || strings.Contains(it.DecisionNote, "action may or may not have run") {
		t.Fatalf("intent state = %q, decision note = %q, error = %v", it.State, it.DecisionNote, err)
	}
	if n := fx.Count(t, `SELECT count(*) FROM effect_event WHERE intent_id = $1 AND workspace_id = $2 AND status = 'failed'`, id, fx.ws); n != 1 {
		t.Fatalf("failed events = %d, want 1", n)
	}
}

// TestExpireWakesAgentOnce: after 72 hours a pending intent moves to expired, its effect
// event becomes blocked, and the agent is woken exactly once even if Expire runs again
// (durable spec 5.3, 5.6 item 4, plan B4).
func TestExpireWakesAgentOnce(t *testing.T) {
	fx := newIntentServiceFixture(t)
	ctx := context.Background()

	id, _ := fx.rehearseEmail(t, "Waiting for approval.")
	intentIDStr := util.UUIDToString(id)

	// Before 72 hours, Expire leaves this intent pending and wakes nobody.
	fx.now = fx.now.Add(71 * time.Hour)
	if _, err := fx.intents.Expire(ctx); err != nil {
		t.Fatalf("Expire before 72h: %v", err)
	}
	it, err := fx.intents.Get(ctx, fx.ws, id)
	if err != nil {
		t.Fatalf("Get before 72h: %v", err)
	}
	if it.State != "pending" {
		t.Fatalf("state before 72h = %q, want pending", it.State)
	}
	wakeCount := func() int {
		t.Helper()
		return fx.Count(t,
			`SELECT count(*) FROM agent_task_queue WHERE issue_id = $1 AND agent_id = $2 AND trigger_evidence_kind = 'effect_intent' AND trigger_evidence_ref_id = $3`,
			fx.issue, fx.agent, intentIDStr)
	}
	if n := wakeCount(); n != 0 {
		t.Fatalf("wakeup tasks before 72h = %d, want 0", n)
	}

	// Past 72 hours, Expire moves it to expired, blocks its event, and wakes the agent once.
	fx.now = fx.now.Add(2 * time.Hour)
	if _, err := fx.intents.Expire(ctx); err != nil {
		t.Fatalf("Expire after 72h: %v", err)
	}
	it, err = fx.intents.Get(ctx, fx.ws, id)
	if err != nil {
		t.Fatalf("Get after 72h: %v", err)
	}
	if it.State != "expired" {
		t.Fatalf("state after 72h = %q, want expired", it.State)
	}
	if n := fx.Count(t, `SELECT count(*) FROM effect_event WHERE intent_id = $1 AND status = 'blocked'`, intentIDStr); n != 1 {
		t.Fatalf("blocked effect events for expired intent = %d, want 1", n)
	}
	if n := wakeCount(); n != 1 {
		t.Fatalf("wakeup tasks after first Expire = %d, want 1", n)
	}

	// A second Expire run must not wake the agent again.
	fx.now = fx.now.Add(time.Hour)
	if _, err := fx.intents.Expire(ctx); err != nil {
		t.Fatalf("second Expire: %v", err)
	}
	if n := wakeCount(); n != 1 {
		t.Fatalf("wakeup tasks after second Expire = %d, want 1", n)
	}
	if len(fx.exec.calls) != 0 {
		t.Fatalf("expired intent executed %d calls, want 0", len(fx.exec.calls))
	}
}

func TestApproveRejectsMismatchedCallHash(t *testing.T) {
	fx := newIntentServiceFixture(t)
	ctx := context.Background()
	id, _ := fx.rehearseEmail(t, "Original body")
	if _, err := fx.Pool.Exec(ctx, `UPDATE effect_intent SET call_sha256 = 'wrong' WHERE id = $1 AND workspace_id = $2`, id, fx.ws); err != nil {
		t.Fatal(err)
	}
	it, err := fx.intents.Approve(ctx, fx.ws, fx.user, id, nil, "")
	if err != nil {
		t.Fatalf("Approve: %v", err)
	}
	if len(fx.exec.calls) != 0 || it.State != "failed" || it.DecisionNote != "call hash mismatch" {
		t.Fatalf("state = %q, note = %q, gateway calls = %d; want failed, note %q and 0 calls", it.State, it.DecisionNote, len(fx.exec.calls), "call hash mismatch")
	}
	if n := fx.Count(t, `SELECT count(*) FROM effect_event WHERE intent_id = $1 AND workspace_id = $2 AND status = 'failed'`, id, fx.ws); n != 1 {
		t.Fatalf("failed events = %d, want 1", n)
	}
	if n := fx.Count(t, `SELECT count(*) FROM agent_task_queue WHERE issue_id = $1 AND agent_id = $2 AND trigger_evidence_kind = 'effect_intent' AND trigger_evidence_ref_id = $3`, fx.issue, fx.agent, util.UUIDToString(id)); n != 1 {
		t.Fatalf("mismatch wakeups = %d; want 1", n)
	}
}

func TestApproveRejectsMismatchedCallHashEvenWithEdit(t *testing.T) {
	fx := newIntentServiceFixture(t)
	ctx := context.Background()
	id, call := fx.rehearseEmail(t, "Original body")
	if _, err := fx.Pool.Exec(ctx, `UPDATE effect_intent SET call_sha256 = 'wrong' WHERE id = $1 AND workspace_id = $2`, id, fx.ws); err != nil {
		t.Fatal(err)
	}
	call.Args["body"] = "Edited body"
	it, err := fx.intents.Approve(ctx, fx.ws, fx.user, id, &call, "")
	if err != nil || it.State != "failed" || it.DecisionNote != "call hash mismatch" || len(fx.exec.calls) != 0 {
		t.Fatalf("state = %q, note = %q, gateway calls = %d, err = %v; want failed and 0 calls", it.State, it.DecisionNote, len(fx.exec.calls), err)
	}
}

func TestApproveRecoversPreviouslyApprovedIntent(t *testing.T) {
	fx := newIntentServiceFixture(t)
	ctx := context.Background()
	id, _ := fx.rehearseEmail(t, "Original body")
	if _, _, _, err := fx.intents.claimForApproval(ctx, fx.ws, fx.user, id, nil, ""); err != nil {
		t.Fatalf("claim: %v", err)
	}
	if _, err := fx.Pool.Exec(ctx, `UPDATE effect_intent SET decided_at = $1 WHERE id = $2 AND workspace_id = $3`, fx.now.Add(-11*time.Minute), id, fx.ws); err != nil {
		t.Fatal(err)
	}
	if _, err := fx.intents.Approve(ctx, fx.ws, fx.user, id, nil, ""); !errors.Is(err, ErrIntentNotPending) {
		t.Fatalf("re-approve approved intent err = %v; want ErrIntentNotPending", err)
	}
	if len(fx.exec.calls) != 0 {
		t.Fatalf("gateway calls = %d; want 0", len(fx.exec.calls))
	}
	if _, err := fx.intents.Expire(ctx); err != nil {
		t.Fatalf("Expire: %v", err)
	}
	if _, err := fx.intents.Approve(ctx, fx.ws, fx.user, id, nil, ""); !errors.Is(err, ErrIntentNotPending) {
		t.Fatalf("re-approve failed intent err = %v; want ErrIntentNotPending", err)
	}
	if len(fx.exec.calls) != 0 {
		t.Fatalf("gateway calls after failed = %d; want 0", len(fx.exec.calls))
	}
}

func TestExpireFlagsStaleApprovedIntentForReview(t *testing.T) {
	fx := newIntentServiceFixture(t)
	ctx := context.Background()
	id, _ := fx.rehearseEmail(t, "Original body")
	if _, _, _, err := fx.intents.claimForApproval(ctx, fx.ws, fx.user, id, nil, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := fx.Pool.Exec(ctx, `UPDATE effect_intent SET decided_at = $1 WHERE id = $2 AND workspace_id = $3`, fx.now, id, fx.ws); err != nil {
		t.Fatal(err)
	}
	fx.now = fx.now.Add(9 * time.Minute)
	if _, err := fx.intents.Expire(ctx); err != nil {
		t.Fatal(err)
	}
	it, err := fx.intents.Get(ctx, fx.ws, id)
	if err != nil || it.State != "approved" {
		t.Fatalf("recent intent = %q, err = %v; want approved", it.State, err)
	}
	fx.now = fx.now.Add(2 * time.Minute)
	if _, err := fx.intents.Expire(ctx); err != nil {
		t.Fatal(err)
	}
	it, err = fx.intents.Get(ctx, fx.ws, id)
	if err != nil || it.State != "failed" || it.DecisionNote != intentInterruptedNote || len(fx.exec.calls) != 0 {
		t.Fatalf("stale intent = %q, note = %q, calls = %d, err = %v", it.State, it.DecisionNote, len(fx.exec.calls), err)
	}
	var comment string
	if err := fx.Pool.QueryRow(ctx,
		`SELECT content FROM comment WHERE issue_id = $1 AND author_type = 'system' ORDER BY created_at DESC LIMIT 1`,
		fx.issue).Scan(&comment); err != nil {
		t.Fatalf("read system comment: %v", err)
	}
	if !strings.Contains(comment, intentInterruptedNote) {
		t.Fatalf("system comment = %q, want %q", comment, intentInterruptedNote)
	}
	if _, err := fx.intents.Expire(ctx); err != nil {
		t.Fatal(err)
	}
	if n := fx.Count(t, `SELECT count(*) FROM agent_task_queue WHERE issue_id = $1 AND agent_id = $2 AND trigger_evidence_kind = 'effect_intent' AND trigger_evidence_ref_id = $3`, fx.issue, fx.agent, util.UUIDToString(id)); n != 1 {
		t.Fatalf("review wakeups = %d; want 1", n)
	}
}

func TestExpireKeepsApprovedDeclaredIntent(t *testing.T) {
	fx := newIntentServiceFixture(t)
	ctx := context.Background()
	id, err := fx.intents.Rehearse(ctx, pgtype.UUID{}, connectedapps.EffectRequest{
		WS: fx.ws, IssueID: util.MustParseUUID(fx.issue), Source: connectedapps.SourceDeclared,
		Target: "flow/example", Class: connectedapps.EffectWrite, Reversibility: connectedapps.ReversibilityCompensable,
	}, connectedapps.CanonicalCall{}, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fx.intents.Approve(ctx, fx.ws, fx.user, id, nil, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := fx.Pool.Exec(ctx, `UPDATE effect_intent SET decided_at = $1 WHERE id = $2 AND workspace_id = $3`, fx.now.Add(-11*time.Minute), id, fx.ws); err != nil {
		t.Fatal(err)
	}
	if _, err := fx.intents.Expire(ctx); err != nil {
		t.Fatal(err)
	}
	it, err := fx.intents.Get(ctx, fx.ws, id)
	if err != nil || it.State != "approved" {
		t.Fatalf("declared intent = %q, err = %v; want approved", it.State, err)
	}
}

type blockingIntentExecutor struct {
	started chan struct{}
	resume  chan struct{}
}

func (f *blockingIntentExecutor) ExecuteIntent(context.Context, pgtype.UUID, pgtype.UUID, string, connectedapps.CanonicalCall) (map[string]any, error) {
	close(f.started)
	<-f.resume
	return map[string]any{"ok": true}, nil
}

func TestLateApprovalOutcomeDoesNotOverwriteReview(t *testing.T) {
	fx := newIntentServiceFixture(t)
	ctx := context.Background()
	id, _ := fx.rehearseEmail(t, "Original body")
	executor := &blockingIntentExecutor{started: make(chan struct{}), resume: make(chan struct{})}
	fx.intents.Apps = executor
	type result struct {
		state string
		err   error
	}
	done := make(chan result, 1)
	go func() {
		it, err := fx.intents.Approve(ctx, fx.ws, fx.user, id, nil, "")
		done <- result{it.State, err}
	}()
	<-executor.started
	if _, err := fx.Pool.Exec(ctx, `UPDATE effect_intent SET decided_at = $1 WHERE id = $2 AND workspace_id = $3`, fx.now.Add(-11*time.Minute), id, fx.ws); err != nil {
		close(executor.resume)
		t.Fatal(err)
	}
	if _, err := fx.intents.Expire(ctx); err != nil {
		close(executor.resume)
		t.Fatal(err)
	}
	close(executor.resume)
	got := <-done
	if got.err != nil || got.state != "failed" {
		t.Fatalf("late outcome state = %q, err = %v; want failed", got.state, got.err)
	}
	if n := fx.Count(t, `SELECT count(*) FROM effect_event WHERE intent_id = $1 AND workspace_id = $2 AND status = 'awaiting'`, id, fx.ws); n != 1 {
		t.Fatalf("events awaiting reconciliation = %d; want 1", n)
	}
}

func TestIntentApprovalWakeContainsSanitizedResult(t *testing.T) {
	fx := newIntentServiceFixture(t)
	fx.exec.result = map[string]any{"message": "result-marker", "api_token": "secret-marker", "z_long": strings.Repeat("x", 10000)}
	id, _ := fx.rehearseEmail(t, "body")
	if _, err := fx.intents.Approve(context.Background(), fx.ws, fx.user, id, nil, ""); err != nil {
		t.Fatal(err)
	}
	var note string
	if err := fx.Pool.QueryRow(context.Background(), `SELECT t.handoff_note FROM agent_task_queue t JOIN issue i ON i.id=t.issue_id WHERE i.workspace_id=$1 AND t.trigger_evidence_kind='effect_intent' AND t.trigger_evidence_ref_id=$2`, fx.ws, id).Scan(&note); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(note, "result-marker") || strings.Contains(note, "secret-marker") || len([]rune(note)) > 4200 {
		t.Fatalf("unexpected wake note: %s", note)
	}
}

func TestIntentApprovalWakeWithoutResult(t *testing.T) {
	fx := newIntentServiceFixture(t)
	fx.exec.emptyResult = true
	id, _ := fx.rehearseEmail(t, "body")
	if _, err := fx.intents.Approve(context.Background(), fx.ws, fx.user, id, nil, ""); err != nil {
		t.Fatal(err)
	}
	var note string
	if err := fx.Pool.QueryRow(context.Background(), `SELECT t.handoff_note FROM agent_task_queue t JOIN issue i ON i.id=t.issue_id WHERE i.workspace_id=$1 AND t.trigger_evidence_kind='effect_intent' AND t.trigger_evidence_ref_id=$2`, fx.ws, id).Scan(&note); err != nil {
		t.Fatal(err)
	}
	if note != "approved and run" {
		t.Fatalf("wake note = %q", note)
	}
}

func TestIntentApprovalRedactsStoredProviderResult(t *testing.T) {
	fx := newIntentServiceFixture(t)
	fx.exec.result = map[string]any{"access_token": "abc", "items": []any{map[string]any{"name": "kept", "password": "hunter2"}}}
	id, _ := fx.rehearseEmail(t, "body")
	ctx := context.Background()
	if _, err := fx.intents.Approve(ctx, fx.ws, fx.user, id, nil, ""); err != nil {
		t.Fatal(err)
	}
	var raw []byte
	if err := fx.Pool.QueryRow(ctx, `SELECT result FROM effect_event WHERE workspace_id=$1 AND intent_id=$2`, fx.ws, id).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{"items": []any{map[string]any{"name": "kept"}}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("result = %s, want redacted structure", raw)
	}
}

func TestIntentApprovalOmitsUndoWithSensitiveProviderValue(t *testing.T) {
	fx := newIntentServiceFixture(t)
	fx.exec.result = map[string]any{"id": "password=hunter2"}
	ctx := context.Background()
	req := connectedapps.EffectRequest{
		WS: fx.ws, TaskID: util.MustParseUUID(fx.task), AgentID: util.MustParseUUID(fx.agent),
		MemberID: fx.user, IssueID: util.MustParseUUID(fx.issue), Source: connectedapps.SourceConnectedApp,
		Target: "gmail/GMAIL_CREATE_DRAFT", Class: connectedapps.EffectWrite,
		Reversibility: connectedapps.ReversibilityReversible, Summary: "Create draft", Prior: connectedapps.PolicyAllow,
	}
	ticket, err := fx.effects.Gate(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	id, err := fx.intents.Rehearse(ctx, ticket.EventID, req, connectedapps.CanonicalCall{Tool: "GMAIL_CREATE_DRAFT", AccountID: "acc-1", Args: map[string]any{}}, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fx.intents.Approve(ctx, fx.ws, fx.user, id, nil, ""); err != nil {
		t.Fatal(err)
	}
	var undo []byte
	if err := fx.Pool.QueryRow(ctx, `SELECT undo FROM effect_event WHERE workspace_id=$1 AND intent_id=$2`, fx.ws, id).Scan(&undo); err != nil {
		t.Fatal(err)
	}
	if len(undo) != 0 {
		t.Fatalf("sensitive undo stored: %s", undo)
	}
}
