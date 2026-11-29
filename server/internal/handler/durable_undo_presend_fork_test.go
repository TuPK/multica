package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestUndoNotSentCanBeRetried(t *testing.T) {
	f := effectsOnFixture(t)
	id := seedGmailDraftEffect(t, f, time.Now().Add(time.Hour), true)

	w := httptest.NewRecorder()
	f.h.UndoEffect(w, effectUndoRequest(t, id, testUserID))
	if w.Code != http.StatusInternalServerError || !strings.Contains(w.Body.String(), "not sent") {
		t.Fatalf("undo with missing tool = %d %s, want an unsent error", w.Code, w.Body.String())
	}
	if n := len(f.sdk.executions()); n != 0 {
		t.Fatalf("provider calls before retry = %d, want 0", n)
	}
	if n := dbfx.Count(t, `SELECT count(*) FROM effect_event WHERE workspace_id=$1 AND id=$2 AND status='executed'`, testWorkspaceID, id); n != 1 {
		t.Fatal("effect was not returned to executed")
	}

	withGmailDraftTools(t)
	w = httptest.NewRecorder()
	f.h.UndoEffect(w, effectUndoRequest(t, id, testUserID))
	if w.Code != http.StatusOK {
		t.Fatalf("retry = %d %s, want 200", w.Code, w.Body.String())
	}
	if n := len(f.sdk.executions()); n != 1 {
		t.Errorf("provider calls after retry = %d, want 1", n)
	}
	if n := dbfx.Count(t, `SELECT count(*) FROM effect_event WHERE workspace_id=$1 AND id=$2 AND status='undone'`, testWorkspaceID, id); n != 1 {
		t.Error("effect was not marked undone")
	}
}

func TestUndoUncertainResultCannotBeRetried(t *testing.T) {
	withGmailDraftTools(t)
	f := effectsOnFixture(t)
	id := seedGmailDraftEffect(t, f, time.Now().Add(time.Hour), true)
	f.sdk.executeErr = context.DeadlineExceeded

	w := httptest.NewRecorder()
	f.h.UndoEffect(w, effectUndoRequest(t, id, testUserID))
	if w.Code != http.StatusInternalServerError || !strings.Contains(w.Body.String(), "unknown") {
		t.Fatalf("undo = %d %s, want unknown result", w.Code, w.Body.String())
	}
	if n := dbfx.Count(t, `SELECT count(*) FROM effect_event WHERE workspace_id=$1 AND id=$2 AND status='undoing'`, testWorkspaceID, id); n != 1 {
		t.Fatal("effect did not remain undoing")
	}
	w = httptest.NewRecorder()
	f.h.UndoEffect(w, effectUndoRequest(t, id, testUserID))
	if w.Code != http.StatusConflict {
		t.Errorf("retry = %d %s, want 409", w.Code, w.Body.String())
	}
	if n := len(f.sdk.executions()); n != 1 {
		t.Errorf("provider calls = %d, want 1", n)
	}
}

func TestUndoNotSentReleasesClaimAfterRequestCancellation(t *testing.T) {
	f := effectsOnFixture(t)
	id := seedGmailDraftEffect(t, f, time.Now().Add(time.Hour), true)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	f.sdk.beforeGetTool = cancel

	w := httptest.NewRecorder()
	f.h.UndoEffect(w, effectUndoRequest(t, id, testUserID).WithContext(ctx))
	if n := dbfx.Count(t, `SELECT count(*) FROM effect_event WHERE workspace_id=$1 AND id=$2 AND status='executed'`, testWorkspaceID, id); n != 1 {
		t.Fatal("effect was not returned to executed after cancellation")
	}
	if n := len(f.sdk.executions()); n != 0 {
		t.Errorf("provider calls = %d, want 0", n)
	}
}
