package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"reflect"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/TuPK/multica/server/internal/connectedapps"
	"github.com/TuPK/multica/server/internal/featureflags"
	"github.com/TuPK/multica/server/internal/util"
	db "github.com/TuPK/multica/server/pkg/db/generated"
	"github.com/TuPK/multica/server/pkg/dbid"
	"github.com/TuPK/multica/server/pkg/featureflag"
	"github.com/TuPK/multica/server/pkg/redact"
)

// Errors the intent API answers with.
var (
	ErrIntentNotFound       = errors.New("intent not found")
	ErrIntentNotPending     = errors.New("intent is not pending")
	ErrIntentExpired        = errors.New("intent has expired")
	ErrIntentNoteRequired   = errors.New("a rejection needs a note for the agent")
	ErrIntentEditNotAllowed = errors.New("only the text of this action can be edited")
	ErrIntentEditTarget     = errors.New("an edit cannot change the tool or the account")
)

// intentTTL is how long a pending intent waits for a decision (durable spec 5.2).
const intentTTL = 72 * time.Hour

const intentApprovedStaleAfter = 10 * time.Minute

// orphanAwaitingAfter is how long an awaiting event with no intent may wait for its
// settle step. It is longer than any single call, so a live call is never closed.
const orphanAwaitingAfter = time.Hour

// intentSweepBatch bounds how many intents one sweep touches, so a backlog never holds
// a long transaction or floods the agent wake-ups in one run.
const intentSweepBatch = 100

const intentInterruptedNote = "interrupted before confirmation; the action may or may not have run; verify the account before retrying"
const intentHashMismatchNote = "call hash mismatch"
const intentProviderUnknownNote = "the action may or may not have run; verify the account before retrying"

// intentEditableArgs are the arguments a person may change before approving: the text
// of a message or a post (durable spec 5.3). Other arguments are the call itself.
var intentEditableArgs = map[string]bool{
	"body": true, "body_markdown": true, "html_body": true, "text": true, "content": true, "message": true,
}

// IntentExecutor runs an approved call as the member who made it (connected apps).
type IntentExecutor interface {
	ExecuteIntent(ctx context.Context, workspaceID, memberID pgtype.UUID, toolkit string, call connectedapps.CanonicalCall) (map[string]any, error)
}

// IntentService holds rehearsed actions until a person decides on them (durable spec
// 5.2 and 5.3). Approval binds to the call's hash, runs the call once, and wakes the
// agent with the result. Nothing is written while durable_effects is off.
type IntentService struct {
	Queries   *db.Queries
	TxStarter TxStarter
	Flags     *featureflag.Service
	Apps      IntentExecutor
	// Tasks wakes the agent after a decision. Nil leaves the agent to find the answer.
	Tasks *TaskService
	// Now is the clock. Nil means time.Now.
	Now func() time.Time
}

func (s *IntentService) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func (s *IntentService) enabled(ctx context.Context) bool {
	return featureflags.DurableEffectsEnabled(ctx, s.Flags)
}

// declaredApprovedBrief is the note an agent gets when a person approves its declared action. The
// approval is binding: the agent carries the action out, and does not argue it against a gate.
func declaredApprovedBrief(note string) string {
	return "approved: " + note + "\nThe person approved this action. Declare the same action again to get allow, then carry it out now. " +
		"Do not re-check the policy or a gate for it and do not argue the approval."
}

// declaredRejectedBrief is the note an agent gets when a person declines its declared action. The
// decline is final for that action: the agent does not declare it again and does not carry it out.
func declaredRejectedBrief(note string) string {
	return "rejected: " + note + "\nThe person declined this action. Do not carry it out and do not declare it again. " +
		"Wait for the person's next comment on the issue."
}

