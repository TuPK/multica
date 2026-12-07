package service

import (
	"reflect"
	"testing"
	"time"
)

// A register of test rows (TST-*). The codes and values are fixtures, never legal values (P11).
const tstRegisters = `{
  "tst_register": {
    "version": "1.1.0",
    "as_of": "2026-12-07",
    "jurisdiction": "TST",
    "domain": "tst_domain",
    "rows": [
      {"id": "TST-001", "topic": "threshold", "key": "tst_limit", "text": "Limit one.",
       "value": {"type": "money", "amount": 100}, "basis": [{"doc": "Test doc", "article": "1", "url": "https://example.test/a"}],
       "effective_from": "2026-01-01", "effective_to": "2026-06-30", "checked_at": "2026-12-01",
       "changed_in": "1.0.0", "status": "expired"},
      {"id": "TST-002", "topic": "threshold", "key": "tst_limit", "text": "Limit two.",
       "basis": [{"doc": "Test doc", "url": "https://example.test/b"}],
       "effective_from": "2026-07-01", "checked_at": "2026-12-01", "supersedes": ["TST-001"],
       "changed_in": "1.1.0", "status": "active"},
      {"id": "TST-012", "topic": "rate", "text": "Rate twelve.",
       "basis": [{"doc": "Test doc", "url": "https://example.test/c"}],
       "effective_from": "2026-01-01", "checked_at": "2026-12-01", "changed_in": "1.0.0", "status": "active"},
      {"id": "TST-013", "topic": "other", "text": "Withdrawn row.",
       "basis": [{"doc": "Test doc", "url": "https://example.test/d"}],
       "effective_from": "2026-01-01", "checked_at": "2026-12-01", "changed_in": "1.1.0", "status": "withdrawn"}
    ]
  }
}`

func loadTestRegister(t *testing.T) Regulation {
	t.Helper()
	regs, err := LoadRegulations([]byte(tstRegisters))
	if err != nil {
		t.Fatalf("LoadRegulations: %v", err)
	}
	reg, ok := regs["tst_register"]
	if !ok {
		t.Fatal("tst_register missing after load")
	}
	return reg
}

func day(s string) time.Time {
	d, err := time.Parse("2006-01-02", s)
	if err != nil {
		panic(err)
	}
	return d
}

func rowIDs(rows []RegulationRow) []string {
	var out []string
	for _, r := range rows {
		out = append(out, r.ID)
	}
	return out
}

func TestRowsAtBoundaries(t *testing.T) {
	reg := loadTestRegister(t)
	cases := []struct {
		name string
		day  string
		want []string
	}{
		{"before the first day of a row", "2025-12-31", nil},
		{"first day of the row is included", "2026-01-01", []string{"TST-001", "TST-012"}},
		{"last day of the first row is included", "2026-06-30", []string{"TST-001", "TST-012"}},
		{"the day after the last day hands over to the successor", "2026-07-01", []string{"TST-002", "TST-012"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := rowIDs(reg.RowsAt(day(tc.day))); !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("RowsAt(%s) = %v, want %v", tc.day, got, tc.want)
			}
		})
	}
}

func TestRowsAtUsesTheCalendarDayOfTheInstant(t *testing.T) {
	reg := loadTestRegister(t)
	// 23:30 in UTC+7 on 30 June is still 30 June in that zone; the day is read from the value as given.
	late := time.Date(2026, 6, 30, 23, 30, 0, 0, time.FixedZone("UTC+7", 7*3600))
	if got := rowIDs(reg.RowsAt(late)); !reflect.DeepEqual(got, []string{"TST-001", "TST-012"}) {
		t.Fatalf("RowsAt(30 June 23:30 UTC+7) = %v", got)
	}
}

func TestRowsAtSkipsWithdrawn(t *testing.T) {
	reg := loadTestRegister(t)
	for _, row := range reg.RowsAt(day("2026-12-07")) {
		if row.ID == "TST-013" {
			t.Fatal("a withdrawn row must not hold on any day")
		}
	}
	if row, ok := reg.Row("TST-013"); !ok || row.Status != rowStatusWithdrawn {
		t.Fatal("Row must still return a withdrawn row, so a citation of it can be shown as withdrawn")
	}
}

