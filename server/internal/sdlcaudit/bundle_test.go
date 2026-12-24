package sdlcaudit

import (
	"archive/tar"
	"compress/gzip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

type taskWrite struct{ task, file, line string }

// parallel restores the base once per task, writes one line and packs the task.
func parallel(t *testing.T, base []string, writes ...taskWrite) []string {
	t.Helper()
	files := slices.Clone(base)
	for i, w := range writes {
		r, err := Restore(base, nil, filepath.Join(t.TempDir(), ".audit"))
		if err != nil {
			t.Fatal(err)
		}
		if err := appendJSONL(r.path(w.file), map[string]string{"id": w.line}); err != nil {
			t.Fatal(err)
		}
		if err := appendJSONL(r.path("searches.jsonl"), map[string]string{"id": "S-" + w.line}); err != nil {
			t.Fatal(err)
		}
		out, err := r.WriteTask(w.task, filepath.Join(t.TempDir(), string(rune('a'+i))))
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, out...)
	}
	return files
}

func baseRun(t *testing.T) (*Run, string, []string) {
	t.Helper()
	src := repo(t, map[string]string{"a.js": "1", "SRS.md": srs})
	r := start(t, InitOptions{Repos: map[string]string{"shop": src}})
	files, err := r.WriteBase(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return r, src, files
}

func TestRestoreMergesParallelTasks(t *testing.T) {
	_, _, base := baseRun(t)
	files := parallel(t, base, taskWrite{"code-1", "findings-code-1.jsonl", "1"}, taskWrite{"code-2", "findings-code-2.jsonl", "2"}, taskWrite{"docs", "findings-docs.jsonl", "3"})
	r, err := Restore(files, nil, filepath.Join(t.TempDir(), ".audit"))
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"findings-code-1.jsonl", "findings-code-2.jsonl", "findings-docs.jsonl"} {
		if _, err := os.Stat(r.path(f)); err != nil {
			t.Error(err)
		}
	}
	searches, err := readJSONL[map[string]string](r.path("searches.jsonl"))
	if err != nil || len(searches) != 3 {
		t.Errorf("searches %v %v", searches, err)
	}
	// A task packs what it wrote, not what it restored.
	out, err := r.WriteTask("next", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	tr, c, err := openBundle(out[0])
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	_, _ = tr.Next()
	if h, err := tr.Next(); err == nil {
		t.Errorf("an idle task packed %s", h.Name)
	}
}

func TestRestoreNewestTaskFileWins(t *testing.T) {
	_, _, base := baseRun(t)
	files := parallel(t, base, taskWrite{"final_code", "findings-final-code.jsonl", "old"}, taskWrite{"final_code", "findings-final-code.jsonl", "new"})
	slices.Reverse(files) // downloads come in any order
	r, err := Restore(files, nil, filepath.Join(t.TempDir(), ".audit"))
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(r.path("findings-final-code.jsonl"))
	if !strings.Contains(string(raw), "new") || strings.Contains(string(raw), "old") {
		t.Errorf("%s", raw)
	}
}

func TestRestoreRefusesPathsOutsideDir(t *testing.T) {
	r, _, base := baseRun(t)
	file := filepath.Join(t.TempDir(), "audit-x.tar.gz")
	f, err := os.Create(file)
	if err != nil {
		t.Fatal(err)
	}
	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)
	head, _ := marshal(bundleInfo{Task: "x", RunID: r.State.RunID, Part: 1, Parts: 1})
	for name, content := range map[string]string{bundleInfoFile: string(head)} {
		_ = tw.WriteHeader(&tar.Header{Name: name, Size: int64(len(content)), Mode: 0o644})
		_, _ = tw.Write([]byte(content))
	}
	_ = tw.WriteHeader(&tar.Header{Name: "../x", Size: 1, Mode: 0o644})
	_, _ = tw.Write([]byte("x"))
	_ = tw.Close()
	_ = gz.Close()
	_ = f.Close()
	if _, err := Restore(append(base, file), nil, filepath.Join(t.TempDir(), ".audit")); err == nil || !strings.Contains(err.Error(), "../x") {
		t.Errorf("error = %v", err)
	}
}

func TestRestoreRebuildsTheSourceTrees(t *testing.T) {
	first, src, base := baseRun(t)
	if err := os.WriteFile(filepath.Join(src, "a.js"), []byte("edited later"), 0o644); err != nil {
		t.Fatal(err)
	}
	r, err := Restore(base, map[string]string{"shop": src}, filepath.Join(t.TempDir(), ".audit"))
	if err != nil {
		t.Fatal(err)
	}
	if raw, _ := os.ReadFile(filepath.Join(r.SourceDir("shop", "target"), "a.js")); string(raw) != "1" {
		t.Errorf("a.js = %q", raw)
	}
	other := repo(t, map[string]string{"b": "1"})
	_, err = Restore(base, map[string]string{"shop": other}, filepath.Join(t.TempDir(), ".audit"))
	if err == nil || !strings.Contains(err.Error(), "shop") || !strings.Contains(err.Error(), first.State.Sources[0].TargetSHA) {
		t.Errorf("error = %v", err)
	}
}

func TestBundleSplitsBelowTheUploadLimit(t *testing.T) {
	r, _, base := baseRun(t)
	defer func(n int64) { maxBundleBytes = n }(maxBundleBytes)
	maxBundleBytes = 10000
	for _, f := range []string{"runs/1/a", "runs/1/b", "runs/1/huge"} {
		n := 6000
		if strings.HasSuffix(f, "huge") {
			n = 20000
		}
		if err := os.MkdirAll(r.path("runs", "1"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(r.path(f), make([]byte, n), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	out, err := r.WriteTask("load", t.TempDir())
	if err != nil || len(out) != 2 {
		t.Fatalf("%v %v", out, err)
	}
	info, _ := readBundleInfo(out[0])
	if !slices.Equal(info.LeftOut, []string{"runs/1/huge"}) {
		t.Errorf("%+v", info)
	}
	back, err := Restore(append(base, out...), nil, filepath.Join(t.TempDir(), ".audit"))
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"runs/1/a", "runs/1/b"} {
		if _, err := os.Stat(back.path(f)); err != nil {
			t.Error(err)
		}
	}
}
