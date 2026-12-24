package sdlcaudit

import (
	"regexp"
	"strings"
)

// sqlSchema applies CREATE, ALTER and DROP statements in file order.
type sqlSchema struct {
	order  []string
	tables map[string]*sqlTable
}

type sqlTable struct {
	item    Item
	order   []string
	columns map[string]Item
}

func newSQLSchema() *sqlSchema { return &sqlSchema{tables: map[string]*sqlTable{}} }

var (
	sqlComment   = regexp.MustCompile(`--[^\n]*|(?s:/\*.*?\*/)`)
	createTable  = regexp.MustCompile("(?i)\\bcreate\\s+(?:global\\s+temporary\\s+|temp(?:orary)?\\s+)?table\\s+(?:if\\s+not\\s+exists\\s+)?([\\w.\"`\\[\\]]+)\\s*\\(")
	dropTable    = regexp.MustCompile("(?i)\\bdrop\\s+table\\s+(?:if\\s+exists\\s+)?([\\w.\"`\\[\\]]+)")
	alterTable   = regexp.MustCompile("(?is)\\balter\\s+table\\s+(?:if\\s+exists\\s+)?(?:only\\s+)?([\\w.\"`\\[\\]]+)\\s+(.*?)(?:;|\\z)")
	addColumn    = regexp.MustCompile("(?is)^add\\s+(?:column\\s+)?(?:if\\s+not\\s+exists\\s+)?\\(?([\\w\"`\\[\\]]+)\\s+(.+)$")
	dropColumn   = regexp.MustCompile("(?i)^drop\\s+(?:column\\s+)?(?:if\\s+exists\\s+)?([\\w\"`\\[\\]]+)")
	alterColumn  = regexp.MustCompile("(?is)^(?:alter\\s+(?:column\\s+)?|modify\\s+(?:column\\s+)?\\(?)([\\w\"`\\[\\]]+)\\s+(?:set\\s+data\\s+)?(?:type\\s+)?(.+)$")
	renameColumn = regexp.MustCompile("(?i)^rename\\s+(?:column\\s+)?([\\w\"`]+)\\s+to\\s+([\\w\"`]+)")
	notColumn    = regexp.MustCompile(`(?i)^(constraint|primary|foreign|unique|check|key|index|exclude|like)\b`)
	columnEnd    = regexp.MustCompile(`(?i)\s+(not\s+null|null|default|primary|unique|references|check|constraint|generated|collate|comment|auto_increment|identity|enable|using)\b`)
)

func sqlName(s string) string {
	s = strings.ToLower(strings.NewReplacer(`"`, "", "`", "", "[", "", "]", "").Replace(s))
	if i := strings.LastIndexByte(s, '.'); i >= 0 {
		s = s[i+1:]
	}
	return s
}

func (s *sqlSchema) apply(file, text string) {
	// Blank the comments and keep the line numbers.
	text = sqlComment.ReplaceAllStringFunc(text, func(c string) string {
		return strings.Map(func(r rune) rune {
			if r == '\n' {
				return r
			}
			return ' '
		}, c)
	})
	type event struct {
		at  int
		run func()
	}
	var events []event
	for _, m := range createTable.FindAllStringSubmatchIndex(text, -1) {
		events = append(events, event{m[0], func() { s.create(file, text, sqlName(text[m[2]:m[3]]), m[0], m[1]) }})
	}
	for _, m := range dropTable.FindAllStringSubmatchIndex(text, -1) {
		events = append(events, event{m[0], func() { delete(s.tables, sqlName(text[m[2]:m[3]])) }})
	}
	for _, m := range alterTable.FindAllStringSubmatchIndex(text, -1) {
		events = append(events, event{m[0], func() { s.alter(file, text, sqlName(text[m[2]:m[3]]), m[4], m[5]) }})
	}
	for len(events) > 0 {
		first := 0
		for i := range events {
			if events[i].at < events[first].at {
				first = i
			}
		}
		events[first].run()
		events = append(events[:first], events[first+1:]...)
	}
}

