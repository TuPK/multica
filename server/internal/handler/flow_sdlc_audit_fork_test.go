package handler

import (
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/TuPK/multica/server/internal/catalog"
	db "github.com/TuPK/multica/server/pkg/db/generated"
)

// Rehearsals of the flow of the SDLC-Audit squad on the engine, with fake agents
// (docs/specs/sdlc-audit/spec.md, section 7).

type auditFlow struct {
	*graphRig
	request db.Issue
	closed  map[string]bool
	// stop is why the request stopped, when it did.
	step, stop string
}

func newAuditFlow(t *testing.T) *auditFlow {
	t.Helper()
	var flows map[string]struct {
		Doc map[string]any `json:"doc"`
	}
	if err := json.Unmarshal(catalog.FlowsJSON(), &flows); err != nil {
		t.Fatal(err)
	}
	doc := flows["flow_sdlc_audit"].Doc
	if doc == nil {
		t.Fatal("the catalog has no flow_sdlc_audit with a document; run pnpm catalog:build")
	}
	rig := newGraphRigDoc(t, "sdlc_audit", doc, graphRigOpts{})
	return &auditFlow{graphRig: rig, request: rig.newRequest(), closed: map[string]bool{}}
}

func (a *auditFlow) note(st IssueFlowStateResponse) {
	a.step, a.stop = st.Step, ""
	if st.Stop != nil {
		a.stop = st.Stop.Code
	}
}

func (a *auditFlow) plan(vars map[string]any) { a.t.Helper(); a.note(a.complete(a.request, vars)) }

// open is the task rows of the step entry nobody has closed yet, by key.
func (a *auditFlow) open(step string, round int) []string {
	a.t.Helper()
	var keys []string
	for key, id := range a.rows(a.request, step, round) {
		if !a.closed[id] {
			keys = append(keys, key)
		}
	}
	slices.Sort(keys)
	return keys
}

func (a *auditFlow) wantOpen(step string, round int, want ...string) {
	a.t.Helper()
	slices.Sort(want)
	if got := a.open(step, round); !slices.Equal(got, want) {
		a.t.Fatalf("open at %s round %d: %v, want %v", step, round, got, want)
	}
}

// done closes these tasks and lets the engine go on. A gate is approved unless verdicts says otherwise.
func (a *auditFlow) done(step string, round int, verdicts map[string]string, keys ...string) {
	a.t.Helper()
	rows := a.rows(a.request, step, round)
	for _, key := range keys {
		id := rows[key]
		if id == "" {
			a.t.Fatalf("no task %s at %s round %d: %v", key, step, round, slices.Sorted(maps.Keys(rows)))
		}
		verdict := verdicts[key]
		if verdict == "" && (strings.HasPrefix(key, "check_") || key == "release_check") {
			verdict = "approved"
		}
		if verdict == "blocked" {
			blockTask(a.t, id)
		} else {
			a.finish(id, verdict)
		}
		a.closed[id] = true
	}
	a.note(a.advance(a.request))
}

// finishStep closes everything the step opens in this entry, wave by wave.
func (a *auditFlow) finishStep(step string, round int, verdicts map[string]string) {
	a.t.Helper()
	for range 12 {
		keys := a.open(step, round)
		if len(keys) == 0 {
			return
		}
		a.done(step, round, verdicts, keys...)
	}
	a.t.Fatalf("%s round %d never ends", step, round)
}

func (a *auditFlow) wantStep(step string) {
	a.t.Helper()
	if a.step != step || a.stop != "" {
		a.t.Fatalf("the request is at %q (stop %q), want %q", a.step, a.stop, step)
	}
}

// toReview runs the rest of a round without any objection.
func (a *auditFlow) toReview(steps ...string) {
	a.t.Helper()
	for _, step := range steps {
		a.wantStep(step)
		a.finishStep(step, 0, nil)
	}
	a.wantStep("review")
	if got := requestStatus(a.t, a.request); got != "in_review" {
		a.t.Fatalf("status %q, want in_review", got)
	}
}

func (a *auditFlow) wantTasks(want int) {
	a.t.Helper()
	if got := a.subIssues(a.request); got != want {
		a.t.Errorf("the flow opened %d tasks, want %d", got, want)
	}
}

// set gives a variable a value the way the agent of the task does.
func (a *auditFlow) set(taskID, role, key string, value []any) {
	a.t.Helper()
	agentOnIssue(a.t, taskID, a.agents[role][0], "inventory", testHandler.SetIssueFlowVar, "PUT", "/api/issues/"+taskID+"/flow/vars/"+key,
		map[string]any{"value": value}, "key", key).Want(200)
}

var (
	allAuditSteps = []string{"inventory", "audit", "assess", "evidence", "report", "release"}
	firstWave     = []string{"code~1", "docs~1", "trace", "ops~1", "test_static", "perf_static", "test_design", "perf_design"}
	sameForms     = map[string]any{"pack_changed": false}
	allChecks     = []string{"check_code", "check_docs", "check_trace", "check_test", "check_perf", "check_ops"}
)

func (a *auditFlow) toStep(step string) {
	a.t.Helper()
	for _, s := range allAuditSteps[:slices.Index(allAuditSteps, step)] {
		a.wantStep(s)
		a.finishStep(s, 0, nil)
	}
	a.wantStep(step)
}

func TestAuditFlowOpensTheEightAuditTasksTogether(t *testing.T) {
	a := newAuditFlow(t)
	a.plan(nil)
	a.wantOpen("inventory", 0, "pack~1", "code_inventory", "doc_inventory")
	a.finishStep("inventory", 0, nil)
	a.wantOpen("audit", 0, firstWave...)
	a.toReview(allAuditSteps[1:]...)
	a.wantTasks(27)
}

