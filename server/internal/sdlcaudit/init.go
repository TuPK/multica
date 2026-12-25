package sdlcaudit

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"io/fs"
	"maps"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/pelletier/go-toml/v2"
)

type InitOptions struct {
	Dir         string
	ProfilePath string
	DossierPath string
	PreviousDir string            // holds the previous ket-qua.json
	Forms       []string          // new or changed forms of the organisation: folders, files or zip files
	Packs       []string          // archives of approved packs, newest first
	PacksLost   bool              // the approved packs could not be read
	Repos       map[string]string // name -> path
	Snapshot    string            // the manifest of the read-only copy the sources are in
	RunID       string            // empty: a new one
	Now         time.Time
}

// ProfileFile is the name of the audit profile at the root of a dossier.
const ProfileFile = "audit-profile.yaml"

var dossierFolders = []string{"dossier", "ho-so", "hoso", "documents", "tai-lieu", "docs", "doc"}

// InitRun starts an audit: it pins the versions, exports them, reads the dossier and records
// every default it applied. A reason to stop is in State.Stop and is not an error.
func InitRun(o InitOptions) (*Run, error) {
	if o.Now.IsZero() {
		o.Now = time.Now()
	}
	if _, err := os.Stat(filepath.Join(o.Dir, stateFile)); err == nil {
		return nil, fmt.Errorf("%s already holds an audit", o.Dir)
	}
	if err := os.MkdirAll(o.Dir, 0o755); err != nil {
		return nil, err
	}
	if o.RunID == "" {
		b := make([]byte, 3)
		if _, err := rand.Read(b); err != nil {
			return nil, err
		}
		o.RunID = "AUD-" + o.Now.Format("20060102") + "-" + hex.EncodeToString(b)
	}
	sum := sha256.Sum256([]byte(o.RunID))
	r := &Run{Dir: o.Dir, State: State{Version: 1, RunID: o.RunID, Seed: int64(binary.BigEndian.Uint64(sum[:8]) >> 1), Date: o.Now.Format("2006-01-02"), Assumptions: []string{}, Sources: []Source{}, Round: 1}}

	base, err := r.loadProfile(&o)
	if err != nil {
		return nil, err
	}
	p := &r.State.Profile
	unreachable := r.findSources(&o, base)
	dossier := r.findDossier(o, base)

	if err := r.pinCriteria(o, base); err != nil {
		return nil, err
	}
	if p.DataPolicy.ExternalModels == "denied" {
		r.State.Stop = StopModelsDenied
		return r, r.Save()
	}
	if p.DataPolicy.ExternalModels == "" {
		r.assume("data_policy", "việc thành viên gắn nguồn và giao issue được coi là cho phép gửi nội dung tới mô hình")
	}

	docs, err := r.readDossier(dossier, base)
	if err != nil {
		return nil, err
	}
	if err := r.pinSources(o, docs); err != nil {
		return nil, err
	}
	r.snapshotLimits(o.Snapshot)
	// A dossier kept in git is audited at the pinned version, like the code.
	if tree := r.dossierIn("target", dossier); tree != "" {
		if docs, err = r.readDossier(tree, base); err != nil {
			return nil, err
		}
	}
	if len(docs) == 0 && len(r.State.Sources) == 0 {
		if r.State.Pack != nil && len(o.Forms) > 0 && !unreachable {
			r.State.Pack.Only = true
			return r, r.Save()
		}
		r.State.Stop = StopNoInput
		if unreachable {
			r.State.Stop = StopUnreachable
		}
		return r, r.Save()
	}
	old, err := r.readBaselineDossier(dossier, base)
	if err != nil {
		return nil, err
	}
	if err := r.storeDossier(docs, old); err != nil {
		return nil, err
	}
	if err := r.copyInputs(dossier, base); err != nil {
		return nil, err
	}
	r.findEnvironment()
	r.scopeDefaults()
	if err := r.inherit(o.PreviousDir); err != nil {
		return nil, err
	}
	return r, r.Save()
}

// PreviousRun returns the issue of the previous audit that the profile names, before a run exists.
func PreviousRun(o InitOptions) (string, error) {
	r := &Run{}
	_, err := r.loadProfile(&o)
	return r.State.Profile.History.PreviousRun, err
}

// PackName returns the name of the form pack the profile asks for.
func PackName(o InitOptions) string {
	r := &Run{}
	_, _ = r.loadProfile(&o) // InitRun reports a broken profile
	return r.State.Profile.Criteria.pack()
}

