package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/TuPK/multica/server/internal/sdlcaudit"
)

var auditFindingCmd = &cobra.Command{Use: "finding", Short: "Record defects with their evidence"}

var auditFindingAddCmd = &cobra.Command{
	Use:   "add",
	Short: "Store findings; one whose evidence does not hold is refused",
	Long: `Reads findings from --file ("-" for stdin): one JSON object, an array, or one object per line.
Each has criterion, kind, severity, statement, recommendation and evidence. The evidence is
opened at once: a quote must be verbatim, and kind "missing" needs the search_id of an audit
search that found nothing. Exits 2 when a finding was refused; the others are stored.`,
	Args: cobra.NoArgs,
	RunE: runAuditFindingAdd,
}

var auditFindingReviseCmd = &cobra.Command{
	Use:   "revise",
	Short: "Replace fields of findings the evidence gate rejected",
	Args:  cobra.NoArgs,
	RunE:  runAuditFindingRevise,
}

var auditFindingWithdrawCmd = &cobra.Command{
	Use:   "withdraw <finding-id>",
	Short: "Withdraw a finding that turned out wrong",
	Args:  exactArgs(1),
	RunE:  runAuditFindingWithdraw,
}

var auditFindingListCmd = &cobra.Command{
	Use:   "list",
	Short: "Print the current findings",
	Args:  cobra.NoArgs,
	RunE:  runAuditFindingList,
}

var auditCheckCmd = &cobra.Command{Use: "check", Short: "Record the state of the criteria"}

var auditCheckAddCmd = &cobra.Command{
	Use:   "add",
	Short: "Store what this part concluded about criteria",
	Long: `Reads from --file one JSON object, an array, or one object per line, each with criterion,
status (PASS, FAIL, NEED_REVIEW, NOT_ASSESSED, NOT_APPLICABLE), reason and evidence. PASS needs
evidence; every other status needs a reason.`,
	Args: cobra.NoArgs,
	RunE: runAuditCheckAdd,
}

var auditVerifyCmd = &cobra.Command{
	Use:   "verify",
	Short: "Open all evidence again; exits 2 when some does not hold",
	Args:  cobra.NoArgs,
	RunE:  runAuditVerify,
}

var auditGateCmd = &cobra.Command{Use: "gate", Short: "Decide on the evidence of one area"}

var auditGateSampleCmd = &cobra.Command{
	Use:   "sample",
	Short: "Print what the evidence gate has to read",
	Args:  cobra.NoArgs,
	RunE:  runAuditGateSample,
}

var auditGateRejectCmd = &cobra.Command{
	Use:   "reject <finding-id | criterion | checklist/question>",
	Short: "Reject one item with a reason its author can act on",
	Args:  exactArgs(1),
	RunE:  runAuditGateReject,
}

var auditGateAcceptCmd = &cobra.Command{
	Use:   "accept [ref...]",
	Short: "Accept items that were read; without a ref, the rest of the sample",
	RunE:  runAuditGateAccept,
}

var auditChecklistCmd = &cobra.Command{Use: "checklist", Short: "Answer checklists in batches"}

var auditChecklistDraftCmd = &cobra.Command{
	Use:   "draft <checklist>",
	Short: "Print the questions still open, with related passages",
	Args:  exactArgs(1),
	RunE:  runAuditChecklistDraft,
}

var auditChecklistFillCmd = &cobra.Command{
	Use:   "fill",
	Short: "Store a batch of answers; exits 2 when some were refused",
	Long: `Reads from --file one JSON object per line with checklist, item, subject, value (yes, no, na or
empty), reason, evidence and finding_id. "yes" needs evidence. A "no" that fails the question
needs the finding_id of a recorded finding. "na" and an empty value need a reason.`,
	Args: cobra.NoArgs,
	RunE: runAuditChecklistFill,
}

var auditChecklistStatusCmd = &cobra.Command{
	Use:   "status",
	Short: "Count the answers of every checklist",
	Args:  cobra.NoArgs,
	RunE:  runAuditChecklistStatus,
}

var auditPartsCmd = &cobra.Command{
	Use:   "parts <name>...",
	Short: "Record how an area's work is divided, so a part that hands in nothing is noticed",
	Args:  cobra.MinimumNArgs(1),
	RunE:  runAuditParts,
}

var auditScoreCmd = &cobra.Command{
	Use:   "score",
	Short: "Score the criteria, conclude every item and derive the verdict",
	Long: `Reads all findings, checks, answers and numbers, opens the evidence again and writes score.json.
The verdict is FAIL, INCOMPLETE or PASS; no command and no agent can set it.`,
	Args: cobra.NoArgs,
	RunE: runAuditScore,
}

