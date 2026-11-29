package handler

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/multica-ai/multica/server/internal/featureflags"
	"github.com/multica-ai/multica/server/internal/testutil"
)

// Durable request limits and machine-actor refusals (spec 14.3 and 14.4): a list answers 400
// past its page size of 100, a durable write answers 413 past its 16 KiB body cap and 400 for a
// malformed body, and a person-only route refuses cloud PATs and task tokens with 403.

// oversizedDurableBody is a JSON object just past the 16 KiB cap of a durable write.
func oversizedDurableBody() []byte {
	return []byte(`{"pad":"` + strings.Repeat("a", (16<<10)+1024) + `"}`)
}

// rawBodyRequest sends raw exactly as given. A non-empty agentID makes it a task token's request.
func rawBodyRequest(method, path, userID, workspaceID string, raw []byte, agentID string) *http.Request {
	req := httptest.NewRequest(method, path, bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-User-ID", userID)
	req.Header.Set("X-Workspace-ID", workspaceID)
	if agentID != "" {
		req.Header.Set("X-Actor-Source", "task_token")
		req.Header.Set("X-Agent-ID", agentID)
	}
	return req
}

// TestSeatDossierListLimitIsCappedAt100 refuses a page past 100 and a malformed limit.
func TestSeatDossierListLimitIsCappedAt100(t *testing.T) {
	withDurableFlag(t, testHandler, featureflags.DurableSeats, true)
	e := newDigestEnv(t)
	path := "/api/agents/" + e.AgentID + "/dossier"

	for _, raw := range []string{"0", "101", "abc"} {
		w := httptest.NewRecorder()
		req := seatRequest("GET", path+"?limit="+raw, e.WorkspaceID, nil, "")
		req = withURLParam(req, "id", e.AgentID)
		testHandler.ListSeatDossier(w, req)
		if w.Code != http.StatusBadRequest {
			t.Fatalf("limit=%s: status %d, want 400: %s", raw, w.Code, w.Body.String())
		}
	}

	w := httptest.NewRecorder()
	req := seatRequest("GET", path+"?limit=100", e.WorkspaceID, nil, "")
	req = withURLParam(req, "id", e.AgentID)
	testHandler.ListSeatDossier(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("limit=100: status %d, want 200: %s", w.Code, w.Body.String())
	}
}

// TestTrackRecordListReturnsAtMost100 inserts 101 rows for one agent and expects the page to stop
// at 100. The workspace is the test's own, so every row counted is the fixture's.
func TestTrackRecordListReturnsAtMost100(t *testing.T) {
	withFeatureFlag(t, testHandler, featureflags.DurableOutcomes, true)
	e := newDigestEnv(t)
	for i := 0; i < 101; i++ {
		wc := fmt.Sprintf("wc-%03d", i)
		// track_record has no id column, so the fixture writes it as a join-style row.
		dbfx.InsertNoID(t, "track_record", testutil.Cols{
			"workspace_id": e.WorkspaceID, "agent_id": e.AgentID, "work_class": wc,
			"window_days": 30, "model": "", "verification_mode": "full",
		}, "workspace_id = $1 AND agent_id = $2 AND work_class = $3", e.WorkspaceID, e.AgentID, wc)
	}

	w := httptest.NewRecorder()
	req := seatRequest("GET", "/api/track-records?agent_id="+e.AgentID, e.WorkspaceID, nil, "")
	testHandler.ListTrackRecords(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("list track records: status %d: %s", w.Code, w.Body.String())
	}
	var out TrackRecordList
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatalf("list track records: malformed response: %v", err)
	}
	if len(out.TrackRecords) != 100 {
		t.Fatalf("track records returned = %d, want the page cap of 100", len(out.TrackRecords))
	}
}

