package console

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/TuPK/multica/platform-management/audit"
	"github.com/TuPK/multica/platform-management/internal/refund"
	"github.com/TuPK/multica/platform-management/internal/staff"
)

// The refund routes on the real service, database and staff middleware. The order costs
// 600000 plus 60000 VAT. A made-up account number and name go into the reason; no
// response, audit row or staff list may carry them into the audit trail.
func TestDBRefundRoutesRecordCompleteAndAudit(t *testing.T) {
	f := newOrderFixture(t)
	f.deps.Refunds = refund.New(f.pool, nil)
	f.h = New(f.deps)
	t.Cleanup(func() {
		f.pool.Exec(context.Background(), `DELETE FROM payment_refund WHERE order_id IN (SELECT id FROM billing_order WHERE workspace_id = $1)`, f.ws)
	})
	billID, billEmail := f.staffUser(staff.RoleBilling)
	supportID, _ := f.staffUser(staff.RoleSupport)
	adminID, _ := f.staffUser(staff.RoleSystemAdmin)

	pending := f.seedOrder("pending", time.Hour, 24*time.Hour)
	paid := f.seedOrder("paid", time.Hour, 24*time.Hour)
	base := "/api/platform/orders/" + paid + "/refunds"
	const reason = "refund to account 9704000011112222 of Nguyen Van Test"

	wantUnknownRoute(t, f.do(supportID, "GET", base, ""))
	wantCode(t, f.do(billID, "POST", "/api/platform/orders/"+pending+"/refunds", `{"amount":1000,"reason":"r"}`), 409, "order_not_paid")
	wantCode(t, f.do(billID, "POST", base, `{"amount":660001,"reason":"r"}`), 409, "refund_exceeds_order")
	wantCode(t, f.do(billID, "POST", base, `{"amount":1000,"reason":""}`), 400, "reason_required")
	wantCode(t, f.do(billID, "POST", base, `{"amount":0,"reason":"r"}`), 400, "invalid_refund")

	rec := f.do(billID, "POST", base, `{"amount":660000,"reason":"`+reason+`"}`)
	wantStatus(t, rec, 201)
	id := decodeJSON(t, rec)["refund"].(map[string]any)["id"].(string)

	rec = f.do(adminID, "GET", base, "")
	wantStatus(t, rec, 200)
	if list := decodeJSON(t, rec)["refunds"].([]any); len(list) != 1 {
		t.Fatalf("refunds = %d, want 1", len(list))
	}

	wantCode(t, f.do(billID, "POST", "/api/platform/refunds/"+id+"/complete", ""), 400, "external_ref_required")
	rec = f.do(billID, "POST", "/api/platform/refunds/"+id+"/complete", `{"external_ref":"FT123"}`)
	wantStatus(t, rec, 200)
	if got := decodeJSON(t, rec); got["order_refunded"] != true {
		t.Fatalf("order_refunded = %v, want true", got["order_refunded"])
	}
	if got := f.orderStatus(paid); got != "refunded" {
		t.Fatalf("order status = %s, want refunded", got)
	}
	wantCode(t, f.do(billID, "POST", "/api/platform/refunds/"+id+"/cancel", ""), 409, "refund_not_recorded")

	rows := f.staffRows(audit.ActionPaymentRefundCompleted, billID)
	if len(rows) != 1 || rows[0].actorLabel != billEmail || rows[0].targetID != id || rows[0].workspaceID != f.ws {
		t.Fatalf("completed audit rows = %+v", rows)
	}
	if recorded := f.staffRows(audit.ActionPaymentRefundRecorded, billID); len(recorded) != 1 {
		t.Fatalf("recorded audit rows = %d, want 1", len(recorded))
	}
	for _, r := range append(rows, f.staffRows(audit.ActionPaymentRefundRecorded, billID)...) {
		for _, bad := range []string{"9704000011112222", "Nguyen"} {
			if strings.Contains(r.detail, bad) {
				t.Errorf("audit detail holds %q: %s", bad, r.detail)
			}
		}
	}
	var bare int
	f.pool.QueryRow(context.Background(), `SELECT count(*) FROM audit_event WHERE workspace_id = $1 AND action LIKE 'payment_refund.%'
		AND (ip <> '192.0.2.1' OR length(request_id) <> 32)`, f.ws).Scan(&bare)
	if bare != 0 {
		t.Errorf("%d refund audit rows lack the client address or a request id", bare)
	}
	t.Cleanup(func() { f.pool.Exec(context.Background(), `DELETE FROM audit_event WHERE workspace_id = $1`, f.ws) })
}
