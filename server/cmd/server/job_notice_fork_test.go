package main

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/TuPK/multica/server/internal/events"
	"github.com/TuPK/multica/server/internal/featureflags"
	"github.com/TuPK/multica/server/internal/handler"
	"github.com/TuPK/multica/server/internal/integrations/channel"
	"github.com/TuPK/multica/server/internal/service"
	"github.com/TuPK/multica/server/internal/testutil"
	db "github.com/TuPK/multica/server/pkg/db/generated"
	"github.com/TuPK/multica/server/pkg/featureflag"
	"github.com/TuPK/multica/server/pkg/protocol"
)

func TestJobNoticeIssueFields(t *testing.T) {
	for _, tc := range []struct {
		name                 string
		in                   any
		id, status, category string
		ok                   bool
	}{
		{"http response", handler.IssueResponse{ID: "i1", Status: "in_review", StatusCategory: "in_review"}, "i1", "in_review", "in_review", true},
		{"background map", map[string]any{"id": "i2", "status": "qa", "status_category": "done"}, "i2", "qa", "done", true},
		{"map without a category", map[string]any{"id": "i3", "status": "blocked"}, "i3", "blocked", "", true},
		{"no id", handler.IssueResponse{Status: "done"}, "", "done", "", false},
		{"no status", map[string]any{"id": "i4"}, "i4", "", "", false},
		{"not an issue", "issue", "", "", "", false},
		{"nil", nil, "", "", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			id, status, category, ok := jobNoticeIssueFields(tc.in)
			if id != tc.id || status != tc.status || category != tc.category || ok != tc.ok {
				t.Fatalf("got (%q, %q, %q, %v), want (%q, %q, %q, %v)", id, status, category, ok, tc.id, tc.status, tc.category, tc.ok)
			}
		})
	}
}

// jobNoticeOutage is a chat platform that is down: every send fails and the
// calls are counted.
type jobNoticeOutage struct{ calls atomic.Int32 }

func (n *jobNoticeOutage) Send(context.Context, channel.Binding, channel.Message) error {
	n.calls.Add(1)
	return errors.New("platform: 503 Service Unavailable")
}

// TestJobNoticeListener_StatusChangeQueuesOneRowAndNeverWaitsOnTheChat: the
// issue:updated listener only queues rows, an event that is not a status change
// queues nothing, and a status that flips back adds nothing.
func TestJobNoticeListener_StatusChangeQueuesOneRowAndNeverWaitsOnTheChat(t *testing.T) {
	fx := workspaceFixture(t)
	queries := db.New(testPool)
	stamp := time.Now().UnixNano()
	ws := fx.Workspace(t, "Job notice listener", "job-notice-listener-"+uuid.NewString())
	owner := fx.User(t, "Owner", fmt.Sprintf("job-notice-owner-%d@example.com", stamp))
	fx.Member(t, ws, owner, "owner")
	fx.WorkspaceID, fx.UserID = ws, owner
	installation := fx.Insert(t, "channel_installation", testutil.Cols{
		"workspace_id": ws, "agent_id": uuid.NewString(), "channel_type": "zalo", "installer_user_id": owner,
		"status": "active", "config": fmt.Sprintf(`{"app_id":"listener-bot-%d"}`, stamp),
	})
	fx.Insert(t, "channel_user_binding", testutil.Cols{
		"workspace_id": ws, "multica_user_id": owner, "installation_id": installation,
		"channel_type": "zalo", "channel_user_id": "listener-chat",
	})
	issue := fx.Issue(t, "Listener job", testutil.Cols{"requester_user_id": owner})
	fx.Cleanup(t, "DELETE FROM job_notice_delivery WHERE workspace_id = $1", ws)

	provider := featureflag.NewStaticProvider()
	provider.Set(featureflags.ZaloChannel, featureflag.Rule{Default: true})
	svc := service.NewJobNoticeService(queries, testPool, "https://app.example", featureflag.NewService(provider))
	down := &jobNoticeOutage{}
	svc.RegisterNotifier("zalo", down)
	bus := events.New()
	registerJobNoticeListeners(bus, svc)

	count := func() int {
		return fx.Count(t, "SELECT count(*) FROM job_notice_delivery WHERE issue_id = $1", issue)
	}
	publish := func(changed bool, status string) {
		bus.Publish(events.Event{
			Type: protocol.EventIssueUpdated, WorkspaceID: ws, ActorType: "member", ActorID: owner,
			Payload: map[string]any{
				"issue":          handler.IssueResponse{ID: issue, WorkspaceID: ws, Status: status, StatusCategory: status},
				"status_changed": changed,
			},
		})
	}

	publish(false, "in_review") // an edit of an issue already in review
	if count() != 0 {
		t.Fatal("an event that is not a status change queued a notice")
	}
	publish(true, "in_progress")
	if count() != 0 {
		t.Fatal("a status that announces nothing queued a notice")
	}
	publish(true, "in_review")
	publish(true, "in_progress")
	publish(true, "in_review")
	if count() != 1 {
		t.Fatalf("rows = %d after flipping in and out of review, want 1", count())
	}
	if down.calls.Load() != 0 {
		t.Fatalf("publish reached the chat %d times; sends belong to the retry job", down.calls.Load())
	}

	// The retry job runs during the outage: it records the failure and returns
	// without an error, and the job's status is untouched.
	if err := svc.Deliver(context.Background()); err != nil {
		t.Fatalf("Deliver returned an error for a platform outage: %v", err)
	}
	var state string
	var attempts int
	if err := testPool.QueryRow(context.Background(),
		`SELECT state, attempts FROM job_notice_delivery WHERE issue_id = $1`, issue).Scan(&state, &attempts); err != nil {
		t.Fatal(err)
	}
	if state != "pending" || attempts != 1 || down.calls.Load() != 1 {
		t.Fatalf("after one failed send: state=%q attempts=%d calls=%d", state, attempts, down.calls.Load())
	}
}
