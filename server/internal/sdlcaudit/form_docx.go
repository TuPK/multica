package sdlcaudit

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"
)

// xmlNode keeps the exact bytes of an element, so that what is not filled is written back
// unchanged.
type xmlNode struct {
	name  string // local name; "" for text and everything else between elements
	open  []byte // the start tag, or the raw bytes
	kids  []*xmlNode
	close []byte
}

// parseXML builds a tree over raw. Only names in the Word namespace are kept.
func parseXML(raw []byte) (*xmlNode, error) {
	root := &xmlNode{}
	stack := []*xmlNode{root}
	dec := xml.NewDecoder(bytes.NewReader(raw))
	dec.CharsetReader = func(_ string, in io.Reader) (io.Reader, error) { return in, nil }
	for {
		from := dec.InputOffset()
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			return root, nil
		}
		if err != nil {
			return nil, err
		}
		bit := raw[from:dec.InputOffset()]
		top := stack[len(stack)-1]
		switch t := tok.(type) {
		case xml.StartElement:
			n := &xmlNode{name: "other", open: bit}
			if t.Name.Space == wordNS || t.Name.Space == strictWordNS {
				n.name = t.Name.Local
			}
			top.kids = append(top.kids, n)
			stack = append(stack, n)
		case xml.EndElement:
			top.close = bit // empty for <x/>
			stack = stack[:len(stack)-1]
		default:
			top.kids = append(top.kids, &xmlNode{open: bit})
		}
	}
}

const strictWordNS = "http://purl.oclc.org/ooxml/wordprocessingml/main"

func (n *xmlNode) write(b *bytes.Buffer) {
	b.Write(n.open)
	for _, k := range n.kids {
		k.write(b)
	}
	b.Write(n.close)
}

func (n *xmlNode) clone() *xmlNode {
	c := *n
	c.kids = make([]*xmlNode, len(n.kids))
	for i, k := range n.kids {
		c.kids[i] = k.clone()
	}
	return &c
}

// walk visits n and what is below it. It does not go below a node for which visit is false.
func (n *xmlNode) walk(visit func(*xmlNode) bool) {
	if !visit(n) {
		return
	}
	for _, k := range n.kids {
		k.walk(visit)
	}
}

// pieces returns the w:t elements that belong to the paragraph itself, not to a text box in it.
func (n *xmlNode) pieces() []*xmlNode {
	var out []*xmlNode
	for _, k := range n.kids {
		k.walk(func(x *xmlNode) bool {
			if x.name == "t" {
				out = append(out, x)
			}
			return x.name != "p" && x.name != "t"
		})
	}
	return out
}

func (n *xmlNode) text() string {
	var b strings.Builder
	for _, k := range n.kids {
		if k.name == "" {
			var s string
			if err := xml.Unmarshal(slices.Concat([]byte("<a>"), k.open, []byte("</a>")), &s); err == nil {
				b.WriteString(s)
			}
		}
	}
	return b.String()
}

var tagName = regexp.MustCompile(`^<([\w.-]+:)?`)

// setMarked replaces the text of a w:t that may still hold marks.
func (n *xmlNode) setMarked(text string) {
	prefix := string(tagName.FindSubmatch(n.open)[1])
	var b bytes.Buffer
	_ = xml.EscapeText(&b, []byte(text))
	*n = xmlNode{name: "t", open: fmt.Appendf(nil, `<%st xml:space="preserve">`, prefix), kids: []*xmlNode{{open: b.Bytes()}}, close: fmt.Appendf(nil, "</%st>", prefix)}
}

// setText writes the final text of a w:t. A line break becomes w:br beside it. The text is
// opaque from here on, so marks inside a value are never filled.
func (n *xmlNode) setText(text string) {
	prefix := string(tagName.FindSubmatch(n.open)[1])
	var b bytes.Buffer
	for i, line := range strings.Split(cleanText(text), "\n") {
		if i > 0 {
			fmt.Fprintf(&b, "<%sbr/>", prefix)
		}
		for j, cell := range strings.Split(line, "\t") {
			if j > 0 {
				fmt.Fprintf(&b, "<%stab/>", prefix)
			}
			fmt.Fprintf(&b, `<%st xml:space="preserve">`, prefix)
			_ = xml.EscapeText(&b, []byte(cell))
			fmt.Fprintf(&b, "</%st>", prefix)
		}
	}
	*n = xmlNode{name: "t", open: b.Bytes()}
}

