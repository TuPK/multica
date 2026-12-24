package sdlcaudit

import (
	"bytes"
	_ "embed"
	"html/template"
	"strings"
)

//go:embed report_template.html
var reportTemplate string

var conclusionTemplate = template.Must(template.New("report").Funcs(template.FuncMap{
	"text":  textOf,
	"lower": strings.ToLower,
	"tone": func(status any) string {
		switch status {
		case StatusPass, StatusInherited:
			return "ok"
		case StatusFail:
			return "bad"
		}
		return "open"
	},
}).Parse(reportTemplate))

// conclusionHTML renders the page a person opens first. It loads nothing from elsewhere.
func conclusionHTML(d, pack FormData, files []ReportFile, restricted bool, blanks []FormData, warnings []FormWarning) ([]byte, error) {
	var shown []string
	proof := 0
	for _, name := range names(files) {
		if strings.HasPrefix(name, evidenceFolder+"/") {
			proof++
			continue
		}
		shown = append(shown, name)
	}
	var b bytes.Buffer
	err := conclusionTemplate.Execute(&b, map[string]any{"d": d, "pack": pack, "files": shown, "proof": proof, "restricted": restricted, "blanks": blanks, "warnings": warnings})
	return b.Bytes(), err
}