// ReuseOpenDeclaration answers a declaration of an action the agent already has open on this
// issue. A waiting action returns its intent, so the person is not asked to approve it twice. A
// declined action returns its declined intent, so the person's decline is not re-asked. An
// approved action is used up by the declaration that follows its approval: the intent is marked
// executed and returned, so a later declaration of the same action waits for a new decision.
// reused is false when no open intent matches, or when another declaration used the approval first.
func (s *IntentService) ReuseOpenDeclaration(ctx context.Context, in connectedapps.EffectRequest, call connectedapps.CanonicalCall) (it db.EffectIntent, reused bool, err error) {
	if !s.enabled(ctx) || !in.AgentID.Valid || !in.IssueID.Valid {
		return db.EffectIntent{}, false, nil
	}
	open, err := s.Queries.GetOpenDeclaredIntent(ctx, db.GetOpenDeclaredIntentParams{
		WorkspaceID: in.WS, AgentID: in.AgentID, IssueID: in.IssueID,
		Target: effectTruncate(in.Target, effectTargetMax), EffectClass: in.Class, CallSha256: CallSHA256(call),
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return db.EffectIntent{}, false, nil
	}
	if err != nil {
		return db.EffectIntent{}, false, fmt.Errorf("find open declaration: %w", err)
	}
	if open.State == "pending" || open.State == "rejected" {
		return open, true, nil
	}
	n, err := s.Queries.SetEffectIntentOutcome(ctx, db.SetEffectIntentOutcomeParams{State: "executed", ID: open.ID, WorkspaceID: in.WS})
	if err != nil {
		return db.EffectIntent{}, false, fmt.Errorf("use approved declaration: %w", err)
	}
	if n != 1 {
		return db.EffectIntent{}, false, nil
	}
	return open, true, nil
}

// Rehearse stores a call the policy holds as a pending intent with its preview, and
// links the awaiting effect event to it. It implements connectedapps.IntentGate.
func (s *IntentService) Rehearse(ctx context.Context, eventID pgtype.UUID, in connectedapps.EffectRequest, call connectedapps.CanonicalCall, rationale string) (pgtype.UUID, error) {
	if !s.enabled(ctx) {
		return pgtype.UUID{}, ErrEffectsOff
	}
	sum := CallSHA256(call)
	if sum == "" {
		return pgtype.UUID{}, errors.New("the call cannot be encoded for approval")
	}
	callJSON, err := json.Marshal(call)
	if err != nil {
		return pgtype.UUID{}, fmt.Errorf("encode call: %w", err)
	}
	preview, err := json.Marshal(intentPreview(in, call))
	if err != nil {
		return pgtype.UUID{}, fmt.Errorf("encode preview: %w", err)
	}
	now := s.now()
	batch := fmt.Sprintf("%s|%s|%s|%s", util.UUIDToString(in.AgentID), in.Target, in.Class, now.UTC().Format("2006-01-02"))
	row, err := s.Queries.InsertEffectIntent(ctx, db.InsertEffectIntentParams{
		WorkspaceID:   in.WS,
		TaskID:        in.TaskID,
		AgentID:       in.AgentID,
		IssueID:       in.IssueID,
		Source:        in.Source,
		Target:        effectTruncate(in.Target, effectTargetMax),
		EffectClass:   in.Class,
		Reversibility: in.Reversibility,
		Call:          callJSON,
		CallSha256:    sum,
		Preview:       preview,
		Rationale:     effectTruncate(rationale, 2000),
		ExpiresAt:     pgtype.Timestamptz{Time: now.Add(intentTTL), Valid: true},
		BatchKey:      batch,
	})
	if err != nil {
		return pgtype.UUID{}, fmt.Errorf("insert intent: %w", err)
	}
	if eventID.Valid {
		if err := s.Queries.LinkEffectEventToIntent(ctx, db.LinkEffectEventToIntentParams{
			IntentID: row.ID, ID: eventID, WorkspaceID: in.WS,
		}); err != nil {
			return pgtype.UUID{}, fmt.Errorf("link effect to intent: %w", err)
		}
	}
	publishDurable(intentEvent(in.WS, row.ID, "proposed"))
	if in.Source == connectedapps.SourceDeclared && s.autoApproveDeclared(ctx, in, row.ID) {
		return row.ID, nil
	}
	s.admitIntent(ctx, in, row.ID, call, rationale)
	return row.ID, nil
}

// autoApprovedNote is the decision note of an intent the project's auto-approval approved.
const autoApprovedNote = "approved automatically: the project has intent auto-approval on"

// autoApproveDeclared approves a declared action when its issue's project has auto-approval
// on, and reports whether it did. The approval is the decision a person makes on the intent,
// with no decider. The agent is not woken: the declare response hands the approved declaration
// back to it at once. A failed approval leaves the intent pending for a person.
func (s *IntentService) autoApproveDeclared(ctx context.Context, in connectedapps.EffectRequest, id pgtype.UUID) bool {
	if !in.IssueID.Valid {
		return false
	}
	issue, err := s.Queries.GetIssueInWorkspace(ctx, db.GetIssueInWorkspaceParams{ID: in.IssueID, WorkspaceID: in.WS})
	if err != nil || !issue.ProjectID.Valid {
		return false
	}
	project, err := s.Queries.GetProjectInWorkspace(ctx, db.GetProjectInWorkspaceParams{ID: issue.ProjectID, WorkspaceID: in.WS})
	if err != nil || !project.AutoApproveIntents {
		return false
	}
	claimed, _, _, err := s.claimForApproval(ctx, in.WS, pgtype.UUID{}, id, nil, autoApprovedNote)
	if err != nil || claimed.State != "approved" {
		if err != nil {
			slog.Warn("intent: auto-approve", "error", err, "intent_id", util.UUIDToString(id))
		}
		return false
	}
	publishDurable(intentEvent(in.WS, id, "approved"))
	return true
}

// Get returns one intent of the workspace.
func (s *IntentService) Get(ctx context.Context, ws, id pgtype.UUID) (db.EffectIntent, error) {
	row, err := s.Queries.GetEffectIntent(ctx, db.GetEffectIntentParams{ID: id, WorkspaceID: ws})
	if errors.Is(err, pgx.ErrNoRows) {
		return db.EffectIntent{}, ErrIntentNotFound
	}
	return row, err
}

// List returns the workspace's intents, newest first, optionally of one state.
func (s *IntentService) List(ctx context.Context, ws pgtype.UUID, state string, limit int32, hiddenProjectIDs []pgtype.UUID, allowUnresolved bool) ([]db.EffectIntent, error) {
	params := db.ListEffectIntentsParams{WorkspaceID: ws, RowLimit: limit, HiddenProjectIds: hiddenProjectIDs, AllowUnresolved: allowUnresolved}
	if state != "" {
		params.State = pgtype.Text{String: state, Valid: true}
	}
	return s.Queries.ListEffectIntents(ctx, params)
}

// Approve runs a pending intent once. edited, when given, replaces the call's text
// before it runs; the hash is taken again, and the new call is what runs. A second
// approval, or one after a rejection or expiry, returns ErrIntentNotPending and runs
// nothing.
func (s *IntentService) Approve(ctx context.Context, ws, actor, id pgtype.UUID, edited *connectedapps.CanonicalCall, note string) (db.EffectIntent, error) {
	it, err := s.approve(ctx, ws, actor, id, edited, note)
	if err == nil {
		publishDurable(intentEvent(ws, id, "approved"))
	}
	return it, err
}

func (s *IntentService) approve(ctx context.Context, ws, actor, id pgtype.UUID, edited *connectedapps.CanonicalCall, note string) (db.EffectIntent, error) {
	if !s.enabled(ctx) {
		return db.EffectIntent{}, ErrEffectsOff
	}
	it, call, wasEdited, err := s.claimForApproval(ctx, ws, actor, id, edited, note)
	if err != nil {
		return db.EffectIntent{}, err
	}
	if it.State == "failed" {
		s.wake(ctx, it, actor, it.DecisionNote)
		return s.Get(ctx, ws, id)
	}
	if it.Source == connectedapps.SourceDeclared || it.Source == connectedapps.SourcePluginAction {
		// A declared action, or a held Action API write, is not run by the platform. The decision
		// goes back to its caller: the agent, or the plugin, which sends the same request again.
		s.postIntentComment(ctx, it, "approved", wasEdited, "")
		s.wake(ctx, it, actor, declaredApprovedBrief(note))
		return s.Get(ctx, ws, id)
	}

	outcome := "executed"
	var resultNote string
	var outcomeUnknown bool
	var result map[string]any
	if s.Apps == nil {
		outcome, resultNote = "failed", "the platform cannot run approved calls"
	} else if r, err := s.Apps.ExecuteIntent(ctx, ws, s.memberOf(ctx, it), intentToolkit(it.Target), call); err != nil {
		outcome, resultNote = "failed", redact.FreeText(err.Error())
		if !errors.Is(err, connectedapps.ErrIntentAccountChanged) && !errors.Is(err, connectedapps.ErrIntentNotSent) {
			outcomeUnknown = true
			resultNote += "; " + intentProviderUnknownNote
		}
	} else {
		result = r
	}
	if result != nil {
		raw, err := json.Marshal(result)
		if err != nil {
			return db.EffectIntent{}, fmt.Errorf("encode result: %w", err)
		}
		decoder := json.NewDecoder(bytes.NewReader(raw))
		decoder.UseNumber()
		var decoded map[string]any
		if err := decoder.Decode(&decoded); err != nil {
			return db.EffectIntent{}, fmt.Errorf("decode result: %w", err)
		}
		result = stripIntentNUL(decoded).(map[string]any)
	}
	tx, err := s.TxStarter.Begin(ctx)
	if err != nil {
		return db.EffectIntent{}, err
	}
	defer tx.Rollback(ctx)
	q := s.Queries.WithTx(tx)
	n, err := q.SetEffectIntentOutcome(ctx, db.SetEffectIntentOutcomeParams{
		State: outcome, ID: id, WorkspaceID: ws,
	})
	if err != nil {
		return db.EffectIntent{}, err
	}
	if n == 0 {
		if err := tx.Rollback(ctx); err != nil {
			return db.EffectIntent{}, err
		}
		return s.Get(ctx, ws, id)
	}
	if outcomeUnknown {
		if _, err := tx.Exec(ctx, `UPDATE effect_intent SET decision_note = concat_ws('; ', nullif(decision_note, ''), $3::text)
			WHERE id = $1 AND workspace_id = $2`, id, ws, intentProviderUnknownNote); err != nil {
			return db.EffectIntent{}, err
		}
	}
	finish := db.FinishEffectEventForIntentParams{Status: outcome, IntentID: id, WorkspaceID: ws}
	if outcome == "executed" {
		// The undo is resolved from this call's result, as the gateway does for its own
		// calls, so a later revert can take the effect back (durable spec 4.4, 6.5).
		_, spec := connectedapps.ToolEffect(intentToolkit(it.Target), call.Tool, it.EffectClass)
		if undo := connectedapps.ResolveStoredUndo(spec, result); undo != nil {
			undo.AccountID = call.AccountID
			undoRaw, err := json.Marshal(undo)
			if err != nil {
				return db.EffectIntent{}, fmt.Errorf("encode undo: %w", err)
			}
			finish.Undo = undoRaw
			finish.UndoUntil = pgtype.Timestamptz{Time: s.now().Add(effectUndoWindow), Valid: true}
		}
		if result != nil {
			raw, err := json.Marshal(redact.Value(result))
			if err != nil {
				return db.EffectIntent{}, fmt.Errorf("encode result: %w", err)
			}
			finish.Result = raw
		}
	}
	if !outcomeUnknown {
		if _, err := q.FinishEffectEventForIntent(ctx, finish); err != nil {
			return db.EffectIntent{}, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return db.EffectIntent{}, err
	}
	if outcome == "executed" {
		s.postIntentComment(ctx, it, outcome, wasEdited, "")
	} else if outcomeUnknown {
		s.postIntentComment(ctx, it, outcome, wasEdited, intentProviderUnknownNote)
	}
	wakeNote := "approved and run"
	if outcome == "executed" && len(finish.Result) > 0 {
		wakeNote += "; result: " + effectTruncate(redact.String(string(finish.Result)), 4000)
	}
	if outcome == "failed" {
		wakeNote = "approved, but the call failed: " + resultNote
	}
	if note != "" {
		wakeNote += "; note: " + note
	}
	s.wake(ctx, it, actor, wakeNote)
	return s.Get(ctx, ws, id)
}

func stripIntentNUL(value any) any {
	switch v := value.(type) {
	case string:
		return strings.ReplaceAll(v, "\x00", "")
	case []any:
		for i := range v {
			v[i] = stripIntentNUL(v[i])
		}
	case map[string]any:
		clean := make(map[string]any, len(v))
		for key, item := range v {
			clean[strings.ReplaceAll(key, "\x00", "")] = stripIntentNUL(item)
		}
		return clean
	}
	return value
}

// postIntentComment leaves the system comment on the issue after an approved intent runs
// (durable spec 5.3). When the approver edited the call text, the comment says so.
func (s *IntentService) postIntentComment(ctx context.Context, it db.EffectIntent, outcome string, edited bool, extra string) {
	if !it.IssueID.Valid {
		return
	}
	content := fmt.Sprintf("Hành động %s đã được duyệt (%s).", it.Target, outcome)
	if edited {
		content = fmt.Sprintf("Hành động %s đã được duyệt (%s, đã sửa trước khi gửi).", it.Target, outcome)
	}
	if extra != "" {
		content += " " + extra
	}
	if _, err := s.Queries.CreateComment(ctx, db.CreateCommentParams{
		ID:          dbid.NewV7(),
		IssueID:     it.IssueID,
		WorkspaceID: it.WorkspaceID,
		AuthorType:  "system",
		AuthorID:    pgtype.UUID{Valid: true},
		Content:     content,
		Type:        "system",
		ParentID:    pgtype.UUID{},
	}); err != nil {
		slog.Warn("intent: post system comment", "error", err, "intent_id", util.UUIDToString(it.ID))
	}
}

// claimForApproval locks the intent, checks it is still pending and not expired,
// stores the approved call and its hash, and commits. Only one caller can claim an
// intent, so the call runs once.
func (s *IntentService) claimForApproval(ctx context.Context, ws, actor, id pgtype.UUID, edited *connectedapps.CanonicalCall, note string) (db.EffectIntent, connectedapps.CanonicalCall, bool, error) {
	tx, err := s.TxStarter.Begin(ctx)
	if err != nil {
		return db.EffectIntent{}, connectedapps.CanonicalCall{}, false, err
	}
	defer tx.Rollback(ctx)
	q := s.Queries.WithTx(tx)
	it, err := q.GetEffectIntentForUpdate(ctx, db.GetEffectIntentForUpdateParams{ID: id, WorkspaceID: ws})
	if errors.Is(err, pgx.ErrNoRows) {
		return db.EffectIntent{}, connectedapps.CanonicalCall{}, false, ErrIntentNotFound
	}
	if err != nil {
		return db.EffectIntent{}, connectedapps.CanonicalCall{}, false, err
	}
	if it.State != "pending" {
		return db.EffectIntent{}, connectedapps.CanonicalCall{}, false, ErrIntentNotPending
	}
	if !s.now().Before(it.ExpiresAt.Time) {
		return db.EffectIntent{}, connectedapps.CanonicalCall{}, false, ErrIntentExpired
	}
	var call connectedapps.CanonicalCall
	if err := json.Unmarshal(it.Call, &call); err != nil {
		return db.EffectIntent{}, connectedapps.CanonicalCall{}, false, fmt.Errorf("decode intent call: %w", err)
	}
	origSHA := it.CallSha256
	if CallSHA256(call) != origSHA {
		if err := failIntent(ctx, tx, &it, intentHashMismatchNote, true); err != nil {
			return db.EffectIntent{}, connectedapps.CanonicalCall{}, false, err
		}
		if err := tx.Commit(ctx); err != nil {
			return db.EffectIntent{}, connectedapps.CanonicalCall{}, false, err
		}
		return it, connectedapps.CanonicalCall{}, false, nil
	}
	wasEdited := false
	if edited != nil {
		if err := validateEdit(call, *edited); err != nil {
			return db.EffectIntent{}, connectedapps.CanonicalCall{}, false, err
		}
		call = *edited
		wasEdited = true
	}
	sum := CallSHA256(call)
	if sum == "" {
		return db.EffectIntent{}, connectedapps.CanonicalCall{}, false, errors.New("the call cannot be encoded for approval")
	}
	if wasEdited && sum == origSHA {
		wasEdited = false
	}
	callJSON, err := json.Marshal(call)
	if err != nil {
		return db.EffectIntent{}, connectedapps.CanonicalCall{}, false, fmt.Errorf("encode call: %w", err)
	}
	n, err := q.ApproveEffectIntent(ctx, db.ApproveEffectIntentParams{
		ID: id, WorkspaceID: ws, Call: callJSON, CallSha256: sum,
		DecidedBy: actor, DecisionNote: note,
	})
	if err != nil {
		return db.EffectIntent{}, connectedapps.CanonicalCall{}, false, err
	}
	if n == 0 {
		return db.EffectIntent{}, connectedapps.CanonicalCall{}, false, ErrIntentNotPending
	}
	if err := tx.Commit(ctx); err != nil {
		return db.EffectIntent{}, connectedapps.CanonicalCall{}, false, err
	}
	it.Call, it.CallSha256 = callJSON, sum
	return it, call, wasEdited, nil
}

// failIntent is called with the intent row locked. An unknown external outcome stays
// awaiting in the event log rather than claiming the action failed.
func failIntent(ctx context.Context, tx pgx.Tx, it *db.EffectIntent, note string, callNotRun bool) error {
	_, err := tx.Exec(ctx, `UPDATE effect_intent SET state = 'failed',
		decision_note = concat_ws('; ', nullif(decision_note, ''), $3::text)
		WHERE id = $1 AND workspace_id = $2`, it.ID, it.WorkspaceID, note)
	if err != nil {
		return err
	}
	if callNotRun {
		if _, err := db.New(tx).FinishEffectEventForIntent(ctx, db.FinishEffectEventForIntentParams{
			Status: "failed", IntentID: it.ID, WorkspaceID: it.WorkspaceID,
		}); err != nil {
			return err
		}
	}
	it.State = "failed"
	if it.DecisionNote != "" {
		it.DecisionNote += "; "
	}
	it.DecisionNote += note
	return nil
}

// validateEdit allows the text of a message to change and nothing else: the tool, the
// account and every other argument must stay as the agent asked for them.
func validateEdit(orig, edited connectedapps.CanonicalCall) error {
	if orig.Tool != edited.Tool || orig.AccountID != edited.AccountID {
		return ErrIntentEditTarget
	}
	for k, v := range edited.Args {
		if reflect.DeepEqual(orig.Args[k], v) {
			continue
		}
		if !intentEditableArgs[k] {
			return ErrIntentEditNotAllowed
		}
	}
	for k := range orig.Args {
		if _, ok := edited.Args[k]; !ok && !intentEditableArgs[k] {
			return ErrIntentEditNotAllowed
		}
	}
	return nil
}

// Reject closes a pending intent without running it. The note goes to the agent, and
// is required.
func (s *IntentService) Reject(ctx context.Context, ws, actor, id pgtype.UUID, note string) (db.EffectIntent, error) {
	if !s.enabled(ctx) {
		return db.EffectIntent{}, ErrEffectsOff
	}
	note = strings.TrimSpace(note)
	if note == "" {
		return db.EffectIntent{}, ErrIntentNoteRequired
	}
	tx, err := s.TxStarter.Begin(ctx)
	if err != nil {
		return db.EffectIntent{}, err
	}
	defer tx.Rollback(ctx)
	q := s.Queries.WithTx(tx)
	it, err := q.GetEffectIntentForUpdate(ctx, db.GetEffectIntentForUpdateParams{ID: id, WorkspaceID: ws})
	if errors.Is(err, pgx.ErrNoRows) {
		return db.EffectIntent{}, ErrIntentNotFound
	}
	if err != nil {
		return db.EffectIntent{}, err
	}
	if it.State != "pending" {
		return db.EffectIntent{}, ErrIntentNotPending
	}
	n, err := q.RejectEffectIntent(ctx, db.RejectEffectIntentParams{
		ID: id, WorkspaceID: ws, DecidedBy: actor, DecisionNote: note,
	})
	if err != nil {
		return db.EffectIntent{}, err
	}
	if n == 0 {
		return db.EffectIntent{}, ErrIntentNotPending
	}
	if _, err := q.CancelEffectEventForIntent(ctx, db.CancelEffectEventForIntentParams{IntentID: id, WorkspaceID: ws}); err != nil {
		return db.EffectIntent{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return db.EffectIntent{}, err
	}
	publishDurable(intentEvent(ws, id, "rejected"))
	s.wake(ctx, it, actor, declaredRejectedBrief(note))
	return s.Get(ctx, ws, id)
}

// Expire moves every pending intent past its expiry to expired and wakes its agent
// once. It returns how many it expired. The job runs it on a schedule.
func (s *IntentService) Expire(ctx context.Context) (int, error) {
	if !s.enabled(ctx) {
		return 0, nil
	}
	if err := s.reviewStaleApprovals(ctx); err != nil {
		return 0, err
	}
	if _, err := s.Queries.CloseOrphanAwaitingEffects(ctx, pgtype.Timestamptz{Time: s.now().Add(-orphanAwaitingAfter), Valid: true}); err != nil {
		return 0, err
	}
	total := 0
	for {
		rows, err := s.expireBatch(ctx)
		if err != nil {
			return total, err
		}
		for _, it := range rows {
			publishDurable(intentEvent(it.WorkspaceID, it.ID, "expired"))
			s.wake(ctx, it, pgtype.UUID{}, "expired without a decision after 72 hours; the action was not run")
		}
		total += len(rows)
		if len(rows) < intentSweepBatch {
			return total, nil
		}
	}
}

// expireBatch moves one batch of overdue intents to expired and cancels their awaiting
// events in the same transaction, so an expired intent never leaves its event awaiting.
func (s *IntentService) expireBatch(ctx context.Context) ([]db.EffectIntent, error) {
	tx, err := s.TxStarter.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	q := s.Queries.WithTx(tx)
	rows, err := q.ExpirePendingEffectIntents(ctx, db.ExpirePendingEffectIntentsParams{
		Now: pgtype.Timestamptz{Time: s.now(), Valid: true}, RowLimit: intentSweepBatch,
	})
	if err != nil {
		return nil, err
	}
	for _, it := range rows {
		if _, err := q.CancelEffectEventForIntent(ctx, db.CancelEffectEventForIntentParams{
			IntentID: it.ID, WorkspaceID: it.WorkspaceID,
		}); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return rows, nil
}

func (s *IntentService) reviewStaleApprovals(ctx context.Context) error {
	tx, err := s.TxStarter.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `SELECT id, workspace_id FROM effect_intent
		WHERE state = 'approved' AND source <> 'declared' AND decided_at <= $1
		ORDER BY decided_at, id
		LIMIT $2
		FOR UPDATE SKIP LOCKED`, s.now().Add(-intentApprovedStaleAfter), intentSweepBatch)
	if err != nil {
		return err
	}
	var ids []db.GetEffectIntentForUpdateParams
	for rows.Next() {
		var id db.GetEffectIntentForUpdateParams
		if err := rows.Scan(&id.ID, &id.WorkspaceID); err != nil {
			rows.Close()
			return err
		}
		ids = append(ids, id)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	q := s.Queries.WithTx(tx)
	intents := make([]db.EffectIntent, 0, len(ids))
	for _, id := range ids {
		it, err := q.GetEffectIntentForUpdate(ctx, id)
		if err != nil {
			return err
		}
		if err := failIntent(ctx, tx, &it, intentInterruptedNote, false); err != nil {
			return err
		}
		intents = append(intents, it)
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	for _, it := range intents {
		publishDurable(intentEvent(it.WorkspaceID, it.ID, "failed"))
		s.postIntentComment(ctx, it, "failed", false, intentInterruptedNote)
		s.wake(ctx, it, it.DecidedBy, intentInterruptedNote)
	}
	return nil
}

// memberOf is the member an intent's call runs for: the member of its awaiting event.
func (s *IntentService) memberOf(ctx context.Context, it db.EffectIntent) pgtype.UUID {
	ev, err := s.Queries.GetEffectEventByIntent(ctx, db.GetEffectEventByIntentParams{IntentID: it.ID, WorkspaceID: it.WorkspaceID})
	if err != nil {
		return pgtype.UUID{}
	}
	return ev.MemberID
}

// wake resumes the agent of an intent with the decision (durable spec 5.3). An
// intent with no issue has no run to resume, and the decision waits in the intent.
func (s *IntentService) wake(ctx context.Context, it db.EffectIntent, actor pgtype.UUID, note string) {
	if s.Tasks == nil || !it.IssueID.Valid || !it.AgentID.Valid {
		return
	}
	if !actor.Valid {
		actor = s.memberOf(ctx, it)
	}
	if err := s.Tasks.EnqueueIntentDecisionRun(ctx, it.IssueID, it.AgentID, actor, it.ID, note); err != nil {
		slog.Warn("intent: wake agent", "error", err, "intent_id", util.UUIDToString(it.ID))
	}
}

// intentPreview is the preview a person reads. A declared action has no call the
// platform can show, so its preview names what the agent declared.
func intentPreview(in connectedapps.EffectRequest, call connectedapps.CanonicalCall) Preview {
	if in.Source == connectedapps.SourceDeclared || in.Source == connectedapps.SourcePluginAction {
		return Preview{
			Kind:  "declared",
			Title: effectTruncate(in.Summary, 200),
			Fields: []PreviewField{
				{Label: "Target", After: in.Target},
				{Label: "Class", After: in.Class},
			},
		}
	}
	return BuildPreview(intentToolkit(in.Target), call.Tool, call.Args)
}

// intentToolkit is the toolkit part of a "toolkit/tool" target.
func intentToolkit(target string) string {
	toolkit, _, _ := strings.Cut(target, "/")
	return toolkit
}

// ApproveAsPerson approves an intent as the person's own decision. It resolves the predictions
// made for the intent, so the Secretary's accuracy counts the decision (durable spec 6.2).
func (s *IntentService) ApproveAsPerson(ctx context.Context, ws, actor, id pgtype.UUID, edited *connectedapps.CanonicalCall, note string) (db.EffectIntent, error) {
	var out db.EffectIntent
	err := s.delegation().Settle(ctx, ws, nil, "effect_intent", id, actor, "approve", AskInput{}, func() error {
		var err error
		out, err = s.Approve(ctx, ws, actor, id, edited, note)
		return err
	})
	return out, err
}

// RejectAsPerson rejects an intent as the person's own decision and resolves its predictions.
func (s *IntentService) RejectAsPerson(ctx context.Context, ws, actor, id pgtype.UUID, note string) (db.EffectIntent, error) {
	var out db.EffectIntent
	err := s.delegation().Settle(ctx, ws, nil, "effect_intent", id, actor, "reject", AskInput{}, func() error {
		var err error
		out, err = s.Reject(ctx, ws, actor, id, note)
		return err
	})
	return out, err
}
