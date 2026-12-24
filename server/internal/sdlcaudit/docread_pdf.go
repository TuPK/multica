package sdlcaudit

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"

	"github.com/ledongthuc/pdf"
)

var errNoTextLayer = errors.New("no text layer")

// readPDF makes one section per page. pdftotext keeps columns and rows better, so it is
// used when the machine has it; the library is the fallback.
func readPDF(raw []byte, d *Document) error {
	pages, err := pdftotext(raw)
	if err != nil {
		if pages, err = pdfLibraryText(raw); err != nil {
			return err
		}
	}
	readable := false
	for i, text := range pages {
		if strings.TrimSpace(text) == "" {
			d.UnreadablePages = append(d.UnreadablePages, i+1)
			continue
		}
		readable = true
		d.Sections = append(d.Sections, Section{ID: fmt.Sprintf("p%d", i+1), Level: 1})
		for line := range strings.Lines(text) {
			d.addLine(tabulate(line))
		}
	}
	if !readable {
		d.UnreadablePages = nil
		return errNoTextLayer
	}
	return nil
}

// tabulate turns the column gaps of -layout output into tabs.
func tabulate(line string) string {
	var cells []string
	for cell := range strings.SplitSeq(strings.TrimSpace(line), "   ") {
		if cell = strings.TrimSpace(cell); cell != "" {
			cells = append(cells, cell)
		}
	}
	return strings.Join(cells, "\t")
}

func pdftotext(raw []byte) ([]string, error) {
	bin, err := exec.LookPath("pdftotext")
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "-layout", "-enc", "UTF-8", "-", "-")
	cmd.Stdin = bytes.NewReader(raw)
	out, err := cmd.Output()
	if err != nil {
		return nil, err
	}
	pages := strings.Split(string(out), "\f")
	return pages[:max(len(pages)-1, 0)], nil // the output ends with a form feed
}

func pdfLibraryText(raw []byte) (pages []string, err error) {
	// The library can panic on a malformed file.
	defer func() {
		if r := recover(); r != nil {
			pages, err = nil, errors.New("not a readable PDF file")
		}
	}()
	r, err := pdf.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		return nil, errors.New("not a readable PDF file")
	}
	for n := 1; n <= r.NumPage(); n++ {
		rows, err := r.Page(n).GetTextByRow()
		if err != nil {
			return nil, errors.New("not a readable PDF file")
		}
		var b strings.Builder
		for _, row := range rows {
			end := 0.0
			for i, run := range row.Content {
				if i > 0 && run.X-end > run.FontSize*0.15 {
					b.WriteByte(' ')
				}
				b.WriteString(run.S)
				end = run.X + run.W
			}
			b.WriteByte('\n')
		}
		pages = append(pages, b.String())
	}
	return pages, nil
}
