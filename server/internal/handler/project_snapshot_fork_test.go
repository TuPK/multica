package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/TuPK/multica/server/internal/testutil"
	db "github.com/TuPK/multica/server/pkg/db/generated"
	"github.com/TuPK/multica/server/pkg/protocol"
)

func TestValidateLocalDirectoryRefAcceptsSnapshot(t *testing.T) {
	out, err := validateLocalDirectoryRef(json.RawMessage(`{"local_path":"/work/shop","daemon_id":"d","execution_mode":"snapshot"}`))
	if err != nil || !strings.Contains(string(out), `"execution_mode":"snapshot"`) {
		t.Fatalf("snapshot = %s, %v", out, err)
	}
	if _, err := validateLocalDirectoryRef(json.RawMessage(`{"local_path":"/work/shop","daemon_id":"d","execution_mode":"snapshot","auto_merge":true}`)); err == nil {
		t.Fatal("a snapshot delivers no branch, so auto_merge has nothing to merge")
	}
}

// snapshotRig is a schema 2 flow whose project has one local directory on a machine.
type snapshotRig struct {
	*graphRig
	runtimeID, daemonID, projectID, resourceID string
}

func newSnapshotRig(t *testing.T, access string) snapshotRig {
	t.Helper()
	rig := newGraphRig(t, "trade", graphRigOpts{Mutate: func(doc map[string]any) {
		if access == "" {
			return
		}
		policy, _ := doc["policy"].(map[string]any)
		if policy == nil {
			policy = map[string]any{}
		}
		policy["workspace_access"] = access
		doc["policy"] = policy
	}})
	r := snapshotRig{graphRig: rig, daemonID: "snapshot-daemon-" + workflowTestSuffix()}
	r.runtimeID = dbfx.Insert(t, "agent_runtime", testutil.Cols{
		"workspace_id": testWorkspaceID, "daemon_id": r.daemonID, "name": "snapshot runtime", "runtime_mode": "local",
		"provider": "handler_test_runtime", "status": "online", "device_info": "snapshot fixture", "metadata": testutil.Raw("'{}'::jsonb"),
		"last_seen_at": testutil.Raw("now()"), "visibility": "private", "owner_id": testUserID,
	})
	r.projectID = dbfx.Insert(t, "project", testutil.Cols{"workspace_id": testWorkspaceID, "title": "Snapshot project " + workflowTestSuffix()})
	r.resourceID = dbfx.Insert(t, "project_resource", testutil.Cols{
		"project_id": r.projectID, "workspace_id": testWorkspaceID, "resource_type": "local_directory", "position": 0,
		"resource_ref": `{"local_path":"/work/shop","daemon_id":"` + r.daemonID + `","execution_mode":"worktree","auto_merge":true}`,
	})
	return r
}

// claim queues a run of the issue on the machine and claims it as a daemon with caps.
func (r snapshotRig) claim(t *testing.T, issueID string, leader bool, caps ...string) (*httptest.ResponseRecorder, string) {
	t.Helper()
	agentID := dbfx.Insert(t, "agent", testutil.Cols{
		"workspace_id": testWorkspaceID, "name": "Snapshot agent " + workflowTestSuffix(), "description": "", "runtime_mode": "local",
		"runtime_config": testutil.Raw("'{}'::jsonb"), "runtime_id": r.runtimeID, "visibility": "private", "max_concurrent_tasks": 1, "owner_id": testUserID,
	})
	dbfx.Exec(t, `UPDATE issue SET project_id = $2 WHERE id = $1`, issueID, r.projectID)
	taskID := dbfx.Insert(t, "agent_task_queue", testutil.Cols{
		"agent_id": agentID, "runtime_id": r.runtimeID, "issue_id": issueID, "status": "queued", "priority": 0, "is_leader_task": leader,
	})
	w := httptest.NewRecorder()
	req := newDaemonTokenRequest("POST", "/api/daemon/runtimes/"+r.runtimeID+"/claim", nil, testWorkspaceID, r.daemonID)
	req.Header.Set("X-Client-Capabilities", strings.Join(caps, ","))
	testHandler.ClaimTaskByRuntime(w, withURLParam(req, "runtimeId", r.runtimeID))
	return w, taskID
}