func init() {
	auditFindingCmd.AddCommand(auditFindingAddCmd, auditFindingReviseCmd, auditFindingWithdrawCmd, auditFindingListCmd)
	auditCheckCmd.AddCommand(auditCheckAddCmd)
	auditGateCmd.AddCommand(auditGateSampleCmd, auditGateRejectCmd, auditGateAcceptCmd)
	auditChecklistCmd.AddCommand(auditChecklistDraftCmd, auditChecklistFillCmd, auditChecklistStatusCmd)
	auditCmd.AddCommand(auditFindingCmd, auditCheckCmd, auditVerifyCmd, auditGateCmd, auditChecklistCmd, auditPartsCmd, auditScoreCmd)

	for _, c := range []*cobra.Command{auditFindingAddCmd, auditCheckAddCmd, auditChecklistFillCmd} {
		c.Flags().String("part", "", "Your part, for example code, code-2, ops-install or final-code (required)")
	}
	for _, c := range []*cobra.Command{auditFindingAddCmd, auditFindingReviseCmd, auditCheckAddCmd, auditChecklistFillCmd} {
		c.Flags().String("file", "", `JSON file, or "-" for stdin (required)`)
	}
	for _, c := range []*cobra.Command{auditFindingReviseCmd, auditFindingWithdrawCmd, auditGateSampleCmd, auditGateRejectCmd, auditGateAcceptCmd, auditPartsCmd} {
		c.Flags().String("area", "", "code, docs, trace, test, perf or ops (required)")
	}
	auditFindingListCmd.Flags().String("area", "", "Only this area")
	auditFindingWithdrawCmd.Flags().String("reason", "", "Why it is wrong (required)")
	auditGateRejectCmd.Flags().String("reason", "", "What is wrong with it (required)")
	auditChecklistDraftCmd.Flags().StringArray("subject", nil, "Answer for this screen or use case; repeat the flag for several")
	auditChecklistStatusCmd.Flags().String("area", "", "Only this area")
}

func requiredFlag(cmd *cobra.Command, name string) (string, error) {
	v, _ := cmd.Flags().GetString(name)
	if v == "" {
		return "", fmt.Errorf("--%s is required", name)
	}
	return v, nil
}

