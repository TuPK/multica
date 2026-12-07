package service

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/TuPK/multica/server/internal/events"
	"github.com/TuPK/multica/server/internal/featureflags"
	"github.com/TuPK/multica/server/internal/testutil"
	"github.com/TuPK/multica/server/internal/util"
	"github.com/TuPK/multica/server/pkg/featureflag"
)

// The register these tests watch is a fixture: its codes are TST-*, its values are not legal values (P11).
const regWatchName = "tst_register"

// regWatchRegisters returns a register at the given version. TST-001 holds `amount` from `from` and last changed in
// `changedIn`; TST-012 is a second row that never changes.
func regWatchRegisters(t *testing.T, version string, amount int, changedIn, from string) func() map[string]Regulation {
	t.Helper()
	today := time.Now().Format("2006-01-02")
	raw := fmt.Sprintf(`{%q: {"version": %q, "as_of": %q, "jurisdiction": "TST", "domain": "tst_domain", "rows": [
	  {"id": "TST-001", "topic": "threshold", "key": "tst_limit", "text": "Limit one.",
	   "value": {"type": "money", "amount": %d, "unit": "TST"}, "basis": [{"doc": "Test doc", "url": "https://example.test/a"}],
	   "effective_from": %q, "checked_at": %q, "changed_in": %q, "status": "active"},
	  {"id": "TST-012", "topic": "rate", "text": "Rate twelve.", "value": {"type": "percent", "amount": 5},
	   "basis": [{"doc": "Test doc", "url": "https://example.test/b"}],
	   "effective_from": "2026-01-01", "checked_at": %q, "changed_in": "1.0.0", "status": "active"}
	]}}`, regWatchName, version, today, amount, from, today, changedIn, today)
	regs, err := LoadRegulations([]byte(raw))
	if err != nil {
		t.Fatalf("LoadRegulations: %v", err)
	}
	return func() map[string]Regulation { return regs }
}

type regWatchFixture struct {
	principalFixture
	pool  *pgxpool.Pool
	ws    pgtype.UUID
	squad string
	agent string
}

// newRegWatchFixture builds a workspace with one squad of the template "tst_squad", led by an agent, and the workspace
// row for the register at version `have`.
func newRegWatchFixture(t *testing.T, have string) regWatchFixture {
	t.Helper()
	f, _ := newPrincipalFixture(t)
	pool := newResolveOriginatorPool(t)
	runtime := f.Runtime(t, "regwatch runtime", testutil.Cols{"provider": "codex"})
	agent := f.Agent(t, "regwatch leader", runtime)
	squad := f.Squad(t, "regwatch squad", agent, testutil.Cols{"template_key": "tst_squad"})
	f.InsertNoID(t, "workspace_regulation", testutil.Cols{
		"workspace_id": f.WorkspaceID, "regulation_id": regWatchName, "version": have,
	}, "workspace_id = $1 AND regulation_id = $2", f.WorkspaceID, regWatchName)
	return regWatchFixture{principalFixture: f, pool: pool, ws: regWatchUUID(t, f.WorkspaceID), squad: squad, agent: agent}
}

func regWatchUUID(t *testing.T, s string) pgtype.UUID {
	t.Helper()
	u, err := util.ParseUUID(s)
	if err != nil {
		t.Fatalf("parse %q: %v", s, err)
	}
	return u
}

// watch builds the job's service over this fixture, with the flag on or off and the given registers.
func (f regWatchFixture) watch(flagOn bool, registers func() map[string]Regulation) *RegulationWatch {
	provider := featureflag.NewStaticProvider()
	provider.Set(featureflags.ProfessionPacks, featureflag.Rule{Default: flagOn})
	return &RegulationWatch{
		Queries:      f.q,
		TxStarter:    f.pool,
		Issues:       &IssueService{Queries: f.q, TxStarter: f.pool, Bus: events.New(), TaskService: NewTaskService(f.q, f.pool, nil, events.New())},
		Flags:        featureflag.NewService(provider),
		Registers:    registers,
		Requirements: func() map[string][]string { return map[string][]string{"tst_squad": {regWatchName}} },
	}
}

// versionOf reads the version the workspace has recorded for the register.
func (f regWatchFixture) versionOf(t *testing.T) string {
	t.Helper()
	var v string
	if err := f.pool.QueryRow(context.Background(),
		`SELECT version FROM workspace_regulation WHERE workspace_id = $1 AND regulation_id = $2`, f.WorkspaceID, regWatchName).Scan(&v); err != nil {
		t.Fatalf("read recorded version: %v", err)
	}
	return v
}

