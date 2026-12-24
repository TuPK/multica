package sdlcaudit

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"crypto/sha512"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/TuPK/multica/server/internal/daemon/processtree"
)

//go:embed tools
var toolFiles embed.FS

const (
	jmeterVersion = "5.6.3"
	jmeterSHA512  = "5978a1a35edb5a7d428e270564ff49d2b1b257a65e17a759d259a9283fc17093e522fe46f474a043864aea6910683486340706d745fcdf3db1505fd71e689083"
	jmeterArchive = "apache-jmeter-" + jmeterVersion + ".tgz"
	oldestNode    = "22.19.0"
	oldestJava    = 8
)

// Replaced in tests.
var (
	jmeterURL = "https://archive.apache.org/dist/jmeter/binaries/" + jmeterArchive
	jmeterSum = jmeterSHA512
)

type DoctorOptions struct {
	Install bool
	From    string // a folder with node_modules, the JMeter archive and browsers, for a machine without internet
	Home    string // the user's home directory
	// ParallelTasks is the limit of the runtime this machine serves; 0 is unknown or none.
	ParallelTasks int
}

// ToolStatus is one tool a test needs.
type ToolStatus struct {
	Name    string `json:"name"`
	State   string `json:"state"` // "ok", "missing" or "old"
	Version string `json:"version,omitempty"`
	Path    string `json:"path,omitempty"`
	Note    string `json:"note,omitempty"`
}

// DoctorReport says which tests can run on this machine.
type DoctorReport struct {
	Dir      string       `json:"dir"`
	Web      bool         `json:"web"`
	Page     bool         `json:"page"`
	Load     bool         `json:"load"`
	Tools    []ToolStatus `json:"tools"`
	Warnings []string     `json:"warnings"`
}

func (d DoctorReport) tool(name string) ToolStatus {
	i := slices.IndexFunc(d.Tools, func(t ToolStatus) bool { return t.Name == name })
	if i < 0 {
		return ToolStatus{Name: name, State: "missing"}
	}
	return d.Tools[i]
}

// lacks names what is missing for a test, or "" when it can run.
func (d DoctorReport) lacks(names ...string) string {
	var out []string
	for _, n := range names {
		if t := d.tool(n); t.State != "ok" {
			out = append(out, n)
		}
	}
	if len(out) == 0 {
		return ""
	}
	return "máy chưa có " + strings.Join(out, ", ") + "; chạy `delegora audit doctor --install`"
}

// toolsDir is where the pinned versions live. Another set of versions gets another folder.
func toolsDir(home string) string {
	raw, err := toolFiles.ReadFile("tools/package-lock.json")
	if err != nil {
		panic(err) // part of the program
	}
	sum := sha256.Sum256(append(raw, jmeterVersion...))
	return filepath.Join(home, ".delegora", "audit-tools", hex.EncodeToString(sum[:])[:12])
}

func pinnedPackages() map[string]string {
	var p struct {
		Dependencies map[string]string `json:"dependencies"`
	}
	raw, err := toolFiles.ReadFile("tools/package.json")
	if err == nil {
		err = json.Unmarshal(raw, &p)
	}
	if err != nil {
		panic(err) // part of the program
	}
	return p.Dependencies
}

// Doctor looks for the tools the tests need and installs them when asked.
func Doctor(ctx context.Context, o DoctorOptions) (DoctorReport, error) {
	rep := DoctorReport{Dir: toolsDir(o.Home), Warnings: []string{}}
	if o.Install || o.From != "" {
		release, _, err := LockEnvironment(ctx, o.Home, "audit-tools")
		if err != nil {
			return rep, err
		}
		defer release()
		rep.Warnings = append(rep.Warnings, installTools(ctx, rep.Dir, o.From)...)
	}
	rep.Tools = []ToolStatus{findNode(ctx), findPackages(rep.Dir), {}, findJava(ctx), findJMeter(rep.Dir)}
	rep.Tools[2] = findBrowser(ctx, rep.Dir, rep.Tools[0], rep.Tools[1])
	rep.Web = rep.lacks("node", "packages", "browser") == ""
	rep.Page, rep.Load = rep.Web, rep.lacks("java", "jmeter") == ""
	if o.ParallelTasks > 0 && o.ParallelTasks < 8 {
		rep.Warnings = append(rep.Warnings, fmt.Sprintf("runtime này chỉ cho %d task chạy cùng lúc; một đợt kiểm định mở tới 8 task một lúc nên sẽ phải xếp hàng", o.ParallelTasks))
	}
	return rep, nil
}

