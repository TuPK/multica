package main

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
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

var auditWebCmd = &cobra.Command{Use: "web", Short: "Check and run the web test cases"}

var auditWebCheckCmd = &cobra.Command{
	Use:   "check <web-cases.yaml>",
	Short: "Check the web cases and store them for the run",
	Long: `The file is a list of cases:

  - id: TC-03
    requirement: FR-06
    title: Search finds the order with the given code
    functions: [Search]            # names of main functions
    main: true
    preconditions: [Signed in]
    data: ["code: DS-1001"]
    steps: [Open the search page, Enter the code, Press Search]
    expected: [Only order DS-1001 is listed]
    mutates: false                 # true when it changes data; such cases run one by one
    destructive: false             # true when it deletes data, pays or sends something out
    not_automatable: ""            # the reason, for a case that has to be done by hand

--functions stores the list of main functions: {approved: false, functions: [{name, requirements,
not_automatable}]}. The automation ratios are computed over it. Exit code 2 means there are problems
and nothing was stored.`,
	Args: cobra.ExactArgs(1),
	RunE: runAuditWebCheck,
}

var auditWebRunCmd = &cobra.Command{
	Use:   "run",
	Short: "Start the scripts of the web cases in the background",
	Long: `--scripts is a folder with files named *.spec.mjs:

  import { test, expect } from "audit-web";
  test("TC-03: Search finds the order", async ({ page }) => {
    await page.goto("/ui/search");
    await page.getByLabel("Code").fill("DS-1001");
    await page.getByRole("button", { name: "Search" }).click();
    await expect(page.getByRole("listitem")).toHaveText(/DS-1001/);
  });

A title starts with the id of its case. The page is signed in with the account of the profile; a test of
the sign-in itself calls test.use({ signedIn: false }). When the form is unusual, login.mjs beside the
scripts exports default async ({ page, user, password, baseURL }) => {}. Only allowed hosts can be reached.

Prints the id of the run; follow it with ` + "`delegora audit run wait <id>`" + `.`,
	Args: cobra.NoArgs,
	RunE: runAuditWebRun,
}

var auditWebCaptureCmd = &cobra.Command{
	Use:   "capture <screens.yaml>",
	Short: "Photograph and measure the screens for the interface review, in the background",
	Long: `The file is a list of screens; the first 30 are captured, those of main functions first:

  - id: orders
    title: Order list
    path: /ui/orders
    main: true
    role: ""                       # anonymous: without signing in
    states:                        # optional; other things the screen can show
      - { name: loading, steps: ["hang **/orders"] }
      - { name: error, steps: ["fail **/orders"] }

` + sdlcaudit.StepHelp + `
"fail <url pattern>" and "hang <url pattern>" make requests of the page fail or never answer.

The results are in screens/: <id>.json, <id>-1440.png, <id>-1024.png, <id>-390.png and <id>-<state>.png.
--scripts is the folder of the web tests when it holds a login.mjs.`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		run, err := openAuditRun(cmd)
		if err != nil {
			return err
		}
		var list []sdlcaudit.Screen
		if err := readYAML(args[0], &list); err != nil {
			return err
		}
		o, err := webOptions(cmd)
		if err != nil {
			return err
		}
		plan, err := run.StartCapture(cmd.Context(), list, o)
		if err != nil {
			return err
		}
		return printAudit(cmd, plan, plan.Problems)
	},
}

var auditPageCmd = &cobra.Command{Use: "page", Short: "Check and run the page speed plan"}

var auditPageCheckCmd = &cobra.Command{
	Use:   "check <page-plan.yaml>",
	Short: "Check the plan and store it for the run",
	Long: `The plan:

  device: desktop                  # or mobile
  network: none                    # as it is; or 4g, slow-4g
  pages:
    - { id: orders, path: /ui/orders, mode: cold, key: true }   # empty cache, signed in
    - { id: orders, path: /ui/orders, mode: warm }              # filled cache
    - { id: search, path: /ui/search, mode: flow, steps: ["fill #code = DS-1001", "click #find", "wait li"] }

Each page is measured 3 times, and up to 5 times while the samples disagree about the limit. The limits
are those of the organisation; limits: { TTFB: { max: 800, required: true } } on a page adds one it does
not have. INP needs mode flow. A key page has to pass whatever the share of good pages.

` + sdlcaudit.StepHelp,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		run, err := openAuditRun(cmd)
		if err != nil {
			return err
		}
		var plan sdlcaudit.PagePlan
		if err := readYAML(args[0], &plan); err != nil {
			return err
		}
		problems, err := run.CheckPagePlan(plan)
		if err != nil {
			return err
		}
		return printAudit(cmd, map[string]any{"pages": len(plan.Pages), "problems": problems}, problems)
	},
}