func (n *xmlNode) paragraphText() string {
	var b strings.Builder
	for _, t := range n.pieces() {
		b.WriteString(t.text())
	}
	return b.String()
}

// replaceSpan writes with over the characters from..to of the paragraph. The first run it
// touches gives the style.
func replaceSpan(pieces []*xmlNode, texts []string, from, to int, with string) {
	at := 0
	placed := false
	for i := range pieces {
		start, end := at, at+len(texts[i])
		at = end
		if end <= from || start >= to {
			continue
		}
		a, b := max(from-start, 0), min(to-start, len(texts[i]))
		mid := ""
		if !placed {
			mid, placed = with, true
		}
		texts[i] = texts[i][:a] + mid + texts[i][b:]
	}
}

func (n *xmlNode) fillParagraph(d, row FormData) (changed bool, err error) {
	pieces := n.pieces()
	texts := make([]string, len(pieces))
	for i, p := range pieces {
		texts[i] = p.text()
	}
	all := strings.Join(texts, "")
	marks := formMark.FindAllStringSubmatchIndex(all, -1)
	if len(marks) == 0 {
		return false, nil
	}
	before := slices.Clone(texts)
	for _, m := range slices.Backward(marks) {
		v, err := d.valueOf(all[m[2]:m[3]], row)
		if err != nil {
			return false, fmt.Errorf("%q: %w", clip(strings.TrimSpace(all), 60), err)
		}
		replaceSpan(pieces, texts, m[0], m[1], textOf(v))
	}
	for i, p := range pieces {
		if texts[i] != before[i] {
			p.setText(texts[i])
		}
	}
	return true, nil
}

// expand repeats every table row, or paragraph outside such a row, that holds a {{#list}}
// mark, and fills the copies. The innermost row wins.
func (n *xmlNode) expand(d FormData) error {
	var kids []*xmlNode
	for _, k := range n.kids {
		if err := k.expand(d); err != nil {
			return err
		}
		if k.name != "tr" && k.name != "p" {
			kids = append(kids, k)
			continue
		}
		if k.name == "p" && n.name == "tc" {
			kids = append(kids, k) // its row repeats, not the paragraph
			continue
		}
		list, err := k.takeRepeatMark()
		if err != nil {
			return err
		}
		if list == "" {
			kids = append(kids, k)
			continue
		}
		elements, err := d.elements(list)
		if err != nil {
			return err
		}
		if len(elements) == 0 {
			k.blankRow()
			kids = append(kids, k)
			continue
		}
		for i, e := range elements {
			c := k.clone()
			if err := c.fill(d, numbered(e, i)); err != nil {
				return err
			}
			kids = append(kids, c)
		}
	}
	n.kids = kids
	return nil
}

// takeRepeatMark removes the {{#list}} mark of a row or paragraph and returns its list.
func (n *xmlNode) takeRepeatMark() (string, error) {
	list := ""
	n.walk(func(x *xmlNode) bool {
		if x.name != "p" || list != "" {
			return list == ""
		}
		pieces := x.pieces()
		texts := make([]string, len(pieces))
		for i, p := range pieces {
			texts[i] = p.text()
		}
		all := strings.Join(texts, "")
		for _, m := range formMark.FindAllStringSubmatchIndex(all, -1) {
			if all[m[2]] != '#' {
				continue
			}
			list = strings.TrimSpace(all[m[2]+1 : m[3]])
			before := slices.Clone(texts)
			replaceSpan(pieces, texts, m[0], m[1], "")
			for i, p := range pieces {
				if texts[i] != before[i] {
					p.setMarked(texts[i])
				}
			}
			return false
		}
		return true
	})
	return list, nil
}

