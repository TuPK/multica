package handler

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/multica-ai/multica/server/internal/testutil"
)

// Durable effect and intent limits (durable spec 14.4): a listing answers 400 past its page size
// of 100, a write answers 413 past its 16 KiB body cap (an intent's approval past 32 KiB, for its
// preview), and 400 for a body that is not JSON. A refused body changes nothing.

// paddedBody is a JSON object with n bytes of padding in an unknown field.
func paddedBody(n int) []byte {
	return []byte(`{"pad":"` + strings.Repeat("a", n) + `"}`)
}

// TestEffectListLimitIsCappedAt100 refuses a page past 100 and a malformed limit, and reads a page
// of exactly 100 when 101 effects exist.
func TestEffectListLimitIsCappedAt100(t *testing.T) {
	f := effectsOnFixture(t)
	for _, raw := range []string{"0", "101", "abc"} {
		w := httptest.NewRecorder()
		f.h.ListEffects(w, effectAPIRequest(t, http.MethodGet, "/api/effects?limit="+raw, testUserID, "", nil))
		if w.Code != http.StatusBadRequest {
			t.Fatalf("limit=%s: status %d, want 400: %s", raw, w.Code, w.Body.String())
		}
	}

	for i := 0; i < 101; i++ {
		dbfx.Insert(t, "effect_event", testutil.Cols{
			"workspace_id": testWorkspaceID, "task_id": f.taskID, "source": "declared",
			"target": fmt.Sprintf("limit-%03d", i), "effect_class": "write", "reversibility": "reversible",
			"decision": "rehearse", "status": "awaiting", "summary": "page cap",
		})
	}
	w := httptest.NewRecorder()
	f.h.ListEffects(w, effectAPIRequest(t, http.MethodGet, "/api/effects?limit=100", testUserID, "", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("limit=100: status %d, want 200: %s", w.Code, w.Body.String())
	}
	var out struct {
		Effects []EffectResponse `json:"effects"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatalf("limit=100: malformed response: %v", err)
	}
	if len(out.Effects) != 100 {
		t.Fatalf("effects returned = %d, want the page cap of 100", len(out.Effects))
	}
}

// TestIntentListLimitIsCappedAt100 refuses a page past 100 and a malformed limit, and reads a page
// of exactly 100 when 101 intents exist.
func TestIntentListLimitIsCappedAt100(t *testing.T) {
	f, _ := intentFixture(t)
	for _, raw := range []string{"0", "101", "abc"} {
		w := httptest.NewRecorder()
		f.h.ListIntents(w, effectAPIRequest(t, http.MethodGet, "/api/intents?limit="+raw, testUserID, "", nil))
		if w.Code != http.StatusBadRequest {
			t.Fatalf("limit=%s: status %d, want 400: %s", raw, w.Code, w.Body.String())
		}
	}

	for i := 0; i < 101; i++ {
		dbfx.Insert(t, "effect_intent", testutil.Cols{
			"workspace_id": testWorkspaceID, "task_id": f.taskID, "source": "declared",
			"target": fmt.Sprintf("intent-%03d", i), "effect_class": "write", "reversibility": "reversible",
			"call": testutil.Raw(`'{}'::jsonb`), "call_sha256": "hash", "preview": testutil.Raw(`'{}'::jsonb`),
			"expires_at": time.Now().Add(time.Hour),
		})
	}
	w := httptest.NewRecorder()
	f.h.ListIntents(w, effectAPIRequest(t, http.MethodGet, "/api/intents?limit=100", testUserID, "", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("limit=100: status %d, want 200: %s", w.Code, w.Body.String())
	}
	var out struct {
		Intents []IntentResponse `json:"intents"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatalf("limit=100: malformed response: %v", err)
	}
	if len(out.Intents) != 100 {
		t.Fatalf("intents returned = %d, want the page cap of 100", len(out.Intents))
	}
}

// TestEffectWritesRefuseMalformedAndOversizedBodies covers the declare and the policy write, which
// read their body under the 16 KiB cap.
func TestEffectWritesRefuseMalformedAndOversizedBodies(t *testing.T) {
	f := effectsOnFixture(t)
	cases := []struct {
		name    string
		method  string
		path    string
		handler http.HandlerFunc
	}{
		{"declare", http.MethodPost, "/api/effects/declare", f.h.DeclareEffect},
		{"save policy", http.MethodPut, "/api/effects/policy", f.h.SaveEffectPolicy},
	}
	for _, tc := range cases {
		t.Run(tc.name+" malformed", func(t *testing.T) {
			w := httptest.NewRecorder()
			tc.handler(w, rawBodyRequest(tc.method, tc.path, testUserID, testWorkspaceID, []byte(`{"class":`), ""))
			if w.Code != http.StatusBadRequest {
				t.Fatalf("status %d, want 400: %s", w.Code, w.Body.String())
			}
		})
		t.Run(tc.name+" oversized", func(t *testing.T) {
			w := httptest.NewRecorder()
			tc.handler(w, rawBodyRequest(tc.method, tc.path, testUserID, testWorkspaceID, oversizedDurableBody(), ""))
			if w.Code != http.StatusRequestEntityTooLarge {
				t.Fatalf("status %d, want 413: %s", w.Code, w.Body.String())
			}
		})
	}
}

// TestIntentDecisionsRefuseMalformedAndOversizedBodies: an approval reads its body under the 32 KiB
// preview cap and a rejection under 16 KiB. A refused body runs nothing and leaves the intent pending.
func TestIntentDecisionsRefuseMalformedAndOversizedBodies(t *testing.T) {
	f, _ := intentFixture(t)
	id := rehearsedSend(t, f, "Refuse my body.")
	cases := []struct {
		name    string
		action  string
		raw     []byte
		status  int
		handler http.HandlerFunc
	}{
		{"approve malformed", "approve", []byte(`{"note":`), http.StatusBadRequest, f.h.ApproveIntent},
		{"approve oversized", "approve", paddedBody(33 << 10), http.StatusRequestEntityTooLarge, f.h.ApproveIntent},
		{"reject malformed", "reject", []byte(`{"note":`), http.StatusBadRequest, f.h.RejectIntent},
		{"reject oversized", "reject", oversizedDurableBody(), http.StatusRequestEntityTooLarge, f.h.RejectIntent},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := rawBodyRequest(http.MethodPost, "/api/intents/"+id+"/"+tc.action, testUserID, testWorkspaceID, tc.raw, "")
			w := httptest.NewRecorder()
			tc.handler(w, testutil.WithURLParams(req, "id", id))
			if w.Code != tc.status {
				t.Fatalf("status %d, want %d: %s", w.Code, tc.status, w.Body.String())
			}
			if state, _ := intentRow(t, id); state != "pending" {
				t.Fatalf("intent state %q after a refused body, want pending", state)
			}
			if n := len(f.sdk.executions()); n != 0 {
				t.Fatalf("provider calls after a refused body = %d, want 0", n)
			}
		})
	}
}

