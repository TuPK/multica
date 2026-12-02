package console

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/TuPK/multica/platform-management/internal/paymentaccount"
)

// The routes of the accounts that receive transfers, on fakes. The number below is
// a made-up value: nothing may show it back.
const (
	payAccID       = "bbbbbbbb-0000-0000-0000-0000000000a1"
	fakeNumber     = "1234500067"
	fakeName       = "FAKE HOLDER NAME"
	payAccountBody = `{"bank_bin":"970400","bank_short_name":"Fakebank","account_number":"` + fakeNumber +
		`","account_name":"` + fakeName + `","currency":"vnd","change_reason":"new collection account"}`
)

type fakePaymentAccounts struct {
	calls  []string
	rows   []paymentaccount.PaymentAccount
	change paymentaccount.Change
	err    error
	emails []string
	match  bool
	// assumed is the SingleAdminAssumed of a manual confirmation.
	assumed bool
	// verified holds the account number of each Verify call.
	verified []string
}

func newFakePaymentAccounts() *fakePaymentAccounts {
	acct := paymentaccount.PaymentAccount{
		ID: payAccID, Version: 2, State: paymentaccount.StatePendingActivation, Currency: "vnd",
		BankBIN: "970400", BankShortName: "Fakebank", Last4: "0067", Fingerprint: "ffff",
		CreatedBy: adminID, ChangeReason: "new collection account", CreatedAt: t0,
	}
	return &fakePaymentAccounts{
		rows:   []paymentaccount.PaymentAccount{acct},
		change: paymentaccount.Change{Account: acct, ActiveBeforeLast4: "0042", ActiveAfterLast4: "0067", PendingOrders: 3},
		emails: []string{adminMail, "second-admin@example.com"},
	}
}

func (f *fakePaymentAccounts) List(context.Context) ([]paymentaccount.PaymentAccount, error) {
	f.calls = append(f.calls, "list")
	return f.rows, f.err
}

func (f *fakePaymentAccounts) done(event string, call string) (paymentaccount.Change, error) {
	f.calls = append(f.calls, call)
	c := f.change
	c.Event = event
	return c, f.err
}

func (f *fakePaymentAccounts) Create(_ context.Context, _ paymentaccount.Actor, in paymentaccount.NewAccount) (paymentaccount.Change, error) {
	return f.done(paymentaccount.EventCreated, "create "+in.Currency)
}

func (f *fakePaymentAccounts) Approve(_ context.Context, _ paymentaccount.Actor, id string) (paymentaccount.Change, error) {
	return f.done(paymentaccount.EventApproved, "approve "+id)
}

func (f *fakePaymentAccounts) Activate(_ context.Context, _ paymentaccount.Actor, id string) (paymentaccount.Change, error) {
	return f.done(paymentaccount.EventActivated, "activate "+id)
}

func (f *fakePaymentAccounts) Retire(_ context.Context, _ paymentaccount.Actor, id string) (paymentaccount.Change, error) {
	return f.done(paymentaccount.EventRetired, "retire "+id)
}

func (f *fakePaymentAccounts) Verify(_ context.Context, _ paymentaccount.Actor, id, number string) (bool, error) {
	f.calls = append(f.calls, "verify "+id)
	f.verified = append(f.verified, number)
	return f.match, f.err
}

func (f *fakePaymentAccounts) CreateVerification(_ context.Context, _ paymentaccount.Actor, id string) (paymentaccount.Verification, error) {
	f.calls = append(f.calls, "verification "+id)
	return paymentaccount.Verification{
		PaymentAccountID: id, Code: "VRFABCDEFGH2", Amount: paymentaccount.VerificationAmount, Currency: "vnd",
		BankShortName: "Fakebank", AccountMasked: "****0067", ExpiresAt: t0,
	}, f.err
}

func (f *fakePaymentAccounts) ConfirmVerification(_ context.Context, _ paymentaccount.Actor, id, reference string) (paymentaccount.ManualConfirmation, error) {
	f.calls = append(f.calls, "confirm "+id+" "+reference)
	return paymentaccount.ManualConfirmation{Account: f.change.Account, SingleAdminAssumed: f.assumed}, f.err
}

func (f *fakePaymentAccounts) AdminEmails(context.Context) ([]string, error) { return f.emails, nil }

type sentNotice struct {
	to     string
	notice paymentaccount.Notice
}

type fakePaymentMail struct {
	sent []sentNotice
	err  error
}

func (m *fakePaymentMail) SendPaymentAccountNotice(_ context.Context, to string, n paymentaccount.Notice) error {
	m.sent = append(m.sent, sentNotice{to, n})
	return m.err
}