func toolOutput(ctx context.Context, env []string, name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	cmd := exec.Command(name, args...)
	cmd.Env = append(os.Environ(), env...)
	raw, err := processtree.CombinedOutput(ctx, cmd, time.Second)
	return strings.TrimSpace(string(raw)), err
}

func findNode(ctx context.Context) ToolStatus {
	t := ToolStatus{Name: "node", State: "missing", Note: "cần Node.js từ " + oldestNode}
	file, err := exec.LookPath("node")
	if err != nil {
		return t
	}
	out, err := toolOutput(ctx, nil, file, "--version")
	if err != nil {
		return t
	}
	t.Path, t.Version, t.State = file, strings.TrimPrefix(out, "v"), "old"
	if !olderVersion(t.Version, oldestNode) {
		t.State, t.Note = "ok", ""
	}
	return t
}

func olderVersion(a, b string) bool {
	x, y := strings.Split(a, "."), strings.Split(b, ".")
	for i := range min(len(x), len(y)) {
		m, _ := strconv.Atoi(x[i])
		n, _ := strconv.Atoi(y[i])
		if m != n {
			return m < n
		}
	}
	return false
}

func findPackages(dir string) ToolStatus {
	t := ToolStatus{Name: "packages", State: "ok", Path: filepath.Join(dir, "node_modules")}
	for name, version := range pinnedPackages() {
		var p struct{ Version string }
		if err := readJSON(filepath.Join(t.Path, filepath.FromSlash(name), "package.json"), &p); err != nil {
			t.State, t.Note = "missing", "Playwright, Lighthouse và axe chưa được cài"
			return t
		}
		if p.Version != version {
			t.State, t.Note = "old", fmt.Sprintf("%s là %s, cần %s", name, p.Version, version)
			return t
		}
	}
	t.Version = "playwright " + pinnedPackages()["@playwright/test"] + ", lighthouse " + pinnedPackages()["lighthouse"]
	return t
}

// findBrowser prefers the browser the pinned Playwright was built for.
func findBrowser(ctx context.Context, dir string, node, packages ToolStatus) ToolStatus {
	t := ToolStatus{Name: "browser", State: "missing", Note: "không thấy Chromium hay Google Chrome"}
	if node.State == "ok" && packages.State == "ok" {
		for _, env := range [][]string{{"PLAYWRIGHT_BROWSERS_PATH=" + filepath.Join(dir, "browsers")}, nil} {
			out, err := toolOutput(ctx, env, node.Path, "--input-type=commonjs", "-e",
				`process.stdout.write(require(process.argv[1]).chromium.executablePath())`, filepath.Join(packages.Path, "playwright-core"))
			if err != nil {
				continue
			}
			if _, err := os.Stat(out); err == nil {
				return ToolStatus{Name: "browser", State: "ok", Version: "chromium", Path: out}
			}
		}
	}
	places := []string{"google-chrome", "google-chrome-stable", "chromium", "chromium-browser", "chrome"}
	switch runtime.GOOS {
	case "darwin":
		places = append(places, "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome")
	case "windows":
		places = append(places, filepath.Join(os.Getenv("ProgramFiles"), `Google\Chrome\Application\chrome.exe`))
	}
	for _, p := range places {
		if file, err := exec.LookPath(p); err == nil {
			return ToolStatus{Name: "browser", State: "ok", Version: "chrome", Path: file, Note: "dùng trình duyệt có sẵn trên máy"}
		}
	}
	return t
}

var javaVersion = regexp.MustCompile(`version "(\d+)(?:\.(\d+))?`)

