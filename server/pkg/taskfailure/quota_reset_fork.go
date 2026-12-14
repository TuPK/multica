package taskfailure

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// windowLimitRe matches the message an agent CLI prints when one of its
// subscription usage windows is exhausted: "You've hit your 5-hour limit",
// "You've hit your session limit", "You've hit your weekly limit" (Claude Code),
// and "You've hit your usage limit" (Codex).
var windowLimitRe = regexp.MustCompile(`(?i)(hit|reached) your (\d+-hour |session |weekly |daily |usage )?limit`)

// exhaustionRe matches the provider wording for a rejected request that a later
// attempt can succeed on: Gemini-style RESOURCE_EXHAUSTED, "Quota exceeded",
// "Third-party quota reached" (Antigravity agy), HTTP 429 and "Too Many Requests".
var exhaustionRe = regexp.MustCompile(`(?i)RESOURCE_EXHAUSTED|quota exceeded|third-party quota|too many requests|\b429\b`)

// retryDelayRe matches the delay a CLI states before the limit reopens: "retry
// in 1m0.45s", "retry after 23s", a "retryDelay": "23s" field, or Antigravity's
// "Resets in 106h57m50s".
var retryDelayRe = regexp.MustCompile(`(?i)(?:retry (?:in|after)|resets in|retrydelay["']?\s*[:=]\s*["']?)\s*((?:\d+(?:\.\d+)?(?:ns|us|µs|ms|s|m|h))+)`)

// nonWindowQuotaRe marks quota messages that do not reset on their own: a
// monthly cap, a prepaid balance or credits. Waiting does not clear these.
var nonWindowQuotaRe = regexp.MustCompile(`(?i)monthly|credit|balance|insufficient|\b402\b`)

// resetClauseRe matches the reset clause a window limit prints, in the forms
// "resets 2:40pm (Asia/Ho_Chi_Minh)" and "resets Nov 3, 9am (UTC)". Group 1 is
// the month name, 2 the day, 3 the hour, 4 the minute, 5 am/pm, 6 the zone.
var resetClauseRe = regexp.MustCompile(`(?i)resets\s+(?:([a-z]{3})\s+(\d{1,2}),?\s+(?:at\s+)?)?(\d{1,2})(?::(\d{2}))?\s*(am|pm)\s*\(([^)]+)\)`)

// IsWindowLimit reports whether errText says a subscription usage window is
// exhausted and will reopen by itself. Billing and balance limits return false:
// they need a top-up, so a retry cannot help.
func IsWindowLimit(errText string) bool {
	return windowLimitRe.MatchString(errText) && !nonWindowQuotaRe.MatchString(errText)
}

// IsTransientExhaustion reports whether errText is a rate or quota rejection
// that clears by itself after a delay, not a billing or balance limit.
func IsTransientExhaustion(errText string) bool {
	return exhaustionRe.MatchString(errText) && !nonWindowQuotaRe.MatchString(errText)
}

// RetryDelayFromError returns the delay the CLI states before a retry, such as
// "retry in 1m0.45s". It returns false when the message names no delay.
func RetryDelayFromError(errText string) (time.Duration, bool) {
	m := retryDelayRe.FindStringSubmatch(errText)
	if m == nil {
		return 0, false
	}
	d, err := time.ParseDuration(m[1])
	if err != nil || d <= 0 {
		return 0, false
	}
	return d, true
}

// ResetTimeFromError reads the reset clause of a window-limit message and
// returns the next instant it names after now. A message whose zone is missing
// or unknown returns false: guessing a zone would move the wake-up by hours.
func ResetTimeFromError(errText string, now time.Time) (time.Time, bool) {
	m := resetClauseRe.FindStringSubmatch(errText)
	if m == nil {
		return time.Time{}, false
	}
	loc, ok := resetZone(m[6])
	if !ok {
		return time.Time{}, false
	}
	hour, err := parseHour12(m[3], m[5])
	if err != nil {
		return time.Time{}, false
	}
	minute := 0
	if m[4] != "" {
		minute, err = strconv.Atoi(m[4])
		if err != nil || minute > 59 {
			return time.Time{}, false
		}
	}
	local := now.In(loc)
	year, month, day := local.Date()
	if m[1] != "" {
		parsed, err := time.Parse("Jan", strings.ToUpper(m[1][:1])+strings.ToLower(m[1][1:]))
		if err != nil {
			return time.Time{}, false
		}
		d, err := strconv.Atoi(m[2])
		if err != nil || d < 1 || d > 31 {
			return time.Time{}, false
		}
		month, day = parsed.Month(), d
	}
	candidate := time.Date(year, month, day, hour, minute, 0, 0, loc)
	if m[1] != "" && candidate.Before(now.Add(-24*time.Hour)) {
		candidate = candidate.AddDate(1, 0, 0)
	}
	if m[1] == "" && !candidate.After(now) {
		candidate = candidate.AddDate(0, 0, 1)
	}
	return candidate, true
}

func resetZone(name string) (*time.Location, bool) {
	switch strings.ToUpper(strings.TrimSpace(name)) {
	case "UTC", "GMT":
		return time.UTC, true
	}
	loc, err := time.LoadLocation(strings.TrimSpace(name))
	if err != nil {
		return nil, false
	}
	return loc, true
}

func parseHour12(hourText, ampm string) (int, error) {
	hour, err := strconv.Atoi(hourText)
	if err != nil || hour < 1 || hour > 12 {
		return 0, fmt.Errorf("hour %q out of range", hourText)
	}
	hour %= 12
	if strings.EqualFold(ampm, "pm") {
		hour += 12
	}
	return hour, nil
}
