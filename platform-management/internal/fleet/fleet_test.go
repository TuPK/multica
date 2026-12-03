package fleet

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/TuPK/multica/platform-management/internal/testdb"
	"github.com/TuPK/multica/platform-management/internal/trust"
)

// Database tests: skipped unless PLATFORM_TEST_DATABASE_URL names a *_test
// database. Each test removes the rows it wrote. The driver is always the fake.

type fakeDriver struct {
	mu       sync.Mutex
	creates  []NodeSpec
	starts   []string
	stops    []string
	removes  []string
	keepData []bool
	status   string
	failNext error
}

func (d *fakeDriver) Create(_ context.Context, spec NodeSpec) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.failNext != nil {
		err := d.failNext
		d.failNext = nil
		return err
	}
	d.creates = append(d.creates, spec)
	return nil
}
func (d *fakeDriver) SetToken(context.Context, string, string) error { return nil }
func (d *fakeDriver) Start(_ context.Context, id string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.starts = append(d.starts, id)
	return nil
}
func (d *fakeDriver) Stop(_ context.Context, id string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.stops = append(d.stops, id)
	return nil
}
func (d *fakeDriver) Remove(_ context.Context, id string, keep bool) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.removes = append(d.removes, id)
	d.keepData = append(d.keepData, keep)
	return nil
}
func (d *fakeDriver) Status(context.Context, string) (string, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.status, nil
}
func (d *fakeDriver) createCount() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return len(d.creates)
}

type fixture struct {
	pool                         *pgxpool.Pool
	store                        *Store
	drv                          *fakeDriver
	h                            http.Handler
	verify                       http.Handler
	ws, owner, admin, member, no string
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	pool := testdb.Open(t)
	ctx := context.Background()
	f := &fixture{pool: pool, store: NewStore(pool), drv: &fakeDriver{status: StatusRunning}}
	if err := pool.QueryRow(ctx, `INSERT INTO workspace (name, slug) VALUES ('Fleet Test', 'fleet-' || substr(md5(random()::text), 1, 12)) RETURNING id::text`).Scan(&f.ws); err != nil {
		t.Fatalf("create workspace: %v", err)
	}
	users := map[*string]string{&f.owner: "owner", &f.admin: "admin", &f.member: "member", &f.no: ""}
	var ids []string
	for dst, role := range users {
		if err := pool.QueryRow(ctx, `INSERT INTO "user" (name, email) VALUES ('Fleet Test', 'fleet-' || md5(random()::text) || '@example.test') RETURNING id::text`).Scan(dst); err != nil {
			t.Fatalf("create user: %v", err)
		}
		ids = append(ids, *dst)
		if role != "" {
			if _, err := pool.Exec(ctx, `INSERT INTO member (workspace_id, user_id, role) VALUES ($1, $2, $3)`, f.ws, *dst, role); err != nil {
				t.Fatalf("create member: %v", err)
			}
		}
	}
	t.Cleanup(func() {
		c := context.Background()
		pool.Exec(c, `DELETE FROM platform_node_token WHERE node_id IN (SELECT id FROM platform_node WHERE workspace_id = $1)`, f.ws)
		pool.Exec(c, `DELETE FROM platform_node WHERE workspace_id = $1`, f.ws)
		pool.Exec(c, `DELETE FROM member WHERE workspace_id = $1`, f.ws)
		pool.Exec(c, `DELETE FROM workspace WHERE id = $1`, f.ws)
		pool.Exec(c, `DELETE FROM "user" WHERE id = ANY($1::uuid[])`, ids)
	})
	api := NewAPI(APIDeps{
		Store: f.store, Driver: f.drv,
		APIURL: "https://api.example.test", GatewayURL: "https://gateway.example.test",
		TokenTTL: time.Hour, Log: nil,
	})
	f.h = api.NodesHandler(trust.New(trust.DefaultCIDRs()).RequireUser)
	f.verify = api.VerifyHandler()
	return f
}

