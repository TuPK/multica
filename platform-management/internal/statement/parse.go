// Package statement reads a bank statement CSV and matches its incoming
// transfers against orders and payment notices. It is pure: no database, no
// network, no files beyond the reader it is given.
package statement

import (
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/TuPK/multica/platform-management/internal/billing"
)

// Location is the time zone statement dates and day totals are read in.
var Location = mustLocation("Asia/Ho_Chi_Minh", 7*3600)

func mustLocation(name string, offset int) *time.Location {
	if loc, err := time.LoadLocation(name); err == nil {
		return loc
	}
	return time.FixedZone(name, offset)
}

// Columns names the CSV header cells that hold each field.
type Columns struct {
	Date, Amount, Description, Reference string
}

// DefaultColumns are the header names used when no flag overrides them.
var DefaultColumns = Columns{Date: "date", Amount: "amount", Description: "description", Reference: "reference"}

// Txn is one incoming transfer. Description and Reference are already masked.
type Txn struct {
	Line        int
	Day         string // YYYY-MM-DD in Location
	Amount      int64
	Description string
	Reference   string
	Code        string // transfer code found in the description, or ""
	CodeErr     error  // set when the description holds two different codes
}

// Result is the outcome of Parse.
type Result struct {
	Txns     []Txn
	Outgoing int // rows skipped because the amount is negative
}

// LineError is a problem in one CSV row.
type LineError struct {
	Line int
	Msg  string
}

func (e LineError) Error() string { return fmt.Sprintf("dòng %d: %s", e.Line, e.Msg) }

var digitRun = regexp.MustCompile(`\d{6,}`)

// Mask hides every run of six or more digits except its last four.
func Mask(s string) string {
	return digitRun.ReplaceAllStringFunc(s, func(m string) string { return "****" + m[len(m)-4:] })
}

var dateLayouts = []string{
	"2006-01-02", "02/01/2006", "2/1/2006", "02-01-2006",
	"2006-01-02 15:04:05", "02/01/2006 15:04:05", "02/01/2006 15:04",
	"2006-01-02T15:04:05",
}

// ParseDay returns the YYYY-MM-DD day of a statement date cell. Day-first
// (dd/mm/yyyy) is assumed for slash dates.
func ParseDay(s string) (string, error) {
	s = strings.TrimSpace(s)
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t.In(Location).Format("2006-01-02"), nil
	}
	for _, l := range dateLayouts {
		if t, err := time.ParseInLocation(l, s, Location); err == nil {
			return t.Format("2006-01-02"), nil
		}
	}
	return "", fmt.Errorf("ngày %q không đọc được", s)
}

// ParseAmount reads a whole-unit amount written with commas, dots, or both as
// separators ("1,234,500", "1.234.500", "1.234.500,00", "1234500.00"). A
// leading minus gives a negative number. A fraction other than zero is an error.
func ParseAmount(s string) (int64, error) {
	s = strings.NewReplacer(" ", "", "\u00a0", "", "'", "").Replace(strings.TrimSpace(s))
	if s == "" {
		return 0, errors.New("số tiền trống")
	}
	neg := false
	switch s[0] {
	case '-':
		neg, s = true, s[1:]
	case '+':
		s = s[1:]
	}
	if s == "" || s[0] < '0' || s[0] > '9' {
		return 0, fmt.Errorf("số tiền %q không đọc được", s)
	}
	last := strings.LastIndexAny(s, ",.")
	intPart, frac := s, ""
	if last >= 0 {
		after := s[last+1:]
		sep := s[last]
		multiple := strings.Count(s, string(sep)) > 1
		mixed := strings.ContainsRune(s, ',') && strings.ContainsRune(s, '.')
		// A single separator followed by exactly three digits is a thousands
		// separator; anything else after the last separator is a fraction.
		if mixed || (!multiple && len(after) != 3) {
			intPart, frac = s[:last], after
		}
	}
	intPart = strings.NewReplacer(",", "", ".", "").Replace(intPart)
	if strings.Trim(frac, "0") != "" {
		return 0, fmt.Errorf("số tiền %q có phần lẻ", s)
	}
	n, err := strconv.ParseInt(intPart, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("số tiền %q không đọc được", s)
	}
	if neg {
		n = -n
	}
	return n, nil
}

// Parse reads the statement. Rows with a negative or zero amount are skipped
// (money out). Every unreadable row is reported with its line number; when any
// row is unreadable no Result is returned.
func Parse(r io.Reader, cols Columns, delimiter rune) (Result, error) {
	raw, err := io.ReadAll(r)
	if err != nil {
		return Result{}, err
	}
	raw = bytes.TrimPrefix(raw, []byte("\xef\xbb\xbf"))
	cr := csv.NewReader(bytes.NewReader(raw))
	cr.Comma = delimiter
	cr.FieldsPerRecord = -1
	cr.LazyQuotes = true
	header, err := cr.Read()
	if err != nil {
		return Result{}, errors.New("dòng 1: không đọc được dòng tiêu đề")
	}
	idx := map[string]int{}
	for i, h := range header {
		idx[strings.ToLower(strings.TrimSpace(h))] = i
	}
	find := func(name string) int {
		if i, ok := idx[strings.ToLower(strings.TrimSpace(name))]; ok {
			return i
		}
		return -1
	}
	iDate, iAmount, iDesc, iRef := find(cols.Date), find(cols.Amount), find(cols.Description), find(cols.Reference)
	var missing []string
	for _, c := range []struct {
		name string
		i    int
	}{{cols.Date, iDate}, {cols.Amount, iAmount}, {cols.Description, iDesc}, {cols.Reference, iRef}} {
		if c.i < 0 {
			missing = append(missing, strconv.Quote(c.name))
		}
	}
	if len(missing) > 0 {
		return Result{}, fmt.Errorf("dòng 1: thiếu cột %s trong tiêu đề", strings.Join(missing, ", "))
	}
	need := max(iDate, iAmount, iDesc, iRef) + 1

	var res Result
	var errs []error
	for {
		rec, err := cr.Read()
		if err == io.EOF {
			break
		}
		line, _ := cr.FieldPos(0)
		if err != nil {
			errs = append(errs, LineError{line, "CSV sai định dạng"})
			continue
		}
		if len(rec) < need {
			errs = append(errs, LineError{line, fmt.Sprintf("thiếu cột: có %d, cần ít nhất %d", len(rec), need)})
			continue
		}
		amount, aerr := ParseAmount(rec[iAmount])
		day, derr := ParseDay(rec[iDate])
		if aerr != nil {
			errs = append(errs, LineError{line, aerr.Error()})
			continue
		}
		if amount <= 0 {
			res.Outgoing++
			continue
		}
		if derr != nil {
			errs = append(errs, LineError{line, derr.Error()})
			continue
		}
		t := Txn{Line: line, Day: day, Amount: amount, Description: Mask(strings.TrimSpace(rec[iDesc])), Reference: Mask(strings.TrimSpace(rec[iRef]))}
		// The code is read from the raw note, before masking could cut its digits.
		t.Code, t.CodeErr = billing.ExtractTransferCode(rec[iDesc])
		res.Txns = append(res.Txns, t)
	}
	if len(errs) > 0 {
		return Result{}, errors.Join(errs...)
	}
	return res, nil
}
