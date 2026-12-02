package billingapi

import (
	"context"
	"fmt"
	"net/http"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/TuPK/multica/platform-management/internal/billing"
	"github.com/TuPK/multica/platform-management/internal/db"
	"github.com/TuPK/multica/platform-management/internal/paymentaccount"
	"github.com/TuPK/multica/platform-management/internal/trust"
)

// PaymentInstructionsPattern is the route the Delegora server reads to show the
// transfer details of a workspace's pending orders. It carries X-User-ID and no
// credential, like the other billing routes; the server has already checked the
// caller's billing permission.
const PaymentInstructionsPattern = "GET /api/v1/subscriptions/{ws}/payment-instructions"

// maxInstructionOrders bounds the orders read: the order list shows the newest 50.
const maxInstructionOrders = 50

// PendingOrderReader lists a workspace's newest pending orders. PgxPendingOrderReader is one.
type PendingOrderReader interface {
	PendingOrders(ctx context.Context, workspaceID string) ([]billing.Order, error)
}

// OrderAccountReader opens the payment account each order is linked to.
// *paymentaccount.Reader is one.
type OrderAccountReader interface {
	ForOrders(ctx context.Context, orderIDs []string) (paymentaccount.OrderAccounts, error)
}

// ProviderLookup finds a configured payment provider by name. *billing.Registry is one.
type ProviderLookup interface {
	ByName(name string) (billing.PaymentProvider, bool)
}

// CodeAccountUnreadable marks an order whose payment account cannot be opened.
const CodeAccountUnreadable = paymentaccount.CodeUnreadable

// PaymentInstructions is how to pay one order. Amount is whole VND, VAT included.
// The bank is the payment account version the order was linked to when it was
// created, even if that version has been retired since. BankName and
// BankShortName both carry the short name the platform stores.
type PaymentInstructions struct {
	BankName      string `json:"bank_name"`
	BankShortName string `json:"bank_short_name"`
	AccountName   string `json:"account_name"`
	AccountNumber string `json:"account_number"`
	Amount        int64  `json:"amount"`
	TransferCode  string `json:"transfer_code"`
	BankBIN       string `json:"bank_bin"`
	// QRPayload is the VietQR string for Amount and TransferCode, computed from
	// the order and the linked account version on each call. It is empty when
	// the account cannot make a valid one.
	QRPayload string `json:"qr_payload"`
}

type paymentInstructionsResponse struct {
	// Orders maps an order id to its instructions. Only pending orders are listed,
	// and an order with no linked payment account is not.
	Orders map[string]PaymentInstructions `json:"orders"`
	// Errors maps an order id to the code of why its instructions are missing.
	Errors map[string]string `json:"errors,omitempty"`
}

func (h *Handler) paymentInstructions(w http.ResponseWriter, r *http.Request) {
	ws, ok := trust.CanonicalUUID(r.PathValue("ws"))
	if !ok {
		writeError(w, http.StatusNotFound, codeNotFound, "not found")
		return
	}
	user, ok := trust.UserFrom(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "X-User-ID is required")
		return
	}
	if _, found, err := h.Members.Role(r.Context(), ws, user); err != nil {
		h.internalError(w, r, "read member role", err)
		return
	} else if !found {
		writeError(w, http.StatusNotFound, codeNotFound, "not found")
		return
	}
	out := paymentInstructionsResponse{Orders: map[string]PaymentInstructions{}}
	if h.PendingOrders == nil || h.Providers == nil || h.Accounts == nil {
		writeJSON(w, http.StatusOK, out)
		return
	}
	orders, err := h.PendingOrders.PendingOrders(r.Context(), ws)
	if err != nil {
		h.internalError(w, r, "list pending orders", err)
		return
	}
	type pending struct {
		order billing.Order
		in    billing.Instructions
	}
	var show []pending
	ids := make([]string, 0, len(orders))
	for _, o := range orders {
		if o.Status != billing.StatusPending {
			continue
		}
		provider, found := h.Providers.ByName(o.Provider)
		if !found {
			continue
		}
		in, err := provider.CreatePaymentRequest(o)
		if err != nil {
			// An order without a valid transfer code has nothing to show.
			continue
		}
		show = append(show, pending{order: o, in: in})
		ids = append(ids, o.ID)
	}
	accounts, err := h.Accounts.ForOrders(r.Context(), ids)
	if err != nil {
		h.internalError(w, r, "read payment accounts of orders", err)
		return
	}
	for _, id := range accounts.Unreadable {
		h.Log.Error("billing api: the payment account of an order cannot be opened", "order_id", id, "code", CodeAccountUnreadable)
		if out.Errors == nil {
			out.Errors = map[string]string{}
		}
		out.Errors[id] = CodeAccountUnreadable
	}
	for _, p := range show {
		a, linked := accounts.Found[p.order.ID]
		if !linked {
			continue
		}
		qr, err := billing.VietQRPayload(a.BankBIN, a.AccountNumber, p.in.Amount, p.in.TransferCode)
		if err != nil {
			h.Log.Warn("billing api: no QR payload for an order", "order_id", p.order.ID, "error", err)
			qr = ""
		}
		out.Orders[p.order.ID] = PaymentInstructions{
			BankName: a.BankShortName, BankShortName: a.BankShortName, AccountName: a.AccountName, AccountNumber: a.AccountNumber,
			Amount: p.in.Amount, TransferCode: p.in.TransferCode, BankBIN: a.BankBIN, QRPayload: qr,
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// PgxPendingOrderReader is the PendingOrderReader over the shared billing_order table.
type PgxPendingOrderReader struct{ q *db.Queries }

// NewPgxPendingOrderReader returns a PendingOrderReader over pool.
func NewPgxPendingOrderReader(pool db.DBTX) *PgxPendingOrderReader {
	return &PgxPendingOrderReader{q: db.New(pool)}
}

// PendingOrders implements PendingOrderReader.
func (p *PgxPendingOrderReader) PendingOrders(ctx context.Context, workspaceID string) ([]billing.Order, error) {
	var id pgtype.UUID
	if err := id.Scan(workspaceID); err != nil || !id.Valid {
		return nil, fmt.Errorf("invalid uuid %q", workspaceID)
	}
	rows, err := p.q.ListBillingOrdersByWorkspace(ctx, db.ListBillingOrdersByWorkspaceParams{
		WorkspaceID: id, RowLimit: maxInstructionOrders,
	})
	if err != nil {
		return nil, err
	}
	var out []billing.Order
	for _, row := range rows {
		o := row.BillingOrder
		if o.Status != string(billing.StatusPending) {
			continue
		}
		out = append(out, billing.Order{
			ID: uuidText(o.ID), WorkspaceID: workspaceID, Provider: o.Provider, TransferCode: o.TransferCode,
			Amount: o.Amount, VATAmount: o.VatAmount, Currency: o.Currency, Status: billing.StatusPending,
		})
	}
	return out, nil
}

func uuidText(u pgtype.UUID) string {
	return fmt.Sprintf("%x-%x-%x-%x-%x", u.Bytes[0:4], u.Bytes[4:6], u.Bytes[6:8], u.Bytes[8:10], u.Bytes[10:16])
}
