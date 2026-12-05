package handler

import (
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/TuPK/multica/server/internal/service"
	db "github.com/TuPK/multica/server/pkg/db/generated"
)

// ApproveIntentFromComment records, for an agent, a person's approval that the agent read in a
// comment on the action's issue (POST /api/intents/{id}/approve-from-comment, durable spec 5.3).
// The agent judges what the comment means. The platform checks what it can verify: the comment
// is a member's, is on this issue, was written after the action was declared, and that member may
// decide the action. The member is recorded as the approver, with the comment as the note.
func (h *Handler) ApproveIntentFromComment(w http.ResponseWriter, r *http.Request) {
	workspaceID := h.resolveWorkspaceID(r)
	wsUUID, ok := parseUUIDOrBadRequest(w, workspaceID, "workspace_id")
	if !ok {
		return
	}
	id, ok := parseUUIDOrBadRequest(w, chi.URLParam(r, "id"), "id")
	if !ok {
		return
	}
	task, ok := h.taskFromRequestHeader(r)
	if !ok || !task.IssueID.Valid {
		writeError(w, http.StatusForbidden, "only an agent working on the action's issue can record a comment approval")
		return
	}
	if service.IsShadowRunContext(task.Context) {
		writeError(w, http.StatusForbidden, "a shadow run may only read")
		return
	}
	var req struct {
		CommentID string `json:"comment_id"`
	}
	if !readCappedJSON(w, r, durableRequestBodyLimit, &req, "invalid request body") {
		return
	}
	commentID, ok := parseUUIDOrBadRequest(w, req.CommentID, "comment_id")
	if !ok {
		return
	}
	if h.durable.Intents == nil {
		writeError(w, http.StatusServiceUnavailable, "intents are not configured")
		return
	}
	it, err := h.Queries.GetEffectIntent(r.Context(), db.GetEffectIntentParams{ID: id, WorkspaceID: wsUUID})
	if err != nil {
		writeError(w, http.StatusNotFound, "intent not found")
		return
	}
	if !it.IssueID.Valid || it.IssueID != task.IssueID {
		writeError(w, http.StatusForbidden, "the action is not on the issue you are working on")
		return
	}
	comment, err := h.Queries.GetCommentInWorkspace(r.Context(), db.GetCommentInWorkspaceParams{ID: commentID, WorkspaceID: wsUUID})
	if err != nil || comment.DeletedAt.Valid || comment.IssueID != it.IssueID {
		writeError(w, http.StatusUnprocessableEntity, "the comment is not on this issue")
		return
	}
	if comment.AuthorType != "member" || comment.Type != "comment" {
		writeError(w, http.StatusUnprocessableEntity, "only a member's comment can approve an action")
		return
	}
	if !it.CreatedAt.Valid || !comment.CreatedAt.Valid || !comment.CreatedAt.Time.After(it.CreatedAt.Time) {
		writeError(w, http.StatusUnprocessableEntity, "the comment was written before the action was declared")
		return
	}
	member, err := h.Queries.GetMemberByUserAndWorkspace(r.Context(), db.GetMemberByUserAndWorkspaceParams{UserID: comment.AuthorID, WorkspaceID: wsUUID})
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, "the comment's author is not a member")
		return
	}
	if !h.memberMayDecide(r.Context(), member, it) {
		writeError(w, http.StatusForbidden, "the member who wrote the comment cannot decide this action")
		return
	}
	note := sanitizeNullBytes(strings.TrimSpace(comment.Content))
	decided, err := h.durable.Intents.ApproveAsPerson(r.Context(), wsUUID, member.UserID, id, nil, note)
	if err != nil {
		intentError(w, err)
		return
	}
	h.answerAttention(r.Context(), "effect_intent", id, attentionSecondsOf(r))
	writeJSON(w, http.StatusOK, intentResponseOf(decided))
}
