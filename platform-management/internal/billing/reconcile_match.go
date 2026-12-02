package billing

import (
	"strings"
	"time"

	"github.com/TuPK/multica/platform-management/internal/paymentnotice"
)

// Review reasons the reconciler gives (spec 7.2, step 7). ambiguous_code and
// unparsable are set by the webhook listener, not here. None of them changes an
// order: staff decide each one by hand.
const (
	ReasonUnknownCode      = "unknown_code"
	ReasonOrderNotPending  = "order_not_pending"
	ReasonCurrencyMismatch = "currency_mismatch"
	ReasonApplyFailed      = "apply_failed"
	// ReasonUnderpaid is a pending order that received less than its total.
	ReasonUnderpaid = "underpaid"
	// ReasonOverpaid is a pending order that received more than its total.
	ReasonOverpaid = "overpaid"
	// ReasonDuplicatePayment is an order that is already paid and received a
	// further transfer.
	ReasonDuplicatePayment = "duplicate_payment"
	// ReasonLatePayment is an order that had expired when the transfer arrived.
	ReasonLatePayment = "late_payment"
)

// matchNotice returns "" when the notice pays the order exactly, and otherwise
// the review reason of the first check that fails. found says whether o is an
// order at all. The order's status is judged before the currency and the
// amount, so a transfer to a paid or expired order is a duplicate or a late
// payment whatever it carries. A partial or excess amount never matches.
func matchNotice(n paymentnotice.Notice, o Order, found bool, now time.Time) string {
	switch {
	case !found:
		return ReasonUnknownCode
	case o.Status == StatusPaid:
		return ReasonDuplicatePayment
	case o.Status == StatusExpired || (o.Status == StatusPending && !o.ExpiresAt.IsZero() && !now.Before(o.ExpiresAt)):
		return ReasonLatePayment
	case o.Status != StatusPending:
		return ReasonOrderNotPending
	case !strings.EqualFold(n.Currency, o.Currency):
		return ReasonCurrencyMismatch
	case n.Amount < o.Total():
		return ReasonUnderpaid
	case n.Amount > o.Total():
		return ReasonOverpaid
	}
	return ""
}