func (f *fixture) do(h http.Handler, method, path, user string, body any) *httptest.ResponseRecorder {
	var rd *bytes.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	} else {
		rd = bytes.NewReader(nil)
	}
	r := httptest.NewRequest(method, path, rd)
	r.RemoteAddr = "127.0.0.1:40000"
	if user != "" {
		r.Header.Set(trust.UserHeader, user)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func (f *fixture) create(user string) *httptest.ResponseRecorder {
	return f.do(f.h, http.MethodPost, "/api/v1/nodes", user, map[string]any{"workspace_id": f.ws, "instance_type": "standard"})
}

func decodeNode(t *testing.T, w *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &m); err != nil {
		t.Fatalf("body is not a JSON object: %q", w.Body.String())
	}
	return m
}

func (f *fixture) nodeRows(t *testing.T) int {
	t.Helper()
	var n int
	if err := f.pool.QueryRow(context.Background(), `SELECT count(*) FROM platform_node WHERE workspace_id = $1`, f.ws).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func (f *fixture) verifyToken(tok string) map[string]any {
	w := f.do(f.verify, http.MethodPost, "/api/v1/pat/verify", "", map[string]string{"token": tok})
	var m map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &m)
	return m
}

func TestSecondCreateForTheWorkspaceReturnsTheExistingNode(t *testing.T) {
	f := newFixture(t)
	first := f.create(f.owner)
	if first.Code != http.StatusCreated {
		t.Fatalf("first create = %d %s, want 201", first.Code, first.Body)
	}
	second := f.create(f.admin)
	if second.Code != http.StatusOK {
		t.Fatalf("second create = %d %s, want 200", second.Code, second.Body)
	}
	a, b := decodeNode(t, first), decodeNode(t, second)
	if a["id"] == "" || a["id"] != b["id"] || a["instance_id"] != b["instance_id"] {
		t.Fatalf("second create returned another node: %v vs %v", a, b)
	}
	if n := f.drv.createCount(); n != 1 {
		t.Fatalf("driver Create calls = %d, want 1", n)
	}
	if n := f.nodeRows(t); n != 1 {
		t.Fatalf("node rows = %d, want 1", n)
	}
}

func TestConcurrentCreatesMakeOneNode(t *testing.T) {
	f := newFixture(t)
	var wg sync.WaitGroup
	ids := make(chan any, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			w := f.create(f.owner)
			if w.Code != http.StatusOK && w.Code != http.StatusCreated {
				t.Errorf("create = %d %s", w.Code, w.Body)
				return
			}
			ids <- decodeNode(t, w)["id"]
		}()
	}
	wg.Wait()
	close(ids)
	seen := map[any]bool{}
	for id := range ids {
		seen[id] = true
	}
	if len(seen) != 1 || f.drv.createCount() != 1 || f.nodeRows(t) != 1 {
		t.Fatalf("ids=%d creates=%d rows=%d, want 1 each", len(seen), f.drv.createCount(), f.nodeRows(t))
	}
}

func TestOnlyOwnersAndAdminsManageTheNode(t *testing.T) {
	f := newFixture(t)
	if w := f.create(f.owner); w.Code != http.StatusCreated {
		t.Fatalf("owner create = %d %s", w.Code, w.Body)
	}
	instance := f.nodeInstance(t)
	for name, user := range map[string]string{"member": f.member, "outsider": f.no} {
		if w := f.create(user); w.Code != http.StatusForbidden {
			t.Errorf("%s create = %d, want 403", name, w.Code)
		}
		for _, p := range []string{"/api/v1/nodes/start", "/api/v1/nodes/stop", "/api/v1/nodes/status"} {
			if w := f.do(f.h, http.MethodPost, p, user, map[string]string{"instance_id": instance}); w.Code != http.StatusForbidden {
				t.Errorf("%s %s = %d, want 403", name, p, w.Code)
			}
		}
		if w := f.do(f.h, http.MethodDelete, "/api/v1/nodes", user, map[string]string{"instance_id": instance}); w.Code != http.StatusForbidden {
			t.Errorf("%s delete = %d, want 403", name, w.Code)
		}
		var list []any
		w := f.do(f.h, http.MethodGet, "/api/v1/nodes", user, nil)
		if err := json.Unmarshal(w.Body.Bytes(), &list); w.Code != http.StatusOK || err != nil || len(list) != 0 {
			t.Errorf("%s list = %d %s, want an empty array", name, w.Code, w.Body)
		}
	}
	if len(f.drv.starts)+len(f.drv.stops)+len(f.drv.removes) != 0 || f.nodeRows(t) != 1 {
		t.Fatalf("a refused caller changed the node")
	}
	var list []map[string]any
	w := f.do(f.h, http.MethodGet, "/api/v1/nodes", f.admin, nil)
	if err := json.Unmarshal(w.Body.Bytes(), &list); err != nil || len(list) != 1 {
		t.Fatalf("admin list = %d %s, want one node", w.Code, w.Body)
	}
}

