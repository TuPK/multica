package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/multica-ai/multica/server/internal/events"
	"github.com/multica-ai/multica/server/internal/util"
	"github.com/multica-ai/multica/server/pkg/featureflag"
	"github.com/multica-ai/multica/server/pkg/protocol"
)

// captureDurableNotices routes the durable notices of one test to a slice. The bus is
// process-wide, so the test restores it on exit and does not run in parallel.
func captureDurableNotices(t *testing.T) *[]events.Event {
	t.Helper()
	bus := events.New()
	var got []events.Event
	bus.SubscribeAll(func(e events.Event) { got = append(got, e) })
	SetDurableEventBus(bus)
	t.Cleanup(func() { SetDurableEventBus(nil) })
	return &got
}

// noticesOf returns the notices of one type with one action.
func noticesOf(got []events.Event, eventType, action string) []events.Event {
	var out []events.Event
	for _, e := range got {
		p, _ := e.Payload.(map[string]any)
		if e.Type == eventType && p["action"] == action {
			out = append(out, e)
		}
	}
	return out
}

func realtimeTestUUID(t *testing.T, s string) pgtype.UUID {
	t.Helper()
	u, err := util.ParseUUID(s)
	if err != nil {
		t.Fatalf("parse uuid %q: %v", s, err)
	}
	return u
}

// TestDurableNoticesNameTheirIdsAndNoContent: each notice has its type, its workspace and
// exactly the keys that name the changed row and the action. No row content is sent.
func TestDurableNoticesNameTheirIdsAndNoContent(t *testing.T) {
	const wsID = "11111111-1111-4111-8111-111111111111"
	ws := realtimeTestUUID(t, wsID)
	id := realtimeTestUUID(t, "22222222-2222-4222-8222-222222222222")
	issue := realtimeTestUUID(t, "44444444-4444-4444-8444-444444444444")
	cases := []struct {
		name  string
		event events.Event
		typ   string
		keys  []string
	}{
		{"outcome", outcomeEvent(ws, id, issue, "settled"), protocol.EventOutcomeChanged, []string{"outcome_id", "issue_id", "action"}},
		{"intent", intentEvent(ws, id, issue, "approved"), protocol.EventEffectIntentChanged, []string{"intent_id", "issue_id", "action"}},
		{"attention", attentionEvent(ws, "outcome_check", id, "asked"), protocol.EventAttentionChanged, []string{"subject_type", "subject_id", "action"}},
		{"track record", trackEvent(ws, id, "code", "pinned"), protocol.EventTrackRecordChanged, []string{"agent_id", "work_class", "action"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if c.event.Type != c.typ {
				t.Fatalf("type = %q, want %q", c.event.Type, c.typ)
			}
			if c.event.WorkspaceID != wsID {
				t.Fatalf("workspace = %q, want %q", c.event.WorkspaceID, wsID)
			}
			payload, ok := c.event.Payload.(map[string]any)
			if !ok {
				t.Fatalf("payload is %T, want a map", c.event.Payload)
			}
			if len(payload) != len(c.keys) {
				t.Fatalf("payload = %v, want exactly the keys %v", payload, c.keys)
			}
			for _, k := range c.keys {
				if _, ok := payload[k]; !ok {
					t.Fatalf("payload = %v, missing %q", payload, k)
				}
			}
		})
	}
}

// TestRolledBackNoticeIsNotPublished: a savepoint that rolls back drops the notice it wrote,
// so a change that did not happen is never announced.
func TestRolledBackNoticeIsNotPublished(t *testing.T) {
	got := captureDurableNotices(t)
	ws := realtimeTestUUID(t, "11111111-1111-4111-8111-111111111111")
	kept := realtimeTestUUID(t, "22222222-2222-4222-8222-222222222222")
	rolled := realtimeTestUUID(t, "33333333-3333-4333-8333-333333333333")

	var pending durablePending
	pending.add(outcomeEvent(ws, kept, ws, "opened"))
	mark := len(pending)
	pending.add(outcomeEvent(ws, rolled, ws, "reverted"))
	pending = pending[:mark]
	pending.publish()

	if len(*got) != 1 || (*got)[0].Payload.(map[string]any)["outcome_id"] != util.UUIDToString(kept) {
		t.Fatalf("published %d notices, want only the kept one", len(*got))
	}
}

// TestTrackNoticeNeedsAnAgent: an outcome with no agent has no pair, so no track record notice.
func TestTrackNoticeNeedsAnAgent(t *testing.T) {
	ws := realtimeTestUUID(t, "11111111-1111-4111-8111-111111111111")
	var pending durablePending
	pending.addTrack(ws, pgtype.UUID{}, "code", "recomputed")
	if len(pending) != 0 {
		t.Fatalf("pending = %d notices for a pair without an agent, want 0", len(pending))
	}
}

