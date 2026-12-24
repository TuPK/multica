package sdlcaudit

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Matches reports whether every condition ("key=value" or "key>=number") holds for the
// profile's scope. A key the scope does not state is returned in unknown and does not match.
func (p Profile) Matches(when []string) (ok bool, unknown []string) {
	ok = true
	for _, cond := range when {
		key, want, atLeast := strings.Cut(cond, ">=")
		if !atLeast {
			key, want, _ = strings.Cut(cond, "=")
		}
		key, want = strings.TrimSpace(key), strings.TrimSpace(want)
		have, stated := p.Scope[key]
		if !stated {
			unknown = append(unknown, key)
			ok = false
			continue
		}
		if atLeast {
			h, err1 := strconv.ParseFloat(have, 64)
			w, err2 := strconv.ParseFloat(want, 64)
			ok = ok && err1 == nil && err2 == nil && h >= w
		} else {
			ok = ok && have == want
		}
	}
	return ok, unknown
}

// applies combines when and skip_when. The reason names the condition that excluded the subject.
func (p Profile) applies(when, skipWhen []string) (bool, string) {
	if ok, unknown := p.Matches(when); !ok {
		reason := "applies only when " + strings.Join(when, ", ")
		if len(unknown) > 0 {
			reason += " (scope does not state " + strings.Join(unknown, ", ") + ")"
		}
		return false, reason
	}
	if len(skipWhen) > 0 {
		if ok, _ := p.Matches(skipWhen); ok {
			return false, "does not apply when " + strings.Join(skipWhen, ", ")
		}
	}
	return true, ""
}

var versionNumber = regexp.MustCompile(`\d+(?:\.\d+)*`)

// ChangeLevel compares two version labels: "major", "minor", "patch", or "" when either
// is missing, unparsable, or they are equal.
func ChangeLevel(baseline, target string) string {
	a, b := versionParts(baseline), versionParts(target)
	if a == nil || b == nil || slices.Equal(a, b) {
		return ""
	}
	switch {
	case a[0] != b[0]:
		return "major"
	case a[1] != b[1]:
		return "minor"
	default:
		return "patch"
	}
}

func versionParts(v string) []int {
	m := versionNumber.FindString(v)
	if m == "" || !strings.Contains(m, ".") {
		return nil
	}
	parts := make([]int, 0, 4)
	for s := range strings.SplitSeq(m, ".") {
		n, err := strconv.Atoi(s)
		if err != nil {
			return nil
		}
		parts = append(parts, n)
	}
	for len(parts) < 3 {
		parts = append(parts, 0)
	}
	return parts
}
