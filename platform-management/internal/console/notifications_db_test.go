package console

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/TuPK/multica/platform-management/internal/staff"
)

// The bell routes run behind the real staff middleware. Each member sees and
// marks only the notices addressed to them.
func TestDBNotificationsAreTheSignedInMembersOwn(t *testing.T) {
	f := newDBFixture(t)
	adminID, _ := f.staffUser(staff.RoleSystemAdmin)
	otherID, _ := f.staffUser(staff.RoleSystemAdmin)

	mine := f.noticeFor(adminID, "signup_approval", "signup-approvals")
	f.noticeFor(adminID, "quota_request", "quota-requests")
	theirs := f.noticeFor(otherID, "payment_notice", "payment-notices")

	list := f.do(adminID, http.MethodGet, "/api/platform/notifications", "")
	wantStatus(t, list, http.StatusOK)
	var page struct {
		Notifications []struct {
			ID          string `json:"id"`
			Kind        string `json:"kind"`
			Title       string `json:"title"`
			Destination string `json:"destination"`
			Read        bool   `json:"read"`
		} `json:"notifications"`
	}
	if err := json.Unmarshal(list.Body.Bytes(), &page); err != nil {
		t.Fatalf("decode list: %v", err)
	}
	if len(page.Notifications) != 2 {
		t.Fatalf("admin sees %d notices, want its own 2", len(page.Notifications))
	}
	for _, n := range page.Notifications {
		if n.ID == theirs {
			t.Fatalf("admin sees another member's notice %s", theirs)
		}
		if n.Read || n.Title == "" || n.Destination == "" {
			t.Errorf("notice %+v: want unread, with a title and a destination", n)
		}
	}

	if got := f.unreadOf(adminID); got != 2 {
		t.Fatalf("unread = %d, want 2", got)
	}

	// Another member's notice answers 404, as a missing one does.
	wantStatus(t, f.do(adminID, http.MethodPost, "/api/platform/notifications/"+theirs+"/read", ""), http.StatusNotFound)
	wantStatus(t, f.do(adminID, http.MethodPost, "/api/platform/notifications/not-a-uuid/read", ""), http.StatusNotFound)

	wantStatus(t, f.do(adminID, http.MethodPost, "/api/platform/notifications/"+mine+"/read", ""), http.StatusNoContent)
	if got := f.unreadOf(adminID); got != 1 {
		t.Fatalf("unread after marking one = %d, want 1", got)
	}

	all := f.do(adminID, http.MethodPost, "/api/platform/notifications/read-all", "")
	wantStatus(t, all, http.StatusOK)
	var marked struct {
		Marked int64 `json:"marked"`
	}
	if err := json.Unmarshal(all.Body.Bytes(), &marked); err != nil {
		t.Fatalf("decode read-all: %v", err)
	}
	if marked.Marked != 1 {
		t.Errorf("read-all marked %d, want the 1 notice still unread", marked.Marked)
	}
	if got := f.unreadOf(adminID); got != 0 {
		t.Errorf("admin unread after read-all = %d, want 0", got)
	}
	if got := f.unreadOf(otherID); got != 1 {
		t.Errorf("other member's unread = %d after admin's read-all, want 1", got)
	}
}

// noticeFor inserts one unread notice for recipient and returns its id.
func (f *dbFixture) noticeFor(recipient, kind, destination string) string {
	f.t.Helper()
	var id string
	if err := f.pool.QueryRow(context.Background(), `INSERT INTO platform_notification
		(id, recipient_user_id, kind, source_id, title, destination)
		VALUES (gen_random_uuid(), $1, $2, gen_random_uuid()::text, 'Console test notice', $3)
		RETURNING id::text`, recipient, kind, destination).Scan(&id); err != nil {
		f.t.Fatalf("insert notice: %v", err)
	}
	return id
}

// unreadOf returns the unread count the console answers for user.
func (f *dbFixture) unreadOf(user string) int64 {
	f.t.Helper()
	rec := f.do(user, http.MethodGet, "/api/platform/notifications/unread-count", "")
	wantStatus(f.t, rec, http.StatusOK)
	return decodeUnreadCount(f.t, rec)
}

func decodeUnreadCount(t *testing.T, rec *httptest.ResponseRecorder) int64 {
	t.Helper()
	var body struct {
		Unread int64 `json:"unread"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode unread count: %v", err)
	}
	return body.Unread
}
