package sdlcaudit

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata" // Windows has no time zones of its own
)

const grantTitle = "AUDIT LOAD AUTHORIZATION"

// GrantTemplate is the comment a member posts to allow load tests.
const GrantTemplate = grantTitle + `
hosts: test.shop.example.com
max_users: 200
max_minutes: 90
window: 20:00-23:00 Asia/Ho_Chi_Minh
expires: 2027-03-31`

// LoadGrant is a member's permission to put load on an environment.
type LoadGrant struct {
	Hosts      []string  `json:"hosts"`
	MaxUsers   int       `json:"max_users"`
	MaxMinutes int       `json:"max_minutes"`
	Window     string    `json:"window"` // "20:00-23:00"
	Zone       string    `json:"zone"`
	Expires    time.Time `json:"expires"` // the end of the last day
	CommentID  string    `json:"comment_id"`
	AuthorID   string    `json:"author_id"`
}

// GrantComment is a comment as the API returns it. An edit by a task stamps source_task_id
// also on the comment of a member.
type GrantComment struct {
	ID           string  `json:"id"`
	AuthorType   string  `json:"author_type"`
	AuthorID     string  `json:"author_id"`
	Content      string  `json:"content"`
	CreatedAt    string  `json:"created_at"`
	SourceTaskID *string `json:"source_task_id"`
	DeletedAt    *string `json:"deleted_at"`
}

var (
	errNoGrant      = errors.New("chưa có cho phép bắn tải")
	errGrantRevoked = errors.New("cho phép bắn tải đã bị thu hồi")
	windowText      = regexp.MustCompile(`^(\d{1,2}):(\d{2})\s*-\s*(\d{1,2}):(\d{2})$`)
)

// grantLines returns the lines below the title, or ok false when the text is no grant.
// The title must be the first line, so that quoting or mentioning a grant grants nothing.
func grantLines(text string) (lines []string, ok bool) {
	for l := range strings.Lines(text) {
		if l = strings.TrimSpace(l); l != "" && !strings.HasPrefix(l, "```") {
			lines = append(lines, l)
		}
	}
	if len(lines) == 0 || strings.Trim(lines[0], "*#` ") != grantTitle {
		return nil, false
	}
	return lines[1:], true
}

// ParseGrant reads the comment of a member. Every field is needed.
func ParseGrant(text string) (LoadGrant, error) {
	var g LoadGrant
	lines, ok := grantLines(text)
	if !ok {
		return g, errNoGrant
	}
	if len(lines) > 0 && strings.EqualFold(strings.Trim(lines[0], "*` ."), "revoked") {
		return g, errGrantRevoked
	}
	fields := map[string]string{}
	for _, l := range lines {
		if k, v, ok := strings.Cut(strings.TrimLeft(l, "-* "), ":"); ok {
			fields[strings.ToLower(strings.TrimSpace(k))] = strings.TrimSpace(v)
		}
	}
	bad := func(field, want string) error {
		return fmt.Errorf("cho phép bắn tải: %s là %q, cần %s", field, fields[field], want)
	}
	for h := range strings.SplitSeq(fields["hosts"], ",") {
		if h = strings.ToLower(strings.TrimSpace(h)); h != "" {
			g.Hosts = append(g.Hosts, h)
		}
	}
	if len(g.Hosts) == 0 || slices.ContainsFunc(g.Hosts, func(h string) bool { return strings.ContainsAny(h, "/* ") }) {
		return g, bad("hosts", "tên máy chủ, có thể kèm cổng, cách nhau bằng dấu phẩy")
	}
	var err error
	if g.MaxUsers, err = strconv.Atoi(fields["max_users"]); err != nil || g.MaxUsers < 1 {
		return g, bad("max_users", "một số nguyên dương")
	}
	if g.MaxMinutes, err = strconv.Atoi(fields["max_minutes"]); err != nil || g.MaxMinutes < 1 {
		return g, bad("max_minutes", "một số nguyên dương")
	}
	hours, zone, _ := strings.Cut(fields["window"], " ")
	g.Window, g.Zone = hours, strings.TrimSpace(zone)
	loc, err := time.LoadLocation(g.Zone)
	from, to, ok := g.hours()
	if err != nil || g.Zone == "" || g.Zone == "Local" || !ok || from == to {
		return g, bad("window", "giờ và múi giờ như 20:00-23:00 Asia/Ho_Chi_Minh")
	}
	day, err := time.ParseInLocation(time.DateOnly, fields["expires"], loc)
	if err != nil {
		return g, bad("expires", "một ngày như 2027-03-31")
	}
	g.Expires = day.AddDate(0, 0, 1)
	return g, nil
}

