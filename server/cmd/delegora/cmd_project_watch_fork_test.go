package main

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestProjectWatchTable(t *testing.T) {
	var resp map[string]any
	if err := json.Unmarshal([]byte(`{"enabled":true,"state":"stalled","findings":[
		{"identifier":"ABC-1","kind":"run_ended_open","since":"2026-12-01T08:00:00Z","next_step":"lead"},
		{"identifier":"ABC-2","kind":"made_up_later","since":"2026-12-01T09:00:00Z","next_step":"person"}]}`), &resp); err != nil {
		t.Fatal(err)
	}
	headers, rows := projectWatchTable(resp)
	if want := []string{"ISSUE", "CAUSE", "SINCE", "NEXT STEP"}; !reflect.DeepEqual(headers, want) {
		t.Errorf("headers = %v, want %v", headers, want)
	}
	want := [][]string{
		{"ABC-1", "The last run ended but the issue is still open", "2026-12-01T08:00:00Z", "lead"},
		{"ABC-2", "Unknown cause (made_up_later)", "2026-12-01T09:00:00Z", "person"},
	}
	if !reflect.DeepEqual(rows, want) {
		t.Errorf("rows = %v, want %v", rows, want)
	}
}

func TestProjectWatchSummary(t *testing.T) {
	for raw, want := range map[string]string{
		`{"enabled":false}`: "The project watch is off.",
		`{"enabled":true,"monitoring_stopped":true,"state":"healthy"}`:         "The watch has stopped: the list may be out of date.",
		`{"enabled":true,"monitoring_stopped":false,"state":"waiting_person"}`: "State: waiting_person",
	} {
		var resp map[string]any
		if err := json.Unmarshal([]byte(raw), &resp); err != nil {
			t.Fatal(err)
		}
		if got := projectWatchSummary(resp); got != want {
			t.Errorf("summary of %s = %q, want %q", raw, got, want)
		}
	}
}