var auditPageRunCmd = &cobra.Command{
	Use:   "run",
	Short: "Start the page measurements in the background",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, _ []string) error {
		run, err := openAuditRun(cmd)
		if err != nil {
			return err
		}
		o, err := webOptions(cmd)
		if err != nil {
			return err
		}
		res, err := run.StartPages(cmd.Context(), o)
		if err != nil {
			return err
		}
		return printAudit(cmd, res, nil)
	},
}

var auditLoadCmd = &cobra.Command{Use: "load", Short: "Build, check and run load tests"}

var auditLoadBuildCmd = &cobra.Command{
	Use:   "build <load-plan.yaml>",
	Short: "Check a load plan and write a JMeter script for each of its tests",
	Long: `The plan:

  target_users: 100                # 0 when nobody knows: the load then grows step by step
  previous_users: 0                # an upgrade: users of the last release's test
  data_file: orders.csv            # beside the plan; the first line names the columns
  tests:
    - { kind: load }               # smoke, baseline, step, load, peak, stress, spike, stability
  transactions:
    - name: Sign in
      once: true                   # once for each user, before the others
      method: POST
      path: /login
      body: '{"username":"{{user}}","password":"{{password}}"}'
      extract: [{ var: token, json_path: $.token }]
    - name: List orders
      class: simple                # limits can be given for a class
      method: GET
      path: /orders
      weight: 3
      headers: { Authorization: "Bearer {{token}}" }
      assert: { status: 200, contains: DS- }

Users, ramp-up, duration and think time are filled in where a test gives none. A load test without
users runs at each level of the organisation around target_users.`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		run, err := openAuditRun(cmd)
		if err != nil {
			return err
		}
		var plan sdlcaudit.LoadPlan
		if err := readYAML(args[0], &plan); err != nil {
			return err
		}
		out, err := run.BuildLoad(plan, filepath.Dir(args[0]))
		if err != nil {
			return err
		}
		return printAudit(cmd, out, out.Problems)
	},
}

var auditLoadCheckCmd = &cobra.Command{
	Use:   "check <script.jmx>...",
	Short: "Check JMeter scripts of the project",
	Long: `Names hard-coded data and credentials, missing assertions, correlation, think time, ramp-up, timeouts
and limits, heavy listeners and hosts that are not allowed. The result answers the matching questions of
the script checklist, so give only scripts the project handed in.`,
	Args: cobra.MinimumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		run, err := openAuditRun(cmd)
		if err != nil {
			return err
		}
		list, err := run.CheckLoadScripts(args)
		if err != nil {
			return err
		}
		var problems []string
		for _, c := range list {
			for _, p := range c.Problems {
				problems = append(problems, p.Code)
			}
		}
		return printAudit(cmd, map[string]any{"scripts": list}, problems)
	},
}

var auditLoadRunCmd = &cobra.Command{
	Use:   "run",
	Short: "Start the stored load tests in the background",
	Long: `One user first calls every transaction once. The load tests themselves run only when a member allowed
them in a comment on load.authorization_issue or on the audit request, for example:

` + sdlcaudit.GrantTemplate + `

The newest such comment counts; one with the line "revoked" below the title ends the permission. Comments
of agents have no effect. Tests that may not run are stored as NOT_RUN with the reason and their script.`,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, _ []string) error {
		run, err := openAuditRun(cmd)
		if err != nil {
			return err
		}
		o := sdlcaudit.LoadOptions{}
		if o.Home, err = os.UserHomeDir(); err != nil {
			return err
		}
		o.BaseURL, _ = cmd.Flags().GetString("base-url")
		o.Again, _ = cmd.Flags().GetBool("again")
		o.Grant, o.Refused = auditLoadGrant(cmd, run.State.Profile.Load.AuthorizationIssue)
		res, err := run.StartLoad(cmd.Context(), o)
		if err != nil {
			return err
		}
		if o.Grant == nil {
			fmt.Fprintf(os.Stderr, "no load tests: %s\nA member can allow them with this comment:\n\n%s\n", o.Refused, sdlcaudit.GrantTemplate)
		}
		return printAudit(cmd, res, nil)
	},
}

// auditLoadGrant reads the permission from the issues on the server, never from a file, or
// says why there is none.
func auditLoadGrant(cmd *cobra.Command, authorization string) (*sdlcaudit.LoadGrant, string) {
	request, _ := cmd.Flags().GetString("issue")
	var comments []sdlcaudit.GrantComment
	if authorization != "" || request != "" {
		if tryResolveServerURL(cmd) == "" {
			return nil, "chưa kết nối máy chủ Delegora nên không đọc được cho phép bắn tải"
		}
		client, err := newAPIClient(cmd)
		if err != nil {
			return nil, "không đọc được cho phép bắn tải: " + err.Error()
		}
		for _, issue := range []string{authorization, request} {
			if issue == "" {
				continue
			}
			ctx, cancel := cli.APIContext(cmd.Context())
			var list []sdlcaudit.GrantComment
			err := client.GetJSON(ctx, "/api/issues/"+url.PathEscape(issue)+"/comments", &list)
			cancel()
			if err != nil {
				return nil, fmt.Sprintf("không đọc được cho phép bắn tải trên %s: %v", issue, err)
			}
			comments = append(comments, list...)
		}
	}
	g, err := sdlcaudit.FindGrant(comments)
	if err != nil {
		return nil, err.Error()
	}
	return &g, ""
}

