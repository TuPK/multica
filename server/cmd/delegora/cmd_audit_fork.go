package main

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/TuPK/multica/server/internal/cli"
	"github.com/TuPK/multica/server/internal/sdlcaudit"
)

// `delegora audit` is the deterministic half of the SDLC-Audit squad (docs/specs/sdlc-audit/spec.md).
// It calls no model. Every command prints JSON on stdout and keeps the audit in <dir>.

var auditCmd = &cobra.Command{
	Use:   "audit",
	Short: "Run the deterministic steps of a project audit",
	Long: `Read a project's dossier and code, record findings with evidence, answer checklists, run
tests, score and fill the report forms. Every command prints JSON and keeps the audit in
<dir>. None of them calls a model or writes to the audited source. Exit code 2 means a check
found something to fix.`,
}

var auditInitCmd = &cobra.Command{
	Use:   "init",
	Short: "Start an audit: pin the versions, export them, read the dossier",
	Long: `Reads audit-profile.yaml, pins the target and baseline commits, exports both trees under
<dir>/src and stores the dossier's text. Every default it applies is listed in "assumptions".
"stop" names a reason not to go on; the exit code stays 0.`,
	Args: cobra.NoArgs,
	RunE: runAuditInit,
}

var auditCriteriaCmd = &cobra.Command{Use: "criteria", Short: "Work with the audit criteria"}

var auditCriteriaCheckCmd = &cobra.Command{
	Use:   "check [pack-directory]",
	Short: "Check a form pack for contradictions; exits 2 when it finds one",
	Args:  cobra.MaximumNArgs(1),
	RunE:  runAuditCriteriaCheck,
}

var auditCriteriaListCmd = &cobra.Command{
	Use:   "list",
	Short: "Print the criteria of an area with what was concluded about each",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, _ []string) error {
		run, err := openAuditRun(cmd)
		if err != nil {
			return err
		}
		area, _ := cmd.Flags().GetString("area")
		list, err := run.CriteriaOf(sdlcaudit.Area(area))
		if err != nil {
			return err
		}
		return printAudit(cmd, map[string]any{"criteria": list}, nil)
	},
}

var auditIngestCmd = &cobra.Command{
	Use:   "ingest",
	Short: "Classify the dossier and print the state of every document",
	Args:  cobra.NoArgs,
	RunE:  runAuditIngest,
}

var auditInventoryCmd = &cobra.Command{
	Use:   "inventory",
	Short: "List the APIs, tables, columns, settings, screens and pipeline steps in the code",
	Args:  cobra.NoArgs,
	RunE:  runAuditInventory,
}

var auditDiffCmd = &cobra.Command{
	Use:   "diff",
	Short: "Compare the baseline and target versions of the code and the dossier",
	Args:  cobra.NoArgs,
	RunE:  runAuditDiff,
}

var auditTraceCmd = &cobra.Command{
	Use:   "trace",
	Short: "Link the documents by requirement id and print the broken links",
	Args:  cobra.NoArgs,
	RunE:  runAuditTrace,
}

var auditSearchCmd = &cobra.Command{
	Use:   "search",
	Short: "Look for text in the dossier or code and keep the search as evidence",
	Long: `Ignores case, spacing and line breaks, and matches both Unicode forms of Vietnamese.
A --scope is docs, a document type such as SRS, a document path, code, code:<source> or
code:baseline. The printed id is the evidence that something is absent.`,
	Args: cobra.NoArgs,
	RunE: runAuditSearch,
}

var auditBundleCmd = &cobra.Command{
	Use:   "bundle",
	Short: "Pack what this task wrote into a file to attach to its issue",
	Args:  cobra.NoArgs,
	RunE:  runAuditBundle,
}

var auditRestoreCmd = &cobra.Command{
	Use:   "restore",
	Short: "Put an audit together from the bundles attached to a request and its child issues",
	Args:  cobra.NoArgs,
	RunE:  runAuditRestore,
}