// Billing, support and a tenant admin get the 404 of an unknown route on every
// payment account route, and the service is never reached.
func TestPaymentAccountRoutesRefuseEveryRoleButSystemAdmin(t *testing.T) {
	for _, user := range []string{billID, suppID, tadminID, ""} {
		e := newEnv(t)
		base := "/api/platform/payment-accounts"
		wantUnknownRoute(t, e.do(user, "GET", base, ""))
		wantUnknownRoute(t, e.do(user, "POST", base, payAccountBody))
		for _, verb := range []string{"approve", "activate", "retire", "verify", "verification", "verification/confirm"} {
			wantUnknownRoute(t, e.do(user, "POST", base+"/"+payAccID+"/"+verb, ""))
		}
		if len(e.payacc.calls) != 0 || len(e.paymail.sent) != 0 {
			t.Fatalf("a refused request reached the service: %v, %d mails", e.payacc.calls, len(e.paymail.sent))
		}
	}
}

// Q16: no route shows the whole number and none replaces a version in place.
func TestPaymentAccountsHaveNoRevealAndNoPut(t *testing.T) {
	e := newEnv(t)
	base := "/api/platform/payment-accounts"
	for _, c := range []struct{ method, path string }{
		{"GET", base + "/" + payAccID},
		{"POST", base + "/" + payAccID + "/reveal"},
		{"GET", base + "/" + payAccID + "/reveal"},
		{"PUT", base + "/" + payAccID},
		{"PATCH", base + "/" + payAccID},
		{"DELETE", base + "/" + payAccID},
		{"PUT", base},
		{"DELETE", base},
		{"GET", base + "/" + payAccID + "/activate"},
	} {
		wantUnknownRoute(t, e.do(adminID, c.method, c.path, "{}"))
	}
	if len(e.payacc.calls) != 0 {
		t.Fatalf("a route that must not exist reached the service: %v", e.payacc.calls)
	}
}

// The list holds the bank, the masked number and the state, and no value that
// could be the number or the holder's name.
func TestListPaymentAccountsIsMasked(t *testing.T) {
	e := newEnv(t)
	rec := e.do(adminID, "GET", "/api/platform/payment-accounts", "")
	wantStatus(t, rec, http.StatusOK)
	body := rec.Body.String()
	for _, want := range []string{`"account_last4":"0067"`, `"account_masked":"****0067"`, `"state":"pending_activation"`, `"version":2`, `"bank_short_name":"Fakebank"`} {
		if !strings.Contains(body, want) {
			t.Errorf("list lacks %s: %s", want, body)
		}
	}
	for _, leaked := range []string{fakeNumber, "1234500067", fakeName, "sealed", "fingerprint"} {
		if strings.Contains(body, leaked) {
			t.Errorf("list shows %q: %s", leaked, body)
		}
	}
}

// Create, approve, activate and retire each tell every system administrator, with the last
// four characters of the account in use before and after and no number.
func TestPaymentAccountChangesNotifyEverySystemAdmin(t *testing.T) {
	for _, c := range []struct{ verb, event string }{
		{"", paymentaccount.EventCreated},
		{"approve", paymentaccount.EventApproved},
		{"activate", paymentaccount.EventActivated},
		{"retire", paymentaccount.EventRetired},
	} {
		e := newEnv(t)
		path, body := "/api/platform/payment-accounts", payAccountBody
		want := http.StatusCreated
		if c.verb != "" {
			path, body, want = path+"/"+payAccID+"/"+c.verb, "", http.StatusOK
		}
		wantStatus(t, e.do(adminID, "POST", path, body), want)
		if len(e.paymail.sent) != 2 {
			t.Fatalf("%s: %d notices, want one for each of the 2 administrators", c.event, len(e.paymail.sent))
		}
		for i, to := range e.payacc.emails {
			got := e.paymail.sent[i]
			if got.to != to || got.notice.Event != c.event || got.notice.ActiveBeforeLast4 != "0042" || got.notice.Last4 != "0067" {
				t.Errorf("%s: notice %d = %+v", c.event, i, got)
			}
			if got.notice.ActorLabel != adminMail {
				t.Errorf("%s: actor label = %q, want the staff email", c.event, got.notice.ActorLabel)
			}
			if s := fmt.Sprintf("%+v", got.notice); strings.Contains(s, fakeNumber) || strings.Contains(s, fakeName) {
				t.Errorf("%s: the notice carries the account: %s", c.event, s)
			}
		}
	}
}

