package main

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func stalledFlagCondition(t *testing.T, args ...string) (string, error) {
	t.Helper()
	cmd, _, err := newIssueWakeupCommand().Find([]string{"create"})
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.ParseFlags(args); err != nil {
		t.Fatal(err)
	}
	condition, err := wakeupConditionFromFlags(context.Background(), cmd, nil)
	if err != nil {
		return "", err
	}
	raw, _ := json.Marshal(condition)
	return string(raw), nil
}

func TestUntilStalledBuildsCondition(t *testing.T) {
	for want, args := range map[string][]string{
		`{"idle_minutes":30,"type":"stalled"}`: {"--until-stalled", "--idle-minutes", "30"},
		`{"type":"stalled"}`:                   {"--until-stalled"},
	} {
		if got, err := stalledFlagCondition(t, args...); err != nil || got != want {
			t.Fatalf("%v built %s (%v), want %s", args, got, err, want)
		}
	}
}

func TestIdleMinutesNeedsUntilStalled(t *testing.T) {
	_, err := stalledFlagCondition(t, "--idle-minutes", "30")
	if err == nil || err.Error() != "--idle-minutes requires --until-stalled" {
		t.Fatalf("err = %v", err)
	}
}

func TestUntilStalledConflictsWithOtherCondition(t *testing.T) {
	_, err := stalledFlagCondition(t, "--until-stalled", "--until-children-done")
	if err == nil || !strings.Contains(err.Error(), "one --until-*") {
		t.Fatalf("err = %v", err)
	}
}