func claimedDirectory(t *testing.T, w *httptest.ResponseRecorder) (localDirectoryRef, string) {
	t.Helper()
	var resp struct {
		Task *AgentTaskResponse `json:"task"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil || resp.Task == nil || len(resp.Task.ProjectResources) != 1 {
		t.Fatalf("claim = %d %s (%v)", w.Code, w.Body.String(), err)
	}
	var ref localDirectoryRef
	if err := json.Unmarshal(resp.Task.ProjectResources[0].ResourceRef, &ref); err != nil {
		t.Fatal(err)
	}
	return ref, resp.Task.SnapshotKey
}

const bothLocalModes = protocol.DaemonCapabilityLocalWorktreeV1 + "," + protocol.DaemonCapabilityLocalSnapshotV1

// flowTaskOf opens a task of the request, by hand: only its links matter here.
func (r snapshotRig) flowTaskOf(t *testing.T, request db.Issue) string {
	t.Helper()
	for _, step := range asMaps(r.doc["steps"]) {
		for _, task := range asMaps(step["tasks"]) {
			return dbfx.Issue(t, "Flow task "+workflowTestSuffix(), testutil.Cols{
				"status": "in_progress", "parent_issue_id": uuidToString(request.ID),
				"flow_step": step["key"], "flow_task": task["key"], "flow_round": 1,
			})
		}
	}
	t.Fatal("the fixture has no task")
	return ""
}

func TestClaimOfAFlowTaskAndOfTheRequestShareASnapshot(t *testing.T) {
	r := newSnapshotRig(t, "snapshot")
	request := r.newRequest()
	requestID := uuidToString(request.ID)

	for name, claim := range map[string]struct {
		issue  string
		leader bool
	}{"task": {r.flowTaskOf(t, request), false}, "request by the lead": {requestID, true}} {
		w, _ := r.claim(t, claim.issue, claim.leader, bothLocalModes)
		ref, key := claimedDirectory(t, w)
		if ref.ExecutionMode != localDirectoryModeSnapshot || ref.AutoMerge || ref.LocalPath != "/work/shop" {
			t.Errorf("%s: directory = %+v, want a snapshot of the same path without auto_merge", name, ref)
		}
		if key != requestID {
			t.Errorf("%s: snapshot_key = %q, want the request %q", name, key, requestID)
		}
	}
	var stored string
	dbfx.QueryRow(t, `SELECT resource_ref->>'execution_mode' FROM project_resource WHERE id = $1`, r.resourceID).Scan(&stored)
	if stored != "worktree" {
		t.Errorf("the claim changed the stored mode to %q", stored)
	}
}

func TestClaimOfAnotherSquadKeepsTheProjectMode(t *testing.T) {
	r := newSnapshotRig(t, "")
	w, _ := r.claim(t, uuidToString(r.newRequest().ID), false, bothLocalModes)
	if ref, _ := claimedDirectory(t, w); ref.ExecutionMode != localDirectoryModeWorktree || !ref.AutoMerge {
		t.Errorf("flow without workspace_access: directory = %+v, want the stored worktree mode", ref)
	}
	plain := dbfx.Issue(t, "Plain issue "+workflowTestSuffix(), testutil.Cols{"status": "in_progress"})
	w, _ = r.claim(t, plain, false, bothLocalModes)
	ref, key := claimedDirectory(t, w)
	if ref.ExecutionMode != localDirectoryModeWorktree || key != plain {
		t.Errorf("plain issue: directory = %+v, key %q", ref, key)
	}
}

func TestSnapshotClaimOnAnOldDaemonIsCancelledWithAReason(t *testing.T) {
	r := newSnapshotRig(t, "snapshot")
	w, taskID := r.claim(t, uuidToString(r.newRequest().ID), false, protocol.DaemonCapabilityLocalWorktreeV1)
	if w.Code != http.StatusUnprocessableEntity {
		t.Fatalf("claim = %d %s, want 422", w.Code, w.Body.String())
	}
	var status, reason string
	dbfx.QueryRow(t, `SELECT status, COALESCE(error, '') FROM agent_task_queue WHERE id = $1`, taskID).Scan(&status, &reason)
	if status != "cancelled" || !strings.Contains(reason, "/work/shop") || !strings.Contains(reason, "Update the Delegora app") {
		t.Fatalf("task is %s with %q, want cancelled and a reason that names the folder and the update", status, reason)
	}
}

func TestSnapshotModeKeepsNonDirectoryResources(t *testing.T) {
	in := []ProjectResourceData{{ResourceType: "github_repo", ResourceRef: json.RawMessage(`{"url":"https://example.com/a"}`)}}
	out, key, err := testHandler.applySnapshotMode(context.Background(), db.Issue{}, in)
	if err != nil || key != "" || len(out) != 1 {
		t.Fatalf("out = %v, key %q, err %v", out, key, err)
	}
}

func TestSavingSnapshotNeedsACapableDaemon(t *testing.T) {
	project := createTestProjectForResources(t, "Snapshot save gate "+workflowTestSuffix())
	save := func(caps string) *testutil.Response {
		daemonID := "snapshot-save-" + workflowTestSuffix()
		dbfx.Insert(t, "agent_runtime", testutil.Cols{
			"workspace_id": testWorkspaceID, "daemon_id": daemonID, "name": "snapshot save runtime", "runtime_mode": "local",
			"provider": "claude", "status": "online", "device_info": testutil.Raw("'{}'::jsonb"),
			"metadata": testutil.Raw(`'{"capabilities":["` + caps + `"]}'::jsonb`), "last_seen_at": testutil.Raw("now()"),
		})
		return testutil.Call(t, testHandler.CreateProjectResource, withURLParam(newRequest("POST", "/api/projects/"+project.ID+"/resources", map[string]any{
			"resource_type": "local_directory",
			"resource_ref":  map[string]any{"local_path": "/work/shop", "daemon_id": daemonID, "execution_mode": "snapshot"},
		}), "id", project.ID))
	}
	if body := save(protocol.DaemonCapabilityLocalWorktreeV1).Want(http.StatusUnprocessableEntity).Map(); body["code"] != "daemon_version_unsupported" {
		t.Fatalf("code = %v", body["code"])
	}
	save(protocol.DaemonCapabilityLocalSnapshotV1).Want(http.StatusCreated)
}