// With no email provider, or when a send fails, the change still succeeds and the
// log says the notice was not sent without any account value.
func TestPaymentAccountNoticeFailureDoesNotFailTheChange(t *testing.T) {
	e := newEnvMail(t, false)
	wantStatus(t, e.do(adminID, "POST", "/api/platform/payment-accounts", payAccountBody), http.StatusCreated)
	if !strings.Contains(e.logs.String(), "no email provider is configured") {
		t.Fatalf("no log that the notice was skipped: %s", e.logs)
	}

	e = newEnv(t)
	e.paymail.err = errors.New("smtp down")
	wantStatus(t, e.do(adminID, "POST", "/api/platform/payment-accounts/"+payAccID+"/activate", ""), http.StatusOK)
	if !strings.Contains(e.logs.String(), "not delivered") {
		t.Fatalf("no log of the failed notice: %s", e.logs)
	}
	for _, leaked := range []string{fakeNumber, fakeName, "0067"} {
		if strings.Contains(e.logs.String(), leaked) {
			t.Errorf("log shows %q: %s", leaked, e.logs)
		}
	}
}

// The answer of an activation says how many pending orders still use the old
// account, so the console can warn.
func TestActivationAnswerCarriesPendingOrderCount(t *testing.T) {
	e := newEnv(t)
	e.payacc.change.SingleAdminAssumed = true
	retired := e.payacc.change.Account
	retired.ID, retired.State = "bbbbbbbb-0000-0000-0000-0000000000a0", paymentaccount.StateRetired
	e.payacc.change.Retired = &retired
	rec := e.do(adminID, "POST", "/api/platform/payment-accounts/"+payAccID+"/activate", "")
	wantStatus(t, rec, http.StatusOK)
	m := decode(t, rec)
	if m["pending_orders_affected"] != float64(3) || m["single_admin_assumed"] != true {
		t.Fatalf("answer = %v", m)
	}
	if r, _ := m["retired"].(map[string]any); r["state"] != "retired" {
		t.Fatalf("retired = %v", m["retired"])
	}
}

// A refusal of the service keeps its status and code; an internal error is a 500
// with no detail, and the number in the request body is not in the log.
func TestPaymentAccountErrorsKeepCodeAndHideInternals(t *testing.T) {
	e := newEnv(t)
	e.payacc.err = &paymentaccount.Error{Status: 409, Code: paymentaccount.CodeApprovalNeeded, Message: "approve first"}
	wantCode(t, e.do(adminID, "POST", "/api/platform/payment-accounts/"+payAccID+"/activate", ""), 409, "approval_required")

	e.payacc.err = paymentaccount.ErrNotFound
	wantUnknownRouteOrNotFound(t, e.do(adminID, "POST", "/api/platform/payment-accounts/"+payAccID+"/retire", ""))

	e.payacc.err = errors.New("connection to db host internal-db failed")
	rec := e.do(adminID, "POST", "/api/platform/payment-accounts", payAccountBody)
	wantCode(t, rec, 500, "internal")
	if strings.Contains(rec.Body.String(), "internal-db") {
		t.Fatalf("a 500 shows the cause: %s", rec.Body)
	}
	for _, leaked := range []string{fakeNumber, fakeName} {
		if strings.Contains(e.logs.String(), leaked) {
			t.Errorf("log shows the request body value %q: %s", leaked, e.logs)
		}
	}
	if len(e.paymail.sent) != 0 {
		t.Fatalf("a failed change sent %d notices", len(e.paymail.sent))
	}
}

func TestCreatePaymentAccountRefusesUnknownFieldsAndMalformedIDs(t *testing.T) {
	e := newEnv(t)
	wantCode(t, e.do(adminID, "POST", "/api/platform/payment-accounts", `{"account_number":"123","reveal":true}`), 400, "invalid_body")
	wantUnknownRouteOrNotFound(t, e.do(adminID, "POST", "/api/platform/payment-accounts/not-a-uuid/activate", ""))
	if len(e.payacc.calls) != 0 {
		t.Fatalf("a malformed request reached the service: %v", e.payacc.calls)
	}
}

// Q16: verify answers only whether the typed number matches. The answer, the
// notices and the log never repeat the number.
func TestVerifyPaymentAccountAnswersOnlyMatch(t *testing.T) {
	for _, match := range []bool{true, false} {
		e := newEnv(t)
		e.payacc.match = match
		rec := e.do(adminID, "POST", "/api/platform/payment-accounts/"+payAccID+"/verify", `{"account_number":"`+fakeNumber+`"}`)
		wantStatus(t, rec, http.StatusOK)
		m := decode(t, rec)
		if len(m) != 1 || m["match"] != match {
			t.Fatalf("match=%v: answer = %v, want only the match", match, m)
		}
		if strings.Contains(rec.Body.String(), fakeNumber) || strings.Contains(e.logs.String(), fakeNumber) {
			t.Fatalf("the number is in the answer or the log: %s %s", rec.Body, e.logs)
		}
		if len(e.paymail.sent) != 0 {
			t.Fatalf("a verification sent a notice")
		}
		if len(e.payacc.verified) != 1 || e.payacc.verified[0] != fakeNumber {
			t.Fatalf("the service got %v", e.payacc.verified)
		}
	}
}

