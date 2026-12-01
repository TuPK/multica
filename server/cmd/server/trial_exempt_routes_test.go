package main

import (
	"net/http"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/TuPK/multica/server/internal/analytics"
	"github.com/TuPK/multica/server/internal/events"
	"github.com/TuPK/multica/server/internal/realtime"
	"github.com/TuPK/multica/server/internal/trial"
)

// Every route the trial gate exempts must be a route the router serves. A
// renamed or removed route would otherwise leave a stale exemption that matches
// nothing, and a route that was exempted by mistake would show up here as a
// missing registration rather than as an open door.
func TestTrialExemptRoutesAreRegistered(t *testing.T) {
	t.Setenv("JWT_SECRET", "router-test-secret")
	router, _ := NewRouterWithOptions(nil, realtime.NewHub(), events.New(), analytics.NoopClient{}, nil, RouterOptions{})

	registered := map[string]bool{}
	err := chi.Walk(router, func(method, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		registered[method+" "+route] = true
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range trial.ExemptRoutes {
		if !registered[r.Method+" "+r.Pattern] && !registered[r.Method+" "+r.Pattern+"/"] {
			t.Errorf("trial exemption %s %s matches no registered route", r.Method, r.Pattern)
		}
	}
}