// loadProfile returns the folder that relative paths of the profile start from.
func (r *Run) loadProfile(o *InitOptions) (string, error) {
	file := o.ProfilePath
	if file == "" {
		var places []string
		if o.DossierPath != "" {
			places = append(places, o.DossierPath)
		}
		for _, name := range slices.Sorted(maps.Keys(o.Repos)) {
			places = append(places, o.Repos[name])
			for _, f := range dossierFolders {
				places = append(places, filepath.Join(o.Repos[name], f))
			}
		}
		for _, place := range places {
			if st, err := os.Stat(filepath.Join(place, ProfileFile)); err == nil && st.Mode().IsRegular() {
				file = filepath.Join(place, ProfileFile)
				break
			}
		}
	}
	if file == "" {
		r.assume("profile", "không có %s, mọi thông số lấy theo mặc định", ProfileFile)
		return o.DossierPath, nil
	}
	raw, err := os.ReadFile(file)
	if err != nil {
		return "", err
	}
	r.State.Profile, err = ParseProfile(raw)
	if o.ProfilePath != "" && o.DossierPath != "" {
		return o.DossierPath, err // a profile attached to the request sits apart from what it describes
	}
	return filepath.Dir(file), err
}

func resolvePath(base, path string) string {
	if path == "" || filepath.IsAbs(path) || base == "" {
		return path
	}
	return filepath.Join(base, path)
}

// findSources fills o.Repos from source.repo when no path was given. It reports whether a
// declared repository could not be reached.
func (r *Run) findSources(o *InitOptions, base string) (unreachable bool) {
	repo := r.State.Profile.Source.Repo
	if len(o.Repos) > 0 || repo == "" {
		return false
	}
	name := strings.TrimSuffix(filepath.Base(strings.TrimSuffix(repo, "/")), ".git")
	if local := resolvePath(base, repo); isGit(local) {
		o.Repos = map[string]string{name: local}
		return false
	}
	dst := r.path("clone", name)
	if strings.HasPrefix(repo, "-") {
		return true
	}
	if _, err := git(".", nil, "clone", "--quiet", "--no-checkout", "--", repo, dst); err != nil {
		r.assume("source.repo", "không truy cập được kho mã khai trong hồ sơ, các tiêu chí về mã không được xét")
		return true
	}
	o.Repos = map[string]string{name: dst}
	return false
}

func (r *Run) findDossier(o InitOptions, base string) string {
	if p := resolvePath(base, r.State.Profile.Documents.Path); p != "" {
		if _, err := os.Stat(p); err == nil || o.DossierPath == "" {
			return p
		}
	}
	if o.DossierPath != "" {
		return o.DossierPath
	}
	for _, name := range slices.Sorted(maps.Keys(o.Repos)) {
		for _, f := range dossierFolders {
			dir := filepath.Join(o.Repos[name], f)
			if st, err := os.Stat(dir); err == nil && st.IsDir() {
				r.assume("documents.path", "hồ sơ lấy từ thư mục %s của nguồn %s", f, name)
				return dir
			}
		}
	}
	for _, name := range slices.Sorted(maps.Keys(o.Repos)) {
		if isGit(o.Repos[name]) {
			r.assume("documents.path", "không thấy thư mục hồ sơ, mọi tài liệu trong nguồn %s được coi là hồ sơ", name)
			return o.Repos[name]
		}
	}
	return ""
}

func (r *Run) pinCriteria(o InitOptions, base string) error {
	if o.PacksLost {
		r.assume("criteria", "không tải được gói biểu mẫu đã duyệt gần nhất nên không dùng tới nó")
	}
	folder := ""
	if p := r.State.Profile.Criteria.Path; p != "" {
		dir := resolvePath(base, p)
		if _, err := os.Stat(dir); err != nil {
			r.assume("criteria.path", "không đọc được thư mục biểu mẫu đã khai")
		} else if !isPack(dir) {
			folder = dir
		} else if len(o.Forms) == 0 {
			if _, err := copyTree(dir, r.path("pack")); err != nil {
				return err
			}
			o.Packs = nil
		}
	}
	if len(o.Forms) > 0 || folder != "" || len(o.Packs) > 0 {
		if err := r.pinForms(o, folder); err != nil {
			return err
		}
	}
	if err := r.loadCriteria(); err != nil {
		return err
	}
	r.State.Provisional = r.Criteria.Provisional
	if r.Criteria.Provisional {
		r.assume("criteria", "dùng bộ tiêu chí mặc định cho phần mà tổ chức chưa có biểu mẫu, kết luận là tạm tính")
	}
	return nil
}

