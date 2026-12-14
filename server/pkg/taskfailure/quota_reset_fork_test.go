package taskfailure

import (
	"testing"
	"time"
)

func TestIsWindowLimit(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		want bool
	}{
		{"session window", "You've hit your session limit · resets 2pm (UTC)", true},
		{"weekly window", "You've hit your weekly limit · resets Nov 3, 9am (UTC)", true},
		{"five hour window", "You've hit your 5-hour limit · resets 2:40pm (Asia/Ho_Chi_Minh)", true},
		{"curly apostrophe", "You’ve hit your 5-hour limit · resets 2:40pm (UTC)", true},
		{"monthly cap is not a window", "You've hit your monthly usage limit", false},
		{"balance is not a window", "You've hit your session limit; insufficient balance", false},
		{"credits are not a window", "You've hit your weekly limit, credits exhausted", false},
		{"bare usage limit", "usage limit reached", false},
		{"unrelated text", "rate limit exceeded", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := IsWindowLimit(tc.raw); got != tc.want {
				t.Fatalf("IsWindowLimit(%q) = %v, want %v", tc.raw, got, tc.want)
			}
		})
	}
}

func TestResetTimeFromError(t *testing.T) {
	utc := time.UTC
	hcm, err := time.LoadLocation("Asia/Ho_Chi_Minh")
	if err != nil {
		t.Fatalf("load zone: %v", err)
	}
	cases := []struct {
		name string
		raw  string
		now  time.Time
		want time.Time
		ok   bool
	}{
		{
			name: "same day, later hour",
			raw:  "You've hit your session limit · resets 2pm (UTC)",
			now:  time.Date(2026, 12, 14, 10, 0, 0, 0, utc),
			want: time.Date(2026, 12, 14, 14, 0, 0, 0, utc),
			ok:   true,
		},
		{
			name: "hour already passed rolls to next day",
			raw:  "You've hit your session limit · resets 2pm (UTC)",
			now:  time.Date(2026, 12, 14, 15, 0, 0, 0, utc),
			want: time.Date(2026, 12, 15, 14, 0, 0, 0, utc),
			ok:   true,
		},
		{
			name: "minutes and a named zone",
			raw:  "You've hit your 5-hour limit · resets 2:40pm (Asia/Ho_Chi_Minh)",
			now:  time.Date(2026, 12, 14, 0, 0, 0, 0, utc),
			want: time.Date(2026, 12, 14, 14, 40, 0, 0, hcm),
			ok:   true,
		},
		{
			name: "12am is midnight",
			raw:  "You've hit your session limit · resets 12am (UTC)",
			now:  time.Date(2026, 12, 14, 10, 0, 0, 0, utc),
			want: time.Date(2026, 12, 15, 0, 0, 0, 0, utc),
			ok:   true,
		},
		{
			name: "dated reset",
			raw:  "You've hit your weekly limit · resets Dec 18, 9am (UTC)",
			now:  time.Date(2026, 12, 14, 10, 0, 0, 0, utc),
			want: time.Date(2026, 12, 18, 9, 0, 0, 0, utc),
			ok:   true,
		},
		{
			name: "dated reset already passed a year ago rolls to next year",
			raw:  "You've hit your weekly limit · resets Nov 3, 9am (UTC)",
			now:  time.Date(2026, 12, 14, 10, 0, 0, 0, utc),
			want: time.Date(2027, 11, 3, 9, 0, 0, 0, utc),
			ok:   true,
		},
		{
			name: "no zone is not guessed",
			raw:  "You've hit your session limit · resets 2pm",
			now:  time.Date(2026, 12, 14, 10, 0, 0, 0, utc),
		},
		{
			name: "unknown zone",
			raw:  "You've hit your session limit · resets 2pm (Mars/Olympus)",
			now:  time.Date(2026, 12, 14, 10, 0, 0, 0, utc),
		},
		{
			name: "invalid hour",
			raw:  "You've hit your session limit · resets 13pm (UTC)",
			now:  time.Date(2026, 12, 14, 10, 0, 0, 0, utc),
		},
		{
			name: "no reset clause",
			raw:  "You've hit your session limit",
			now:  time.Date(2026, 12, 14, 10, 0, 0, 0, utc),
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := ResetTimeFromError(tc.raw, tc.now)
			if ok != tc.ok {
				t.Fatalf("ok = %v, want %v (got %v)", ok, tc.ok, got)
			}
			if ok && !got.Equal(tc.want) {
				t.Fatalf("reset = %s, want %s", got.Format(time.RFC3339), tc.want.Format(time.RFC3339))
			}
		})
	}
}