func TestCreateByAnOutsiderMakesNoNode(t *testing.T) {
	f := newFixture(t)
	if w := f.create(f.no); w.Code != http.StatusForbidden {
		t.Fatalf("create = %d, want 403", w.Code)
	}
	if f.nodeRows(t) != 0 || f.drv.createCount() != 0 {
		t.Fatal("a refused create left a node or called the driver")
	}
}

func (f *fixture) nodeInstance(t *testing.T) string {
	t.Helper()
	n, ok, err := f.store.NodeByWorkspace(context.Background(), f.ws)
	if err != nil || !ok {
		t.Fatalf("node by workspace: %v %v", ok, err)
	}
	return n.InstanceID
}

func TestVerifyOfARevokedTokenIsNotValid(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	n, _, err := f.store.CreateNode(ctx, f.ws, f.owner, "fleet-test-verify", "")
	if err != nil {
		t.Fatal(err)
	}
	tok, err := f.store.IssueToken(ctx, n.ID, time.Now().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	got := f.verifyToken(tok)
	want := map[string]any{"valid": true, "owner_id": f.owner, "workspace_id": f.ws, "instance_id": n.InstanceID, "instance_record_id": n.ID}
	for k, v := range want {
		if got[k] != v {
			t.Fatalf("verify %s = %v, want %v (all: %v)", k, got[k], v, got)
		}
	}
	if err := f.store.RevokeTokens(ctx, n.ID); err != nil {
		t.Fatal(err)
	}
	if got := f.verifyToken(tok); got["valid"] != false {
		t.Fatalf("verify after revoke = %v, want valid:false", got)
	}
}

func TestVerifyRefusesUnknownExpiredAndMalformedTokens(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	n, _, err := f.store.CreateNode(ctx, f.ws, f.owner, "fleet-test-expired", "")
	if err != nil {
		t.Fatal(err)
	}
	expired, err := f.store.IssueToken(ctx, n.ID, time.Now().Add(-time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	for name, tok := range map[string]string{"expired": expired, "unknown": TokenPrefix + "nope", "empty": "", "wrong prefix": "mul_abc"} {
		if got := f.verifyToken(tok); got["valid"] != false {
			t.Errorf("%s token verify = %v, want valid:false", name, got)
		}
	}
	if w := f.do(f.verify, http.MethodPost, "/api/v1/pat/verify", "", nil); w.Code != http.StatusBadRequest {
		t.Errorf("verify without a body = %d, want 400", w.Code)
	}
	big := bytes.Repeat([]byte("a"), 5000)
	r := httptest.NewRequest(http.MethodPost, "/api/v1/pat/verify", bytes.NewReader(append([]byte(`{"token":"`), append(big, '"', '}')...)))
	w := httptest.NewRecorder()
	f.verify.ServeHTTP(w, r)
	if w.Code != http.StatusBadRequest {
		t.Errorf("verify with a 5 KB body = %d, want 400", w.Code)
	}
}

func TestTokenIsStoredOnlyAsAHash(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	n, _, err := f.store.CreateNode(ctx, f.ws, f.owner, "fleet-test-hash", "")
	if err != nil {
		t.Fatal(err)
	}
	tok, err := f.store.IssueToken(ctx, n.ID, time.Now().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(tok, TokenPrefix) || len(tok) < len(TokenPrefix)+32 {
		t.Fatalf("token %q has the wrong shape", tok)
	}
	var stored, row string
	if err := f.pool.QueryRow(ctx, `SELECT token_hash, row_to_json(t)::text FROM platform_node_token t WHERE node_id = $1`, n.ID).Scan(&stored, &row); err != nil {
		t.Fatal(err)
	}
	if stored == tok || stored != HashToken(tok) {
		t.Fatalf("stored token_hash = %q, want the hash of the token", stored)
	}
	if strings.Contains(row, tok) || strings.Contains(row, strings.TrimPrefix(tok, TokenPrefix)) {
		t.Fatalf("the token row contains the plaintext: %s", row)
	}
}

func TestCreateGivesTheTokenToTheDriverOnly(t *testing.T) {
	f := newFixture(t)
	w := f.create(f.owner)
	if w.Code != http.StatusCreated {
		t.Fatalf("create = %d %s", w.Code, w.Body)
	}
	if len(f.drv.creates) != 1 {
		t.Fatalf("driver creates = %d", len(f.drv.creates))
	}
	spec := f.drv.creates[0]
	if !strings.HasPrefix(spec.Token, TokenPrefix) || spec.WorkspaceID != f.ws || spec.InstanceID != f.nodeInstance(t) ||
		spec.APIURL != "https://api.example.test" || spec.GatewayURL != "https://gateway.example.test" {
		t.Fatalf("spec = %+v", spec)
	}
	if strings.Contains(w.Body.String(), spec.Token) {
		t.Fatal("the create response contains the node token")
	}
	if got := f.verifyToken(spec.Token); got["valid"] != true || got["workspace_id"] != f.ws {
		t.Fatalf("the token given to the driver does not verify: %v", got)
	}
}

func TestNodeJSONHasTheCloudRuntimeNodeShape(t *testing.T) {
	f := newFixture(t)
	m := decodeNode(t, f.create(f.owner))
	for _, k := range []string{"id", "owner_id", "instance_id", "region", "instance_type", "image_id", "subnet_id", "name", "status", "created_at", "updated_at"} {
		if _, ok := m[k].(string); !ok {
			t.Errorf("field %s is %T, want a string", k, m[k])
		}
	}
	for _, k := range []string{"tags", "metadata"} {
		if _, ok := m[k].(map[string]any); !ok {
			t.Errorf("field %s is %T, want an object", k, m[k])
		}
	}
	if m["owner_id"] != f.owner || m["status"] != StatusLaunching {
		t.Errorf("owner_id=%v status=%v", m["owner_id"], m["status"])
	}
}

func TestStartStopStatusAndDelete(t *testing.T) {
	f := newFixture(t)
	f.create(f.owner)
	inst := f.nodeInstance(t)
	body := map[string]string{"instance_id": inst}
	if w := f.do(f.h, http.MethodPost, "/api/v1/nodes/stop", f.admin, body); w.Code != http.StatusOK || decodeNode(t, w)["status"] != StatusStopped {
		t.Fatalf("stop = %d %s", w.Code, w.Body)
	}
	if w := f.do(f.h, http.MethodPost, "/api/v1/nodes/start", f.admin, body); w.Code != http.StatusOK || decodeNode(t, w)["status"] != StatusLaunching {
		t.Fatalf("start = %d %s", w.Code, w.Body)
	}
	if w := f.do(f.h, http.MethodPost, "/api/v1/nodes/status", f.admin, body); w.Code != http.StatusOK || decodeNode(t, w)["status"] != StatusRunning {
		t.Fatalf("status = %d %s", w.Code, w.Body)
	}
	if len(f.drv.starts) != 1 || len(f.drv.stops) != 1 {
		t.Fatalf("starts=%v stops=%v", f.drv.starts, f.drv.stops)
	}
	tok := f.drv.creates[0].Token
	if w := f.do(f.h, http.MethodDelete, "/api/v1/nodes", f.owner, body); w.Code != http.StatusNoContent {
		t.Fatalf("delete = %d %s", w.Code, w.Body)
	}
	if len(f.drv.removes) != 1 || !f.drv.keepData[0] {
		t.Fatalf("removes=%v keepData=%v, want one Remove that keeps data", f.drv.removes, f.drv.keepData)
	}
	if f.nodeRows(t) != 0 {
		t.Fatal("the node row remains after delete")
	}
	if got := f.verifyToken(tok); got["valid"] != false {
		t.Fatalf("the token of a deleted node verifies: %v", got)
	}
	if w := f.do(f.h, http.MethodPost, "/api/v1/nodes/status", f.admin, body); w.Code != http.StatusNotFound {
		t.Fatalf("status of a deleted node = %d, want 404", w.Code)
	}
}

func TestFailedDriverCreateMarksTheNodeFailedAndRevokesItsToken(t *testing.T) {
	f := newFixture(t)
	f.drv.failNext = errors.New("host down")
	w := f.create(f.owner)
	if w.Code != http.StatusBadGateway {
		t.Fatalf("create = %d %s, want 502", w.Code, w.Body)
	}
	if strings.Contains(w.Body.String(), "host down") {
		t.Fatal("the driver error reached the caller")
	}
	n, ok, _ := f.store.NodeByWorkspace(context.Background(), f.ws)
	if !ok || n.Status != StatusFailed {
		t.Fatalf("node = %+v, want status failed", n)
	}
	var live int
	f.pool.QueryRow(context.Background(), `SELECT count(*) FROM platform_node_token WHERE node_id = $1 AND revoked_at IS NULL`, n.ID).Scan(&live)
	if live != 0 {
		t.Fatalf("%d live tokens remain on a failed node", live)
	}
}

func TestCreateNeedsAWorkspace(t *testing.T) {
	f := newFixture(t)
	for _, body := range []any{map[string]string{}, map[string]string{"workspace_id": "not-a-uuid"}} {
		if w := f.do(f.h, http.MethodPost, "/api/v1/nodes", f.owner, body); w.Code != http.StatusBadRequest {
			t.Errorf("create %v = %d, want 400", body, w.Code)
		}
	}
	if w := f.do(f.h, http.MethodPost, "/api/v1/nodes", "", map[string]string{"workspace_id": f.ws}); w.Code != http.StatusUnauthorized {
		t.Errorf("create without X-User-ID = %d, want 401", w.Code)
	}
}

func TestTokenHelpers(t *testing.T) {
	a, ha, err := NewToken()
	if err != nil {
		t.Fatal(err)
	}
	b, _, _ := NewToken()
	if a == b || !strings.HasPrefix(a, TokenPrefix) || ha != HashToken(a) || ha == a || len(ha) != 64 {
		t.Fatalf("token %q hash %q", a, ha)
	}
}

// The statuses the client keeps polling on must be statuses the fleet uses, so
// a node in transition is refreshed in the web app.
func TestTransitionStatusesAreThePendingStatusesOfTheClient(t *testing.T) {
	src, err := os.ReadFile("../../../packages/core/runtimes/cloud-runtime.ts")
	if err != nil {
		t.Fatal(err)
	}
	block := regexp.MustCompile(`(?s)PENDING_NODE_STATUSES = new Set\(\[(.*?)\]\)`).FindSubmatch(src)
	if block == nil {
		t.Fatal("PENDING_NODE_STATUSES not found in cloud-runtime.ts")
	}
	client := map[string]bool{}
	for _, m := range regexp.MustCompile(`"([a-z]+)"`).FindAllSubmatch(block[1], -1) {
		client[string(m[1])] = true
	}
	for _, s := range []string{StatusPending, StatusLaunching, StatusStopping, StatusTerminating} {
		if !client[s] {
			t.Errorf("status %q is not in the client's PENDING_NODE_STATUSES", s)
		}
	}
	for _, s := range []string{StatusRunning, StatusStopped, StatusFailed} {
		if client[s] {
			t.Errorf("status %q is a resting status but the client polls on it", s)
		}
	}
}

func TestCreateCountsProvisioningInTheMetrics(t *testing.T) {
	f := newFixture(t)
	m := NewMetrics(MetricsSource{})
	api := NewAPI(APIDeps{Store: f.store, Driver: f.drv, APIURL: "https://api.example.test", TokenTTL: time.Hour, Observer: m})
	h := api.NodesHandler(trust.New(trust.DefaultCIDRs()).RequireUser)

	f.drv.failNext = errors.New("host down")
	if w := f.do(h, http.MethodPost, "/api/v1/nodes", f.owner, map[string]any{"workspace_id": f.ws}); w.Code != http.StatusBadGateway {
		t.Fatalf("failed create = %d %s, want 502", w.Code, w.Body)
	}
	text := metricsText(t, m)
	wantLine(t, text, `platform_fleet_provision_errors_total{reason="create_failed"} 1`)
	wantLine(t, text, "platform_fleet_provision_duration_seconds_count 0")
	if strings.Contains(text, f.ws) || strings.Contains(text, "host down") {
		t.Fatalf("the metrics carry a workspace id or an error text:\n%s", text)
	}
}
