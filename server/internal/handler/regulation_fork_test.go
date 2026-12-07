package handler

import (
	"net/http"
	"testing"
	"time"

	"github.com/TuPK/multica/server/internal/featureflags"
	"github.com/TuPK/multica/server/internal/service"
	"github.com/TuPK/multica/server/internal/testutil"
	"github.com/TuPK/multica/server/pkg/featureflag"
)

// A register of test rows (TST-*). The codes and values are fixtures, never legal values (P11).
const regulationTestRegister = `{
  "tst_register": {
    "version": "1.1.0", "as_of": "2026-12-07", "jurisdiction": "TST", "domain": "tst_domain",
    "rows": [
      {"id": "TST-001", "topic": "threshold", "key": "tst_limit", "text": "Limit one.",
       "value": {"type": "money", "amount": 100, "unit": "TST"}, "basis": [{"doc": "Test doc", "article": "1", "url": "https://example.test/a"}],
       "effective_from": "2026-01-01", "effective_to": "2026-06-30", "checked_at": "2026-12-01",
       "changed_in": "1.0.0", "status": "expired"},
      {"id": "TST-002", "topic": "threshold", "key": "tst_limit", "text": "Limit two.",
       "basis": [{"doc": "Test doc", "url": "https://example.test/b"}],
       "effective_from": "2026-07-01", "checked_at": "2026-12-01", "supersedes": ["TST-001"],
       "changed_in": "1.1.0", "status": "active"},
      {"id": "TST-013", "topic": "other", "text": "Withdrawn row.",
       "basis": [{"doc": "Test doc", "url": "https://example.test/c"}],
       "effective_from": "2026-01-01", "checked_at": "2026-12-01", "changed_in": "1.1.0", "status": "withdrawn"}
    ]
  }
}`

// useRegulationTestRegister serves the test register for the test, and restores the catalog's afterwards.
func useRegulationTestRegister(t *testing.T) {
	t.Helper()
	regs, err := service.LoadRegulations([]byte(regulationTestRegister))
	if err != nil {
		t.Fatalf("LoadRegulations: %v", err)
	}
	prior := regulationRegisters
	t.Cleanup(func() { regulationRegisters = prior })
	regulationRegisters = func() map[string]service.Regulation { return regs }
}

func regulationFlags(on bool) *featureflag.Service {
	p := featureflag.NewStaticProvider()
	p.Set(featureflags.ProfessionPacks, featureflag.Rule{Default: on})
	return featureflag.NewService(p)
}

type regulationRowBody struct {
	ID            string   `json:"id"`
	Key           *string  `json:"key"`
	EffectiveFrom string   `json:"effective_from"`
	EffectiveTo   *string  `json:"effective_to"`
	ChangedIn     string   `json:"changed_in"`
	Status        string   `json:"status"`
	Supersedes    []string `json:"supersedes"`
}

type regulationBody struct {
	ID      string              `json:"id"`
	Version string              `json:"version"`
	AsOf    string              `json:"as_of"`
	At      string              `json:"at"`
	Rows    []regulationRowBody `json:"rows"`
}

func TestRegulationRoutesAnswer404WhileTheFlagIsOff(t *testing.T) {
	if testHandler == nil {
		t.Skip("database not available")
	}
	useRegulationTestRegister(t)
	prior := testHandler.FeatureFlags
	t.Cleanup(func() { testHandler.FeatureFlags = prior })

	testHandler.FeatureFlags = regulationFlags(false)
	testutil.Call(t, testHandler.GetRegulation, withURLParams(newRequest("GET", "/api/regulations/tst_register?at=2026-07-01", nil), "id", "tst_register")).Want(http.StatusNotFound)
	testutil.Call(t, testHandler.GetRegulationRow, withURLParams(newRequest("GET", "/api/regulations/tst_register/rows/TST-002", nil), "id", "tst_register", "rowId", "TST-002")).Want(http.StatusNotFound)

	testHandler.FeatureFlags = nil
	testutil.Call(t, testHandler.GetRegulation, withURLParams(newRequest("GET", "/api/regulations/tst_register", nil), "id", "tst_register")).Want(http.StatusNotFound)
}

func TestRegulationUnknownRegisterAndRowAnswer404WithCode(t *testing.T) {
	if testHandler == nil {
		t.Skip("database not available")
	}
	useRegulationTestRegister(t)
	prior := testHandler.FeatureFlags
	t.Cleanup(func() { testHandler.FeatureFlags = prior })
	testHandler.FeatureFlags = regulationFlags(true)

	resp := testutil.Call(t, testHandler.GetRegulation, withURLParams(newRequest("GET", "/api/regulations/nope?at=2026-07-01", nil), "id", "nope")).Want(http.StatusNotFound)
	var body struct {
		Code string `json:"code"`
	}
	resp.JSON(&body)
	if body.Code != "regulation_not_found" {
		t.Fatalf("code = %q, want regulation_not_found (body %s)", body.Code, resp.Text())
	}
	testutil.Call(t, testHandler.GetRegulationRow, withURLParams(newRequest("GET", "/api/regulations/tst_register/rows/TST-999", nil), "id", "tst_register", "rowId", "TST-999")).Want(http.StatusNotFound)
}

func TestRegulationRefusesAMalformedDay(t *testing.T) {
	if testHandler == nil {
		t.Skip("database not available")
	}
	useRegulationTestRegister(t)
	prior := testHandler.FeatureFlags
	t.Cleanup(func() { testHandler.FeatureFlags = prior })
	testHandler.FeatureFlags = regulationFlags(true)

	for _, at := range []string{"2026-02-30", "07/01/2026", "2026-07-01T00:00:00Z"} {
		testutil.Call(t, testHandler.GetRegulation, withURLParams(newRequest("GET", "/api/regulations/tst_register?at="+at, nil), "id", "tst_register")).Want(http.StatusBadRequest)
	}
}

