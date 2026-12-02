package console

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/TuPK/multica/platform-management/internal/refund"
)

const (
	refundOrderID = "cccccccc-0000-0000-0000-0000000000a1"
	refundID      = "cccccccc-0000-0000-0000-0000000000b1"
)

// fakeRefunds answers the refund routes without a database. err, when set, is every answer.
type fakeRefunds struct {
	err      error
	calls    []string
	lastNew  refund.NewRefund
	lastDone refund.CompleteInput
	result   refund.Result
}

func (f *fakeRefunds) row(status string) refund.Refund {
	return refund.Refund{ID: refundID, OrderID: refundOrderID, Amount: 1000, Currency: "vnd", Status: status}
}

func (f *fakeRefunds) List(_ context.Context, _ string) ([]refund.Refund, error) {
	f.calls = append(f.calls, "list")
	return []refund.Refund{f.row("recorded")}, f.err
}

func (f *fakeRefunds) Record(_ context.Context, _ refund.Actor, _ string, in refund.NewRefund) (refund.Refund, error) {
	f.calls = append(f.calls, "record")
	f.lastNew = in
	return f.row("recorded"), f.err
}

func (f *fakeRefunds) Complete(_ context.Context, _ refund.Actor, _ string, in refund.CompleteInput) (refund.Result, error) {
	f.calls = append(f.calls, "complete")
	f.lastDone = in
	res := f.result
	res.Refund = f.row("completed")
	return res, f.err
}

func (f *fakeRefunds) Cancel(_ context.Context, _ refund.Actor, _ string) (refund.Refund, error) {
	f.calls = append(f.calls, "cancel")
	return f.row("canceled"), f.err
}

// A refused role never reaches the service.
func TestRefundRoutesRefuseOtherRolesBeforeTheService(t *testing.T) {
	e := newEnv(t)
	for _, user := range []string{suppID, tadminID} {
		wantUnknownRoute(t, e.do(user, "GET", "/api/platform/orders/"+refundOrderID+"/refunds", ""))
		wantUnknownRoute(t, e.do(user, "POST", "/api/platform/orders/"+refundOrderID+"/refunds", `{"amount":1,"reason":"r"}`))
		wantUnknownRoute(t, e.do(user, "POST", "/api/platform/refunds/"+refundID+"/complete", ""))
		wantUnknownRoute(t, e.do(user, "POST", "/api/platform/refunds/"+refundID+"/cancel", ""))
	}
	if len(e.refunds.calls) != 0 {
		t.Fatalf("a refused role reached the service: %v", e.refunds.calls)
	}
}

func TestRefundRoutesMapRefusalsToTheirCodes(t *testing.T) {
	e := newEnv(t)
	post := "/api/platform/orders/" + refundOrderID + "/refunds"
	for _, c := range []struct {
		err    error
		status int
		code   string
	}{
		{&refund.Error{Status: http.StatusConflict, Code: refund.CodeOrderNotPaid, Message: "x"}, 409, refund.CodeOrderNotPaid},
		{&refund.Error{Status: http.StatusConflict, Code: refund.CodeExceedsTotal, Message: "x"}, 409, refund.CodeExceedsTotal},
		{refund.ErrNotFound, 404, "not_found"},
		{errors.New("password is hunter2"), 500, "internal"},
	} {
		e.refunds.err = c.err
		rec := e.do(billID, "POST", post, `{"amount":1000,"reason":"r"}`)
		wantCode(t, rec, c.status, c.code)
		if strings.Contains(rec.Body.String(), "hunter2") {
			t.Fatalf("a 500 shows its cause: %s", rec.Body)
		}
	}
	e.refunds.err = nil
	wantCode(t, e.do(billID, "GET", "/api/platform/orders/not-a-uuid/refunds", ""), 400, "invalid_id")
	wantCode(t, e.do(billID, "POST", "/api/platform/refunds/not-a-uuid/cancel", ""), 400, "invalid_id")
	wantCode(t, e.do(billID, "POST", post, `{"amount":1,"reason":"r","bank_account":"123"}`), 400, "invalid_body")
}

// The notice route records a notice refund, and its refusals keep their codes.
func TestNoticeRefundRouteRecordsTheNoticeKind(t *testing.T) {
	e := newEnv(t)
	path := "/api/platform/payment-notices/" + refundOrderID + "/refunds"
	wantUnknownRoute(t, e.do(suppID, "POST", path, `{"amount":1,"reason":"r"}`))
	wantStatus(t, e.do(billID, "POST", path, `{"amount":1000,"reason":"r"}`), 201)
	if e.refunds.lastNew.Kind != refund.KindNotice || e.refunds.lastNew.Amount != 1000 {
		t.Fatalf("Record input = %+v, want a notice refund of 1000", e.refunds.lastNew)
	}
	wantStatus(t, e.do(billID, "POST", "/api/platform/orders/"+refundOrderID+"/refunds", `{"amount":1000,"reason":"r"}`), 201)
	if e.refunds.lastNew.Kind != refund.KindOrder {
		t.Fatalf("the order route recorded kind %q", e.refunds.lastNew.Kind)
	}
	for _, code := range []string{refund.CodeNoticeNotRefundable, refund.CodeExceedsNotice} {
		e.refunds.err = &refund.Error{Status: http.StatusConflict, Code: code, Message: "x"}
		wantCode(t, e.do(billID, "POST", path, `{"amount":1000,"reason":"r"}`), 409, code)
	}
}

// complete passes revoke_entitlement through and answers what the service did.
func TestCompleteRefundPassesTheRevokeChoice(t *testing.T) {
	e := newEnv(t)
	path := "/api/platform/refunds/" + refundID + "/complete"
	e.refunds.result = refund.Result{OrderRefunded: true, EntitlementRevoked: true}
	rec := e.do(billID, "POST", path, `{"external_ref":"R"}`)
	wantStatus(t, rec, 200)
	if got := decodeJSON(t, rec); got["entitlement_revoked"] != true || got["order_refunded"] != true {
		t.Fatalf("answer = %v", got)
	}
	if e.refunds.lastDone.RevokeEntitlement != nil {
		t.Fatalf("an absent revoke_entitlement must reach the service as nil (default true)")
	}
	wantStatus(t, e.do(billID, "POST", path, `{"revoke_entitlement":false,"revoke_reason":"goodwill"}`), 200)
	if v := e.refunds.lastDone.RevokeEntitlement; v == nil || *v || e.refunds.lastDone.KeepReason != "goodwill" {
		t.Fatalf("service input = %+v", e.refunds.lastDone)
	}
}
