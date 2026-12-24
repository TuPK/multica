package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/spf13/cobra"
)

func TestIssueFlowHelp(t *testing.T) {
	want := map[string][]string{
		"show":     {"delegora issue flow show <id>", "not_managed", "step", "tasks"},
		"plan":     {"--switch", "key=value", "--blocked", "--missing", "plan step"},
		"advance":  {"idempotent", "do not set the status of the request"},
		"switch":   {"delegora issue flow switch <id> <key> <value>"},
		"resume":   {"--to-step", "--reset-rework", "--reset-loops", "--skip-cancelled", "--acknowledge-skip-checkpoint", "squad"},
		"detach":   {"--cancel-tasks", "ordinary sub-issues"},
		"start":    {"delegora issue flow start <id>", "--workflow", "--trial", "delegora issue flow start MUL-12 --workflow", "rehearsal"},
		"complete": {"delegora issue flow complete <id> <step>", "--verdict", "--set", "--blocked", "plan"},
		"vars":     {"delegora issue flow vars <id>", "comma separated", "role the variable names"},
		"set":      {"delegora issue flow set <task-id> <key> <value>", "while the task is open", "requires a variable"},
		"exits":    {"delegora issue flow exits <id>", "manual step", "human checkpoint"},
	}
	commands := map[string]bool{}
	for _, c := range issueFlowCmd.Commands() {
		commands[c.Name()] = true
		parts, ok := want[c.Name()]
		if !ok {
			t.Errorf("unexpected subcommand %q", c.Name())
			continue
		}
		text := c.Long + "\n" + c.Example + "\n" + c.UsageString()
		for _, part := range parts {
			if !strings.Contains(text, part) {
				t.Errorf("help of %q is missing %q:\n%s", c.Name(), part, text)
			}
		}
	}
	for name := range want {
		if !commands[name] {
			t.Errorf("missing subcommand %q", name)
		}
	}
	if status := issueStatusCmd.Flag("outcome"); status == nil || !strings.Contains(status.Usage, "rejects") {
		t.Errorf("the --outcome help of `issue status` does not say the server rejects a close without a verdict: %v", status)
	}
	if flag := issueStatusCmd.Flag("outcome"); !strings.Contains(flag.Usage, "verdict key of your task") {
		t.Errorf("the --outcome help of `issue status` does not say a task has verdicts of its own: %q", flag.Usage)
	}
	if !strings.Contains(issueStatusCmd.Long, "delegora issue flow") {
		t.Errorf("`issue status` help does not point at the flow commands:\n%s", issueStatusCmd.Long)
	}
}

func TestParseFlowSwitches(t *testing.T) {
	got, err := parseFlowSwitches([]string{"customs_lookup=true", "route=shipment_dossier", "export=false"})
	if err != nil {
		t.Fatal(err)
	}
	if got["customs_lookup"] != true || got["export"] != false || got["route"] != "shipment_dossier" {
		t.Fatalf("switches = %v", got)
	}
	for _, bad := range []string{"novalue", "=x", "key="} {
		if _, err := parseFlowSwitches([]string{bad}); err == nil {
			t.Errorf("%q was accepted", bad)
		}
	}
}