// isPack tells a prepared pack from a folder of the organisation's original files.
func isPack(dir string) bool {
	for _, f := range []string{"criteria.yaml", "documents.yaml", "items.yaml", "thresholds.yaml", "forms.yaml"} {
		if _, err := os.Stat(filepath.Join(dir, f)); err == nil {
			return true
		}
	}
	return false
}

func (r *Run) readDossier(dir, base string) ([]Document, error) {
	if dir == "" {
		return nil, nil
	}
	if st, err := os.Stat(dir); err != nil || !st.IsDir() {
		r.assume("documents.path", "không đọc được thư mục hồ sơ đã khai")
		return nil, nil
	}
	d := r.State.Profile.Documents
	skip := []string{r.Dir, filepath.Join(dir, "node_modules")}
	for _, p := range []string{d.EvidencePath, d.BaselinePath, r.State.Profile.Criteria.Path, r.State.Profile.Load.BaselineResults, r.State.Profile.Environment.TestData} {
		if p != "" {
			// The same relative place inside an exported tree holds the same thing.
			skip = append(skip, resolvePath(base, p), filepath.Join(dir, p))
		}
	}
	return ReadDossier(dir, skip...)
}

// snapshotLimits records what the read-only copy lacks. The copy is clean, so without this
// the report would not say that the original had more.
func (r *Run) snapshotLimits(manifest string) {
	var m SnapshotManifest
	if manifest == "" || readJSON(manifest, &m) != nil {
		return
	}
	names := func(list []string) string {
		text := strings.Join(list[:min(10, len(list))], ", ")
		if len(list) > 10 {
			text += ", …"
		}
		return text
	}
	if n := len(m.Uncommitted); n > 0 {
		r.assume("source.uncommitted", "%d tệp chưa commit trong thư mục dự án không được kiểm định: %s", n, names(m.Uncommitted))
	}
	if n := len(m.Unreadable); n > 0 {
		r.assume("source.unreadable", "%d mục trong thư mục dự án không chép được nên không được kiểm định: %s", n, names(m.Unreadable))
	}
}

// pinSources resolves the refs, exports the trees and works out the change level.
func (r *Run) pinSources(o InitOptions, docs []Document) error {
	spec := r.State.Profile.Source
	stated, _ := Classify(docs, r.Criteria.Documents)
	dossierVersion := commonVersion(stated)
	for _, name := range slices.Sorted(maps.Keys(o.Repos)) {
		path, err := filepath.Abs(o.Repos[name])
		if err != nil {
			return err
		}
		if st, err := os.Stat(path); err != nil || !st.IsDir() {
			r.assume("source."+name, "không đọc được nguồn %s", name)
			continue
		}
		s := Source{Name: name, Path: path}
		if !isGit(path) {
			if s.TargetSHA, err = copyTree(path, r.SourceDir(name, "target")); err != nil {
				return err
			}
			r.assume("source."+name, "nguồn %s không có git, chỉ xét nội dung hiện có và không so được với bản cũ", name)
			r.State.Sources = append(r.State.Sources, s)
			continue
		}
		s.Dirty = changedPaths(path)
		sha, ok := resolve(path, spec.TargetRef)
		label := spec.TargetRef
		if !ok {
			branch := defaultBranch(path)
			if sha, ok = resolve(path, branch); !ok {
				r.assume("source."+name, "nguồn %s chưa có commit nào", name)
				continue
			}
			label, _ = git(path, nil, "describe", "--tags", "--exact-match", sha)
			why := "không khai target_ref"
			if spec.TargetRef != "" {
				why = "nguồn " + name + " không có " + spec.TargetRef
			}
			r.assume("source.target_ref", "%s, kiểm định commit mới nhất %s của %s", why, sha[:12], branch)
		}
		s.TargetSHA = sha
		if r.State.TargetVersion == "" && versionParts(label) != nil {
			r.State.TargetVersion = label
		}
		if len(s.Dirty) > 0 {
			r.assume("source."+name, "%d tệp chưa commit trong nguồn %s không được kiểm định", len(s.Dirty), name)
		}
		if err := exportTree(path, sha, r.SourceDir(name, "target")); err != nil {
			return err
		}
		old, ok := resolve(path, spec.BaselineRef)
		label = spec.BaselineRef
		if !ok && spec.BaselineRef == "" && dossierVersion != "" {
			if old, ok = resolve(path, dossierVersion); ok && old != sha {
				label = dossierVersion
				r.assume("source.baseline_ref", "không khai baseline_ref, lấy phiên bản %s ghi trong hồ sơ", dossierVersion)
			}
		}
		if ok && old != sha {
			s.BaselineSHA = old
			if r.State.BaselineVersion == "" && versionParts(label) != nil {
				r.State.BaselineVersion = label
			}
			if err := exportTree(path, old, r.SourceDir(name, "baseline")); err != nil {
				return err
			}
		} else {
			r.assume("source.baseline_ref", "nguồn %s không có phiên bản cũ để so, các tiêu chí về thay đổi không được xét", name)
		}
		r.State.Sources = append(r.State.Sources, s)
	}
	if r.State.TargetVersion == "" {
		r.State.TargetVersion = dossierVersion
	}
	r.State.ChangeLevel = ChangeLevel(r.State.BaselineVersion, r.State.TargetVersion)
	return nil
}

