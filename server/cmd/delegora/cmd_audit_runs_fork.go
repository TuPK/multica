package main

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"time"

	"github.com/spf13/cobra"

	"github.com/TuPK/multica/server/internal/cli"
	"github.com/TuPK/multica/server/internal/sdlcaudit"
)

var auditDoctorCmd = &cobra.Command{
	Use:   "doctor",
	Short: "Say which tests this machine can run, and install the tools for them",
	Long: `Looks for Node.js, Playwright, Lighthouse, a browser, Java and JMeter. --install puts the pinned
versions below ~/.delegora/audit-tools; Java is never installed. --from takes them from a
folder instead of the internet: node_modules, browsers and the JMeter archive of another
machine's folder. A test whose tool is missing ends as NOT_RUN and the audit goes on.`,
	Args: cobra.NoArgs,
	RunE: runAuditDoctor,
}

var auditRunCmd = &cobra.Command{Use: "run", Short: "Follow, stop and clean up test runs"}

var auditRunStatusCmd = &cobra.Command{
	Use:   "status <id>",
	Short: "Print the result of a run, or RUNNING",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		run, err := openAuditRun(cmd)
		if err != nil {
			return err
		}
		res, err := sdlcaudit.RunStatus(run, args[0])
		if err != nil {
			return err
		}
		return printAudit(cmd, res, nil)
	},
}

var auditRunWaitCmd = &cobra.Command{
	Use:   "wait <id>",
	Short: "Wait for a run and print its result, or RUNNING when --max is over",
	Long: `Call it again while it prints RUNNING. A run nobody waits for is stopped: a load run after 3
minutes, any other after 15.`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		run, err := openAuditRun(cmd)
		if err != nil {
			return err
		}
		limit, _ := cmd.Flags().GetDuration("max")
		res, err := sdlcaudit.WaitRun(run, args[0], limit)
		if err != nil {
			return err
		}
		return printAudit(cmd, res, nil)
	},
}

var auditRunCancelCmd = &cobra.Command{
	Use:   "cancel <id>",
	Short: "Stop a run",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		run, err := openAuditRun(cmd)
		if err != nil {
			return err
		}
		res, err := sdlcaudit.CancelRun(run, args[0])
		if err != nil {
			return err
		}
		return printAudit(cmd, res, nil)
	},
}

var auditRunExcludeCmd = &cobra.Command{
	Use:   "exclude <id>",
	Short: "Keep a file of a run out of the report, for example a picture with personal data",
	Long:  `<id> is a run such as web-1, or "screens" for the captured screens.`,
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		run, err := openAuditRun(cmd)
		if err != nil {
			return err
		}
		file, _ := cmd.Flags().GetString("file")
		reason, _ := cmd.Flags().GetString("reason")
		list, err := run.ExcludeFile(args[0], file, reason)
		if err != nil {
			return err
		}
		return printAudit(cmd, map[string]any{"excluded": list}, nil)
	},
}

var auditRunSuperviseCmd = &cobra.Command{
	Use:    "supervise <id>",
	Hidden: true,
	Args:   cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		run, err := openAuditRun(cmd)
		if err != nil {
			return err
		}
		return sdlcaudit.Supervise(context.WithoutCancel(cmd.Context()), run, args[0])
	},
}

func init() {
	auditRunCmd.AddCommand(auditRunStatusCmd, auditRunWaitCmd, auditRunCancelCmd, auditRunExcludeCmd, auditRunSuperviseCmd)
	auditCmd.AddCommand(auditDoctorCmd, auditRunCmd)
	auditDoctorCmd.Flags().Bool("install", false, "Install what is missing")
	auditDoctorCmd.Flags().String("from", "", "Folder to install from, without internet")
	auditRunWaitCmd.Flags().Duration("max", 9*time.Minute, "Longest time to wait")
	auditRunExcludeCmd.Flags().String("file", "", "File inside the run (required)")
	auditRunExcludeCmd.Flags().String("reason", "", "Why it is left out (required)")
}

func runAuditDoctor(cmd *cobra.Command, _ []string) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	o := sdlcaudit.DoctorOptions{Home: home}
	o.Install, _ = cmd.Flags().GetBool("install")
	o.From, _ = cmd.Flags().GetString("from")
	if o.ParallelTasks, err = runtimeTaskLimit(cmd); err != nil {
		fmt.Fprintln(os.Stderr, "the task limit of the runtime is not known:", err)
	}
	rep, err := sdlcaudit.Doctor(cmd.Context(), o)
	if err != nil {
		return err
	}
	return printAudit(cmd, rep, nil)
}

// runtimeTaskLimit is how many tasks the runtime of this task may run at once, 0 for no limit.
func runtimeTaskLimit(cmd *cobra.Command) (int, error) {
	agent := os.Getenv("DELEGORA_AGENT_ID")
	if agent == "" || tryResolveServerURL(cmd) == "" {
		return 0, nil
	}
	client, err := newAPIClient(cmd)
	if err != nil {
		return 0, err
	}
	ctx, cancel := cli.APIContext(cmd.Context())
	defer cancel()
	var me struct {
		RuntimeID string `json:"runtime_id"`
	}
	if err := client.GetJSON(ctx, "/api/agents/"+url.PathEscape(agent), &me); err != nil {
		return 0, err
	}
	var runtimes []struct {
		ID    string `json:"id"`
		Limit *int   `json:"max_concurrent_tasks"`
	}
	if err := client.GetJSON(ctx, "/api/runtimes", &runtimes); err != nil {
		return 0, err
	}
	for _, r := range runtimes {
		if r.ID == me.RuntimeID && r.Limit != nil {
			return *r.Limit, nil
		}
	}
	return 0, nil
}