func TestIssueFlowCommandsCallTheEndpoints(t *testing.T) {
	t.Chdir(t.TempDir())
	const issueID = "1881a167-4bb6-4602-944b-f40ce4192fe6"
	type call struct {
		method, path string
		body         map[string]any
	}
	var calls []call
	notManaged := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		calls = append(calls, call{r.Method, r.URL.Path, body})
		switch {
		case r.URL.Path == "/api/issues/"+issueID:
			_ = json.NewEncoder(w).Encode(map[string]any{"id": issueID, "identifier": "MUL-1"})
		case r.Method == http.MethodGet && r.URL.Path == "/api/issues/"+issueID+"/flow" && notManaged:
			w.WriteHeader(http.StatusNotFound)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": "not run by a flow", "code": "flow_not_managed"})
		default:
			_ = json.NewEncoder(w).Encode(map[string]any{"managed": true, "step": "collect"})
		}
	}))
	defer srv.Close()
	t.Setenv("DELEGORA_SERVER_URL", srv.URL)
	t.Setenv("DELEGORA_WORKSPACE_ID", "ws-1")
	t.Setenv("DELEGORA_TOKEN", "test-token")

	flowCall := func() call {
		t.Helper()
		for _, c := range calls {
			if strings.Contains(c.path, "/flow") {
				return c
			}
		}
		t.Fatalf("no flow call in %v", calls)
		return call{}
	}
	newCmd := func(flags func(*cobra.Command)) *cobra.Command {
		cmd := &cobra.Command{Use: "flow"}
		cmd.Flags().String("output", "json", "")
		flags(cmd)
		return cmd
	}

	t.Run("show", func(t *testing.T) {
		calls = nil
		out, err := captureStdout(t, func() error { return runIssueFlowShow(newCmd(func(*cobra.Command) {}), []string{issueID}) })
		if err != nil || !strings.Contains(out, `"managed": true`) {
			t.Fatalf("err=%v out=%s", err, out)
		}
		if c := flowCall(); c.method != "GET" || c.path != "/api/issues/"+issueID+"/flow" {
			t.Fatalf("call = %+v", c)
		}
	})
	t.Run("show an issue no flow runs", func(t *testing.T) {
		calls, notManaged = nil, true
		defer func() { notManaged = false }()
		out, err := captureStdout(t, func() error { return runIssueFlowShow(newCmd(func(*cobra.Command) {}), []string{issueID}) })
		if err != nil || !strings.Contains(out, `"managed": false`) {
			t.Fatalf("err=%v out=%s, want managed false and no error", err, out)
		}
	})
	t.Run("plan", func(t *testing.T) {
		calls = nil
		cmd := newCmd(func(c *cobra.Command) {
			c.Flags().StringArray("switch", []string{"customs_lookup=true", "route=shipment_dossier"}, "")
			c.Flags().Bool("blocked", false, "")
			c.Flags().StringArray("missing", nil, "")
			c.Flags().String("reason", "", "")
		})
		if _, err := captureStdout(t, func() error { return runIssueFlowPlan(cmd, []string{issueID}) }); err != nil {
			t.Fatal(err)
		}
		c := flowCall()
		switches, _ := c.body["switches"].(map[string]any)
		if c.method != "POST" || c.path != "/api/issues/"+issueID+"/flow/plan" || switches["customs_lookup"] != true || switches["route"] != "shipment_dossier" || c.body["blocked"] != nil {
			t.Fatalf("call = %+v", c)
		}
	})
	t.Run("plan blocked", func(t *testing.T) {
		calls = nil
		cmd := newCmd(func(c *cobra.Command) {
			c.Flags().StringArray("switch", nil, "")
			c.Flags().Bool("blocked", true, "")
			c.Flags().StringArray("missing", []string{"invoice", "packing list"}, "")
			c.Flags().String("reason", "no invoice", "")
		})
		if _, err := captureStdout(t, func() error { return runIssueFlowPlan(cmd, []string{issueID}) }); err != nil {
			t.Fatal(err)
		}
		blocked, _ := flowCall().body["blocked"].(map[string]any)
		missing, _ := blocked["missing"].([]any)
		if len(missing) != 2 || blocked["reason"] != "no invoice" {
			t.Fatalf("blocked = %v", blocked)
		}
	})
	t.Run("plan --missing needs --blocked", func(t *testing.T) {
		cmd := newCmd(func(c *cobra.Command) {
			c.Flags().StringArray("switch", nil, "")
			c.Flags().Bool("blocked", false, "")
			c.Flags().StringArray("missing", []string{"invoice"}, "")
			c.Flags().String("reason", "", "")
		})
		if _, err := captureStdout(t, func() error { return runIssueFlowPlan(cmd, []string{issueID}) }); err == nil {
			t.Fatal("--missing without --blocked was accepted")
		}
	})
	t.Run("advance", func(t *testing.T) {
		calls = nil
		if _, err := captureStdout(t, func() error { return runIssueFlowAdvance(newCmd(func(*cobra.Command) {}), []string{issueID}) }); err != nil {
			t.Fatal(err)
		}
		if c := flowCall(); c.method != "POST" || c.path != "/api/issues/"+issueID+"/flow/advance" {
			t.Fatalf("call = %+v", c)
		}
	})
	t.Run("switch", func(t *testing.T) {
		calls = nil
		if _, err := captureStdout(t, func() error {
			return runIssueFlowSwitch(newCmd(func(*cobra.Command) {}), []string{issueID, "export", "true"})
		}); err != nil {
			t.Fatal(err)
		}
		if c := flowCall(); c.method != "PUT" || c.path != "/api/issues/"+issueID+"/flow/switches/export" || c.body["value"] != true {
			t.Fatalf("call = %+v", c)
		}
	})
	t.Run("resume", func(t *testing.T) {
		calls = nil
		cmd := newCmd(func(c *cobra.Command) {
			c.Flags().String("to-step", "draft", "")
			c.Flags().Bool("reset-rework", true, "")
		})
		if _, err := captureStdout(t, func() error { return runIssueFlowResume(cmd, []string{issueID}) }); err != nil {
			t.Fatal(err)
		}
		if c := flowCall(); c.path != "/api/issues/"+issueID+"/flow/resume" || c.body["to_step"] != "draft" || c.body["reset_rework"] != true {
			t.Fatalf("call = %+v", c)
		}
	})
	t.Run("detach", func(t *testing.T) {
		calls = nil
		cmd := newCmd(func(c *cobra.Command) { c.Flags().Bool("cancel-tasks", true, "") })
		if _, err := captureStdout(t, func() error { return runIssueFlowDetach(cmd, []string{issueID}) }); err != nil {
			t.Fatal(err)
		}
		if c := flowCall(); c.path != "/api/issues/"+issueID+"/flow/detach" || c.body["cancel_tasks"] != true {
			t.Fatalf("call = %+v", c)
		}
	})
	t.Run("start", func(t *testing.T) {
		calls = nil
		if _, err := captureStdout(t, func() error { return runIssueFlowStart(newCmd(func(*cobra.Command) {}), []string{issueID}) }); err != nil {
			t.Fatal(err)
		}
		if c := flowCall(); c.method != "POST" || c.path != "/api/issues/"+issueID+"/flow/start" {
			t.Fatalf("call = %+v", c)
		}
		if c := flowCall(); len(c.body) != 0 {
			t.Fatalf("a start with neither flag sends no field, sent %v", c.body)
		}
	})

	// startWith runs the real `start` command with the flags it declares, set as on a command line.
	startWith := func(t *testing.T, set map[string]string) call {
		t.Helper()
		calls = nil
		cmd := newCmd(func(c *cobra.Command) { c.Flags().AddFlagSet(issueFlowStartCmd.Flags()) })
		// The flags are those of the real command, so a value set here is put back when the test ends.
		reset := func() {
			_ = cmd.Flags().Lookup("workflow").Value.Set("")
			_ = cmd.Flags().Lookup("trial").Value.Set("false")
		}
		reset()
		t.Cleanup(reset)
		for name, value := range set {
			if err := cmd.Flags().Set(name, value); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := captureStdout(t, func() error { return runIssueFlowStart(cmd, []string{issueID}) }); err != nil {
			t.Fatal(err)
		}
		c := flowCall()
		if c.method != "POST" || c.path != "/api/issues/"+issueID+"/flow/start" {
			t.Fatalf("call = %+v", c)
		}
		return c
	}
	const workflowID = "0e9bbf5a-3bd4-4c34-8d1c-6f6b1f1a9d10"
	t.Run("start with --workflow names the version", func(t *testing.T) {
		c := startWith(t, map[string]string{"workflow": workflowID})
		if !reflect.DeepEqual(c.body, map[string]any{"workflow_id": workflowID}) {
			t.Fatalf("body = %v, want only workflow_id", c.body)
		}
	})
	t.Run("start with --trial marks a rehearsal and names no version", func(t *testing.T) {
		c := startWith(t, map[string]string{"trial": "true"})
		if !reflect.DeepEqual(c.body, map[string]any{"trial": true}) {
			t.Fatalf("body = %v, want only trial", c.body)
		}
	})
	t.Run("start with both sends both", func(t *testing.T) {
		c := startWith(t, map[string]string{"workflow": workflowID, "trial": "true"})
		if !reflect.DeepEqual(c.body, map[string]any{"workflow_id": workflowID, "trial": true}) {
			t.Fatalf("body = %v", c.body)
		}
	})
	t.Run("start with the flags at their defaults sends nothing", func(t *testing.T) {
		if c := startWith(t, nil); len(c.body) != 0 {
			t.Fatalf("body = %v, want an empty body", c.body)
		}
	})
}

