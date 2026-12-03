package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/TuPK/multica/server/internal/issuestatus"
	"github.com/TuPK/multica/server/internal/service"
)

// jobReplyActions changes a job for a person who answered a notice from a chat
// app (phase 3 spec 5.4). It calls UpdateIssue and CreateComment, the handlers
// the web app uses, as that member, so the permission checks, the status rules and
// the events are not copied. The workspace middleware is not in this path, so the
// viewer and workspace-state refusals it would apply are applied here.
type jobReplyActions struct{ h *Handler }

var _ service.JobIssueActions = jobReplyActions{}

// NewJobReplyActions returns the issue actions the job reply service runs through.
func NewJobReplyActions(h *Handler) service.JobIssueActions { return jobReplyActions{h: h} }

func (a jobReplyActions) CloseIssue(ctx context.Context, workspaceID, userID, issueID pgtype.UUID) (service.JobActionResult, error) {
	return a.call(ctx, workspaceID, userID, issueID, http.MethodPut, map[string]any{"status": issuestatus.Done},
		a.h.UpdateIssue, http.StatusOK)
}

func (a jobReplyActions) AddRevisionComment(ctx context.Context, workspaceID, userID, issueID pgtype.UUID, note string) (service.JobActionResult, error) {
	return a.call(ctx, workspaceID, userID, issueID, http.MethodPost, CreateCommentRequest{Content: note},
		a.h.CreateComment, http.StatusOK, http.StatusCreated)
}

// call runs one handler as the member. A 2xx answer in okStatuses is applied, any
// other 4xx is a refusal, and a 5xx or an unreadable request is an error.
func (a jobReplyActions) call(ctx context.Context, workspaceID, userID, issueID pgtype.UUID, method string, body any,
	handle http.HandlerFunc, okStatuses ...int) (service.JobActionResult, error) {
	raw, err := json.Marshal(body)
	if err != nil {
		return service.JobActionRefused, err
	}
	ws, issue := uuidToString(workspaceID), uuidToString(issueID)
	req := httptest.NewRequest(method, "/api/issues/"+issue, bytes.NewReader(raw)).WithContext(ctx)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-User-ID", uuidToString(userID))
	req.Header.Set("X-Workspace-ID", ws)
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("id", issue)
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))

	rec := httptest.NewRecorder()
	member, ok := a.h.requireWorkspaceMember(rec, req, ws, "workspace not found")
	if !ok || refuseViewer(rec, member) || !a.h.admitByWorkspaceState(rec, req, member) {
		return refusedOrFailed(rec)
	}
	handle(rec, req)
	for _, s := range okStatuses {
		if rec.Code == s {
			return service.JobActionApplied, nil
		}
	}
	return refusedOrFailed(rec)
}

func refusedOrFailed(rec *httptest.ResponseRecorder) (service.JobActionResult, error) {
	if rec.Code >= 500 {
		return service.JobActionRefused, fmt.Errorf("issue path answered %d", rec.Code)
	}
	return service.JobActionRefused, nil
}
