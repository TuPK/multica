package connectedapps

import "fmt"

// EffectBlockedCode is the machine-readable code for a call the effect policy blocks
// (durable spec 14.4). The gateway puts it first in the refusal text, so the agent
// and the log can tell an effect block from an account rule block.
const EffectBlockedCode = "effect_blocked"

// blockedRefusalText is what a gated call answers when a block stopped it. An effect
// policy block names EffectBlockedCode. An account rule block keeps its existing text.
func blockedRefusalText(effectBlocked bool, call *toolCall) string {
	if effectBlocked {
		return fmt.Sprintf("%s: the effect policy blocks %s calls (%s) on %s for this run. Do not work around this; tell the person what you would have done.",
			EffectBlockedCode, call.class, call.tool, call.toolkit)
	}
	return fmt.Sprintf("blocked: %s calls (%s) are not allowed for you on %s. Do not work around this; tell the person what you would have done.",
		call.class, call.tool, call.toolkit)
}
