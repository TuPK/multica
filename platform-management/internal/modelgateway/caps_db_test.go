package modelgateway

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/TuPK/multica/platform-management/audit"
)

// Database tests for platform_model_cap. They use the dedicated test database, and they
// clear the table before and after, because a cap row without a workspace is shared by all.

func clearCaps(t *testing.T, f *dbFixture) {
	t.Helper()
	ctx := context.Background()
	if _, err := f.pool.Exec(ctx, `DELETE FROM platform_model_cap`); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = f.pool.Exec(context.Background(), `DELETE FROM platform_model_cap`) })
}

func staffEntry(old *int64) audit.Entry {
	return audit.Entry{ActorType: audit.ActorStaff, ActorID: "", ActorLabel: "staff@example.test", Action: audit.ActionModelCapChanged, TargetType: "model_cap", TargetID: CapKindGlobalDaily}
}

func TestPgCapStoreReadsTheSettings(t *testing.T) {
	f := newDBFixture(t)
	clearCaps(t, f)
	ctx := context.Background()
	store := NewPgCapStore(f.pool)

	got, err := store.Caps(ctx, f.ws)
	if err != nil || got.Configured() {
		t.Fatalf("with no rows: %+v, %v; want not configured", got, err)
	}

	for _, in := range []SetCap{
		{Kind: CapKindGlobalDaily, CapMicroUSD: 10_000_000},
		{Kind: CapKindWorkspaceDefault, CapMicroUSD: 2_500_000},
	} {
		if err := store.Set(ctx, in, staffEntry); err != nil {
			t.Fatal(err)
		}
	}
	got, err = store.Caps(ctx, f.ws)
	if err != nil || got != (Caps{WorkspaceMonthlyUSD: 2.5, GlobalDailyUSD: 10}) {
		t.Fatalf("with the default: %+v, %v", got, err)
	}

	// An override of one workspace wins for that workspace only.
	if err := store.Set(ctx, SetCap{Kind: CapKindWorkspace, WorkspaceID: f.ws, CapMicroUSD: 7_000_000}, staffEntry); err != nil {
		t.Fatal(err)
	}
	got, _ = store.Caps(ctx, f.ws)
	if got.WorkspaceMonthlyUSD != 7 {
		t.Fatalf("override = %v, want 7", got.WorkspaceMonthlyUSD)
	}
	other, _ := store.Caps(ctx, wsB)
	if other.WorkspaceMonthlyUSD != 2.5 {
		t.Fatalf("another workspace = %v, want the default 2.5", other.WorkspaceMonthlyUSD)
	}

	// Setting again replaces the value; it does not add a row.
	if err := store.Set(ctx, SetCap{Kind: CapKindGlobalDaily, CapMicroUSD: 11_000_000}, staffEntry); err != nil {
		t.Fatal(err)
	}
	rows, err := store.List(ctx)
	if err != nil || len(rows) != 3 {
		t.Fatalf("List = %+v, %v; want 3 rows", rows, err)
	}
}

func TestPgCapStoreSetPassesTheOldValueToTheAuditEntry(t *testing.T) {
	f := newDBFixture(t)
	clearCaps(t, f)
	ctx := context.Background()
	store := NewPgCapStore(f.pool)
	var seen []*int64
	record := func(old *int64) audit.Entry { seen = append(seen, old); return staffEntry(old) }
	if err := store.Set(ctx, SetCap{Kind: CapKindGlobalDaily, CapMicroUSD: 5}, record); err != nil {
		t.Fatal(err)
	}
	if err := store.Set(ctx, SetCap{Kind: CapKindGlobalDaily, CapMicroUSD: 6}, record); err != nil {
		t.Fatal(err)
	}
	if len(seen) != 2 || seen[0] != nil || seen[1] == nil || *seen[1] != 5 {
		t.Fatalf("old values = %v, want nil then 5", seen)
	}
}

