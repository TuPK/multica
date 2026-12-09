package agent

import (
	"encoding/json"
	"math"
)

// Kiro bills in credits and reports no token counts. Its prompt result carries
// no `usage`; the charge only arrives as `_meta.kiro` on session_info_update
// notifications. A `turn_completion` carries that turn's charge, and a
// `session_usage` carries the session's cumulative total. Only the per-turn
// figure is used: it covers exactly this run, while the session total also
// includes turns from earlier runs of a resumed session.

type kiroSessionInfoMeta struct {
	Meta struct {
		Kiro struct {
			Kind                string `json:"kind"`
			ExecutionID         string `json:"executionId"`
			PromptTurnSummaries []struct {
				Unit  string  `json:"unit"`
				Usage float64 `json:"usage"`
			} `json:"promptTurnSummaries"`
		} `json:"kiro"`
	} `json:"_meta"`
}

func (c *hermesClient) handleKiroSessionInfo(data json.RawMessage) {
	var msg kiroSessionInfoMeta
	if err := json.Unmarshal(data, &msg); err != nil || msg.Meta.Kiro.Kind != "turn_completion" {
		return
	}
	var micros int64
	for _, s := range msg.Meta.Kiro.PromptTurnSummaries {
		if s.Unit == "credit" && s.Usage > 0 && !math.IsNaN(s.Usage) && !math.IsInf(s.Usage, 0) {
			micros += int64(math.Round(s.Usage * 1e6))
		}
	}
	if micros <= 0 {
		return
	}
	c.usageMu.Lock()
	if c.turnCredits == nil {
		c.turnCredits = make(map[string]int64)
	}
	// A repeated report of one execution is the same charge, not a new one.
	if micros > c.turnCredits[msg.Meta.Kiro.ExecutionID] {
		c.turnCredits[msg.Meta.Kiro.ExecutionID] = micros
	}
	c.usageMu.Unlock()
	c.notifyUsage()
}

// withTurnCredits adds the run's summed turn credits to a usage record. The
// caller holds usageMu.
func (c *hermesClient) withTurnCredits(u TokenUsage) TokenUsage {
	for _, micros := range c.turnCredits {
		u.CreditsMicros += micros
	}
	return u
}
