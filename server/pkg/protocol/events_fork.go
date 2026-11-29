package protocol

// Durable program events (durable spec 14.5). Each one names its kind and the id of the row
// that changed. The payload carries no row content: clients only invalidate their queries
// and re-read the rows they show, so nothing here is written into a store.
const (
	// EventOutcomeChanged: a work outcome opened, was checked, settled, overridden or
	// reverted. Payload: outcome_id, action.
	EventOutcomeChanged = "outcome:changed"
	// EventEffectIntentChanged: an intent was proposed, approved, rejected, expired or failed.
	// Payload: intent_id, action.
	EventEffectIntentChanged = "effect_intent:changed"
	// EventAttentionChanged: a question was asked, answered, or the attention budget changed.
	// Payload: subject_type, subject_id, action.
	EventAttentionChanged = "attention:changed"
	// EventTrackRecordChanged: an agent's track record for one work class was recomputed or
	// pinned. Payload: agent_id, work_class, action.
	EventTrackRecordChanged = "track_record:changed"
)