var auditResultsCmd = &cobra.Command{Use: "results", Short: "Take over test results of the project"}

var auditResultsImportCmd = &cobra.Command{
	Use:   "import <file>...",
	Short: "Import JUnit XML, Playwright JSON, JMeter CSV or Lighthouse JSON",
	Args:  cobra.MinimumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		run, err := openAuditRun(cmd)
		if err != nil {
			return err
		}
		var list []sdlcaudit.RunResult
		for _, f := range args {
			res, err := sdlcaudit.ImportResults(run, f)
			if err != nil {
				return err
			}
			list = append(list, res)
		}
		return printAudit(cmd, map[string]any{"runs": list}, nil)
	},
}

func webOptions(cmd *cobra.Command) (o sdlcaudit.WebOptions, err error) {
	o.Scripts, _ = cmd.Flags().GetString("scripts")
	o.BaseURL, _ = cmd.Flags().GetString("base-url")
	o.Again, _ = cmd.Flags().GetBool("again")
	o.MaxDuration, _ = cmd.Flags().GetDuration("max")
	o.Home, err = os.UserHomeDir()
	return o, err
}

func init() {
	auditLoadCmd.AddCommand(auditLoadBuildCmd, auditLoadCheckCmd, auditLoadRunCmd)
	auditLoadRunCmd.Flags().String("issue", "", "The audit request, whose comments may hold the permission")
	auditLoadRunCmd.Flags().String("base-url", "", "Address to test instead of the one in the profile: an allowed host, or this machine")
	auditLoadRunCmd.Flags().Bool("again", false, "Run even when the same plan already gave a result")
	auditResultsCmd.AddCommand(auditResultsImportCmd)
	auditCmd.AddCommand(auditLoadCmd, auditResultsCmd)
	auditPageCmd.AddCommand(auditPageCheckCmd, auditPageRunCmd)
	auditCmd.AddCommand(auditPageCmd)
	auditPageRunCmd.Flags().String("scripts", "", "Folder with login.mjs")
	runFlags(auditPageRunCmd, 45*time.Minute)
	auditWebCmd.AddCommand(auditWebCheckCmd, auditWebRunCmd, auditWebCaptureCmd)
	auditWebCaptureCmd.Flags().String("scripts", "", "Folder with login.mjs")
	runFlags(auditWebCaptureCmd, 20*time.Minute)
	auditCmd.AddCommand(auditWebCmd)
	auditWebCheckCmd.Flags().String("functions", "", "YAML file with the main functions")
	auditWebRunCmd.Flags().String("scripts", "", "Folder with the scripts (required)")
	runFlags(auditWebRunCmd, 45*time.Minute)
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

// runFlags are shared by the commands that start a run.
func runFlags(cmd *cobra.Command, limit time.Duration) {
	cmd.Flags().String("base-url", "", "Address to test instead of the one in the profile: an allowed host, or this machine")
	cmd.Flags().Bool("again", false, "Run even when the same plan already gave a result")
	cmd.Flags().Duration("max", limit, "Stop the run after this time")
}

func readYAML(file string, into any) error {
	raw, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	if err := sdlcaudit.ParseYAML(raw, into); err != nil {
		return fmt.Errorf("%s: %w", file, err)
	}
	return nil
}

func runAuditWebCheck(cmd *cobra.Command, args []string) error {
	run, err := openAuditRun(cmd)
	if err != nil {
		return err
	}
	var cases []sdlcaudit.WebCase
	if err := readYAML(args[0], &cases); err != nil {
		return err
	}
	var main *sdlcaudit.MainFunctions
	if file, _ := cmd.Flags().GetString("functions"); file != "" {
		main = &sdlcaudit.MainFunctions{}
		if err := readYAML(file, main); err != nil {
			return err
		}
	}
	rep, err := run.CheckWeb(cases, main)
	if err != nil {
		return err
	}
	return printAudit(cmd, rep, rep.Problems)
}

func runAuditWebRun(cmd *cobra.Command, _ []string) error {
	run, err := openAuditRun(cmd)
	if err != nil {
		return err
	}
	if _, err := requiredFlag(cmd, "scripts"); err != nil {
		return err
	}
	o, err := webOptions(cmd)
	if err != nil {
		return err
	}
	res, err := run.StartWeb(cmd.Context(), o)
	if err != nil {
		return err
	}
	return printAudit(cmd, res, nil)
}