func init() {
	auditCriteriaCmd.AddCommand(auditCriteriaCheckCmd, auditCriteriaListCmd)
	auditCriteriaListCmd.Flags().String("area", "", "code, docs, trace, test, perf or ops")
	auditCmd.PersistentFlags().String("dir", ".audit", "The audit directory")
	auditCmd.AddCommand(auditInitCmd, auditCriteriaCmd, auditIngestCmd, auditInventoryCmd, auditDiffCmd, auditTraceCmd, auditSearchCmd, auditBundleCmd, auditRestoreCmd)

	f := auditInitCmd.Flags()
	f.String("profile", "", "Path of audit-profile.yaml (default: looked for in the dossier and the repositories)")
	f.String("dossier", "", "Folder with the project's documents")
	f.StringArray("repo", nil, "A source as <name>=<path>; repeat the flag for several (default: the project snapshot)")
	f.String("previous", "", "Folder with ket-qua.json of the previous audit (default: downloaded from history.previous_run)")
	f.StringArray("forms", nil, "New forms, checklists or regulations of the organisation: a folder, a file or a zip; repeat the flag for several. The others stay as they were")
	f.String("squad", "", "Squad id; checks that its agents can all read a source that exists on one machine only")

	auditInventoryCmd.Flags().StringSlice("kind", nil, "Also print the items of these kinds: api, table, column, config, module, screen, pipeline")
	auditSearchCmd.Flags().StringArray("scope", nil, "Where to look; repeat the flag for several (required)")
	auditSearchCmd.Flags().StringArray("query", nil, "Text to look for; repeat the flag for several (required)")
	auditBundleCmd.Flags().String("task", "", "The task key, for example code or final_test")
	auditBundleCmd.Flags().Bool("base", false, "Pack the base bundle that every other task starts from")
	auditBundleCmd.Flags().String("out", ".", "Folder for the packed files")
	auditRestoreCmd.Flags().String("issue", "", "The audit request")
	auditRestoreCmd.Flags().StringArray("file", nil, "A bundle on disk; repeat the flag for several, instead of --issue")
	auditRestoreCmd.Flags().StringArray("repo", nil, "A source as <name>=<path>, to rebuild the pinned code (default: the project snapshot)")
	auditRestoreCmd.Flags().Bool("no-code", false, "Restore without the code")

	rootCmd.AddCommand(auditCmd)
}

// auditExit is replaced in tests.
var auditExit = os.Exit

const auditExitProblems = 2

func auditDir(cmd *cobra.Command) string {
	dir, _ := cmd.Flags().GetString("dir")
	return dir
}

func openAuditRun(cmd *cobra.Command) (*sdlcaudit.Run, error) {
	return sdlcaudit.OpenRun(auditDir(cmd))
}

// printAudit writes the result of a command. With problems the exit code is 2.
func printAudit(cmd *cobra.Command, v any, problems []string) error {
	if err := writeJSON(cmd.OutOrStdout(), v); err != nil {
		return err
	}
	if len(problems) > 0 {
		auditExit(auditExitProblems)
	}
	return nil
}

// auditRepos reads --repo. Without it the project snapshot is the source; a snapshot that is
// only a folder around several repositories gives one source for each.
func auditRepos(cmd *cobra.Command) (map[string]string, error) {
	list, _ := cmd.Flags().GetStringArray("repo")
	repos := map[string]string{}
	for _, r := range list {
		name, dir, ok := strings.Cut(r, "=")
		if !ok || name == "" || dir == "" || strings.ContainsAny(name, `/\:`) {
			return nil, fmt.Errorf("--repo %q must be <name>=<path>", r)
		}
		repos[name] = dir
	}
	snapshot := os.Getenv("DELEGORA_PROJECT_SNAPSHOT")
	if len(repos) > 0 || snapshot == "" {
		return repos, nil
	}
	if _, err := os.Stat(filepath.Join(snapshot, ".git")); err == nil {
		return map[string]string{"project": snapshot}, nil
	}
	entries, err := os.ReadDir(snapshot)
	if err != nil {
		return nil, err
	}
	for _, e := range entries {
		if _, err := os.Stat(filepath.Join(snapshot, e.Name(), ".git")); e.IsDir() && err == nil {
			repos[e.Name()] = filepath.Join(snapshot, e.Name())
		}
	}
	if len(repos) == 0 {
		repos["project"] = snapshot
	}
	return repos, nil
}

