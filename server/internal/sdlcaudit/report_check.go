package sdlcaudit

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// CheckForms fills every form of a pack with sample data and lists what would fail in a
// real audit.
func CheckForms(c Criteria, dir string) []string {
	out := []string{}
	data := sampleData(c)
	for _, f := range c.Forms {
		say := func(err error) { out = append(out, fmt.Sprintf("form %s: %s", f.ID, err)) }
		var tpl []byte
		var err error
		if f.File != "" {
			tpl, err = os.ReadFile(filepath.Join(dir, filepath.FromSlash(path.Clean("/"+f.File))))
		} else if f.Kind != "checklist" {
			tpl, err = builtinForm(f)
		}
		if err != nil {
			say(err)
			continue
		}
		form := FormData{"subject": FormData{"id": "s", "title": "s", "url": "u", "role": "r"}, "checklist": tally(nil)}
		for k, v := range data {
			if k != "restricted" || f.Confidential {
				form[k] = v
			}
		}
		switch f.Kind {
		case "checklist":
			var lists []Checklist
			for _, id := range f.Checklists {
				lists = append(lists, c.Checklists[id])
			}
			var warnings []FormWarning
			if _, warnings, err = FillChecklist(tpl, lists, nil, form, f.Header); err == nil {
				for _, w := range warnings {
					if !strings.Contains(w.Message, "no column for") { // nothing is answered yet
						say(fmt.Errorf("%s: %s", w.Place, w.Message))
					}
				}
			}
		case "xlsx":
			_, _, err = FillXLSX(tpl, form)
		case "docx":
			_, _, err = FillDOCX(tpl, form)
		}
		if err != nil {
			say(err)
		}
	}
	return out
}

// sampleData is the tree of an audit in which every list has one element.
func sampleData(c Criteria) FormData {
	n := 1.0
	d := reportData{criteria: c, text: ReportText{Recommendations: []string{"x"}, RootCauses: []Hypothesis{{}}, Retest: []string{"x"}, Updates: []DocUpdate{{}}}}
	d.state.Assumptions = []string{"a: b"}
	d.state.Profile.Environment.Servers = []Server{{Name: "s"}}
	d.score = Score(ScoreInput{Criteria: c, State: d.state})
	d.findings = []Finding{{ID: "F-1", Severity: "low", Evidence: []Evidence{{Type: "code", Path: "a", Line: 1}}}}
	d.previous = &Outcome{Findings: []Finding{{ID: "F-0", Key: "k"}}}
	d.metrics = []MetricRow{{Name: "server.cpu_max", Subject: "s", Status: StatusPass, Rule: &MetricRule{Max: &n}}}
	d.runs = []RunResult{{ID: "r", Status: "NOT_RUN", Pages: []PageResult{{ID: "p"}}, Transactions: []TransactionResult{{Name: "t"}}}}
	d.cases = []WebCase{{ID: "TC-1", Requirement: "R-1"}}
	d.functions = MainFunctions{Functions: []MainFunction{{Name: "f", Requirements: []string{"R-1"}}}}
	d.dossier.Table = []DocRow{{Type: "D"}}
	d.prior = []PriorIssue{{ID: "1"}}
	d.evidence = EvidenceReport{Accepted: []EvidenceFile{{File: "e", Weaknesses: []Weakness{{Name: "w"}}}}, Refused: []RefusedEvidence{{File: "x"}}}
	out := d.formData()
	out["restricted"] = d.restrictedData(out)
	out["excluded"], out["restricted"].(FormData)["findings"] = out.list("items")[:1], out.list("findings")
	return out
}

var openMark = regexp.MustCompile(`\{\{(?:#|\.)?[a-z][^{}]*\}\}`)

