package main

import (
	"fmt"

	"github.com/spf13/cobra"
)

func addStalledWakeupFlags(c *cobra.Command) {
	c.Flags().Bool("until-stalled", false, "Condition: other work in this issue's project has gone idle with no run and no wait")
	c.Flags().Int32("idle-minutes", 0, "With --until-stalled: minutes of silence before work counts as stalled (5-1440; server default 20)")
}

// stalledConditionFromFlags builds the stalled condition, or reports false when
// --until-stalled is not set.
func stalledConditionFromFlags(cmd *cobra.Command) (map[string]any, bool, error) {
	idle, _ := cmd.Flags().GetInt32("idle-minutes")
	if stalled, _ := cmd.Flags().GetBool("until-stalled"); !stalled {
		if idle != 0 {
			return nil, false, fmt.Errorf("--idle-minutes requires --until-stalled")
		}
		return nil, false, nil
	}
	c := map[string]any{"type": "stalled"}
	if idle != 0 {
		c["idle_minutes"] = idle
	}
	return c, true, nil
}
