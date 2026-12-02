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
	err   error
	calls []string
}

func (f *fakeRefunds) row(status string) refund.Refund {
	return refund.Refund{ID: refundID, OrderID: refundOrderID, Amount: 1000, Currency: "vnd", Status: status}
}

func (f *fakeRefunds) List(_ context.Context, _ string) ([]refund.Refund, error) {
	f.calls = append(f.calls, "list")
	return []refund.Refund{f.row("recorded")}, f.err
}

func (f *fakeRefunds) Record(_ context.Context, _ refund.Actor, _ string, _ refund.NewRefund) (refund.Refund, error) {
	f.calls = append(f.calls, "record")
	return f.row("recorded"), f.err
}

func (f *fakeRefunds) Complete(_ context.Context, _ refund.Actor, _, _ string) (refund.Result, error) {
	f.calls = append(f.calls, "complete")
	return refund.Result{Refund: f.row("completed")}, f.err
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