// CheckReport compares a written report set with the score and lists what must not go out.
func CheckReport(dir string, score ScoreReport) []string {
	out := []string{}
	say := func(format string, args ...any) { out = append(out, fmt.Sprintf(format, args...)) }
	main := filepath.Join(dir, reportFolder)
	o, err := readOutcome(filepath.Join(main, OutcomeFile))
	if err != nil {
		return []string{fmt.Sprintf("%s cannot be read: %v", OutcomeFile, err)}
	}
	if o.Verdict != score.Verdict || o.Provisional != score.Provisional {
		say("the report says %s and the score says %s; write the report again", o.Verdict, score.Verdict)
	}
	reported := map[string]string{}
	for _, i := range o.Items {
		reported[i.ID] = i.Status
	}
	for _, i := range score.Items {
		if got := reported[i.ID]; got != i.Status {
			say("item %s is %s in the report and %s in the score", i.ID, got, i.Status)
		}
	}
	for _, a := range o.Answers {
		if a.Value == "yes" && a.By == "agent" && a.Where == "" && a.Reason != restrictedNote {
			say("the answer to %s is yes without a place", a.Ref())
		}
	}
	files := map[string][]ReportFile{reportFolder: o.Files}
	var secret Outcome
	if _, err := os.Stat(filepath.Join(dir, restrictedFolder)); err == nil {
		if secret, err = readOutcome(filepath.Join(dir, restrictedFolder, restrictedOutcome)); err != nil {
			say("%s cannot be read: %v", restrictedOutcome, err)
		}
		files[restrictedFolder] = secret.Files
	}
	covered := map[string]bool{}
	quoted := quotedText(o, secret)
	text := map[string]string{}
	for _, folder := range []string{reportFolder, restrictedFolder} {
		listed := map[string]bool{OutcomeFile: true, restrictedOutcome: true}
		for _, f := range files[folder] {
			listed[f.Path] = true
			for _, id := range f.Items {
				covered[id] = true
			}
			full := filepath.Join(dir, folder, filepath.FromSlash(f.Path))
			raw, err := os.ReadFile(full)
			if err != nil {
				say("%s is missing", f.Path)
				continue
			}
			if sum := sha256.Sum256(raw); hex.EncodeToString(sum[:]) != f.SHA256 {
				say("%s was changed after it was written; change the findings or the text instead", f.Path)
			}
			if strings.HasPrefix(f.Path, evidenceFolder+"/") && !strings.HasSuffix(f.Path, ".jmx") {
				continue
			}
			body := string(raw)
			if hasExt(f.Path, ".docx", ".xlsx") {
				d, err := ReadDocument(full)
				if err == nil && d.Unreadable != "" {
					err = fmt.Errorf("%s", d.Unreadable)
				}
				if err != nil {
					say("%s cannot be opened: %v", f.Path, err)
					continue
				}
				body = d.Text()
				if scan, err := ScanForm(raw); err == nil {
					for _, m := range scan.Marks {
						if openMark.MatchString(m) && !strings.Contains(quoted, m) {
							say("%s still holds the mark %s", f.Path, m)
						}
					}
				}
			}
			if _, found := MaskSecrets(body); len(found) > 0 {
				say("%s seems to hold a secret (%s)", f.Path, found[0].Name)
			}
			if folder == reportFolder {
				text[f.Path] = plain(body)
			}
		}
		_ = filepath.WalkDir(filepath.Join(dir, folder), func(p string, e fs.DirEntry, err error) error {
			if err == nil && e.Type().IsRegular() {
				if rel, err := filepath.Rel(filepath.Join(dir, folder), p); err == nil && !listed[filepath.ToSlash(rel)] {
					say("%s does not belong to the report", filepath.ToSlash(rel))
				}
			}
			return nil
		})
	}
	for _, i := range score.Items {
		if i.Status != StatusNotApplicable && !covered[i.ID] {
			say("item %s has no file", i.ID)
		}
	}
	if raw, err := os.ReadFile(filepath.Join(main, OutcomeFile)); err == nil {
		text[OutcomeFile] = plain(string(raw))
	}
	// A sentence of the project that open findings quote as well gives nothing away.
	open := plain(quotedText(Outcome{Findings: slices.DeleteFunc(slices.Clone(o.Findings), func(f Finding) bool { return f.Restricted }), Answers: o.Answers}))
	shown := map[string]bool{} // the cases whose files open findings and answers point to
	for _, f := range o.Findings {
		for _, e := range f.Evidence {
			shown[e.CaseID] = true
		}
	}
	for _, a := range o.Answers {
		for _, e := range a.Evidence {
			shown[e.CaseID] = true
		}
	}
	for _, f := range secret.Findings {
		detail := []string{f.Statement}
		for _, e := range f.Evidence {
			if e.CaseID != "" && shown[e.CaseID] {
				say("%s points to case %s, which proves the restricted finding %s", OutcomeFile, e.CaseID, f.ID)
			}
			if name := evidenceFolder + "/" + e.RunID + "/" + e.Path; e.RunID != "" && e.Path != "" && path.Base(e.Path) != "result.json" && slices.ContainsFunc(o.Files, func(r ReportFile) bool { return r.Path == name }) {
				say("%s is evidence of the restricted finding %s", name, f.ID)
			}
			if !strings.Contains(open, plain(e.Quote)) {
				detail = append(detail, e.Quote)
			}
		}
		for name, body := range text {
			if slices.ContainsFunc(detail, func(s string) bool { return len([]rune(s)) >= 12 && strings.Contains(body, plain(s)) }) {
				say("%s shows the detail of the restricted finding %s", name, f.ID)
			}
		}
	}
	slices.Sort(out)
	return out
}

// quotedText is the project text in the report. A mark in it is a quote, not a form that
// was not filled.
func quotedText(list ...Outcome) string {
	var b strings.Builder
	for _, o := range list {
		for _, f := range o.Findings {
			b.WriteString(f.Statement + "\n" + f.Recommendation + "\n")
			for _, e := range f.Evidence {
				b.WriteString(e.Quote + "\n")
			}
		}
		for _, a := range o.Answers {
			b.WriteString(a.Reason + "\n" + a.Where + "\n")
			for _, e := range a.Evidence {
				b.WriteString(e.Quote + "\n")
			}
		}
	}
	return b.String()
}
