package console

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/TuPK/multica/platform-management/internal/paymentaccount"
	"github.com/TuPK/multica/platform-management/internal/staff"
)

// Payment accounts: the bank accounts that receive transfers for orders. Only
// system_admin reads or changes them. No route returns the whole account number or
// the account name, and none changes a version in place: a change is a new version
// that a second system administrator approves before it is activated.

// PaymentAccounts is the payment account service of the console.
// *paymentaccount.Service is one.
type PaymentAccounts interface {
	List(ctx context.Context) ([]paymentaccount.PaymentAccount, error)
	Create(ctx context.Context, by paymentaccount.Actor, in paymentaccount.NewAccount) (paymentaccount.Change, error)
	Approve(ctx context.Context, by paymentaccount.Actor, id string) (paymentaccount.Change, error)
	Activate(ctx context.Context, by paymentaccount.Actor, id string) (paymentaccount.Change, error)
	Retire(ctx context.Context, by paymentaccount.Actor, id string) (paymentaccount.Change, error)
	Verify(ctx context.Context, by paymentaccount.Actor, id, number string) (bool, error)
	CreateVerification(ctx context.Context, by paymentaccount.Actor, id string) (paymentaccount.Verification, error)
	ConfirmVerification(ctx context.Context, by paymentaccount.Actor, id, reference string) (paymentaccount.ManualConfirmation, error)
	AdminEmails(ctx context.Context) ([]string, error)
}

// PaymentAccountMailer sends the notice of a change to one system administrator.
// *mailer.Mailer is one.
type PaymentAccountMailer interface {
	SendPaymentAccountNotice(ctx context.Context, to string, n paymentaccount.Notice) error
}

// paymentNoticeTimeout bounds the mail of one change, to all administrators.
const paymentNoticeTimeout = 30 * time.Second

// paymentAccountJSON is a version as the console shows it: the bank, the masked
// number and the state. It has no field that could hold the number or the name.
type paymentAccountJSON struct {
	ID                 string `json:"id"`
	Version            int32  `json:"version"`
	State              string `json:"state"`
	Currency           string `json:"currency"`
	BankBIN            string `json:"bank_bin"`
	BankShortName      string `json:"bank_short_name"`
	AccountLast4       string `json:"account_last4"`
	AccountMasked      string `json:"account_masked"`
	ChangeReason       string `json:"change_reason"`
	CreatedBy          string `json:"created_by"`
	ApprovedBy         string `json:"approved_by"`
	ActivatedBy        string `json:"activated_by"`
	SingleAdminAssumed bool   `json:"single_admin_assumed"`
	VerifiedBy         string `json:"verified_by"`
	// VerifiedAt is set once a test transfer verified the version; the version
	// cannot be activated before. VerificationExpiresAt is set while a code waits
	// for its transfer.
	VerifiedAt            *time.Time `json:"verified_at"`
	VerificationExpiresAt *time.Time `json:"verification_expires_at"`
	CreatedAt             time.Time  `json:"created_at"`
	ApprovedAt            *time.Time `json:"approved_at"`
	ActivatedAt           *time.Time `json:"activated_at"`
	RetiredAt             *time.Time `json:"retired_at"`
}

func toPaymentAccountJSON(a paymentaccount.PaymentAccount) paymentAccountJSON {
	masked := "****"
	if a.Last4 != "" {
		masked += a.Last4
	}
	return paymentAccountJSON{
		ID: a.ID, Version: a.Version, State: a.State, Currency: a.Currency,
		BankBIN: a.BankBIN, BankShortName: a.BankShortName, AccountLast4: a.Last4, AccountMasked: masked,
		ChangeReason: a.ChangeReason, CreatedBy: a.CreatedBy, ApprovedBy: a.ApprovedBy, ActivatedBy: a.ActivatedBy,
		SingleAdminAssumed: a.SingleAdminAssumed,
		VerifiedBy:         a.VerifiedBy, VerifiedAt: a.VerifiedAt, VerificationExpiresAt: a.VerificationExpiresAt,
		CreatedAt: a.CreatedAt, ApprovedAt: a.ApprovedAt, ActivatedAt: a.ActivatedAt, RetiredAt: a.RetiredAt,
	}
}

// failPaymentAccount answers a refusal of the service with its status and code, an
// unknown id with 404, and anything else as fail does: a 500 with no detail.
func (h *Handler) failPaymentAccount(w http.ResponseWriter, r *http.Request, op string, err error) {
	var pe *paymentaccount.Error
	switch {
	case errors.As(err, &pe):
		writeJSON(w, pe.Status, map[string]any{"error": pe.Message, "code": pe.Code})
	case errors.Is(err, paymentaccount.ErrNotFound):
		writeError(w, notFound())
	default:
		h.fail(w, r, op, err)
	}
}

