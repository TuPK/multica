package sdlcaudit

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// repo makes a git repository with one commit and tag per map.
func repo(t *testing.T, versions ...map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	run := func(args ...string) {
		cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false", "-c", "tag.gpgsign=false"}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	run("init", "-q", "-b", "main")
	for i, files := range versions {
		if i > 0 {
			run("rm", "-rq", ".")
		}
		for name, content := range files {
			file := filepath.Join(dir, name)
			if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(file, []byte(content), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		run("add", "-A")
		run("commit", "-qm", "v")
		run("tag", []string{"v1.0.0", "v1.1.0", "v1.1.1"}[i])
	}
	return dir
}

var testNow = time.Date(2026, 5, 20, 9, 0, 0, 0, time.UTC)

func start(t *testing.T, o InitOptions) *Run {
	t.Helper()
	if o.Dir == "" {
		o.Dir = filepath.Join(t.TempDir(), ".audit")
	}
	o.RunID, o.Now = "AUD-TEST", testNow
	r, err := InitRun(o)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func assumed(r *Run, key string) bool {
	return slices.ContainsFunc(r.State.Assumptions, func(a string) bool { return strings.HasPrefix(a, key+":") })
}

const srs = "# SRS\nProduct: Demo Shop\nVersion: 1.0.0\n## Yêu cầu chức năng\nFR-01 Đăng nhập\nFR-02 Hủy đơn\n"

func TestInitRecordsAssumptionForEveryDefault(t *testing.T) {
	src := repo(t, map[string]string{"a.js": "1"}, map[string]string{"a.js": "2", "dossier/SRS.md": srs})
	r := start(t, InitOptions{Repos: map[string]string{"shop": src}})
	for _, key := range []string{"profile", "source.target_ref", "source.baseline_ref", "criteria", "environment", "documents.path", "data_policy", "product.name", "scope.deployment", "scope.security_level"} {
		if !assumed(r, key) {
			t.Errorf("no assumption for %s in:\n%s", key, strings.Join(r.State.Assumptions, "\n"))
		}
	}
	// The dossier says 1.0.0, so that version is the baseline.
	if s := r.State; s.ChangeLevel != "minor" || s.BaselineVersion != "1.0.0" || s.TargetVersion != "v1.1.0" || !s.Provisional || s.Profile.Product.Name != "Demo Shop" {
		t.Errorf("%+v", s)
	}
	for which, want := range map[string]string{"target": "2", "baseline": "1"} {
		if raw, _ := os.ReadFile(filepath.Join(r.SourceDir("shop", which), "a.js")); string(raw) != want {
			t.Errorf("%s holds %q", which, raw)
		}
	}
	again, err := OpenRun(r.Dir)
	if err != nil || again.State.Seed != r.State.Seed || again.State.RunID != "AUD-TEST" {
		t.Errorf("%v %+v", err, again)
	}
}

func TestInitLeavesTheSourceUntouched(t *testing.T) {
	src := repo(t, map[string]string{"a.js": "1", "dossier/SRS.md": srs})
	if err := os.WriteFile(filepath.Join(src, "new.js"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	index, err := fileSHA(filepath.Join(src, ".git", "index"))
	if err != nil {
		t.Fatal(err)
	}
	before, _ := git(src, nil, "rev-parse", "HEAD")
	r := start(t, InitOptions{Repos: map[string]string{"shop": src}})
	after, _ := git(src, nil, "rev-parse", "HEAD")
	again, _ := fileSHA(filepath.Join(src, ".git", "index"))
	if before != after || index != again || !slices.Equal(changedPaths(src), []string{"new.js"}) {
		t.Errorf("the source changed: %s %s %v", before, after, changedPaths(src))
	}
	if !slices.Equal(r.State.Sources[0].Dirty, []string{"new.js"}) || !assumed(r, "source.shop") {
		t.Errorf("%+v", r.State.Sources)
	}
}

func TestInitWithoutDocumentsStillStarts(t *testing.T) {
	r := start(t, InitOptions{Repos: map[string]string{"shop": repo(t, map[string]string{"a.js": "1"})}})
	d, err := r.Dossier()
	if err != nil || r.State.Stop != "" || !slices.Contains(d.Missing, "SRS") {
		t.Errorf("stop %q, dossier %+v, %v", r.State.Stop, d, err)
	}
}

func TestInitStopCodes(t *testing.T) {
	missing := "source: { repo: " + filepath.Join(t.TempDir(), "no-such-repo") + " }"
	for name, c := range map[string]struct {
		files map[string]string
		stop  string
	}{
		"nothing":                  {map[string]string{"audit-profile.yaml": "version: 1"}, StopNoInput},
		"unreachable":              {map[string]string{"audit-profile.yaml": missing}, StopUnreachable},
		"unreachable with dossier": {map[string]string{"audit-profile.yaml": missing, "SRS.md": srs}, ""},
		"denied":                   {map[string]string{"audit-profile.yaml": "data_policy: { external_models: denied }", "SRS.md": srs}, StopModelsDenied},
	} {
		if r := start(t, InitOptions{DossierPath: packDir(t, c.files)}); r.State.Stop != c.stop {
			t.Errorf("%s: stop %q, want %q", name, r.State.Stop, c.stop)
		}
	}
}

func TestInitReadsEnvironmentsFile(t *testing.T) {
	src := repo(t, map[string]string{"SRS.md": srs, ".delegora/environments.toml": "[environments.web]\nurl = \"http://$HOST:1\"\n[environments.zed]\nurl = \"http://test.shop.example.com\"\n"})
	r := start(t, InitOptions{Repos: map[string]string{"shop": src}})
	e := r.State.Profile.Environment
	if e.BaseURL != "http://test.shop.example.com" || !slices.Equal(e.AllowedHosts, []string{"test.shop.example.com"}) || !assumed(r, "environment") {
		t.Errorf("%+v", e)
	}
}

func TestInitTakesSectionsFromTemplates(t *testing.T) {
	pack := packDir(t, map[string]string{
		"documents.yaml":        "documents: [{ id: SRS, name: SRS, match: ['(?i)srs'], required: true }]",
		"originals/BM-SRS.md":   "# 1. Phạm vi\n## 1.1 Chi tiết\n# 2. Yêu cầu dữ liệu\n",
		"originals/ignored.txt": "x",
	})
	dossier := packDir(t, map[string]string{"SRS.md": "# 1 Phạm vi\nx\n", "audit-profile.yaml": "criteria: { path: " + pack + " }"})
	r := start(t, InitOptions{DossierPath: dossier})
	d, err := r.Dossier()
	if err != nil || !slices.Equal(d.MissingSections["SRS.md"], []string{"yêu cầu dữ liệu"}) {
		t.Errorf("%+v %v", d.MissingSections, err)
	}
}

func TestDossierTableMarksOutdatedDocuments(t *testing.T) {
	old := map[string]string{"dossier/SRS.md": srs, "dossier/OA.md": "# Hướng dẫn vận hành\nVersion: 1.0.0\n"}
	now := map[string]string{"dossier/SRS.md": strings.Replace(srs, "1.0.0", "1.1.0", 1) + "x", "dossier/OA.md": old["dossier/OA.md"], "dossier/LLD.md": "# LLD\nVersion: 1.0.0\n<Tên bảng dữ liệu>\n",
		"dossier/audit-profile.yaml": "source: { baseline_ref: v1.0.0, target_ref: v1.1.0 }"}
	r := start(t, InitOptions{Repos: map[string]string{"shop": repo(t, old, now)}})
	d, err := r.Dossier()
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range d.Table {
		if want := row.Type == "LLD"; row.Path != "" && row.Type != "OA" && row.Outdated != want {
			t.Errorf("%s: %+v", row.Type, row)
		}
	}
	a, _ := r.BaselineDocuments()
	b, _ := r.Documents()
	diff := DiffDocuments(a, b)
	if len(diff.Added) != 1 || diff.Added[0].Path != "LLD.md" || len(diff.Changed) == 0 {
		t.Errorf("%+v", diff)
	}
}

func TestInheritTable(t *testing.T) {
	doc := srs
	item := AuditItem{ID: "I", Kind: "document", DocTypes: []string{"SRS"}, Inherit: true}
	for name, c := range map[string]struct {
		edit func(o *Outcome)
		doc  string
		want bool
	}{
		"kept":            {func(*Outcome) {}, doc, true},
		"too old":         {func(o *Outcome) { o.Items[0].Since = "2026-02-18" }, doc, false}, // 91 days
		"major changed":   {func(o *Outcome) { o.TargetVersion = "0.9.0" }, doc, false},
		"document edited": {func(*Outcome) {}, doc + "x", false},
		"other system":    {func(o *Outcome) { o.Product.System = "other" }, doc, false},
		"failed before":   {func(o *Outcome) { o.Items[0].Status = StatusFail }, doc, false},
		"third round":     {func(o *Outcome) { o.TargetVersion, o.Round = "1.0.0", 2 }, doc, false},
		"question edited": {func(o *Outcome) { o.Items[0].Fingerprint = "old" }, doc, false},
	} {
		first := start(t, InitOptions{DossierPath: packDir(t, map[string]string{"SRS.md": doc})})
		sum, _ := first.Documents()
		o := Outcome{RunID: "AUD-1", TargetVersion: "1.0.0", Round: 1, Product: first.State.Profile.Product, Documents: []OutcomeDoc{{Path: "SRS.md", Type: "SRS", SHA256: sum[0].SHA256}},
			Items: []OutcomeItem{{ItemResult: ItemResult{ID: "I", Status: StatusPass}, Since: "2026-05-01", Fingerprint: first.Criteria.fingerprint(item)}}}
		c.edit(&o)
		r := start(t, InitOptions{DossierPath: packDir(t, map[string]string{"SRS.md": c.doc})})
		r.Criteria.Items = []AuditItem{item}
		if err := r.applyPrevious(o); err != nil {
			t.Fatal(err)
		}
		if _, got := r.State.Inherited["I"]; got != c.want {
			t.Errorf("%s: inherited = %v (round %d)", name, got, r.State.Round)
		}
	}
}

func TestSourceChangeIsReported(t *testing.T) {
	src := repo(t, map[string]string{"a.js": "1", "SRS.md": srs})
	r := start(t, InitOptions{Repos: map[string]string{"shop": src}})
	if got, err := r.CheckSourceUntouched(""); err != nil || len(got) != 0 {
		t.Errorf("%v %v", got, err)
	}
	if err := os.WriteFile(filepath.Join(src, "a.js"), []byte("2"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got, _ := r.CheckSourceUntouched(""); !slices.Equal(got, []string{"shop/a.js"}) {
		t.Errorf("%v", got)
	}
	copied := t.TempDir()
	for name, content := range map[string]string{"tree/a": "1", "tree/b": "1"} {
		_ = os.MkdirAll(filepath.Join(copied, "tree"), 0o755)
		_ = os.WriteFile(filepath.Join(copied, name), []byte(content), 0o644)
	}
	sum, _ := fileSHA(filepath.Join(copied, "tree/a"))
	manifest := filepath.Join(copied, "manifest.json")
	if err := writeJSON(manifest, SnapshotManifest{Tree: "tree", Files: map[string]string{"a": sum, "b": "other", "gone": sum}}); err != nil {
		t.Fatal(err)
	}
	if got, err := r.CheckSourceUntouched(manifest); err != nil || !slices.Equal(got, []string{"b", "gone"}) {
		t.Errorf("%v %v", got, err)
	}
}

func emptyRun(t *testing.T) *Run {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	return start(t, InitOptions{DossierPath: packDir(t, map[string]string{"SRS.md": srs})})
}

func TestAnAttachedProfileReadsTheEvidenceOfTheDossier(t *testing.T) {
	dossier := packDir(t, map[string]string{"SRS.md": "# SRS\n\nREQ-01 Đặt hàng.\n", "evidence/scan.json": "{}"})
	attached := packDir(t, map[string]string{ProfileFile: "version: 1\nproduct: { name: Demo Shop }\ndocuments: { path: ., evidence_path: ./evidence }\n"})
	r := start(t, InitOptions{DossierPath: dossier, ProfilePath: filepath.Join(attached, ProfileFile)})
	if _, err := os.Stat(r.path("inputs", "evidence", "scan.json")); err != nil || assumed(r, "inputs.evidence") {
		t.Fatalf("the evidence was not read: %v, %v", err, r.State.Assumptions)
	}
}
