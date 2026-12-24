package handler

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/TuPK/multica/server/internal/issueworkflow"
	db "github.com/TuPK/multica/server/pkg/db/generated"
	"github.com/TuPK/multica/server/pkg/protocol"
)

// localDirectoryModeSnapshot gives every run of one request the same read-only copy of the
// directory. No run waits for another one, and none can change the directory.
const localDirectoryModeSnapshot = "snapshot"

// applySnapshotMode decides which directories of a claim are read as a snapshot. A request
// whose flow declares workspace_access "snapshot", and every task of that flow, read all
// local directories that way, whatever mode the project stores; only the returned copy
// changes. key names the snapshot that the runs of one request share.
//
// An error is a failed read. The caller must not start the run then: without this answer it
// could work in the user's directory.
func (h *Handler) applySnapshotMode(ctx context.Context, issue db.Issue, resources []ProjectResourceData) (out []ProjectResourceData, key string, err error) {
	if !slices.ContainsFunc(resources, func(r ProjectResourceData) bool { return r.ResourceType == "local_directory" }) {
		return resources, "", nil
	}
	request := issue
	if issue.FlowTask.Valid && issue.ParentIssueID.Valid {
		parent, err := h.Queries.GetIssueInWorkspace(ctx, db.GetIssueInWorkspaceParams{ID: issue.ParentIssueID, WorkspaceID: issue.WorkspaceID})
		switch {
		case err == nil:
			request = parent
		case !errors.Is(err, pgx.ErrNoRows):
			return nil, "", fmt.Errorf("load the request of a flow task: %w", err)
		}
	}
	run, err := h.loadFlowRun(ctx, h.Queries, request)
	if errors.Is(err, errFlowNotManaged) {
		return resources, uuidToString(issue.ID), nil
	}
	if err != nil {
		return nil, "", fmt.Errorf("load the flow of a claim: %w", err)
	}
	key = uuidToString(request.ID)
	if run.def.Graph.Doc.Policy.WorkspaceAccess != issueworkflow.WorkspaceAccessSnapshot {
		return resources, key, nil
	}
	out = slices.Clone(resources)
	for i := range out {
		if out[i].ResourceType != "local_directory" {
			continue
		}
		var ref localDirectoryRef
		if err := json.Unmarshal(out[i].ResourceRef, &ref); err != nil {
			continue // the daemon refuses it with a better message
		}
		ref.ExecutionMode, ref.AutoMerge = localDirectoryModeSnapshot, false
		if out[i].ResourceRef, err = json.Marshal(ref); err != nil {
			return nil, "", err
		}
	}
	return out, key, nil
}

// snapshotClaimBlockReason is worktreeClaimBlockReason for the snapshot mode: a daemon that
// does not know the mode would run in the user's directory.
func snapshotClaimBlockReason(resources []ProjectResourceData, runtime db.AgentRuntime, has bool) string {
	if has || !runtime.DaemonID.Valid || runtime.DaemonID.String == "" {
		return ""
	}
	for _, res := range resources {
		var ref localDirectoryRef
		if res.ResourceType != "local_directory" || json.Unmarshal(res.ResourceRef, &ref) != nil {
			continue
		}
		if ref.ExecutionMode == localDirectoryModeSnapshot && ref.DaemonID == runtime.DaemonID.String {
			return fmt.Sprintf(
				"This machine's Delegora runtime does not support read-only (snapshot) mode, which this work needs for %q. "+
					"Update the Delegora app on that machine to the latest version, then re-run this task. "+
					"Refusing to run rather than giving the agent the directory itself.",
				ref.LocalPath)
		}
	}
	return ""
}

// requireSnapshotCapableDaemon is requireWorktreeCapableDaemon for the snapshot mode.
func requireSnapshotCapableDaemon(w http.ResponseWriter, r *http.Request, q *db.Queries, workspaceID pgtype.UUID, ref localDirectoryRef) bool {
	runtimes, err := q.ListAgentRuntimes(r.Context(), workspaceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to check runtime capabilities")
		return false
	}
	var newest *db.AgentRuntime // the machine's current program; see daemonAdvertisesWorktree
	for i := range runtimes {
		if rt := &runtimes[i]; rt.DaemonID.Valid && rt.DaemonID.String == ref.DaemonID && (newest == nil || runtimeSeenAfter(rt, newest)) {
			newest = rt
		}
	}
	if newest != nil && runtimeHasCapability(newest.Metadata, protocol.DaemonCapabilityLocalSnapshotV1) {
		return true
	}
	writeJSON(w, http.StatusUnprocessableEntity, map[string]any{
		"error": fmt.Sprintf(
			"local_directory: %q is set to read-only (snapshot) mode, but the Delegora runtime on that machine does not support it. Update the Delegora app on that machine to the latest version, or choose another mode.",
			ref.LocalPath),
		"code":            "daemon_version_unsupported",
		"current_version": latestDaemonCLIVersion(runtimes, ref.DaemonID),
		"daemon_id":       ref.DaemonID,
	})
	return false
}
