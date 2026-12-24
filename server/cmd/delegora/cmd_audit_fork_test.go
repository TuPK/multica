package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/TuPK/multica/server/internal/sdlcaudit"
)

// runAudit runs one audit command and returns its stdout and exit code.
func runAudit(t *testing.T, args ...string) (out string, code int, err error) {
	t.Helper()
	var reset func(c *cobra.Command)
	reset = func(c *cobra.Command) {
		for _, set := range []*pflag.FlagSet{c.Flags(), c.PersistentFlags()} {
			set.VisitAll(func(f *pflag.Flag) {
				if v, ok := f.Value.(pflag.SliceValue); ok {
					_ = v.Replace(nil)
				} else {
					_ = f.Value.Set(f.DefValue)
				}
				f.Changed = false
			})
		}
		for _, sub := range c.Commands() {
			reset(sub)
		}
	}
	reset(auditCmd)
	old := auditExit
	auditExit = func(c int) { code = c }
	defer func() { auditExit = old }()
	var b bytes.Buffer
	rootCmd.SetOut(&b)
	rootCmd.SetArgs(append([]string{"audit"}, args...))
	defer func() { rootCmd.SetOut(nil); rootCmd.SetArgs(nil) }()
	err = rootCmd.Execute()
	return b.String(), code, err
}

func mustAudit(t *testing.T, into any, args ...string) string {
	t.Helper()
	out, _, err := runAudit(t, args...)
	if err != nil {
		t.Fatalf("audit %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	if into != nil {
		if err := json.Unmarshal([]byte(out), into); err != nil {
			t.Fatalf("audit %s printed something that is not JSON: %v\n%s", strings.Join(args, " "), err, out)
		}
	}
	return out
}

// auditFixtureDir is found from this file, because TestMain moves to a scratch directory.
func auditFixtureDir(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok || !filepath.IsAbs(file) {
		t.Skip("the source path is not known in this build")
	}
	return filepath.Join(filepath.Dir(file), "..", "..", "..", "e2e", "sdlc-audit")
}

// demoProject builds the sample project with its seeded defects.
func demoProject(t *testing.T) string {
	t.Helper()
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not installed")
	}
	out := filepath.Join(t.TempDir(), "shop")
	if b, err := exec.Command(node, filepath.Join(auditFixtureDir(t), "build-fixture.mjs"), out).CombinedOutput(); err != nil {
		t.Fatalf("build the demo project: %v\n%s", err, b)
	}
	return out
}

func gitRepo(t *testing.T, dir string, files map[string]string) string {
	t.Helper()
	for name, content := range files {
		file := filepath.Join(dir, name)
		must(t, os.MkdirAll(filepath.Dir(file), 0o755))
		must(t, os.WriteFile(file, []byte(content), 0o644))
	}
	for _, args := range [][]string{{"init", "-q", "-b", "main"}, {"add", "-A"}, {"-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false", "commit", "-qm", "v"}} {
		if b, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, b)
		}
	}
	return dir
}

func TestAuditPipelineOnTheDemoProject(t *testing.T) {
	shop := demoProject(t)
	dir := filepath.Join(t.TempDir(), ".audit")
	var started struct {
		Stop  string          `json:"stop"`
		State sdlcaudit.State `json:"state"`
	}
	mustAudit(t, &started, "init", "--dir", dir, "--repo", "shop="+shop)
	if started.Stop != "" || started.State.ChangeLevel != "minor" {
		t.Fatalf("%+v", started)
	}
	seen := map[string]string{
		"ingest":    mustAudit(t, nil, "ingest", "--dir", dir),
		"inventory": mustAudit(t, nil, "inventory", "--dir", dir, "--kind", "api,column"),
	}
	seen["diff"] = mustAudit(t, nil, "diff", "--dir", dir)
	var trace struct {
		Orphans []sdlcaudit.Orphan `json:"orphans"`
	}
	mustAudit(t, &trace, "trace", "--dir", dir)
	orphan := func(id, kind, typ string) bool {
		return slices.ContainsFunc(trace.Orphans, func(o sdlcaudit.Orphan) bool { return o.ID == id && o.Kind == kind && o.Type == typ })
	}
	var dossier sdlcaudit.Dossier
	must(t, json.Unmarshal([]byte(seen["ingest"]), &dossier))
	row := func(path string) sdlcaudit.DocRow {
		return dossier.Table[slices.IndexFunc(dossier.Table, func(r sdlcaudit.DocRow) bool { return r.Path == path })]
	}
	for id, ok := range map[string]bool{
		"DEF-01": strings.Contains(seen["inventory"], "POST /orders/{}/cancel"),
		"DEF-07": strings.Contains(seen["diff"], "PUT /orders/{}"),
		"DEF-08": strings.Contains(seen["diff"], "GET /orders/{}/history"),
		"DEF-09": slices.Contains(dossier.Missing, "OA"),
		"DEF-10": len(dossier.Duplicates["SRS"]) == 2,
		"DEF-11": slices.Contains(row("LLD.pdf").MissingSections, "Error handling"),
		"DEF-13": orphan("FR-07", "gap", "SAD") && orphan("FR-07", "gap", "LLD"),
		"DEF-14": orphan("FR-09", "gap", "TESTCASE"),
		"DEF-15": orphan("FR-99", "undefined", "TESTCASE"),
		"DEF-17": orphan("FR-13", "undefined", "RTM"),
		"DEF-28": strings.Contains(seen["inventory"], `"file": "config.yaml"`),
		"DEF-32": row("LLD.pdf").Outdated,
		"DEF-33": len(row("SRS.docx").SampleText) == 1,
		"DEF-34": row("URD.docx").State == "ok" && row("URD.docx").Approver == "" && row("SRS.docx").Approver != "",
	} {
		if !ok {
			t.Errorf("%s is not visible in the outputs", id)
		}
	}
	var rec sdlcaudit.SearchRecord
	mustAudit(t, &rec, "search", "--dir", dir, "--scope", "SRS", "--query", "/cancel", "--query", "hủy đơn")
	if rec.Total != 0 || rec.Read == 0 || rec.ID == "" {
		t.Errorf("%+v", rec)
	}
	var packed struct {
		Files   []string `json:"files"`
		Changed []string `json:"source_changed"`
	}
	mustAudit(t, &packed, "bundle", "--dir", dir, "--base", "--out", t.TempDir())
	if len(packed.Files) != 1 || len(packed.Changed) != 0 {
		t.Errorf("%+v", packed)
	}
	var back struct {
		RunID string `json:"run_id"`
	}
	mustAudit(t, &back, "restore", "--dir", filepath.Join(t.TempDir(), ".audit"), "--file", packed.Files[0], "--repo", "shop="+shop)
	if back.RunID != started.State.RunID {
		t.Errorf("restored %q", back.RunID)
	}
}