func runAuditInit(cmd *cobra.Command, _ []string) error {
	repos, err := auditRepos(cmd)
	if err != nil {
		return err
	}
	o := sdlcaudit.InitOptions{Dir: auditDir(cmd), Repos: repos, Snapshot: os.Getenv("DELEGORA_PROJECT_SNAPSHOT_MANIFEST")}
	o.ProfilePath, _ = cmd.Flags().GetString("profile")
	o.DossierPath, _ = cmd.Flags().GetString("dossier")
	o.PreviousDir, _ = cmd.Flags().GetString("previous")
	o.Forms, _ = cmd.Flags().GetStringArray("forms")
	if o.DossierPath == "" && os.Getenv("DELEGORA_PROJECT_SNAPSHOT") != "" {
		o.DossierPath = snapshotDossier(os.Getenv("DELEGORA_PROJECT_SNAPSHOT"), repos)
	}
	if o.PreviousDir == "" {
		dir, cleanup, err := previousAudit(cmd, o)
		if err != nil {
			fmt.Fprintln(os.Stderr, "previous audit not loaded:", err)
		}
		defer cleanup()
		o.PreviousDir = dir
	}
	packs, cleanPacks, err := approvedPacks(cmd, sdlcaudit.PackName(o))
	defer cleanPacks()
	if err != nil {
		fmt.Fprintln(os.Stderr, "approved forms not loaded:", err)
		o.PacksLost = true
	}
	o.Packs = packs
	run, err := sdlcaudit.InitRun(o)
	if err != nil {
		return err
	}
	if squad, _ := cmd.Flags().GetString("squad"); squad != "" && run.State.Stop == "" {
		if err := checkAuditMachines(cmd, run, squad); err != nil {
			return err
		}
	}
	return printAudit(cmd, map[string]any{"dir": run.Dir, "stop": run.State.Stop, "pack": run.State.Pack, "state": run.State}, nil)
}

// snapshotDossier returns the first folder beside the repositories of a snapshot, because a
// parent folder is how a machine offers both code and dossier.
func snapshotDossier(snapshot string, repos map[string]string) string {
	if _, single := repos["project"]; single {
		return ""
	}
	entries, _ := os.ReadDir(snapshot)
	for _, e := range entries {
		if _, isRepo := repos[e.Name()]; e.IsDir() && !isRepo && !strings.HasPrefix(e.Name(), ".") {
			return filepath.Join(snapshot, e.Name())
		}
	}
	return ""
}

// previousAudit downloads the outcome of history.previous_run.
func previousAudit(cmd *cobra.Command, o sdlcaudit.InitOptions) (dir string, cleanup func(), err error) {
	cleanup = func() {}
	issue, err := sdlcaudit.PreviousRun(o)
	if err != nil || issue == "" {
		return "", cleanup, nil // InitRun reports a broken profile
	}
	client, err := newAPIClient(cmd)
	if err != nil {
		return "", cleanup, err
	}
	ctx, cancel := context.WithTimeout(cmd.Context(), cli.AtLeastAPITimeout(5*time.Minute))
	defer cancel()
	if dir, err = os.MkdirTemp("", "audit-previous"); err != nil {
		return "", cleanup, err
	}
	cleanup = func() { _ = os.RemoveAll(dir) }
	list, err := auditAttachments(ctx, client, issue)
	if err != nil {
		return "", cleanup, err
	}
	for _, name := range []string{sdlcaudit.OutcomeFile, "bo-bao-cao.zip"} {
		// The newest file of that name is the final report.
		for _, a := range slices.Backward(list) {
			if a.Filename != name {
				continue
			}
			raw, err := downloadAttachment(ctx, client, a.ID)
			if err != nil {
				return "", cleanup, err
			}
			if name != sdlcaudit.OutcomeFile {
				if raw, err = zipFile(raw, sdlcaudit.OutcomeFile); err != nil {
					return "", cleanup, err
				}
			}
			return dir, cleanup, os.WriteFile(filepath.Join(dir, sdlcaudit.OutcomeFile), raw, 0o600)
		}
	}
	return "", cleanup, fmt.Errorf("%s has no %s", issue, sdlcaudit.OutcomeFile)
}

