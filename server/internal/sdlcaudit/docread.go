package sdlcaudit

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/text/unicode/norm"
)

type Section struct {
	ID      string `json:"id"`
	Heading string `json:"heading"`
	Level   int    `json:"level"`
	Text    string `json:"text"` // one line per paragraph or table row, cells separated by tabs
}

type Document struct {
	Path            string    `json:"path"`
	SHA256          string    `json:"sha256"`
	Type            string    `json:"type,omitempty"`
	Sections        []Section `json:"sections"`
	UnreadablePages []int     `json:"unreadable_pages,omitempty"`
	Unreadable      string    `json:"unreadable,omitempty"` // the reason; empty when the text was read
}

const maxDocumentBytes = 200 << 20

var documentReaders = map[string]func([]byte, *Document) error{
	".docx": readDOCX, ".xlsx": readXLSX, ".xlsm": readXLSX, ".pdf": readPDF, ".md": readMarkdown, ".markdown": readMarkdown, ".txt": readMarkdown,
}

// oldFormats are documents a person would count as part of the dossier but the tool cannot read.
var oldFormats = []string{".doc", ".xls", ".xlsb", ".ppt", ".pptx", ".odt", ".ods", ".rtf"}

// ReadDocument reads one file. A file whose text cannot be read is not an error: the
// reason is in Unreadable, because "unreadable" must never turn into "missing".
func ReadDocument(path string) (Document, error) {
	d := Document{Path: path}
	st, err := os.Stat(path)
	if err != nil {
		return d, err
	}
	if st.Size() > maxDocumentBytes {
		d.Unreadable = "larger than 200 MiB"
		return d, nil
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return d, err
	}
	sum := sha256.Sum256(raw)
	d.SHA256 = hex.EncodeToString(sum[:])
	ext := strings.ToLower(filepath.Ext(path))
	read, ok := documentReaders[ext]
	if !ok {
		d.Unreadable = "format " + ext + " is not supported; save it as DOCX, XLSX, PDF or Markdown"
		return d, nil
	}
	if err := read(raw, &d); err != nil {
		d.Unreadable, d.Sections = err.Error(), nil
	}
	uniqueSections(d.Sections)
	return d, nil
}

// ReadDossier reads every document under root except hidden files, lock files and the
// skipped folders. Paths are relative to root.
func ReadDossier(root string, skip ...string) ([]Document, error) {
	var out []Document
	err := filepath.WalkDir(root, func(p string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name := e.Name()
		if p != root && strings.HasPrefix(name, ".") {
			if e.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if e.IsDir() {
			for _, s := range skip {
				if s != "" && filepath.Clean(p) == filepath.Clean(s) {
					return filepath.SkipDir
				}
			}
			return nil
		}
		ext := strings.ToLower(filepath.Ext(name))
		if strings.HasPrefix(name, "~$") || (documentReaders[ext] == nil && !slices.Contains(oldFormats, ext)) || !e.Type().IsRegular() {
			return nil
		}
		d, err := ReadDocument(p)
		if err != nil {
			return err
		}
		if d.Path, err = filepath.Rel(root, p); err != nil {
			return err
		}
		d.Path = filepath.ToSlash(d.Path)
		out = append(out, d)
		return nil
	})
	return out, err
}

var headingNumber = regexp.MustCompile(`^(\d+(?:\.\d+)*|[IVXLC]+)[.)]?\s+`)

// addSection starts a section. Its id is the number the heading starts with, or its position.
func (d *Document) addSection(heading string, level int) {
	heading = strings.Join(strings.Fields(heading), " ")
	id := fmt.Sprintf("s%d", len(d.Sections)+1)
	if m := headingNumber.FindStringSubmatch(heading); m != nil {
		id = m[1]
	}
	d.Sections = append(d.Sections, Section{ID: id, Heading: heading, Level: level})
}

func (d *Document) addLine(line string) {
	line = strings.TrimRight(line, " \t")
	if strings.TrimSpace(line) == "" {
		return
	}
	if len(d.Sections) == 0 {
		d.Sections = append(d.Sections, Section{ID: "s0"})
	}
	s := &d.Sections[len(d.Sections)-1]
	if s.Text != "" {
		s.Text += "\n"
	}
	s.Text += line
}

func uniqueSections(sections []Section) {
	seen := map[string]int{}
	for i := range sections {
		id := sections[i].ID
		seen[id]++
		if n := seen[id]; n > 1 {
			sections[i].ID = id + "#" + strconv.Itoa(n)
		}
	}
}

// Text returns the whole text with headings, in reading order.
func (d Document) Text() string {
	var b strings.Builder
	for _, s := range d.Sections {
		if s.Heading != "" {
			b.WriteString(s.Heading + "\n")
		}
		if s.Text != "" {
			b.WriteString(s.Text + "\n")
		}
	}
	return b.String()
}

var (
	mdHeading = regexp.MustCompile(`^(#{1,6})\s+(.*?)\s*#*$`)
	mdRule    = regexp.MustCompile(`^\s*\|?\s*:?-{3,}`)
)

func readMarkdown(raw []byte, d *Document) error {
	fenced := false
	for line := range strings.Lines(norm.NFC.String(string(raw))) {
		line = strings.TrimRight(line, "\r\n")
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") {
			fenced = !fenced
			d.addLine(line)
			continue
		}
		if fenced {
			d.addLine(line)
			continue
		}
		if m := mdHeading.FindStringSubmatch(trimmed); m != nil {
			d.addSection(m[2], len(m[1]))
			continue
		}
		if strings.HasPrefix(trimmed, "|") {
			if mdRule.MatchString(trimmed) {
				continue
			}
			cells := strings.Split(strings.Trim(trimmed, "|"), "|")
			for i := range cells {
				cells[i] = strings.TrimSpace(cells[i])
			}
			line = strings.Join(cells, "\t")
		}
		d.addLine(line)
	}
	return nil
}
