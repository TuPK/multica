package sdlcaudit

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"io"
	"regexp"
	"strings"
)

const wordNS = "http://schemas.openxmlformats.org/wordprocessingml/2006/main"

var (
	wordHeadingName = regexp.MustCompile(`(?i)^heading ([1-9])$`)
	wordHeadingID   = regexp.MustCompile(`^Heading([1-9])$`)
	errNotWord      = errors.New("not a readable Word file")
)

func zipPart(zr *zip.Reader, name string) ([]byte, bool) {
	for _, f := range zr.File {
		if f.Name != name {
			continue
		}
		r, err := f.Open()
		if err != nil {
			return nil, false
		}
		defer r.Close()
		raw, err := io.ReadAll(io.LimitReader(r, maxDocumentBytes))
		return raw, err == nil
	}
	return nil, false
}

// readDOCX reads paragraphs and tables in document order. A heading is a paragraph with a
// heading style; a bold line is not one.
func readDOCX(raw []byte, d *Document) error {
	zr, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		return errNotWord
	}
	body, ok := zipPart(zr, "word/document.xml")
	if !ok {
		return errNotWord
	}
	levels := map[string]int{}
	if styles, ok := zipPart(zr, "word/styles.xml"); ok {
		levels = wordHeadingLevels(styles)
	}

	type paragraph struct {
		text  strings.Builder
		style string
	}
	type table struct {
		cells []string // of the open row
		cell  []string // paragraphs of the open cell
	}
	var paragraphs []*paragraph
	var tables []*table
	inText := false
	emit := func(line, style string) {
		if len(tables) > 0 {
			if line = strings.TrimSpace(line); line != "" {
				t := tables[len(tables)-1]
				t.cell = append(t.cell, line)
			}
			return
		}
		level := levels[style]
		if m := wordHeadingID.FindStringSubmatch(style); level == 0 && m != nil {
			level = int(m[1][0] - '0')
		}
		if level > 0 && strings.TrimSpace(line) != "" {
			d.addSection(line, level)
			return
		}
		d.addLine(line)
	}
	dec := xml.NewDecoder(bytes.NewReader(body))
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return errNotWord
		}
		switch t := tok.(type) {
		case xml.StartElement:
			if t.Name.Space != wordNS {
				continue
			}
			switch t.Name.Local {
			case "p":
				paragraphs = append(paragraphs, &paragraph{})
			case "pStyle":
				if len(paragraphs) > 0 {
					paragraphs[len(paragraphs)-1].style = wordAttr(t.Attr, "val")
				}
			case "t":
				inText = true
			case "tab", "br", "cr":
				if len(paragraphs) > 0 {
					paragraphs[len(paragraphs)-1].text.WriteByte(' ')
				}
			case "tbl":
				tables = append(tables, &table{})
			case "tr":
				if len(tables) > 0 {
					tables[len(tables)-1].cells = nil
				}
			case "tc":
				if len(tables) > 0 {
					tables[len(tables)-1].cell = nil
				}
			}
		case xml.EndElement:
			if t.Name.Space != wordNS {
				continue
			}
			switch t.Name.Local {
			case "t":
				inText = false
			case "p":
				if n := len(paragraphs); n > 0 {
					p := paragraphs[n-1]
					paragraphs = paragraphs[:n-1]
					emit(p.text.String(), p.style)
				}
			case "tc":
				if n := len(tables); n > 0 {
					tables[n-1].cells = append(tables[n-1].cells, strings.Join(tables[n-1].cell, " "))
					tables[n-1].cell = nil
				}
			case "tr":
				if n := len(tables); n > 0 {
					row := strings.Join(tables[n-1].cells, "\t")
					if n > 1 { // a nested table is text of the cell that holds it
						outer := tables[n-2]
						outer.cell = append(outer.cell, strings.ReplaceAll(row, "\t", " "))
					} else {
						d.addLine(row)
					}
				}
			case "tbl":
				if n := len(tables); n > 0 {
					tables = tables[:n-1]
				}
			}
		case xml.CharData:
			if inText && len(paragraphs) > 0 {
				paragraphs[len(paragraphs)-1].text.Write(t)
			}
		}
	}
	if len(d.Sections) == 0 {
		return errors.New("the Word file has no text")
	}
	return nil
}

func wordHeadingLevels(styles []byte) map[string]int {
	levels := map[string]int{}
	dec := xml.NewDecoder(bytes.NewReader(styles))
	id := ""
	for {
		tok, err := dec.Token()
		if err != nil {
			return levels
		}
		start, ok := tok.(xml.StartElement)
		if !ok || start.Name.Space != wordNS {
			continue
		}
		switch start.Name.Local {
		case "style":
			id = wordAttr(start.Attr, "styleId")
		case "name":
			if m := wordHeadingName.FindStringSubmatch(wordAttr(start.Attr, "val")); m != nil && id != "" {
				levels[id] = int(m[1][0] - '0')
			}
		}
	}
}

func wordAttr(attrs []xml.Attr, local string) string {
	for _, a := range attrs {
		if a.Name.Local == local && a.Name.Space == wordNS {
			return a.Value
		}
	}
	return ""
}
