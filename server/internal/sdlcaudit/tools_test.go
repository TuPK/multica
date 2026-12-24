package sdlcaudit

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha512"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// fakeTools puts the given shell scripts, and nothing else of the machine's tools, on PATH.
func fakeTools(t *testing.T, scripts map[string]string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("needs a POSIX shell")
	}
	dir := t.TempDir()
	for name, body := range scripts {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", dir)
	t.Setenv("JAVA_HOME", "")
}

const fakeNode = `[ "$1" = --version ] && echo v24.0.0 && exit 0; exit 1`

// installed is a folder that holds what an installation leaves.
func installed(t *testing.T, dir string) {
	t.Helper()
	for name, version := range pinnedPackages() {
		if err := writeFile(filepath.Join(dir, "node_modules", filepath.FromSlash(name), "package.json"), []byte(`{"version":"`+version+`"}`)); err != nil {
			t.Fatal(err)
		}
	}
}

// fakeJMeter is an archive shaped like the real one. The pinned hash becomes its own.
func fakeJMeter(t *testing.T) []byte {
	t.Helper()
	var b bytes.Buffer
	gz := gzip.NewWriter(&b)
	tw := tar.NewWriter(gz)
	body := "#!/bin/sh\necho jmeter\n"
	if err := tw.WriteHeader(&tar.Header{Name: "apache-jmeter-" + jmeterVersion + "/bin/jmeter", Mode: 0o755, Size: int64(len(body))}); err != nil {
		t.Fatal(err)
	}
	_, _ = tw.Write([]byte(body))
	_ = tw.Close()
	_ = gz.Close()
	sum := sha512.Sum512(b.Bytes())
	old := jmeterSum
	jmeterSum = hex.EncodeToString(sum[:])
	t.Cleanup(func() { jmeterSum = old })
	return b.Bytes()
}

func serveJMeter(t *testing.T, raw []byte) *int {
	t.Helper()
	hits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { hits++; _, _ = w.Write(raw) }))
	old := jmeterURL
	jmeterURL = srv.URL
	t.Cleanup(func() { srv.Close(); jmeterURL = old })
	return &hits
}

func doctor(t *testing.T, o DoctorOptions) DoctorReport {
	t.Helper()
	rep, err := Doctor(t.Context(), o)
	if err != nil {
		t.Fatal(err)
	}
	return rep
}

func warned(rep DoctorReport, text string) bool {
	return strings.Contains(strings.Join(rep.Warnings, "\n"), text)
}

func TestDoctorRefusesAWrongChecksum(t *testing.T) {
	fakeTools(t, map[string]string{"node": fakeNode, "java": `echo 'openjdk version "21.0.1"' >&2`})
	raw := fakeJMeter(t)
	serveJMeter(t, append(raw, 'x'))
	home := t.TempDir()
	installed(t, toolsDir(home))
	rep := doctor(t, DoctorOptions{Install: true, Home: home})
	if rep.Load || rep.tool("jmeter").State != "missing" || !warned(rep, "mã băm") {
		t.Errorf("%+v", rep)
	}
	if _, err := os.Stat(filepath.Join(rep.Dir, jmeterArchive)); err == nil {
		t.Error("the bad file is still there")
	}
}

func TestDoctorInstallsOnlyWhatIsMissing(t *testing.T) {
	home := t.TempDir()
	mark := filepath.Join(t.TempDir(), "npm-ran")
	fakeTools(t, map[string]string{"node": fakeNode, "npm": "echo x >> " + mark, "java": `echo 'java version "1.8.0_401"' >&2`})
	hits := serveJMeter(t, fakeJMeter(t))
	installed(t, toolsDir(home))
	for range 2 {
		if rep := doctor(t, DoctorOptions{Install: true, Home: home}); !rep.Load || rep.tool("java").Version != "8" {
			t.Errorf("%+v", rep)
		}
	}
	if _, err := os.Stat(mark); err == nil || *hits != 1 {
		t.Errorf("%d downloads; npm ran: %v", *hits, err == nil)
	}
}

func TestDoctorFromDirectoryNeedsNoNetwork(t *testing.T) {
	fakeTools(t, map[string]string{"node": fakeNode, "npm": "exit 9", "java": `echo 'openjdk version "17.0.1"' >&2`, "chromium": "exit 0"})
	raw := fakeJMeter(t)
	hits := serveJMeter(t, raw)
	from := t.TempDir()
	installed(t, from)
	if err := os.WriteFile(filepath.Join(from, jmeterArchive), raw, 0o644); err != nil {
		t.Fatal(err)
	}
	rep := doctor(t, DoctorOptions{From: from, Home: t.TempDir()})
	if !rep.Web || !rep.Page || !rep.Load || *hits != 0 || len(rep.Warnings) != 0 {
		t.Errorf("%d downloads, %+v", *hits, rep)
	}
}

func TestDoctorNamesMissingJava(t *testing.T) {
	fakeTools(t, map[string]string{"node": fakeNode})
	rep := doctor(t, DoctorOptions{Home: t.TempDir()})
	if j := rep.tool("java"); j.State != "missing" || !strings.Contains(j.Note, "JRE") || rep.Load {
		t.Errorf("%+v", rep)
	}
	fakeTools(t, map[string]string{"node": "echo v18.0.0"})
	if n := doctor(t, DoctorOptions{Home: t.TempDir()}).tool("node"); n.State != "old" {
		t.Errorf("%+v", n)
	}
}

func TestDoctorWarnsWhenTheRuntimeAllowsFewerThanEight(t *testing.T) {
	fakeTools(t, nil)
	for n, want := range map[int]bool{0: false, 4: true, 8: false} {
		if got := warned(doctor(t, DoctorOptions{Home: t.TempDir(), ParallelTasks: n}), "cùng lúc"); got != want {
			t.Errorf("limit %d: warned %v", n, got)
		}
	}
}