func findJava(ctx context.Context) ToolStatus {
	t := ToolStatus{Name: "java", State: "missing", Note: fmt.Sprintf("JMeter cần Java từ %d; hãy cài JRE", oldestJava)}
	file := ""
	if home := os.Getenv("JAVA_HOME"); home != "" {
		file, _ = exec.LookPath(filepath.Join(home, "bin", "java"))
	}
	if file == "" {
		var err error
		if file, err = exec.LookPath("java"); err != nil {
			return t
		}
	}
	out, err := toolOutput(ctx, nil, file, "-version")
	m := javaVersion.FindStringSubmatch(out)
	if err != nil || m == nil {
		return t
	}
	major, _ := strconv.Atoi(m[1])
	if major == 1 { // "1.8"
		major, _ = strconv.Atoi(m[2])
	}
	t.Path, t.Version, t.State = file, strconv.Itoa(major), "old"
	if major >= oldestJava {
		t.State, t.Note = "ok", ""
	}
	return t
}

func findJMeter(dir string) ToolStatus {
	name := "jmeter"
	if runtime.GOOS == "windows" {
		name = "jmeter.bat"
	}
	file := filepath.Join(dir, strings.TrimSuffix(jmeterArchive, ".tgz"), "bin", name)
	if _, err := os.Stat(file); err != nil {
		return ToolStatus{Name: "jmeter", State: "missing", Note: "Apache JMeter chưa được cài"}
	}
	return ToolStatus{Name: "jmeter", State: "ok", Version: jmeterVersion, Path: file}
}

// installTools installs what is missing. A part that fails is a warning, because the other
// tests can still run.
func installTools(ctx context.Context, dir, from string) []string {
	var warn []string
	try := func(what string, err error) {
		if err != nil {
			warn = append(warn, fmt.Sprintf("không cài được %s: %v", what, err))
		}
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return []string{err.Error()}
	}
	if from != "" {
		for _, name := range []string{"node_modules", "browsers", jmeterArchive} {
			src := filepath.Join(from, name)
			if _, err := os.Stat(src); err != nil {
				continue
			}
			if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
				try(name, copyAll(src, filepath.Join(dir, name)))
			}
		}
	}
	if findPackages(dir).State != "ok" {
		if from != "" {
			try("Playwright và Lighthouse", errors.New("thư mục nguồn không có node_modules đúng phiên bản"))
		} else {
			try("Playwright và Lighthouse", installPackages(ctx, dir))
		}
	}
	node, packages := findNode(ctx), findPackages(dir)
	if b := findBrowser(ctx, dir, node, packages); b.Version != "chromium" && from == "" && node.State == "ok" && packages.State == "ok" {
		// Chrome on the machine is good enough when the download fails.
		try("Chromium", install(ctx, dir, []string{"PLAYWRIGHT_BROWSERS_PATH=" + filepath.Join(dir, "browsers")}, node.Path, filepath.Join(packages.Path, "@playwright", "test", "cli.js"), "install", "--no-shell", "chromium"))
	}
	if findJMeter(dir).State != "ok" {
		try("JMeter", installJMeter(ctx, dir, from != ""))
	}
	return warn
}

func installPackages(ctx context.Context, dir string) error {
	npm, err := exec.LookPath("npm")
	if err != nil {
		return errors.New("máy chưa có npm")
	}
	for _, name := range []string{"package.json", "package-lock.json"} {
		raw, err := toolFiles.ReadFile("tools/" + name)
		if err != nil {
			return err
		}
		if err := writeFile(filepath.Join(dir, name), raw); err != nil {
			return err
		}
	}
	return install(ctx, dir, nil, npm, "ci", "--ignore-scripts", "--no-audit", "--no-fund")
}

func install(ctx context.Context, dir string, env []string, name string, args ...string) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	cmd := exec.Command(name, args...)
	cmd.Dir, cmd.Env = dir, append(os.Environ(), env...)
	if raw, err := processtree.CombinedOutput(ctx, cmd, waitDelay); err != nil {
		return fmt.Errorf("%w: %s", err, clip(strings.TrimSpace(string(raw)), 400))
	}
	return nil
}

