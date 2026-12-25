package main

import (
	"errors"
	"io"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/TuPK/multica/server/internal/sdlcaudit"
)

const auditReportExample = `{"summary":"...","conclusion":"...","items":{"<item id>":"<remark>"},"recommendations":["..."],
 "root_causes":[{"area":"perf","cause":"...","evidence":"...","refuted_by":"...","retest":"..."}],
 "retest":["..."],
 "updates":[{"document_type":"SRS","section":"<heading>","change":"add","text":"...","finding_ids":["CODE-001"]}]}`

var auditReportCmd = &cobra.Command{
	Use:   "report",
	Short: "Fill the report forms and pack the report set",
	Long: `Scores the audit and writes the whole report set into --out: every form, the findings, the
evidence and ket-qua.json, plus the archives to attach. The verdict comes from the score;
report.json, named by --text, cannot change it. All its fields, each optional:

` + auditReportExample,
	Args: cobra.NoArgs,
	RunE: runAuditReport,
}

var auditReportCheckCmd = &cobra.Command{
	Use:   "check",
	Short: "Check a written report set against the score; exits 2 when it must not go out",
	Args:  cobra.NoArgs,
	RunE:  runAuditReportCheck,
}

var auditNotifyCmd = &cobra.Command{
	Use:   "notify",
	Short: "Send the conclusion to the chat the audit profile names, once",
	Long: `Sends numbers and a link, never text from the project. The profile names the variable that
holds the chat id (notify.telegram_chat_env); the bot token is read from AUDIT_TELEGRAM_TOKEN.
Without either the command does nothing. A failed message does not fail the audit.`,
	Args: cobra.NoArgs,
	RunE: runAuditNotify,
}

func init() {
	auditReportCmd.AddCommand(auditReportCheckCmd)
	auditCmd.AddCommand(auditReportCmd, auditNotifyCmd)
	auditReportCmd.PersistentFlags().String("out", "audit-report", "Folder of the report set")
	auditReportCmd.Flags().String("text", "", `report.json, or "-" for stdin`)
	auditNotifyCmd.Flags().String("link", "", "Address of the audit request")
}

func runAuditReport(cmd *cobra.Command, _ []string) error {
	run, err := openAuditRun(cmd)
	if err != nil {
		return err
	}
	var text sdlcaudit.ReportText
	if file, _ := cmd.Flags().GetString("text"); file != "" {
		var raw []byte
		if file == "-" {
			raw, err = io.ReadAll(cmd.InOrStdin())
		} else {
			raw, err = os.ReadFile(file)
		}
		if err != nil {
			return err
		}
		if text, err = sdlcaudit.ParseReportText(raw); err != nil {
			return err
		}
	}
	out, err := auditReportDir(cmd, run)
	if err != nil {
		return err
	}
	files, err := run.WriteReport(out, text)
	if err != nil {
		return err
	}
	return printAudit(cmd, files, nil)
}

// auditReportDir refuses a folder inside the audit, which would pack the report into every
// later bundle.
func auditReportDir(cmd *cobra.Command, run *sdlcaudit.Run) (string, error) {
	out, _ := cmd.Flags().GetString("out")
	full, err := filepath.Abs(out)
	if err != nil {
		return "", err
	}
	audit, err := filepath.Abs(run.Dir)
	if err != nil {
		return "", err
	}
	if rel, err := filepath.Rel(audit, full); err == nil && filepath.IsLocal(rel) {
		return "", errors.New("--out must not be inside the audit directory")
	}
	return full, nil
}

func runAuditReportCheck(cmd *cobra.Command, _ []string) error {
	run, err := openAuditRun(cmd)
	if err != nil {
		return err
	}
	score, err := run.Score()
	if err != nil {
		return err
	}
	out, _ := cmd.Flags().GetString("out")
	problems := sdlcaudit.CheckReport(out, score)
	return printAudit(cmd, map[string]any{"verdict": score.Verdict, "problems": problems}, problems)
}

func runAuditNotify(cmd *cobra.Command, _ []string) error {
	run, err := openAuditRun(cmd)
	if err != nil {
		return err
	}
	link, _ := cmd.Flags().GetString("link")
	c := sdlcaudit.NotifyConfig{Token: os.Getenv("AUDIT_TELEGRAM_TOKEN")}
	if name := run.State.Profile.Notify.TelegramChatEnv; name != "" {
		c.ChatID = os.Getenv(name)
	}
	res, err := run.NotifyOnce(cmd.Context(), c, link)
	if err != nil {
		return err
	}
	return printAudit(cmd, res, nil)
}
