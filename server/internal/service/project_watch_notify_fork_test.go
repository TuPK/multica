package service

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/TuPK/multica/server/internal/testutil"
)

type watchNoticeRow struct {
	Person, Issue, Title string
	Details              watchNoticeDetails
	Archived, Snoozed    bool
}

func (c actClock) notices(t *testing.T) []watchNoticeRow {
	t.Helper()
	rows, err := c.Pool.Query(context.Background(), `SELECT recipient_id::text, COALESCE(issue_id::text,''), title, details, archived, COALESCE(snoozed_until > now(), false)
		FROM inbox_item WHERE workspace_id=$1 AND type='project_stalled' ORDER BY created_at, id`, c.WorkspaceID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []watchNoticeRow
	for rows.Next() {
		var n watchNoticeRow
		var raw []byte
		if err := rows.Scan(&n.Person, &n.Issue, &n.Title, &raw, &n.Archived, &n.Snoozed); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(raw, &n.Details); err != nil {
			t.Fatal(err)
		}
		out = append(out, n)
	}
	return out
}

func (c actClock) tell(t *testing.T, reason string) bool {
	t.Helper()
	c.Cleanup(t, "DELETE FROM inbox_item WHERE workspace_id=$1", c.WorkspaceID)
	action := watchAction{Kind: actNotify, Reason: reason}
	for _, f := range c.findings(t) {
		action.Findings = append(action.Findings, f.ID)
	}
	did, err := c.s.notify(context.Background(), c.projectRow(t), action)
	if err != nil {
		t.Fatal(err)
	}
	return did
}

func TestNotifyPicksFirstPersonWhoSeesTheProject(t *testing.T) {
	c := newActClock(t)
	assignee, requester, lead, creator := c.member(t, "assignee"), c.member(t, "requester"), c.member(t, "lead"), c.member(t, "creator")
	issue := c.issue(t, "a person's", testutil.Cols{"assignee_type": "member", "assignee_id": assignee, "creator_type": "member", "creator_id": requester})
	c.watchFixture.run(t, issue, "completed")
	c.Exec(t, "UPDATE project SET lead_type='member', lead_id=$2, creator_type='member', creator_id=$3 WHERE id=$1", c.project, lead, creator)
	c.confirmed(t, watchPersonAssigned)
	for _, want := range []string{assignee, requester, lead, creator, c.UserID} {
		if !c.tell(t, watchReasonPersonWait) {
			t.Fatal("nobody was told")
		}
		rows := c.notices(t)
		if got := rows[len(rows)-1]; got.Person != want || got.Issue != issue || got.Title != "a person's" {
			t.Errorf("told %+v, want %s", got, want)
		}
		if want != c.UserID {
			c.Exec(t, "DELETE FROM member WHERE workspace_id=$1 AND user_id=$2", c.WorkspaceID, want)
		}
	}
}

func TestNotifyHidesPrivateProjectNames(t *testing.T) {
	c := newActClock(t)
	member := c.member(t, "insider")
	issue := c.issue(t, "secret plan", testutil.Cols{"creator_type": "member", "creator_id": c.UserID})
	c.watchFixture.run(t, issue, "completed")
	c.Exec(t, "UPDATE project SET visibility='private', title='secret project', lead_type='member', lead_id=$2, creator_type='member', creator_id=$3 WHERE id=$1", c.project, member, c.UserID)
	c.InsertNoID(t, "project_member", testutil.Cols{"project_id": c.project, "user_id": member, "workspace_id": c.WorkspaceID}, "project_id=$1", c.project)
	c.confirmed(t, watchRunEndedOpen)
	c.tell(t, watchReasonNoLead)
	if rows := c.notices(t); len(rows) != 1 || rows[0].Person != member {
		t.Fatalf("told %+v, want the member of the project only", rows)
	}
	c.Exec(t, "DELETE FROM project_member WHERE project_id=$1", c.project)
	c.tell(t, watchReasonNoLead)
	rows := c.notices(t)
	if len(rows) != 2 {
		t.Fatalf("%d notices, want one more to the owner", len(rows))
	}
	got := rows[1]
	if got.Person != c.UserID || got.Issue != "" || strings.Contains(got.Title, "secret") || got.Details.ProjectID != "" || len(got.Details.Issues) != 0 {
		t.Errorf("the owner, who cannot see the project, was told %+v", got)
	}
}

func TestNotifyOncePerProject(t *testing.T) {
	c := newActClock(t)
	for range 7 {
		c.stall(t)
	}
	c.look(t)
	c.pass(t, 20*time.Minute)
	if !c.tell(t, watchReasonProjectIdle) {
		t.Fatal("nobody was told")
	}
	rows := c.notices(t)
	if len(rows) != 1 || rows[0].Details.Total != 7 || len(rows[0].Details.Issues) != watchNoticeIssues || rows[0].Details.Issues[0].Kind != "run_ended_open" ||
		!rows[0].Details.SuggestPause || rows[0].Details.ProjectID != c.project {
		t.Errorf("notices = %+v, want one for 7 issues that names 5", rows)
	}
	if w := c.state(t); w.NotifyCount != 1 || !w.NotifiedAt.Time.Equal(watchTime(c.now).Time) {
		t.Errorf("notify_count %d at %v", w.NotifyCount, w.NotifiedAt.Time)
	}
	for _, f := range c.findings(t) {
		if !f.ToldAt.Valid {
			t.Error("a finding of the notice is not marked as told")
		}
	}
}

func TestNotifyJoinsASnooze(t *testing.T) {
	c := newActClock(t)
	c.stall(t)
	c.look(t)
	c.pass(t, 20*time.Minute)
	c.tell(t, watchReasonNoLead)
	c.Exec(t, "UPDATE inbox_item SET snoozed_until=now()+interval '2 days', snoozed_at=now() WHERE workspace_id=$1", c.WorkspaceID)
	c.tell(t, watchReasonNoLead)
	if rows := c.notices(t); len(rows) != 2 || !rows[1].Snoozed {
		t.Errorf("the reminder does not join the snooze: %+v", rows)
	}
}

func TestClearNoticeArchivesIt(t *testing.T) {
	c := newActClock(t)
	c.stall(t)
	c.look(t)
	c.pass(t, 20*time.Minute)
	c.tell(t, watchReasonNoLead)
	if err := c.s.clearNotice(context.Background(), c.projectRow(t)); err != nil {
		t.Fatal(err)
	}
	if rows := c.notices(t); len(rows) != 1 || !rows[0].Archived {
		t.Errorf("notices = %+v, want one that is archived", rows)
	}
	if w := c.state(t); w.NotifyCount != 0 || w.NotifiedAt.Valid {
		t.Errorf("notify_count = %d, notified_at set %v", w.NotifyCount, w.NotifiedAt.Valid)
	}
}

func TestNotifyReportsAFailingWatch(t *testing.T) {
	c := newActClock(t)
	c.stall(t)
	c.look(t)
	c.Cleanup(t, "DELETE FROM inbox_item WHERE workspace_id=$1", c.WorkspaceID)
	since := c.now
	c.Exec(t, "UPDATE project_watch SET last_error='x', error_since=$2 WHERE project_id=$1", c.project, pgtype.Timestamptz{Time: since, Valid: true})
	for _, step := range []struct {
		after time.Duration
		want  int
	}{{29 * time.Minute, 0}, {30 * time.Minute, 1}, {24 * time.Hour, 1}, {25 * time.Hour, 2}} {
		c.now = since.Add(step.after)
		if _, err := c.s.notifyFailing(context.Background(), c.projectRow(t)); err != nil {
			t.Fatal(err)
		}
		if rows := c.notices(t); len(rows) != step.want {
			t.Errorf("%d notices after %v, want %d", len(rows), step.after, step.want)
		} else if len(rows) > 0 && (rows[0].Person != c.UserID || rows[0].Title != "watched" || rows[0].Details.Reason != watchReasonFailing) {
			t.Errorf("notice = %+v", rows[0])
		}
	}
}
