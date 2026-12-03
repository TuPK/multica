package taskfailure

import "strings"

// ReasonModelCapReached: the model gateway refused a call because the workspace
// used its monthly allowance (402 with the message model_cap_reached). It is
// the platform's allowance, so it has no agent_error. prefix, and it is not
// retryable: a retry meets the same refusal until the allowance resets. The
// user-facing wording is the client's.
const ReasonModelCapReached Reason = "model_cap_reached"

// modelCapWitness is the gateway's message. The agent CLI prints the 402 reply
// verbatim, so it arrives in the error text of the failed task.
const modelCapWitness = "model_cap_reached"

func isModelCapReached(lower string) bool {
	return strings.Contains(lower, modelCapWitness)
}

// modelCapOverrides reports whether a failure the daemon reported under reason
// is a model cap. The daemon classifies the 402 as a provider quota limit (or
// something less specific), so the error text decides. A platform-side reason
// names a cause the cap text does not outrank.
func modelCapOverrides(reason, rawError string) bool {
	if !isModelCapReached(strings.ToLower(rawError)) {
		return false
	}
	r := Reason(reason)
	return reason == "" || reason == "agent_error" || r.IsAgentError()
}

// The reason is deliberately not in allReasons yet. That list feeds the
// server-failure-reasons fixture, which the web and mobile label tests read;
// the client labels for this reason ship with the client work of phase 2, and
// the entry joins allReasons in the same change.