func TestIssueStatusPassesAnyOutcomeKey(t *testing.T) {
	var body map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/issues/MUL-1":
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "issue-1", "identifier": "MUL-1", "status": "todo"})
		case r.Method == http.MethodPut && r.URL.Path == "/api/issues/issue-1":
			_ = json.NewDecoder(r.Body).Decode(&body)
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "issue-1", "identifier": "MUL-1", "status": "done"})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	setCLITestServerEnv(t, srv.URL)
	t.Setenv("DELEGORA_TASK_CONFIG_ROOT", t.TempDir())
	t.Setenv("DELEGORA_TOKEN", "mat_test-token")

	// A verdict the CLI has never heard of goes to the server, which knows the set of the task.
	cmd := newIssueStatusTestCmd()
	cmd.Flags().String("outcome", "", "")
	_ = cmd.Flags().Set("outcome", "pass_with_conditions")
	if err := runIssueStatus(cmd, []string{"MUL-1", "done"}); err != nil {
		t.Fatalf("runIssueStatus: %v", err)
	}
	if body["status"] != "done" || body["outcome"] != "pass_with_conditions" {
		t.Fatalf("body = %v, want the outcome passed through", body)
	}
}

func TestIssueFlowVarsExitsCompleteCommandsCallEndpoints(t *testing.T) {
	t.Chdir(t.TempDir())
	const issueID = "1881a167-4bb6-4602-944b-f40ce4192fe6"
	type call struct {
		method, path string
		body         map[string]any
	}
	var calls []call
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		calls = append(calls, call{r.Method, r.URL.Path, body})
		switch {
		case r.URL.Path == "/api/issues/"+issueID:
			_ = json.NewEncoder(w).Encode(map[string]any{"id": issueID, "identifier": "MUL-1"})
		case r.Method == http.MethodGet && r.URL.Path == "/api/issues/"+issueID+"/flow":
			_ = json.NewEncoder(w).Encode(map[string]any{"managed": true, "step": "release", "vars": map[string]any{"depth": "full"},
				"next": []any{map[string]any{"id": "release_done", "trigger": "manual"}, map[string]any{"id": "auto_edge", "trigger": "auto"}}})
		default:
			_ = json.NewEncoder(w).Encode(map[string]any{"managed": true, "step": "collect"})
		}
	}))
	defer srv.Close()
	t.Setenv("DELEGORA_SERVER_URL", srv.URL)
	t.Setenv("DELEGORA_WORKSPACE_ID", "ws-1")
	t.Setenv("DELEGORA_TOKEN", "test-token")
	base := "/api/issues/" + issueID + "/flow"
	last := func() call { return calls[len(calls)-1] }
	newCmd := func(flags func(*cobra.Command)) *cobra.Command {
		cmd := &cobra.Command{Use: "flow"}
		cmd.Flags().String("output", "json", "")
		flags(cmd)
		return cmd
	}

	t.Run("complete", func(t *testing.T) {
		calls = nil
		cmd := newCmd(func(c *cobra.Command) {
			c.Flags().String("verdict", "planned", "")
			c.Flags().StringArray("set", []string{"depth=full", "sources=a, b", "rounds=3", "export=true"}, "")
			c.Flags().Bool("blocked", false, "")
			c.Flags().StringArray("missing", nil, "")
			c.Flags().String("reason", "", "")
		})
		if _, err := captureStdout(t, func() error { return runIssueFlowComplete(cmd, []string{issueID, "plan"}) }); err != nil {
			t.Fatal(err)
		}
		vars, _ := last().body["vars"].(map[string]any)
		sources, _ := vars["sources"].([]any)
		if c := last(); c.method != "POST" || c.path != base+"/steps/plan/complete" || c.body["verdict"] != "planned" ||
			vars["depth"] != "full" || vars["rounds"] != float64(3) || vars["export"] != true || len(sources) != 2 || sources[1] != "b" {
			t.Fatalf("call = %+v", c)
		}
	})
	t.Run("vars set", func(t *testing.T) {
		calls = nil
		if _, err := captureStdout(t, func() error {
			return runIssueFlowVars(newCmd(func(*cobra.Command) {}), []string{issueID, "depth", "full"})
		}); err != nil {
			t.Fatal(err)
		}
		if c := last(); c.method != "PUT" || c.path != base+"/vars/depth" || c.body["value"] != "full" {
			t.Fatalf("call = %+v", c)
		}
	})
	t.Run("vars show", func(t *testing.T) {
		calls = nil
		out, err := captureStdout(t, func() error { return runIssueFlowVars(newCmd(func(*cobra.Command) {}), []string{issueID}) })
		if err != nil || !strings.Contains(out, `"depth": "full"`) {
			t.Fatalf("out %q, err %v; want the variables of the state", out, err)
		}
	})
	t.Run("set from a task", func(t *testing.T) {
		calls = nil
		if _, err := captureStdout(t, func() error {
			return runIssueFlowSet(newCmd(func(*cobra.Command) {}), []string{issueID, "topics", "a,b,c"})
		}); err != nil {
			t.Fatal(err)
		}
		topics, _ := last().body["value"].([]any)
		if c := last(); c.method != "PUT" || c.path != base+"/vars/topics" || len(topics) != 3 {
			t.Fatalf("call = %+v", c)
		}
	})
	t.Run("exits", func(t *testing.T) {
		calls = nil
		out, err := captureStdout(t, func() error { return runIssueFlowExits(newCmd(func(*cobra.Command) {}), []string{issueID}) })
		if err != nil || !strings.Contains(out, "release_done") || strings.Contains(out, "auto_edge") {
			t.Fatalf("out %q, err %v; want only the manual exits", out, err)
		}
		calls = nil
		if _, err := captureStdout(t, func() error {
			return runIssueFlowExits(newCmd(func(*cobra.Command) {}), []string{issueID, "release_done"})
		}); err != nil {
			t.Fatal(err)
		}
		if c := last(); c.method != "POST" || c.path != base+"/exits/release_done" {
			t.Fatalf("call = %+v", c)
		}
	})
	t.Run("resume sends skip_cancelled and reset_loops", func(t *testing.T) {
		calls = nil
		cmd := newCmd(func(c *cobra.Command) {
			c.Flags().String("to-step", "", "")
			c.Flags().Bool("reset-rework", false, "")
			c.Flags().Bool("skip-cancelled", true, "")
			c.Flags().StringArray("reset-loops", []string{"fixes"}, "")
		})
		if _, err := captureStdout(t, func() error { return runIssueFlowResume(cmd, []string{issueID}) }); err != nil {
			t.Fatal(err)
		}
		loops, _ := last().body["reset_loops"].([]any)
		if c := last(); c.path != base+"/resume" || c.body["skip_cancelled"] != true || len(loops) != 1 || loops[0] != "fixes" {
			t.Fatalf("call = %+v", c)
		}
	})
	t.Run("resume sends acknowledge_skip_checkpoint only when asked", func(t *testing.T) {
		for _, ask := range []bool{false, true} {
			calls = nil
			cmd := newCmd(func(c *cobra.Command) {
				c.Flags().String("to-step", "", "")
				c.Flags().Bool("reset-rework", false, "")
				c.Flags().Bool("skip-cancelled", false, "")
				c.Flags().Bool("acknowledge-skip-checkpoint", ask, "")
				c.Flags().StringArray("reset-loops", nil, "")
			})
			if _, err := captureStdout(t, func() error { return runIssueFlowResume(cmd, []string{issueID}) }); err != nil {
				t.Fatal(err)
			}
			got, sent := last().body["acknowledge_skip_checkpoint"]
			if sent != ask || (ask && got != true) {
				t.Fatalf("ask %v: body = %+v", ask, last().body)
			}
		}
	})
}

