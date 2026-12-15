package main

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/TuPK/multica/server/internal/cli"
	"github.com/spf13/cobra"
)

// stepCmd groups the commands a review or QA run uses to report on its step (durable plan Phase 2).
var stepCmd = &cobra.Command{
	Use:   "step",
	Short: "Report the gate result of your own review or QA run",
}

var stepVerdictCmd = &cobra.Command{
	Use:   "verdict",
	Short: "Record the gate result of the issue you reviewed or tested",
	Long: `Record what your review or QA gate found on the issue. Run it once as the last step of the work.

--result is pass, partial or fail. A pass cites no reason codes. A partial or a fail cites at
least one --reason, from: missing_test, criteria_unmet, spec_mismatch, build_break, regression,
security, env_config, scope_creep. The run is the one the platform gave you (DELEGORA_TASK_ID).`,
	Args: exactArgs(0),
	RunE: runStepVerdict,
}

func init() {
	stepVerdictCmd.Flags().String("result", "", "pass, partial or fail — required")
	stepVerdictCmd.Flags().StringArray("reason", nil, "A reason code; repeatable. Required for partial and fail")
	stepVerdictCmd.Flags().String("note", "", "What the gate found, up to 4000 characters")
	stepVerdictCmd.Flags().String("output", "table", "Output format: table or json")
	stepCmd.AddCommand(stepVerdictCmd)
	rootCmd.AddCommand(stepCmd)
}

func runStepVerdict(cmd *cobra.Command, _ []string) error {
	result, _ := cmd.Flags().GetString("result")
	switch result {
	case "pass", "partial", "fail":
	case "":
		return fmt.Errorf("--result is required: pass, partial or fail")
	default:
		return fmt.Errorf("--result must be pass, partial or fail, not %q", result)
	}
	reasons, _ := cmd.Flags().GetStringArray("reason")
	if result == "pass" && len(reasons) > 0 {
		return fmt.Errorf("a pass cites no --reason")
	}
	if result != "pass" && len(reasons) == 0 {
		return fmt.Errorf("a %s needs at least one --reason: missing_test, criteria_unmet, spec_mismatch, build_break, regression, security, env_config or scope_creep", result)
	}
	note, _ := cmd.Flags().GetString("note")
	body := map[string]any{"result": result, "reason_codes": reasons, "note": note}

	client, err := newAPIClient(cmd)
	if err != nil {
		return err
	}
	ctx, cancel := cli.APIContext(context.Background())
	defer cancel()
	var out map[string]any
	if err := client.PostJSON(ctx, "/api/steps/verdict", body, &out); err != nil {
		return fmt.Errorf("record gate: %w", err)
	}
	if output, _ := cmd.Flags().GetString("output"); output == "json" {
		return cli.PrintJSON(os.Stdout, out)
	}
	codes := strings.Join(reasonsOf(out), ", ")
	fmt.Printf("Gate recorded: %s%s\n", strVal(out, "result"), map[bool]string{true: " (" + codes + ")", false: ""}[codes != ""])
	return nil
}

func reasonsOf(out map[string]any) []string {
	raw, _ := out["reason_codes"].([]any)
	var codes []string
	for _, c := range raw {
		if s, ok := c.(string); ok {
			codes = append(codes, s)
		}
	}
	return codes
}
