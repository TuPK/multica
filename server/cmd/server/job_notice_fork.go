package main

import (
	"context"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/TuPK/multica/server/internal/events"
	"github.com/TuPK/multica/server/internal/handler"
	"github.com/TuPK/multica/server/internal/integrations/zalo"
	"github.com/TuPK/multica/server/internal/scheduler"
	"github.com/TuPK/multica/server/internal/service"
	"github.com/TuPK/multica/server/internal/util"
	db "github.com/TuPK/multica/server/pkg/db/generated"
	"github.com/TuPK/multica/server/pkg/protocol"
)

// The fork's job notice wiring (phase 3 spec 5.3). main.go reaches this file
// through one line: registerForkJobNotice, next to the brief push registration.

// jobNoticeQueueTimeout bounds the row writes one status change makes.
const jobNoticeQueueTimeout = 10 * time.Second

// registerForkJobNotice builds the job notice service, gives it the Zalo
// notifier, runs its retry job and queues notices from issue status changes.
// Without Zalo configured (no DELEGORA_ZALO_SECRET_KEY) there is nothing to send
// through, and nothing is registered. Whether notices run is still decided by the
// zalo_channel flag, each time one would be queued or sent.
//
// The notifier is not registered with the brief push: spec 6 sends job notices
// over Zalo and nothing else.
func registerForkJobNotice(schedulerMgr *scheduler.Manager, bus *events.Bus, queries *db.Queries, pool *pgxpool.Pool, h *handler.Handler) {
	if h.Zalo == nil || h.Zalo.Notifier == nil {
		return
	}
	svc := service.NewJobNoticeService(queries, pool, appURLFromEnv(), h.FeatureFlags)
	svc.RegisterNotifier(zalo.TypeZalo, h.Zalo.Notifier)
	// Every 30 seconds: sends the notices that are due. The rows are queued by the
	// issue:updated listener below.
	if err := schedulerMgr.Register(scheduler.JobNoticeDispatchJob(svc)); err != nil {
		slog.Error("scheduler: register job notice dispatch", "error", err)
	}
	registerJobNoticeListeners(bus, svc)
}

// registerJobNoticeListeners queues a notice when an issue changes status. The
// listener writes rows and does no network I/O: a chat platform's latency or
// failure never reaches the status change, and the retry job does the sending. A
// failed insert is logged and the status change stands.
func registerJobNoticeListeners(bus *events.Bus, svc *service.JobNoticeService) {
	bus.Subscribe(protocol.EventIssueUpdated, func(e events.Event) {
		payload, ok := e.Payload.(map[string]any)
		if !ok {
			return
		}
		if changed, _ := payload["status_changed"].(bool); !changed {
			return
		}
		issueID, status, category, ok := jobNoticeIssueFields(payload["issue"])
		if !ok {
			return
		}
		id, err := util.ParseUUID(issueID)
		if err != nil {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), jobNoticeQueueTimeout)
		defer cancel()
		if err := svc.OnIssueStatus(ctx, id, status, category); err != nil {
			slog.Error("issue:updated job notice: could not queue notice", "issue_id", issueID, "error", err)
		}
	})
}

// jobNoticeIssueFields reads the issue's id, status and status category from an
// issue:updated payload, which carries either the HTTP response or the map the
// background paths build.
func jobNoticeIssueFields(v any) (id, status, category string, ok bool) {
	switch issue := v.(type) {
	case handler.IssueResponse:
		id, status, category = issue.ID, issue.Status, issue.StatusCategory
	case map[string]any:
		id, _ = issue["id"].(string)
		status, _ = issue["status"].(string)
		category, _ = issue["status_category"].(string)
	}
	return id, status, category, id != "" && status != ""
}
