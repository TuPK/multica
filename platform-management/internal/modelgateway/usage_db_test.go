package modelgateway

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/TuPK/multica/platform-management/internal/fleet"
	"github.com/TuPK/multica/platform-management/internal/testdb"
)

// Database tests: skipped unless PLATFORM_TEST_DATABASE_URL names a *_test database.

type dbFixture struct {
	pool          *pgxpool.Pool
	ws, node      string
	owner         string
	fleet         *fleet.Store
	cleanupNodeID string
}

func newDBFixture(t *testing.T) *dbFixture {
	t.Helper()
	pool := testdb.Open(t)
	ctx := context.Background()
	f := &dbFixture{pool: pool, fleet: fleet.NewStore(pool)}
	if err := pool.QueryRow(ctx, `INSERT INTO "user" (name, email) VALUES ('gateway test', 'gateway-'||gen_random_uuid()||'@example.test') RETURNING id::text`).Scan(&f.owner); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO workspace (name, slug, issue_prefix) VALUES ('gateway test', 'gw-'||substr(gen_random_uuid()::text,1,8), 'GW') RETURNING id::text`).Scan(&f.ws); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO member (workspace_id, user_id, role) VALUES ($1, $2, 'owner')`, f.ws, f.owner); err != nil {
		t.Fatal(err)
	}
	id, _ := fleet.NewInstanceID()
	n, _, err := f.fleet.CreateNode(ctx, f.ws, f.owner, id, "")
	if err != nil {
		t.Fatal(err)
	}
	f.node = n.ID
	t.Cleanup(func() {
		c := context.Background()
		_, _ = pool.Exec(c, `DELETE FROM platform_model_usage WHERE workspace_id = $1`, f.ws)
		_ = f.fleet.DeleteNode(c, f.node)
		_, _ = pool.Exec(c, `DELETE FROM member WHERE workspace_id = $1`, f.ws)
		_, _ = pool.Exec(c, `DELETE FROM workspace WHERE id = $1`, f.ws)
		_, _ = pool.Exec(c, `DELETE FROM "user" WHERE id = $1`, f.owner)
	})
	return f
}

func (f *dbFixture) gateway(t *testing.T, upstreamURL string, caps Caps) *httptest.Server {
	t.Helper()
	g, err := New(Deps{
		Verifier: f.fleet, Store: NewPgStore(f.pool), Caps: staticCaps(caps),
		Config: Config{UpstreamURL: upstreamURL, UpstreamKey: fakeKey, Prices: testPrices},
	})
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.Handle(Pattern, g)
	s := httptest.NewServer(mux)
	t.Cleanup(s.Close)
	return s
}

func TestPgStoreSumsAndTheRowHasNoContentColumns(t *testing.T) {
	f := newDBFixture(t)
	ctx := context.Background()
	tok, err := f.fleet.IssueToken(ctx, f.node, time.Now().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	up := httptest.NewServer(http.HandlerFunc(sseUpstream))
	t.Cleanup(up.Close)
	gw := f.gateway(t, up.URL, Caps{WorkspaceMonthlyUSD: 1, GlobalDailyUSD: 1_000_000})

	for range 2 {
		req, _ := http.NewRequest(http.MethodPost, gw.URL+"/gateway/anthropic/v1/messages", strings.NewReader(requestBody))
		req.Header.Set("x-api-key", tok)
		resp, err := http.DefaultClient.Do(req)
		if err != nil || resp.StatusCode != http.StatusOK {
			t.Fatalf("call: %v %v", resp, err)
		}
		readAll(t, resp)
	}

	var requests, in, out, cr, cw, cost int64
	err = f.pool.QueryRow(ctx, `SELECT requests, input_tokens, output_tokens, cache_read_tokens, cache_write_tokens, cost_micro_usd
		FROM platform_model_usage WHERE workspace_id = $1 AND node_id = $2 AND usage_day = $3`,
		f.ws, f.node, dayOf(time.Now())).Scan(&requests, &in, &out, &cr, &cw, &cost)
	if err != nil {
		t.Fatal(err)
	}
	if requests != 2 || in != 24 || out != 10 || cr != 8 || cw != 4 || cost != 86 {
		t.Fatalf("row = requests %d input %d output %d cache read %d cache write %d cost %d; want 2, 24, 10, 8, 4, 86", requests, in, out, cr, cw, cost)
	}
	s := NewPgStore(f.pool)
	if got, _ := s.WorkspaceMonthMicroUSD(ctx, f.ws, time.Now()); got != 86 {
		t.Fatalf("workspace month = %d, want 86", got)
	}
	if got, _ := s.GlobalDayMicroUSD(ctx, time.Now()); got < 86 {
		t.Fatalf("global day = %d, want at least 86", got)
	}

	rows, err := f.pool.Query(ctx, `SELECT column_name FROM information_schema.columns WHERE table_name = 'platform_model_usage'`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var cols []string
	for rows.Next() {
		var c string
		_ = rows.Scan(&c)
		cols = append(cols, c)
	}
	slices.Sort(cols)
	want := []string{"cache_read_tokens", "cache_write_tokens", "cost_micro_usd", "created_at", "input_tokens", "node_id", "output_tokens", "requests", "updated_at", "usage_day", "workspace_id"}
	if !slices.Equal(cols, want) {
		t.Fatalf("columns = %v, want only counts, cost and keys: %v", cols, want)
	}
}

func TestTheNodeTokenStoreDecidesWhoGetsIn(t *testing.T) {
	f := newDBFixture(t)
	ctx := context.Background()
	up := httptest.NewServer(http.HandlerFunc(sseUpstream))
	t.Cleanup(up.Close)
	gw := f.gateway(t, up.URL, defaultCaps)

	status := func(tok string) int {
		req, _ := http.NewRequest(http.MethodPost, gw.URL+"/gateway/anthropic/v1/messages", strings.NewReader(requestBody))
		req.Header.Set("Authorization", "Bearer "+tok)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		readAll(t, resp)
		return resp.StatusCode
	}
	live, _ := f.fleet.IssueToken(ctx, f.node, time.Now().Add(time.Hour))
	expired, _ := f.fleet.IssueToken(ctx, f.node, time.Now().Add(-time.Hour))
	if got := status(live); got != http.StatusOK {
		t.Fatalf("live token: %d, want 200", got)
	}
	if got := status(expired); got != http.StatusUnauthorized {
		t.Fatalf("expired token: %d, want 401", got)
	}
	if err := f.fleet.RevokeTokens(ctx, f.node); err != nil {
		t.Fatal(err)
	}
	if got := status(live); got != http.StatusUnauthorized {
		t.Fatalf("revoked token: %d, want 401", got)
	}
}
