package sdlcaudit

import (
	"bytes"
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Reasons to refuse a file. The audit item then stays NOT_ASSESSED and does not fail.
const (
	refusedSystem  = "other_system"
	refusedMajor   = "other_major_version"
	refusedOld     = "too_old"
	refusedText    = "unreadable"
	refusedUnknown = "unknown_format"
)

const (
	evidenceFile     = "evidence.json"
	evidenceManifest = "evidence.yaml"
)

// Manifest is evidence.yaml: what the project says about the files it hands in.
type Manifest struct {
	Version int            `json:"version" yaml:"version"`
	Files   []ManifestFile `json:"files" yaml:"files"`
}

type ManifestFile struct {
	File       string             `json:"file" yaml:"file"`
	Kind       string             `json:"kind" yaml:"kind"`
	System     string             `json:"system" yaml:"system"`
	Version    string             `json:"version" yaml:"version"`
	Date       string             `json:"date" yaml:"date"`
	By         string             `json:"by" yaml:"by"`
	Metrics    map[string]float64 `json:"metrics" yaml:"metrics"`
	Quotes     map[string]string  `json:"quotes" yaml:"quotes"` // the words of the file that state a metric
	Weaknesses []Weakness         `json:"weaknesses" yaml:"weaknesses"`
}

// contents is what a file that a tool wrote says.
type contents struct {
	kind    string
	version string
	metrics []Metric
	bad     []Mismatch
	results bool // test results, which become a run
}

// ImportEvidence reads the files of dir, or those that came with the audit, and stores what
// they prove. It starts from nothing each time. manifest replaces dir/evidence.yaml.
func (r *Run) ImportEvidence(dir, manifest string) (EvidenceReport, error) {
	rep := EvidenceReport{Accepted: []EvidenceFile{}, Refused: []RefusedEvidence{}, Mismatches: []Mismatch{}}
	if dir == "" {
		dir = r.path("inputs", "evidence")
	}
	files, err := evidenceFiles(dir)
	if err != nil {
		return rep, err
	}
	var m Manifest
	if raw, err := os.ReadFile(cmp.Or(manifest, filepath.Join(dir, evidenceManifest))); err == nil {
		if err := ParseYAML(raw, &m); err != nil {
			return rep, fmt.Errorf("%s: %w", evidenceManifest, err)
		}
	} else if manifest != "" || !errors.Is(err, fs.ErrNotExist) {
		return rep, err
	}
	for _, d := range m.Files {
		if !filepath.IsLocal(filepath.FromSlash(d.File)) {
			return rep, fmt.Errorf("%s: file %q must be beside it", evidenceManifest, d.File)
		}
		if !slices.Contains(files, d.File) {
			rep.Refused = append(rep.Refused, RefusedEvidence{d.File, refusedText})
		}
	}
	old, err := filepath.Glob(r.path("metrics-" + slug("evidence:") + "*.jsonl"))
	if err != nil {
		return rep, err
	}
	for _, f := range old {
		if err := os.Remove(f); err != nil {
			return rep, err
		}
	}
	sort, err := seriesLast(dir, files) // a load test among the files gives the time that counts
	if err != nil {
		return rep, err
	}
	for _, name := range sort {
		windows, err := r.loadWindows()
		if err != nil {
			return rep, err
		}
		d := ManifestFile{File: name}
		declared := slices.IndexFunc(m.Files, func(d ManifestFile) bool { return d.File == name })
		if declared >= 0 {
			d = m.Files[declared]
		}
		raw, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(name)))
		if err != nil {
			return rep, err
		}
		got, err := readEvidence(raw, windows)
		if err != nil {
			rep.Refused = append(rep.Refused, RefusedEvidence{name, refusedText})
			continue
		}
		if got.kind == "" && declared < 0 {
			rep.Refused = append(rep.Refused, RefusedEvidence{name, refusedUnknown})
			continue
		}
		d.Version = cmp.Or(d.Version, got.version)
		if why := r.refuseEvidence(d); why != "" {
			rep.Refused = append(rep.Refused, RefusedEvidence{name, why})
			continue
		}
		if got.results {
			if err := r.importOnce(filepath.Join(dir, filepath.FromSlash(name)), fileSum(raw)); err != nil {
				return rep, err
			}
		}
		stated, bad, err := declaredMetrics(d, filepath.Join(dir, filepath.FromSlash(name)), got.metrics)
		if err != nil {
			return rep, err
		}
		if bad == nil && stated == nil && got.kind == "" && len(d.Metrics) > 0 {
			rep.Refused = append(rep.Refused, RefusedEvidence{name, refusedText})
			continue
		}
		for _, b := range append(got.bad, bad...) {
			b.File = name
			rep.Mismatches = append(rep.Mismatches, b)
		}
		at := time.Now().UTC()
		if day, err := time.Parse(time.DateOnly, d.Date); err == nil {
			at = day
		} else if today, err := time.Parse(time.DateOnly, r.State.Date); err == nil {
			at = today
		}
		list := append(got.metrics, stated...)
		for i := range list {
			list[i].Source, list[i].At = "evidence:"+name, at
		}
		e := EvidenceFile{File: name, SHA256: fileSum(raw), Kind: cmp.Or(d.Kind, got.kind), System: d.System, Version: d.Version, Date: d.Date, By: d.By, Weaknesses: d.Weaknesses}
		if e.System == "" {
			e.System = r.State.Profile.Product.System
			rep.Assumptions = append(rep.Assumptions, fmt.Sprintf("%s không ghi hệ thống, được coi là của %s", name, cmp.Or(e.System, r.State.Profile.Product.Name)))
		}
		if e.Version == "" {
			rep.Assumptions = append(rep.Assumptions, fmt.Sprintf("%s không ghi phiên bản, được coi là của phiên bản đang kiểm định", name))
		}
		if e.Date == "" && e.Kind != "series" {
			rep.Assumptions = append(rep.Assumptions, fmt.Sprintf("%s không ghi ngày, được coi là còn hiệu lực", name))
		}
		e.Items = r.itemsProvenBy(e.Kind, list)
		rep.Accepted = append(rep.Accepted, e)
		rep.Metrics += len(list)
		if len(list) > 0 {
			if err := r.writeMetrics("evidence:"+name, list); err != nil {
				return rep, err
			}
		}
	}
	return rep, writeJSON(r.path(evidenceFile), rep)
}

