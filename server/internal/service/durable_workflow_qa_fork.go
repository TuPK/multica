package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/TuPK/multica/server/internal/catalog"
	"github.com/TuPK/multica/server/internal/issuestatus"
	"github.com/TuPK/multica/server/internal/util"
	db "github.com/TuPK/multica/server/pkg/db/generated"
)

const (
	outcomeVerificationWorkflowQA = "workflow_qa"
	workflowQAStatusKey           = "qa"
)

var (
	squadVerificationOnce sync.Once
	squadVerificationData map[string]string
)

// catalogSquadOutcomeVerification reads, once, how the catalog says each squad template's
// outcomes are verified. A catalog that is not built, or a file that does not parse, declares
// none, so every outcome keeps the verifier task.
func catalogSquadOutcomeVerification() map[string]string {
	squadVerificationOnce.Do(func() {
		squadVerificationData = parseSquadOutcomeVerification(catalog.SquadOutcomeVerificationJSON())
	})
	return squadVerificationData
}

func parseSquadOutcomeVerification(raw []byte) map[string]string {
	out := map[string]string{}
	if len(raw) == 0 {
		return out
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return map[string]string{}
	}
	return out
}

// passByWorkflowQA records a system pass for each open agent_judgment and command criterion of an
// outcome whose squad declares workflow_qa, when the squad's own gate has already checked the work:
//   - the issue has sub-issues and all of them are closed. Each sub-issue went through the squad's
//     gate on its own, so a verifier task on the parent would repeat it. This also covers a request
//     that a person closes after its final verification passed.
//   - otherwise, the issue reached done from the QA step, moved by an agent. QA has just checked the
//     running system.
//
// A done set by a member with no sub-issues, or straight from review by the Lead, still gets the
// verifier: nothing checked that work. Idempotent: a criterion that already has a check is skipped.
func (s *VerificationService) passByWorkflowQA(ctx context.Context, o db.WorkOutcome, open []db.AcceptanceCriterion) error {
	if !o.SquadID.Valid {
		return nil
	}
	squad, err := s.Queries.GetSquadInWorkspace(ctx, db.GetSquadInWorkspaceParams{ID: o.SquadID, WorkspaceID: o.WorkspaceID})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("load squad: %w", err)
	}
	if !squad.TemplateKey.Valid || catalogSquadOutcomeVerification()[squad.TemplateKey.String] != outcomeVerificationWorkflowQA {
		return nil
	}
	note, gated, err := s.workflowGateNote(ctx, o)
	if err != nil || !gated {
		return err
	}
	checked, err := s.Queries.ListLatestCriterionVerifications(ctx, o.ID)
	if err != nil {
		return fmt.Errorf("list checks: %w", err)
	}
	done := map[pgtype.UUID]bool{}
	for _, v := range checked {
		done[v.CriterionID] = true
	}
	for _, c := range open {
		if (c.CheckKind != CheckKindAgentJudgment && c.CheckKind != CheckKindCommand) || done[c.ID] {
			continue
		}
		if _, err := s.Queries.InsertOutcomeVerification(ctx, verificationParams(o.WorkspaceID, o.ID, VerificationInput{
			CriterionID: c.ID, Result: "pass", Note: note,
		}, verifierTypeSystem, pgtype.UUID{}, pgtype.UUID{})); err != nil {
			return fmt.Errorf("record QA pass: %w", err)
		}
	}
	return nil
}

// workflowGateNote says why the squad's gate covers an outcome, and whether it does. The note is the
// check's record: it names the transition or the sub-issues the pass rests on.
func (s *VerificationService) workflowGateNote(ctx context.Context, o db.WorkOutcome) (string, bool, error) {
	children, err := s.Queries.ListChildIssues(ctx, o.IssueID)
	if err != nil {
		return "", false, fmt.Errorf("list sub-issues: %w", err)
	}
	if len(children) > 0 {
		for _, c := range children {
			category := issuestatus.Category(ctx, s.Queries, o.WorkspaceID, c.Status)
			if category != issuestatus.CategoryDone && category != issuestatus.CategoryClosed {
				return "", false, nil
			}
		}
		return fmt.Sprintf("Passed: all %d sub-issues are closed, and each carries its own checks.", len(children)), true, nil
	}
	tr, err := s.Queries.GetOutcomeDoneTransition(ctx, db.GetOutcomeDoneTransitionParams{ID: o.DoneTransitionID, WorkspaceID: o.WorkspaceID})
	if errors.Is(err, pgx.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("load done transition: %w", err)
	}
	if !tr.FromStatusKey.Valid || tr.FromStatusKey.String != workflowQAStatusKey || tr.ActorType != "agent" || !tr.ActorID.Valid {
		return "", false, nil
	}
	return fmt.Sprintf("Passed by the squad's QA step: transition %s by agent %s.", util.UUIDToString(o.DoneTransitionID), util.UUIDToString(tr.ActorID)), true, nil
}
