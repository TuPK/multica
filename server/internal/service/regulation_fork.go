package service

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/TuPK/multica/server/internal/catalog"
)

// RegulationRow is one rule of a regulation register: a fixed code, the text, the legal basis and the days it holds.
// ChangedIn is the register version that last added or changed the row.
type RegulationRow struct {
	ID            string
	Topic         string
	Key           string
	Text          string
	Value         json.RawMessage
	Basis         []RegulationBasis
	EffectiveFrom time.Time
	EffectiveTo   *time.Time
	CheckedAt     time.Time
	Supersedes    []string
	ChangedIn     string
	Status        string
}

// RegulationBasis names the document a row rests on.
type RegulationBasis struct {
	Doc     string `json:"doc"`
	Article string `json:"article,omitempty"`
	URL     string `json:"url"`
}

// Regulation is one register as built into the catalog.
type Regulation struct {
	ID           string
	Version      string
	Jurisdiction string
	Domain       string
	AsOf         time.Time
	Rows         []RegulationRow
}

// RowCitation is a row code a piece of work cites, with the register version it names after "@", if any.
type RowCitation struct {
	Code    string
	Version string
}

const rowStatusWithdrawn = "withdrawn"

// The wire form of regulations.json. Dates are days (YYYY-MM-DD), which time.Time does not decode by itself.
type regulationWire struct {
	Version      string `json:"version"`
	AsOf         string `json:"as_of"`
	Jurisdiction string `json:"jurisdiction"`
	Domain       string `json:"domain"`
	Rows         []struct {
		ID            string            `json:"id"`
		Topic         string            `json:"topic"`
		Key           string            `json:"key"`
		Text          string            `json:"text"`
		Value         json.RawMessage   `json:"value"`
		Basis         []RegulationBasis `json:"basis"`
		EffectiveFrom string            `json:"effective_from"`
		EffectiveTo   *string           `json:"effective_to"`
		CheckedAt     string            `json:"checked_at"`
		Supersedes    []string          `json:"supersedes"`
		ChangedIn     string            `json:"changed_in"`
		Status        string            `json:"status"`
	} `json:"rows"`
}

func parseRegulationDay(s string) (time.Time, error) {
	return time.Parse("2006-01-02", s)
}

// LoadRegulations reads regulations.json. Empty input (a catalog that is not built) gives no registers.
func LoadRegulations(raw []byte) (map[string]Regulation, error) {
	out := map[string]Regulation{}
	if len(raw) == 0 {
		return out, nil
	}
	var wire map[string]regulationWire
	if err := json.Unmarshal(raw, &wire); err != nil {
		return nil, fmt.Errorf("regulations: %w", err)
	}
	for id, reg := range wire {
		asOf, err := parseRegulationDay(reg.AsOf)
		if err != nil {
			return nil, fmt.Errorf("regulation %s as_of: %w", id, err)
		}
		rows := make([]RegulationRow, 0, len(reg.Rows))
		for _, r := range reg.Rows {
			from, err := parseRegulationDay(r.EffectiveFrom)
			if err != nil {
				return nil, fmt.Errorf("regulation %s row %s effective_from: %w", id, r.ID, err)
			}
			checked, err := parseRegulationDay(r.CheckedAt)
			if err != nil {
				return nil, fmt.Errorf("regulation %s row %s checked_at: %w", id, r.ID, err)
			}
			row := RegulationRow{
				ID: r.ID, Topic: r.Topic, Key: r.Key, Text: r.Text, Value: r.Value, Basis: r.Basis,
				EffectiveFrom: from, CheckedAt: checked, Supersedes: r.Supersedes, ChangedIn: r.ChangedIn, Status: r.Status,
			}
			if r.EffectiveTo != nil {
				to, err := parseRegulationDay(*r.EffectiveTo)
				if err != nil {
					return nil, fmt.Errorf("regulation %s row %s effective_to: %w", id, r.ID, err)
				}
				row.EffectiveTo = &to
			}
			rows = append(rows, row)
		}
		out[id] = Regulation{ID: id, Version: reg.Version, Jurisdiction: reg.Jurisdiction, Domain: reg.Domain, AsOf: asOf, Rows: rows}
	}
	return out, nil
}

var (
	regulationsOnce sync.Once
	regulationsData map[string]Regulation
)

// regulationsOverride replaces the catalog's registers. Only the test route of a server started with
// DELEGORA_TEST_ROUTES=1 sets it (the profession-pack E2E publishes fake registers through it); production never does.
var regulationsOverride atomic.Pointer[map[string]Regulation]

// SetRegulationsOverride serves regs in place of the catalog's registers; nil restores the catalog.
func SetRegulationsOverride(regs map[string]Regulation) {
	if regs == nil {
		regulationsOverride.Store(nil)
		return
	}
	regulationsOverride.Store(&regs)
}

// Regulations reads the registers the catalog builds, once. A catalog that is not built, or a file that does not
// parse, gives none; the build check catches the file.
func Regulations() map[string]Regulation {
	if o := regulationsOverride.Load(); o != nil {
		return *o
	}
	regulationsOnce.Do(func() {
		var err error
		regulationsData, err = LoadRegulations(catalog.RegulationsJSON())
		if err != nil {
			slog.Error("regulation registers are unreadable", "error", err)
			regulationsData = map[string]Regulation{}
		}
	})
	return regulationsData
}

