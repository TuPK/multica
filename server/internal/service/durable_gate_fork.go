package service

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/TuPK/multica/server/internal/util"
	db "github.com/TuPK/multica/server/pkg/db/generated"
	"github.com/TuPK/multica/server/pkg/dbid"
	"github.com/jackc/pgx/v5/pgtype"
)

// Reason codes a gate may cite. The list is fixed: repeat counts only mean something while every
// run uses the same codes. The SDLC skills list the same codes; a test keeps the two in step.
var gateReasonCodes = []string{
	"missing_test", "criteria_unmet", "spec_mismatch", "build_break",
	"regression", "security", "env_config", "scope_creep",
}

var (
	// ErrGateInvalid: the result, the codes or the note are not acceptable.
	ErrGateInvalid = errors.New("gate_invalid")
	// ErrNotGateRun: the run is not a task of the caller, or not in this workspace.
	ErrNotGateRun = errors.New("not_gate_run")
)

const gateNoteMax = 4000

// NormalizeReasonCode trims and lower-cases a code and reports whether it is in the list.
func NormalizeReasonCode(raw string) (string, bool) {
	code := strings.ToLower(strings.TrimSpace(raw))
	return code, slices.Contains(gateReasonCodes, code)
}

// GateReasonCodes returns the codes a gate may cite, in their fixed order.
func GateReasonCodes() []string {
	return slices.Clone(gateReasonCodes)
}

// GateInput is what a reviewer or QA run reports for its gate.
type GateInput struct {
	Result      string
	ReasonCodes []string
	Note        string
}

// RecordGate stores the gate result of the caller's own run on the issue of that run. A pass
// carries no codes; a partial or a fail carries at least one. The run must belong to the agent
// and to the workspace.
func (s *StepService) RecordGate(ctx context.Context, ws, agentID, taskID pgtype.UUID, in GateInput) (db.WorkGate, error) {
	switch in.Result {
	case "pass", "partial", "fail":
	default:
		return db.WorkGate{}, fmt.Errorf("%w: result must be pass, partial or fail", ErrGateInvalid)
	}
	if len(in.Note) > gateNoteMax {
		return db.WorkGate{}, fmt.Errorf("%w: note is longer than %d characters", ErrGateInvalid, gateNoteMax)
	}
	codes := []string{}
	for _, raw := range in.ReasonCodes {
		code, ok := NormalizeReasonCode(raw)
		if !ok {
			return db.WorkGate{}, fmt.Errorf("%w: unknown reason code %q", ErrGateInvalid, raw)
		}
		if !slices.Contains(codes, code) {
			codes = append(codes, code)
		}
	}
	switch {
	case in.Result == "pass" && len(codes) > 0:
		return db.WorkGate{}, fmt.Errorf("%w: a pass cites no reason codes", ErrGateInvalid)
	case in.Result != "pass" && len(codes) == 0:
		return db.WorkGate{}, fmt.Errorf("%w: a %s needs at least one reason code", ErrGateInvalid, in.Result)
	}

	task, err := s.Queries.GetAgentTask(ctx, taskID)
	if err != nil {
		return db.WorkGate{}, fmt.Errorf("%w: no such run", ErrNotGateRun)
	}
	if util.UUIDToString(task.AgentID) != util.UUIDToString(agentID) {
		return db.WorkGate{}, fmt.Errorf("%w: the run belongs to another agent", ErrNotGateRun)
	}
	issue, err := s.Queries.GetIssue(ctx, task.IssueID)
	if err != nil || util.UUIDToString(issue.WorkspaceID) != util.UUIDToString(ws) {
		return db.WorkGate{}, fmt.Errorf("%w: the run's issue is not in this workspace", ErrNotGateRun)
	}
	return s.Queries.UpsertWorkGate(ctx, db.UpsertWorkGateParams{
		ID:          dbid.NewV7(),
		WorkspaceID: ws,
		IssueID:     task.IssueID,
		TaskID:      taskID,
		AgentID:     agentID,
		Result:      in.Result,
		ReasonCodes: codes,
		Note:        in.Note,
	})
}
