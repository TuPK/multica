package service

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/multica-ai/multica/server/internal/connectedapps"
	"github.com/multica-ai/multica/server/internal/util"
)

type draftIntentExecutor struct{}

func (draftIntentExecutor) ExecuteIntent(context.Context, pgtype.UUID, pgtype.UUID, string, connectedapps.CanonicalCall) (map[string]any, error) {
	return map[string]any{"id": "draft-1"}, nil
}

func TestApprovedDraftUndoRecordsOriginalAccount(t *testing.T) {
	fx := newIntentServiceFixture(t)
	fx.intents.Apps = draftIntentExecutor{}
	ctx := context.Background()
	req := connectedapps.EffectRequest{
		WS: fx.ws, TaskID: util.MustParseUUID(fx.task), AgentID: util.MustParseUUID(fx.agent),
		MemberID: fx.user, IssueID: util.MustParseUUID(fx.issue), Source: connectedapps.SourceConnectedApp,
		Target: "gmail/GMAIL_CREATE_DRAFT", Class: connectedapps.EffectWrite,
		Reversibility: connectedapps.ReversibilityReversible, Summary: "draft", Prior: connectedapps.PolicyAllow,
	}
	ticket, err := fx.effects.Gate(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	call := connectedapps.CanonicalCall{Tool: "GMAIL_CREATE_DRAFT", AccountID: "original-account", Args: map[string]any{}}
	id, err := fx.intents.Rehearse(ctx, ticket.EventID, req, call, "draft")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = fx.intents.Approve(ctx, fx.ws, fx.user, id, nil, "approved"); err != nil {
		t.Fatal(err)
	}
	var raw []byte
	if err := fx.Pool.QueryRow(ctx, `SELECT undo FROM effect_event WHERE workspace_id=$1 AND id=$2`, fx.ws, ticket.EventID).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var undo connectedapps.UndoSpec
	if err := json.Unmarshal(raw, &undo); err != nil {
		t.Fatal(err)
	}
	if undo.AccountID != call.AccountID || undo.Args["draft_id"] != "draft-1" {
		t.Fatalf("undo = %+v", undo)
	}
}
