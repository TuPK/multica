package mailer

import (
	"context"
	"fmt"
	"html"
	"strconv"

	"github.com/TuPK/multica/platform-management/internal/paymentaccount"
)

// paymentAccountSubject is the subject of the notice for each event. It carries
// no account value.
func paymentAccountSubject(event string) string {
	return "Delegora payment account " + event
}

var paymentAccountEventText = map[string]string{
	paymentaccount.EventCreated:   "A new version of the bank account that receives transfers was created and waits for approval.",
	paymentaccount.EventApproved:  "A new version of the bank account that receives transfers was approved and waits for activation.",
	paymentaccount.EventActivated: "A new version of the bank account that receives transfers is now in use.",
	paymentaccount.EventRetired:   "A version of the bank account that receives transfers was taken out of use.",
}

func maskedOrNone(last4 string) string {
	if last4 == "" {
		return "none"
	}
	return "****" + last4
}

// paymentAccountNoticeBody is the HTML of the notice to a system administrator. It
// states the event, the version, the bank, the currency, the last four characters
// of the account in use before and after, and who made the change. It holds neither
// the account number nor the account name, because the Notice has neither.
func paymentAccountNoticeBody(n paymentaccount.Notice) string {
	assumption := ""
	if n.SingleAdminAssumed {
		assumption = fmt.Sprintf(`<p><strong>%s</strong>: this version was approved by the administrator who created it, because no other system administrator is active. Review the change.</p>`,
			html.EscapeString(paymentaccount.SingleAdminAssumptionLabel))
	}
	orders := ""
	if n.PendingOrders > 0 {
		orders = fmt.Sprintf(`<p>%d pending order(s) keep the account they were created with.</p>`, n.PendingOrders)
	}
	text := paymentAccountEventText[n.Event]
	return fmt.Sprintf(`<div style="font-family: sans-serif; max-width: 480px; margin: 0 auto;">
<h2>Payment account change</h2>
<p>%s</p>
<ul>
<li>Version: %s (%s, %s)</li>
<li>This version ends in: %s</li>
<li>Receiving account before: %s</li>
<li>Receiving account after: %s</li>
<li>Made by: %s</li>
</ul>
%s%s<p style="color: #666; font-size: 14px;">If you did not expect this change, retire the version in the platform console and tell your administrators.</p>
</div>`,
		html.EscapeString(text),
		strconv.Itoa(int(n.Version)), html.EscapeString(n.BankShortName), html.EscapeString(n.Currency),
		html.EscapeString(maskedOrNone(n.Last4)),
		html.EscapeString(maskedOrNone(n.ActiveBeforeLast4)),
		html.EscapeString(maskedOrNone(n.ActiveAfterLast4)),
		html.EscapeString(n.ActorLabel),
		assumption, orders)
}

// SendPaymentAccountNotice tells one system administrator that a payment account
// version was created, approved, activated or retired. The address must be a plain
// address.
func (m *Mailer) SendPaymentAccountNotice(ctx context.Context, to string, n paymentaccount.Notice) error {
	return m.deliver(ctx, to, paymentAccountSubject(n.Event), paymentAccountNoticeBody(n), "payment account notice")
}
