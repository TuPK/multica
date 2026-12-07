package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

// The fixture register of test rows (TST-*). Its codes and values are fixtures, never legal values (P11).
const regulationCLIRegisterJSON = `{
  "id": "tst_register", "version": "1.1.0", "as_of": "2026-12-07", "at": "2026-07-01",
  "rows": [{
    "id": "TST-002", "topic": "threshold", "key": "tst_limit", "text": "Limit two.",
    "value": {"type": "money", "amount": 100, "unit": "TST"},
    "basis": [{"doc": "Test doc", "article": "1", "url": "https://example.test/b"}],
    "effective_from": "2026-07-01", "effective_to": null, "changed_in": "1.1.0", "status": "active",
    "supersedes": ["TST-001"]
  }]
}`

const regulationCLIRowJSON = `{
  "row": {
    "id": "TST-002", "topic": "threshold", "key": "tst_limit", "text": "Limit two.",
    "value": {"type": "money", "amount": 100, "unit": "TST"},
    "basis": [{"doc": "Test doc", "article": "1", "url": "https://example.test/b"}],
    "effective_from": "2026-07-01", "effective_to": null, "changed_in": "1.1.0", "status": "active",
    "supersedes": ["TST-001"]
  },
  "superseded": [{
    "id": "TST-001", "topic": "threshold", "key": "tst_limit", "text": "Limit one.",
    "value": null, "basis": [], "effective_from": "2026-01-01", "effective_to": "2026-06-30",
    "changed_in": "1.0.0", "status": "expired", "supersedes": []
  }]
}`

// regulationCLIServer answers the API paths of `regulation show`, and records the request URI of each call.
func regulationCLIServer(t *testing.T) (*httptest.Server, *[]string) {
	t.Helper()
	var requests []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests = append(requests, r.URL.RequestURI())
		switch r.URL.Path {
		case "/api/regulations/tst_register":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(regulationCLIRegisterJSON))
		case "/api/regulations/tst_register/rows/TST-002":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(regulationCLIRowJSON))
		default:
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":"regulation not found","code":"regulation_not_found"}`))
		}
	}))
	t.Cleanup(srv.Close)
	return srv, &requests
}

// regulationShowCmd builds a fresh `show` command, so flag values do not leak between tests.
func regulationShowTestCmd(t *testing.T, args ...string) *cobra.Command {
	t.Helper()
	cmd := &cobra.Command{Use: "show"}
	regulationShowFlags(cmd)
	if err := cmd.ParseFlags(args); err != nil {
		t.Fatalf("parse flags %v: %v", args, err)
	}
	return cmd
}

func TestRegulationShowRequestsTheRegisterOnTheDay(t *testing.T) {
	srv, requests := regulationCLIServer(t)
	setCLITestServerEnv(t, srv.URL)

	out, err := captureStdout(t, func() error {
		return runRegulationShow(regulationShowTestCmd(t, "--at", "2026-07-01"), []string{"tst_register"})
	})
	if err != nil {
		t.Fatalf("show: %v", err)
	}
	if len(*requests) != 1 || (*requests)[0] != "/api/regulations/tst_register?at=2026-07-01" {
		t.Fatalf("request = %v, want the register on 2026-07-01", *requests)
	}
	for _, want := range []string{"tst_register 1.1.0", "TST-002", "100 TST", "2026-07-01 to open", "Test doc, art. 1"} {
		if !strings.Contains(out, want) {
			t.Errorf("table lacks %q:\n%s", want, out)
		}
	}
}

func TestRegulationShowWithoutADayLeavesTheDayToTheServer(t *testing.T) {
	srv, requests := regulationCLIServer(t)
	setCLITestServerEnv(t, srv.URL)

	if _, err := captureStdout(t, func() error {
		return runRegulationShow(regulationShowTestCmd(t), []string{"tst_register"})
	}); err != nil {
		t.Fatalf("show: %v", err)
	}
	if len(*requests) != 1 || (*requests)[0] != "/api/regulations/tst_register" {
		t.Fatalf("request = %v, want no query so the server picks today in the workspace zone", *requests)
	}
}

func TestRegulationShowRowPrintsWhatItReplaces(t *testing.T) {
	srv, requests := regulationCLIServer(t)
	setCLITestServerEnv(t, srv.URL)

	out, err := captureStdout(t, func() error {
		return runRegulationShow(regulationShowTestCmd(t, "--row", "TST-002"), []string{"tst_register"})
	})
	if err != nil {
		t.Fatalf("show row: %v", err)
	}
	if len(*requests) != 1 || (*requests)[0] != "/api/regulations/tst_register/rows/TST-002" {
		t.Fatalf("request = %v, want the row path", *requests)
	}
	for _, want := range []string{"TST-002  Limit two.", "effective:  2026-07-01 to open", "replaces:   TST-001", "changed in 1.1.0"} {
		if !strings.Contains(out, want) {
			t.Errorf("row output lacks %q:\n%s", want, out)
		}
	}
}

func TestRegulationShowJSONOutputIsTheAPIDocument(t *testing.T) {
	srv, _ := regulationCLIServer(t)
	setCLITestServerEnv(t, srv.URL)

	out, err := captureStdout(t, func() error {
		return runRegulationShow(regulationShowTestCmd(t, "--output", "json"), []string{"tst_register"})
	})
	if err != nil {
		t.Fatalf("show json: %v", err)
	}
	var doc struct {
		ID   string `json:"id"`
		Rows []struct {
			ID string `json:"id"`
		} `json:"rows"`
	}
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatalf("output is not JSON: %v\n%s", err, out)
	}
	if doc.ID != "tst_register" || len(doc.Rows) != 1 || doc.Rows[0].ID != "TST-002" {
		t.Fatalf("document = %+v", doc)
	}
}

func TestRegulationShowExitsNonZeroOnA4xx(t *testing.T) {
	srv, _ := regulationCLIServer(t)
	setCLITestServerEnv(t, srv.URL)

	_, err := captureStdout(t, func() error {
		return runRegulationShow(regulationShowTestCmd(t), []string{"no_such_register"})
	})
	if err == nil {
		t.Fatal("a 404 must be an error, so the command exits non-zero")
	}
	if !strings.Contains(err.Error(), "404") {
		t.Errorf("error = %v, want it to carry the status", err)
	}
}

func TestRegulationShowRefusesAnUnknownOutput(t *testing.T) {
	if err := runRegulationShow(regulationShowTestCmd(t, "--output", "yaml"), []string{"tst_register"}); err == nil {
		t.Fatal("an output other than table or json must be refused")
	}
}

func TestRegulationShowEscapesTheRowCode(t *testing.T) {
	srv, requests := regulationCLIServer(t)
	setCLITestServerEnv(t, srv.URL)

	_, _ = captureStdout(t, func() error {
		return runRegulationShow(regulationShowTestCmd(t, "--row", "TST 002/x"), []string{"tst_register"})
	})
	if len(*requests) != 1 || !strings.HasPrefix((*requests)[0], "/api/regulations/tst_register/rows/TST%20002%2Fx") {
		t.Fatalf("request = %v, want the row code escaped", *requests)
	}
}
