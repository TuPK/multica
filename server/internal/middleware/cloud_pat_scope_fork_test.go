package middleware

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/TuPK/multica/server/internal/auth"
)

const (
	scopeTestOwnerID   = "01972f7e-7e8d-77ef-a13d-1b0ce3e9c001"
	scopeTestWorkspace = "01972f7e-9000-7000-8000-00000000a001"
	scopeTestOther     = "01972f7e-9000-7000-8000-00000000b002"
	scopeTestRuntime   = "01972f7e-9000-7000-8000-00000000c003"
	scopeTestTask      = "01972f7e-9000-7000-8000-00000000d004"
)

// scopeFleet answers every verify call with body.
func scopeFleet(t *testing.T, body string) *auth.CloudPATVerifier {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return auth.NewCloudPATVerifier(auth.CloudPATVerifierConfig{FleetBaseURL: srv.URL})
}

func scopeFleetBound(t *testing.T) *auth.CloudPATVerifier {
	return scopeFleet(t, `{"valid":true,"owner_id":"`+scopeTestOwnerID+`","workspace_id":"`+scopeTestWorkspace+`","instance_id":"i-01","instance_record_id":"r-01"}`)
}

type scopeResult struct {
	status    int
	reached   bool
	workspace string
	owner     string
	body      string
}

