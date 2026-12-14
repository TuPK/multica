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
		{"codex usage window", "You've hit your usage limit. Upgrade to Plus to continue using Codex, or try again later.", true},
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

func TestIsTransientExhaustion(t *testing.T) {
	cases := []struct {
		raw  string
		want bool
	}{
		{"RESOURCE_EXHAUSTED: Quota exceeded for quota group", true},
		{"API error (attempt 3): request failed: 429 Too Many Requests", true},
		{"RESOURCE_EXHAUSTED (429): retry in 1m0.45s", true},
		{"Third-party quota reached. Please switch to Gemini models or upgrade your subscription to increase your limits. Resets in 106h57m50s.", true},
		{"RESOURCE_EXHAUSTED: insufficient credits", false},
		{"model capacity exhausted, retry later", false},
		{"unauthenticated: invalid API key", false},
	}
	for _, tc := range cases {
		if got := IsTransientExhaustion(tc.raw); got != tc.want {
			t.Errorf("IsTransientExhaustion(%q) = %v, want %v", tc.raw, got, tc.want)
		}
	}
}

func TestRetryDelayFromError(t *testing.T) {
	cases := []struct {
		raw  string
		want time.Duration
		ok   bool
	}{
		{"RESOURCE_EXHAUSTED (429): retry in 1m0.45s", 60*time.Second + 450*time.Millisecond, true},
		{"retry after 23s", 23 * time.Second, true},
		{`{"retryDelay": "23s"}`, 23 * time.Second, true},
		{"retry in 500ms", 500 * time.Millisecond, true},
		// Production Antigravity wording (agy, Third-party quota).
		{"Third-party quota reached. Please switch to Gemini models or upgrade your subscription to increase your limits. Resets in 106h57m50s.", 106*time.Hour + 57*time.Minute + 50*time.Second, true},
		{"429 Too Many Requests", 0, false},
		{"retry in soon", 0, false},
	}
	for _, tc := range cases {
		got, ok := RetryDelayFromError(tc.raw)
		if ok != tc.ok || got != tc.want {
			t.Errorf("RetryDelayFromError(%q) = (%s, %v), want (%s, %v)", tc.raw, got, ok, tc.want, tc.ok)
		}
	}
}
