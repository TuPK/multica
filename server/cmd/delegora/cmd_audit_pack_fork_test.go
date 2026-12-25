package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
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

// packServer keeps attachments and metadata the way the API does.
func packServer(t *testing.T) (metadata map[string]any) {
	t.Helper()
	const issue = "11111111-1111-4111-8111-111111111111"
	metadata = map[string]any{}
	var archive []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reply := func(v any) { _ = json.NewEncoder(w).Encode(v) }
		switch key, isMeta := strings.CutPrefix(r.URL.Path, "/api/issues/"+issue+"/metadata/"); {
		case isMeta && r.Method == http.MethodPut:
			var body struct{ Value any }
			_ = json.NewDecoder(r.Body).Decode(&body)
			metadata[key] = body.Value
			reply(map[string]any{"metadata": metadata})
		case r.URL.Path == "/api/issues/DEMO-1":
			reply(map[string]any{"id": issue, "identifier": "DEMO-1"})
		case r.URL.Path == "/api/upload-file":
			f, h, err := r.FormFile("file")
			if err != nil || r.FormValue("issue_id") != issue || h.Filename != sdlcaudit.PackArchive {
				http.Error(w, "bad upload", http.StatusBadRequest)
				return
			}
			archive, _ = io.ReadAll(f)
			reply(map[string]any{"id": "att-1"})
		case r.URL.Path == "/api/issues":
			var filter map[string]any
			_ = json.Unmarshal([]byte(r.URL.Query().Get("metadata")), &filter)
			found := []any{}
			if len(filter) == 1 && metadata["audit_pack"] != nil && filter["audit_pack"] == metadata["audit_pack"] {
				found = append(found, map[string]any{"id": issue})
			}
			reply(map[string]any{"issues": found})
		case r.URL.Path == "/api/issues/"+issue+"/attachments":
			reply([]any{map[string]any{"id": "att-1", "filename": sdlcaudit.PackArchive, "created_at": "2026-05-20T00:00:00Z"}})
		case r.URL.Path == "/api/attachments/att-1":
			reply(map[string]any{"id": "att-1", "download_url": "/files/att-1"})
		case r.URL.Path == "/files/att-1":
			_, _ = w.Write(archive)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	t.Setenv("DELEGORA_SERVER_URL", srv.URL)
	t.Setenv("DELEGORA_TOKEN", "mat_test")
	t.Setenv("DELEGORA_WORKSPACE_ID", "ws")
	return metadata
}

func TestPublishThenInitOnAnotherMachine(t *testing.T) {
	metadata := packServer(t)
	dossier := t.TempDir()
	must(t, os.WriteFile(filepath.Join(dossier, "SRS.md"), []byte("# SRS\n\n## FR-01 Đặt hàng\nKhách đặt hàng.\n"), 0o644))
	var state struct {
		Pack *sdlcaudit.PackState `json:"pack"`
	}
	dir := filepath.Join(t.TempDir(), ".audit")
	mustAudit(t, &state, "init", "--dir", dir, "--dossier", dossier, "--forms", auditFormsDir(t, "v1"))
	if state.Pack == nil || !state.Pack.Changed || state.Pack.Only {
		t.Fatalf("%+v", state.Pack)
	}
	id := state.Pack.ID
	refused := filepath.Join(t.TempDir(), "reject.json")
	must(t, os.WriteFile(refused, []byte(`{"slots":[{"file":"bien-ban-kiem-dinh","slot":"Kết luận:"}],"reason":"Người ký ghi"}`), 0o644))
	mustAudit(t, nil, "pack", "reject", "--dir", dir, "--file", refused)
	mustAudit(t, nil, "pack", "publish", "--dir", dir, "--issue", "DEMO-1", "--out", t.TempDir())
	if metadata["audit_pack"] != "default" || metadata["audit_pack_id"] != id {
		t.Errorf("%+v", metadata)
	}

	// Another machine knows nothing but the server.
	other := filepath.Join(t.TempDir(), ".audit")
	mustAudit(t, &state, "init", "--dir", other, "--dossier", dossier)
	if state.Pack == nil || state.Pack.Changed || state.Pack.ID != id || state.Pack.OpenSlots != 0 {
		t.Errorf("%+v", state.Pack)
	}
	forms, err := os.ReadFile(filepath.Join(other, "pack", "forms.yaml"))
	must(t, err)
	if !strings.Contains(string(forms), "Bien ban kiem dinh.docx") {
		t.Errorf("the approved form is not used:\n%s", forms)
	}
}

func TestTheExampleOfPackBindIsValid(t *testing.T) {
	in, err := sdlcaudit.ParsePackInput([]byte(auditPackBindExample))
	if err != nil || len(in.Files)*len(in.Bindings)*len(in.Lists)*len(in.Questions)*len(in.Rules) != 1 {
		t.Fatalf("%+v, %v", in, err)
	}
}

func TestTheExampleOfReportIsValid(t *testing.T) {
	text, err := sdlcaudit.ParseReportText([]byte(auditReportExample))
	if err != nil || len(text.RootCauses)*len(text.Updates)*len(text.Items) != 1 {
		t.Fatalf("%+v, %v", text, err)
	}
}