// TestSeatDossierWritesRefuseMalformedAndOversizedBodies: an entry write or a retire past 16 KiB
// answers 413, and a body that is not JSON answers 400.
func TestSeatDossierWritesRefuseMalformedAndOversizedBodies(t *testing.T) {
	withDurableFlag(t, testHandler, featureflags.DurableSeats, true)
	e := newDigestEnv(t)
	entryID := uuid.NewString()
	add := "/api/agents/" + e.AgentID + "/dossier"
	retire := add + "/" + entryID + "/retire"

	t.Run("add malformed", func(t *testing.T) {
		w := httptest.NewRecorder()
		req := testutil.WithURLParams(rawBodyRequest("POST", add, testUserID, e.WorkspaceID, []byte(`{"entries":`), ""), "id", e.AgentID)
		testHandler.AddSeatDossierEntries(w, req)
		if w.Code != http.StatusBadRequest {
			t.Fatalf("status %d, want 400: %s", w.Code, w.Body.String())
		}
	})
	t.Run("add oversized", func(t *testing.T) {
		w := httptest.NewRecorder()
		req := testutil.WithURLParams(rawBodyRequest("POST", add, testUserID, e.WorkspaceID, oversizedDurableBody(), ""), "id", e.AgentID)
		testHandler.AddSeatDossierEntries(w, req)
		if w.Code != http.StatusRequestEntityTooLarge {
			t.Fatalf("status %d, want 413: %s", w.Code, w.Body.String())
		}
	})
	t.Run("retire malformed", func(t *testing.T) {
		w := httptest.NewRecorder()
		req := testutil.WithURLParams(rawBodyRequest("POST", retire, testUserID, e.WorkspaceID, []byte(`{"reason":`), ""), "id", e.AgentID, "entryId", entryID)
		testHandler.RetireSeatDossierEntry(w, req)
		if w.Code != http.StatusBadRequest {
			t.Fatalf("status %d, want 400: %s", w.Code, w.Body.String())
		}
	})
	t.Run("retire oversized", func(t *testing.T) {
		w := httptest.NewRecorder()
		req := testutil.WithURLParams(rawBodyRequest("POST", retire, testUserID, e.WorkspaceID, oversizedDurableBody(), ""), "id", e.AgentID, "entryId", entryID)
		testHandler.RetireSeatDossierEntry(w, req)
		if w.Code != http.StatusRequestEntityTooLarge {
			t.Fatalf("status %d, want 413: %s", w.Code, w.Body.String())
		}
	})
}

// TestSeatShadowAndNecessityStartRefuseMalformedAndOversizedBodies covers the two seat starts that
// now read their body under the 16 KiB cap.
func TestSeatShadowAndNecessityStartRefuseMalformedAndOversizedBodies(t *testing.T) {
	withDurableFlag(t, testHandler, featureflags.DurableSeats, true)
	e := newDigestEnv(t)

	cases := []struct {
		name    string
		path    string
		handler http.HandlerFunc
	}{
		{"shadow start", "/api/agents/" + e.AgentID + "/shadow", testHandler.StartShadowRun},
		{"necessity start", "/api/agents/" + e.AgentID + "/necessity", testHandler.StartNecessityTest},
	}
	for _, tc := range cases {
		t.Run(tc.name+" malformed", func(t *testing.T) {
			w := httptest.NewRecorder()
			req := withURLParam(rawBodyRequest("POST", tc.path, testUserID, e.WorkspaceID, []byte(`{"candidate_runtime_id":`), ""), "id", e.AgentID)
			tc.handler(w, req)
			if w.Code != http.StatusBadRequest {
				t.Fatalf("status %d, want 400: %s", w.Code, w.Body.String())
			}
		})
		t.Run(tc.name+" oversized", func(t *testing.T) {
			w := httptest.NewRecorder()
			req := withURLParam(rawBodyRequest("POST", tc.path, testUserID, e.WorkspaceID, oversizedDurableBody(), ""), "id", e.AgentID)
			tc.handler(w, req)
			if w.Code != http.StatusRequestEntityTooLarge {
				t.Fatalf("status %d, want 413: %s", w.Code, w.Body.String())
			}
		})
	}
}

// TestCreateSeatOfferRefusesMalformedAndOversizedBodies: the offer write answers 413 past 16 KiB
// (it used to answer 400) and 400 for a body that is not JSON.
func TestCreateSeatOfferRefusesMalformedAndOversizedBodies(t *testing.T) {
	f := newSeatOfferHandlerFixture(t, true)
	path := "/api/hub/seat-offers"

	t.Run("malformed", func(t *testing.T) {
		w := httptest.NewRecorder()
		testHandler.CreateSeatOffer(w, rawBodyRequest("POST", path, f.fx.Owner, f.fx.ID, []byte(`{"name":`), ""))
		if w.Code != http.StatusBadRequest {
			t.Fatalf("status %d, want 400: %s", w.Code, w.Body.String())
		}
	})
	t.Run("oversized", func(t *testing.T) {
		w := httptest.NewRecorder()
		testHandler.CreateSeatOffer(w, rawBodyRequest("POST", path, f.fx.Owner, f.fx.ID, oversizedDurableBody(), ""))
		if w.Code != http.StatusRequestEntityTooLarge {
			t.Fatalf("status %d, want 413: %s", w.Code, w.Body.String())
		}
	})
}

