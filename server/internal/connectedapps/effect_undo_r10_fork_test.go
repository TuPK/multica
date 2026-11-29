package connectedapps

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5/pgtype"
)

type undoRecordingGate struct{ undo *UndoSpec }

func (*undoRecordingGate) Gate(context.Context, EffectRequest) (EffectRecord, error) {
	return EffectRecord{}, nil
}
func (g *undoRecordingGate) Finish(_ context.Context, _, _ pgtype.UUID, _ string, undo *UndoSpec) error {
	g.undo = undo
	return nil
}

func TestSettledUndoRetainsExecutingAccount(t *testing.T) {
	gate := &undoRecordingGate{}
	svc := &Service{effects: gate}
	svc.settleEffect(context.Background(), effectTicket{
		event: pgtype.UUID{Valid: true}, accountID: "original-account",
		undo: &UndoSpec{Tool: "delete", Args: map[string]any{"id": "result.id"}},
	}, "executed", map[string]any{"id": "draft-1"})
	if gate.undo == nil || gate.undo.AccountID != "original-account" || gate.undo.Args["id"] != "draft-1" {
		t.Fatalf("stored undo = %+v", gate.undo)
	}
}

func TestUndoWithoutOriginalAccountIsNotSent(t *testing.T) {
	_, err := (&Service{}).ExecuteUndo(context.Background(), pgtype.UUID{}, pgtype.UUID{}, "gmail/create", UndoSpec{Tool: "delete"})
	if !errors.Is(err, ErrIntentNotSent) {
		t.Fatalf("missing original account: %v", err)
	}
}