// listPaymentAccounts returns every version, newest first, masked.
func (h *Handler) listPaymentAccounts(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.scopeFor(w, r, staff.ActionPaymentAccountRead); !ok {
		return
	}
	rows, err := h.PaymentAccounts.List(r.Context())
	if err != nil {
		h.fail(w, r, "list payment accounts", err)
		return
	}
	out := make([]paymentAccountJSON, len(rows))
	for i, a := range rows {
		out[i] = toPaymentAccountJSON(a)
	}
	writeJSON(w, http.StatusOK, map[string]any{"payment_accounts": out})
}

// createPaymentAccount stores a new version in pending_activation. The body holds
// the number and the name, so nothing here logs it.
func (h *Handler) createPaymentAccount(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.scopeFor(w, r, staff.ActionPaymentAccountManage); !ok {
		return
	}
	var body struct {
		BankBIN       string `json:"bank_bin"`
		BankShortName string `json:"bank_short_name"`
		AccountNumber string `json:"account_number"`
		AccountName   string `json:"account_name"`
		Currency      string `json:"currency"`
		ChangeReason  string `json:"change_reason"`
	}
	if perr := decodeBody(w, r, &body); perr != nil {
		writeError(w, perr)
		return
	}
	a, err := h.currentActor(r)
	if err != nil {
		h.fail(w, r, "resolve staff actor", err)
		return
	}
	change, err := h.PaymentAccounts.Create(r.Context(), paymentActor(r, a), paymentaccount.NewAccount{
		BankBIN: body.BankBIN, BankShortName: body.BankShortName, AccountNumber: body.AccountNumber,
		AccountName: body.AccountName, Currency: body.Currency, ChangeReason: body.ChangeReason,
	})
	if err != nil {
		h.failPaymentAccount(w, r, "create payment account", err)
		return
	}
	h.notifyPaymentAccount(r, a, change)
	writeJSON(w, http.StatusCreated, map[string]any{"payment_account": toPaymentAccountJSON(change.Account)})
}

func (h *Handler) approvePaymentAccount(w http.ResponseWriter, r *http.Request) {
	h.changePaymentAccount(w, r, "approve payment account", h.PaymentAccounts.Approve)
}

func (h *Handler) activatePaymentAccount(w http.ResponseWriter, r *http.Request) {
	h.changePaymentAccount(w, r, "activate payment account", h.PaymentAccounts.Activate)
}

func (h *Handler) retirePaymentAccount(w http.ResponseWriter, r *http.Request) {
	h.changePaymentAccount(w, r, "retire payment account", h.PaymentAccounts.Retire)
}

// changePaymentAccount runs one of approve, activate and retire on the version of
// the path. The answer carries the number of pending orders that point at an
// account that left use, so the console can warn about them.
func (h *Handler) changePaymentAccount(w http.ResponseWriter, r *http.Request, op string,
	run func(context.Context, paymentaccount.Actor, string) (paymentaccount.Change, error)) {
	if _, ok := h.scopeFor(w, r, staff.ActionPaymentAccountManage); !ok {
		return
	}
	id, perr := pathID(r, "id")
	if perr != nil {
		writeError(w, perr)
		return
	}
	a, err := h.currentActor(r)
	if err != nil {
		h.fail(w, r, "resolve staff actor", err)
		return
	}
	change, err := run(r.Context(), paymentActor(r, a), id)
	if err != nil {
		h.failPaymentAccount(w, r, op, err)
		return
	}
	h.notifyPaymentAccount(r, a, change)
	resp := map[string]any{
		"payment_account":         toPaymentAccountJSON(change.Account),
		"pending_orders_affected": change.PendingOrders,
		"single_admin_assumed":    change.SingleAdminAssumed,
	}
	if change.Retired != nil {
		resp["retired"] = toPaymentAccountJSON(*change.Retired)
	}
	writeJSON(w, http.StatusOK, resp)
}