// systemNotes returns the system comments the watch left on an issue.
func (f regWatchFixture) systemNotes(t *testing.T, issue string) []string {
	t.Helper()
	rows, err := f.pool.Query(context.Background(),
		`SELECT content FROM comment WHERE issue_id = $1 AND author_type = 'system' AND deleted_at IS NULL ORDER BY created_at`, issue)
	if err != nil {
		t.Fatalf("read system comments: %v", err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var c string
		if err := rows.Scan(&c); err != nil {
			t.Fatalf("scan comment: %v", err)
		}
		out = append(out, c)
	}
	return out
}

func (f regWatchFixture) governanceCount(t *testing.T, kind string) int {
	t.Helper()
	return f.Count(t, `SELECT count(*) FROM governance_event WHERE workspace_id = $1 AND kind = $2`, f.WorkspaceID, kind)
}

// citing opens an issue in the given status and assignee, with one comment that cites the code.
func (f regWatchFixture) citing(t *testing.T, title, status string, cols testutil.Cols, code string) string {
	t.Helper()
	issue := f.Issue(t, title, regWatchCols(testutil.Cols{"status": status, "assignee_type": "squad", "assignee_id": f.squad}, cols))
	f.Comment(t, issue, "Căn cứ "+code+" theo sổ.")
	return issue
}

func regWatchCols(a, b testutil.Cols) testutil.Cols {
	out := testutil.Cols{}
	for k, v := range a {
		out[k] = v
	}
	for k, v := range b {
		out[k] = v
	}
	return out
}

func TestEnsureInstalledNoImpact(t *testing.T) {
	f := newRegWatchFixture(t, "1.0.0")
	f.Exec(t, `DELETE FROM workspace_regulation WHERE workspace_id = $1`, f.WorkspaceID)
	issue := f.citing(t, "old work", "todo", nil, "TST-001")
	ctx := context.Background()
	watch := f.watch(true, regWatchRegisters(t, "1.1.0", 200, "1.1.0", "2026-01-01"))

	if err := watch.EnsureInstalled(ctx, f.ws); err != nil {
		t.Fatalf("EnsureInstalled: %v", err)
	}
	if got := f.versionOf(t); got != "1.1.0" {
		t.Fatalf("recorded version = %s, want the current 1.1.0", got)
	}
	if notes := f.systemNotes(t, issue); len(notes) != 0 {
		t.Fatalf("installing a squad must not flag work, got notes %q", notes)
	}
	if n := f.governanceCount(t, GovernanceKindRegulationInstalled); n != 1 {
		t.Fatalf("regulation_installed events = %d, want 1", n)
	}
}

func TestRegulationJobSkipsAVersion(t *testing.T) {
	f := newRegWatchFixture(t, "1.0.0")
	issue := f.citing(t, "work on TST-001", "todo", nil, "TST-001")
	// The register went 1.0.0 -> 1.1.0 -> 1.2.0 while the workspace was away. The change of 1.1.0 is still reported.
	watch := f.watch(true, regWatchRegisters(t, "1.2.0", 200, "1.1.0", "2026-01-01"))

	if err := watch.Tick(context.Background(), time.Now()); err != nil {
		t.Fatalf("Tick: %v", err)
	}
	if notes := f.systemNotes(t, issue); len(notes) != 1 {
		t.Fatalf("notes = %q, want the change of 1.1.0 reported once", notes)
	}
	if got := f.versionOf(t); got != "1.2.0" {
		t.Fatalf("recorded version = %s, want 1.2.0", got)
	}
}

func TestOpenIssueGetsSystemComment(t *testing.T) {
	f := newRegWatchFixture(t, "1.0.0")
	issue := f.citing(t, "open work", "in_progress", testutil.Cols{"assignee_type": "agent", "assignee_id": f.agent}, "TST-001")
	watch := f.watch(true, regWatchRegisters(t, "1.1.0", 200, "1.1.0", "2026-01-01"))

	if err := watch.Tick(context.Background(), time.Now()); err != nil {
		t.Fatalf("Tick: %v", err)
	}
	notes := f.systemNotes(t, issue)
	if len(notes) != 1 {
		t.Fatalf("notes = %q, want one", notes)
	}
	note := notes[0]
	for _, want := range []string{"TST-001", "200 TST", "Hiệu lực từ 2026-01-01", "[@regwatch leader](mention://agent/" + f.agent + ")"} {
		if !strings.Contains(note, want) {
			t.Errorf("note lacks %q:\n%s", want, note)
		}
	}
	var status string
	if err := f.pool.QueryRow(context.Background(), `SELECT status FROM issue WHERE id = $1`, issue).Scan(&status); err != nil {
		t.Fatalf("read status: %v", err)
	}
	if status != "in_progress" {
		t.Fatalf("status = %s, a note must not change the status", status)
	}
}

func TestDoneIssueAfterEffectiveDateGetsReviewIssue(t *testing.T) {
	f := newRegWatchFixture(t, "1.0.0")
	done := f.citing(t, "finished work", "done", testutil.Cols{"done_at": testutil.Raw("now() - interval '1 day'")}, "TST-001")
	// The new row held from three days ago, so the work done yesterday used it.
	from := time.Now().AddDate(0, 0, -3).Format("2006-01-02")
	watch := f.watch(true, regWatchRegisters(t, "1.1.0", 200, "1.1.0", from))

	if err := watch.Tick(context.Background(), time.Now()); err != nil {
		t.Fatalf("Tick: %v", err)
	}
	if notes := f.systemNotes(t, done); len(notes) != 0 {
		t.Fatalf("a finished issue gets a review, not a note: %q", notes)
	}
	reviews := f.Count(t, `SELECT count(*) FROM issue WHERE workspace_id = $1 AND title LIKE 'Soát lại % theo sổ tst_register v1.1.0' AND assignee_type = 'squad' AND assignee_id = $2`, f.WorkspaceID, f.squad)
	if reviews != 1 {
		t.Fatalf("review issues = %d, want 1 assigned to the squad", reviews)
	}
	var status string
	if err := f.pool.QueryRow(context.Background(), `SELECT status FROM issue WHERE id = $1`, done).Scan(&status); err != nil {
		t.Fatalf("read status: %v", err)
	}
	if status != "done" {
		t.Fatalf("status = %s, the finished issue keeps its status", status)
	}
}

func TestDoneIssueBeforeEffectiveDateUntouched(t *testing.T) {
	f := newRegWatchFixture(t, "1.0.0")
	done := f.citing(t, "earlier work", "done", testutil.Cols{"done_at": testutil.Raw("now() - interval '3 days'")}, "TST-001")
	// The new row takes effect tomorrow: the work was finished under the old rule.
	from := time.Now().AddDate(0, 0, 1).Format("2006-01-02")
	watch := f.watch(true, regWatchRegisters(t, "1.1.0", 200, "1.1.0", from))

	if err := watch.Tick(context.Background(), time.Now()); err != nil {
		t.Fatalf("Tick: %v", err)
	}
	if notes := f.systemNotes(t, done); len(notes) != 0 {
		t.Fatalf("notes = %q, want none", notes)
	}
	if n := f.Count(t, `SELECT count(*) FROM issue WHERE workspace_id = $1 AND title LIKE 'Soát lại %'`, f.WorkspaceID); n != 0 {
		t.Fatalf("review issues = %d, want none", n)
	}
}

func TestReviewIssueCapFifty(t *testing.T) {
	f := newRegWatchFixture(t, "1.0.0")
	for i := 0; i < regulationReviewCap+1; i++ {
		f.citing(t, fmt.Sprintf("finished %d", i), "done", testutil.Cols{"done_at": testutil.Raw("now() - interval '1 day'")}, "TST-001")
	}
	from := time.Now().AddDate(0, 0, -3).Format("2006-01-02")
	watch := f.watch(true, regWatchRegisters(t, "1.1.0", 200, "1.1.0", from))

	if err := watch.Tick(context.Background(), time.Now()); err != nil {
		t.Fatalf("Tick: %v", err)
	}
	reviews := f.Count(t, `SELECT count(*) FROM issue WHERE workspace_id = $1 AND title LIKE 'Soát lại % theo sổ tst_register v1.1.0'`, f.WorkspaceID)
	listed := f.Count(t, `SELECT count(*) FROM issue WHERE workspace_id = $1 AND title = 'Soát lại theo sổ tst_register v1.1.0: 1 việc khác'`, f.WorkspaceID)
	if reviews != regulationReviewCap || listed != 1 {
		t.Fatalf("reviews = %d, listing = %d; want %d reviews and one listing for the rest", reviews, listed, regulationReviewCap)
	}
}

func TestImpactMatchesWholeCode(t *testing.T) {
	f := newRegWatchFixture(t, "1.0.0")
	near := f.Issue(t, "near miss", testutil.Cols{"status": "todo"})
	f.Comment(t, near, "Căn cứ TST-0011 và TST-0012 theo sổ.")
	exact := f.Issue(t, "exact", testutil.Cols{"status": "todo"})
	f.Comment(t, exact, "Căn cứ TST-001.")
	watch := f.watch(true, regWatchRegisters(t, "1.1.0", 200, "1.1.0", "2026-01-01"))

	if err := watch.Tick(context.Background(), time.Now()); err != nil {
		t.Fatalf("Tick: %v", err)
	}
	if notes := f.systemNotes(t, near); len(notes) != 0 {
		t.Fatalf("TST-0011 must not cite TST-001: %q", notes)
	}
	if notes := f.systemNotes(t, exact); len(notes) != 1 {
		t.Fatalf("TST-001 is cited: notes = %q", notes)
	}
}

func TestImpactOnlyLast180Days(t *testing.T) {
	f := newRegWatchFixture(t, "1.0.0")
	old := f.Issue(t, "old comment", testutil.Cols{"status": "todo"})
	f.Comment(t, old, "Căn cứ TST-001.", testutil.Cols{"created_at": testutil.Raw("now() - interval '200 days'")})
	recent := f.Issue(t, "recent comment", testutil.Cols{"status": "todo"})
	f.Comment(t, recent, "Căn cứ TST-001.")
	watch := f.watch(true, regWatchRegisters(t, "1.1.0", 200, "1.1.0", "2026-01-01"))

	if err := watch.Tick(context.Background(), time.Now()); err != nil {
		t.Fatalf("Tick: %v", err)
	}
	if notes := f.systemNotes(t, old); len(notes) != 0 {
		t.Fatalf("a comment older than 180 days is not read: %q", notes)
	}
	if notes := f.systemNotes(t, recent); len(notes) != 1 {
		t.Fatalf("a recent comment is read: notes = %q", notes)
	}
}

func TestGovernanceEventsWritten(t *testing.T) {
	f := newRegWatchFixture(t, "1.0.0")
	f.citing(t, "open work", "todo", nil, "TST-001")
	watch := f.watch(true, regWatchRegisters(t, "1.1.0", 200, "1.1.0", "2026-01-01"))

	if err := watch.Tick(context.Background(), time.Now()); err != nil {
		t.Fatalf("Tick: %v", err)
	}
	for _, kind := range []string{GovernanceKindRegulationUpdated, GovernanceKindRegulationImpact} {
		if n := f.governanceCount(t, kind); n != 1 {
			t.Errorf("%s events = %d, want 1", kind, n)
		}
	}
}

func TestNothingWhenFlagOff(t *testing.T) {
	f := newRegWatchFixture(t, "1.0.0")
	issue := f.citing(t, "open work", "todo", nil, "TST-001")
	watch := f.watch(false, regWatchRegisters(t, "1.1.0", 200, "1.1.0", "2026-01-01"))

	if err := watch.Tick(context.Background(), time.Now()); err != nil {
		t.Fatalf("Tick: %v", err)
	}
	if err := watch.EnsureInstalled(context.Background(), f.ws); err != nil {
		t.Fatalf("EnsureInstalled: %v", err)
	}
	if notes := f.systemNotes(t, issue); len(notes) != 0 {
		t.Fatalf("flag off: notes = %q", notes)
	}
	if got := f.versionOf(t); got != "1.0.0" {
		t.Fatalf("flag off: recorded version = %s, want 1.0.0", got)
	}
	if n := f.governanceCount(t, GovernanceKindRegulationUpdated); n != 0 {
		t.Fatalf("flag off: governance events = %d", n)
	}
}

func TestTickIdempotent(t *testing.T) {
	f := newRegWatchFixture(t, "1.0.0")
	issue := f.citing(t, "open work", "todo", nil, "TST-001")
	watch := f.watch(true, regWatchRegisters(t, "1.1.0", 200, "1.1.0", "2026-01-01"))
	ctx := context.Background()

	if err := watch.Tick(ctx, time.Now()); err != nil {
		t.Fatalf("first Tick: %v", err)
	}
	notes := len(f.systemNotes(t, issue))
	events := f.governanceCount(t, GovernanceKindRegulationUpdated)
	if err := watch.Tick(ctx, time.Now()); err != nil {
		t.Fatalf("second Tick: %v", err)
	}
	if got := len(f.systemNotes(t, issue)); got != notes || notes != 1 {
		t.Fatalf("notes after second tick = %d, want %d", got, notes)
	}
	if got := f.governanceCount(t, GovernanceKindRegulationUpdated); got != events {
		t.Fatalf("governance events after second tick = %d, want %d", got, events)
	}
}
