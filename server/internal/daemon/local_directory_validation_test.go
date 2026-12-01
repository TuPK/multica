package daemon

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// Each case pins one reason from apps/desktop/src/main/local-directory.ts. The
// desktop test suite pins the same strings, so a drift on either side fails a
// test.
func TestValidateLocalDirectory_Reasons(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "a-file")
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatalf("write file: %v", err)
	}

	cases := []struct {
		name       string
		path       string
		wantOK     bool
		wantReason string
	}{
		{"empty path", "", false, LocalDirectoryReasonNotAbsolute},
		{"relative path", "relative/dir", false, LocalDirectoryReasonNotAbsolute},
		{"missing folder", filepath.Join(dir, "missing"), false, LocalDirectoryReasonNotFound},
		{"regular file", file, false, LocalDirectoryReasonNotDirectory},
		// A path under a regular file makes stat fail with ENOTDIR, not
		// ENOENT. The desktop reports that as "error", and so does this.
		{"file as parent", filepath.Join(file, "child"), false, LocalDirectoryReasonError},
		{"writable folder", dir, true, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := ValidateLocalDirectory(tc.path, LocalDirectoryGuard{})
			if got.OK != tc.wantOK || got.Reason != tc.wantReason {
				t.Fatalf("ValidateLocalDirectory(%q) = %+v, want ok=%v reason=%q", tc.path, got, tc.wantOK, tc.wantReason)
			}
		})
	}
}

// Permission bits do not restrict root, so these two cases only mean something
// for an unprivileged user on a POSIX system.
func TestValidateLocalDirectory_PermissionReasons(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX permission bits")
	}
	if os.Geteuid() == 0 {
		t.Skip("root bypasses read and write permission bits")
	}

	t.Run("not readable", func(t *testing.T) {
		dir := makeFolderWithMode(t, 0o300) // write and search, no read
		got := ValidateLocalDirectory(dir, LocalDirectoryGuard{})
		if got.OK || got.Reason != LocalDirectoryReasonNotReadable {
			t.Fatalf("got %+v, want not_readable", got)
		}
	})
	t.Run("not writable", func(t *testing.T) {
		dir := makeFolderWithMode(t, 0o500) // read and search, no write
		got := ValidateLocalDirectory(dir, LocalDirectoryGuard{})
		if got.OK || got.Reason != LocalDirectoryReasonNotWritable {
			t.Fatalf("got %+v, want not_writable", got)
		}
	})
}

func makeFolderWithMode(t *testing.T, mode os.FileMode) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "folder")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.Chmod(dir, mode); err != nil {
		t.Fatalf("chmod: %v", err)
	}
	// Restore write access so t.TempDir can remove the folder.
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
	return dir
}

// The web check refuses the daemon's protected folders and their symlinks with
// "restricted", before it reports whether the folder exists.
func TestValidateLocalDirectory_RestrictedFolders(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)

	parent := t.TempDir()
	data := filepath.Join(parent, "workspaces")
	dataSub := filepath.Join(data, "sub")
	if err := os.MkdirAll(dataSub, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	// Stands in for the folder the daemon executable runs from.
	install := filepath.Join(t.TempDir(), "bin")
	installSub := filepath.Join(install, "sub")
	if err := os.MkdirAll(installSub, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	// Same prefix as data, but a sibling folder, not under it.
	dataSibling := filepath.Join(parent, "workspaces-other")
	if err := os.Mkdir(dataSibling, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	project := filepath.Join(t.TempDir(), "project")
	if err := os.Mkdir(project, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	guard := LocalDirectoryGuard{DataRoot: data, InstallDir: install}

	restricted := []struct{ name, path string }{
		{"home directory", home},
		{"data root", data},
		{"folder under data root", dataSub},
		{"install folder", install},
	}
	if runtime.GOOS != "windows" {
		restricted = append(restricted,
			struct{ name, path string }{"filesystem root", "/"},
			struct{ name, path string }{"system folder", "/etc"},
		)
		link := filepath.Join(project, "etc-link")
		if err := os.Symlink("/etc", link); err == nil {
			restricted = append(restricted, struct{ name, path string }{"symlink to system folder", link})
		}
		dataLink := filepath.Join(project, "data-link")
		if err := os.Symlink(dataSub, dataLink); err == nil {
			restricted = append(restricted, struct{ name, path string }{"symlink into data root", dataLink})
		}
	}
	for _, tc := range restricted {
		t.Run(tc.name, func(t *testing.T) {
			got := ValidateLocalDirectory(tc.path, guard)
			if got.OK || got.Reason != LocalDirectoryReasonRestricted {
				t.Fatalf("ValidateLocalDirectory(%q) = %+v, want restricted", tc.path, got)
			}
		})
	}

	allowed := []struct{ name, path string }{
		{"install subfolder", installSub},
		{"data sibling", dataSibling},
		{"ordinary project", project},
	}
	for _, tc := range allowed {
		t.Run(tc.name, func(t *testing.T) {
			got := ValidateLocalDirectory(tc.path, guard)
			if !got.OK {
				t.Fatalf("ValidateLocalDirectory(%q) = %+v, want ok", tc.path, got)
			}
		})
	}
}

// The daemon guards its own data root and the folder its executable runs from.
func TestDaemonLocalDirectoryGuard(t *testing.T) {
	root := filepath.Join(t.TempDir(), "workspaces")
	d := &Daemon{cfg: Config{WorkspacesRoot: root}}
	g := d.localDirectoryGuard()
	if g.DataRoot != root {
		t.Fatalf("DataRoot = %q, want %q", g.DataRoot, root)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("executable: %v", err)
	}
	if g.InstallDir != filepath.Dir(exe) {
		t.Fatalf("InstallDir = %q, want %q", g.InstallDir, filepath.Dir(exe))
	}
}

// TestClient_ReportLocalDirectoryValidationResult_PostsToValidateRoute checks the
// route and body the server's report handler expects.
func TestClient_ReportLocalDirectoryValidationResult_PostsToValidateRoute(t *testing.T) {
	var gotPath string
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &gotBody)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	}))
	defer srv.Close()

	client := NewClient(srv.URL)
	err := client.ReportLocalDirectoryValidationResult(t.Context(), "rt-1", "req-1", map[string]any{
		"status": "completed",
		"ok":     false,
		"reason": "not_found",
	})
	if err != nil {
		t.Fatalf("report: %v", err)
	}
	if want := "/api/daemon/runtimes/rt-1/local-directory/validate/req-1/result"; gotPath != want {
		t.Fatalf("path = %q, want %q", gotPath, want)
	}
	if gotBody["status"] != "completed" || gotBody["reason"] != "not_found" || gotBody["ok"] != false {
		t.Fatalf("body = %v", gotBody)
	}
}