// commonVersion is the version most documents state.
func commonVersion(docs []Document) string {
	count := map[string]int{}
	best := ""
	for _, d := range docs {
		if d.Type == "" || d.Unreadable != "" {
			continue
		}
		if v := Facts(d).Version; versionParts(v) != nil {
			count[v]++
			if count[v] > count[best] || count[v] == count[best] && v < best {
				best = v
			}
		}
	}
	return best
}

// dossierIn returns the dossier's folder inside an exported tree, or "" when the dossier
// is not part of a source at that version.
func (r *Run) dossierIn(which, dossier string) string {
	if dossier == "" {
		return ""
	}
	abs, err := filepath.Abs(dossier)
	if err != nil {
		return ""
	}
	for _, s := range r.State.Sources {
		if strings.HasPrefix(s.TargetSHA, "dir:") {
			continue
		}
		rel, err := filepath.Rel(s.Path, abs)
		if err != nil || rel == ".." || strings.HasPrefix(rel, "../") {
			continue
		}
		dir := filepath.Join(r.SourceDir(s.Name, which), rel)
		if st, err := os.Stat(dir); err == nil && st.IsDir() {
			return dir
		}
	}
	return ""
}

func (r *Run) readBaselineDossier(dossier, base string) ([]Document, error) {
	dir := resolvePath(base, r.State.Profile.Documents.BaselinePath)
	if dir == "" {
		dir = r.dossierIn("baseline", dossier)
	}
	if dir == "" {
		r.assume("documents.baseline_path", "không có bộ hồ sơ cũ, phần so thay đổi của tài liệu không được xét")
		return nil, nil
	}
	return r.readDossier(dir, base)
}

func (r *Run) storeDossier(docs, old []Document) error {
	docs, report := Classify(docs, r.Criteria.Documents)
	old, _ = Classify(old, r.Criteria.Documents)
	r.State.Profile.Product = r.product(report)
	if err := r.writeDocuments("docs", docs); err != nil {
		return err
	}
	if len(old) > 0 {
		if err := r.writeDocuments("docs-baseline", old); err != nil {
			return err
		}
	}
	return writeJSON(r.path("dossier.json"), r.dossier(docs, old, report))
}

// Ingest classifies the stored documents again, for example after a new form pack.
func (r *Run) Ingest() (Dossier, error) {
	docs, err := r.Documents()
	if err != nil {
		return Dossier{}, err
	}
	old, err := r.BaselineDocuments()
	if err != nil {
		return Dossier{}, err
	}
	for i := range docs {
		docs[i].Type = ""
	}
	for i := range old {
		old[i].Type = ""
	}
	if err := r.storeDossier(docs, old); err != nil {
		return Dossier{}, err
	}
	return r.Dossier()
}

func (r *Run) product(report DocReport) Product {
	p := r.State.Profile.Product
	for _, path := range slices.Sorted(maps.Keys(report.Facts)) {
		f := report.Facts[path]
		if p.Name == "" && f.Name != "" {
			p.Name = f.Name
			r.assume("product.name", "tên sản phẩm lấy từ %s", path)
		}
		if p.Code == "" && f.Code != "" {
			p.Code = f.Code
			r.assume("product.code", "mã sản phẩm lấy từ %s", path)
		}
	}
	if p.System == "" {
		p.System = p.Name
		r.assume("product.system", "không khai hệ thống, kết luận áp cho %q", p.Name)
	}
	if p.Site == "" {
		p.Site = "test"
	}
	return p
}

// scriptFiles are test and load scripts a dossier hands in. Agents review them; nothing
// runs them without the check commands.
var scriptFiles = []string{".jmx", ".js", ".ts", ".mjs", ".py", ".robot", ".feature", ".postman_collection"}

