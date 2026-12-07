package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/TuPK/multica/server/internal/catalog"
	"github.com/TuPK/multica/server/internal/featureflags"
	"github.com/TuPK/multica/server/internal/issuestatus"
	"github.com/TuPK/multica/server/internal/util"
	db "github.com/TuPK/multica/server/pkg/db/generated"
	"github.com/TuPK/multica/server/pkg/dbid"
	"github.com/TuPK/multica/server/pkg/featureflag"
)

// Following a register's new versions (profession packs, spec 4.3 and 6). A workspace records the version of each
// register its squads use. When the catalog ships a newer version, the rows that changed since the recorded one are
// looked for in comments: open work gets a note, finished work that the new row already covered gets a review issue.
// Work that was finished before the row took effect is left alone.

// Governance kinds of the register watch.
const (
	GovernanceKindRegulationInstalled = "regulation_installed"
	GovernanceKindRegulationUpdated   = "regulation_updated"
	GovernanceKindRegulationImpact    = "regulation_impact"
)

const (
	// regulationImpactWindow is how far back a comment may cite a row and still be told about the change.
	regulationImpactWindow = 180 * 24 * time.Hour
	// regulationImpactCommentLimit caps the comments read for one row code.
	regulationImpactCommentLimit = 500
	// regulationReviewCap caps the review issues one run opens in a workspace. The rest go into one listing issue.
	regulationReviewCap = 50
)

func init() {
	governanceKinds[GovernanceKindRegulationInstalled] = true
	governanceKinds[GovernanceKindRegulationUpdated] = true
	governanceKinds[GovernanceKindRegulationImpact] = true
}

// RegulationWatch keeps workspaces on the register versions the catalog ships. Registers and Requirements default to
// the catalog; tests replace them. Every method does nothing while profession_packs is off.
type RegulationWatch struct {
	Queries   *db.Queries
	TxStarter TxStarter
	Issues    *IssueService
	Flags     *featureflag.Service
	// Registers returns the registers by id (default: Regulations).
	Registers func() map[string]Regulation
	// Requirements returns the register ids each squad template needs (default: the catalog's squad requirements).
	Requirements func() map[string][]string
}

func (s *RegulationWatch) enabled(ctx context.Context) bool {
	return s.Flags != nil && featureflags.ProfessionPacksEnabled(ctx, s.Flags)
}

func (s *RegulationWatch) registers() map[string]Regulation {
	if s.Registers != nil {
		return s.Registers()
	}
	return Regulations()
}

func (s *RegulationWatch) requirements() map[string][]string {
	if s.Requirements != nil {
		return s.Requirements()
	}
	return catalogSquadRegulations()
}

// SquadRegisters returns the ids of the registers a squad template requires, from the catalog. Nil for a template that
// requires none.
func SquadRegisters(templateKey string) []string {
	return catalogSquadRegulations()[templateKey]
}

var (
	squadRegulationsOnce sync.Once
	squadRegulationsData map[string][]string
)

// catalogSquadRegulations reads which registers each squad template requires, once. A catalog that is not built
// requires none.
func catalogSquadRegulations() map[string][]string {
	squadRegulationsOnce.Do(func() {
		squadRegulationsData = map[string][]string{}
		if raw := catalog.SquadRegulationsJSON(); len(raw) > 0 {
			if err := json.Unmarshal(raw, &squadRegulationsData); err != nil {
				squadRegulationsData = map[string][]string{}
			}
		}
	})
	return squadRegulationsData
}

// EnsureInstalled gives the workspace a row for every register its squads require that it has no row for. The new row
// holds the current version. Nothing is flagged: a squad installed now has no earlier work to review.
func (s *RegulationWatch) EnsureInstalled(ctx context.Context, ws pgtype.UUID) error {
	if !s.enabled(ctx) {
		return nil
	}
	return s.ensureInstalled(ctx, ws, time.Now())
}

