package main

import (
	"net/http"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/TuPK/multica/server/internal/analytics"
	"github.com/TuPK/multica/server/internal/events"
	"github.com/TuPK/multica/server/internal/realtime"
)

// durableWritePolicy names who may call every mutating route under the durable boundary:
// "human" routes refuse task tokens and cloud PATs (RequireHumanActor), and "agent" routes
// are the ones an agent performs by design. A new durable write must be classified here
// when it is added, so a review does not have to find it.
var durableWritePolicy = map[string]string{
	"POST /api/effects/declare":                   "agent",
	"POST /api/effects/{id}/undo":                 "human",
	"PUT /api/effects/policy":                     "human",
	"POST /api/intents/approve-batch":             "human",
	"POST /api/intents/{id}/approve":              "human",
	"POST /api/intents/{id}/reject":               "human",
	"POST /api/intents/{id}/approve-from-comment": "agent",
	"POST /api/principal/predictions":             "agent",
	"PUT /api/principal/profile":                  "human",
	"DELETE /api/principal/profile":               "human",
	"POST /api/principal/profile/traits":          "human",
	"PATCH /api/principal/profile/traits/{id}":    "human",
	"DELETE /api/principal/profile/traits/{id}":   "human",
	"PUT /api/principal/delegations":              "human",
	"DELETE /api/principal/delegations":           "human",
	"POST /api/principal/decisions/{id}/revert":   "human",
	"POST /api/principal/interview/answers":       "human",
}

// TestDurableWriteRoutesDeclareActorPolicy walks the real router and fails when a mutating
// durable route has no declared policy, or when a declared policy names no route.
func TestDurableWriteRoutesDeclareActorPolicy(t *testing.T) {
	t.Setenv("JWT_SECRET", "router-test-secret")
	router, _ := NewRouterWithOptions(nil, realtime.NewHub(), events.New(), analytics.NoopClient{}, nil, RouterOptions{})

	seen := map[string]bool{}
	err := chi.Walk(router, func(method, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		if !isDurableWrite(method, route) {
			return nil
		}
		key := method + " " + route
		seen[key] = true
		if _, ok := durableWritePolicy[key]; !ok {
			t.Errorf("durable write %s has no actor policy: classify it in durableWritePolicy", key)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for key := range durableWritePolicy {
		if !seen[key] {
			t.Errorf("durableWritePolicy lists %s, which is not a mutating route", key)
		}
	}
}

func isDurableWrite(method, route string) bool {
	switch method {
	case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
	default:
		return false
	}
	for _, prefix := range []string{"/api/effects", "/api/intents", "/api/principal"} {
		if route == prefix || strings.HasPrefix(route, prefix+"/") {
			return true
		}
	}
	return false
}
