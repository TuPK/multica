package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/TuPK/multica/server/internal/sdlcaudit"
)

// auditFormsDir builds the demo forms, "v1" or "v2".
func auditFormsDir(t *testing.T, version string) string {
	t.Helper()
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not installed")
	}
	out := filepath.Join(t.TempDir(), "forms")
	if b, err := exec.Command(node, filepath.Join(auditFixtureDir(t), "forms.mjs"), out).CombinedOutput(); err != nil {
		t.Fatalf("build the demo forms: %v\n%s", err, b)
	}
	return filepath.Join(out, version)
}

func TestPackCommandsPrintOnlyJSON(t *testing.T) {
	dossier := t.TempDir()
	must(t, os.WriteFile(filepath.Join(dossier, "SRS.md"), []byte("# SRS\n\n## FR-01 Đặt hàng\nKhách đặt hàng.\n"), 0o644))
	dir := filepath.Join(t.TempDir(), ".audit")
	mustAudit(t, nil, "init", "--dir", dir, "--dossier", dossier, "--forms", auditFormsDir(t, "v1"))

	var status sdlcaudit.PackStatus
	mustAudit(t, &status, "pack", "status", "--dir", dir)
	if len(status.Files) != 4 || status.OpenSlots == 0 || status.Parts != 1 {
		t.Errorf("%+v", status)
	}
	var vocabulary sdlcaudit.Vocab
	mustAudit(t, &vocabulary, "pack", "vocabulary")
	if len(vocabulary.Fields) == 0 {
		t.Error("the vocabulary is empty")
	}
	var draft struct {
		Files []sdlcaudit.OpenFile `json:"files"`
	}
	mustAudit(t, &draft, "pack", "draft", "--dir", dir)
	i := slices.IndexFunc(draft.Files, func(f sdlcaudit.OpenFile) bool { return f.File == "bien-ban-kiem-dinh" })
	if i < 0 {
		t.Fatalf("%+v", draft)
	}
	if text, err := os.ReadFile(draft.Files[i].Read); err != nil || !strings.Contains(string(text), "Kết luận") {
		t.Errorf("%s %v", text, err)
	}

	bind := func(content string) (sdlcaudit.BindReport, int) {
		t.Helper()
		file := filepath.Join(t.TempDir(), "bind.json")
		must(t, os.WriteFile(file, []byte(content), 0o644))
		out, code, err := runAudit(t, "pack", "bind", "--dir", dir, "--file", file)
		must(t, err)
		var rep sdlcaudit.BindReport
		mustJSON(t, out, &rep)
		return rep, code
	}
	if rep, code := bind(`{"bindings":[{"file":"bien-ban-kiem-dinh","slot":"Kết luận:","use":"field","target":"verdict"}]}`); rep.Saved != 1 || code != 0 {
		t.Errorf("%+v, exit %d", rep, code)
	}
	if rep, code := bind(`{"bindings":[{"file":"bien-ban-kiem-dinh","slot":"Kết luận:","use":"field","target":"verdict.override"}]}`); len(rep.Problems) != 1 || code != 2 {
		t.Errorf("%+v, exit %d", rep, code)
	}
	if _, code, err := runAudit(t, "pack", "check", "--dir", dir); err != nil || code != 0 {
		t.Error(code, err)
	}

	// The next task gets the decisions, and the compiled forms are made again there.
	var packed struct {
		Files []string `json:"files"`
	}
	mustAudit(t, &packed, "bundle", "--dir", dir, "--base", "--out", t.TempDir())
	again := filepath.Join(t.TempDir(), ".audit")
	mustAudit(t, nil, "restore", "--dir", again, "--file", packed.Files[0], "--no-code")
	before, err := os.ReadFile(filepath.Join(dir, "pack", "forms.yaml"))
	must(t, err)
	after, err := os.ReadFile(filepath.Join(again, "pack", "forms.yaml"))
	must(t, err)
	if string(before) != string(after) {
		t.Error("the restored audit has other forms")
	}
}

func mustJSON(t *testing.T, raw string, into any) {
	t.Helper()
	must(t, json.Unmarshal([]byte(raw), into))
}