func auditServer(t *testing.T, routes map[string]any, files map[string][]byte) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if raw, ok := files[strings.TrimPrefix(r.URL.Path, "/files/")]; ok {
			_, _ = w.Write(raw)
			return
		}
		if id, ok := strings.CutPrefix(r.URL.Path, "/api/attachments/"); ok {
			_ = json.NewEncoder(w).Encode(map[string]string{"id": id, "download_url": "/files/" + id})
			return
		}
		v, ok := routes[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(v)
	}))
	t.Cleanup(srv.Close)
	t.Setenv("DELEGORA_SERVER_URL", srv.URL)
	t.Setenv("DELEGORA_TOKEN", "mat_test")
	t.Setenv("DELEGORA_WORKSPACE_ID", "ws")
}

type anyMap = map[string]any

func TestAuditRestoreDownloadsChildAttachments(t *testing.T) {
	src := gitRepo(t, t.TempDir(), map[string]string{"a.js": "1", "SRS.md": "# SRS\nFR-01\n"})
	dir := filepath.Join(t.TempDir(), ".audit")
	mustAudit(t, nil, "init", "--dir", dir, "--repo", "shop="+src)
	out := t.TempDir()
	mustAudit(t, nil, "bundle", "--dir", dir, "--base", "--out", out)
	for _, task := range []string{"code", "docs"} {
		must(t, os.WriteFile(filepath.Join(dir, "findings-"+task+".jsonl"), []byte("{}\n"), 0o644))
		mustAudit(t, nil, "bundle", "--dir", dir, "--task", task, "--out", out)
		must(t, os.Remove(filepath.Join(dir, "findings-"+task+".jsonl")))
	}
	files := map[string][]byte{}
	attachment := func(name string) anyMap {
		raw, err := os.ReadFile(filepath.Join(out, name))
		must(t, err)
		files[name] = raw
		return anyMap{"id": name, "filename": name, "created_at": "2026-01-01T00:00:00Z"}
	}
	root := "11111111-1111-4111-8111-111111111111"
	none := anyMap{"issues": []any{}}
	auditServer(t, map[string]any{
		"/api/issues/" + root + "/attachments": []any{attachment("audit-base.tar.gz"), anyMap{"id": "x", "filename": "notes.txt"}},
		"/api/issues/" + root + "/children":    anyMap{"issues": []any{anyMap{"id": "c1"}, anyMap{"id": "c2"}}},
		"/api/issues/c1/attachments":           []any{attachment("audit-code.tar.gz")}, "/api/issues/c1/children": none,
		"/api/issues/c2/attachments": []any{attachment("audit-docs.tar.gz")}, "/api/issues/c2/children": none,
	}, files)
	restored := filepath.Join(t.TempDir(), ".audit")
	mustAudit(t, nil, "restore", "--dir", restored, "--issue", root, "--no-code")
	for _, f := range []string{"findings-code.jsonl", "findings-docs.jsonl", "state.json"} {
		if _, err := os.Stat(filepath.Join(restored, f)); err != nil {
			t.Error(err)
		}
	}
}

