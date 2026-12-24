package handler

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/TuPK/multica/server/internal/featureflags"
	"github.com/TuPK/multica/server/internal/testutil"
	"github.com/TuPK/multica/server/pkg/featureflag"
)

// watchHandler is the test handler with the project watch flag set.
func watchHandler(on bool) *Handler {
	flags := featureflag.NewStaticProvider()
	flags.Set(featureflags.ProjectWatch, featureflag.Rule{Default: on})
	h := *testHandler
	h.FeatureFlags = featureflag.NewService(flags)
	return &h
}

func readWatch(t *testing.T, h *Handler, project string) ProjectWatchResponse {
	t.Helper()
	var out ProjectWatchResponse
	testutil.Call(t, h.GetProjectWatch, withURLParam(newRequest("GET", "/api/projects/"+project+"/watch", nil), "id", project)).Want(http.StatusOK).JSON(&out)
	return out
}

func TestProjectWatchListsConfirmedFindings(t *testing.T) {
	project := dbfx.Project(t, "watched")
	watchRow(t, project, testutil.Cols{"state": "stalled"})
	issue := func(title string) string { return dbfx.Issue(t, title, testutil.Cols{"project_id": project}) }
	add := func(title, kind, state string, over testutil.Cols) string {
		cols := testutil.Cols{"kind": kind, "detail": testutil.Raw(`'{"state":"` + state + `","behind":3}'::jsonb`), "confirmed_at": testutil.Raw("now()")}
		for k, v := range over {
			cols[k] = v
		}
		id := issue(title)
		watchFindingRow(t, project, id, cols)
		return id
	}
	stalled := add("stands still", "run_ended_open", "stalled", testutil.Cols{"lead_wakes": 1, "first_seen_at": testutil.Raw("now()-interval '3 hours'")})
	add("needs a person", "person_assigned", "person", testutil.Cols{"first_seen_at": testutil.Raw("now()-interval '2 hours'")})
	add("runs long", "run_too_long", "live", testutil.Cols{"first_seen_at": testutil.Raw("now()-interval '1 hour'")})
	add("too young", "run_failed", "stalled", testutil.Cols{"confirmed_at": nil})
	add("over", "run_failed", "stalled", testutil.Cols{"resolved_at": testutil.Raw("now()")})

	got := readWatch(t, watchHandler(true), project)
	if !got.Enabled || got.Acting || got.State != "stalled" || got.MonitoringStopped || got.EvaluatedAt == nil {
		t.Errorf("watch = %+v", got)
	}
	if len(got.Findings) != 3 {
		t.Fatalf("%d findings, want the 3 confirmed open ones", len(got.Findings))
	}
	for i, want := range []struct{ title, kind, group, next string }{
		{"stands still", "run_ended_open", "stalled", "lead"}, {"needs a person", "person_assigned", "person", "person"}, {"runs long", "run_too_long", "warning", "person"},
	} {
		f := got.Findings[i]
		if f.Title != want.title || f.Kind != want.kind || f.Group != want.group || f.NextStep != want.next || f.Behind != 3 {
			t.Errorf("finding %d = %+v, want %+v", i, f, want)
		}
	}
	if f := got.Findings[0]; f.IssueID != stalled || f.Identifier == "" || f.LeadWakes != 1 || f.Since == "" {
		t.Errorf("finding = %+v", f)
	}
}

func TestProjectWatchReportsStoppedMonitoring(t *testing.T) {
	for _, tc := range []struct {
		state string
		ago   time.Duration
		want  bool
	}{{"healthy", 9 * time.Minute, false}, {"healthy", 11 * time.Minute, true}, {"finished", time.Hour, false}, {"held", time.Hour, false}} {
		project := dbfx.Project(t, "watched")
		watchRow(t, project, testutil.Cols{"state": tc.state, "evaluated_at": time.Now().Add(-tc.ago)})
		if got := readWatch(t, watchHandler(true), project); got.MonitoringStopped != tc.want {
			t.Errorf("%s read %s ago: monitoring_stopped = %v, want %v", tc.state, tc.ago, got.MonitoringStopped, tc.want)
		}
	}
}

func TestProjectWatchOffOrNotYetRead(t *testing.T) {
	project := dbfx.Project(t, "watched")
	if got := readWatch(t, watchHandler(true), project); !got.Enabled || got.State != "finished" || got.EvaluatedAt != nil || got.MonitoringStopped {
		t.Errorf("a project without agent work = %+v", got)
	}
	watchRow(t, project, testutil.Cols{"state": "stalled"})
	if got := readWatch(t, watchHandler(false), project); got.Enabled || got.Findings == nil || len(got.Findings) != 0 {
		t.Errorf("with the flag off = %+v", got)
	}
}

func TestProjectWatchHidesPrivateProject(t *testing.T) {
	project := dbfx.Project(t, "private", testutil.Cols{"visibility": "private"})
	req := withURLParam(newRequest("GET", "/api/projects/"+project+"/watch", nil), "id", project)
	w := httptest.NewRecorder()
	watchHandler(true).GetProjectWatch(w, req)
	if w.Code != http.StatusNotFound {
		t.Errorf("status = %d, want 404", w.Code)
	}
}

func TestProjectWatchReportsFailingMonitoring(t *testing.T) {
	project := dbfx.Project(t, "watched")
	watchRow(t, project, testutil.Cols{"state": "healthy", "last_error": "x", "error_since": testutil.Raw("now()-interval '11 minutes'")})
	if got := readWatch(t, watchHandler(true), project); !got.MonitoringStopped {
		t.Error("every read failed for 11 minutes and the page calls the project healthy")
	}
}

func TestProjectWatchHidesIssueThatLeftTheProject(t *testing.T) {
	project := dbfx.Project(t, "watched")
	watchRow(t, project, testutil.Cols{"state": "stalled"})
	issue := dbfx.Issue(t, "moved away", testutil.Cols{"project_id": dbfx.Project(t, "private", testutil.Cols{"visibility": "private"})})
	watchFindingRow(t, project, issue, testutil.Cols{"detail": testutil.Raw(`'{"state":"stalled"}'::jsonb`), "confirmed_at": testutil.Raw("now()")})
	if got := readWatch(t, watchHandler(true), project); len(got.Findings) != 0 {
		t.Errorf("the project shows an issue of another project: %+v", got.Findings)
	}
}