func zipFile(archive []byte, name string) ([]byte, error) {
	zr, err := zip.NewReader(bytes.NewReader(archive), int64(len(archive)))
	if err != nil {
		return nil, err
	}
	for _, f := range zr.File {
		if path.Base(f.Name) != name {
			continue
		}
		r, err := f.Open()
		if err != nil {
			return nil, err
		}
		defer r.Close()
		return io.ReadAll(io.LimitReader(r, 100<<20))
	}
	return nil, fmt.Errorf("the archive has no %s", name)
}

type auditAttachment struct {
	ID        string `json:"id"`
	Filename  string `json:"filename"`
	CreatedAt string `json:"created_at"`
}

// downloadAttachment asks for the attachment first, because only that answer holds a
// download link that is still valid.
func downloadAttachment(ctx context.Context, client *cli.APIClient, id string) ([]byte, error) {
	var a struct {
		DownloadURL string `json:"download_url"`
	}
	if err := client.GetJSON(ctx, "/api/attachments/"+url.PathEscape(id), &a); err != nil {
		return nil, err
	}
	return client.DownloadFile(ctx, a.DownloadURL)
}

// auditAttachments lists the files of a request and of the issues below it, oldest first.
func auditAttachments(ctx context.Context, client *cli.APIClient, issue string) ([]auditAttachment, error) {
	ref, err := resolveIssueRef(ctx, client, issue)
	if err != nil {
		return nil, fmt.Errorf("resolve issue: %w", err)
	}
	var out []auditAttachment
	seen := map[string]bool{ref.ID: true}
	for queue := []string{ref.ID}; len(queue) > 0; queue = queue[1:] {
		id := url.PathEscape(queue[0])
		var files []auditAttachment
		if err := client.GetJSON(ctx, "/api/issues/"+id+"/attachments", &files); err != nil {
			return nil, fmt.Errorf("list attachments: %w", err)
		}
		out = append(out, files...)
		var below struct {
			Issues []struct {
				ID string `json:"id"`
			} `json:"issues"`
		}
		if err := client.GetJSON(ctx, "/api/issues/"+id+"/children", &below); err != nil {
			return nil, fmt.Errorf("list child issues: %w", err)
		}
		for _, c := range below.Issues {
			if !seen[c.ID] {
				seen[c.ID] = true
				queue = append(queue, c.ID)
			}
		}
	}
	slices.SortStableFunc(out, func(a, b auditAttachment) int { return strings.Compare(a.CreatedAt, b.CreatedAt) })
	return out, nil
}

