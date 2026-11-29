package connectedapps

import "testing"

// TestResolveStoredUndoKeepsOnlyUndoThatSurvivesRedaction covers the rule the gateway and the
// intent path share: a stored undo must name the object the forward call returned, and a
// redacted value cannot name it safely, so such an undo is not stored at all.
func TestResolveStoredUndoKeepsOnlyUndoThatSurvivesRedaction(t *testing.T) {
	spec := &UndoSpec{Tool: "GMAIL_DELETE_DRAFT", Args: map[string]any{"draft_id": "result.id"}}

	kept := ResolveStoredUndo(spec, map[string]any{"id": "d-1", "token": "t-secret"})
	if kept == nil || kept.Args["draft_id"] != "d-1" {
		t.Fatalf("undo that uses only the id was dropped: %+v", kept)
	}

	if got := ResolveStoredUndo(spec, map[string]any{"id": "sk-abcdefghijklmnopqrstuvwxyz0123"}); got != nil {
		t.Fatalf("undo naming a redacted value was stored: %+v", got)
	}

	if got := ResolveStoredUndo(nil, map[string]any{"id": "d-1"}); got != nil {
		t.Fatalf("nil spec produced an undo: %+v", got)
	}
}