// scopeServe runs one request through mw and reports what the next handler saw.
func scopeServe(t *testing.T, mw func(http.Handler) http.Handler, method, target, body string, header map[string]string) scopeResult {
	t.Helper()
	var res scopeResult
	h := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		res.reached = true
		res.workspace = DaemonWorkspaceIDFromContext(r.Context())
		res.owner = DaemonTokenOwnerIDFromContext(r.Context())
		if r.Body != nil {
			b, _ := io.ReadAll(r.Body)
			res.body = string(b)
		}
		w.WriteHeader(http.StatusOK)
	}))
	var req *http.Request
	if body == "" {
		req = httptest.NewRequest(method, target, nil)
	} else {
		req = httptest.NewRequest(method, target, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Authorization", "Bearer mcn_scope_test")
	for k, v := range header {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	res.status = rec.Code
	return res
}

// The daemon routes the fleet spike saw (docs/specs/non-tech-experience/fleet-spike.md),
// plus the heartbeat fallback the daemon code has. {ws}, {rt} and {task} are
// the token's workspace and ids.
var spikeDaemonRoutes = []struct{ method, path string }{
	{"GET", "/api/daemon/workspaces"},
	{"GET", "/api/daemon/workspaces/{ws}/runtime-profiles"},
	{"GET", "/api/daemon/workspaces/{ws}/repos"},
	{"POST", "/api/daemon/register"},
	{"POST", "/api/daemon/runtimes/{rt}/recover-orphans"},
	{"GET", "/api/daemon/ws"},
	{"POST", "/api/daemon/tasks/claim"},
	{"POST", "/api/daemon/runtimes/{rt}/web-engine"},
	{"POST", "/api/daemon/workspaces/{ws}/issues/gc-check"},
	{"POST", "/api/daemon/runtimes/{rt}/tasks/{task}/skill-bundles/resolve"},
	{"GET", "/api/daemon/tasks/{task}/status"},
	{"POST", "/api/daemon/tasks/{task}/start"},
	{"POST", "/api/daemon/tasks/{task}/supplements/claim"},
	{"POST", "/api/daemon/tasks/{task}/environment-configs"},
	{"POST", "/api/daemon/tasks/{task}/context-receipt"},
	{"POST", "/api/daemon/tasks/{task}/messages"},
	{"POST", "/api/daemon/tasks/{task}/progress"},
	{"POST", "/api/daemon/tasks/{task}/session"},
	{"POST", "/api/daemon/tasks/{task}/usage"},
	{"POST", "/api/daemon/tasks/{task}/complete"},
	{"POST", "/api/daemon/deregister"},
	{"POST", "/api/daemon/heartbeat"},
}

func fillScopePath(p, ws string) string {
	return strings.NewReplacer("{ws}", ws, "{rt}", scopeTestRuntime, "{task}", scopeTestTask).Replace(p)
}

func TestCloudPATScope_DaemonRoutesPassForTheTokensWorkspace(t *testing.T) {
	mw := DaemonAuth(nil, nil, nil, scopeFleetBound(t), nil)
	if len(spikeDaemonRoutes) < 21 {
		t.Fatalf("the spike saw 21 daemon routes, the table has %d", len(spikeDaemonRoutes))
	}
	for _, route := range spikeDaemonRoutes {
		t.Run(route.method+" "+route.path, func(t *testing.T) {
			body := ""
			if route.method == http.MethodPost {
				body = `{"workspace_id":"` + scopeTestWorkspace + `","daemon_id":"d-1"}`
			}
			res := scopeServe(t, mw, route.method, fillScopePath(route.path, scopeTestWorkspace), body, nil)
			if res.status != http.StatusOK || !res.reached {
				t.Fatalf("status = %d, reached = %v; want 200 and reached", res.status, res.reached)
			}
			if res.workspace != scopeTestWorkspace {
				t.Errorf("bound workspace = %q, want %q", res.workspace, scopeTestWorkspace)
			}
			if res.owner != scopeTestOwnerID {
				t.Errorf("bound owner = %q, want %q", res.owner, scopeTestOwnerID)
			}
			if body != "" && res.body != body {
				t.Errorf("handler saw body %q, want the original %q", res.body, body)
			}
		})
	}
}

func TestCloudPATScope_OtherWorkspaceIsRefused(t *testing.T) {
	mw := DaemonAuth(nil, nil, nil, scopeFleetBound(t), nil)
	cases := []struct {
		name, method, target, body string
		header                     map[string]string
	}{
		{name: "path", method: "GET", target: "/api/daemon/workspaces/" + scopeTestOther + "/repos"},
		{name: "path, upper case", method: "GET", target: "/api/daemon/workspaces/" + strings.ToUpper(scopeTestOther) + "/repos"},
		{name: "gc-check path", method: "POST", target: "/api/daemon/workspaces/" + scopeTestOther + "/issues/gc-check", body: `{}`},
		{name: "body", method: "POST", target: "/api/daemon/register", body: `{"workspace_id":"` + scopeTestOther + `"}`},
		{name: "body, key case differs", method: "POST", target: "/api/daemon/register", body: `{"Workspace_ID":"` + scopeTestOther + `"}`},
		{name: "body, not a string", method: "POST", target: "/api/daemon/register", body: `{"workspace_id":5}`},
		{name: "body, not a uuid", method: "POST", target: "/api/daemon/register", body: `{"workspace_id":"acme"}`},
		{name: "path matches, body differs", method: "POST", target: "/api/daemon/workspaces/" + scopeTestWorkspace + "/issues/gc-check", body: `{"workspace_id":"` + scopeTestOther + `"}`},
		{name: "query", method: "GET", target: "/api/daemon/workspaces?workspace_id=" + scopeTestOther},
		{name: "workspace header", method: "GET", target: "/api/daemon/workspaces", header: map[string]string{"X-Workspace-ID": scopeTestOther}},
		{name: "slug header", method: "GET", target: "/api/daemon/workspaces", header: map[string]string{"X-Workspace-Slug": "acme"}},
		{name: "slug query", method: "GET", target: "/api/daemon/workspaces?workspace_slug=acme"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res := scopeServe(t, mw, tc.method, tc.target, tc.body, tc.header)
			if res.status != http.StatusForbidden || res.reached {
				t.Fatalf("status = %d, reached = %v; want 403 and not reached", res.status, res.reached)
			}
		})
	}
}

func TestCloudPATScope_NonDaemonRoutesAreRefused(t *testing.T) {
	routes := []struct{ method, path string }{
		{"POST", "/api/agents"},
		{"GET", "/api/me"},
		{"GET", "/api/workspaces"},
		{"POST", "/api/tokens/current/renew"},
		{"GET", "/api/issues"},
		{"GET", "/api/daemonx/register"},
		{"GET", "/api/daemon/../agents"},
		{"GET", "/api/daemon%2F..%2Fagents"},
		{"GET", "/auth/send-code"},
	}
	// Auth serves every user route. DaemonAuth guards the daemon group, but a
	// token must not pass it for a path outside the group either.
	for name, mw := range map[string]func(http.Handler) http.Handler{
		"Auth":       Auth(nil, nil, scopeFleetBound(t), nil, nil),
		"DaemonAuth": DaemonAuth(nil, nil, nil, scopeFleetBound(t), nil),
	} {
		for _, route := range routes {
			t.Run(name+" "+route.method+" "+route.path, func(t *testing.T) {
				res := scopeServe(t, mw, route.method, route.path, "", nil)
				if res.status != http.StatusForbidden || res.reached {
					t.Fatalf("status = %d, reached = %v; want 403 and not reached", res.status, res.reached)
				}
			})
		}
	}
}

func TestCloudPATScope_VerifyWithoutWorkspaceIs401(t *testing.T) {
	unbound := scopeFleet(t, `{"valid":true,"owner_id":"`+scopeTestOwnerID+`","instance_id":"i-01"}`)
	for name, mw := range map[string]func(http.Handler) http.Handler{
		"Auth":       Auth(nil, nil, unbound, nil, nil),
		"DaemonAuth": DaemonAuth(nil, nil, nil, unbound, nil),
	} {
		t.Run(name, func(t *testing.T) {
			res := scopeServe(t, mw, "GET", "/api/daemon/workspaces", "", nil)
			if res.status != http.StatusUnauthorized || res.reached {
				t.Fatalf("status = %d, reached = %v; want 401 and not reached", res.status, res.reached)
			}
		})
	}
}

func TestCloudPATRouteAllowed(t *testing.T) {
	cases := []struct {
		method, pattern string
		want            bool
	}{
		{"POST", "/api/daemon/register", true},
		{"GET", "/api/daemon/workspaces/{workspaceId}/repos", true},
		{"POST", "/api/daemon/tasks/{taskId}/complete", true},
		{"GET", "/api/daemon", true},
		{"POST", "/api/tokens/current/renew", false},
		{"POST", "/api/agents", false},
		{"GET", "/api/me", false},
		{"GET", "/api/workspaces", false},
		{"GET", "/api/daemonx", false},
		{"GET", "/api/daemon/../agents", false},
		{"GET", "/api/daemon/./register", false},
		{"GET", "", false},
		{"GET", "api/daemon/register", false},
	}
	for _, tc := range cases {
		if got := cloudPATRouteAllowed(tc.method, tc.pattern); got != tc.want {
			t.Errorf("cloudPATRouteAllowed(%q, %q) = %v, want %v", tc.method, tc.pattern, got, tc.want)
		}
	}
}
