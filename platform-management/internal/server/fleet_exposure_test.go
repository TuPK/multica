package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/TuPK/multica/platform-management/internal/fleet"
	"github.com/TuPK/multica/platform-management/internal/trust"
)

// fleetRoutes registers the fleet routes the way cmd/platform-server does. The
// handlers used here never reach the store.
func fleetRoutes(peers *trust.Peers) []Route {
	api := fleet.NewAPI(fleet.APIDeps{Driver: fleet.UnavailableDriver{}})
	nodes := api.NodesHandler(peers.RequireUser)
	routes := []Route{{Pattern: fleet.VerifyPattern, Handler: api.VerifyHandler()}}
	for _, p := range fleet.NodePatterns {
		routes = append(routes, Route{Pattern: p, Handler: nodes})
	}
	return routes
}

// /api/v1/pat/verify takes no credential, like /api/v1/internal/: only the API
// listener serves it, and the console listener answers 404 without forwarding.
func TestNodeVerifyRouteIsServedOnlyOnTheAPIListener(t *testing.T) {
	_, console, hits := newListeners(t, HealthHandler(), "")
	peers := trust.New(trust.DefaultCIDRs())
	apiListener := httptest.NewServer(NewAPIHandler(peers, HealthHandler(), http.NotFoundHandler(), fleetRoutes(peers)...))
	t.Cleanup(apiListener.Close)

	post := func(base, path string) int {
		t.Helper()
		resp, err := http.Post(base+path, "application/json", strings.NewReader(`{"token":""}`))
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	if code := post(apiListener.URL, "/api/v1/pat/verify"); code != http.StatusOK {
		t.Fatalf("API listener: verify = %d, want 200", code)
	}
	for _, p := range []string{"/api/v1/pat/verify", "/api/v1/pat/", "/api/v1/nodes", "/api/v1/nodes/start"} {
		if code := post(console.URL, p); code != http.StatusNotFound {
			t.Errorf("console listener: %s = %d, want 404", p, code)
		}
	}
	if hits.Load() != 0 {
		t.Fatal("a fleet path reached the upstream through the console")
	}
}

// reboot and exec are called by the Delegora server but are not part of the
// fleet API, so they stay unrouted.
func TestNodeRebootAndExecAreNotRouted(t *testing.T) {
	peers := trust.New(trust.DefaultCIDRs())
	h := NewAPIHandler(peers, HealthHandler(), http.NotFoundHandler(), fleetRoutes(peers)...)
	for _, p := range []string{"/api/v1/nodes/reboot", "/api/v1/nodes/exec"} {
		r := httptest.NewRequest(http.MethodPost, p, strings.NewReader(`{}`))
		r.RemoteAddr = "127.0.0.1:40000"
		r.Header.Set(trust.UserHeader, "00000000-0000-0000-0000-000000000001")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != http.StatusNotFound {
			t.Errorf("%s = %d, want 404", p, w.Code)
		}
	}
}

// The node routes take X-User-ID, so a peer outside the trusted networks is
// refused before the handler runs.
func TestNodeRoutesRefuseAnUntrustedPeer(t *testing.T) {
	peers := trust.New(trust.DefaultCIDRs())
	h := NewAPIHandler(peers, HealthHandler(), http.NotFoundHandler(), fleetRoutes(peers)...)
	r := httptest.NewRequest(http.MethodGet, "/api/v1/nodes", nil)
	r.RemoteAddr = "203.0.113.9:40000"
	r.Header.Set(trust.UserHeader, "00000000-0000-0000-0000-000000000001")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusForbidden {
		t.Fatalf("untrusted peer = %d, want 403", w.Code)
	}
}