func (s *RegulationWatch) ensureInstalled(ctx context.Context, ws pgtype.UUID, now time.Time) error {
	keys, err := s.Queries.ListWorkspaceSquadTemplateKeys(ctx, ws)
	if err != nil {
		return fmt.Errorf("list squad templates: %w", err)
	}
	registers := s.registers()
	wanted := map[string]bool{}
	requirements := s.requirements()
	for _, key := range keys {
		for _, id := range requirements[key.String] {
			if _, ok := registers[id]; ok {
				wanted[id] = true
			}
		}
	}
	ids := make([]string, 0, len(wanted))
	for id := range wanted {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		if _, err := s.Queries.GetWorkspaceRegulation(ctx, db.GetWorkspaceRegulationParams{WorkspaceID: ws, RegulationID: id}); err == nil {
			continue
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("read %s row: %w", id, err)
		}
		if err := s.recordInstall(ctx, ws, registers[id], now); err != nil {
			return err
		}
	}
	return nil
}

func (s *RegulationWatch) recordInstall(ctx context.Context, ws pgtype.UUID, reg Regulation, now time.Time) error {
	tx, err := s.TxStarter.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	defer tx.Rollback(ctx)
	q := s.Queries.WithTx(tx)
	if err := q.InsertWorkspaceRegulation(ctx, db.InsertWorkspaceRegulationParams{
		WorkspaceID: ws, RegulationID: reg.ID, Version: reg.Version, SeenAt: pgtype.Timestamptz{Time: now, Valid: true},
	}); err != nil {
		return fmt.Errorf("insert %s row: %w", reg.ID, err)
	}
	if err := (GovernanceLog{}).Record(ctx, q, GovernanceEvent{
		WorkspaceID: ws, Kind: GovernanceKindRegulationInstalled, ActorType: GovernanceActorSystem,
		SubjectType: "regulation", Summary: fmt.Sprintf("Regulation %s v%s is in use by a squad of this workspace", reg.ID, reg.Version),
		Details: map[string]any{"regulation": reg.ID, "version": reg.Version},
	}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// Tick is the hourly job. It installs registers for new squads, then moves every workspace whose recorded version is
// older than the catalog's onto the new version, flagging the work the new rows touch. A second tick at the same
// versions finds nothing to do.
func (s *RegulationWatch) Tick(ctx context.Context, now time.Time) error {
	if !s.enabled(ctx) {
		return nil
	}
	var errs []error
	workspaces, err := s.Queries.ListWorkspaceIDsWithSquadTemplates(ctx)
	if err != nil {
		return fmt.Errorf("list workspaces: %w", err)
	}
	for _, ws := range workspaces {
		if err := s.ensureInstalled(ctx, ws, now); err != nil {
			errs = append(errs, err)
		}
	}
	registers := s.registers()
	ids := make([]string, 0, len(registers))
	for id := range registers {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		reg := registers[id]
		rows, err := s.Queries.ListWorkspaceRegulationsByRegulation(ctx, id)
		if err != nil {
			errs = append(errs, fmt.Errorf("list %s rows: %w", id, err))
			continue
		}
		for _, row := range rows {
			if CompareSemver(reg.Version, row.Version) <= 0 {
				continue
			}
			if err := s.advance(ctx, row.WorkspaceID, reg, row.Version, now); err != nil {
				errs = append(errs, err)
			}
		}
	}
	return errors.Join(errs...)
}

// regulationHit is one issue that cites a changed row, with the rows it cites.
type regulationHit struct {
	issueID pgtype.UUID
	rows    []RegulationRow
}

// advance moves one workspace from the version it recorded to the register's version.
func (s *RegulationWatch) advance(ctx context.Context, ws pgtype.UUID, reg Regulation, from string, now time.Time) error {
	changed := reg.ChangedSince(from)
	hits, err := s.citingIssues(ctx, ws, changed, now)
	if err != nil {
		return err
	}
	var notes []regulationNote
	var reviews []regulationNote
	var overflow []regulationNote
	for _, hit := range hits {
		issue, err := s.Queries.GetIssueInWorkspace(ctx, db.GetIssueInWorkspaceParams{ID: hit.issueID, WorkspaceID: ws})
		if errors.Is(err, pgx.ErrNoRows) {
			continue
		}
		if err != nil {
			return fmt.Errorf("read issue: %w", err)
		}
		switch issuestatus.Category(ctx, s.Queries, ws, issue.Status) {
		case issuestatus.CategoryClosed:
			continue
		case issuestatus.CategoryDone:
			rows := reviewRows(hit.rows, issue)
			if len(rows) == 0 {
				continue
			}
			n := regulationNote{issue: issue, rows: rows}
			if len(reviews) < regulationReviewCap {
				reviews = append(reviews, n)
			} else {
				overflow = append(overflow, n)
			}
		default:
			notes = append(notes, regulationNote{issue: issue, rows: hit.rows})
		}
	}

	opened, listed, err := s.openReviews(ctx, ws, reg, reviews, overflow)
	if err != nil {
		return err
	}
	return s.commitAdvance(ctx, ws, reg, from, changed, notes, len(reviews), opened, len(overflow), listed, now)
}

// regulationNote is an issue an advance acts on, with the rows it cites.
type regulationNote struct {
	issue db.Issue
	rows  []RegulationRow
}

// citingIssues finds the issues whose comments in the window cite a changed row as a whole code.
func (s *RegulationWatch) citingIssues(ctx context.Context, ws pgtype.UUID, changed []RegulationRow, now time.Time) ([]regulationHit, error) {
	since := pgtype.Timestamptz{Time: now.Add(-regulationImpactWindow), Valid: true}
	byIssue := map[string]*regulationHit{}
	var order []string
	for _, row := range changed {
		comments, err := s.Queries.ListCommentsCitingCode(ctx, db.ListCommentsCitingCodeParams{
			WorkspaceID: ws, Pattern: wholeCodePattern(row.ID), Since: since, MaxRows: regulationImpactCommentLimit,
		})
		if err != nil {
			return nil, fmt.Errorf("find comments citing %s: %w", row.ID, err)
		}
		for _, c := range comments {
			if !MatchRowCode(c.Content, row.ID) {
				continue
			}
			key := util.UUIDToString(c.IssueID)
			hit, ok := byIssue[key]
			if !ok {
				hit = &regulationHit{issueID: c.IssueID}
				byIssue[key] = hit
				order = append(order, key)
			}
			if !hasRow(hit.rows, row.ID) {
				hit.rows = append(hit.rows, row)
			}
		}
	}
	sort.Strings(order)
	out := make([]regulationHit, 0, len(order))
	for _, key := range order {
		out = append(out, *byIssue[key])
	}
	return out, nil
}

func hasRow(rows []RegulationRow, id string) bool {
	for _, r := range rows {
		if r.ID == id {
			return true
		}
	}
	return false
}

// reviewRows keeps the rows whose new text was in force when the issue was finished: the row took effect on or before
// the day the issue reached done. An issue finished earlier worked under the old rule and is not reviewed.
func reviewRows(rows []RegulationRow, issue db.Issue) []RegulationRow {
	if !issue.DoneAt.Valid {
		return nil
	}
	doneDay := dayOf(issue.DoneAt.Time)
	var out []RegulationRow
	for _, r := range rows {
		if !r.EffectiveFrom.After(doneDay) {
			out = append(out, r)
		}
	}
	return out
}

func dayOf(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

// openReviews creates the review issues for finished work and the one listing issue for the rest. A title that already
// exists in the workspace is not created again, so a retried run does not open the same review twice.
func (s *RegulationWatch) openReviews(ctx context.Context, ws pgtype.UUID, reg Regulation, reviews, overflow []regulationNote) (int, int, error) {
	workspace, err := s.Queries.GetWorkspace(ctx, ws)
	if err != nil {
		return 0, 0, fmt.Errorf("read workspace: %w", err)
	}
	opened := 0
	for _, n := range reviews {
		title := fmt.Sprintf("Soát lại %s theo sổ %s v%s", IssueIdentifier(workspace.IssuePrefix, n.issue.Number), reg.ID, reg.Version)
		created, err := s.createOnce(ctx, ws, title, reviewDescription(workspace.IssuePrefix, n, reg), n.issue, true)
		if err != nil {
			return opened, 0, err
		}
		if created {
			opened++
		}
	}
	listed := 0
	if len(overflow) > 0 {
		title := fmt.Sprintf("Soát lại theo sổ %s v%s: %d việc khác", reg.ID, reg.Version, len(overflow))
		var lines []string
		for _, n := range overflow {
			lines = append(lines, fmt.Sprintf("- [%s](mention://issue/%s)", n.issue.Title, util.UUIDToString(n.issue.ID)))
		}
		// The listing has no assignee; its creator is the creator of the first finished issue it lists.
		created, err := s.createOnce(ctx, ws, title, strings.Join(lines, "\n"), overflow[0].issue, false)
		if err != nil {
			return opened, 0, err
		}
		if created {
			listed = len(overflow)
		}
	}
	return opened, listed, nil
}

// createOnce opens an issue with the title unless one with the title exists. origin is the finished issue the review
// is for: its project, priority and creator carry over, and with assignToOrigin its squad takes the review.
func (s *RegulationWatch) createOnce(ctx context.Context, ws pgtype.UUID, title, description string, origin db.Issue, assignToOrigin bool) (bool, error) {
	if _, err := s.Queries.GetIssueTitleInWorkspace(ctx, db.GetIssueTitleInWorkspaceParams{WorkspaceID: ws, Title: title}); err == nil {
		return false, nil
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return false, fmt.Errorf("look for review %q: %w", title, err)
	}
	params := IssueCreateParams{
		WorkspaceID:    ws,
		Title:          title,
		Description:    pgtype.Text{String: description, Valid: true},
		Status:         "todo",
		Priority:       origin.Priority,
		ProjectID:      origin.ProjectID,
		CreatorType:    origin.CreatorType,
		CreatorID:      origin.CreatorID,
		AllowDuplicate: true,
	}
	if assignToOrigin && origin.AssigneeType.String == "squad" {
		params.AssigneeType = pgtype.Text{String: "squad", Valid: true}
		params.AssigneeID = origin.AssigneeID
	}
	if _, err := s.Issues.Create(ctx, params, IssueCreateOpts{ActorID: util.UUIDToString(params.CreatorID)}); err != nil {
		return false, fmt.Errorf("create review %q: %w", title, err)
	}
	return true, nil
}

func reviewDescription(prefix string, n regulationNote, reg Regulation) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Việc [%s](mention://issue/%s) đã xong sau khi một dòng của sổ %s v%s có hiệu lực:\n",
		IssueIdentifier(prefix, n.issue.Number), util.UUIDToString(n.issue.ID), reg.ID, reg.Version)
	for _, r := range n.rows {
		fmt.Fprintf(&b, "- %s: %s\n", r.ID, r.Text)
	}
	b.WriteString("Soát lại việc theo dòng mới.")
	return b.String()
}

// commitAdvance writes the notes, the governance events and the new recorded version in one transaction.
func (s *RegulationWatch) commitAdvance(ctx context.Context, ws pgtype.UUID, reg Regulation, from string, changed []RegulationRow,
	notes []regulationNote, reviews int, opened int, overflow int, listed int, now time.Time) error {
	tx, err := s.TxStarter.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	defer tx.Rollback(ctx)
	q := s.Queries.WithTx(tx)
	ws0, err := q.GetWorkspace(ctx, ws)
	if err != nil {
		return fmt.Errorf("read workspace: %w", err)
	}
	for _, n := range notes {
		if err := postRegulationNote(ctx, q, ws, ws0.IssuePrefix, n, reg); err != nil {
			return err
		}
	}
	codes := make([]string, 0, len(changed))
	for _, r := range changed {
		codes = append(codes, r.ID)
	}
	if err := (GovernanceLog{}).Record(ctx, q, GovernanceEvent{
		WorkspaceID: ws, Kind: GovernanceKindRegulationUpdated, ActorType: GovernanceActorSystem,
		SubjectType: "regulation",
		Summary:     fmt.Sprintf("Regulation %s moved from v%s to v%s", reg.ID, from, reg.Version),
		Details:     map[string]any{"regulation": reg.ID, "from": from, "to": reg.Version, "rows": codes},
	}); err != nil {
		return err
	}
	if err := (GovernanceLog{}).Record(ctx, q, GovernanceEvent{
		WorkspaceID: ws, Kind: GovernanceKindRegulationImpact, ActorType: GovernanceActorSystem,
		SubjectType: "regulation",
		Summary:     fmt.Sprintf("%d open work item(s) noted, %d review(s) opened for %s v%s", len(notes), reviews, reg.ID, reg.Version),
		Details: map[string]any{
			"regulation": reg.ID, "version": reg.Version, "noted": len(notes),
			"reviews_opened": opened, "reviews_listed": listed, "overflow": overflow,
		},
	}); err != nil {
		return err
	}
	if err := q.SetWorkspaceRegulationVersion(ctx, db.SetWorkspaceRegulationVersionParams{
		WorkspaceID: ws, RegulationID: reg.ID, Version: reg.Version, SeenAt: pgtype.Timestamptz{Time: now, Valid: true},
	}); err != nil {
		return fmt.Errorf("record %s v%s: %w", reg.ID, reg.Version, err)
	}
	return tx.Commit(ctx)
}

// postRegulationNote writes the system comment on an open issue: the row code, its new value, the day it holds from,
// and a mention of the assignee. The status does not change.
func postRegulationNote(ctx context.Context, q *db.Queries, ws pgtype.UUID, prefix string, n regulationNote, reg Regulation) error {
	var lines []string
	for _, r := range n.rows {
		line := fmt.Sprintf("Mã %s trong sổ %s đã đổi (v%s): %s. Giá trị: %s. Hiệu lực từ %s",
			r.ID, reg.ID, reg.Version, r.Text, regulationValueSummary(r.Value), r.EffectiveFrom.Format("2006-01-02"))
		if r.EffectiveTo != nil {
			line += " đến " + r.EffectiveTo.Format("2006-01-02")
		}
		lines = append(lines, line+".")
	}
	content := strings.Join(lines, "\n")
	if mention := assigneeMention(ctx, q, n.issue); mention != "" {
		content += "\n" + mention
	}
	_, err := q.CreateComment(ctx, db.CreateCommentParams{
		ID:          dbid.NewV7(),
		IssueID:     n.issue.ID,
		WorkspaceID: ws,
		AuthorType:  "system",
		AuthorID:    pgtype.UUID{Valid: true},
		Content:     content,
		Type:        "system",
	})
	if err != nil {
		return fmt.Errorf("post regulation note on %s: %w", IssueIdentifier(prefix, n.issue.Number), err)
	}
	return nil
}

// assigneeMention names the person or agent the issue is assigned to, as a mention. A squad or nobody has none.
func assigneeMention(ctx context.Context, q *db.Queries, issue db.Issue) string {
	switch issue.AssigneeType.String {
	case "member":
		if u, err := q.GetUser(ctx, issue.AssigneeID); err == nil {
			return fmt.Sprintf("[@%s](mention://member/%s)", u.Name, util.UUIDToString(issue.AssigneeID))
		}
	case "agent":
		if a, err := q.GetAgent(ctx, issue.AssigneeID); err == nil {
			return fmt.Sprintf("[@%s](mention://agent/%s)", a.Name, util.UUIDToString(issue.AssigneeID))
		}
	}
	return ""
}

// regulationValueSummary reads a row's value: an amount with its unit, or the type when there is no amount.
func regulationValueSummary(raw []byte) string {
	var v struct {
		Type   string   `json:"type"`
		Amount *float64 `json:"amount"`
		Unit   string   `json:"unit"`
	}
	if len(raw) == 0 || json.Unmarshal(raw, &v) != nil || v.Type == "" {
		return "-"
	}
	if v.Amount == nil {
		return v.Type
	}
	return strings.TrimSpace(fmt.Sprintf("%g %s", *v.Amount, v.Unit))
}

// wholeCodePattern is the Postgres regex for a row code the characters around it do not extend: the same boundary
// MatchRowCode checks, applied again in Go to the rows the regex returns.
func wholeCodePattern(code string) string {
	return `(^|[^[:alnum:]-])` + regexp.QuoteMeta(code) + `($|[^[:alnum:]-])`
}