// verifyPaymentAccount compares a number typed again with the one stored in a version
// and answers only whether they match. The body holds the number, so nothing here
// logs it, and the answer and the audit row never repeat it.
func (h *Handler) verifyPaymentAccount(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.scopeFor(w, r, staff.ActionPaymentAccountManage); !ok {
		return
	}
	id, perr := pathID(r, "id")
	if perr != nil {
		writeError(w, perr)
		return
	}
	var body struct {
		AccountNumber string `json:"account_number"`
	}
	if perr := decodeBody(w, r, &body); perr != nil {
		writeError(w, perr)
		return
	}
	a, err := h.currentActor(r)
	if err != nil {
		h.fail(w, r, "resolve staff actor", err)
		return
	}
	match, err := h.PaymentAccounts.Verify(r.Context(), paymentActor(r, a), id, body.AccountNumber)
	if err != nil {
		h.failPaymentAccount(w, r, "verify payment account", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"match": match})
}

// verificationJSON is the instruction to make the test transfer. The code appears here
// once, in the answer that makes it. The account is the masked number; the whole number
// is never in the answer.
type verificationJSON struct {
	PaymentAccountID string    `json:"payment_account_id"`
	Code             string    `json:"code"`
	Amount           int64     `json:"amount"`
	Currency         string    `json:"currency"`
	BankShortName    string    `json:"bank_short_name"`
	AccountMasked    string    `json:"account_masked"`
	ExpiresAt        time.Time `json:"expires_at"`
}

// createPaymentAccountVerification makes the verification code of a version and answers
// with how to make the test transfer.
func (h *Handler) createPaymentAccountVerification(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.scopeFor(w, r, staff.ActionPaymentAccountManage); !ok {
		return
	}
	id, perr := pathID(r, "id")
	if perr != nil {
		writeError(w, perr)
		return
	}
	a, err := h.currentActor(r)
	if err != nil {
		h.fail(w, r, "resolve staff actor", err)
		return
	}
	v, err := h.PaymentAccounts.CreateVerification(r.Context(), paymentActor(r, a), id)
	if err != nil {
		h.failPaymentAccount(w, r, "create payment account verification", err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"verification": verificationJSON{
		PaymentAccountID: v.PaymentAccountID, Code: v.Code, Amount: v.Amount, Currency: v.Currency,
		BankShortName: v.BankShortName, AccountMasked: v.AccountMasked, ExpiresAt: v.ExpiresAt,
	}})
}

// confirmPaymentAccountVerification records, for a version whose provider sends no
// webhook, that a system administrator other than the one who made the code saw the
// test transfer arrive.
func (h *Handler) confirmPaymentAccountVerification(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.scopeFor(w, r, staff.ActionPaymentAccountManage); !ok {
		return
	}
	id, perr := pathID(r, "id")
	if perr != nil {
		writeError(w, perr)
		return
	}
	var body struct {
		BankReference string `json:"bank_reference"`
	}
	if perr := decodeBody(w, r, &body); perr != nil {
		writeError(w, perr)
		return
	}
	a, err := h.currentActor(r)
	if err != nil {
		h.fail(w, r, "resolve staff actor", err)
		return
	}
	c, err := h.PaymentAccounts.ConfirmVerification(r.Context(), paymentActor(r, a), id, body.BankReference)
	if err != nil {
		h.failPaymentAccount(w, r, "confirm payment account verification", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"payment_account":      toPaymentAccountJSON(c.Account),
		"single_admin_assumed": c.SingleAdminAssumed,
	})
}

// notifyPaymentAccount tells every system administrator about a change. It runs
// after the change is committed and never fails the request: with no email provider,
// or when a send fails, it logs the event and the version id, never the content of
// the notice or an account value.
func (h *Handler) notifyPaymentAccount(r *http.Request, by actor, c paymentaccount.Change) {
	log := h.Log.With("event", c.Event, "payment_account_id", c.Account.ID)
	if h.PaymentAccountMail == nil {
		log.Warn("payment account notice not sent: no email provider is configured")
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), paymentNoticeTimeout)
	defer cancel()
	emails, err := h.PaymentAccounts.AdminEmails(ctx)
	if err != nil {
		log.Error("payment account notice not sent: the system administrators could not be listed", "error", err)
		return
	}
	notice := c.Notice(by.Email)
	failed := 0
	for _, to := range emails {
		if err := h.PaymentAccountMail.SendPaymentAccountNotice(ctx, to, notice); err != nil {
			failed++
		}
	}
	if failed > 0 {
		log.Warn("payment account notice not delivered to every system administrator", "failed", failed, "recipients", len(emails))
	}
}

// paymentActor is the staff member of the request for the payment account service, with
// the origin of the request for the audit row.
func paymentActor(r *http.Request, a actor) paymentaccount.Actor {
	return paymentaccount.Actor{ID: a.ID, Label: a.Email, Origin: originOf(r)}
}
