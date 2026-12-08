package main

import (
	"net/http"
	"strings"
	"testing"

	"github.com/TuPK/multica/server/internal/service"
)

// With the flag off the profession-pack test route does not exist: an authenticated call gets 404.
func TestTestRegulationsRouteAnswers404WhenTheFlagIsOff(t *testing.T) {
	if testPool == nil {
		t.Skip("integration database not available")
	}
	srv := routerWithTestRoutes(t, "")
	req, err := http.NewRequest(http.MethodPost, srv.URL+"/api/test/regulations/publish", strings.NewReader("{}"))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+testToken)
	req.Header.Set("X-Workspace-ID", testWorkspaceID)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("flag off: POST /api/test/regulations/publish = %d, want 404", resp.StatusCode)
	}
}

// With the flag on, the owner serves the registers in the body, and the override is removed when the test ends.
func TestTestRegulationsRoutePublishesTheBody(t *testing.T) {
	if testPool == nil {
		t.Skip("integration database not available")
	}
	t.Cleanup(func() { service.SetRegulationsOverride(nil) })
	srv := routerWithTestRoutes(t, "1")
	req, err := http.NewRequest(http.MethodPost, srv.URL+"/api/test/regulations/publish",
		strings.NewReader(`{"tst_register":{"version":"1.0.0","as_of":"2026-12-01","jurisdiction":"VN","domain":"test","rows":[]}}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+testToken)
	req.Header.Set("X-Workspace-ID", testWorkspaceID)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("flag on: publish = %d, want 200", resp.StatusCode)
	}
	if got := service.Regulations()["tst_register"].Version; got != "1.0.0" {
		t.Fatalf("served version = %q, want 1.0.0", got)
	}
}
