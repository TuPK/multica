package billingapi

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"

	"github.com/TuPK/multica/platform-management/internal/billing"
	"github.com/TuPK/multica/platform-management/internal/paymentaccount"
	"github.com/TuPK/multica/platform-management/internal/trust"
)

type fakePendingOrders struct {
	byWorkspace map[string][]billing.Order
}

func (f *fakePendingOrders) PendingOrders(_ context.Context, ws string) ([]billing.Order, error) {
	return f.byWorkspace[ws], nil
}

// Fake numbers, obviously not real accounts.
const (
	fakeNumber    = "1234500067"
	fakeNewNumber = "7654300012"
	fakeHolder    = "FAKE ACCOUNT HOLDER"
)

type fakeOrderAccounts struct {
	accounts paymentaccount.OrderAccounts
	err      error
	asked    []string
}

func (f *fakeOrderAccounts) ForOrders(_ context.Context, ids []string) (paymentaccount.OrderAccounts, error) {
	f.asked = append(f.asked, ids...)
	return f.accounts, f.err
}

func fakeAccount(number string) paymentaccount.OrderAccount {
	return paymentaccount.OrderAccount{
		PaymentAccountID: "dddddddd-0000-0000-0000-000000000001", Version: 1, BankBIN: "970400",
		BankShortName: "Fakebank", AccountName: fakeHolder, AccountNumber: number,
	}
}

const instructionsOrderID = "cccccccc-0000-0000-0000-000012345601"

func instructionsEnv(t *testing.T, accounts *fakeOrderAccounts, logs io.Writer) *env {
	t.Helper()
	e := newEnv(t)
	reg, err := billing.NewRegistry("", func(string) string { return "" })
	if err != nil {
		t.Fatal(err)
	}
	code, err := billing.NewTransferCode()
	if err != nil {
		t.Fatal(err)
	}
	e.pending = &fakePendingOrders{byWorkspace: map[string][]billing.Order{
		wsID: {{ID: instructionsOrderID, WorkspaceID: wsID, Provider: billing.ProviderManual, TransferCode: code, Amount: 100000, VATAmount: 10000, Currency: "vnd", Status: billing.StatusPending}},
	}}
	h, err := New(Deps{
		Subscriptions: e.subs, Plans: e.plans, Members: e.members, Orders: e.orders, Workspaces: e.spaces,
		PendingOrders: e.pending,
		Providers:     reg, Accounts: accounts, AppURL: appURL, Log: slog.New(slog.NewTextHandler(logs, nil)),
	})
	if err != nil {
		t.Fatal(err)
	}
	e.h = h.Handler(trust.New(trust.DefaultCIDRs()).RequireUser)
	return e
}

func linkedTo(number string) *fakeOrderAccounts {
	return &fakeOrderAccounts{accounts: paymentaccount.OrderAccounts{
		Found: map[string]paymentaccount.OrderAccount{instructionsOrderID: fakeAccount(number)},
	}}
}

func TestPaymentInstructionsOfAPendingOrder(t *testing.T) {
	e := instructionsEnv(t, linkedTo(fakeNumber), io.Discard)
	rec := e.do(http.MethodGet, "/api/v1/subscriptions/"+wsID+"/payment-instructions", ownerID, nil, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body)
	}
	got := decode(t, rec)["orders"].(obj)[instructionsOrderID].(obj)
	if got["bank_name"] != "Fakebank" || got["bank_short_name"] != "Fakebank" || got["account_name"] != fakeHolder || got["account_number"] != fakeNumber ||
		got["amount"] != float64(110000) || !billing.ValidTransferCode(got["transfer_code"].(string)) {
		t.Fatalf("instructions = %v", got)
	}
	want, err := billing.VietQRPayload("970400", fakeNumber, 110000, got["transfer_code"].(string))
	if err != nil {
		t.Fatal(err)
	}
	if got["bank_bin"] != "970400" || got["qr_payload"] != want {
		t.Fatalf("bank_bin = %v, qr_payload = %v, want %s", got["bank_bin"], got["qr_payload"], want)
	}
}

// Only a pending order gets instructions, and so a QR payload.
func TestPaymentInstructionsSkipAnOrderThatIsNotPending(t *testing.T) {
	e := instructionsEnv(t, linkedTo(fakeNumber), io.Discard)
	for _, status := range []billing.Status{billing.StatusPaid, billing.StatusExpired, billing.StatusCanceled} {
		e.pending.byWorkspace[wsID][0].Status = status
		rec := e.do(http.MethodGet, "/api/v1/subscriptions/"+wsID+"/payment-instructions", ownerID, nil, nil)
		if orders := decode(t, rec)["orders"].(obj); len(orders) != 0 || strings.Contains(rec.Body.String(), "qr_payload") {
			t.Fatalf("%s: orders = %v, want none", status, orders)
		}
	}
}