const maxInputBytes = 200 << 20

// copyInputs brings what later tasks read besides documents into the run, because those
// tasks may run on another machine.
func (r *Run) copyInputs(dossier, base string) error {
	p := r.State.Profile
	for name, from := range map[string]string{"evidence": p.Documents.EvidencePath, "perf-baseline": p.Load.BaselineResults, "test-data": p.Environment.TestData, "prior-issues": p.History.PriorIssues} {
		if from == "" {
			continue
		}
		src := resolvePath(base, from)
		st, err := os.Stat(src)
		switch {
		case err != nil:
			r.assume("inputs."+name, "không đọc được %s đã khai trong hồ sơ", from)
		case !st.IsDir():
			_, err = copyFile(src, r.path("inputs", name, filepath.Base(src)))
		case treeBytes(src) > maxInputBytes:
			r.assume("inputs."+name, "%s lớn hơn 200 MiB nên không được đọc", from)
		default:
			_, err = copyTree(src, r.path("inputs", name))
		}
		if err != nil && st != nil {
			return err
		}
	}
	if dossier == "" || r.dossierIn("target", dossier) != "" {
		return nil // scripts in a source are already in its tree
	}
	return filepath.WalkDir(dossier, func(f string, e fs.DirEntry, err error) error {
		if err != nil || e.IsDir() && e.Name() == "node_modules" {
			return filepath.SkipDir
		}
		if !e.Type().IsRegular() || !hasExt(f, scriptFiles...) {
			return nil
		}
		rel, err := filepath.Rel(dossier, f)
		if err != nil {
			return err
		}
		_, err = copyFile(f, r.path("inputs", "scripts", rel))
		return err
	})
}

func treeBytes(dir string) int64 {
	var n int64
	_ = filepath.WalkDir(dir, func(_ string, e fs.DirEntry, err error) error {
		if err == nil && e.Type().IsRegular() {
			if i, err := e.Info(); err == nil {
				n += i.Size()
			}
		}
		return nil
	})
	return n
}

// findEnvironment reads .delegora/environments.toml when the profile names no address.
func (r *Run) findEnvironment() {
	env := &r.State.Profile.Environment
	if env.BaseURL == "" {
		for _, s := range r.State.Sources {
			raw, err := os.ReadFile(filepath.Join(r.SourceDir(s.Name, "target"), ".delegora", "environments.toml"))
			if err != nil {
				continue
			}
			var file struct {
				Environments map[string]struct {
					URL string `toml:"url"`
				} `toml:"environments"`
			}
			if toml.Unmarshal(raw, &file) != nil {
				continue
			}
			for _, name := range slices.Sorted(maps.Keys(file.Environments)) {
				u := file.Environments[name].URL
				if u == "" {
					continue
				}
				if strings.Contains(u, "$") {
					r.assume("environment", "nguồn %s có môi trường %q, chạy được bằng `delegora env start %s`", s.Name, name, name)
					continue
				}
				env.BaseURL = u
				r.assume("environment", "không khai môi trường, dùng %q của nguồn %s", name, s.Name)
				break
			}
			if env.BaseURL != "" {
				break
			}
		}
	}
	if env.BaseURL == "" {
		r.assume("environment", "chưa có địa chỉ môi trường kiểm thử, các ca chạy thật sẽ ghi NOT_RUN")
		return
	}
	if len(env.AllowedHosts) == 0 {
		if u, err := url.Parse(env.BaseURL); err == nil && u.Host != "" {
			env.AllowedHosts = []string{u.Host}
			r.assume("environment.allowed_hosts", "chỉ được gọi tới %s", u.Host)
		}
	}
}

func (r *Run) scopeDefaults() {
	p := &r.State.Profile
	if p.Scope == nil {
		p.Scope = map[string]string{}
	}
	for _, d := range [][3]string{
		{"deployment", "shared", "không khai hình thức triển khai, coi là dùng chung (shared)"},
		{"supplier", "in_house", "không khai nguồn cung cấp, coi là tự phát triển (in_house)"},
		{"core", "false", "không khai có phải hệ thống lõi hay không, coi là không"},
	} {
		if _, ok := p.Scope[d[0]]; !ok {
			p.Scope[d[0]] = d[1]
			r.assume("scope."+d[0], "%s", d[2])
		}
	}
	if _, ok := p.Scope["security_level"]; !ok {
		r.assume("scope.security_level", "không khai cấp độ an toàn, các hạng mục phụ thuộc cấp độ không được xét")
	}
}