// checkAuditMachines stops an audit whose agents run on several machines while a source
// exists on this one only.
func checkAuditMachines(cmd *cobra.Command, run *sdlcaudit.Run, squad string) error {
	local := ""
	for _, s := range run.State.Sources {
		if !sourceHasRemote(run, s) {
			local = s.Name
		}
	}
	if local == "" {
		return nil
	}
	client, err := newAPIClient(cmd)
	if err != nil {
		return err
	}
	ctx, cancel := cli.APIContext(cmd.Context())
	defer cancel()
	var members []struct {
		MemberType string `json:"member_type"`
		MemberID   string `json:"member_id"`
	}
	var agents []struct {
		ID        string `json:"id"`
		RuntimeID string `json:"runtime_id"`
	}
	var runtimes []struct {
		ID       string  `json:"id"`
		DaemonID *string `json:"daemon_id"`
	}
	for p, into := range map[string]any{"/api/squads/" + url.PathEscape(squad) + "/members": &members, "/api/agents": &agents, "/api/runtimes": &runtimes} {
		if err := client.GetJSON(ctx, p, into); err != nil {
			return fmt.Errorf("check the squad's machines: %w", err)
		}
	}
	machine := map[string]string{}
	for _, r := range runtimes {
		machine[r.ID] = r.ID
		if r.DaemonID != nil && *r.DaemonID != "" {
			machine[r.ID] = *r.DaemonID
		}
	}
	machines := map[string]bool{}
	for _, a := range agents {
		if slices.ContainsFunc(members, func(m struct {
			MemberType string `json:"member_type"`
			MemberID   string `json:"member_id"`
		}) bool {
			return m.MemberType == "agent" && m.MemberID == a.ID
		}) && a.RuntimeID != "" {
			if id := machine[a.RuntimeID]; id != "" {
				machines[id] = true
			}
		}
	}
	if len(machines) < 2 {
		return nil
	}
	run.State.Stop = sdlcaudit.StopSingleMachine
	fmt.Fprintf(os.Stderr, "source %s has no git remote and the squad runs on %d machines\n", local, len(machines))
	return run.Save()
}

func sourceHasRemote(run *sdlcaudit.Run, s sdlcaudit.Source) bool {
	if strings.Contains(run.State.Profile.Source.Repo, "://") || strings.HasPrefix(run.State.Profile.Source.Repo, "git@") {
		return true
	}
	if m := os.Getenv("DELEGORA_PROJECT_SNAPSHOT_MANIFEST"); m != "" {
		if remote, err := sdlcaudit.SnapshotRemote(m); err == nil && remote {
			return true
		}
	}
	out, err := exec.Command("git", "-C", s.Path, "remote").Output()
	return err == nil && len(bytes.TrimSpace(out)) > 0
}

func runAuditCriteriaCheck(cmd *cobra.Command, args []string) error {
	dir := ""
	if len(args) == 1 {
		dir = args[0]
	} else if st, err := os.Stat(filepath.Join(auditDir(cmd), "pack")); err == nil && st.IsDir() {
		dir = filepath.Join(auditDir(cmd), "pack")
	}
	c, err := sdlcaudit.LoadCriteria(dir)
	if err != nil {
		return err
	}
	problems := append(append([]string{}, c.Problems()...), sdlcaudit.CheckForms(c, dir)...)
	return printAudit(cmd, map[string]any{
		"ok": len(problems) == 0, "problems": problems, "provisional": c.Provisional,
		"criteria": len(c.Criteria), "items": len(c.Items), "documents": len(c.Documents), "checklists": len(c.Checklists), "forms": len(c.Forms),
	}, problems)
}

func runAuditIngest(cmd *cobra.Command, _ []string) error {
	run, err := openAuditRun(cmd)
	if err != nil {
		return err
	}
	d, err := run.Ingest()
	if err != nil {
		return err
	}
	return printAudit(cmd, d, nil)
}

func runAuditInventory(cmd *cobra.Command, _ []string) error {
	run, err := openAuditRun(cmd)
	if err != nil {
		return err
	}
	all, err := run.BuildInventories()
	if err != nil {
		return err
	}
	kinds, _ := cmd.Flags().GetStringSlice("kind")
	out := map[string]any{}
	for which, inv := range all {
		counts := map[string]int{}
		items := []sdlcaudit.Item{}
		for _, i := range inv.Items {
			counts[i.Kind]++
			if slices.Contains(kinds, i.Kind) {
				items = append(items, i)
			}
		}
		v := map[string]any{"counts": counts, "coverage": inv.Coverage, "secrets": inv.Secrets, "file": filepath.Join(run.Dir, "inventory-"+which+".json")}
		if len(kinds) > 0 {
			v["items"] = items
		}
		out[which] = v
	}
	return printAudit(cmd, out, nil)
}

func runAuditDiff(cmd *cobra.Command, _ []string) error {
	run, err := openAuditRun(cmd)
	if err != nil {
		return err
	}
	d, err := run.Diff()
	if err != nil {
		return err
	}
	return printAudit(cmd, d, nil)
}

