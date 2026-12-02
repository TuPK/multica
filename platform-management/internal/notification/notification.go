// Package notification keeps the notices of the platform console's bell. A
// notice tells one staff member that a queue item waits for a decision. Sweep
// creates the notices by reading the queues, and the console reads and marks
// them. A notice is never deleted: the read flag records that it was handled.
package notification

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/TuPK/multica/platform-management/internal/db"
	"github.com/TuPK/multica/platform-management/internal/staff"
)

// JobName and Interval set how often Sweep runs. A queue item gets its notices
// within one interval of arriving in the queue.
const (
	JobName  = "platform_notification_sweep"
	Interval = time.Minute
)

// ListLimit bounds one answer of List: the newest notices of a staff member.
const ListLimit = 50

// Kinds of notice, as stored in platform_notification.kind.
const (
	KindSignupApproval   = "signup_approval"
	KindPaymentNotice    = "payment_notice"
	KindQuotaRequest     = "quota_request"
	KindDeletionApproval = "deletion_approval"
)

// Notification is one notice as the console shows it. Title is the English
// source text; the console translates it.
type Notification struct {
	ID          string
	Kind        string
	Title       string
	Destination string
	Read        bool
	CreatedAt   time.Time
}

// insertParams are the values every sweep query takes.
type insertParams struct {
	roles       []string
	kind        string
	title       string
	destination string
}

// source is one queue. Its recipients are the active staff whose role may
// decide the queue on every object; staff.RolesWith names them.
type source struct {
	kind        string
	title       string
	destination string
	action      string
	insert      func(ctx context.Context, q *db.Queries, p insertParams) (int64, error)
}

// sources lists the queues the sweep reads, in the order it reads them. Each
// destination is a screen of the console.
var sources = []source{
	{
		kind:        KindSignupApproval,
		title:       "Signup waiting for approval",
		destination: "signup-approvals",
		action:      staff.ActionSignupApprovalsDecide,
		insert: func(ctx context.Context, q *db.Queries, p insertParams) (int64, error) {
			return q.NotifySignupApprovalsPending(ctx, db.NotifySignupApprovalsPendingParams{
				Roles: p.roles, Kind: p.kind, Title: p.title, Destination: p.destination,
			})
		},
	},
	{
		kind:        KindPaymentNotice,
		title:       "Bank transfer notice needs review",
		destination: "payment-notices",
		action:      staff.ActionPaymentsManage,
		insert: func(ctx context.Context, q *db.Queries, p insertParams) (int64, error) {
			return q.NotifyPaymentNoticesNeedReview(ctx, db.NotifyPaymentNoticesNeedReviewParams{
				Roles: p.roles, Kind: p.kind, Title: p.title, Destination: p.destination,
			})
		},
	},
	{
		kind:        KindQuotaRequest,
		title:       "Quota request waiting for a decision",
		destination: "quota-requests",
		action:      staff.ActionQuotaRequestDecide,
		insert: func(ctx context.Context, q *db.Queries, p insertParams) (int64, error) {
			return q.NotifyQuotaRequestsPending(ctx, db.NotifyQuotaRequestsPendingParams{
				Roles: p.roles, Kind: p.kind, Title: p.title, Destination: p.destination,
			})
		},
	},
	{
		kind:        KindDeletionApproval,
		title:       "Deletion waiting for a second approval",
		destination: "approvals",
		action:      staff.ActionApprovalsDecide,
		insert: func(ctx context.Context, q *db.Queries, p insertParams) (int64, error) {
			return q.NotifyDeletionApprovalsAwaiting(ctx, db.NotifyDeletionApprovalsAwaitingParams{
				Roles: p.roles, Kind: p.kind, Title: p.title, Destination: p.destination,
			})
		},
	},
}

// Service reads and writes the notices of the bell.
type Service struct {
	q *db.Queries
}

// New builds the service over pool.
func New(pool db.DBTX) *Service { return &Service{q: db.New(pool)} }

// List returns the newest notices of recipient, up to limit.
func (s *Service) List(ctx context.Context, recipient string, limit int32) ([]Notification, error) {
	id, err := parseID(recipient)
	if err != nil {
		return nil, err
	}
	rows, err := s.q.ListNotifications(ctx, db.ListNotificationsParams{RecipientUserID: id, Limit: limit})
	if err != nil {
		return nil, fmt.Errorf("list notifications: %w", err)
	}
	out := make([]Notification, len(rows))
	for i, r := range rows {
		out[i] = Notification{
			ID:          uuidText(r.ID),
			Kind:        r.Kind,
			Title:       r.Title,
			Destination: r.Destination,
			Read:        r.ReadAt.Valid,
			CreatedAt:   r.CreatedAt.Time,
		}
	}
	return out, nil
}

// UnreadCount returns how many notices of recipient are unread.
func (s *Service) UnreadCount(ctx context.Context, recipient string) (int64, error) {
	id, err := parseID(recipient)
	if err != nil {
		return 0, err
	}
	n, err := s.q.CountUnreadNotifications(ctx, id)
	if err != nil {
		return 0, fmt.Errorf("count unread notifications: %w", err)
	}
	return n, nil
}

// MarkRead marks one notice of recipient as read. It reports false when the
// notice does not exist or belongs to another staff member.
func (s *Service) MarkRead(ctx context.Context, recipient, noticeID string) (bool, error) {
	rid, err := parseID(recipient)
	if err != nil {
		return false, err
	}
	nid, err := parseID(noticeID)
	if err != nil {
		return false, err
	}
	n, err := s.q.MarkNotificationRead(ctx, db.MarkNotificationReadParams{ID: nid, RecipientUserID: rid})
	if err != nil {
		return false, fmt.Errorf("mark notification read: %w", err)
	}
	return n == 1, nil
}

// MarkAllRead marks every unread notice of recipient and returns how many it changed.
func (s *Service) MarkAllRead(ctx context.Context, recipient string) (int64, error) {
	id, err := parseID(recipient)
	if err != nil {
		return 0, err
	}
	n, err := s.q.MarkAllNotificationsRead(ctx, id)
	if err != nil {
		return 0, fmt.Errorf("mark all notifications read: %w", err)
	}
	return n, nil
}

// Sweep creates the notices of every queue item that waits for a decision and
// has none yet, and returns how many it created. Running it again creates
// nothing for items that already have their notices.
func (s *Service) Sweep(ctx context.Context) (int64, error) {
	var total int64
	for _, src := range sources {
		p := insertParams{
			roles:       rolesOf(src.action),
			kind:        src.kind,
			title:       src.title,
			destination: src.destination,
		}
		n, err := src.insert(ctx, s.q, p)
		if err != nil {
			return total, fmt.Errorf("sweep %s: %w", src.kind, err)
		}
		total += n
	}
	return total, nil
}

// Job returns the function the job runner calls every Interval.
func (s *Service) Job() func(context.Context) error {
	return func(ctx context.Context) error {
		_, err := s.Sweep(ctx)
		return err
	}
}

// rolesOf returns the role names that may decide action on every object.
func rolesOf(action string) []string {
	roles := staff.RolesWith(action)
	out := make([]string, len(roles))
	for i, r := range roles {
		out[i] = string(r)
	}
	return out
}

func parseID(s string) (pgtype.UUID, error) {
	var u pgtype.UUID
	if err := u.Scan(s); err != nil || !u.Valid {
		return pgtype.UUID{}, fmt.Errorf("invalid id %q", s)
	}
	return u, nil
}

func uuidText(u pgtype.UUID) string {
	b := u.Bytes
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}