func TestRegulationRowsHoldOnTheRequestedDay(t *testing.T) {
	if testHandler == nil {
		t.Skip("database not available")
	}
	useRegulationTestRegister(t)
	prior := testHandler.FeatureFlags
	t.Cleanup(func() { testHandler.FeatureFlags = prior })
	testHandler.FeatureFlags = regulationFlags(true)

	var got regulationBody
	testutil.Call(t, testHandler.GetRegulation, withURLParams(newRequest("GET", "/api/regulations/tst_register?at=2026-06-30", nil), "id", "tst_register")).
		Want(http.StatusOK).JSON(&got)
	if got.ID != "tst_register" || got.Version != "1.1.0" || got.AsOf != "2026-12-07" || got.At != "2026-06-30" {
		t.Fatalf("envelope = %+v", got)
	}
	if len(got.Rows) != 1 || got.Rows[0].ID != "TST-001" || got.Rows[0].Key == nil || *got.Rows[0].Key != "tst_limit" {
		t.Fatalf("rows on 30 June = %+v, want TST-001 with its key", got.Rows)
	}
	if got.Rows[0].EffectiveTo == nil || *got.Rows[0].EffectiveTo != "2026-06-30" {
		t.Fatalf("effective_to = %v, want 2026-06-30", got.Rows[0].EffectiveTo)
	}

	testutil.Call(t, testHandler.GetRegulation, withURLParams(newRequest("GET", "/api/regulations/tst_register?at=2026-07-01", nil), "id", "tst_register")).
		Want(http.StatusOK).JSON(&got)
	if len(got.Rows) != 1 || got.Rows[0].ID != "TST-002" || got.Rows[0].EffectiveTo != nil {
		t.Fatalf("rows on 1 July = %+v, want TST-002 only", got.Rows)
	}
}

func TestRegulationRowShowsTheRowsItReplaces(t *testing.T) {
	if testHandler == nil {
		t.Skip("database not available")
	}
	useRegulationTestRegister(t)
	prior := testHandler.FeatureFlags
	t.Cleanup(func() { testHandler.FeatureFlags = prior })
	testHandler.FeatureFlags = regulationFlags(true)

	var got struct {
		Row        regulationRowBody   `json:"row"`
		Superseded []regulationRowBody `json:"superseded"`
	}
	testutil.Call(t, testHandler.GetRegulationRow, withURLParams(newRequest("GET", "/api/regulations/tst_register/rows/TST-002", nil), "id", "tst_register", "rowId", "TST-002")).
		Want(http.StatusOK).JSON(&got)
	if got.Row.ID != "TST-002" || len(got.Row.Supersedes) != 1 || got.Row.Supersedes[0] != "TST-001" {
		t.Fatalf("row = %+v", got.Row)
	}
	if len(got.Superseded) != 1 || got.Superseded[0].ID != "TST-001" || got.Superseded[0].Status != "expired" {
		t.Fatalf("superseded = %+v, want TST-001 as it was", got.Superseded)
	}

	// A withdrawn row is still readable by its code.
	testutil.Call(t, testHandler.GetRegulationRow, withURLParams(newRequest("GET", "/api/regulations/tst_register/rows/TST-013", nil), "id", "tst_register", "rowId", "TST-013")).
		Want(http.StatusOK).JSON(&got)
	if got.Row.Status != "withdrawn" || got.Superseded == nil {
		t.Fatalf("withdrawn row = %+v superseded=%v", got.Row, got.Superseded)
	}
}

// Without `at`, the day is today in the workspace's zone (the quiet-hours zone), not in UTC.
func TestRegulationDefaultDayFollowsTheWorkspaceZone(t *testing.T) {
	if testHandler == nil {
		t.Skip("database not available")
	}
	useRegulationTestRegister(t)
	prior := testHandler.FeatureFlags
	t.Cleanup(func() { testHandler.FeatureFlags = prior })
	testHandler.FeatureFlags = regulationFlags(true)

	var zone string
	if err := testPool.QueryRow(t.Context(), `SELECT quiet_timezone FROM workspace WHERE id = $1`, testWorkspaceID).Scan(&zone); err != nil {
		t.Fatalf("read workspace zone: %v", err)
	}
	t.Cleanup(func() {
		testPool.Exec(t.Context(), `UPDATE workspace SET quiet_timezone = $2 WHERE id = $1`, testWorkspaceID, zone)
	})
	const kiritimati = "Pacific/Kiritimati" // UTC+14
	if _, err := testPool.Exec(t.Context(), `UPDATE workspace SET quiet_timezone = $2 WHERE id = $1`, testWorkspaceID, kiritimati); err != nil {
		t.Fatalf("set workspace zone: %v", err)
	}

	loc, err := time.LoadLocation(kiritimati)
	if err != nil {
		t.Skipf("zone data missing: %v", err)
	}
	want := time.Now().In(loc).Format("2006-01-02")
	var got regulationBody
	testutil.Call(t, testHandler.GetRegulation, withURLParams(newRequest("GET", "/api/regulations/tst_register", nil), "id", "tst_register")).
		Want(http.StatusOK).JSON(&got)
	if got.At != want {
		t.Fatalf("default at = %s, want today in %s = %s", got.At, kiritimati, want)
	}
}
