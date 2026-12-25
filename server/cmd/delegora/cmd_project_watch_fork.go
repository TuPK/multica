package main

import (
	"context"
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/TuPK/multica/server/internal/cli"
)

var projectWatchCmd = &cobra.Command{
	Use:   "watch <id>",
	Short: "Show which issues of a project stand still, and why",
	Args:  exactArgs(1),
	RunE:  runProjectWatch,
}

func init() {
	projectWatchCmd.Flags().String("output", "table", "Output format: table or json")
}

// projectWatchCauses are the causes the server reports, in words.
var projectWatchCauses = map[string]string{
	"run_failed_infra":      "The run failed for a reason outside the work and was not retried",
	"release_missed":        "What it waited for is done, but no run started",
	"run_failed":            "The last run failed",
	"run_ended_open":        "The last run ended but the issue is still open",
	"head_not_started":      "Other issues wait for it, but it was never started",
	"wait_cycle":            "The issues wait for each other",
	"wake_dead":             "The wakeup it waits for will never fire",
	"no_runner":             "The assigned agent cannot run",
	"request_open":          "The work is done but the request is still open",
	"unknown":               "Unknown cause",
	"budget_hold":           "The budget is used up",
	"runtime_offline":       "The agent's machine is offline",
	"run_too_long":          "The run has gone on for a very long time",
	"queue_not_claimed":     "The run waits in the queue and no machine takes it",
	"long_deferral":         "The next run starts only in several hours",
	"churn":                 "Many runs without a change of status",
	"person_assigned":       "It is assigned to a member",
	"unassigned":            "Nobody has been given it",
	"proposal_pending":      "A proposal waits for a decision",
	"app_action_pending":    "An app action waits for approval",
	"request_review":        "The result waits for review",
	"cancelled_by_person":   "A member stopped the run",
	"waits_on_held_project": "It waits for an issue in a project that is paused or not started",
}

func runProjectWatch(cmd *cobra.Command, args []string) error {
	client, err := newAPIClient(cmd)
	if err != nil {
		return err
	}
	ctx, cancel := cli.APIContext(context.Background())
	defer cancel()
	projectRef, err := resolveProjectID(ctx, client, args[0])
	if err != nil {
		return fmt.Errorf("resolve project: %w", err)
	}
	var resp map[string]any
	if err := client.GetJSON(ctx, "/api/projects/"+projectRef.ID+"/watch", &resp); err != nil {
		return fmt.Errorf("get project watch: %w", err)
	}
	if output, _ := cmd.Flags().GetString("output"); output != "table" {
		return cli.PrintJSON(os.Stdout, resp)
	}
	fmt.Fprintln(os.Stdout, projectWatchSummary(resp))
	if headers, rows := projectWatchTable(resp); len(rows) > 0 {
		cli.PrintTable(os.Stdout, headers, rows)
	}
	return nil
}

func projectWatchSummary(resp map[string]any) string {
	if on, _ := resp["enabled"].(bool); !on {
		return "The project watch is off."
	}
	if stopped, _ := resp["monitoring_stopped"].(bool); stopped {
		return "The watch has stopped: the list may be out of date."
	}
	return "State: " + strVal(resp, "state")
}

func projectWatchTable(resp map[string]any) ([]string, [][]string) {
	var rows [][]string
	findings, _ := resp["findings"].([]any)
	for _, raw := range findings {
		f, _ := raw.(map[string]any)
		kind := strVal(f, "kind")
		cause, ok := projectWatchCauses[kind]
		if !ok {
			cause = "Unknown cause (" + kind + ")"
		}
		rows = append(rows, []string{strVal(f, "identifier"), cause, strVal(f, "since"), strVal(f, "next_step")})
	}
	return []string{"ISSUE", "CAUSE", "SINCE", "NEXT STEP"}, rows
}
