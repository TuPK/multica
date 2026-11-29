package service

import (
	"sync/atomic"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/multica-ai/multica/server/internal/events"
	"github.com/multica-ai/multica/server/internal/util"
	"github.com/multica-ai/multica/server/pkg/protocol"
)

// Realtime notices of the durable program (durable spec 14.5). Each state change publishes
// one event that names its kind and id. The payload never carries row content: a client
// answers by invalidating its queries.
//
// The bus is process-wide. The durable services are built in more than one place (the
// scheduler wiring and the handlers), and only one bus exists, so they publish through it
// rather than through a field every construction would have to set. Without a bus nothing is
// published, which is what tests get.
var durableBus atomic.Pointer[events.Bus]

// SetDurableEventBus sets the bus the durable services publish their notices on.
func SetDurableEventBus(bus *events.Bus) {
	durableBus.Store(bus)
}

// publishDurable sends the notices on the bus, in order.
func publishDurable(evs ...events.Event) {
	bus := durableBus.Load()
	if bus == nil {
		return
	}
	for _, e := range evs {
		bus.Publish(e)
	}
}

// durablePending holds the notices of one transaction until it commits. A savepoint that
// rolls back truncates the list, so a change that did not happen is never announced.
type durablePending []events.Event

func (p *durablePending) add(evs ...events.Event) {
	*p = append(*p, evs...)
}

// addTrack adds the track record notice of a pair. Only an agent has a pair (spec 3.2).
func (p *durablePending) addTrack(ws, agentID pgtype.UUID, workClass, action string) {
	if agentID.Valid {
		p.add(trackEvent(ws, agentID, workClass, action))
	}
}

// publish sends the notices of a committed transaction.
func (p durablePending) publish() {
	publishDurable(p...)
}

func durableEvent(eventType string, ws pgtype.UUID, payload map[string]any) events.Event {
	return events.Event{
		Type:        eventType,
		WorkspaceID: util.UUIDToString(ws),
		ActorType:   "system",
		Payload:     payload,
	}
}

// outcomeEvent and intentEvent name the issue the row belongs to. The private-project audience
// reads a top-level issue_id and narrows the notice to that project's members; without it the
// notice would reach the whole workspace.
func outcomeEvent(ws, outcomeID, issueID pgtype.UUID, action string) events.Event {
	return durableEvent(protocol.EventOutcomeChanged, ws, map[string]any{
		"outcome_id": util.UUIDToString(outcomeID),
		"issue_id":   util.UUIDToString(issueID),
		"action":     action,
	})
}

func intentEvent(ws, intentID, issueID pgtype.UUID, action string) events.Event {
	return durableEvent(protocol.EventEffectIntentChanged, ws, map[string]any{
		"intent_id": util.UUIDToString(intentID),
		"issue_id":  util.UUIDToString(issueID),
		"action":    action,
	})
}

func attentionEvent(ws pgtype.UUID, subjectType string, subjectID pgtype.UUID, action string) events.Event {
	return durableEvent(protocol.EventAttentionChanged, ws, map[string]any{
		"subject_type": subjectType,
		"subject_id":   util.UUIDToString(subjectID),
		"action":       action,
	})
}

func trackEvent(ws, agentID pgtype.UUID, workClass, action string) events.Event {
	return durableEvent(protocol.EventTrackRecordChanged, ws, map[string]any{
		"agent_id":   util.UUIDToString(agentID),
		"work_class": workClass,
		"action":     action,
	})
}