func (s *sqlSchema) create(file, text, name string, start, open int) {
	t := &sqlTable{item: Item{Kind: "table", Key: name, File: file, Line: lineOf(text, start)}, columns: map[string]Item{}}
	if _, known := s.tables[name]; !known {
		s.order = append(s.order, name)
	}
	s.tables[name] = t
	body := text[open : open+closing(text[open:])]
	offset := open
	for _, part := range splitTop(body) {
		def := strings.TrimSpace(part)
		if def != "" && !notColumn.MatchString(def) {
			if column, kind, ok := strings.Cut(strings.Join(strings.Fields(def), " "), " "); ok {
				at := offset + len(part) - len(strings.TrimLeft(part, " \t\r\n"))
				t.set(name, sqlName(column), kind, file, lineOf(text, at))
			}
		}
		offset += len(part) + 1
	}
}

func (t *sqlTable) set(table, column, definition, file string, line int) {
	if _, known := t.columns[column]; !known {
		t.order = append(t.order, column)
	}
	kind := definition
	if i := columnEnd.FindStringIndex(" " + definition); i != nil {
		kind = strings.TrimSpace((" " + definition)[:i[0]])
	}
	detail := map[string]string{"type": strings.ToLower(strings.ReplaceAll(kind, ", ", ","))}
	if regexp.MustCompile(`(?i)not\s+null|primary\s+key`).MatchString(definition) {
		detail["required"] = "yes"
	}
	t.columns[column] = Item{Kind: "column", Key: table + "." + column, File: file, Line: line, Detail: detail}
}

func (s *sqlSchema) alter(file, text, name string, start, end int) {
	t, ok := s.tables[name]
	if !ok {
		return
	}
	offset := start
	for _, part := range splitTop(text[start:end]) {
		def := strings.TrimSpace(part)
		line := lineOf(text, offset+len(part)-len(strings.TrimLeft(part, " \t\r\n")))
		offset += len(part) + 1
		if m := renameColumn.FindStringSubmatch(def); m != nil {
			from, to := sqlName(m[1]), sqlName(m[2])
			if c, ok := t.columns[from]; ok {
				t.remove(from)
				t.set(name, to, c.Detail["type"], file, line)
			}
			continue
		}
		if m := addColumn.FindStringSubmatch(def); m != nil && !notColumn.MatchString(m[1]) {
			t.set(name, sqlName(m[1]), balanced(m[2]), file, line)
			continue
		}
		if m := dropColumn.FindStringSubmatch(def); m != nil && !notColumn.MatchString(m[1]) {
			t.remove(sqlName(m[1]))
			continue
		}
		if m := alterColumn.FindStringSubmatch(def); m != nil {
			if c := sqlName(m[1]); t.columns[c].Key != "" && !regexp.MustCompile(`(?i)^(set|drop)\b`).MatchString(m[2]) {
				t.set(name, c, balanced(m[2]), file, line)
			}
		}
	}
}

func (t *sqlTable) remove(column string) {
	delete(t.columns, column)
	for i, c := range t.order {
		if c == column {
			t.order = append(t.order[:i:i], t.order[i+1:]...)
			return
		}
	}
}

func (s *sqlSchema) items() []Item {
	var out []Item
	for _, name := range s.order {
		t, ok := s.tables[name]
		if !ok {
			continue
		}
		out = append(out, t.item)
		for _, c := range t.order {
			out = append(out, t.columns[c])
		}
	}
	return out
}

// closing returns the offset of the parenthesis that closes the one just before text.
func closing(text string) int {
	depth := 1
	for i, r := range text {
		switch r {
		case '(':
			depth++
		case ')':
			if depth--; depth == 0 {
				return i
			}
		}
	}
	return len(text)
}

// splitTop splits on commas outside parentheses. The parts keep their spaces.
func splitTop(text string) []string {
	var out []string
	depth, start := 0, 0
	for i, r := range text {
		switch r {
		case '(':
			depth++
		case ')':
			depth--
		case ',':
			if depth == 0 {
				out = append(out, text[start:i])
				start = i + 1
			}
		}
	}
	return append(out, text[start:])
}

// balanced drops the parenthesis that closes "ADD (" and "MODIFY (" and joins the spaces.
func balanced(definition string) string {
	definition = strings.Join(strings.Fields(definition), " ")
	if strings.Count(definition, ")") > strings.Count(definition, "(") {
		definition = strings.TrimSuffix(definition, ")")
	}
	return definition
}
