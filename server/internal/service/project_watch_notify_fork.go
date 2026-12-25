package service

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/TuPK/multica/server/internal/attribution"
	"github.com/TuPK/multica/server/internal/events"
	"github.com/TuPK/multica/server/internal/inbox"
	"github.com/TuPK/multica/server/internal/projectaccess"
	"github.com/TuPK/multica/server/internal/util"
	db "github.com/TuPK/multica/server/pkg/db/generated"
	"github.com/TuPK/multica/server/pkg/dbid"
	"github.com/TuPK/multica/server/pkg/protocol"
)

const (
	watchNoticeType   = "project_stalled"
	watchNoticeIssues = 5
	watchErrorMax     = 30 * time.Minute // a project that cannot be read this long is told about

	watchReasonFailing = "watch_failing"
)

type watchNoticeIssue struct {
	Identifier string `json:"identifier"`
	Kind       string `json:"kind"`
}

// watchNoticeDetails holds facts, not sentences: each client writes them in its language.
type watchNoticeDetails struct {
	Reason       string             `json:"reason"`
	ProjectID    string             `json:"project_id"`
	Total        int                `json:"total"`
	Issues       []watchNoticeIssue `json:"issues,omitempty"`
	SuggestPause bool               `json:"suggest_pause,omitempty"`
}

// notify sends the project's one notice to the first person who can do something about it.
func (s *ProjectWatchService) notify(ctx context.Context, project db.Project, action watchAction) (bool, error) {
	var pending inbox.Deferred
	did, err := s.inAction(ctx, func(tx pgx.Tx, q *db.Queries) error {
		snap, results, err := s.recheck(ctx, tx, q, project.WorkspaceID, project.ID)
		if err != nil {
			return err
		}
		watch, err := q.GetProjectWatch(ctx, db.GetProjectWatchParams{ProjectID: project.ID, WorkspaceID: project.WorkspaceID})
		if err != nil {
			return fmt.Errorf("load the last notice: %w", err)
		}
		findings, err := q.ListWatchFindingsByID(ctx, action.Findings)
		if err != nil {
			return fmt.Errorf("load findings: %w", err)
		}
		findings = slices.DeleteFunc(findings, func(f db.ProjectWatchFinding) bool {
			return !snap.InProject[f.IssueID] || string(results[f.IssueID].Kind) != f.Kind
		})
		if len(findings) == 0 && len(action.Findings) > 0 {
			return errWatchChanged
		}
		now := watchTime(s.now())
		count := watch.NotifyCount + 1
		if action.Fresh {
			count = 1
		}
		if err := changedOne(q.CountWatchNotice(ctx, db.CountWatchNoticeParams{ProjectID: project.ID, Expected: watch.NotifiedAt, Now: now, NotifyCount: count})); err != nil {
			return err
		}
		ids := make([]pgtype.UUID, len(findings))
		for i, f := range findings {
			ids[i] = f.ID
		}
		if err := q.TellWatchFindings(ctx, db.TellWatchFindingsParams{Ids: ids, Now: now}); err != nil {
			return fmt.Errorf("mark findings: %w", err)
		}
		return s.deliverNotice(ctx, q, &pending, project, action.Reason, findings, snap)
	})
	if did {
		pending.Flush(s.Tasks.Bus)
	}
	return did, err
}

