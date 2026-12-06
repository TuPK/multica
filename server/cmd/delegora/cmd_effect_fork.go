package main

import (
	"context"
	"fmt"
	"io"
	"net/url"
	"os"
	"strings"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"github.com/TuPK/multica/server/internal/cli"
)

// Exit codes of `delegora effect declare` (durable spec 4.5): the agent reads the
// decision from the code and from the JSON.
const (
	effectExitAllow = 0
	effectExitHold  = 3 // confirm or rehearse: wait for the person
	effectExitBlock = 4 // block: do not do it
)

// effectExitCode maps a policy decision to the exit code of `effect declare`.
func effectExitCode(decision string) int {
	switch decision {
	case "allow":
		return effectExitAllow
	case "confirm", "rehearse":
		return effectExitHold
	default:
		return effectExitBlock
	}
}

var effectCmd = &cobra.Command{
	Use:   "effect",
	Short: "Declare, list and undo effects on systems outside the platform",
	Long: `An effect is an action with a result outside the platform: a send, a share, a
delete, a spend, or a write to an outside system. Declare one before you take it;
the platform answers with the policy's decision.

  delegora effect declare --class send --reversibility irreversible \
      --target "smtp:customer@example.com" --summary "Send the quote to the customer"
  delegora effect list --class send --json
  delegora effect undo <effect-id>
  delegora effect approve <intent-id> --comment <comment-id>

declare exits 0 when the action may run, 3 when it waits for the person (confirm or
rehearse), and 4 when the policy blocks it. The declaration is an agreement, not a
barrier: the platform cannot stop an action it does not run.`,
}

var effectDeclareCmd = &cobra.Command{
	Use:   "declare",
	Short: "Declare an action before you take it and get the policy's decision",
	Args:  cobra.NoArgs,
	RunE:  runEffectDeclare,
}

var effectListCmd = &cobra.Command{
	Use:   "list",
	Short: "List the workspace's effects, newest first",
	Args:  cobra.NoArgs,
	RunE:  runEffectList,
}

var effectApproveCmd = &cobra.Command{
	Use:   "approve <intent-id>",
	Short: "Record a person's approval that you read in a comment on this issue",
	Long: `Record the approval of a waiting action when a member's comment on this issue
says to go ahead. You judge what the comment means; the platform checks that the
comment is a member's, is on this issue, and was written after the action was
declared. Use only the comment of the person who may decide, never your own.`,
	Args: cobra.ExactArgs(1),
	RunE: runEffectApprove,
}

var effectUndoCmd = &cobra.Command{
	Use:   "undo <effect-id>",
	Short: "Take back an executed effect inside its undo window",
	Args:  cobra.ExactArgs(1),
	RunE:  runEffectUndo,
}

func runEffectDeclare(cmd *cobra.Command, _ []string) error {
	class, _ := cmd.Flags().GetString("class")
	rev, _ := cmd.Flags().GetString("reversibility")
	target, _ := cmd.Flags().GetString("target")
	summary, _ := cmd.Flags().GetString("summary")
	rationale, _ := cmd.Flags().GetString("rationale")
	ref, _ := cmd.Flags().GetString("ref")
	if strings.TrimSpace(class) == "" {
		return fmt.Errorf("--class is required: read, write_internal, write, send, share, delete or spend")
	}
	if strings.TrimSpace(target) == "" {
		return fmt.Errorf("--target is required: the system and the object, e.g. smtp:customer@example.com")
	}
	client, err := newAPIClient(cmd)
	if err != nil {
		return err
	}
	ctx, cancel := cli.APIContext(context.Background())
	defer cancel()

	body := map[string]any{
		"class": class, "reversibility": rev, "target": target, "summary": summary, "rationale": rationale,
		"ref": strings.TrimSpace(ref),
	}
	var out map[string]any
	if err := client.PostJSON(ctx, "/api/effects/declare", body, &out); err != nil {
		return fmt.Errorf("declare effect: %w", err)
	}
	decision, _ := out["decision"].(string)
	if err := cli.PrintJSON(os.Stdout, out); err != nil {
		return err
	}
	if intentID, _ := out["intent_id"].(string); (decision == "rehearse" || decision == "confirm") && intentID != "" {
		printDecisionHint(os.Stderr, intentID, strings.TrimSpace(ref))
	}
	if code := effectExitCode(decision); code != effectExitAllow {
		os.Exit(code)
	}
	return nil
}