func fileSum(raw []byte) string {
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func seriesLast(dir string, files []string) ([]string, error) {
	var first, last []string
	for _, name := range files {
		raw, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(name)))
		if err != nil {
			return nil, err
		}
		if line, _, _ := bytes.Cut(bytes.TrimPrefix(raw, []byte("\ufeff")), []byte("\n")); seriesHead.Match(line) {
			last = append(last, name)
		} else {
			first = append(first, name)
		}
	}
	return append(first, last...), nil
}

func evidenceFiles(dir string) ([]string, error) {
	out := []string{}
	err := filepath.WalkDir(dir, func(p string, e fs.DirEntry, err error) error {
		if errors.Is(err, fs.ErrNotExist) && p == dir {
			return nil
		}
		if err != nil {
			return err
		}
		if p != dir && strings.HasPrefix(e.Name(), ".") {
			if e.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if !e.Type().IsRegular() || strings.EqualFold(e.Name(), evidenceManifest) {
			return nil
		}
		rel, err := filepath.Rel(dir, p)
		out = append(out, filepath.ToSlash(rel))
		return err
	})
	return out, err
}

// readEvidence recognises a file by what is in it. A file without a known format gives
// empty contents; an error means that a known format is broken.
func readEvidence(raw []byte, windows []window) (contents, error) {
	text := bytes.TrimPrefix(bytes.TrimSpace(raw), []byte("\ufeff"))
	head := text[:min(len(text), 4000)]
	line, _, _ := bytes.Cut(head, []byte("\n"))
	switch {
	case bytes.HasPrefix(text, []byte("{")) && bytes.Contains(text, []byte(`"measures"`)):
		return readSonar(text)
	case bytes.HasPrefix(text, []byte("{")) && bytes.Contains(text, []byte(`"runs"`)) && bytes.Contains(head, []byte("sarif")),
		bytes.HasPrefix(text, []byte("{")) && bytes.Contains(text, []byte(`"runs"`)) && bytes.Contains(text, []byte(`"driver"`)):
		return readSARIF(text)
	case seriesHead.Match(line):
		return readMonitoring(text, windows)
	case bytes.HasPrefix(text, []byte("{")) && (bytes.Contains(head, []byte(`"lighthouseVersion"`)) || bytes.Contains(text, []byte(`"suites"`))),
		bytes.HasPrefix(text, []byte("<")) && bytes.Contains(head, []byte("<testsuite")),
		bytes.Contains(line, []byte("timeStamp")) && bytes.Contains(line, []byte("elapsed")):
		return contents{kind: "test_results", results: true}, nil
	}
	return contents{}, nil
}

func (r *Run) refuseEvidence(d ManifestFile) string {
	p := r.State.Profile.Product
	known := slices.DeleteFunc([]string{p.System, p.Code, p.Name}, func(s string) bool { return s == "" })
	if d.System != "" && len(known) > 0 && !slices.ContainsFunc(known, func(s string) bool { return strings.EqualFold(s, strings.TrimSpace(d.System)) }) {
		return refusedSystem
	}
	if v := r.State.TargetVersion; versionParts(d.Version) != nil && versionParts(v) != nil && !sameMajor(d.Version, v) {
		return refusedMajor
	}
	if d.Date != "" && !within(d.Date, r.State.Date, r.Criteria.Thresholds.InheritDays) {
		return refusedOld
	}
	return ""
}

// itemsProvenBy names the audit items a file is evidence for.
func (r *Run) itemsProvenBy(kind string, list []Metric) []string {
	var out []string
	for _, i := range r.Criteria.Items {
		if slices.ContainsFunc(i.Metrics, func(prefix string) bool {
			return prefix == kind+"." || slices.ContainsFunc(list, func(m Metric) bool { return strings.HasPrefix(m.Name, prefix) })
		}) {
			out = append(out, i.ID)
		}
	}
	return out
}

// importOnce makes a run of test results, unless the same file already is one.
func (r *Run) importOnce(file, hash string) error {
	runs, err := r.runResults()
	if err != nil {
		return err
	}
	if slices.ContainsFunc(runs, func(res RunResult) bool { return res.Conditions["file_sha256"] == hash }) {
		return nil
	}
	_, err = ImportResults(r, file)
	return err
}

var numberText = regexp.MustCompile(`\d+(?:[.,]\d+)*`)

// declaredMetrics keeps the declared numbers that the file itself states. A number that a
// tool wrote into the file wins over the declared one.
func declaredMetrics(d ManifestFile, file string, read []Metric) (good []Metric, bad []Mismatch, err error) {
	if len(d.Metrics) == 0 {
		return nil, nil, nil
	}
	doc := Document{}
	if len(d.Quotes) > 0 {
		if doc, err = ReadDocument(file); err != nil {
			return nil, nil, err
		}
		if doc.Unreadable != "" && len(read) == 0 && documentReaders[strings.ToLower(filepath.Ext(file))] != nil {
			return nil, nil, nil
		}
	}
	names := make([]string, 0, len(d.Metrics))
	for name := range d.Metrics {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		v := d.Metrics[name]
		miss := func(why string) {
			bad = append(bad, Mismatch{Metric: name, Declared: number(v), Reason: why})
		}
		if i := slices.IndexFunc(read, func(m Metric) bool { return m.Name == name }); i >= 0 {
			if math.Abs(read[i].Value-v) > 1e-9 {
				miss("tệp ghi " + number(read[i].Value))
			}
			continue
		}
		quote := d.Quotes[name]
		switch {
		case quote == "":
			miss("không có câu trích dẫn từ tệp")
		case doc.Unreadable != "":
			miss("không đọc được chữ trong tệp: " + doc.Unreadable)
		case longEnough(quote) != nil:
			miss("câu trích dẫn quá ngắn")
		case len(sectionsWith(doc, quote)) == 0:
			miss("câu trích dẫn không có trong tệp")
		case !states(quote, v):
			miss(fmt.Sprintf("câu trích dẫn không nêu số %s", number(v)))
		default:
			good = append(good, Metric{Name: name, Value: v})
		}
	}
	return good, bad, nil
}

// states reports whether a sentence contains the number, in Vietnamese or English writing.
// A sentence without digits can only state yes (1) or none (0).
func states(quote string, v float64) bool {
	list := numberText.FindAllString(quote, -1)
	if len(list) == 0 {
		no := slices.ContainsFunc(strings.Fields(strings.ToLower(quote)), func(w string) bool { return w == "không" || w == "no" || w == "none" })
		return v == 1 && !no || v == 0 && no
	}
	return slices.ContainsFunc(list, func(s string) bool {
		for _, n := range []string{
			strings.ReplaceAll(s, ",", ""),
			strings.ReplaceAll(strings.ReplaceAll(s, ".", ""), ",", "."),
		} {
			if f, err := strconv.ParseFloat(n, 64); err == nil && math.Abs(f-v) < 1e-9 {
				return true
			}
		}
		return false
	})
}
