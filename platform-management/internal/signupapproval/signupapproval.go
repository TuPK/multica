// Package signupapproval is the operator queue for accounts created by public
// signup. Such an account stays pending until a platform operator approves or
// rejects it. The operator decision is required by the owner's product rule; it
// is the only human wait in the signup path. The server's approval gate reads
// the decision from the user row on every request, so no state is copied here.
package signupapproval

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/multica-ai/multica/platform-management/audit"
	"github.com/multica-ai/multica/platform-management/internal/db"
)

// Approval states, as stored in "user".approval_status.
const (
	StatePending  = "pending"
	StateApproved = "approved"
	StateRejected = "rejected"
)

// Audit actions of a decision. They are added to the audit catalog.
const (
	ActionApproved = audit.ActionSignupApproved
	ActionRejected = audit.ActionSignupRejected
)

// CodeNotPending is returned when the account has already been decided.
const CodeNotPending = "not_pending"

// ErrNotFound is returned for an unknown or malformed user id.
var ErrNotFound = errors.New("signup account not found")

// Error is a decision refused for a reason the console shows.
type Error struct {
	Status  int
	Code    string
	Message string
	Extra   map[string]any
}

func (e *Error) Error() string { return e.Code + ": " + e.Message }

// Actor is the platform staff member who decides, for the audit row.
type Actor struct {
	ID    string
	Label string
}

// User is one signup account as the operator sees it.
type User struct {
	ID             string     `json:"id"`
	Email          string     `json:"email"`
	Name           string     `json:"name"`
	ApprovalStatus string     `json:"approval_status"`
	CreatedAt      time.Time  `json:"created_at"`
	DecidedAt      *time.Time `json:"decided_at"`
	DecidedBy      string     `json:"decided_by"`
}

// Beginner opens a transaction; *pgxpool.Pool is one.
type Beginner interface {
	Begin(ctx context.Context) (pgx.Tx, error)
}

// Deps are the Service's dependencies.
type Deps struct {
	Pool Beginner
}

// Service lists the pending signups and records the operator decisions.
type Service struct{ d Deps }

// New returns a Service.
func New(d Deps) *Service { return &Service{d: d} }

// Queue returns up to limit pending accounts, oldest first.
func (s *Service) Queue(ctx context.Context, limit int32) ([]User, error) {
	tx, err := s.d.Pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	rows, err := db.New(tx).ListSignupApprovalQueue(ctx, limit)
	if err != nil {
		return nil, fmt.Errorf("list signup queue: %w", err)
	}
	out := make([]User, 0, len(rows))
	for _, r := range rows {
		out = append(out, fromRow(r.ID, r.Email, r.Name, r.ApprovalStatus, r.CreatedAt, r.ApprovalDecidedAt, r.ApprovalDecidedBy))
	}
	return out, nil
}

// Approve lets a pending account enter workspaces.
func (s *Service) Approve(ctx context.Context, by Actor, id string) (User, error) {
	return s.decide(ctx, by, id, StateApproved, ActionApproved)
}

// Reject keeps a pending account out of workspaces. It still signs in and sees
// the rejected message.
func (s *Service) Reject(ctx context.Context, by Actor, id string) (User, error) {
	return s.decide(ctx, by, id, StateRejected, ActionRejected)
}

// decide locks the account, applies the decision and writes the audit row in
// one transaction. A decided account answers 409 and is not changed again.
func (s *Service) decide(ctx context.Context, by Actor, id, state, action string) (User, error) {
	uid, err := parseUUID(id)
	if err != nil {
		return User{}, ErrNotFound
	}
	byID, err := parseUUID(by.ID)
	if err != nil {
		return User{}, fmt.Errorf("staff id: %w", err)
	}
	tx, err := s.d.Pool.Begin(ctx)
	if err != nil {
		return User{}, fmt.Errorf("begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := db.New(tx)

	cur, err := q.LockSignupApprovalUser(ctx, uid)
	if errors.Is(err, pgx.ErrNoRows) {
		return User{}, ErrNotFound
	}
	if err != nil {
		return User{}, fmt.Errorf("lock signup user: %w", err)
	}
	if cur.ApprovalStatus != StatePending {
		return User{}, &Error{
			Status:  http.StatusConflict,
			Code:    CodeNotPending,
			Message: "the account has already been decided",
			Extra:   map[string]any{"approval_status": cur.ApprovalStatus},
		}
	}

	row, err := q.DecideSignupApprovalUser(ctx, db.DecideSignupApprovalUserParams{
		ID: uid, ApprovalStatus: state, ApprovalDecidedBy: byID,
	})
	if err != nil {
		return User{}, fmt.Errorf("decide signup user: %w", err)
	}
	if err := recordAudit(ctx, tx, audit.Entry{
		ActorType: audit.ActorStaff, ActorID: by.ID, ActorLabel: by.Label,
		Action: action, TargetType: "user", TargetID: id, TargetLabel: row.Email,
		Detail: map[string]any{"approval_status": state},
	}); err != nil {
		return User{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return User{}, fmt.Errorf("commit: %w", err)
	}
	return fromRow(row.ID, row.Email, row.Name, row.ApprovalStatus, row.CreatedAt, row.ApprovalDecidedAt, row.ApprovalDecidedBy), nil
}

func fromRow(id pgtype.UUID, email, name, status string, created pgtype.Timestamptz, decidedAt pgtype.Timestamptz, decidedBy pgtype.UUID) User {
	u := User{
		ID: uuidText(id), Email: email, Name: name, ApprovalStatus: status, CreatedAt: created.Time,
		DecidedBy: uuidText(decidedBy),
	}
	if decidedAt.Valid {
		t := decidedAt.Time
		u.DecidedAt = &t
	}
	return u
}

func recordAudit(ctx context.Context, tx pgx.Tx, e audit.Entry) error {
	detail := e.Detail
	if detail == nil {
		detail = map[string]any{}
	}
	raw, err := json.Marshal(detail)
	if err != nil {
		return err
	}
	return db.New(tx).InsertAuditEvent(ctx, db.InsertAuditEventParams{
		// A signup account belongs to no tenant, so the row has no tenant_id.
		TenantID:  pgtype.UUID{},
		ActorType: e.ActorType, ActorID: pgtype.Text{String: e.ActorID, Valid: e.ActorID != ""},
		ActorLabel: e.ActorLabel, Action: e.Action, TargetType: e.TargetType, TargetID: e.TargetID,
		TargetLabel: e.TargetLabel, Detail: raw,
	})
}

func parseUUID(s string) (pgtype.UUID, error) {
	var u pgtype.UUID
	if err := u.Scan(s); err != nil || !u.Valid {
		return pgtype.UUID{}, fmt.Errorf("invalid uuid %q", s)
	}
	return u, nil
}

func uuidText(u pgtype.UUID) string {
	if !u.Valid {
		return ""
	}
	return fmt.Sprintf("%x-%x-%x-%x-%x", u.Bytes[0:4], u.Bytes[4:6], u.Bytes[6:8], u.Bytes[8:10], u.Bytes[10:16])
}
