package main

import (
	"github.com/spf13/cobra"
)

var auditEvidenceCmd = &cobra.Command{Use: "evidence", Short: "Accept evidence the project hands in"}

var auditEvidenceImportCmd = &cobra.Command{
	Use:   "import [folder]",
	Short: "Read SonarQube measures, SARIF, monitoring data, test results and declared documents",
	Long: `Without a folder it reads the files of documents.evidence_path that came with the audit.

evidence.yaml in that folder, or --manifest, says what the files are:

  version: 1
  files:
    - file: pentest.pdf
      kind: pentest                 # also os, backup, alert, apm, level, code_quality, security_scan, series
      system: shop-main
      version: 1.5.0
      date: 2026-11-20
      by: Security team
      metrics: { pentest.open: 0 }
      quotes: { pentest.open: "Open findings: 0" }   # words of the file that state the number

A declared number counts only when its quote is in the file. When the project gave no quotes, copy its
evidence.yaml, add them from the files and pass the copy with --manifest. Files of another system or major
version and files that are too old are refused; their audit items stay NOT_ASSESSED. Server monitoring is
CSV with the columns time, subject, metric, value and counts only during a load test, so import again
after the load tests ran. Each import replaces the one before.`,
	Args: cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		run, err := openAuditRun(cmd)
		if err != nil {
			return err
		}
		dir := ""
		if len(args) > 0 {
			dir = args[0]
		}
		manifest, _ := cmd.Flags().GetString("manifest")
		rep, err := run.ImportEvidence(dir, manifest)
		if err != nil {
			return err
		}
		return printAudit(cmd, rep, nil)
	},
}

var auditEvidenceStatusCmd = &cobra.Command{
	Use:   "status",
	Short: "Show what was accepted, refused and not confirmed",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, _ []string) error {
		run, err := openAuditRun(cmd)
		if err != nil {
			return err
		}
		rep, err := run.Evidence()
		if err != nil {
			return err
		}
		return printAudit(cmd, rep, nil)
	},
}

func init() {
	auditEvidenceImportCmd.Flags().String("manifest", "", "Use this file instead of evidence.yaml in the folder")
	auditEvidenceCmd.AddCommand(auditEvidenceImportCmd, auditEvidenceStatusCmd)
	auditCmd.AddCommand(auditEvidenceCmd)
}