func TestChangedSinceSkippedVersion(t *testing.T) {
	reg := loadTestRegister(t)
	// A workspace that saw 1.0.0 and missed 1.1.0 still learns every row that changed after 1.0.0.
	if got := rowIDs(reg.ChangedSince("1.0.0")); !reflect.DeepEqual(got, []string{"TST-002", "TST-013"}) {
		t.Fatalf("ChangedSince(1.0.0) = %v", got)
	}
	if got := reg.ChangedSince("1.1.0"); len(got) != 0 {
		t.Fatalf("ChangedSince(1.1.0) = %v, want none", rowIDs(got))
	}
}

func TestLoadRegulationsEmptyWhenNotBuilt(t *testing.T) {
	for _, raw := range [][]byte{nil, {}} {
		regs, err := LoadRegulations(raw)
		if err != nil {
			t.Fatalf("empty input: %v", err)
		}
		if regs == nil || len(regs) != 0 {
			t.Fatalf("empty input should give an empty, non-nil map, got %v", regs)
		}
	}
	if _, err := LoadRegulations([]byte(`{"tst": {"as_of": "2026-02-30"}}`)); err == nil {
		t.Fatal("a day that does not exist must be refused")
	}
}

func TestCompareSemver(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"1.0.0", "1.0.0", 0},
		{"1.10.0", "1.9.0", 1},
		{"1.0.0", "1.0.1", -1},
		{"2.0.0", "1.99.99", 1},
		{"1.0.0-alpha", "1.0.0", -1},
		{"1.0.0-alpha.2", "1.0.0-alpha.10", -1},
		{"1.0.0-alpha", "1.0.0-beta", -1},
		{"1.0.0-1", "1.0.0-alpha", -1},
		{"not a version", "1.0.0", -1},
	}
	for _, tc := range cases {
		if got := CompareSemver(tc.a, tc.b); got != tc.want {
			t.Errorf("CompareSemver(%q, %q) = %d, want %d", tc.a, tc.b, got, tc.want)
		}
	}
}

func TestMatchRowCodeWholeCode(t *testing.T) {
	cases := []struct {
		text, code string
		want       bool
	}{
		{"see TST-012 for the rate", "TST-012", true},
		{"TST-012", "TST-012", true},
		{"(TST-012).", "TST-012", true},
		{"see TST-0123", "TST-012", false},
		{"see TST-012-3", "TST-012", false},
		{"see XTST-012", "TST-012", false},
		{"see ĐTST-012", "TST-012", false},
		{"TST-012@1.0.0", "TST-012", true},
		{"nothing here", "TST-012", false},
	}
	for _, tc := range cases {
		if got := MatchRowCode(tc.text, tc.code); got != tc.want {
			t.Errorf("MatchRowCode(%q, %q) = %v, want %v", tc.text, tc.code, got, tc.want)
		}
	}
}

func TestCitedCodesWithAndWithoutVersion(t *testing.T) {
	reg := loadTestRegister(t)
	text := "Rate per TST-012@1.0.0, limit TST-001, again TST-012@1.0.0 and TST-0123 is not a row. Also TST-012."
	got := CitedCodes(text, reg)
	want := []RowCitation{
		{Code: "TST-012", Version: "1.0.0"},
		{Code: "TST-001"},
		{Code: "TST-012"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("CitedCodes = %+v, want %+v", got, want)
	}
	// "@latest" is not a version, so the citation carries none; a trailing dot ends the version.
	got = CitedCodes("TST-012@latest and TST-013@1.1.0.", reg)
	if want := []RowCitation{{Code: "TST-012"}, {Code: "TST-013", Version: "1.1.0"}}; !reflect.DeepEqual(got, want) {
		t.Fatalf("CitedCodes = %+v, want %+v", got, want)
	}
}