func (s *ProjectWatchService) deliverNotice(ctx context.Context, q *db.Queries, pending *inbox.Deferred, project db.Project, reason string, findings []db.ProjectWatchFinding, snap watchSnapshot) error {
	anchor, err := s.noticeIssue(ctx, q, findings, snap)
	if err != nil {
		return err
	}
	details := watchNoticeDetails{Reason: reason, ProjectID: util.UUIDToString(project.ID), Total: len(findings),
		SuggestPause: reason == watchReasonDormant || reason == watchReasonProjectIdle}
	ids := []pgtype.UUID{}
	for _, f := range findings[:min(len(findings), watchNoticeIssues)] {
		ids = append(ids, f.IssueID)
	}
	facts, err := q.ListWatchFacts(ctx, db.ListWatchFactsParams{WorkspaceID: project.WorkspaceID, Ids: ids})
	if err != nil {
		return fmt.Errorf("load issues: %w", err)
	}
	for _, f := range findings[:len(ids)] {
		for _, fact := range facts {
			if fact.ID == f.IssueID {
				details.Issues = append(details.Issues, watchNoticeIssue{Identifier: fact.IssuePrefix + "-" + strconv.Itoa(int(fact.Number)), Kind: f.Kind})
			}
		}
	}
	people, managers, err := s.noticePeople(ctx, q, project, anchor, findings)
	if err != nil {
		return err
	}
	raw, _ := json.Marshal(details)
	audience := inbox.NewIssueAudience(ctx, q, project.WorkspaceID, anchor.ID)
	for _, person := range append(people, managers...) {
		if !audience.Sees(person) {
			continue
		}
		sent, err := deliverWatchNotice(ctx, q, pending, project.WorkspaceID, person, anchor, anchor.Title, raw)
		if err != nil || sent {
			return err
		}
	}
	// Nobody who may see the project is left. The owner hears that something waits, and
	// nothing about what it is.
	hidden, _ := json.Marshal(watchNoticeDetails{Reason: reason, Total: len(findings)})
	for _, person := range managers {
		sent, err := deliverWatchNotice(ctx, q, pending, project.WorkspaceID, person, db.Issue{}, "Work in a private project stands still", hidden)
		if err != nil || sent {
			return err
		}
	}
	return errWatchChanged
}

func deliverWatchNotice(ctx context.Context, q *db.Queries, pending *inbox.Deferred, ws, person pgtype.UUID, issue db.Issue, title string, details []byte) (bool, error) {
	n := inbox.Notification{Params: db.CreateInboxItemParams{
		ID: dbid.NewV7(), WorkspaceID: ws, RecipientType: "member", RecipientID: person, Type: watchNoticeType, Severity: "attention",
		IssueID: issue.ID, Title: title, ActorType: pgtype.Text{String: "system", Valid: true}, Details: details,
	}}
	if issue.ID.Valid {
		n.IssueStatus = &issue.Status
	}
	_, sent, err := inbox.Deliver(ctx, q, pending, n)
	if err != nil {
		return false, fmt.Errorf("deliver the notice: %w", err)
	}
	return sent, nil
}

