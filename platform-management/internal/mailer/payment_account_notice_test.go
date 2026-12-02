package mailer

import (
	"strings"
	"testing"

	"github.com/TuPK/multica/platform-management/internal/paymentaccount"
)

// The notice names the old and the new last four characters, labels the single
// administrator assumption, escapes the actor, and never has a number to print.
func TestPaymentAccountNoticeShowsLast4AndAssumption(t *testing.T) {
	n := paymentaccount.Notice{
		Event: paymentaccount.EventActivated, Version: 3, Currency: "vnd", BankShortName: "Fakebank",
		Last4: "0067", ActiveBeforeLast4: "0042", ActiveAfterLast4: "0067",
		PendingOrders: 2, SingleAdminAssumed: true, ActorLabel: "<ops>@example.test",
	}
	body := paymentAccountNoticeBody(n)
	for _, want := range []string{"****0067", "****0042", "Fakebank", "Version: 3", "2 pending order(s)",
		paymentaccount.SingleAdminAssumptionLabel, "&lt;ops&gt;@example.test"} {
		if !strings.Contains(body, want) {
			t.Errorf("notice lacks %q:\n%s", want, body)
		}
	}
	if strings.Contains(body, "<ops>") {
		t.Errorf("the actor is not escaped:\n%s", body)
	}
	if got := paymentAccountSubject(n.Event); strings.ContainsAny(got, "0123456789") {
		t.Errorf("subject %q carries a digit", got)
	}
}

func TestPaymentAccountNoticeWithoutAssumptionOrOrders(t *testing.T) {
	body := paymentAccountNoticeBody(paymentaccount.Notice{
		Event: paymentaccount.EventCreated, Version: 1, Currency: "vnd", BankShortName: "Fakebank", Last4: "0067",
	})
	if strings.Contains(body, paymentaccount.SingleAdminAssumptionLabel) || strings.Contains(body, "pending order") {
		t.Errorf("an ordinary notice shows an assumption or an order count:\n%s", body)
	}
	if !strings.Contains(body, "Receiving account before: none") {
		t.Errorf("no account in use must read none:\n%s", body)
	}
}