// blankRow writes "nothing" into the first marked paragraph and empties the others.
func (n *xmlNode) blankRow() {
	first := true
	n.walk(func(x *xmlNode) bool {
		if x.name != "p" {
			return true
		}
		if pieces := x.pieces(); strings.Contains(x.paragraphText(), "{{") {
			for i, p := range pieces {
				if text := ""; i == 0 && first {
					text, first = emptyList, false
					p.setText(text)
				} else {
					p.setText(text)
				}
			}
		}
		return true
	})
	if !first {
		return
	}
	n.walk(func(x *xmlNode) bool { // the row held nothing but the repeat mark
		if x.name == "t" && first {
			x.setText(emptyList)
			first = false
		}
		return first
	})
}

// fill replaces the marks of every paragraph at or below n.
func (n *xmlNode) fill(d, row FormData) error {
	var failed error
	var controls []*xmlNode
	var visit func(x *xmlNode)
	visit = func(x *xmlNode) {
		if failed != nil {
			return
		}
		if x.name == "sdt" {
			controls = append(controls, x)
			defer func() { controls = controls[:len(controls)-1] }()
		}
		if x.name == "p" {
			changed, err := x.fillParagraph(d, row)
			if err != nil {
				failed = err
				return
			}
			if changed {
				for _, c := range controls {
					c.dropPlaceholderFlag()
				}
			}
		}
		for _, k := range x.kids {
			visit(k)
		}
	}
	visit(n)
	return failed
}

// dropPlaceholderFlag tells Word that a content control now holds an answer.
func (n *xmlNode) dropPlaceholderFlag() {
	for _, k := range n.kids {
		if k.name == "sdtPr" {
			k.kids = slices.DeleteFunc(k.kids, func(p *xmlNode) bool { return p.name == "showingPlcHdr" })
		}
	}
}

var wordTextPart = regexp.MustCompile(`^word/(document|header\d*|footer\d*)\.xml$`)

func isDOCX(raw []byte) bool {
	zr, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	return err == nil && slices.ContainsFunc(zr.File, func(f *zip.File) bool { return f.Name == "word/document.xml" })
}

// FillDOCX replaces the marks of a Word file. Every part without a mark keeps its bytes.
func FillDOCX(tpl []byte, d FormData) ([]byte, []FormWarning, error) {
	out, err := editDOCX(tpl, func(part string, root *xmlNode) error {
		if err := root.expand(d); err != nil {
			return err
		}
		return root.fill(d, nil)
	})
	return out, nil, err
}

// editDOCX rewrites the text parts of a Word file and copies the others.
func editDOCX(raw []byte, edit func(part string, root *xmlNode) error) ([]byte, error) {
	zr, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil || !isDOCX(raw) {
		return nil, errNotWord
	}
	var out bytes.Buffer
	zw := zip.NewWriter(&out)
	for _, f := range zr.File {
		if !wordTextPart.MatchString(f.Name) {
			if err := zw.Copy(f); err != nil {
				return nil, err
			}
			continue
		}
		body, ok := zipPart(zr, f.Name)
		if !ok {
			return nil, errNotWord
		}
		root, err := parseXML(body)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", f.Name, err)
		}
		if err := edit(f.Name, root); err != nil {
			return nil, fmt.Errorf("%s: %w", strings.TrimSuffix(strings.TrimPrefix(f.Name, "word/"), ".xml"), err)
		}
		var b bytes.Buffer
		root.write(&b)
		if bytes.Equal(b.Bytes(), body) {
			if err := zw.Copy(f); err != nil {
				return nil, err
			}
			continue
		}
		w, err := zw.CreateHeader(&zip.FileHeader{Name: f.Name, Method: zip.Deflate, Modified: f.Modified})
		if err != nil {
			return nil, err
		}
		if _, err := w.Write(b.Bytes()); err != nil {
			return nil, err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

func eachParagraph(raw []byte, visit func(part, text string)) error {
	zr, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		return errNotWord
	}
	for _, f := range zr.File {
		if !wordTextPart.MatchString(f.Name) {
			continue
		}
		body, ok := zipPart(zr, f.Name)
		if !ok {
			return errNotWord
		}
		root, err := parseXML(body)
		if err != nil {
			return err
		}
		root.walk(func(n *xmlNode) bool {
			if n.name == "p" {
				visit(f.Name, n.paragraphText())
			}
			return true
		})
	}
	return nil
}
