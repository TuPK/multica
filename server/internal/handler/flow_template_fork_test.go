package handler

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/TuPK/multica/server/internal/testutil"
)

// templateRig is a squad and a catalog that holds one small schema 2 flow for it.
type templateRig struct {
	*draftRig
	ref string
}

func newTemplateRig(t *testing.T) templateRig {
	t.Helper()
	rig := newDraftRig(t, 2)
	withFlowFlags(t, false, false) // installing is not authoring
	doc := rig.gateByAgents("unused", "unused")
	delete(asMaps(doc["terminals"])[0], "leaves_workspace")
	for _, role := range asMaps(doc["roles"]) {
		delete(role, "bind")
	}
	rev := workflowTestSuffix()
	raw, err := json.Marshal(map[string]any{"flow_demo": map[string]any{
		"id": "flow_demo", "rev": rev, "squad": "demo", "name": "Demo-Auto", "auto": true, "doc": doc,
	}})
	if err != nil {
		t.Fatal(err)
	}
	orig := flowTemplateSource
	flowTemplateSource = func() []byte { return raw }
	t.Cleanup(func() { flowTemplateSource = orig })
	return templateRig{rig, "flow_demo@" + rev}
}

func (r templateRig) body() map[string]any {
	agents := map[string]string{}
	doc, _ := findFlowTemplate(r.ref)
	var parsed map[string]any
	if err := json.Unmarshal(doc.Doc, &parsed); err != nil {
		r.t.Fatal(err)
	}
	for i, role := range asMaps(parsed["roles"]) {
		agents[role["key"].(string)] = r.agents[i]
	}
	return map[string]any{"template_ref": r.ref, "agents": agents}
}

func (r templateRig) install(as func(*http.Request) *http.Request, body map[string]any) *testutil.Response {
	r.t.Helper()
	return r.call(testHandler.InstallFlowTemplate, as, "POST", "/workflow/from-template", body)
}

func (r templateRig) installOK(status int, body map[string]any) IssueWorkflowResponse {
	r.t.Helper()
	var wf IssueWorkflowResponse
	r.install(nil, body).Want(status).JSON(&wf)
	return wf
}

func TestFlowTemplateInstallsAndRuns(t *testing.T) {
	rig := newTemplateRig(t)
	wf := rig.installOK(http.StatusCreated, rig.body())
	var ref, squad string
	var auto bool
	dbfx.QueryRow(t, `SELECT template_ref, squad_id::text, flow_auto FROM issue_workflow WHERE id = $1`, wf.ID).Scan(&ref, &squad, &auto)
	if ref != rig.ref || squad != rig.squadID || !auto {
		t.Fatalf("row has template_ref %q, squad %s, auto %v", ref, squad, auto)
	}
	if want := "Demo-Auto · " + rig.ref[len("flow_demo@"):]; wf.Name != want {
		t.Fatalf("name = %q, want %q", wf.Name, want)
	}

	rig.setActive(wf.ID)
	request := (&graphRig{t: t, squadID: rig.squadID}).newRequest()
	graph := &graphRig{t: t, squadID: rig.squadID}
	graph.complete(request, nil)
	if n := graph.subIssues(request); n == 0 {
		t.Fatal("the plan is done but the flow opened no task")
	}
}

func TestFlowTemplateIgnoresADocumentInTheBody(t *testing.T) {
	rig := newTemplateRig(t)
	body := rig.body()
	body["doc"] = map[string]any{"version": 2, "start": "evil", "steps": []any{}}
	body["flow_config"] = body["doc"]
	wf := rig.installOK(http.StatusCreated, body)
	var start string
	dbfx.QueryRow(t, `SELECT flow_config->>'start' FROM issue_workflow WHERE id = $1`, wf.ID).Scan(&start)
	if start == "evil" || start == "" {
		t.Fatalf("start = %q: the document came from the body", start)
	}
}

func TestFlowTemplateRefusesAnUnknownRef(t *testing.T) {
	rig := newTemplateRig(t)
	for _, ref := range []string{"", "flow_demo", "flow_demo@00000000", "flow_other@00000000"} {
		body := rig.body()
		body["template_ref"] = ref
		wantCode(t, rig.install(nil, body), http.StatusNotFound, "flow_template_unknown")
	}
}

func TestFlowTemplateRefusesAnAgentOutsideTheSquad(t *testing.T) {
	rig := newTemplateRig(t)
	body := rig.body()
	agents := body["agents"].(map[string]string)
	for role := range agents {
		agents[role] = goldenLeadAgent(t, rig.agents[0])
		break
	}
	wantCode(t, rig.install(nil, body), http.StatusUnprocessableEntity, "flow_workflow_invalid")

	body = rig.body()
	for role := range body["agents"].(map[string]string) {
		delete(body["agents"].(map[string]string), role)
		break
	}
	wantCode(t, rig.install(nil, body), http.StatusBadRequest, "flow_template_role_missing")
}

func TestFlowTemplateIsIdempotent(t *testing.T) {
	rig := newTemplateRig(t)
	first := rig.installOK(http.StatusCreated, rig.body())
	if again := rig.installOK(http.StatusOK, rig.body()); again.ID != first.ID {
		t.Fatalf("a second install made %s, want %s", again.ID, first.ID)
	}
	// Other agents in the same squad are another row: the running requests keep theirs.
	body := rig.body()
	agents := body["agents"].(map[string]string)
	for role, id := range agents {
		agents[role] = map[string]string{rig.agents[0]: rig.agents[1], rig.agents[1]: rig.agents[0]}[id]
	}
	if other := rig.installOK(http.StatusCreated, body); other.ID == first.ID || other.Name == first.Name {
		t.Fatalf("swapped agents gave %s %q, first is %s %q", other.ID, other.Name, first.ID, first.Name)
	}
}

func TestSecondSquadWithOtherAgentsGetsItsOwnRow(t *testing.T) {
	rig := newTemplateRig(t)
	first := rig.installOK(http.StatusCreated, rig.body())
	second := templateRig{&draftRig{t: t, agents: []string{goldenLeadAgent(t, rig.agents[0]), goldenLeadAgent(t, rig.agents[0])}}, rig.ref}
	second.squadID = flowSquad(t, "Second squad", second.agents...)
	t.Cleanup(func() { dbfx.Exec(t, `DELETE FROM issue_workflow WHERE squad_id = $1`, second.squadID) })
	if wf := second.installOK(http.StatusCreated, second.body()); wf.ID == first.ID || wf.Name == first.Name {
		t.Fatalf("the second squad got %s %q, the first has %s %q", wf.ID, wf.Name, first.ID, first.Name)
	}
}

func TestFlowTemplateNeedsAnAdmin(t *testing.T) {
	rig := newTemplateRig(t)
	wantCode(t, rig.install(rig.managerMember("manager"), rig.body()), http.StatusForbidden, "flow_workflow_forbidden")
}