func installJMeter(ctx context.Context, dir string, offline bool) error {
	archive := filepath.Join(dir, jmeterArchive)
	if _, err := os.Stat(archive); err != nil {
		if offline {
			return fmt.Errorf("thư mục nguồn không có %s", jmeterArchive)
		}
		if err := download(ctx, jmeterURL, archive); err != nil {
			return err
		}
	}
	raw, err := os.ReadFile(archive)
	if err != nil {
		return err
	}
	if sum := sha512.Sum512(raw); hex.EncodeToString(sum[:]) != jmeterSum {
		return errors.Join(errors.New("mã băm của tệp tải về không đúng, đã xóa tệp"), os.Remove(archive))
	}
	// Unpacked beside its place, so that a broken unpacking is not taken for an installation.
	tmp, err := os.MkdirTemp(dir, "jmeter-*.part")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	if err := unpack(archive, tmp); err != nil {
		return err
	}
	name := strings.TrimSuffix(jmeterArchive, ".tgz")
	return os.Rename(filepath.Join(tmp, name), filepath.Join(dir, name))
}

func download(ctx context.Context, url, file string) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%s answered %s", url, resp.Status)
	}
	f, err := os.Create(file + ".part")
	if err != nil {
		return err
	}
	_, err = io.Copy(f, io.LimitReader(resp.Body, 500<<20))
	if err = errors.Join(err, f.Close()); err != nil {
		return err
	}
	return os.Rename(file+".part", file)
}

func unpack(archive, dir string) error {
	f, err := os.Open(archive)
	if err != nil {
		return err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	for tr := tar.NewReader(gz); ; {
		h, err := tr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		if !filepath.IsLocal(filepath.FromSlash(h.Name)) {
			return fmt.Errorf("refusing entry %q", h.Name)
		}
		if h.Typeflag != tar.TypeReg {
			continue
		}
		dst := filepath.Join(dir, filepath.FromSlash(h.Name))
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return err
		}
		out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, fs.FileMode(h.Mode)&0o755|0o600)
		if err != nil {
			return err
		}
		_, err = io.Copy(out, tr)
		if err = errors.Join(err, out.Close()); err != nil {
			return err
		}
	}
}

// copyAll copies a file or a folder with its links and permissions, as node_modules needs.
func copyAll(src, dst string) error {
	return filepath.WalkDir(src, func(p string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		to := filepath.Join(dst, rel)
		switch {
		case e.IsDir():
			return os.MkdirAll(to, 0o755)
		case e.Type()&fs.ModeSymlink != 0:
			link, err := os.Readlink(p)
			if err != nil {
				return err
			}
			return os.Symlink(link, to)
		case !e.Type().IsRegular():
			return nil
		}
		st, err := e.Info()
		if err != nil {
			return err
		}
		in, err := os.Open(p)
		if err != nil {
			return err
		}
		defer in.Close()
		out, err := os.OpenFile(to, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, st.Mode().Perm())
		if err != nil {
			return err
		}
		_, err = io.Copy(out, in)
		return errors.Join(err, out.Close())
	})
}

// scripts writes the scripts of this version of the CLI below the installed packages, where
// Node finds them, and returns their folder.
func scripts(dir string) (string, error) {
	files := map[string][]byte{}
	h := sha256.New()
	err := fs.WalkDir(toolFiles, "tools", func(p string, e fs.DirEntry, err error) error {
		if err != nil || e.IsDir() || !strings.HasSuffix(p, ".mjs") {
			return err
		}
		raw, err := toolFiles.ReadFile(p)
		files[path.Base(p)] = raw
		fmt.Fprintf(h, "%s\x00%s\x00", p, raw)
		return err
	})
	if err != nil {
		return "", err
	}
	out := filepath.Join(dir, "scripts", hex.EncodeToString(h.Sum(nil))[:12])
	for name, raw := range files {
		file := filepath.Join(out, name)
		if old, err := os.ReadFile(file); err == nil && string(old) == string(raw) {
			continue
		}
		if err := writeFile(file, raw); err != nil {
			return "", err
		}
	}
	return out, nil
}