// readBatch reads one object, an array, or one object per line. Unknown fields are
// refused, because a misspelt one would silently lose what the agent meant.
func readBatch[T any](cmd *cobra.Command) ([]T, error) {
	file, err := requiredFlag(cmd, "file")
	if err != nil {
		return nil, err
	}
	var raw []byte
	if file == "-" {
		raw, err = io.ReadAll(cmd.InOrStdin())
	} else {
		raw, err = os.ReadFile(file)
	}
	if err != nil {
		return nil, err
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var out []T
	if bytes.HasPrefix(bytes.TrimSpace(raw), []byte("[")) {
		return out, dec.Decode(&out)
	}
	for {
		var v T
		switch err := dec.Decode(&v); {
		case errors.Is(err, io.EOF) && len(out) == 0:
			return nil, errors.New("the file holds no entry")
		case errors.Is(err, io.EOF):
			return out, nil
		case err != nil:
			return nil, fmt.Errorf("entry %d: %w", len(out)+1, err)
		}
		out = append(out, v)
	}
}

type refused struct {
	Entry  int    `json:"entry"`
	Reason string `json:"reason"`
}

// storeEach stores entries one by one and prints what was stored and what was refused.
func storeEach[T any](cmd *cobra.Command, store func(T) (T, error)) error {
	in, err := readBatch[T](cmd)
	if err != nil {
		return err
	}
	saved, bad := []T{}, []refused{}
	for i, v := range in {
		if v, err = store(v); err != nil {
			bad = append(bad, refused{i + 1, err.Error()})
			continue
		}
		saved = append(saved, v)
	}
	var problems []string
	for _, b := range bad {
		problems = append(problems, b.Reason)
	}
	return printAudit(cmd, map[string]any{"saved": saved, "refused": bad}, problems)
}

func runAuditFindingAdd(cmd *cobra.Command, _ []string) error {
	run, err := openAuditRun(cmd)
	if err != nil {
		return err
	}
	part, err := requiredFlag(cmd, "part")
	if err != nil {
		return err
	}
	return storeEach(cmd, func(f sdlcaudit.Finding) (sdlcaudit.Finding, error) { return run.AddFinding(part, f) })
}

func runAuditFindingRevise(cmd *cobra.Command, _ []string) error {
	run, area, err := auditRunAndArea(cmd)
	if err != nil {
		return err
	}
	return storeEach(cmd, func(f sdlcaudit.Finding) (sdlcaudit.Finding, error) { return run.ReviseFinding(area, f) })
}

func auditRunAndArea(cmd *cobra.Command) (*sdlcaudit.Run, sdlcaudit.Area, error) {
	area, err := requiredFlag(cmd, "area")
	if err != nil {
		return nil, "", err
	}
	run, err := openAuditRun(cmd)
	return run, sdlcaudit.Area(area), err
}

func runAuditFindingWithdraw(cmd *cobra.Command, args []string) error {
	run, area, err := auditRunAndArea(cmd)
	if err != nil {
		return err
	}
	reason, err := requiredFlag(cmd, "reason")
	if err != nil {
		return err
	}
	f, err := run.ReviseFinding(area, sdlcaudit.Finding{ID: args[0], Status: "withdrawn", Note: reason})
	if err != nil {
		return err
	}
	return printAudit(cmd, f, nil)
}

func runAuditFindingList(cmd *cobra.Command, _ []string) error {
	run, err := openAuditRun(cmd)
	if err != nil {
		return err
	}
	findings, err := run.Findings()
	if err != nil {
		return err
	}
	rejected, err := run.Rejected()
	if err != nil {
		return err
	}
	if area, _ := cmd.Flags().GetString("area"); area != "" {
		findings = slices.DeleteFunc(findings, func(f sdlcaudit.Finding) bool { return run.AreaOf(f.Criterion) != sdlcaudit.Area(area) })
	}
	return printAudit(cmd, map[string]any{"findings": findings, "rejected": rejected}, nil)
}

func runAuditCheckAdd(cmd *cobra.Command, _ []string) error {
	run, err := openAuditRun(cmd)
	if err != nil {
		return err
	}
	part, err := requiredFlag(cmd, "part")
	if err != nil {
		return err
	}
	return storeEach(cmd, func(c sdlcaudit.Check) (sdlcaudit.Check, error) { return run.AddCheck(part, c) })
}

func runAuditVerify(cmd *cobra.Command, _ []string) error {
	run, err := openAuditRun(cmd)
	if err != nil {
		return err
	}
	rep, err := run.Verify()
	if err != nil {
		return err
	}
	var problems []string
	for _, b := range rep.Broken {
		problems = append(problems, b.FindingID+": "+b.Reason)
	}
	return printAudit(cmd, rep, problems)
}

func runAuditGateSample(cmd *cobra.Command, _ []string) error {
	run, area, err := auditRunAndArea(cmd)
	if err != nil {
		return err
	}
	s, err := run.GateSample(area)
	if err != nil {
		return err
	}
	return printAudit(cmd, s, nil)
}

func runAuditGateReject(cmd *cobra.Command, args []string) error {
	run, area, err := auditRunAndArea(cmd)
	if err != nil {
		return err
	}
	reason, err := requiredFlag(cmd, "reason")
	if err != nil {
		return err
	}
	if err := run.Reject(area, args[0], reason); err != nil {
		return err
	}
	return printAudit(cmd, map[string]any{"rejected": args[0]}, nil)
}

func runAuditGateAccept(cmd *cobra.Command, args []string) error {
	run, area, err := auditRunAndArea(cmd)
	if err != nil {
		return err
	}
	if len(args) == 0 {
		s, err := run.GateSample(area)
		if err != nil {
			return err
		}
		rejected, err := run.Rejected()
		if err != nil {
			return err
		}
		args = slices.DeleteFunc(slices.Concat(s.Findings, s.Checks, s.Answers), func(ref string) bool { _, no := rejected[ref]; return no })
	}
	if err := run.Accept(area, args); err != nil {
		return err
	}
	return printAudit(cmd, map[string]any{"accepted": args}, nil)
}

func runAuditChecklistDraft(cmd *cobra.Command, args []string) error {
	run, err := openAuditRun(cmd)
	if err != nil {
		return err
	}
	subjects, _ := cmd.Flags().GetStringArray("subject")
	d, err := run.DraftAnswers(args[0], subjects)
	if err != nil {
		return err
	}
	return printAudit(cmd, d, nil)
}

func runAuditChecklistFill(cmd *cobra.Command, _ []string) error {
	run, err := openAuditRun(cmd)
	if err != nil {
		return err
	}
	part, err := requiredFlag(cmd, "part")
	if err != nil {
		return err
	}
	in, err := readBatch[sdlcaudit.Answer](cmd)
	if err != nil {
		return err
	}
	rep, err := run.FillAnswers(part, in)
	if err != nil {
		return err
	}
	return printAudit(cmd, rep, rep.Problems)
}

func runAuditChecklistStatus(cmd *cobra.Command, _ []string) error {
	run, err := openAuditRun(cmd)
	if err != nil {
		return err
	}
	all, err := run.ChecklistStatus()
	if err != nil {
		return err
	}
	if area, _ := cmd.Flags().GetString("area"); area != "" {
		all = slices.DeleteFunc(all, func(s sdlcaudit.ChecklistStatus) bool { return string(s.Area) != strings.TrimSpace(area) })
	}
	return printAudit(cmd, map[string]any{"checklists": all}, nil)
}

func runAuditParts(cmd *cobra.Command, args []string) error {
	run, area, err := auditRunAndArea(cmd)
	if err != nil {
		return err
	}
	if err := run.SetParts(area, args); err != nil {
		return err
	}
	return printAudit(cmd, map[string]any{"area": area, "parts": args}, nil)
}

func runAuditScore(cmd *cobra.Command, _ []string) error {
	run, err := openAuditRun(cmd)
	if err != nil {
		return err
	}
	rep, err := run.Score()
	if err != nil {
		return err
	}
	return printAudit(cmd, rep, nil)
}
