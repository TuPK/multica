package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

// TestRestrictedLocalDirectoryPath pins which folders the server refuses before
// asking a daemon. Each system tree is refused with everything under it; the
// exact-only roots are refused as themselves, and their children stay allowed.
func TestRestrictedLocalDirectoryPath(t *testing.T) {
	restricted := []string{
		"/",
		"/etc",
		"/etc/ssh",
		"/usr",
		"/usr/local/bin",
		"/bin",
		"/System/Library",
		"/root",
		"/home",
		"/Users",
		"/Users/Shared",
		"/var",
		"/tmp",
		"/private",
		`C:\`,
		`d:/`,
		`C:\Users`,
		`C:\Windows`,
		`C:\Windows\System32`,
		`c:\program files\app`,
		`C:\ProgramData`,
		// Spellings that name the same Windows folder once the path is normalized.
		`C:\\Windows`,
		`C:\Windows\`,
		`c:/WINDOWS/system32`,
		`C:\foo\..\Windows`,
		`C:\Users\.`,
		`C:\Users\..`,
		`C:\Windows.`,
		`C:\Windows \System32`,
		`\\?\C:\Windows`,
		`C:\\Users\\`,
	}
	for _, p := range restricted {
		if !restrictedLocalDirectoryPath(p) {
			t.Errorf("restrictedLocalDirectoryPath(%q) = false, want true", p)
		}
	}

	allowed := []string{
		"/home/me/project",
		"/root/project",
		"/srv/repo",
		"/var/www/site",
		"/tmp/work",
		"/usr-notes/repo",
		"/etcetera",
		"/Users/me/code",
		`C:\Users\me\repo`,
		`C:\Projects\repo`,
		`D:\work\repo`,
		`C:\Windows-notes\repo`,
		`C:\Users\me\..\me\repo`,
		`C:\\Users\\me\\repo`,
	}
	for _, p := range allowed {
		if restrictedLocalDirectoryPath(p) {
			t.Errorf("restrictedLocalDirectoryPath(%q) = true, want false", p)
		}
	}
}

// A restricted path is answered by the server itself: no check is queued for a
// daemon, so the answer does not depend on the machine being online.
func TestValidateRuntimeLocalDirectory_RestrictedIsRefusedWithoutDaemon(t *testing.T) {
	if testHandler == nil {
		t.Skip("database not available")
	}
	for _, path := range []string{"/etc", "/", `C:\Windows`} {
		t.Run(path, func(t *testing.T) {
			runtimeID := createRuntimeLocalSkillTestRuntime(t, testUserID)
			h := *testHandler

			w := postValidateLocalDirectory(t, h, runtimeID, testUserID, map[string]any{"path": path})
			if w.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200; body = %s", w.Code, w.Body.String())
			}
			var resp LocalDirectoryValidationResponse
			if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
				t.Fatalf("decode response: %v", err)
			}
			if resp.OK || resp.Reason != "restricted" {
				t.Fatalf("response = %+v, want ok=false reason=restricted", resp)
			}
			if countQueuedLocalDirectoryValidations(t, runtimeID) {
				t.Fatalf("a restricted path must not queue a daemon check")
			}
		})
	}
}

// B7: creating a local_directory resource through the API refuses a restricted
// folder, as the validation route does, however the path is spelled.
func TestCreateProjectResource_LocalDirectoryRestrictedIsRefused(t *testing.T) {
	if testHandler == nil {
		t.Skip("database not available")
	}
	project := dbfx.Project(t, "Restricted resource "+t.Name())
	for _, path := range []string{"/etc", "/", `C:\Windows`, `c:/WINDOWS/`, `C:\\Users`} {
		w := httptest.NewRecorder()
		req := newRequest("POST", "/api/projects/"+project+"/resources", map[string]any{
			"resource_type": "local_directory",
			"resource_ref":  map[string]any{"local_path": path, "daemon_id": "daemon-restricted-test"},
		})
		testHandler.CreateProjectResource(w, withURLParam(req, "id", project))
		if w.Code != http.StatusBadRequest {
			t.Errorf("local_path %q: expected 400, got %d: %s", path, w.Code, w.Body.String())
		}
	}
	var stored int
	dbfx.QueryRow(t, `SELECT count(*) FROM project_resource WHERE project_id = $1`, project).Scan(&stored)
	if stored != 0 {
		t.Errorf("refused creates stored %d resource(s)", stored)
	}
}

// B7: moving a local_directory onto a restricted folder through an update is
// refused, and a label rename of the same path still works.
func TestUpdateProjectResource_LocalDirectoryRestrictedIsRefused(t *testing.T) {
	if testHandler == nil {
		t.Skip("database not available")
	}
	project := dbfx.Project(t, "Restricted update "+t.Name())
	create := httptest.NewRecorder()
	req := newRequest("POST", "/api/projects/"+project+"/resources", map[string]any{
		"resource_type": "local_directory",
		"resource_ref":  map[string]any{"local_path": "/srv/work/repo", "daemon_id": "daemon-restricted-update"},
	})
	testHandler.CreateProjectResource(create, withURLParam(req, "id", project))
	if create.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", create.Code, create.Body.String())
	}
	var created ProjectResourceResponse
	if err := json.Unmarshal(create.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}

	update := func(path string) int {
		w := httptest.NewRecorder()
		req := newRequest("PUT", "/api/projects/"+project+"/resources/"+created.ID, map[string]any{
			"resource_ref": map[string]any{"local_path": path, "daemon_id": "daemon-restricted-update", "label": "renamed"},
		})
		testHandler.UpdateProjectResource(w, withURLParams(req, "id", project, "resourceId", created.ID))
		return w.Code
	}
	if code := update(`C:\\Windows`); code != http.StatusBadRequest {
		t.Errorf("update to a restricted path = %d, want 400", code)
	}
	if code := update("/srv/work/repo"); code != http.StatusOK {
		t.Errorf("label rename of the same path = %d, want 200", code)
	}
}