// noticeIssue is the issue a notice opens: the request, else the one that stands still longest.
func (s *ProjectWatchService) noticeIssue(ctx context.Context, q *db.Queries, findings []db.ProjectWatchFinding, snap watchSnapshot) (db.Issue, error) {
	ids := make([]pgtype.UUID, 0, len(snap.InProject))
	for id := range snap.InProject {
		if snap.Requests[id] {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 && len(findings) > 0 {
		ids = append(ids, findings[0].IssueID)
	}
	if len(ids) == 0 {
		for id := range snap.InProject {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return db.Issue{}, errWatchChanged
	}
	issue, err := q.GetIssue(ctx, slices.MinFunc(ids, compareWatchIDs))
	if err != nil {
		return issue, fmt.Errorf("load the notice's issue: %w", err)
	}
	return issue, nil
}

// noticePeople lists who to tell, the closest to the work first, and the workspace's
// owners and admins after them.
func (s *ProjectWatchService) noticePeople(ctx context.Context, q *db.Queries, project db.Project, anchor db.Issue, findings []db.ProjectWatchFinding) (people, managers []pgtype.UUID, err error) {
	for _, f := range findings {
		if f.Kind != string(watchPersonAssigned) {
			continue
		}
		issue, err := q.GetIssue(ctx, f.IssueID)
		if err != nil {
			return nil, nil, fmt.Errorf("load the assigned issue: %w", err)
		}
		if issue.AssigneeType.String == "member" {
			people = append(people, issue.AssigneeID)
		}
	}
	if anchor.CreatorType == "member" {
		people = append(people, anchor.CreatorID)
	}
	people = append(people, s.Tasks.attributionForIssueTask(ctx, anchor, pgtype.UUID{}, attribution.SourceDelegation, pgtype.UUID{}).UserID)
	if project.LeadType.String == "member" {
		people = append(people, project.LeadID)
	}
	if project.CreatorType.String == "member" {
		people = append(people, project.CreatorID)
	}
	if managers, err = q.ListWatchManagers(ctx, project.WorkspaceID); err != nil {
		return nil, nil, fmt.Errorf("load owners: %w", err)
	}
	return people, managers, nil
}

// clearNotice takes the notice back once nothing stands still any more.
func (s *ProjectWatchService) clearNotice(ctx context.Context, project db.Project) error {
	var rows []db.ArchiveWatchNoticesRow
	did, err := s.inAction(ctx, func(_ pgx.Tx, q *db.Queries) error {
		if err := changedOne(q.ClearWatchNotice(ctx, project.ID)); err != nil {
			return err
		}
		var err error
		rows, err = q.ArchiveWatchNotices(ctx, db.ArchiveWatchNoticesParams{WorkspaceID: project.WorkspaceID, ProjectID: util.UUIDToString(project.ID)})
		return err
	})
	if err != nil || !did || s.Tasks.Bus == nil {
		return err
	}
	type key struct{ person, issue pgtype.UUID }
	counts := map[key]int64{}
	for _, r := range rows {
		if r.RecipientType == "member" {
			counts[key{r.RecipientID, r.IssueID}]++
		}
	}
	for k, n := range counts {
		s.Tasks.Bus.Publish(events.Event{Type: protocol.EventInboxBatchArchived, WorkspaceID: util.UUIDToString(project.WorkspaceID), Payload: map[string]any{
			"recipient_id": util.UUIDToString(k.person), "count": n, "issue_id": util.UUIDToString(k.issue), "reason": "project_moves",
		}})
	}
	return nil
}

// notifyFailing tells the owners and admins, once a day, that a project cannot be read.
func (s *ProjectWatchService) notifyFailing(ctx context.Context, project db.Project) (bool, error) {
	var pending inbox.Deferred
	did, err := s.inAction(ctx, func(_ pgx.Tx, q *db.Queries) error {
		watch, err := q.GetProjectWatch(ctx, db.GetProjectWatchParams{ProjectID: project.ID, WorkspaceID: project.WorkspaceID})
		if err != nil {
			return fmt.Errorf("load the last notice: %w", err)
		}
		now := s.now()
		if !watch.ErrorSince.Valid || now.Sub(watch.ErrorSince.Time) < watchErrorMax ||
			(watch.NotifiedAt.Time.After(watch.ErrorSince.Time) && now.Sub(watch.NotifiedAt.Time) < watchNoticeDaily) {
			return errWatchChanged
		}
		if err := changedOne(q.CountWatchNotice(ctx, db.CountWatchNoticeParams{ProjectID: project.ID, Expected: watch.NotifiedAt, Now: watchTime(now), NotifyCount: watch.NotifyCount + 1})); err != nil {
			return err
		}
		managers, err := q.ListWatchManagers(ctx, project.WorkspaceID)
		if err != nil {
			return fmt.Errorf("load owners: %w", err)
		}
		for _, person := range managers {
			hidden, err := projectaccess.ForPrincipals(ctx, q, project.WorkspaceID, person)
			if err != nil {
				return fmt.Errorf("resolve project access: %w", err)
			}
			title, details := project.Title, watchNoticeDetails{Reason: watchReasonFailing, ProjectID: util.UUIDToString(project.ID)}
			if !hidden.CanSeeProject(project.ID) {
				title, details.ProjectID = "A private project cannot be checked", ""
			}
			raw, _ := json.Marshal(details)
			if _, err := deliverWatchNotice(ctx, q, &pending, project.WorkspaceID, person, db.Issue{}, title, raw); err != nil {
				return err
			}
		}
		return nil
	})
	if did {
		pending.Flush(s.Tasks.Bus)
	}
	return did, err
}
