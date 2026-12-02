// Package refund records refunds. The system never moves money: staff send the refund
// through the bank, then record it here and mark it completed with the reference of that
// transfer. Every change runs in one transaction that locks the order row (or the notice
// row) first, the same order the other order writers take.
//
// There are two kinds. An order refund refunds a paid order, in part or in full. When the
// completed order refunds add up to the order total the order becomes refunded and, if the
// order is the one of the current period and staff did not turn it off, the workspace goes
// back to the free plan. A notice refund returns money a bank transfer notice reported
// that no paid order owns (late payment, duplicate payment, unknown code); it never
// changes an order or a subscription.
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
	"github.com/TuPK/multica/platform-management/internal/lifecycle"
	"github.com/TuPK/multica/platform-management/internal/subscription"
	"github.com/TuPK/multica/platform-management/internal/workspacestatus"
)

// Statuses of a refund.
const (
	StatusRecorded  = "recorded"
	StatusCompleted = "completed"
	StatusCanceled  = "canceled"
)

// Kinds of a refund.
const (
	KindOrder  = "order_refund"
	KindNotice = "notice_refund"
)

// Error codes of the refund routes.
const (
	CodeInvalid        = "invalid_refund"
	CodeOrderNotPaid   = "order_not_paid"
	CodeExceedsTotal   = "refund_exceeds_order"
	CodeNotRecorded    = "refund_not_recorded"
	CodeExternalNeeded = "external_ref_required"
	// CodeNoticeNotRefundable: the notice is not one waiting for review for a late,
	// duplicate or unknown payment.
	CodeNoticeNotRefundable = "notice_not_refundable"
	CodeExceedsNotice       = "refund_exceeds_notice_amount"
	// CodeKeepReasonNeeded: staff turned the revocation off without saying why.
	CodeKeepReasonNeeded = "revoke_reason_required"
)

// Codes of the audit row payment_refund.revocation_skipped. They are never returned as an
// error: a refund that cannot revoke is still completed.
const (
	// CodeRevokeRequiresCurrentPeriod: the order is not the paid period the workspace is in.
	CodeRevokeRequiresCurrentPeriod = "revoke_requires_current_period"
	SkipDisabledByStaff             = "revoke_disabled_by_staff"
	SkipNoSubscription              = "no_subscription"
	SkipSubscriptionChanged         = "subscription_changed"
)

// Reasons a notice can be refunded for; the notice is in needs_review with one of them.
var refundableNoticeReasons = map[string]bool{"late_payment": true, "duplicate_payment": true, "unknown_code": true}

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
	// Origin is where the request came from, for the audit rows. It may be zero.
	Origin audit.Origin
}

// EntitlementInvalidator drops the cached entitlements of a workspace.
// *entitlement.Service is one.
type EntitlementInvalidator interface {
	Invalidate(workspaceID string)
}

// Refund is one row of payment_refund. IDs are canonical UUID text.
type Refund struct {
	ID          string
	Kind        string
	OrderID     string // empty for a notice refund
	NoticeID    string // empty for an order refund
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
	// RevokeEntitlement is what staff asked at completion; EntitlementRevoked is whether
	// the subscription went back to free.
	RevokeEntitlement  bool
	EntitlementRevoked bool
}

// NewRefund is the input of a record. ExternalRef may be empty until completion. Kind is
// KindOrder (the default) or KindNotice; the id given to Record is an order id for the
// first and a payment notice id for the second.
type NewRefund struct {
	Kind        string
	Amount      int64
	Reason      string
	ExternalRef string
}

// CompleteInput is the input of Complete. RevokeEntitlement nil means the default, which
// is true for an order refund. False needs KeepReason, the note of why the entitlement
// stays; the note is stored with the refund and never copied to the audit trail.
type CompleteInput struct {
	ExternalRef       string
	RevokeEntitlement *bool
	KeepReason        string
}

