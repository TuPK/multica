package handler

import (
	"context"
	"testing"
	"time"

	"github.com/multica-ai/multica/server/internal/service"
)

// webhookEffectsOn turns durable_effects on for the shared worker's handler and restores
// the previous effect service when the test ends.
func webhookEffectsOn(t *testing.T) {
	t.Helper()
	prev := testHandler.durable.Effects
	testHandler.durable.Effects = &service.EffectService{Queries: testHandler.Queries, Flags: effectFlagsOn()}
	t.Cleanup(func() {
		testHandler.durable.Effects = prev
		testPool.Exec(context.Background(), `DELETE FROM effect_event WHERE workspace_id = $1 AND source = 'webhook' AND target = 'autopilot webhook'`, testWorkspaceID)
	})
}

const countWebhookEffects = `SELECT count(*) FROM effect_event WHERE workspace_id=$1 AND source='webhook' AND target='autopilot webhook'`

// TestWebhookWorkerDispatchLogsOneEffect: a delivery that starts an autopilot run writes
// exactly one webhook effect, and the event is settled as executed.
func TestWebhookWorkerDispatchLogsOneEffect(t *testing.T) {
	webhookEffectsOn(t)
	agentID := createWebhookTestAgent(t, "WebhookEffectDispatch Agent")
	apID := createWebhookTestAutopilot(t, agentID, "active", "run_only")
	trig := createWebhookTriggerViaHandler(t, apID)

	deliveryID := requireAcceptedWebhookResponse(t, postWebhook(t, *trig.WebhookToken, map[string]any{"event": "effect.dispatch"}, nil))
	before := dbfx.Count(t, countWebhookEffects, testWorkspaceID)

	delivery := processQueuedWebhookDelivery(t, deliveryID)
	if delivery.Status != deliveryStatusDispatched {
		t.Fatalf("delivery status %s, want dispatched", delivery.Status)
	}
	if after := dbfx.Count(t, countWebhookEffects, testWorkspaceID); after != before+1 {
		t.Fatalf("webhook effects before=%d after=%d, want exactly one new event", before, after)
	}
	if n := dbfx.Count(t, countWebhookEffects+` AND status='executed'`, testWorkspaceID); n < 1 {
		t.Fatalf("no executed webhook effect after a dispatched delivery")
	}
}

// TestWebhookWorkerPacedDeliveryLogsOnlyWhenDispatched: a delivery the pacing limit defers
// writes no effect while it waits. Its effect is written when the worker dispatches it.
func TestWebhookWorkerPacedDeliveryLogsOnlyWhenDispatched(t *testing.T) {
	webhookEffectsOn(t)
	agentID := createWebhookTestAgent(t, "WebhookEffectPaced Agent")
	apID := createWebhookTestAutopilot(t, agentID, "active", "run_only")
	trig := createWebhookTriggerViaHandler(t, apID)

	prev := testHandler.WebhookRateLimiter
	testHandler.WebhookRateLimiter = NewMemoryWebhookRateLimiter(WebhookRateLimit{Limit: 1, Window: time.Minute})
	t.Cleanup(func() { testHandler.WebhookRateLimiter = prev })

	firstID := requireAcceptedWebhookResponse(t, postWebhook(t, *trig.WebhookToken, map[string]any{"n": 1}, map[string]string{
		"Idempotency-Key": "effect-paced-1",
	}))
	secondID := requireAcceptedWebhookResponse(t, postWebhook(t, *trig.WebhookToken, map[string]any{"n": 2}, map[string]string{
		"Idempotency-Key": "effect-paced-2",
	}))
	before := dbfx.Count(t, countWebhookEffects, testWorkspaceID)

	ctx := context.Background()
	if worked, err := testHandler.WebhookDeliveryWorker.ProcessNext(ctx); err != nil || !worked {
		t.Fatalf("first dispatch: worked=%v err=%v", worked, err)
	}
	if n := dbfx.Count(t, countWebhookEffects, testWorkspaceID); n != before+1 {
		t.Fatalf("after the first dispatch: %d webhook effects, want %d", n, before+1)
	}

	if worked, err := testHandler.WebhookDeliveryWorker.ProcessNext(ctx); err != nil || !worked {
		t.Fatalf("defer paced delivery: worked=%v err=%v", worked, err)
	}
	if n := dbfx.Count(t, countWebhookEffects, testWorkspaceID); n != before+1 {
		t.Fatalf("deferred delivery wrote an effect: %d webhook effects, want %d", n, before+1)
	}

	var queued int
	for _, id := range []string{firstID, secondID} {
		d, err := testHandler.Queries.GetWebhookDelivery(ctx, parseUUID(id))
		if err != nil {
			t.Fatalf("load delivery %s: %v", id, err)
		}
		if d.Status == deliveryStatusQueued {
			queued++
		}
	}
	if queued != 1 {
		t.Fatalf("expected one delivery still queued after pacing, got %d", queued)
	}
}