func TestPgCapStoreSetWritesTheAuditRowInTheSameTransaction(t *testing.T) {
	f := newDBFixture(t)
	clearCaps(t, f)
	ctx := context.Background()
	store := NewPgCapStore(f.pool)
	marker := "cap-test-" + f.ws
	entry := func(*int64) audit.Entry {
		e := staffEntry(nil)
		e.TargetLabel = marker
		return e
	}
	t.Cleanup(func() {
		_, _ = f.pool.Exec(context.Background(), `DELETE FROM audit_event WHERE target_label = $1`, marker)
	})

	if err := store.Set(ctx, SetCap{Kind: CapKindGlobalDaily, CapMicroUSD: 9}, entry); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := f.pool.QueryRow(ctx, `SELECT count(*) FROM audit_event WHERE target_label = $1 AND action = $2`, marker, audit.ActionModelCapChanged).Scan(&n); err != nil || n != 1 {
		t.Fatalf("audit rows = %d, %v; want 1", n, err)
	}

	// An entry the audit writer refuses undoes the cap: no success is recorded.
	bad := func(*int64) audit.Entry { return audit.Entry{} }
	if err := store.Set(ctx, SetCap{Kind: CapKindGlobalDaily, CapMicroUSD: 99}, bad); err == nil {
		t.Fatal("Set succeeded although the audit entry was refused")
	}
	rows, _ := store.List(ctx)
	if len(rows) != 1 || rows[0].CapMicroUSD != 9 {
		t.Fatalf("after the failed audit: %+v, want the cap to stay 9", rows)
	}
}

func TestPgCapStoreRefusesWhatTheTableWouldNotHold(t *testing.T) {
	f := newDBFixture(t)
	clearCaps(t, f)
	store := NewPgCapStore(f.pool)
	ctx := context.Background()
	for name, in := range map[string]SetCap{
		"zero cap":                  {Kind: CapKindGlobalDaily, CapMicroUSD: 0},
		"negative cap":              {Kind: CapKindGlobalDaily, CapMicroUSD: -1},
		"unknown kind":              {Kind: "weekly", CapMicroUSD: 1},
		"override without a space":  {Kind: CapKindWorkspace, CapMicroUSD: 1},
		"global with a workspace":   {Kind: CapKindGlobalDaily, WorkspaceID: f.ws, CapMicroUSD: 1},
		"workspace that is no uuid": {Kind: CapKindWorkspace, WorkspaceID: "not-a-uuid", CapMicroUSD: 1},
	} {
		if err := store.Set(ctx, in, staffEntry); err == nil {
			t.Errorf("%s: Set succeeded", name)
		}
	}
	if rows, _ := store.List(ctx); len(rows) != 0 {
		t.Fatalf("a refused Set left rows: %+v", rows)
	}
}

func TestGatewayReadsTheCapTable(t *testing.T) {
	f := newDBFixture(t)
	clearCaps(t, f)
	ctx := context.Background()
	up := httptest.NewServer(http.HandlerFunc(sseUpstream))
	t.Cleanup(up.Close)
	tok, err := f.fleet.IssueToken(ctx, f.node, time.Now().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	store := NewPgCapStore(f.pool)
	// The table is read on every call here: the cache is left out.
	g, err := New(Deps{
		Verifier: f.fleet, Store: NewPgStore(f.pool), Caps: store,
		Config: Config{UpstreamURL: up.URL, UpstreamKey: fakeKey, Prices: testPrices},
	})
	if err != nil {
		t.Fatal(err)
	}
	gw := httptest.NewServer(g)
	t.Cleanup(gw.Close)
	call := func() (int, string) {
		req, _ := http.NewRequest(http.MethodPost, gw.URL+"/gateway/anthropic/v1/messages", strings.NewReader(requestBody))
		req.Header.Set("x-api-key", tok)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return resp.StatusCode, readAll(t, resp)
	}

	if code, body := call(); code != http.StatusPaymentRequired || !strings.Contains(body, CapReachedMessage) {
		t.Fatalf("with no row: %d %s, want 402", code, body)
	}
	if err := store.Set(ctx, SetCap{Kind: CapKindGlobalDaily, CapMicroUSD: 10_000_000}, staffEntry); err != nil {
		t.Fatal(err)
	}
	if code, _ := call(); code != http.StatusPaymentRequired {
		t.Fatalf("with only the global row: %d, want 402", code)
	}
	if err := store.Set(ctx, SetCap{Kind: CapKindWorkspaceDefault, CapMicroUSD: 1_000_000}, staffEntry); err != nil {
		t.Fatal(err)
	}
	if code, body := call(); code != http.StatusOK {
		t.Fatalf("with both rows: %d %s, want 200", code, body)
	}
}
