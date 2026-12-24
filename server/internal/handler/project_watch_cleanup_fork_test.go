package handler

import (
	"net/http"
	"testing"

	"github.com/TuPK/multica/server/internal/testutil"
)

// watchFindingRow inserts an open finding of the project watch.
func watchFindingRow(t *testing.T, project, issue string, over ...testutil.Cols) string {
	t.Helper()
	cols := testutil.Cols{
		"id": testutil.Raw("gen_random_uuid()"), "workspace_id": testWorkspaceID, "project_id": project, "issue_id": issue,
		"kind": "run_ended_open", "first_seen_at": testutil.Raw("now()"),
	}
	for _, o := range over {
		for k, v := range o {
			cols[k] = v
		}
	}
	return dbfx.Insert(t, "project_watch_finding", cols)
}

func watchRow(t *testing.T, project string, cols testutil.Cols) {
	t.Helper()
	row := testutil.Cols{"project_id": project, "workspace_id": testWorkspaceID, "evaluated_at": testutil.Raw("now()")}
	for k, v := range cols {
		row[k] = v
	}
	dbfx.InsertNoID(t, "project_watch", row, "project_id = $1", project)
}

func TestProjectWatchCleanupOnIssueDelete(t *testing.T) {
	project := dbfx.Project(t, "watched")
	gone := dbfx.Issue(t, "gone", testutil.Cols{"project_id": project})
	kept := dbfx.Issue(t, "kept", testutil.Cols{"project_id": project})
	watchFindingRow(t, project, gone)
	watchFindingRow(t, project, kept)

	testutil.Call(t, testHandler.DeleteIssue, withURLParam(newRequest("DELETE", "/api/issues/"+gone, nil), "id", gone)).Want(http.StatusNoContent)

	if n := dbfx.Count(t, "SELECT count(*) FROM project_watch_finding WHERE issue_id=$1", gone); n != 0 {
		t.Errorf("%d findings of the deleted issue remain", n)
	}
	if n := dbfx.Count(t, "SELECT count(*) FROM project_watch_finding WHERE issue_id=$1", kept); n != 1 {
		t.Errorf("findings of the other issue = %d, want 1", n)
	}
}

func TestProjectWatchCleanupOnProjectDelete(t *testing.T) {
	gone, kept := dbfx.Project(t, "gone"), dbfx.Project(t, "kept")
	for _, project := range []string{gone, kept} {
		watchRow(t, project, nil)
		watchFindingRow(t, project, dbfx.Issue(t, "work", testutil.Cols{"project_id": project}))
	}

	testutil.Call(t, testHandler.DeleteProject, withURLParam(newRequest("DELETE", "/api/projects/"+gone, nil), "id", gone)).Want(http.StatusNoContent)

	for project, want := range map[string]int{gone: 0, kept: 1} {
		if n := dbfx.Count(t, "SELECT count(*) FROM project_watch WHERE project_id=$1", project); n != want {
			t.Errorf("project_watch rows = %d, want %d", n, want)
		}
		if n := dbfx.Count(t, "SELECT count(*) FROM project_watch_finding WHERE project_id=$1", project); n != want {
			t.Errorf("findings = %d, want %d", n, want)
		}
	}
}
