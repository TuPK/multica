// Package refund records refunds of paid orders. The system never moves money: staff
// send the refund through the bank, then record it here and mark it completed with the
// reference of that transfer. Every change runs in one transaction that locks the order
// row first, the same order the other order writers take.
//
// Limits of this release: a refund does not revoke the entitlement of the refunded period
// (the subscription cancel path ends a period at its end and has no immediate revoke), and
// a partial refund is a record only; the order becomes refunded when the completed
// refunds add up to its total.
package refund

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/TuPK/multica/platform-management/audit"
	"github.com/TuPK/multica/platform-management/internal/db"
	"github.com/TuPK/multica/platform-management/internal/workspacestatus"
)

// Statuses of a refund.
const (
	StatusRecorded  = "recorded"
	StatusCompleted = "completed"
	StatusCanceled  = "canceled"
)

// Error codes of the refund routes.
const (
	CodeInvalid        = "invalid_refund"
	CodeOrderNotPaid   = "order_not_paid"
	CodeExceedsTotal   = "refund_exceeds_order"
	CodeNotRecorded    = "refund_not_recorded"
	CodeExternalNeeded = "external_ref_required"
)

const (
	maxReasonChars = 1000
	maxRefChars    = 100
)

// ErrNotFound is returned for an order or a refund that does not exist.
var ErrNotFound = errors.New("refund: not found")

// Error is a refusal with an HTTP status and a stable code. Its message holds no
// free text of the caller.
type Error struct {
	Status  int
	Code    string
	Message string
}

func (e *Error) Error() string { return e.Code + ": " + e.Message }

func refuse(status int, code, msg string) *Error {
	return &Error{Status: status, Code: code, Message: msg}
}

// Actor is the staff member who changes a refund, for the audit row.
type Actor struct {
	ID    string
	Label string
}

// Refund is one row of payment_refund. IDs are canonical UUID text.
type Refund struct {
	ID          string
	OrderID     string
	Amount      int64
	Currency    string
	Status      string
	Reason      string
	ExternalRef string
	RecordedBy  string
	CompletedBy string
	CanceledBy  string
	RecordedAt  time.Time
	CompletedAt *time.Time
	CanceledAt  *time.Time
}

// NewRefund is the input of a record. ExternalRef may be empty until completion.
type NewRefund struct {
	Amount      int64
	Reason      string
	ExternalRef string
}

// Result is a refund and whether completing it moved its order to refunded.
type Result struct {
	Refund        Refund
	OrderRefunded bool
}

// Pool is *pgxpool.Pool.
type Pool interface {
	Begin(ctx context.Context) (pgx.Tx, error)
	db.DBTX
}

// Service writes refund records.
type Service struct{ pool Pool }

// New returns a Service over pool.
func New(pool Pool) *Service { return &Service{pool: pool} }

func fromRow(r db.PaymentRefund) Refund {
	out := Refund{
		ID: r.ID.String(), OrderID: r.OrderID.String(), Amount: r.Amount, Currency: r.Currency, Status: r.Status,
		Reason: r.Reason, ExternalRef: r.ExternalRef, RecordedBy: r.RecordedBy, CompletedBy: r.CompletedBy,
		CanceledBy: r.CanceledBy, RecordedAt: r.RecordedAt.Time.UTC(),
	}
	if r.CompletedAt.Valid {
		t := r.CompletedAt.Time.UTC()
		out.CompletedAt = &t
	}
	if r.CanceledAt.Valid {
		t := r.CanceledAt.Time.UTC()
		out.CanceledAt = &t
	}
	return out
}

func parseUUID(s string) (pgtype.UUID, bool) {
	var u pgtype.UUID
	if err := u.Scan(s); err != nil || !u.Valid {
		return pgtype.UUID{}, false
	}
	return u, true
}

func hasControl(s string) bool {
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			return true
		}
	}
	return false
}

func cleanRef(ref string, required bool) (string, *Error) {
	ref = strings.TrimSpace(ref)
	switch {
	case ref == "" && required:
		return "", refuse(http.StatusBadRequest, CodeExternalNeeded, "the reference of the bank transfer is required")
	case utf8.RuneCountInString(ref) > maxRefChars || hasControl(ref):
		return "", refuse(http.StatusBadRequest, CodeInvalid, "external_ref is longer than 100 characters or holds a control character")
	}
	return ref, nil
}

// List returns the refunds of an order, oldest first. ErrNotFound for an unknown order.
func (s *Service) List(ctx context.Context, orderID string) ([]Refund, error) {
	id, ok := parseUUID(orderID)
	if !ok {
		return nil, ErrNotFound
	}
	q := db.New(s.pool)
	if _, err := q.GetBillingOrder(ctx, id); errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	} else if err != nil {
		return nil, err
	}
	rows, err := q.ListPaymentRefundsOfOrder(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("list refunds: %w", err)
	}
	out := make([]Refund, len(rows))
	for i, r := range rows {
		out[i] = fromRow(r)
	}
	return out, nil
}