// RowsAt returns the rows that hold on the calendar day of `day`, in register order. A withdrawn row never holds.
func (r Regulation) RowsAt(day time.Time) []RegulationRow {
	d := time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, time.UTC)
	var out []RegulationRow
	for _, row := range r.Rows {
		if row.Status == rowStatusWithdrawn || d.Before(row.EffectiveFrom) {
			continue
		}
		if row.EffectiveTo != nil && d.After(*row.EffectiveTo) {
			continue
		}
		out = append(out, row)
	}
	return out
}

// Row returns the row with the given code, withdrawn or not.
func (r Regulation) Row(id string) (RegulationRow, bool) {
	for _, row := range r.Rows {
		if row.ID == id {
			return row, true
		}
	}
	return RegulationRow{}, false
}

// ChangedSince returns the rows added, changed or withdrawn after the given register version. A workspace that
// missed a version still sees every row that changed in it, because the comparison is per row, not per version.
func (r Regulation) ChangedSince(version string) []RegulationRow {
	var out []RegulationRow
	for _, row := range r.Rows {
		if CompareSemver(row.ChangedIn, version) > 0 {
			out = append(out, row)
		}
	}
	return out
}

var semverPattern = regexp.MustCompile(`^(\d+)\.(\d+)\.(\d+)(?:-([0-9A-Za-z.-]+))?$`)

// CompareSemver orders two semantic versions: -1, 0 or 1. A pre-release sorts before its release. Invalid input
// is compared as the lowest version, so a malformed row never reads as newer than a register.
func CompareSemver(a, b string) int {
	ma := semverPattern.FindStringSubmatch(a)
	mb := semverPattern.FindStringSubmatch(b)
	if ma == nil || mb == nil {
		switch {
		case ma == nil && mb == nil:
			return 0
		case ma == nil:
			return -1
		default:
			return 1
		}
	}
	for i := 1; i <= 3; i++ {
		x, _ := strconv.Atoi(ma[i])
		y, _ := strconv.Atoi(mb[i])
		if x != y {
			if x < y {
				return -1
			}
			return 1
		}
	}
	pa, pb := ma[4], mb[4]
	switch {
	case pa == pb:
		return 0
	case pa == "":
		return 1
	case pb == "":
		return -1
	}
	return comparePrerelease(pa, pb)
}

// comparePrerelease orders dot-separated pre-release identifiers: numbers by value, text by bytes, numbers first.
func comparePrerelease(a, b string) int {
	as, bs := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < len(as) && i < len(bs); i++ {
		x, errX := strconv.Atoi(as[i])
		y, errY := strconv.Atoi(bs[i])
		switch {
		case errX == nil && errY == nil:
			if x != y {
				if x < y {
					return -1
				}
				return 1
			}
		case errX == nil:
			return -1
		case errY == nil:
			return 1
		case as[i] != bs[i]:
			if as[i] < bs[i] {
				return -1
			}
			return 1
		}
	}
	switch {
	case len(as) < len(bs):
		return -1
	case len(as) > len(bs):
		return 1
	}
	return 0
}

// codeAt returns the byte positions where code occurs in text as a whole code: the characters around it are not
// letters, digits or hyphens, so TST-012 does not match inside TST-0123 or XTST-012.
func codeAt(text, code string) []int {
	var out []int
	if code == "" {
		return out
	}
	for offset := 0; ; {
		i := strings.Index(text[offset:], code)
		if i < 0 {
			return out
		}
		start := offset + i
		end := start + len(code)
		before, after := true, true
		if start > 0 {
			r, _ := utf8.DecodeLastRuneInString(text[:start])
			before = !isCodeRune(r)
		}
		if end < len(text) {
			r, _ := utf8.DecodeRuneInString(text[end:])
			after = !isCodeRune(r)
		}
		if before && after {
			out = append(out, start)
		}
		offset = end
	}
}

func isCodeRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-'
}

// MatchRowCode reports whether text cites the row code as a whole code.
func MatchRowCode(text, code string) bool {
	return len(codeAt(text, code)) > 0
}

// citedVersion reads the "@<version>" that may follow a row code, when it is a semantic version.
func citedVersion(text string, end int) string {
	if end >= len(text) || text[end] != '@' {
		return ""
	}
	rest := text[end+1:]
	n := 0
	for n < len(rest) && (rest[n] == '.' || rest[n] == '-' || (rest[n] >= '0' && rest[n] <= '9') || (rest[n] >= 'a' && rest[n] <= 'z') || (rest[n] >= 'A' && rest[n] <= 'Z')) {
		n++
	}
	candidate := strings.TrimRight(rest[:n], ".")
	if semverPattern.MatchString(candidate) {
		return candidate
	}
	return ""
}

// CitedCodes returns the row codes of the register that text cites, in the order they appear, each with the version
// it names after "@" (`HKD-012@1.0.0`). A code cited twice with the same version is listed once.
func CitedCodes(text string, reg Regulation) []RowCitation {
	type found struct {
		at       int
		citation RowCitation
	}
	var hits []found
	for _, row := range reg.Rows {
		for _, at := range codeAt(text, row.ID) {
			hits = append(hits, found{at: at, citation: RowCitation{Code: row.ID, Version: citedVersion(text, at+len(row.ID))}})
		}
	}
	sort.SliceStable(hits, func(i, j int) bool { return hits[i].at < hits[j].at })
	seen := map[RowCitation]bool{}
	var out []RowCitation
	for _, h := range hits {
		if seen[h.citation] {
			continue
		}
		seen[h.citation] = true
		out = append(out, h.citation)
	}
	return out
}
