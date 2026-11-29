package handler

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/multica-ai/multica/server/internal/knowledge"
	"github.com/multica-ai/multica/server/internal/service"
	"github.com/multica-ai/multica/server/internal/testutil"
	db "github.com/multica-ai/multica/server/pkg/db/generated"
)

func TestUndoRejectsChangedOrMissingAccount(t *testing.T) {
	withGmailDraftTools(t)
	f := effectsOnFixture(t)
	for _, account := range []string{"original-account", ""} {
		id := dbfx.Insert(t, "effect_event", testutil.Cols{
			"workspace_id": testWorkspaceID, "task_id": f.taskID, "agent_id": f.agentID, "member_id": testUserID,
			"source": "connected_app", "target": "gmail/GMAIL_CREATE_DRAFT", "effect_class": "write",
			"reversibility": "reversible", "decision": "allow", "status": "executed", "summary": "draft",
			"undo":       testutil.Raw(quoteSQLJSON(encodeEffectBody(t, map[string]any{"tool": "GMAIL_DELETE_DRAFT", "account_id": account, "args": map[string]any{"draft_id": "d-1"}}))),
			"undo_until": time.Now().Add(time.Hour),
		})
		w := httptest.NewRecorder()
		f.h.UndoEffect(w, effectUndoRequest(t, id, testUserID))
		if w.Code == http.StatusOK || !strings.Contains(w.Body.String(), "account") {
			t.Fatalf("account %q: %d %s", account, w.Code, w.Body.String())
		}
		if len(f.sdk.executions()) != 0 {
			t.Fatal("provider called for wrong or missing account")
		}
		if dbfx.Count(t, `SELECT count(*) FROM effect_event WHERE workspace_id=$1 AND id=$2 AND status='executed'`, testWorkspaceID, id) != 1 {
			t.Fatal("unsent undo was not released")
		}
	}
}

type failKnowledgeDeleteDB struct{ db.DBTX }

func (d failKnowledgeDeleteDB) Exec(ctx context.Context, sql string, args ...interface{}) (pgconn.CommandTag, error) {
	if strings.Contains(sql, "name: DeleteKnowledgeLink") {
		return pgconn.CommandTag{}, errors.New("injected delete failure")
	}
	return d.DBTX.Exec(ctx, sql, args...)
}

func TestKnowledgeUndoKeepsClaimAfterRecordDeleteFails(t *testing.T) {
	fx := newKnowledgeFixture(t)
	var draft service.KnowledgeDocumentView
	testutil.Call(t, testHandler.CreateKnowledgeDocument, fx.asAgent(docRequest(map[string]any{"kb": "market", "title": "undo draft", "content": "text"}))).Want(http.StatusCreated).JSON(&draft)
	f := effectsOnFixture(t)
	copyKnowledge := *testHandler.Knowledge
	copyKnowledge.Queries = db.New(failKnowledgeDeleteDB{testPool})
	f.h.Knowledge = &copyKnowledge
	id := dbfx.Insert(t, "effect_event", testutil.Cols{
		"workspace_id": testWorkspaceID, "task_id": f.taskID, "agent_id": f.agentID, "member_id": testUserID,
		"source": "declared", "target": "knowledge/draft", "effect_class": "write_internal", "reversibility": "reversible", "decision": "allow", "status": "executed", "summary": "draft",
		"undo": testutil.Raw(quoteSQLJSON(encodeEffectBody(t, map[string]any{"kind": "knowledge_draft", "target_id": draft.ID}))), "undo_until": time.Now().Add(time.Hour),
	})
	before := fx.fake.Calls(knowledge.OpDelete)
	w := httptest.NewRecorder()
	f.h.UndoEffect(w, effectUndoRequest(t, id, testUserID))
	if w.Code != http.StatusInternalServerError || !strings.Contains(w.Body.String(), "unknown") {
		t.Fatalf("undo: %d %s", w.Code, w.Body.String())
	}
	if fx.fake.Calls(knowledge.OpDelete) != before+1 {
		t.Fatal("WeKnora delete was not called")
	}
	if dbfx.Count(t, `SELECT count(*) FROM effect_event WHERE workspace_id=$1 AND id=$2 AND status='undoing'`, testWorkspaceID, id) != 1 {
		t.Fatal("effect did not remain undoing")
	}
}