// Record writes a refund of a paid order. The amount, with the live refunds of the
// order, may not pass what the customer paid.
func (s *Service) Record(ctx context.Context, by Actor, orderID string, in NewRefund) (Refund, error) {
	id, ok := parseUUID(orderID)
	if !ok {
		return Refund{}, ErrNotFound
	}
	reason := strings.TrimSpace(in.Reason)
	switch {
	case in.Amount <= 0:
		return Refund{}, refuse(http.StatusBadRequest, CodeInvalid, "amount must be greater than zero")
	case reason == "":
		return Refund{}, refuse(http.StatusBadRequest, "reason_required", "a reason is required")
	case utf8.RuneCountInString(reason) > maxReasonChars:
		return Refund{}, refuse(http.StatusBadRequest, CodeInvalid, "reason is longer than 1000 characters")
	case strings.ContainsRune(reason, 0):
		return Refund{}, refuse(http.StatusBadRequest, CodeInvalid, "reason contains a NUL character")
	}
	ref, perr := cleanRef(in.ExternalRef, false)
	if perr != nil {
		return Refund{}, perr
	}
	var out Refund
	err := s.inTx(ctx, func(tx pgx.Tx, q *db.Queries) error {
		order, err := q.GetBillingOrderForUpdate(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if order.Status != "paid" {
			return refuse(http.StatusConflict, CodeOrderNotPaid, "only a paid order can be refunded")
		}
		live, err := q.SumLivePaymentRefundsOfOrder(ctx, id)
		if err != nil {
			return err
		}
		if in.Amount > order.Amount+order.VatAmount-live {
			return refuse(http.StatusConflict, CodeExceedsTotal, "the refunds of the order would pass what the customer paid")
		}
		row, err := q.InsertPaymentRefund(ctx, db.InsertPaymentRefundParams{
			OrderID: id, Amount: in.Amount, Currency: order.Currency, Reason: reason, ExternalRef: ref, RecordedBy: by.ID,
		})
		if err != nil {
			return err
		}
		out = fromRow(row)
		return record(ctx, tx, by, audit.ActionPaymentRefundRecorded, order.WorkspaceID, out)
	})
	return out, err
}

// Complete marks a recorded refund as sent through the bank. ref is the transfer
// reference; it may be empty when Record already stored one. When the completed
// refunds of a paid order add up to its total, the order becomes refunded.
func (s *Service) Complete(ctx context.Context, by Actor, refundID, ref string) (Result, error) {
	ref, perr := cleanRef(ref, false)
	if perr != nil {
		return Result{}, perr
	}
	var res Result
	err := s.inTxRefund(ctx, refundID, func(tx pgx.Tx, q *db.Queries, order db.BillingOrder, cur db.PaymentRefund) error {
		if ref == "" {
			ref = cur.ExternalRef
		}
		if ref == "" {
			return refuse(http.StatusBadRequest, CodeExternalNeeded, "the reference of the bank transfer is required")
		}
		row, err := q.CompletePaymentRefund(ctx, db.CompletePaymentRefundParams{ID: cur.ID, ExternalRef: ref, CompletedBy: by.ID})
		if errors.Is(err, pgx.ErrNoRows) {
			return notRecorded()
		}
		if err != nil {
			return err
		}
		res.Refund = fromRow(row)
		done, err := q.SumCompletedPaymentRefundsOfOrder(ctx, order.ID)
		if err != nil {
			return err
		}
		if order.Status == "paid" && done >= order.Amount+order.VatAmount {
			if _, err := q.MarkBillingOrderRefunded(ctx, order.ID); err != nil {
				return err
			}
			res.OrderRefunded = true
		}
		return record(ctx, tx, by, audit.ActionPaymentRefundCompleted, order.WorkspaceID, res.Refund)
	})
	return res, err
}

// Cancel closes a recorded refund that will not be sent.
func (s *Service) Cancel(ctx context.Context, by Actor, refundID string) (Refund, error) {
	var out Refund
	err := s.inTxRefund(ctx, refundID, func(tx pgx.Tx, q *db.Queries, order db.BillingOrder, cur db.PaymentRefund) error {
		row, err := q.CancelPaymentRefund(ctx, db.CancelPaymentRefundParams{ID: cur.ID, CanceledBy: by.ID})
		if errors.Is(err, pgx.ErrNoRows) {
			return notRecorded()
		}
		if err != nil {
			return err
		}
		out = fromRow(row)
		return record(ctx, tx, by, audit.ActionPaymentRefundCanceled, order.WorkspaceID, out)
	})
	return out, err
}

func notRecorded() *Error {
	return refuse(http.StatusConflict, CodeNotRecorded, "the refund is no longer recorded; a completed or canceled refund does not change")
}

func (s *Service) inTx(ctx context.Context, fn func(pgx.Tx, *db.Queries) error) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := fn(tx, db.New(tx)); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// inTxRefund finds the refund, locks its order row, then runs fn. The refund is read
// again under the lock, so fn sees the state no other change can alter.
func (s *Service) inTxRefund(ctx context.Context, refundID string, fn func(pgx.Tx, *db.Queries, db.BillingOrder, db.PaymentRefund) error) error {
	id, ok := parseUUID(refundID)
	if !ok {
		return ErrNotFound
	}
	first, err := db.New(s.pool).GetPaymentRefund(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	return s.inTx(ctx, func(tx pgx.Tx, q *db.Queries) error {
		order, err := q.GetBillingOrderForUpdate(ctx, first.OrderID)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		cur, err := q.GetPaymentRefund(ctx, id)
		if err != nil {
			return err
		}
		return fn(tx, q, order, cur)
	})
}

// record writes the audit row. The detail holds ids, the amount, the status and the
// transfer reference; never the reason.
func record(ctx context.Context, tx pgx.Tx, by Actor, action string, workspaceID pgtype.UUID, r Refund) error {
	e := audit.Entry{
		WorkspaceID: workspaceID.String(), ActorType: audit.ActorStaff, ActorID: by.ID, ActorLabel: by.Label,
		Action: action, TargetType: "payment_refund", TargetID: r.ID,
		Detail: map[string]any{
			"order_id": r.OrderID, "refund_id": r.ID, "amount": r.Amount, "currency": r.Currency,
			"status": r.Status, "external_ref": r.ExternalRef,
		},
	}
	if err := audit.Record(ctx, workspacestatus.NewTx(tx), e); err != nil {
		return fmt.Errorf("record audit event: %w", err)
	}
	return nil
}