// TestApproveAcceptsPreviewUpTo32KiB: a body of 20 KiB is past the 16 KiB write cap but inside the
// intent preview cap, so the approval goes through and the call runs once.
func TestApproveAcceptsPreviewUpTo32KiB(t *testing.T) {
	f, _ := intentFixture(t)
	id := rehearsedSend(t, f, "Large preview.")
	req := rawBodyRequest(http.MethodPost, "/api/intents/"+id+"/approve", testUserID, testWorkspaceID, paddedBody(20<<10), "")
	w := httptest.NewRecorder()
	f.h.ApproveIntent(w, testutil.WithURLParams(req, "id", id))
	if w.Code != http.StatusOK {
		t.Fatalf("approve with a 20 KiB body: status %d, want 200: %s", w.Code, w.Body.String())
	}
	if n := len(f.sdk.executions()); n != 1 {
		t.Fatalf("provider calls = %d, want 1", n)
	}
}

// TestBatchApproveRefusesMalformedAndOversizedBodies: the batch reads its body under the 16 KiB cap.
func TestBatchApproveRefusesMalformedAndOversizedBodies(t *testing.T) {
	f, _ := intentFixture(t)

	t.Run("malformed", func(t *testing.T) {
		w := httptest.NewRecorder()
		f.h.ApproveIntentBatch(w, intentRequest(t, "/api/intents/approve-batch", testUserID, `{"ids":`))
		if w.Code != http.StatusBadRequest {
			t.Fatalf("status %d, want 400: %s", w.Code, w.Body.String())
		}
	})
	t.Run("oversized", func(t *testing.T) {
		w := httptest.NewRecorder()
		f.h.ApproveIntentBatch(w, rawBodyRequest(http.MethodPost, "/api/intents/approve-batch", testUserID, testWorkspaceID, oversizedDurableBody(), ""))
		if w.Code != http.StatusRequestEntityTooLarge {
			t.Fatalf("status %d, want 413: %s", w.Code, w.Body.String())
		}
	})
}
