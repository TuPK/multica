package service

import (
	"context"
	"testing"
	"time"

	"github.com/TuPK/multica/server/internal/util"
)

// TestRetroFilesNoLessonIssue: a retrospective that fires files only the retrospective issue. The
// lesson is written to the lessons base at once (durable spec 9.2), so no seat is asked to write one.
func TestRetroFilesNoLessonIssue(t *testing.T) {
	df := newDossierFixture(t, true)
	df.cleanLessonIssues(t)
	df.Cleanup(t, `DELETE FROM retro_trigger WHERE workspace_id = $1`, df.WorkspaceID)
	df.Cleanup(t, `DELETE FROM issue WHERE workspace_id = $1 AND title LIKE 'Retrospective:%'`, df.WorkspaceID)

	rs := &RetroService{
		Queries: df.q,
		Issues:  df.svc.Issues,
		Now:     func() time.Time { return time.Date(2026, 11, 25, 9, 0, 0, 0, time.UTC) },
	}
	c := RetroCandidate{
		Trigger:       RetroTriggerAgentFailures,
		SubjectType:   RetroSubjectAgent,
		SubjectID:     util.MustParseUUID(df.seat),
		Name:          "dossier seat",
		LeaderAgentID: util.MustParseUUID(df.seat),
		Evidence:      []string{"three failures in a week"},
	}
	fired, err := rs.fire(context.Background(), df.ws, c, rs.now())
	if err != nil {
		t.Fatalf("fire: %v", err)
	}
	if !fired {
		t.Fatal("retrospective did not fire")
	}
	if got := df.lessonIssues(t); got != 0 {
		t.Errorf("lesson issues = %d, want 0", got)
	}
}