// A payload is never stored: an account whose number cannot make one still
// gets its text instructions, with an empty qr_payload.
func TestPaymentInstructionsLeaveTheQRPayloadEmptyWhenItCannotBeMade(t *testing.T) {
	e := instructionsEnv(t, linkedTo("12 34"), io.Discard)
	rec := e.do(http.MethodGet, "/api/v1/subscriptions/"+wsID+"/payment-instructions", ownerID, nil, nil)
	got := decode(t, rec)["orders"].(obj)[instructionsOrderID].(obj)
	if got["qr_payload"] != "" || got["account_number"] != "12 34" {
		t.Fatalf("instructions = %v", got)
	}
}

// An order that has no link row, or whose account cannot be opened, gets no
// instructions at all, never an entry with empty bank fields.
func TestPaymentInstructionsOmitAnOrderWithoutAnAccount(t *testing.T) {
	var logs bytes.Buffer
	for name, accounts := range map[string]*fakeOrderAccounts{
		"no link":    {},
		"unreadable": {accounts: paymentaccount.OrderAccounts{Unreadable: []string{instructionsOrderID}}},
	} {
		e := instructionsEnv(t, accounts, &logs)
		rec := e.do(http.MethodGet, "/api/v1/subscriptions/"+wsID+"/payment-instructions", ownerID, nil, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: status = %d, body = %s", name, rec.Code, rec.Body)
		}
		body := decode(t, rec)
		if orders := body["orders"].(obj); len(orders) != 0 {
			t.Fatalf("%s: orders = %v, want none", name, orders)
		}
		errs, _ := body["errors"].(obj)
		if name == "unreadable" && errs[instructionsOrderID] != CodeAccountUnreadable {
			t.Fatalf("%s: errors = %v, want %s", name, errs, CodeAccountUnreadable)
		}
		if name == "no link" && len(errs) != 0 {
			t.Fatalf("%s: errors = %v, want none", name, errs)
		}
	}
	if !strings.Contains(logs.String(), CodeAccountUnreadable) {
		t.Fatalf("the unreadable account was not logged: %s", logs.String())
	}
}

func TestPaymentInstructionsFailWhenTheAccountsCannotBeRead(t *testing.T) {
	e := instructionsEnv(t, &fakeOrderAccounts{err: errors.New("db down")}, io.Discard)
	rec := e.do(http.MethodGet, "/api/v1/subscriptions/"+wsID+"/payment-instructions", ownerID, nil, nil)
	if rec.Code != http.StatusInternalServerError || strings.Contains(rec.Body.String(), "db down") {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body)
	}
}

func TestPaymentInstructionsRefuseNonMembersAndOtherWorkspaces(t *testing.T) {
	e := instructionsEnv(t, linkedTo(fakeNumber), io.Discard)
	rec := e.do(http.MethodGet, "/api/v1/subscriptions/"+wsID+"/payment-instructions", strangID, nil, nil)
	if rec.Code != http.StatusNotFound || strings.Contains(rec.Body.String(), fakeNumber) {
		t.Fatalf("non-member: status = %d, body = %s", rec.Code, rec.Body)
	}
	rec = e.do(http.MethodGet, "/api/v1/subscriptions/"+otherWS+"/payment-instructions", ownerID, nil, nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("other workspace: status = %d, want 404", rec.Code)
	}
	rec = e.do(http.MethodGet, "/api/v1/subscriptions/"+wsID+"/payment-instructions", "", nil, nil)
	if rec.Code == http.StatusOK {
		t.Fatalf("no user: status = %d", rec.Code)
	}
}

func TestPaymentInstructionsKeepTheAccountNumberOutOfTheLog(t *testing.T) {
	var logs bytes.Buffer
	e := instructionsEnv(t, linkedTo(fakeNumber), &logs)
	e.members.err = context.DeadlineExceeded
	e.do(http.MethodGet, "/api/v1/subscriptions/"+wsID+"/payment-instructions", ownerID, nil, nil)
	e.members.err = nil
	e.do(http.MethodGet, "/api/v1/subscriptions/"+wsID+"/payment-instructions", ownerID, nil, nil)
	e.do(http.MethodGet, "/api/v1/subscriptions/"+wsID+"/payment-instructions", strangID, nil, nil)
	if logs.Len() == 0 {
		t.Fatal("the failing call logged nothing, so the check proves nothing")
	}
	if strings.Contains(logs.String(), fakeNumber) || strings.Contains(logs.String(), fakeHolder) {
		t.Fatalf("log holds bank details: %s", logs.String())
	}
}
