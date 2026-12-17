package main

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/TuPK/multica/server/internal/cli"
	"github.com/spf13/cobra"
)

// lessonCmd groups the lessons an agent records for itself (durable plan, bug-fix lessons).
var lessonCmd = &cobra.Command{
	Use:   "lesson",
	Short: "Record what a fixed bug taught, for the lessons knowledge base",
}

var lessonRecordCmd = &cobra.Command{
	Use:   "record",
	Short: "Record the root cause and the advice for a bug you fixed",
	Long: `Record what fixing a bug taught, once the fix is verified. The lesson goes to the lessons
knowledge base, where later work of the same kind finds it before it starts.

--root-cause is what caused the defect, in one sentence. --what-to-do-instead is the rule a
later agent should follow to avoid it. Both are one line each, up to 2000 characters.`,
	Example: `  delegora lesson record --issue TUPK-606 --root-cause "randomUUID is missing on plain HTTP" --what-to-do-instead "Use a fallback UUID helper when crypto.randomUUID is undefined"`,
	Args:    exactArgs(0),
	RunE:    runLessonRecord,
}

func init() {
	lessonRecordCmd.Flags().String("issue", "", "The issue id or identifier the bug was on — required")
	lessonRecordCmd.Flags().String("root-cause", "", "What caused the defect — required")
	lessonRecordCmd.Flags().String("what-to-do-instead", "", "The rule that avoids it next time — required")
	lessonRecordCmd.Flags().String("output", "table", "Output format: table or json")
	lessonCmd.AddCommand(lessonRecordCmd)
	rootCmd.AddCommand(lessonCmd)
}

func runLessonRecord(cmd *cobra.Command, _ []string) error {
	issue, _ := cmd.Flags().GetString("issue")
	rootCause, _ := cmd.Flags().GetString("root-cause")
	instead, _ := cmd.Flags().GetString("what-to-do-instead")
	if strings.TrimSpace(issue) == "" {
		return fmt.Errorf("--issue is required")
	}
	if strings.TrimSpace(rootCause) == "" {
		return fmt.Errorf("--root-cause is required")
	}
	if strings.TrimSpace(instead) == "" {
		return fmt.Errorf("--what-to-do-instead is required")
	}

	client, err := newAPIClient(cmd)
	if err != nil {
		return err
	}
	ctx, cancel := cli.APIContext(context.Background())
	defer cancel()
	body := map[string]any{"issue_id": issue, "root_cause": rootCause, "what_to_do_instead": instead}
	var out map[string]any
	if err := client.PostJSON(ctx, "/api/lessons/bug-fix", body, &out); err != nil {
		return fmt.Errorf("record lesson: %w", err)
	}
	if output, _ := cmd.Flags().GetString("output"); output == "json" {
		return cli.PrintJSON(os.Stdout, out)
	}
	fmt.Printf("Lesson recorded for %s\n", issue)
	return nil
}