func TestAuditFlowOrdersTheTestRuns(t *testing.T) {
	a := newAuditFlow(t)
	a.plan(sameForms)
	a.toStep("audit")
	rest := []string{"code~1", "docs~1", "trace", "ops~1", "test_static", "perf_static"}
	a.done("audit", 0, nil, "perf_design")
	a.wantOpen("audit", 0, append([]string{"test_design"}, rest...)...)
	a.done("audit", 0, nil, "test_design")
	a.wantOpen("audit", 0, append([]string{"web"}, rest...)...)
	// The interface review reads pictures, so it does not wait for the page measurement.
	a.done("audit", 0, nil, "web")
	a.wantOpen("audit", 0, append([]string{"ux~1", "page"}, rest...)...)
	a.done("audit", 0, nil, "page")
	a.wantOpen("audit", 0, append([]string{"ux~1", "load"}, rest...)...)
	a.toReview(allAuditSteps[1:]...)
}

func TestAuditFlowRedoesOnlyTheRejectedArea(t *testing.T) {
	a := newAuditFlow(t)
	a.plan(sameForms)
	a.toStep("evidence")
	a.wantOpen("evidence", 0, allChecks...)
	a.finishStep("evidence", 0, map[string]string{"check_code": "rejected"})
	a.wantStep("assess")
	a.wantOpen("assess", 1, "final_code")
	a.finishStep("assess", 1, nil)
	a.wantOpen("evidence", 1, "check_code")
	a.finishStep("evidence", 1, nil)
	a.toReview("report", "release")
	a.wantTasks(27)
}

func TestAuditFlowGoesOnAfterTwoEvidenceRounds(t *testing.T) {
	a := newAuditFlow(t)
	a.plan(sameForms)
	a.toStep("evidence")
	rejected := map[string]string{"check_code": "rejected"}
	for round := range 2 {
		a.finishStep("evidence", round, rejected)
		a.wantStep("assess")
		a.finishStep("assess", round+1, nil)
	}
	a.finishStep("evidence", 2, rejected)
	a.toReview("report", "release")
}

func TestAuditFlowSurvivesABlockedTask(t *testing.T) {
	for _, key := range []string{"code_inventory", "code~1", "test_design", "web", "check_ops"} {
		t.Run(key, func(t *testing.T) {
			a := newAuditFlow(t)
			a.plan(sameForms)
			blocked := map[string]string{key: "blocked"}
			for _, step := range allAuditSteps {
				a.wantStep(step)
				a.finishStep(step, 0, blocked)
			}
			a.wantStep("review")
		})
	}
}

func TestAuditFlowSurvivesABlockedPack(t *testing.T) {
	a := newAuditFlow(t)
	a.plan(nil)
	a.done("inventory", 0, map[string]string{"pack~1": "blocked"}, "pack~1")
	a.finishStep("inventory", 0, nil)
	if rows := a.rows(a.request, "inventory", 0); rows["code_inventory"] == "" || rows["doc_inventory"] == "" {
		t.Fatalf("%v", rows)
	}
	a.toReview(allAuditSteps[1:]...)
}

func TestAuditFlowSizes(t *testing.T) {
	list := func(n int) []any { return []any{"a", "b", "c", "d"}[:n] }
	for name, c := range map[string]struct {
		vars  map[string]any
		steps []string
		tasks int
	}{
		"forms unchanged": {sameForms, allAuditSteps, 25},
		// Without a test run nothing is left to conclude after the audit step.
		"no test at all": {map[string]any{"pack_changed": false, "web_test": false, "page_test": false, "load_test": false},
			[]string{"inventory", "audit", "evidence", "report", "release"}, 17},
	} {
		t.Run(name, func(t *testing.T) {
			a := newAuditFlow(t)
			a.plan(c.vars)
			a.wantOpen("inventory", 0, "code_inventory", "doc_inventory")
			a.toReview(c.steps...)
			a.wantTasks(c.tasks)
		})
	}
	t.Run("a large project", func(t *testing.T) {
		a := newAuditFlow(t)
		a.plan(map[string]any{"pack_parts": list(4)})
		a.wantOpen("inventory", 0, "pack~1", "pack~2", "pack~3", "pack~4", "code_inventory", "doc_inventory")
		rows := a.rows(a.request, "inventory", 0)
		a.set(rows["code_inventory"], "audit_code", "code_parts", list(4))
		a.set(rows["code_inventory"], "audit_code", "ux_parts", list(3))
		a.set(rows["doc_inventory"], "audit_docs", "doc_parts", list(3))
		a.set(rows["doc_inventory"], "audit_docs", "ops_parts", list(3))
		a.toReview(allAuditSteps...)
		a.wantTasks(39)
	})
}

func TestAuditFlowPackOnlyEndsAtReview(t *testing.T) {
	a := newAuditFlow(t)
	a.plan(map[string]any{"pack_only": true})
	a.wantOpen("inventory", 0, "pack~1")
	a.toReview("inventory")
	a.wantTasks(2)
}

func TestAuditFlowStopsAfterTwoReportRounds(t *testing.T) {
	a := newAuditFlow(t)
	a.plan(sameForms)
	a.toStep("release")
	for round := range 3 {
		a.wantStep("release")
		a.finishStep("release", round, map[string]string{"release_check": "rejected"})
		if round < 2 {
			a.wantStep("report")
			a.wantOpen("report", round+1, "report", "doc_updates")
			a.finishStep("report", round+1, nil)
		}
	}
	if a.stop != "loop_exhausted" || requestStatus(t, a.request) != "blocked" {
		t.Fatalf("step %q, stop %q, status %q", a.step, a.stop, requestStatus(t, a.request))
	}
}
