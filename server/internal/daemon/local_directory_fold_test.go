package daemon

import "testing"

// withCaseFolding makes the blacklist behave as it does on Windows, where the
// file system ignores case, so the Windows rule can be checked on any host.
func withCaseFolding(t *testing.T) {
	t.Helper()
	prev := foldLocalPathCase
	foldLocalPathCase = true
	t.Cleanup(func() { foldLocalPathCase = prev })
}

func TestLocalPathsEqual(t *testing.T) {
	if localPathsEqual(`C:\Users`, `c:\users`, false) {
		t.Error("case-sensitive compare must tell C:\\Users from c:\\users")
	}
	if !localPathsEqual(`C:\Users`, `c:\users`, true) {
		t.Error("case-folding compare must treat C:\\Users and c:\\users as one folder")
	}
}

func TestBlacklistIgnoresCaseWhereTheFileSystemDoes(t *testing.T) {
	if _, blocked := isBlacklistedLocalPath("/USERS"); blocked {
		t.Fatal("on a case-sensitive host /USERS is not /Users")
	}
	withCaseFolding(t)
	for _, p := range []string{"/USERS", "/Users", "/HoMe", "/ETC"} {
		if _, blocked := isBlacklistedLocalPath(p); !blocked {
			t.Errorf("isBlacklistedLocalPath(%q) = false with case folding, want true", p)
		}
		if _, blocked := isBlacklistedRealPath(p); !blocked {
			t.Errorf("isBlacklistedRealPath(%q) = false with case folding, want true", p)
		}
	}
}

func TestGuardBlocksIgnoringCaseWhereTheFileSystemDoes(t *testing.T) {
	g := LocalDirectoryGuard{DataRoot: "/Data/Delegora", InstallDir: "/Apps/Delegora"}
	if g.blocks("/data/delegora/ws") {
		t.Fatal("on a case-sensitive host /data/delegora is another folder")
	}
	withCaseFolding(t)
	for _, p := range []string{"/data/delegora", "/DATA/DELEGORA/ws/task", "/apps/delegora"} {
		if !g.blocks(p) {
			t.Errorf("guard.blocks(%q) = false with case folding, want true", p)
		}
	}
	if g.blocks("/data/delegora-notes") || g.blocks("/apps/delegora/sub") {
		t.Error("a sibling folder, or a folder below the install dir, must stay allowed")
	}
}
