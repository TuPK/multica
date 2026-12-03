package main

import (
	"net/http"
	"sort"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/TuPK/multica/server/internal/handler"
	"github.com/TuPK/multica/server/internal/integrations/zalo"
)

func zaloRoutes(t *testing.T, h *handler.Handler) []string {
	t.Helper()
	r := chi.NewRouter()
	// As in router.go: the workspace routes sit in the /api/workspaces/{id} group.
	r.Route("/api/workspaces/{id}", func(r chi.Router) { registerForkZaloWorkspaceRoutes(r, h, nil) })
	registerForkZaloUserRoutes(r, h)
	var routes []string
	if err := chi.Walk(r, func(method, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		routes = append(routes, method+" "+route)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	sort.Strings(routes)
	return routes
}

// Without DELEGORA_ZALO_SECRET_KEY no Zalo service is built, and then there is
// no Zalo route at all: a request gets the router's own 404.
func TestZaloRoutesExistOnlyWhenTheChannelIsConfigured(t *testing.T) {
	if got := zaloRoutes(t, &handler.Handler{}); len(got) != 0 {
		t.Fatalf("routes without a key: %v", got)
	}
	got := strings.Join(zaloRoutes(t, &handler.Handler{Zalo: &handler.ZaloChannel{}}), "\n")
	want := strings.Join([]string{
		"DELETE /api/workspaces/{id}/zalo/installations/{installationId}",
		"GET /api/workspaces/{id}/zalo/installations",
		"GET /api/workspaces/{id}/zalo/job-notice-preference",
		"POST /api/workspaces/{id}/zalo/install",
		"POST /api/zalo/binding/redeem",
		"PUT /api/workspaces/{id}/zalo/job-notice-preference",
	}, "\n")
	if got != want {
		t.Fatalf("routes with a key:\n%s\nwant:\n%s", got, want)
	}
}

// The webhook is public (Zalo is the caller) and exists only when the channel is
// configured.
func TestZaloWebhookRouteExistsOnlyWhenTheChannelIsConfigured(t *testing.T) {
	routes := func(h *handler.Handler) []string {
		r := chi.NewRouter()
		registerForkZaloPublicRoutes(r, h)
		var out []string
		_ = chi.Walk(r, func(method, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
			out = append(out, method+" "+route)
			return nil
		})
		return out
	}
	if got := routes(&handler.Handler{}); len(got) != 0 {
		t.Fatalf("routes without a key: %v", got)
	}
	if got := routes(&handler.Handler{Zalo: &handler.ZaloChannel{}}); len(got) != 0 {
		t.Fatalf("routes without a webhook: %v", got)
	}
	got := routes(&handler.Handler{Zalo: &handler.ZaloChannel{Webhook: zalo.NewWebhook(zalo.WebhookDeps{})}})
	if len(got) != 1 || got[0] != "POST /api/zalo/webhook/{installationId}" {
		t.Fatalf("routes = %v", got)
	}
}