// Result is a refund and what completing it did.
type Result struct {
	Refund        Refund
	OrderRefunded bool
	// EntitlementRevoked: the workspace went back to the free plan.
	EntitlementRevoked bool
	// RevocationSkipped is the reason code when the order became refunded and staff's
	// request to revoke was not carried out; empty otherwise.
	RevocationSkipped string
}

// Pool is *pgxpool.Pool.
type Pool interface {
	Begin(ctx context.Context) (pgx.Tx, error)
	db.DBTX
}

// Service writes refund records.
type Service struct {
	pool Pool
	inv  EntitlementInvalidator
}

// New returns a Service over pool. inv is called after a commit that moved a
// subscription; it may be nil.
func New(pool Pool, inv EntitlementInvalidator) *Service { return &Service{pool: pool, inv: inv} }

func fromRow(r db.PaymentRefund) Refund {
	out := Refund{
		ID: r.ID.String(), Kind: r.Kind, Amount: r.Amount, Currency: r.Currency, Status: r.Status,
		Reason: r.Reason, ExternalRef: r.ExternalRef, RecordedBy: r.RecordedBy, CompletedBy: r.CompletedBy,
		CanceledBy: r.CanceledBy, RecordedAt: r.RecordedAt.Time.UTC(),
		RevokeEntitlement: r.RevokeEntitlement, EntitlementRevoked: r.EntitlementRevoked,
	}
	if r.OrderID.Valid {
		out.OrderID = r.OrderID.String()
	}
	if r.NoticeID.Valid {
		out.NoticeID = r.NoticeID.String()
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

// Record writes a refund. For KindOrder (the default) id is the order, which must be paid,
// and the amount, with the live refunds of the order, may not pass what the customer paid.
// For KindNotice id is a payment notice in needs_review for a late, duplicate or unknown
// payment, and the amount, with the live refunds of the notice, may not pass the amount
// of its transfer.
func (s *Service) Record(ctx context.Context, by Actor, id string, in NewRefund) (Refund, error) {
	uid, ok := parseUUID(id)
	if !ok {
		return Refund{}, ErrNotFound
	}
	reason := strings.TrimSpace(in.Reason)
	switch {
	case in.Kind != "" && in.Kind != KindOrder && in.Kind != KindNotice:
		return Refund{}, refuse(http.StatusBadRequest, CodeInvalid, "unknown refund kind")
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
		if in.Kind == KindNotice {
			return s.recordNotice(ctx, tx, q, by, uid, in.Amount, reason, ref, &out)
		}
		order, err := q.GetBillingOrderForUpdate(ctx, uid)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if order.Status != "paid" {
			return refuse(http.StatusConflict, CodeOrderNotPaid, "only a paid order can be refunded")
		}
		live, err := q.SumLivePaymentRefundsOfOrder(ctx, uid)
		if err != nil {
			return err
		}
		if in.Amount > order.Amount+order.VatAmount-live {
			return refuse(http.StatusConflict, CodeExceedsTotal, "the refunds of the order would pass what the customer paid")
		}
		row, err := q.InsertPaymentRefund(ctx, db.InsertPaymentRefundParams{
			OrderID: uid, Amount: in.Amount, Currency: order.Currency, Reason: reason, ExternalRef: ref, RecordedBy: by.ID,
		})
		if err != nil {
			return err
		}
		out = fromRow(row)
		return record(ctx, tx, by, audit.ActionPaymentRefundRecorded, order.WorkspaceID, out)
	})
	return out, err
}

func (s *Service) recordNotice(ctx context.Context, tx pgx.Tx, q *db.Queries, by Actor, id pgtype.UUID, amount int64, reason, ref string, out *Refund) error {
	n, err := q.GetPaymentNoticeForUpdate(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if n.State != "needs_review" || !refundableNoticeReasons[n.ReviewReason] {
		return refuse(http.StatusConflict, CodeNoticeNotRefundable,
			"only a notice waiting for review for a late payment, a duplicate payment or an unknown code can be refunded")
	}
	live, err := q.SumLivePaymentRefundsOfNotice(ctx, id)
	if err != nil {
		return err
	}
	if amount > n.Amount-live {
		return refuse(http.StatusConflict, CodeExceedsNotice, "the refunds of the notice would pass the amount of its transfer")
	}
	row, err := q.InsertPaymentNoticeRefund(ctx, db.InsertPaymentNoticeRefundParams{
		NoticeID: id, Amount: amount, Currency: n.Currency, Reason: reason, ExternalRef: ref, RecordedBy: by.ID,
	})
	if err != nil {
		return err
	}
	*out = fromRow(row)
	return record(ctx, tx, by, audit.ActionPaymentRefundRecorded, pgtype.UUID{}, *out)
}

// Complete marks a recorded refund as sent through the bank. in.ExternalRef is the
// transfer reference; it may be empty when Record already stored one.
//
// For an order refund, when the completed order refunds add up to the order total the
// order becomes refunded. Then, unless staff turned it off, the workspace goes back to the
// free plan if the order is the paid period the workspace is in; otherwise nothing is
// revoked and the audit trail says why. A partial refund changes neither. A notice refund
// changes nothing but itself. The entitlement cache is dropped after the commit.
func (s *Service) Complete(ctx context.Context, by Actor, refundID string, in CompleteInput) (Result, error) {
	ref, perr := cleanRef(in.ExternalRef, false)
	if perr != nil {
		return Result{}, perr
	}
	revoke := in.RevokeEntitlement == nil || *in.RevokeEntitlement
	keep := strings.TrimSpace(in.KeepReason)
	if !revoke {
		switch {
		case keep == "":
			return Result{}, refuse(http.StatusBadRequest, CodeKeepReasonNeeded, "a reason is required to keep the entitlement")
		case utf8.RuneCountInString(keep) > maxReasonChars || strings.ContainsRune(keep, 0):
			return Result{}, refuse(http.StatusBadRequest, CodeInvalid, "the reason to keep the entitlement is longer than 1000 characters or holds a NUL character")
		}
	} else {
		keep = ""
	}
	var res Result
	var invalidate string
	err := s.inTxRefund(ctx, refundID, func(tx pgx.Tx, q *db.Queries, order *db.BillingOrder, cur db.PaymentRefund) error {
		res, invalidate = Result{}, ""
		if ref == "" {
			ref = cur.ExternalRef
		}
		if ref == "" {
			return refuse(http.StatusBadRequest, CodeExternalNeeded, "the reference of the bank transfer is required")
		}
		notice := cur.Kind == KindNotice
		row, err := q.CompletePaymentRefund(ctx, db.CompletePaymentRefundParams{
			ID: cur.ID, ExternalRef: ref, CompletedBy: by.ID, RevokeEntitlement: revoke && !notice, KeepReason: keep,
		})
		if errors.Is(err, pgx.ErrNoRows) {
			return notRecorded()
		}
		if err != nil {
			return err
		}
		res.Refund = fromRow(row)
		if notice {
			return record(ctx, tx, by, audit.ActionPaymentRefundCompleted, pgtype.UUID{}, res.Refund)
		}
		done, err := q.SumCompletedPaymentRefundsOfOrder(ctx, order.ID)
		if err != nil {
			return err
		}
		full := order.Status == "paid" && done >= order.Amount+order.VatAmount
		if full {
			if _, err := q.MarkBillingOrderRefunded(ctx, order.ID); err != nil {
				return err
			}
			res.OrderRefunded = true
		}
		if err := record(ctx, tx, by, audit.ActionPaymentRefundCompleted, order.WorkspaceID, res.Refund); err != nil {
			return err
		}
		if !full {
			return nil
		}
		if err := recordOrderRefunded(ctx, tx, by, *order, res.Refund, done); err != nil {
			return err
		}
		skip, err := s.revoke(ctx, tx, q, by, *order, &res.Refund, revoke)
		if err != nil {
			return err
		}
		res.RevocationSkipped = skip
		res.EntitlementRevoked = res.Refund.EntitlementRevoked
		if res.EntitlementRevoked {
			invalidate = order.WorkspaceID.String()
		}
		return nil
	})
	if err != nil {
		return Result{}, err
	}
	// After the commit, so that nothing reads the old state back into the cache.
	if invalidate != "" && s.inv != nil {
		s.inv.Invalidate(invalidate)
	}
	return res, nil
}

// revoke sends the workspace of a fully refunded order back to the free plan, with the
// transformation the lifecycle job uses when a canceled period ends. It returns the reason
// code when it did nothing. The order row is locked; the subscription row is locked here,
// the same order the payment path takes them.
func (s *Service) revoke(ctx context.Context, tx pgx.Tx, q *db.Queries, by Actor, order db.BillingOrder, r *Refund, want bool) (string, error) {
	skipped := func(code string) (string, error) {
		return code, recordSkipped(ctx, tx, by, order, *r, code)
	}
	if !want {
		return skipped(SkipDisabledByStaff)
	}
	row, err := q.GetWorkspaceSubscriptionForUpdate(ctx, order.WorkspaceID)
	if errors.Is(err, pgx.ErrNoRows) {
		return skipped(SkipNoSubscription)
	}
	if err != nil {
		return "", err
	}
	before, err := subscription.FromRow(row)
	if err != nil {
		return "", err
	}
	if !order.PeriodEnd.Valid || before.CurrentPeriodEnd == nil || !before.CurrentPeriodEnd.Equal(order.PeriodEnd.Time) {
		return skipped(CodeRevokeRequiresCurrentPeriod)
	}
	to := lifecycle.EdgeCanceledLapsed.Apply(before)
	// A pending change and a unit price belong to a paid plan.
	to.PendingChange, to.UnitPrice = nil, nil
	var pending []byte
	var unit pgtype.Int8
	moved, err := q.MoveWorkspaceSubscription(ctx, db.MoveWorkspaceSubscriptionParams{
		WorkspaceID: order.WorkspaceID, Status: before.Status, Version: before.Version,
		PlanKey: to.PlanKey, Status_2: to.Status, Seats: int32(to.Seats),
		CurrentPeriodStart: pgtype.Timestamptz{}, CurrentPeriodEnd: pgtype.Timestamptz{}, GraceUntil: pgtype.Timestamptz{},
		CancelAtPeriodEnd: to.CancelAtPeriodEnd, Interval: to.Interval, PendingChange: pending, UnitPrice: unit,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return skipped(SkipSubscriptionChanged)
	}
	if err != nil {
		return "", err
	}
	if err := q.MarkPaymentRefundEntitlementRevoked(ctx, pgUUID(r.ID)); err != nil {
		return "", err
	}
	r.EntitlementRevoked = true
	e := by.Origin.Apply(audit.Entry{
		WorkspaceID: order.WorkspaceID.String(), ActorType: audit.ActorStaff, ActorID: by.ID, ActorLabel: by.Label,
		Action: audit.ActionSubscriptionChanged, TargetType: "workspace", TargetID: order.WorkspaceID.String(),
		Detail: map[string]any{
			"cause": "refund", "order_id": order.ID.String(), "refund_id": r.ID,
			"plan": moved.PlanKey, "from_plan": before.PlanKey, "status": moved.Status, "from_status": before.Status,
			"version": moved.Version, "from_version": before.Version,
		},
	})
	if err := audit.Record(ctx, workspacestatus.NewTx(tx), e); err != nil {
		return "", fmt.Errorf("record audit event: %w", err)
	}
	return "", nil
}

func pgUUID(s string) pgtype.UUID {
	u, _ := parseUUID(s)
	return u
}

// Cancel closes a recorded refund that will not be sent.
func (s *Service) Cancel(ctx context.Context, by Actor, refundID string) (Refund, error) {
	var out Refund
	err := s.inTxRefund(ctx, refundID, func(tx pgx.Tx, q *db.Queries, order *db.BillingOrder, cur db.PaymentRefund) error {
		row, err := q.CancelPaymentRefund(ctx, db.CancelPaymentRefundParams{ID: cur.ID, CanceledBy: by.ID})
		if errors.Is(err, pgx.ErrNoRows) {
			return notRecorded()
		}
		if err != nil {
			return err
		}
		out = fromRow(row)
		return record(ctx, tx, by, audit.ActionPaymentRefundCanceled, workspaceOf(order), out)
	})
	return out, err
}

func workspaceOf(order *db.BillingOrder) pgtype.UUID {
	if order == nil {
		return pgtype.UUID{}
	}
	return order.WorkspaceID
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

// inTxRefund finds the refund, locks its order row (a notice refund has none, so its
// notice row), then runs fn. The refund is read again under the lock, so fn sees the state
// no other change can alter. order is nil for a notice refund.
func (s *Service) inTxRefund(ctx context.Context, refundID string, fn func(pgx.Tx, *db.Queries, *db.BillingOrder, db.PaymentRefund) error) error {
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
		var order *db.BillingOrder
		if first.Kind == KindNotice {
			if _, err := q.GetPaymentNoticeForUpdate(ctx, first.NoticeID); errors.Is(err, pgx.ErrNoRows) {
				return ErrNotFound
			} else if err != nil {
				return err
			}
		} else {
			o, err := q.GetBillingOrderForUpdate(ctx, first.OrderID)
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrNotFound
			}
			if err != nil {
				return err
			}
			order = &o
		}
		cur, err := q.GetPaymentRefund(ctx, id)
		if err != nil {
			return err
		}
		return fn(tx, q, order, cur)
	})
}

// record writes the audit row of a refund. The detail holds ids, the kind, the amount,
// the status and the transfer reference; never the reason.
func record(ctx context.Context, tx pgx.Tx, by Actor, action string, workspaceID pgtype.UUID, r Refund) error {
	detail := map[string]any{
		"kind": r.Kind, "refund_id": r.ID, "amount": r.Amount, "currency": r.Currency,
		"status": r.Status, "external_ref": r.ExternalRef,
	}
	if r.OrderID != "" {
		detail["order_id"] = r.OrderID
	}
	if r.NoticeID != "" {
		detail["notice_id"] = r.NoticeID
	}
	return write(ctx, tx, by.Origin.Apply(audit.Entry{
		WorkspaceID: uuidText(workspaceID), ActorType: audit.ActorStaff, ActorID: by.ID, ActorLabel: by.Label,
		Action: action, TargetType: "payment_refund", TargetID: r.ID, Detail: detail,
	}))
}

func recordOrderRefunded(ctx context.Context, tx pgx.Tx, by Actor, order db.BillingOrder, r Refund, refunded int64) error {
	return write(ctx, tx, by.Origin.Apply(audit.Entry{
		WorkspaceID: order.WorkspaceID.String(), ActorType: audit.ActorStaff, ActorID: by.ID, ActorLabel: by.Label,
		Action: audit.ActionBillingOrderRefunded, TargetType: "billing_order", TargetID: order.ID.String(),
		Detail: map[string]any{
			"order_id": order.ID.String(), "refund_id": r.ID, "amount": refunded, "currency": order.Currency,
		},
	}))
}

func recordSkipped(ctx context.Context, tx pgx.Tx, by Actor, order db.BillingOrder, r Refund, code string) error {
	return write(ctx, tx, by.Origin.Apply(audit.Entry{
		WorkspaceID: order.WorkspaceID.String(), ActorType: audit.ActorStaff, ActorID: by.ID, ActorLabel: by.Label,
		Action: audit.ActionPaymentRefundRevocationSkipped, TargetType: "payment_refund", TargetID: r.ID,
		Detail: map[string]any{"order_id": order.ID.String(), "refund_id": r.ID, "reason": code},
	}))
}

func write(ctx context.Context, tx pgx.Tx, e audit.Entry) error {
	if err := audit.Record(ctx, workspacestatus.NewTx(tx), e); err != nil {
		return fmt.Errorf("record audit event: %w", err)
	}
	return nil
}

func uuidText(u pgtype.UUID) string {
	if !u.Valid {
		return ""
	}
	return u.String()
}