// hours returns the window in minutes of a day.
func (g LoadGrant) hours() (from, to int, ok bool) {
	m := windowText.FindStringSubmatch(g.Window)
	if m == nil {
		return 0, 0, false
	}
	var n [4]int
	for i := range n {
		n[i], _ = strconv.Atoi(m[i+1])
	}
	from, to = n[0]*60+n[1], n[2]*60+n[3]
	return from, to, n[1] < 60 && n[3] < 60 && from < 24*60 && to <= 24*60
}

// left is how long tests may still run at now: to the end of the window or of the grant.
func (g LoadGrant) left(now time.Time) (time.Duration, error) {
	if !now.Before(g.Expires) {
		return 0, fmt.Errorf("cho phép bắn tải đã hết hạn sau ngày %s", g.Expires.AddDate(0, 0, -1).Format("02/01/2006"))
	}
	loc, err := time.LoadLocation(g.Zone)
	if err != nil {
		return 0, err
	}
	from, to, ok := g.hours()
	if !ok {
		return 0, fmt.Errorf("khung giờ %q không hợp lệ", g.Window)
	}
	local := now.In(loc)
	at := local.Hour()*60 + local.Minute()
	days := 0
	switch {
	case from < to && (at < from || at >= to), from > to && at < from && at >= to:
		return 0, fmt.Errorf("ngoài khung giờ được bắn tải %s (%s)", g.Window, g.Zone)
	case from > to && at >= from:
		days = 1
	}
	end := time.Date(local.Year(), local.Month(), local.Day()+days, to/60, to%60, 0, 0, loc)
	return min(end.Sub(now), g.Expires.Sub(now)), nil
}

func (t LoadTest) duration() time.Duration {
	return time.Duration(t.RampUpSec+t.HoldSec) * time.Second
}

// Allows returns why the grant does not cover a test of host ("name:port") at now.
func (g LoadGrant) Allows(host string, t LoadTest, now time.Time) error {
	name := strings.TrimSuffix(strings.TrimSuffix(host, ":443"), ":80")
	if !slices.Contains(g.Hosts, host) && !slices.Contains(g.Hosts, name) {
		return fmt.Errorf("cho phép bắn tải không có máy chủ %s", host)
	}
	if t.Users > g.MaxUsers {
		return fmt.Errorf("bài cần %d người dùng, cho phép tối đa %d", t.Users, g.MaxUsers)
	}
	if limit := time.Duration(g.MaxMinutes) * time.Minute; t.duration() > limit {
		return fmt.Errorf("bài cần %s phút, cho phép tối đa %d", number(round(t.duration().Minutes())), g.MaxMinutes)
	}
	left, err := g.left(now)
	if err != nil {
		return err
	}
	if t.duration() > left {
		return fmt.Errorf("bài cần %s phút, khung giờ cho phép chỉ còn %s phút", number(round(t.duration().Minutes())), number(round(left.Minutes())))
	}
	return nil
}

// FindGrant returns the newest grant of a member. A newer one that is revoked or cannot be
// read counts, so that an older one does not come back.
func FindGrant(comments []GrantComment) (LoadGrant, error) {
	var newest *GrantComment
	var at time.Time
	for i, c := range comments {
		if c.AuthorType != "member" || c.SourceTaskID != nil || c.DeletedAt != nil {
			continue
		}
		if _, ok := grantLines(c.Content); !ok {
			continue
		}
		when, _ := time.Parse(time.RFC3339Nano, c.CreatedAt)
		if newest == nil || !when.Before(at) {
			newest, at = &comments[i], when
		}
	}
	if newest == nil {
		return LoadGrant{}, errNoGrant
	}
	g, err := ParseGrant(newest.Content)
	g.CommentID, g.AuthorID = newest.ID, newest.AuthorID
	return g, err
}
