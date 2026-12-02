package console

import (
	"context"
	"errors"
	"net/http"

	"github.com/TuPK/multica/platform-management/internal/refund"
)

// Refunds of paid orders and of payment notices that no paid order owns. The system moves
// no money: staff send the refund through the bank and these routes record it, then mark
// it completed with the transfer reference.

// PaymentRefunds is the refund service of the console. *refund.Service is one.
type PaymentRefunds interface {
	List(ctx context.Context, orderID string) ([]refund.Refund, error)
	Record(ctx context.Context, by refund.Actor, orderID string, in refund.NewRefund) (refund.Refund, error)
	Complete(ctx context.Context, by refund.Actor, refundID string, in refund.CompleteInput) (refund.Result, error)
	Cancel(ctx context.Context, by refund.Actor, refundID string) (refund.Refund, error)
}

type refundJSON struct {
	ID          string  `json:"id"`
	Kind        string  `json:"kind"`
	OrderID     *string `json:"order_id"`
	NoticeID    *string `json:"notice_id"`
	Amount      int64   `json:"amount"`
	Currency    string  `json:"currency"`
	Status      string  `json:"status"`
	Reason      string  `json:"reason"`
	ExternalRef string  `json:"external_ref"`
	RecordedAt  string  `json:"recorded_at"`
	CompletedAt *string `json:"completed_at"`
	CanceledAt  *string `json:"canceled_at"`

	RevokeEntitlement  bool `json:"revoke_entitlement"`
	EntitlementRevoked bool `json:"entitlement_revoked"`
}

func toRefundJSON(r refund.Refund) refundJSON {
	return refundJSON{
		ID: r.ID, Kind: r.Kind, OrderID: nonEmpty(r.OrderID), NoticeID: nonEmpty(r.NoticeID), Amount: r.Amount, Currency: r.Currency, Status: r.Status, Reason: r.Reason,
		ExternalRef: r.ExternalRef, RecordedAt: ts(r.RecordedAt), CompletedAt: tsPtr(r.CompletedAt), CanceledAt: tsPtr(r.CanceledAt),
		RevokeEntitlement: r.RevokeEntitlement, EntitlementRevoked: r.EntitlementRevoked,
	}
}

func nonEmpty(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

type recordRefundBody struct {
	Amount      int64  `json:"amount"`
	Reason      string `json:"reason"`
	ExternalRef string `json:"external_ref"`
}

// completeRefundBody: revoke_entitlement defaults to true; false needs revoke_reason.
type completeRefundBody struct {
	ExternalRef       string `json:"external_ref"`
	RevokeEntitlement *bool  `json:"revoke_entitlement"`
	RevokeReason      string `json:"revoke_reason"`
}

func (h *Handler) failRefund(w http.ResponseWriter, r *http.Request, op string, err error) {
	var re *refund.Error
	switch {
	case errors.As(err, &re):
		writeError(w, &apiError{Status: re.Status, Code: re.Code, Message: re.Message})
	case errors.Is(err, refund.ErrNotFound):
		writeError(w, notFound())
	default:
		h.fail(w, r, op, err)
	}
}

func (h *Handler) refundIDParam(w http.ResponseWriter, r *http.Request, what string) (string, bool) {
	id, ok := canonicalUUID(r.PathValue("id"))
	if !ok {
		writeError(w, badRequest("invalid_id", "the "+what+" id is not a UUID"))
	}
	return id, ok
}

func (h *Handler) refundActor(w http.ResponseWriter, r *http.Request) (refund.Actor, bool) {
	a, err := h.currentActor(r)
	if err != nil {
		h.fail(w, r, "resolve staff actor", err)
		return refund.Actor{}, false
	}
	return refund.Actor{ID: a.ID, Label: a.Email, Origin: originOf(r)}, true
}

func (h *Handler) listOrderRefunds(w http.ResponseWriter, r *http.Request) {
	id, ok := h.refundIDParam(w, r, "order")
	if !ok {
		return
	}
	rows, err := h.Refunds.List(r.Context(), id)
	if err != nil {
		h.failRefund(w, r, "list refunds", err)
		return
	}
	out := make([]refundJSON, len(rows))
	for i, row := range rows {
		out[i] = toRefundJSON(row)
	}
	writeJSON(w, http.StatusOK, map[string]any{"refunds": out})
}

func (h *Handler) recordRefund(w http.ResponseWriter, r *http.Request) {
	h.recordRefundOf(w, r, refund.KindOrder, "order")
}

// recordNoticeRefund records a refund of a payment notice that has no paid order.
func (h *Handler) recordNoticeRefund(w http.ResponseWriter, r *http.Request) {
	h.recordRefundOf(w, r, refund.KindNotice, "notice")
}

func (h *Handler) recordRefundOf(w http.ResponseWriter, r *http.Request, kind, what string) {
	id, ok := h.refundIDParam(w, r, what)
	if !ok {
		return
	}
	var body recordRefundBody
	if perr := decodeBody(w, r, &body); perr != nil {
		writeError(w, perr)
		return
	}
	by, ok := h.refundActor(w, r)
	if !ok {
		return
	}
	row, err := h.Refunds.Record(r.Context(), by, id, refund.NewRefund{Kind: kind, Amount: body.Amount, Reason: body.Reason, ExternalRef: body.ExternalRef})
	if err != nil {
		h.failRefund(w, r, "record refund", err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"refund": toRefundJSON(row)})
}

func (h *Handler) completeRefund(w http.ResponseWriter, r *http.Request) {
	id, ok := h.refundIDParam(w, r, "refund")
	if !ok {
		return
	}
	var body completeRefundBody
	if r.ContentLength != 0 {
		if perr := decodeBody(w, r, &body); perr != nil {
			writeError(w, perr)
			return
		}
	}
	by, ok := h.refundActor(w, r)
	if !ok {
		return
	}
	res, err := h.Refunds.Complete(r.Context(), by, id, refund.CompleteInput{
		ExternalRef: body.ExternalRef, RevokeEntitlement: body.RevokeEntitlement, KeepReason: body.RevokeReason,
	})
	if err != nil {
		h.failRefund(w, r, "complete refund", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"refund": toRefundJSON(res.Refund), "order_refunded": res.OrderRefunded,
		"entitlement_revoked": res.EntitlementRevoked, "revocation_skipped": nonEmpty(res.RevocationSkipped),
	})
}

func (h *Handler) cancelRefund(w http.ResponseWriter, r *http.Request) {
	id, ok := h.refundIDParam(w, r, "refund")
	if !ok {
		return
	}
	by, ok := h.refundActor(w, r)
	if !ok {
		return
	}
	row, err := h.Refunds.Cancel(r.Context(), by, id)
	if err != nil {
		h.failRefund(w, r, "cancel refund", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"refund": toRefundJSON(row)})
}
