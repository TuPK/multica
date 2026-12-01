package handler

import (
	"encoding/json"
	"net/http"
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