func TestVerifyPaymentAccountKeepsRefusalsAndRejectsOtherBodies(t *testing.T) {
	e := newEnv(t)
	path := "/api/platform/payment-accounts/" + payAccID + "/verify"
	wantCode(t, e.do(adminID, "POST", path, `{"account_number":"1","reveal":true}`), 400, "invalid_body")
	wantUnknownRouteOrNotFound(t, e.do(adminID, "POST", "/api/platform/payment-accounts/not-a-uuid/verify", `{"account_number":"1"}`))
	if len(e.payacc.calls) != 0 {
		t.Fatalf("a malformed request reached the service: %v", e.payacc.calls)
	}

	e.payacc.err = &paymentaccount.Error{Status: 400, Code: paymentaccount.CodeInvalid, Message: "account_number must be 1 to 64 characters"}
	wantCode(t, e.do(adminID, "POST", path, `{"account_number":""}`), 400, paymentaccount.CodeInvalid)
	e.payacc.err = paymentaccount.ErrNotFound
	wantUnknownRouteOrNotFound(t, e.do(adminID, "POST", path, `{"account_number":"`+fakeNumber+`"}`))
	e.payacc.err = errors.New("connection to db host internal-db failed")
	rec := e.do(adminID, "POST", path, `{"account_number":"`+fakeNumber+`"}`)
	wantCode(t, rec, 500, "internal")
	if strings.Contains(rec.Body.String(), "internal-db") || strings.Contains(e.logs.String(), fakeNumber) {
		t.Fatalf("a 500 shows the cause or the number: %s / %s", rec.Body, e.logs)
	}
}

// The verification code is in the answer that makes it, once. The answer carries the
// masked account and the technical test amount, never the whole number, and the list
// never shows a code or its hash.
func TestCreatePaymentAccountVerificationAnswersWithTheInstruction(t *testing.T) {
	e := newEnv(t)
	rec := e.do(adminID, "POST", "/api/platform/payment-accounts/"+payAccID+"/verification", "")
	wantStatus(t, rec, http.StatusCreated)
	v, _ := decode(t, rec)["verification"].(map[string]any)
	if v["code"] != "VRFABCDEFGH2" || v["amount"] != float64(paymentaccount.VerificationAmount) ||
		v["currency"] != "vnd" || v["account_masked"] != "****0067" || v["payment_account_id"] != payAccID {
		t.Fatalf("verification = %v", v)
	}
	if strings.Contains(rec.Body.String(), fakeNumber) || strings.Contains(e.logs.String(), "VRFABCDEFGH2") {
		t.Fatalf("the number is in the answer or the code is in the log: %s %s", rec.Body, e.logs)
	}
	if len(e.paymail.sent) != 0 {
		t.Fatalf("making a code sent a notice")
	}

	body := e.do(adminID, "GET", "/api/platform/payment-accounts", "").Body.String()
	if strings.Contains(body, "VRFABCDEFGH2") || strings.Contains(body, "verification_code") {
		t.Fatalf("the list shows a code: %s", body)
	}
}

func TestConfirmPaymentAccountVerificationKeepsRefusalsAndTheAssumption(t *testing.T) {
	e := newEnv(t)
	path := "/api/platform/payment-accounts/" + payAccID + "/verification/confirm"
	wantCode(t, e.do(adminID, "POST", path, `{"bank_reference":"R1","extra":1}`), 400, "invalid_body")
	if len(e.payacc.calls) != 0 {
		t.Fatalf("a malformed request reached the service: %v", e.payacc.calls)
	}

	e.payacc.assumed = true
	rec := e.do(adminID, "POST", path, `{"bank_reference":"R1"}`)
	wantStatus(t, rec, http.StatusOK)
	if m := decode(t, rec); m["single_admin_assumed"] != true {
		t.Fatalf("answer = %v", m)
	}

	e.payacc.err = &paymentaccount.Error{Status: 403, Code: paymentaccount.CodeSecondConfirmer, Message: "another administrator must confirm"}
	wantCode(t, e.do(adminID, "POST", path, `{"bank_reference":"R1"}`), 403, "second_confirmer_required")
	e.payacc.err = &paymentaccount.Error{Status: 409, Code: paymentaccount.CodeVerificationRequired, Message: "verify first"}
	wantCode(t, e.do(adminID, "POST", "/api/platform/payment-accounts/"+payAccID+"/activate", ""), 409, "verification_required")
}