func runEffectList(cmd *cobra.Command, _ []string) error {
	client, err := newAPIClient(cmd)
	if err != nil {
		return err
	}
	ctx, cancel := cli.APIContext(context.Background())
	defer cancel()

	query := url.Values{}
	for flag, param := range map[string]string{"class": "effect_class", "source": "source", "decision": "decision"} {
		if v, _ := cmd.Flags().GetString(flag); v != "" {
			query.Set(param, v)
		}
	}
	if limit, _ := cmd.Flags().GetInt("limit"); limit > 0 {
		query.Set("limit", fmt.Sprint(limit))
	}
	var out struct {
		Effects []map[string]any `json:"effects"`
	}
	path := "/api/effects"
	if len(query) > 0 {
		path += "?" + query.Encode()
	}
	if err := client.GetJSON(ctx, path, &out); err != nil {
		return fmt.Errorf("list effects: %w", err)
	}
	if asJSON, _ := cmd.Flags().GetBool("json"); asJSON {
		return cli.PrintJSON(os.Stdout, out.Effects)
	}
	w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "ID\tCLASS\tDECISION\tSTATUS\tSOURCE\tTARGET\tSUMMARY")
	for _, e := range out.Effects {
		fmt.Fprintf(w, "%v\t%v\t%v\t%v\t%v\t%v\t%v\n", e["id"], e["effect_class"], e["decision"], e["status"], e["source"], e["target"], e["summary"])
	}
	return w.Flush()
}

func runEffectUndo(cmd *cobra.Command, args []string) error {
	id := strings.TrimSpace(args[0])
	if !uuidPattern.MatchString(id) {
		return fmt.Errorf("%q is not an effect id; run `delegora effect list`", id)
	}
	client, err := newAPIClient(cmd)
	if err != nil {
		return err
	}
	ctx, cancel := cli.APIContext(context.Background())
	defer cancel()

	var out map[string]any
	if err := client.PostJSON(ctx, "/api/effects/"+id+"/undo", map[string]any{}, &out); err != nil {
		return fmt.Errorf("undo effect: %w", err)
	}
	return cli.PrintJSON(os.Stdout, out)
}

func runEffectApprove(cmd *cobra.Command, args []string) error {
	id := strings.TrimSpace(args[0])
	if !uuidPattern.MatchString(id) {
		return fmt.Errorf("%q is not an intent id; the briefing lists the waiting actions", id)
	}
	comment, _ := cmd.Flags().GetString("comment")
	comment = strings.TrimSpace(comment)
	if !uuidPattern.MatchString(comment) {
		return fmt.Errorf("--comment is required: the id of the member's comment that approves the action")
	}
	client, err := newAPIClient(cmd)
	if err != nil {
		return err
	}
	ctx, cancel := cli.APIContext(context.Background())
	defer cancel()

	var out map[string]any
	if err := client.PostJSON(ctx, "/api/intents/"+id+"/approve-from-comment", map[string]any{"comment_id": comment}, &out); err != nil {
		return fmt.Errorf("approve from comment: %w", err)
	}
	return cli.PrintJSON(os.Stdout, out)
}

func init() {
	effectDeclareCmd.Flags().String("class", "", "effect class: read, write_internal, write, send, share, delete or spend")
	effectDeclareCmd.Flags().String("reversibility", "", "reversible, compensable or irreversible (default from the class)")
	effectDeclareCmd.Flags().String("target", "", "the system and the object the action touches")
	effectDeclareCmd.Flags().String("summary", "", "one line for the person: what the action does")
	effectDeclareCmd.Flags().String("rationale", "", "why the action is needed (kept with the declaration)")
	effectDeclareCmd.Flags().String("ref", "", "the exact thing the person approves, one line, e.g. the commit SHA being pushed; a comment approval must quote it")
	effectListCmd.Flags().String("class", "", "filter by effect class")
	effectListCmd.Flags().String("source", "", "filter by source: connected_app, plugin_action, cli, channel, webhook, publish_channel, declared")
	effectListCmd.Flags().String("decision", "", "filter by decision: allow, confirm, rehearse, block")
	effectListCmd.Flags().Int("limit", 50, "number of effects to show (1 to 200)")
	effectListCmd.Flags().Bool("json", false, "print JSON")
	effectApproveCmd.Flags().String("comment", "", "the id of the member's comment that approves the action")
	effectCmd.AddCommand(effectDeclareCmd, effectListCmd, effectUndoCmd, effectApproveCmd)
}

// printDecisionHint tells the agent, on stderr, where the person decides on a rehearsed
// action: the Inbox card, or a comment on the issue that quotes the intent id and ref.
func printDecisionHint(w io.Writer, intentID, ref string) {
	fmt.Fprintf(w, "Waiting for a person. Decide in the Inbox (Chờ duyệt hành động) or comment on this issue with the first line:\n")
	if ref == "" {
		fmt.Fprintf(w, "  no comment approval: this declaration has no --ref. Decide in the Inbox, or declare with --ref so a comment can name what is approved.\n")
		return
	}
	fmt.Fprintf(w, "  duyệt %s %s\n", intentID, ref)
}
