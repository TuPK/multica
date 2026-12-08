package service

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/TuPK/multica/server/internal/featureflags"
	"github.com/TuPK/multica/server/internal/issueworkflow"
	"github.com/TuPK/multica/server/internal/util"
	db "github.com/TuPK/multica/server/pkg/db/generated"
	"github.com/TuPK/multica/server/pkg/featureflag"
)

func handoverText(s string) pgtype.Text { return pgtype.Text{String: s, Valid: true} }

func handoverUUID(t *testing.T, s string) pgtype.UUID {
	t.Helper()
	u, err := util.ParseUUID(s)
	if err != nil {
		t.Fatalf("parse %q: %v", s, err)
	}
	return u
}

// taskRow is a task the engine opened: its step, task key, round and assignee.
func taskRow(step, task string, round int32, assigneeType, assigneeID string) db.Issue {
	row := db.Issue{
		FlowStep:  handoverText(step),
		FlowTask:  handoverText(task),
		FlowRound: pgtype.Int4{Int32: round, Valid: true},
		Title:     step + " " + task,
	}
	if assigneeID != "" {
		row.AssigneeType = handoverText(assigneeType)
		row.AssigneeID = util.MustParseUUID(assigneeID)
	}
	return row
}

const (
	handoverAgentA = "00000000-0000-0000-0000-00000000000a"
	handoverAgentB = "00000000-0000-0000-0000-00000000000b"
)

var handoverKindsFixture = map[string]string{
	handoverKey("review", "check"): issueworkflow.KindGate,
	handoverKey("draft", "write"):  issueworkflow.KindWork,
}

func TestHandoverChecksLatestRound(t *testing.T) {
	// Rows are newest first, as ListHandoverTasks returns them.
	rows := []db.Issue{
		taskRow("review", "check", 2, "agent", handoverAgentA),
		taskRow("review", "check", 1, "agent", handoverAgentA),
		taskRow("draft", "write", 2, "agent", handoverAgentB),
	}
	rows[0].Outcome = handoverText(issueworkflow.OutcomeApproved)
	rows[1].Outcome = handoverText(issueworkflow.OutcomeRejected)

	checks := LatestGates(rows, handoverKindsFixture)
	if len(checks) != 1 {
		t.Fatalf("LatestGates returned %d checks, want only the gate", len(checks))
	}
	if got := checks[0]; got.Step != "review" || got.Task != "check" || got.Result != HandoverResultPass {
		t.Fatalf("latest round not taken: %+v", got)
	}
}

func TestHandoverGateResults(t *testing.T) {
	cases := map[string]string{
		issueworkflow.OutcomeApproved: HandoverResultPass,
		issueworkflow.OutcomeWaived:   HandoverResultPass,
		issueworkflow.OutcomeRejected: HandoverResultFail,
		issueworkflow.OutcomeBlocked:  HandoverResultBlocked,
		"":                            HandoverResultPending,
	}
	for outcome, want := range cases {
		if got := gateResult(outcome); got != want {
			t.Errorf("gateResult(%q) = %q, want %q", outcome, got, want)
		}
	}
}

func TestHandoverPerformersFromWorkSubIssues(t *testing.T) {
	rows := []db.Issue{
		taskRow("draft", "write", 2, "agent", handoverAgentB),
		taskRow("draft", "write", 1, "agent", handoverAgentB), // same agent, same step: listed once
		taskRow("draft", "write", 1, "agent", handoverAgentA),
		taskRow("review", "check", 1, "agent", handoverAgentA), // a gate, not a performer
	}
	got := handoverPerformers(rows, handoverKindsFixture)
	want := []HandoverActor{
		{Type: "agent", ID: handoverAgentB, Step: "draft"},
		{Type: "agent", ID: handoverAgentA, Step: "draft"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("performers = %+v, want %+v", got, want)
	}
}

func TestHandoverRulesStatus(t *testing.T) {
	reg := loadTestRegister(t)
	cases := []struct {
		name string
		cit  RowCitation
		want string
	}{
		{"current when the cited version is the one that changed the row", RowCitation{Code: "TST-012", Version: "1.0.0"}, HandoverRuleCurrent},
		{"changed when the row changed after the cited version", RowCitation{Code: "TST-002", Version: "1.0.0"}, HandoverRuleChanged},
		{"withdrawn when the row is withdrawn", RowCitation{Code: "TST-013", Version: "1.1.0"}, HandoverRuleWithdrawn},
		{"unknown when the citation names no version", RowCitation{Code: "TST-012"}, HandoverRuleUnknown},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := handoverRuleOf(reg, c.cit)
			if got.Status != c.want {
				t.Fatalf("status = %q, want %q (rule %+v)", got.Status, c.want, got)
			}
			if got.Regulation != reg.ID || got.Code != c.cit.Code || got.CitedVersion != c.cit.Version {
				t.Fatalf("rule identity lost: %+v", got)
			}
		})
	}
}

