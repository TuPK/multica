package billingapi

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"

	"github.com/TuPK/multica/platform-management/internal/billing"
	"github.com/TuPK/multica/platform-management/internal/trust"
)

type fakePendingOrders struct {
	byWorkspace map[string][]billing.Order
}

func (f *fakePendingOrders) PendingOrders(_ context.Context, ws string) ([]billing.Order, error) {
	return f.byWorkspace[ws], nil
}

// Fake bank: the number is obviously not a real account.
var fakeBank = billing.BankDetails{AccountName: "FAKE ACCOUNT HOLDER", AccountNumber: "0000123456", BankName: "Fake Bank"}

func instructionsEnv(t *testing.T, bank billing.BankDetails, logs io.Writer) (*env, string) {
	t.Helper()
	e := newEnv(t)
	reg, err := billing.NewRegistry("", bank, func(string) string { return "" })
	if err != nil {
		t.Fatal(err)
	}
	code, err := billing.NewTransferCode()
	if err != nil {
		t.Fatal(err)
	}
	orderID := "cccccccc-0000-0000-0000-000012345601"
	h, err := New(Deps{
		Subscriptions: e.subs, Plans: e.plans, Members: e.members, Orders: e.orders, Workspaces: e.spaces,
		PendingOrders: &fakePendingOrders{byWorkspace: map[string][]billing.Order{
			wsID: {{ID: orderID, WorkspaceID: wsID, Provider: billing.ProviderManual, TransferCode: code, Amount: 100000, VATAmount: 10000, Currency: "vnd", Status: billing.StatusPending}},
		}},
		Providers: reg, AppURL: appURL, Log: slog.New(slog.NewTextHandler(logs, nil)),
	})
	if err != nil {
		t.Fatal(err)
	}
	e.h = h.Handler(trust.New(trust.DefaultCIDRs()).RequireUser)
	return e, orderID
}

func TestPaymentInstructionsOfAPendingOrder(t *testing.T) {
	e, orderID := instructionsEnv(t, fakeBank, io.Discard)
	rec := e.do(http.MethodGet, "/api/v1/subscriptions/"+wsID+"/payment-instructions", ownerID, nil, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body)
	}
	got := decode(t, rec)["orders"].(obj)[orderID].(obj)
	if got["bank_name"] != "Fake Bank" || got["account_name"] != "FAKE ACCOUNT HOLDER" || got["account_number"] != "0000123456" ||
		got["amount"] != float64(110000) || !billing.ValidTransferCode(got["transfer_code"].(string)) {
		t.Fatalf("instructions = %v", got)
	}
}

func TestPaymentInstructionsAreEmptyWhenTheBankIsNotConfigured(t *testing.T) {
	e, orderID := instructionsEnv(t, billing.BankDetails{}, io.Discard)
	rec := e.do(http.MethodGet, "/api/v1/subscriptions/"+wsID+"/payment-instructions", ownerID, nil, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body)
	}
	got := decode(t, rec)["orders"].(obj)[orderID].(obj)
	if got["bank_name"] != "" || got["account_name"] != "" || got["account_number"] != "" {
		t.Fatalf("bank fields = %v, want empty", got)
	}
	if got["amount"] != float64(110000) || got["transfer_code"] == "" {
		t.Fatalf("amount and transfer code must stay: %v", got)
	}
}

func TestPaymentInstructionsRefuseNonMembersAndOtherWorkspaces(t *testing.T) {
	e, _ := instructionsEnv(t, fakeBank, io.Discard)
	rec := e.do(http.MethodGet, "/api/v1/subscriptions/"+wsID+"/payment-instructions", strangID, nil, nil)
	if rec.Code != http.StatusNotFound || strings.Contains(rec.Body.String(), "0000123456") {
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
	e, _ := instructionsEnv(t, fakeBank, &logs)
	e.members.err = context.DeadlineExceeded
	e.do(http.MethodGet, "/api/v1/subscriptions/"+wsID+"/payment-instructions", ownerID, nil, nil)
	e.members.err = nil
	e.do(http.MethodGet, "/api/v1/subscriptions/"+wsID+"/payment-instructions", ownerID, nil, nil)
	e.do(http.MethodGet, "/api/v1/subscriptions/"+wsID+"/payment-instructions", strangID, nil, nil)
	if logs.Len() == 0 {
		t.Fatal("the failing call logged nothing, so the check proves nothing")
	}
	if strings.Contains(logs.String(), "0000123456") || strings.Contains(logs.String(), "FAKE ACCOUNT HOLDER") {
		t.Fatalf("log holds bank details: %s", logs.String())
	}
}
