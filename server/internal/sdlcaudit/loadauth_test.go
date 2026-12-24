package sdlcaudit

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func at(t *testing.T, text string) time.Time {
	t.Helper()
	v, err := time.Parse(time.RFC3339, text)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func grant(t *testing.T, edits ...string) LoadGrant {
	t.Helper()
	g, err := ParseGrant(strings.NewReplacer(edits...).Replace(GrantTemplate))
	if err != nil {
		t.Fatal(err)
	}
	return g
}

func TestGrantTable(t *testing.T) {
	test := LoadTest{Kind: "load", Users: 200, RampUpSec: 60, HoldSec: 540}
	const host, evening = "test.shop.example.com:443", "2027-03-01T21:00:00+07:00"
	night := []string{"20:00-23:00", "22:00-02:00"}
	for name, c := range map[string]struct {
		edits     []string
		host, now string
		users     int
		hold      int
		want      string
	}{
		"allowed":                   {nil, host, evening, 200, 540, ""},
		"host with its port":        {[]string{"example.com", "example.com:8443"}, "test.shop.example.com:8443", evening, 1, 1, ""},
		"another port":              {nil, "test.shop.example.com:8443", evening, 1, 1, "máy chủ"},
		"another host":              {nil, "shop.example.com:443", evening, 1, 1, "máy chủ"},
		"host with a longer name":   {nil, "test.shop.example.com.evil.io:443", evening, 1, 1, "máy chủ"},
		"too many users":            {nil, host, evening, 201, 540, "201 người dùng"},
		"too long":                  {nil, host, evening, 200, 91 * 60, "tối đa 90"},
		"last day":                  {nil, host, "2027-03-31T21:00:00+07:00", 200, 540, ""},
		"expired":                   {nil, host, "2027-04-01T21:00:00+07:00", 200, 540, "hết hạn"},
		"before the window":         {nil, host, "2027-03-01T19:59:00+07:00", 200, 540, "ngoài khung giờ"},
		"window in its own zone":    {nil, host, "2027-03-01T21:00:00Z", 200, 540, "ngoài khung giờ"},
		"after the window":          {nil, host, "2027-03-01T23:00:00+07:00", 200, 540, "ngoài khung giờ"},
		"does not fit any more":     {nil, host, "2027-03-01T22:55:00+07:00", 200, 540, "chỉ còn 5 phút"},
		"over midnight, before":     {night, host, "2027-03-01T23:30:00+07:00", 200, 540, ""},
		"over midnight, after":      {night, host, "2027-03-02T01:00:00+07:00", 200, 540, ""},
		"over midnight, at daytime": {night, host, "2027-03-02T12:00:00+07:00", 200, 540, "ngoài khung giờ"},
	} {
		test.Users, test.HoldSec = c.users, c.hold
		err := grant(t, c.edits...).Allows(c.host, test, at(t, c.now))
		if c.want == "" && err != nil || c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)) {
			t.Errorf("%s: %v, want %q", name, err, c.want)
		}
	}
}

func TestGrantNeedsEveryField(t *testing.T) {
	for l := range strings.Lines(GrantTemplate) {
		field, _, ok := strings.Cut(l, ":")
		if !ok {
			continue
		}
		if _, err := ParseGrant(strings.Replace(GrantTemplate, strings.TrimSpace(l), "", 1)); err == nil || !strings.Contains(err.Error(), field) {
			t.Errorf("without %s: %v", field, err)
		}
	}
	for _, bad := range [][2]string{{"test.shop.example.com", "*"}, {"200", "-1"}, {"Asia/Ho_Chi_Minh", ""}, {"Asia/Ho_Chi_Minh", "Mars/Base"}, {"23:00", "25:00"}, {"2027-03-31", "31/03/2027"}} {
		if _, err := ParseGrant(strings.Replace(GrantTemplate, bad[0], bad[1], 1)); err == nil {
			t.Errorf("%q was accepted", bad)
		}
	}
	for _, text := range []string{"Please post:\n" + GrantTemplate, "> " + GrantTemplate, ""} {
		if _, err := ParseGrant(text); !errors.Is(err, errNoGrant) {
			t.Errorf("%q: %v", text, err)
		}
	}
	if _, err := ParseGrant("```\n" + GrantTemplate + "\n```"); err != nil {
		t.Error(err)
	}
}

func comment(id, when, text string) GrantComment {
	return GrantComment{ID: id, AuthorType: "member", AuthorID: "m", Content: text, CreatedAt: when}
}

func TestGrantIgnoresAgentComments(t *testing.T) {
	task := "t1"
	agent, byTask := comment("a", "2026-01-02T00:00:00Z", GrantTemplate), comment("b", "2026-01-02T00:00:00Z", GrantTemplate)
	agent.AuthorType, byTask.SourceTaskID = "agent", &task
	if g, err := FindGrant([]GrantComment{agent, byTask}); !errors.Is(err, errNoGrant) {
		t.Errorf("%+v %v", g, err)
	}
}

func TestGrantIgnoresDeletedComments(t *testing.T) {
	c, when := comment("a", "2026-01-02T00:00:00Z", GrantTemplate), "2026-01-03T00:00:00Z"
	c.DeletedAt = &when
	if _, err := FindGrant([]GrantComment{c}); !errors.Is(err, errNoGrant) {
		t.Error(err)
	}
}

func TestNewestGrantWins(t *testing.T) {
	old := comment("old", "2026-01-01T00:00:00Z", GrantTemplate)
	smaller := comment("new", "2026-01-02T00:00:00.5Z", strings.Replace(GrantTemplate, "200", "10", 1))
	revoked := comment("end", "2026-01-03T00:00:00Z", grantTitle+"\nrevoked")
	if g, err := FindGrant([]GrantComment{smaller, old}); err != nil || g.CommentID != "new" || g.MaxUsers != 10 {
		t.Errorf("%+v %v", g, err)
	}
	if _, err := FindGrant([]GrantComment{revoked, smaller, old}); !errors.Is(err, errGrantRevoked) {
		t.Error(err)
	}
	if _, err := FindGrant([]GrantComment{old, comment("typo", "2026-01-04T00:00:00Z", strings.Replace(GrantTemplate, "200", "many", 1))}); err == nil {
		t.Error("an older grant came back")
	}
}
