package handler

import (
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/TuPK/multica/server/internal/service"
	"github.com/TuPK/multica/server/internal/util"
	db "github.com/TuPK/multica/server/pkg/db/generated"
)

// bugFixLessonFieldRunes caps each answer of a bug-fix lesson.
const bugFixLessonFieldRunes = 2000

// BugFixLessonRequest is the root cause and the advice a developer records for a fixed bug.
type BugFixLessonRequest struct {
	IssueID         string `json:"issue_id"`
	RootCause       string `json:"root_cause"`
	WhatToDoInstead string `json:"what_to_do_instead"`
}

// BugFixLessonResponse confirms the lesson is in the lessons base.
type BugFixLessonResponse struct {
	IssueID  string `json:"issue_id"`
	Recorded bool   `json:"recorded"`
}

// RecordBugFixLesson writes what an agent learned from fixing a bug, so later work of the same kind
// reads it from the lessons base. Only an agent records it, and the issue must be in the workspace.
func (h *Handler) RecordBugFixLesson(w http.ResponseWriter, r *http.Request) {
	workspaceID := h.resolveWorkspaceID(r)
	userID, ok := requireUserID(w, r)
	if !ok {
		return
	}
	actorType, actorID := h.resolveActor(r, userID, workspaceID)
	if actorType != "agent" {
		writeErrorCode(w, http.StatusForbidden, "not_agent", "only an agent records a bug-fix lesson")
		return
	}
	wsUUID, ok := parseUUIDOrBadRequest(w, workspaceID, "workspace_id")
	if !ok {
		return
	}
	agentID, ok := parseUUIDOrBadRequest(w, actorID, "actor id")
	if !ok {
		return
	}
	var req BugFixLessonRequest
	if !decodeInitiativeBody(w, r, &req) {
		return
	}
	req.RootCause = strings.TrimSpace(req.RootCause)
	req.WhatToDoInstead = strings.TrimSpace(req.WhatToDoInstead)
	switch {
	case req.RootCause == "" || req.WhatToDoInstead == "":
		writeErrorCode(w, http.StatusBadRequest, "lesson_invalid", "root_cause and what_to_do_instead are both required")
		return
	case utf8.RuneCountInString(req.RootCause) > bugFixLessonFieldRunes || utf8.RuneCountInString(req.WhatToDoInstead) > bugFixLessonFieldRunes:
		writeErrorCode(w, http.StatusBadRequest, "lesson_invalid", "each answer is at most 2000 characters")
		return
	}
	issue, ok := h.loadIssueForUser(w, r, req.IssueID)
	if !ok {
		return
	}
	if h.Knowledge == nil || !h.Knowledge.Ready(r.Context(), wsUUID) {
		writeErrorCode(w, http.StatusConflict, "knowledge_not_ready", "the company knowledge base is not enabled, so the lesson cannot be stored")
		return
	}
	var agentName string
	if agent, err := h.Queries.GetAgentInWorkspace(r.Context(), db.GetAgentInWorkspaceParams{ID: agentID, WorkspaceID: wsUUID}); err == nil {
		agentName = agent.Name
	}
	if err := h.Knowledge.RecordBugFixLesson(r.Context(), wsUUID, service.BugFixLesson{
		IssueID:         issue.ID,
		IssueTitle:      issue.Title,
		AgentName:       agentName,
		RootCause:       req.RootCause,
		WhatToDoInstead: req.WhatToDoInstead,
	}); err != nil {
		writeError(w, http.StatusInternalServerError, "could not record the lesson")
		return
	}
	writeJSON(w, http.StatusOK, BugFixLessonResponse{IssueID: util.UUIDToString(issue.ID), Recorded: true})
}