// TestHumanOnlyDurableRoutesRefuseMachineActors calls each person-only handler through the
// RequireHumanActor gate the router puts in front of it (router_fork.go). A cloud PAT and a task
// token both get 403; the handler is never reached.
func TestHumanOnlyDurableRoutesRefuseMachineActors(t *testing.T) {
	e := newDigestEnv(t)
	offer := uuid.NewString()
	routes := []struct {
		name    string
		method  string
		path    string
		params  []string
		handler http.HandlerFunc
	}{
		{"start shadow run", http.MethodPost, "/api/agents/" + e.AgentID + "/shadow", []string{"id", e.AgentID}, testHandler.StartShadowRun},
		{"start necessity test", http.MethodPost, "/api/agents/" + e.AgentID + "/necessity", []string{"id", e.AgentID}, testHandler.StartNecessityTest},
		{"create seat offer", http.MethodPost, "/api/hub/seat-offers", nil, testHandler.CreateSeatOffer},
		{"close seat offer", http.MethodPost, "/api/hub/seat-offers/" + offer + "/close", []string{"id", offer}, testHandler.CloseSeatOffer},
		{"hire seat offer", http.MethodPost, "/api/hub/seat-offers/" + offer + "/hire", []string{"id", offer}, testHandler.HireSeatOffer},
		{"issue attestation", http.MethodPost, "/api/attestations/issue", nil, testHandler.IssueAttestation},
		{"pin track record", http.MethodPut, "/api/track-records/pin", nil, testHandler.PinTrackRecord},
	}
	for _, source := range []string{"cloud_pat", "task_token"} {
		for _, rt := range routes {
			t.Run(source+"/"+rt.name, func(t *testing.T) {
				req := newRequestAs(testUserID, rt.method, rt.path, map[string]any{})
				req.Header.Set("X-Workspace-ID", e.WorkspaceID)
				req.Header.Set("X-Actor-Source", source)
				if source == "task_token" {
					req.Header.Set("X-Agent-ID", e.AgentID)
				}
				if rt.params != nil {
					req = testutil.WithURLParams(req, rt.params...)
				}
				w := httptest.NewRecorder()
				RequireHumanActor(rt.handler).ServeHTTP(w, req)
				if w.Code != http.StatusForbidden {
					t.Fatalf("%s: status %d, want 403: %s", rt.name, w.Code, w.Body.String())
				}
			})
		}
	}
}

// TestShadowAutoPromoteRefusedForPlainMember: a plain member may start a shadow run, but not with
// auto-promotion on; that is for an owner or an admin (spec 9.6).
func TestShadowAutoPromoteRefusedForPlainMember(t *testing.T) {
	withDurableFlag(t, testHandler, featureflags.DurableSeats, true)
	e := newDigestEnv(t)
	member := dbfx.User(t, "Shadow member "+uuid.NewString(), "shadow-member-"+uuid.NewString()+"@example.com")
	dbfx.Member(t, e.WorkspaceID, member, "member")

	body := map[string]any{
		"candidate_runtime_id": uuid.NewString(), "candidate_model": "gpt-candidate",
		"sample_rate": 1, "target_pairs": 20, "confirm_cost": true, "auto_promote": true,
	}
	w := httptest.NewRecorder()
	req := newRequestAs(member, "POST", "/api/agents/"+e.AgentID+"/shadow", body)
	req.Header.Set("X-Workspace-ID", e.WorkspaceID)
	req = withURLParam(req, "id", e.AgentID)
	testHandler.StartShadowRun(w, req)
	if w.Code != http.StatusForbidden {
		t.Fatalf("plain member auto-promote: status %d, want 403: %s", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), "auto_promote_owner_only") {
		t.Fatalf("plain member auto-promote: body %s does not carry auto_promote_owner_only", w.Body.String())
	}
}

// TestTrackRecordPinRefusedForPlainMember: pinning a verification mode is for an owner or an admin.
func TestTrackRecordPinRefusedForPlainMember(t *testing.T) {
	withFeatureFlag(t, testHandler, featureflags.DurableOutcomes, true)
	e := newDigestEnv(t)
	member := dbfx.User(t, "Pin member "+uuid.NewString(), "pin-member-"+uuid.NewString()+"@example.com")
	dbfx.Member(t, e.WorkspaceID, member, "member")

	body := map[string]any{"agent_id": e.AgentID, "work_class": "general", "mode": "spot"}
	w := httptest.NewRecorder()
	req := newRequestAs(member, http.MethodPut, "/api/track-records/pin", body)
	req.Header.Set("X-Workspace-ID", e.WorkspaceID)
	testHandler.PinTrackRecord(w, req)
	if w.Code != http.StatusForbidden {
		t.Fatalf("plain member pin: status %d, want 403: %s", w.Code, w.Body.String())
	}
}
