package audit

import (
	"strings"
	"testing"
)

func TestOriginCutsAndCleans(t *testing.T) {
	o := NewOrigin("203.0.113.5", strings.Repeat("é", 250)+"\n", "req-1.a_b")
	if got := len([]rune(o.UserAgent)); got != MaxUserAgentChars {
		t.Errorf("user agent = %d chars, want %d", got, MaxUserAgentChars)
	}
	if o.RequestID != "req-1.a_b" || o.IP != "203.0.113.5" {
		t.Errorf("origin = %+v", o)
	}
	if got := NewOrigin("", "a\x00b\nc", "").UserAgent; got != "abc" {
		t.Errorf("control characters kept: %q", got)
	}
}

// A request id that is not a short token is replaced, so caller text never reaches the trail.
func TestOriginReplacesAnUnsafeRequestID(t *testing.T) {
	seen := map[string]bool{}
	for _, in := range []string{"", "has space", "x;drop", strings.Repeat("a", 65), "tên"} {
		id := NewOrigin("", "", in).RequestID
		if id == in || len(id) != 32 || seen[id] {
			t.Errorf("request id %q -> %q", in, id)
		}
		seen[id] = true
	}
}

func TestOriginApply(t *testing.T) {
	e := NewOrigin("10.0.0.1", "ua", "r1").Apply(Entry{Action: "x"})
	if e.IP != "10.0.0.1" || e.UserAgent != "ua" || e.RequestID != "r1" || e.Action != "x" {
		t.Errorf("entry = %+v", e)
	}
}