func runAuditTrace(cmd *cobra.Command, _ []string) error {
	run, err := openAuditRun(cmd)
	if err != nil {
		return err
	}
	t, err := run.Trace()
	if err != nil {
		return err
	}
	return printAudit(cmd, map[string]any{"ids": len(t.Rows), "orphans": t.Orphans, "file": filepath.Join(run.Dir, "trace.json")}, nil)
}

func runAuditSearch(cmd *cobra.Command, _ []string) error {
	run, err := openAuditRun(cmd)
	if err != nil {
		return err
	}
	scope, _ := cmd.Flags().GetStringArray("scope")
	queries, _ := cmd.Flags().GetStringArray("query")
	rec, err := run.Search(scope, queries)
	if err != nil {
		return err
	}
	return printAudit(cmd, rec, nil)
}

func runAuditBundle(cmd *cobra.Command, _ []string) error {
	run, err := openAuditRun(cmd)
	if err != nil {
		return err
	}
	base, _ := cmd.Flags().GetBool("base")
	task, _ := cmd.Flags().GetString("task")
	out, _ := cmd.Flags().GetString("out")
	if base == (task != "") {
		return errors.New("pass either --base or --task <key>")
	}
	changed, err := run.CheckSourceUntouched(os.Getenv("DELEGORA_PROJECT_SNAPSHOT_MANIFEST"))
	if err != nil {
		return err
	}
	var files []string
	if base {
		files, err = run.WriteBase(out)
	} else {
		files, err = run.WriteTask(task, out)
	}
	if err != nil {
		return err
	}
	return printAudit(cmd, map[string]any{"files": files, "source_changed": changed}, nil)
}

func runAuditRestore(cmd *cobra.Command, _ []string) error {
	issue, _ := cmd.Flags().GetString("issue")
	files, _ := cmd.Flags().GetStringArray("file")
	if (issue == "") == (len(files) == 0) {
		return errors.New("pass either --issue <request> or --file <bundle>")
	}
	var repos map[string]string
	if noCode, _ := cmd.Flags().GetBool("no-code"); !noCode {
		var err error
		if repos, err = auditRepos(cmd); err != nil {
			return err
		}
	}
	if issue != "" {
		dir, err := os.MkdirTemp("", "audit-restore")
		if err != nil {
			return err
		}
		defer os.RemoveAll(dir)
		if files, err = downloadBundles(cmd, issue, dir); err != nil {
			return err
		}
	}
	run, err := sdlcaudit.Restore(files, repos, auditDir(cmd))
	if err != nil {
		return err
	}
	names := make([]string, len(files))
	for i, f := range files {
		names[i] = strings.TrimLeft(filepath.Base(f), "0123456789-")
	}
	return printAudit(cmd, map[string]any{"dir": run.Dir, "run_id": run.State.RunID, "bundles": names, "code": len(repos) > 0}, nil)
}

func downloadBundles(cmd *cobra.Command, issue, dir string) ([]string, error) {
	client, err := newAPIClient(cmd)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(cmd.Context(), cli.AtLeastAPITimeout(10*time.Minute))
	defer cancel()
	list, err := auditAttachments(ctx, client, issue)
	if err != nil {
		return nil, err
	}
	var files []string
	for i, a := range list {
		if !sdlcaudit.IsBundle(a.Filename) {
			continue
		}
		raw, err := downloadAttachment(ctx, client, a.ID)
		if err != nil {
			return nil, fmt.Errorf("download %s: %w", a.Filename, err)
		}
		// Two rounds of a task attach files of one name.
		file := filepath.Join(dir, fmt.Sprintf("%04d-%s", i, filepath.Base(a.Filename)))
		if err := os.WriteFile(file, raw, 0o600); err != nil {
			return nil, err
		}
		files = append(files, file)
	}
	if len(files) == 0 {
		return nil, fmt.Errorf("%s and its child issues have no audit bundle", issue)
	}
	return files, nil
}