// Resolving a key is a request of its own. A slow resolve used to spend the deadline of the flow call
// that follows it, so the call timed out on the client although the server had time to answer.
func TestFlowIssuePathGivesTheFlowCallItsOwnBudget(t *testing.T) {
	t.Chdir(t.TempDir())
	const issueID = "1881a167-4bb6-4602-944b-f40ce4192fe6"
	const resolveDelay = 1200 * time.Millisecond
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/issues/MUL-12" {
			time.Sleep(resolveDelay)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"id": issueID, "identifier": "MUL-12"})
	}))
	defer srv.Close()
	t.Setenv("DELEGORA_SERVER_URL", srv.URL)
	t.Setenv("DELEGORA_WORKSPACE_ID", "ws-1")
	t.Setenv("DELEGORA_TOKEN", "test-token")
	t.Setenv("DELEGORA_HTTP_TIMEOUT", "3s")

	_, ctx, cancel, path, err := flowIssuePath(&cobra.Command{Use: "flow"}, "MUL-12")
	if err != nil {
		t.Fatal(err)
	}
	defer cancel()
	if path != "/api/issues/"+issueID+"/flow" {
		t.Fatalf("path = %q", path)
	}
	deadline, ok := ctx.Deadline()
	if !ok {
		t.Fatal("the flow call has no deadline")
	}
	// The budget is the transport timeout plus a 5s grace. After a 1.2s resolve it must still be whole.
	if left := time.Until(deadline); left < 7500*time.Millisecond {
		t.Fatalf("the flow call has %v left after a %v resolve, want its whole budget (about 8s)", left, resolveDelay)
	}
}

func TestParseFlowVarValue(t *testing.T) {
	for in, want := range map[string]any{
		"true": true, "3": 3, "orders": "orders",
		"1,2": []string{"1", "2"}, "1,": []string{"1"}, `["1"]`: []string{"1"}, "[draft]": "[draft]",
	} {
		if got := parseFlowVarValue(in); !reflect.DeepEqual(got, want) {
			t.Errorf("parseFlowVarValue(%q) = %#v, want %#v", in, got, want)
		}
	}
}