func TestAuditInitStopsWhenTheSquadSpansMachines(t *testing.T) {
	src := gitRepo(t, t.TempDir(), map[string]string{"a.js": "1"})
	auditServer(t, map[string]any{
		"/api/squads/sq/members": []any{anyMap{"member_type": "agent", "member_id": "a1"}, anyMap{"member_type": "agent", "member_id": "a2"}, anyMap{"member_type": "member", "member_id": "a3"}},
		"/api/agents":            []any{anyMap{"id": "a1", "runtime_id": "r1"}, anyMap{"id": "a2", "runtime_id": "r2"}, anyMap{"id": "a3", "runtime_id": "r3"}},
		"/api/runtimes":          []any{anyMap{"id": "r1", "daemon_id": "d1"}, anyMap{"id": "r2", "daemon_id": "d2"}, anyMap{"id": "r3", "daemon_id": "d3"}},
	}, nil)
	for _, remote := range []bool{false, true} {
		want := sdlcaudit.StopSingleMachine
		if remote {
			want = ""
			must(t, exec.Command("git", "-C", src, "remote", "add", "origin", "https://git.example.com/shop.git").Run())
		}
		var got struct {
			Stop string `json:"stop"`
		}
		mustAudit(t, &got, "init", "--dir", filepath.Join(t.TempDir(), ".audit"), "--repo", "shop="+src, "--squad", "sq")
		if got.Stop != want {
			t.Errorf("remote %v: stop %q, want %q", remote, got.Stop, want)
		}
	}
}

func TestAuditInitFindsReposUnderAParentFolder(t *testing.T) {
	parent := t.TempDir()
	gitRepo(t, filepath.Join(parent, "api"), map[string]string{"a.js": "1"})
	gitRepo(t, filepath.Join(parent, "web"), map[string]string{"b.js": "1"})
	must(t, os.MkdirAll(filepath.Join(parent, "ho-so"), 0o755))
	must(t, os.WriteFile(filepath.Join(parent, "ho-so", "SRS.md"), []byte("# SRS\n"), 0o644))
	t.Setenv("DELEGORA_PROJECT_SNAPSHOT", parent)
	manifest := filepath.Join(t.TempDir(), "manifest.json")
	must(t, os.WriteFile(manifest, []byte(`{"tree":"tree","files":{},"uncommitted":["new.go"],"unreadable":["lib (submodule)"]}`), 0o644))
	t.Setenv("DELEGORA_PROJECT_SNAPSHOT_MANIFEST", manifest)
	var got struct {
		State sdlcaudit.State `json:"state"`
	}
	dir := filepath.Join(t.TempDir(), ".audit")
	mustAudit(t, &got, "init", "--dir", dir)
	if s := got.State.Sources; len(s) != 2 || s[0].Name != "api" || s[1].Name != "web" {
		t.Errorf("%+v", s)
	}
	run, err := sdlcaudit.OpenRun(dir)
	must(t, err)
	if docs, _ := run.Documents(); len(docs) != 1 || docs[0].Path != "SRS.md" {
		t.Errorf("%+v", docs)
	}
	stated := fmt.Sprintf("%+v", got.State.Assumptions)
	if !strings.Contains(stated, "new.go") || !strings.Contains(stated, "lib (submodule)") {
		t.Errorf("the run does not say what the copy lacks: %s", stated)
	}
}

func TestAuditCriteriaCheckExitsTwoOnProblems(t *testing.T) {
	if out, code, err := runAudit(t, "criteria", "check"); err != nil || code != 0 || !strings.Contains(out, `"ok": true`) {
		t.Errorf("default pack: code %d %v\n%s", code, err, out)
	}
	pack := t.TempDir()
	must(t, os.WriteFile(filepath.Join(pack, "criteria.yaml"), []byte("criteria: [{ id: A, title: t, area: nowhere, stage: baseline, pass_when: p }]"), 0o644))
	if out, code, err := runAudit(t, "criteria", "check", pack); err != nil || code != auditExitProblems || !strings.Contains(out, "nowhere") {
		t.Errorf("code %d %v\n%s", code, err, out)
	}
}

func TestAuditCommandsPrintOnlyJSONOnStdout(t *testing.T) {
	src := gitRepo(t, t.TempDir(), map[string]string{"a.js": "app.get('/x', y)", "SRS.md": "# SRS\nFR-01\n"})
	dir := filepath.Join(t.TempDir(), ".audit")
	mustAudit(t, &anyMap{}, "init", "--dir", dir, "--repo", "shop="+src)
	for _, args := range [][]string{{"ingest"}, {"inventory"}, {"diff"}, {"trace"}, {"search", "--scope", "docs", "--query", "FR-01"}, {"bundle", "--task", "x", "--out", t.TempDir()}} {
		mustAudit(t, &anyMap{}, append(args, "--dir", dir)...)
	}
	if _, _, err := runAudit(t, "ingest", "--dir", filepath.Join(t.TempDir(), "none")); err == nil || !strings.Contains(fmt.Sprint(err), "audit init") {
		t.Errorf("error = %v", err)
	}
}
