package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/TuPK/multica/server/internal/service"
)

func TestUpdateSquadTemplateKey(t *testing.T) {
	if testHandler == nil || testPool == nil {
		t.Skip("database not available")
	}
	f := newSquadHandoffFixture(t, service.SquadHandoffModeLeader)
	put := func(body map[string]any) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		testHandler.UpdateSquad(w, squadScopeReq("", http.MethodPut, "/api/squads/"+f.squadID, body, map[string]string{"id": f.squadID}))
		return w
	}
	templateKeyOf := func(w *httptest.ResponseRecorder) *string {
		t.Helper()
		var resp SquadResponse
		if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &resp) != nil {
			t.Fatalf("update: %d %s", w.Code, w.Body.String())
		}
		return resp.TemplateKey
	}

	if w := put(map[string]any{"template_key": "Bad Key!"}); w.Code != http.StatusBadRequest {
		t.Fatalf("malformed key: got %d", w.Code)
	}
	if key := templateKeyOf(put(map[string]any{"template_key": "sdlc_greenfield"})); key == nil || *key != "sdlc_greenfield" {
		t.Fatalf("set key: got %v", key)
	}
	// A write that leaves the key out keeps it.
	if key := templateKeyOf(put(map[string]any{"description": "kept"})); key == nil || *key != "sdlc_greenfield" {
		t.Fatalf("partial update changed the key: got %v", key)
	}
	// An empty key clears it.
	if key := templateKeyOf(put(map[string]any{"template_key": ""})); key != nil {
		t.Fatalf("clear key: got %q", *key)
	}
}
