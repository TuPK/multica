package main

import (
	"context"
	"log/slog"
	"time"

	"github.com/TuPK/multica/server/internal/service"
)

// managedChargeInterval is how often the managed-agent charge sweep runs. The
// sweep is idempotent, so a missed tick only delays a charge.
const managedChargeInterval = 5 * time.Minute

// managedChargeBatch bounds the rows one pass reads, so a backlog is worked off
// over several ticks rather than in one long query.
const managedChargeBatch = 500

// runManagedAgentCharges records the per-task charges of metered managed agents
// until ctx ends. Each pass does nothing while the managed_agents_metering flag
// is off.
func runManagedAgentCharges(ctx context.Context, taskSvc *service.TaskService) {
	ticker := time.NewTicker(managedChargeInterval)
	defer ticker.Stop()
	for {
		tickManagedAgentCharges(ctx, taskSvc)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func tickManagedAgentCharges(ctx context.Context, taskSvc *service.TaskService) {
	res, err := taskSvc.RecordManagedTaskCharges(ctx, managedChargeBatch)
	if err != nil {
		slog.Warn("managed agent charges: sweep failed", "error", err)
		return
	}
	if res.Unpriced > 0 || res.MissingPricing > 0 {
		slog.Warn("managed agent charges: tasks not charged",
			"unpriced", res.Unpriced, "missing_pricing", res.MissingPricing)
	}
}