func TestHandoverTruncatedAt300(t *testing.T) {
	rows := make([]db.Issue, handoverMaxTasks+1)
	kept, truncated := handoverWindow(rows)
	if !truncated || len(kept) != handoverMaxTasks {
		t.Fatalf("window = %d rows, truncated %v; want %d and true", len(kept), truncated, handoverMaxTasks)
	}
	kept, truncated = handoverWindow(rows[:handoverMaxTasks])
	if truncated || len(kept) != handoverMaxTasks {
		t.Fatalf("exactly %d rows must not be truncated: got %d, %v", handoverMaxTasks, len(kept), truncated)
	}
}

func TestHandoverDurableIsNullUntilSectionEleven(t *testing.T) {
	raw, err := json.Marshal(Handover{Format: HandoverFormat, Rules: []HandoverRule{}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"durable":null`) {
		t.Fatalf("durable must be null: %s", raw)
	}
	if !strings.Contains(string(raw), `"format":"delegora-handover/1"`) {
		t.Fatalf("format missing: %s", raw)
	}
}

// handoverFixture is a request in a workspace with one member who holds a sign-off credential.
type handoverFixture struct {
	principalFixture
	pool   *pgxpool.Pool
	ws     pgtype.UUID
	owner  pgtype.UUID
	member pgtype.UUID
}

func newHandoverFixture(t *testing.T) handoverFixture {
	t.Helper()
	f, owner := newPrincipalFixture(t)
	return handoverFixture{
		principalFixture: f,
		pool:             newResolveOriginatorPool(t),
		ws:               handoverUUID(t, f.WorkspaceID),
		owner:            handoverUUID(t, owner),
		member:           handoverUUID(t, f.member(t, "handover member")),
	}
}

// holdCredential gives the member a confirmed credential of the kind, confirmed an hour before the test runs.
func (f handoverFixture) holdCredential(t *testing.T, kind string) {
	t.Helper()
	svc := &MemberCredentialService{Queries: f.q, TxStarter: f.pool}
	now := time.Now().Add(-time.Hour)
	cred, err := svc.Declare(context.Background(), f.ws, f.member, CredentialDeclaration{Kind: kind, Number: "TST-001", Issuer: "TST issuer"}, now)
	if err != nil {
		t.Fatalf("Declare: %v", err)
	}
	if _, err := svc.Confirm(context.Background(), f.ws, cred.ID, GovernanceActor{Type: GovernanceActorMember, ID: f.owner}, now); err != nil {
		t.Fatalf("Confirm: %v", err)
	}
}

func (f handoverFixture) flags(on bool) *featureflag.Service {
	p := featureflag.NewStaticProvider()
	p.Set(featureflags.ProfessionPacks, featureflag.Rule{Default: on})
	return featureflag.NewService(p)
}

// tracedQueries returns queries on a pool that counts SELECT statements, for the read budget.
func tracedQueries(t *testing.T) (*db.Queries, *gateReadTrace) {
	t.Helper()
	shared, err := openSharedTestPool()
	if err != nil {
		t.Skip(err)
	}
	tr := &gateReadTrace{}
	config := shared.Config()
	config.ConnConfig.Tracer = tr
	pool, err := pgxpool.NewWithConfig(context.Background(), config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return db.New(pool), tr
}

// signedRequest makes a request that a credentialed member has moved into done, with one comment on it.
// The sign-off is recorded the way the handler records it; the move runs with the member as the actor.
func (f handoverFixture) signedRequest(t *testing.T, comment string) db.Issue {
	t.Helper()
	ctx := context.Background()
	issueID := f.Issue(t, "Handover sample")
	f.Comment(t, issueID, comment)
	id := handoverUUID(t, issueID)
	f.holdCredential(t, "tax_agent")

	tx, err := f.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	if _, err := tx.Exec(ctx, `SELECT set_config('multica.actor_type', 'member', true), set_config('multica.actor_id', $1, true), set_config('multica.task_id', '', true)`, util.UUIDToString(f.member)); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `UPDATE issue SET status = 'done' WHERE id = $1`, id); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := NewGovernanceLog().Record(ctx, f.q, GovernanceEvent{
		WorkspaceID: f.ws,
		Kind:        GovernanceKindSignoff,
		ActorType:   GovernanceActorMember,
		ActorID:     f.member,
		SubjectType: "issue",
		SubjectID:   id,
		Summary:     "Work completed with a credentialed sign-off",
		Details:     map[string]any{"credential_kind": "tax_agent", "credential_id": "00000000-0000-0000-0000-0000000000ff"},
	}); err != nil {
		t.Fatal(err)
	}
	issue, err := f.q.GetIssue(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	return issue
}

func TestHandoverNotApplicableWithoutFlowOrSignoff(t *testing.T) {
	f := newHandoverFixture(t)
	q, _ := tracedQueries(t)
	ctx := context.Background()
	issue, err := f.q.GetIssue(ctx, handoverUUID(t, f.Issue(t, "Plain request")))
	if err != nil {
		t.Fatal(err)
	}
	svc := &HandoverService{Queries: q, Flags: f.flags(true)}
	if _, err := svc.Build(ctx, issue); !errors.Is(err, ErrHandoverNotApplicable) {
		t.Fatalf("Build = %v, want ErrHandoverNotApplicable", err)
	}
}

func TestHandoverNoSheetWhenFlagOff(t *testing.T) {
	f := newHandoverFixture(t)
	q, _ := tracedQueries(t)
	issue := f.signedRequest(t, "Checked by hand.")
	svc := &HandoverService{Queries: q, Flags: f.flags(false)}
	if _, err := svc.Build(context.Background(), issue); !errors.Is(err, ErrHandoverNotApplicable) {
		t.Fatalf("Build with the flag off = %v, want ErrHandoverNotApplicable", err)
	}
}

func TestHandoverSignoffNamesTheSignerAndKind(t *testing.T) {
	f := newHandoverFixture(t)
	q, _ := tracedQueries(t)
	issue := f.signedRequest(t, "Checked by hand.")
	svc := &HandoverService{Queries: q, Flags: f.flags(true), Now: time.Now}
	sheet, err := svc.Build(context.Background(), issue)
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	if sheet.Signoff == nil {
		t.Fatal("signoff is null for a signed request")
	}
	if sheet.Signoff.Name != "handover member" || sheet.Signoff.CredentialKind != "tax_agent" || sheet.Signoff.SignedAt.IsZero() {
		t.Fatalf("signoff = %+v", sheet.Signoff)
	}
	if sheet.State != HandoverStateCompleted || sheet.Work.DoneAt == nil {
		t.Fatalf("a done request must read as completed: state %q, done_at %v", sheet.State, sheet.Work.DoneAt)
	}
}

func TestHandoverNeverCarriesCommentOrCredentialNumber(t *testing.T) {
	f := newHandoverFixture(t)
	q, _ := tracedQueries(t)
	const marker = "MARK-COMMENT-7731"
	issue := f.signedRequest(t, "Private note "+marker)
	svc := &HandoverService{Queries: q, Flags: f.flags(true)}
	sheet, err := svc.Build(context.Background(), issue)
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	raw, err := json.Marshal(sheet)
	if err != nil {
		t.Fatal(err)
	}
	for _, banned := range []string{marker, `"number"`, `"issuer"`, `"content"`} {
		if strings.Contains(string(raw), banned) {
			t.Fatalf("sheet carries %s: %s", banned, raw)
		}
	}
}

func TestHandoverQueryBudget(t *testing.T) {
	const budget = 10
	f := newHandoverFixture(t)
	q, tr := tracedQueries(t)
	issue := f.signedRequest(t, "Checked by hand.")
	svc := &HandoverService{Queries: q, Flags: f.flags(true)}
	before := tr.selects.Load()
	if _, err := svc.Build(context.Background(), issue); err != nil {
		t.Fatalf("Build: %v", err)
	}
	if n := tr.selects.Load() - before; n > budget {
		t.Fatalf("Build issued %d SELECT queries, exceeds budget %d", n, budget)
	}
}