// TestDurableServicesAnnounceNothingWhileFlagsAreOff: with the durable flags off every
// entry point refuses or returns before it writes, and none of them announces anything.
func TestDurableServicesAnnounceNothingWhileFlagsAreOff(t *testing.T) {
	got := captureDurableNotices(t)
	ctx := context.Background()
	off := featureflag.NewService(featureflag.NewStaticProvider())
	ws := realtimeTestUUID(t, "11111111-1111-4111-8111-111111111111")
	id := realtimeTestUUID(t, "22222222-2222-4222-8222-222222222222")

	if _, err := (&IntentService{Flags: off}).Reject(ctx, ws, ws, id, "no"); !errors.Is(err, ErrEffectsOff) {
		t.Fatalf("reject with effects off: err = %v, want ErrEffectsOff", err)
	}
	if n, err := (&IntentService{Flags: off}).Expire(ctx); n != 0 || err != nil {
		t.Fatalf("expire with effects off: n=%d err=%v, want 0 and nil", n, err)
	}
	if _, err := (&TrackRecordService{Flags: off}).Pin(ctx, ws, GovernanceActor{}, id, "code", nil); !errors.Is(err, ErrOutcomesOff) {
		t.Fatalf("pin with outcomes off: err = %v, want ErrOutcomesOff", err)
	}
	if err := (&TrackRecordService{Flags: off}).Recompute(ctx, ws, id, "code"); err != nil {
		t.Fatalf("recompute with outcomes off: %v", err)
	}
	if n, err := (&OutcomeService{Flags: off}).Settle(ctx, time.Now()); n != 0 || err != nil {
		t.Fatalf("settle with outcomes off: n=%d err=%v, want 0 and nil", n, err)
	}
	if err := (&AttentionService{Flags: off}).Answered(ctx, "outcome_check", id, nil); err != nil {
		t.Fatalf("answered with principal off: %v", err)
	}
	state, err := (&AttentionService{Flags: off}).Admit(ctx, AskInput{WorkspaceID: ws, SubjectType: "outcome_check", SubjectID: id, Reason: "verification"})
	if err != nil || state != AttentionDelivered {
		t.Fatalf("admit with principal off: state=%q err=%v, want delivered and nil", state, err)
	}
	if len(*got) != 0 {
		t.Fatalf("flags off announced %d notices, want 0", len(*got))
	}
}

// TestAdmitAnnouncesTheQuestionOnce: a new question is one attention notice naming its subject.
func TestAdmitAnnouncesTheQuestionOnce(t *testing.T) {
	f := newAttentionFixture(t, true)
	got := captureDurableNotices(t)
	ask := f.outcomeAsk()
	if _, err := f.attention.Admit(context.Background(), ask); err != nil {
		t.Fatalf("admit: %v", err)
	}
	asked := noticesOf(*got, protocol.EventAttentionChanged, "asked")
	if len(asked) != 1 || len(*got) != 1 {
		t.Fatalf("notices = %d (asked %d), want exactly one asked notice", len(*got), len(asked))
	}
	p := asked[0].Payload.(map[string]any)
	if asked[0].WorkspaceID != f.WorkspaceID || p["subject_id"] != util.UUIDToString(ask.SubjectID) {
		t.Fatalf("asked notice = %+v, want workspace %s and subject %s", asked[0], f.WorkspaceID, util.UUIDToString(ask.SubjectID))
	}
}

// TestAnsweredAnnouncesOneNotice: a person's answer to an open question is one notice, and
// the answer finds its workspace through the transaction starter.
func TestAnsweredAnnouncesOneNotice(t *testing.T) {
	f := newAttentionFixture(t, true)
	f.attention.TxStarter = f.Pool
	ctx := context.Background()
	ask := f.outcomeAsk()
	if _, err := f.attention.Admit(ctx, ask); err != nil {
		t.Fatalf("admit: %v", err)
	}
	got := captureDurableNotices(t)
	if err := f.attention.Answered(ctx, "outcome_check", ask.SubjectID, nil); err != nil {
		t.Fatalf("answered: %v", err)
	}
	answered := noticesOf(*got, protocol.EventAttentionChanged, "answered")
	if len(answered) != 1 || len(*got) != 1 {
		t.Fatalf("notices = %d (answered %d), want exactly one answered notice", len(*got), len(answered))
	}
	if answered[0].WorkspaceID != f.WorkspaceID {
		t.Fatalf("answered notice workspace = %q, want %q", answered[0].WorkspaceID, f.WorkspaceID)
	}
}

// TestSettleAnnouncesEachSettledOutcomeOnce: settling a due outcome announces it once.
func TestSettleAnnouncesEachSettledOutcomeOnce(t *testing.T) {
	f, _ := companyWorkspace(t)
	svc, _ := outcomeService(t, f, true)
	due := outcomeIssue(t, f, "todo")
	f.Exec(t, `UPDATE issue SET status = 'done' WHERE id = $1`, due)
	runOutcomeJob(t, svc)
	f.Exec(t, `UPDATE work_outcome SET settle_at = now() - interval '1 hour' WHERE issue_id = $1`, due)

	got := captureDurableNotices(t)
	if _, err := svc.Settle(context.Background(), time.Now()); err != nil {
		t.Fatalf("settle: %v", err)
	}
	if settled := noticesOf(*got, protocol.EventOutcomeChanged, "settled"); len(settled) != 1 {
		t.Fatalf("settled notices = %d, want 1", len(settled))
	}
}

// TestRejectAnnouncesTheDecisionOnce: rejecting a pending intent is one intent notice.
func TestRejectAnnouncesTheDecisionOnce(t *testing.T) {
	fx := newIntentServiceFixture(t)
	ctx := context.Background()
	id, _ := fx.rehearseEmail(t, "Send once")

	got := captureDurableNotices(t)
	if _, err := fx.intents.Reject(ctx, fx.ws, fx.user, id, "not now"); err != nil {
		t.Fatalf("reject: %v", err)
	}
	if rejected := noticesOf(*got, protocol.EventEffectIntentChanged, "rejected"); len(rejected) != 1 {
		t.Fatalf("rejected notices = %d, want 1", len(rejected))
	}
}
