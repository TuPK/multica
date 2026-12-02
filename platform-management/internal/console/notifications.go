package console

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/TuPK/multica/platform-management/internal/notification"
	"github.com/TuPK/multica/platform-management/internal/platformauth"
)

// Notifications: the bell of the console. Every signed-in staff member reads
// and marks only their own notices, so the recipient is the staff identity of
// the request and never a path or body value.

// Notifications is the notice service of the console. *notification.Service is one.
type Notifications interface {
	List(ctx context.Context, recipient string, limit int32) ([]notification.Notification, error)
	UnreadCount(ctx context.Context, recipient string) (int64, error)
	MarkRead(ctx context.Context, recipient, noticeID string) (bool, error)
	MarkAllRead(ctx context.Context, recipient string) (int64, error)
}

type notificationJSON struct {
	ID          string    `json:"id"`
	Kind        string    `json:"kind"`
	Title       string    `json:"title"`
	Destination string    `json:"destination"`
	Read        bool      `json:"read"`
	CreatedAt   time.Time `json:"created_at"`
}

// staffUserID returns the id of the staff member who sent the request.
func staffUserID(r *http.Request) (string, error) {
	id, ok := platformauth.IdentityFrom(r.Context())
	if !ok {
		return "", errors.New("no staff identity in the request context")
	}
	return id.UserID, nil
}

// listNotifications returns the newest notices of the signed-in staff member.
func (h *Handler) listNotifications(w http.ResponseWriter, r *http.Request) {
	me, err := staffUserID(r)
	if err != nil {
		h.fail(w, r, "list notifications", err)
		return
	}
	rows, err := h.Notifications.List(r.Context(), me, notification.ListLimit)
	if err != nil {
		h.fail(w, r, "list notifications", err)
		return
	}
	out := make([]notificationJSON, len(rows))
	for i, n := range rows {
		out[i] = notificationJSON{
			ID: n.ID, Kind: n.Kind, Title: n.Title, Destination: n.Destination,
			Read: n.Read, CreatedAt: n.CreatedAt,
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"notifications": out})
}

// unreadNotificationCount returns how many notices of the signed-in staff member are unread.
func (h *Handler) unreadNotificationCount(w http.ResponseWriter, r *http.Request) {
	me, err := staffUserID(r)
	if err != nil {
		h.fail(w, r, "count unread notifications", err)
		return
	}
	n, err := h.Notifications.UnreadCount(r.Context(), me)
	if err != nil {
		h.fail(w, r, "count unread notifications", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"unread": n})
}

// markNotificationRead marks one notice of the signed-in staff member as read.
// Another member's notice answers 404, as a notice that does not exist does.
func (h *Handler) markNotificationRead(w http.ResponseWriter, r *http.Request) {
	id, apiErr := pathID(r, "id")
	if apiErr != nil {
		writeError(w, apiErr)
		return
	}
	me, err := staffUserID(r)
	if err != nil {
		h.fail(w, r, "mark notification read", err)
		return
	}
	found, err := h.Notifications.MarkRead(r.Context(), me, id)
	if err != nil {
		h.fail(w, r, "mark notification read", err)
		return
	}
	if !found {
		writeError(w, notFound())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// markAllNotificationsRead marks every unread notice of the signed-in staff member as read.
func (h *Handler) markAllNotificationsRead(w http.ResponseWriter, r *http.Request) {
	me, err := staffUserID(r)
	if err != nil {
		h.fail(w, r, "mark all notifications read", err)
		return
	}
	n, err := h.Notifications.MarkAllRead(r.Context(), me)
	if err != nil {
		h.fail(w, r, "mark all notifications read", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"marked": n})
}
