package console

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
	"testing"

	"github.com/TuPK/multica/platform-management/internal/paymentaccount"
	"github.com/TuPK/multica/platform-management/internal/staff"
)

const dbPayReason = "console-test: payment account"

// The payment account routes on the real service, the real database and the real
// staff middleware. The key is made up and protects nothing. A made-up number goes
// in; no response, audit row, log line or notice may show it, or the holder's name.
func TestDBPaymentAccountFlowShowsNoNumberAnywhere(t *testing.T) {
	f := newDBFixture(t)
	ctx := context.Background()
	var foreign int
	if err := f.pool.QueryRow(ctx, `SELECT count(*) FROM platform_payment_account WHERE currency = 'vnd' AND change_reason NOT LIKE 'console-test:%'`).Scan(&foreign); err != nil {
		t.Fatal(err)
	}
	if foreign > 0 {
		t.Skip("the test database holds vnd payment accounts that this test did not write")
	}
	clean := func() {
		f.exec(`DELETE FROM audit_event WHERE target_type = 'payment_account' AND target_id IN (SELECT id::text FROM platform_payment_account WHERE change_reason LIKE 'console-test:%')`)
		f.exec(`DELETE FROM platform_payment_account WHERE change_reason LIKE 'console-test:%'`)
	}
	clean()
	t.Cleanup(clean)

	cipher, err := paymentaccount.NewCipher(bytes.Repeat([]byte{0x33}, 32), paymentaccount.CurrentKeyID)
	if err != nil {
		t.Fatal(err)
	}
	logs := &bytes.Buffer{}
	mail := &fakePaymentMail{}
	deps := f.deps
	deps.PaymentAccounts = paymentaccount.NewService(f.pool, cipher)
	deps.PaymentAccountMail = mail
	deps.Log = slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	f.h = New(deps)

	creatorID, creatorMail := f.staffUser(staff.RoleSystemAdmin)
	approverID, approverMail := f.staffUser(staff.RoleSystemAdmin)
	billingID, _ := f.staffUser(staff.RoleBilling)

	const base = "/api/platform/payment-accounts"
	body := `{"bank_bin":"970400","bank_short_name":"Fakebank","account_number":"` + fakeNumber +
		`","account_name":"` + fakeName + `","currency":"vnd","change_reason":"` + dbPayReason + `"}`

	// billing has payments.manage and is still refused.
	wantUnknownRoute(t, f.do(billingID, "GET", base, ""))
	wantUnknownRoute(t, f.do(billingID, "POST", base, body))

	// Bad input names the field and not the value.
	rec := f.do(creatorID, "POST", base, strings.Replace(body, `"970400"`, `"97O400"`, 1))
	wantCode(t, rec, 400, "invalid_payment_account")
	if strings.Contains(rec.Body.String(), fakeNumber) {
		t.Fatalf("a refusal shows the number: %s", rec.Body)
	}

	rec = f.do(creatorID, "POST", base, body)
	wantStatus(t, rec, http.StatusCreated)
	responses := []string{rec.Body.String()}
	id := decode(t, rec)["payment_account"].(map[string]any)["id"].(string)

	// A version cannot be activated before a test transfer verifies it. The code is
	// shown once, in the answer that makes it, and a second administrator confirms the
	// transfer by hand because this test has no provider webhook.
	wantCode(t, f.do(approverID, "POST", base+"/"+id+"/activate", ""), http.StatusConflict, "verification_required")
	rec = f.do(creatorID, "POST", base+"/"+id+"/verification", "")
	wantStatus(t, rec, http.StatusCreated)
	verification, _ := decode(t, rec)["verification"].(map[string]any)
	code, _ := verification["code"].(string)
	if !paymentaccount.ValidVerificationCode(code) || verification["amount"] != float64(paymentaccount.VerificationAmount) || verification["account_masked"] != "****0067" {
		t.Fatalf("verification = %v", verification)
	}
	if strings.Contains(rec.Body.String(), fakeNumber) || strings.Contains(rec.Body.String(), fakeName) {
		t.Fatalf("the instruction shows the account: %s", rec.Body)
	}
	confirm := base + "/" + id + "/verification/confirm"
	wantCode(t, f.do(creatorID, "POST", confirm, `{"bank_reference":"REF-1"}`), http.StatusForbidden, "second_confirmer_required")
	wantCode(t, f.do(approverID, "POST", confirm, `{"bank_reference":""}`), http.StatusBadRequest, "invalid_payment_account")
	rec = f.do(approverID, "POST", confirm, `{"bank_reference":"REF-1"}`)
	wantStatus(t, rec, http.StatusOK)
	responses = append(responses, rec.Body.String())
	if a, _ := decode(t, rec)["payment_account"].(map[string]any); a["verified_at"] == nil || a["verified_by"] != "manual:"+approverID {
		t.Fatalf("confirmed version = %v", a)
	}
	wantCode(t, f.do(approverID, "POST", confirm, `{"bank_reference":"REF-1"}`), http.StatusConflict, "already_verified")

	rec = f.do(creatorID, "POST", base+"/"+id+"/approve", "")
	wantCode(t, rec, http.StatusForbidden, "second_approver_required")
	responses = append(responses, rec.Body.String())
	rec = f.do(creatorID, "POST", base+"/"+id+"/activate", "")
	wantCode(t, rec, http.StatusForbidden, "second_approver_required")
	rec = f.do(approverID, "POST", base+"/"+id+"/activate", "")
	wantCode(t, rec, http.StatusConflict, "approval_required")

	rec = f.do(approverID, "POST", base+"/"+id+"/approve", "")
	wantStatus(t, rec, http.StatusOK)
	responses = append(responses, rec.Body.String())
	rec = f.do(creatorID, "POST", base+"/"+id+"/activate", "")
	wantStatus(t, rec, http.StatusOK)
	responses = append(responses, rec.Body.String())
	answer := decode(t, rec)
	if answer["pending_orders_affected"] != float64(0) || answer["single_admin_assumed"] != false {
		t.Fatalf("activation answer = %v", answer)
	}

	rec = f.do(approverID, "GET", base, "")
	wantStatus(t, rec, http.StatusOK)
	responses = append(responses, rec.Body.String())
	var list struct {
		PaymentAccounts []map[string]any `json:"payment_accounts"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	var ours map[string]any
	for _, a := range list.PaymentAccounts {
		if a["id"] == id {
			ours = a
		}
	}
	if ours == nil || ours["state"] != "active" || ours["account_masked"] != "****0067" || ours["created_by"] != creatorID || ours["approved_by"] != approverID || ours["activated_by"] != creatorID {
		t.Fatalf("listed version = %v", ours)
	}

	rec = f.do(approverID, "POST", base+"/"+id+"/retire", "")
	wantStatus(t, rec, http.StatusOK)
	responses = append(responses, rec.Body.String())
	if n := f.count(`SELECT count(*) FROM platform_payment_account WHERE state = 'active' AND currency = 'vnd'`); n != 0 {
		t.Fatalf("%d active rows after the retirement", n)
	}

	// Verify answers only whether the typed number matches, for a retired version too, and
	// sends no notice. billing is refused like on every payment account route.
	wantUnknownRoute(t, f.do(billingID, "POST", base+"/"+id+"/verify", `{"account_number":"`+fakeNumber+`"}`))
	rec = f.do(approverID, "POST", base+"/"+id+"/verify", `{"account_number":"`+fakeNumber+`"}`)
	wantStatus(t, rec, http.StatusOK)
	if got := strings.TrimSpace(rec.Body.String()); got != `{"match":true}` {
		t.Fatalf("matching verify answered %s", got)
	}
	responses = append(responses, rec.Body.String())
	rec = f.do(approverID, "POST", base+"/"+id+"/verify", `{"account_number":"7654300012"}`)
	wantStatus(t, rec, http.StatusOK)
	if got := strings.TrimSpace(rec.Body.String()); got != `{"match":false}` {
		t.Fatalf("different number answered %s", got)
	}
	responses = append(responses, rec.Body.String())
	wantCode(t, f.do(approverID, "POST", base+"/"+id+"/verify", `{"account_number":""}`), 400, "invalid_payment_account")
	if n := f.count(`SELECT count(*) FROM audit_event WHERE action = 'payment_account.verified' AND target_id = $1`, id); n != 2 {
		t.Fatalf("%d verified audit rows, want 2 (the refused one writes none)", n)
	}

	// Every notice reached both administrators, and the logs and audit rows hold no value.
	to := map[string]int{}
	for _, s := range mail.sent {
		to[s.to]++
	}
	if to[creatorMail] != 4 || to[approverMail] != 4 {
		t.Fatalf("notices per administrator = %v, want 4 each (created, approved, activated, retired)", to)
	}
	for _, leaked := range []string{fakeNumber, "7654300012", fakeName} {
		for i, r := range responses {
			if strings.Contains(r, leaked) {
				t.Errorf("response %d shows %q: %s", i, leaked, r)
			}
		}
		if strings.Contains(logs.String(), leaked) {
			t.Errorf("the log shows %q: %s", leaked, logs)
		}
		if n := f.count(`SELECT count(*) FROM audit_event WHERE target_type = 'payment_account' AND (detail::text LIKE '%' || $1 || '%' OR target_label LIKE '%' || $1 || '%' OR actor_label LIKE '%' || $1 || '%')`, leaked); n != 0 {
			t.Errorf("%d audit rows show %q", n, leaked)
		}
	}
	if strings.Contains(logs.String(), code) {
		t.Errorf("the log shows the verification code: %s", logs)
	}
	if n := f.count(`SELECT count(*) FROM audit_event WHERE target_type = 'payment_account' AND detail::text LIKE '%' || $1 || '%'`, code); n != 0 {
		t.Errorf("%d audit rows show the verification code", n)
	}
	for _, action := range []string{"created", "approved", "activated", "retired"} {
		if n := f.count(`SELECT count(*) FROM audit_event WHERE action = 'payment_account.' || $1 AND target_id = $2`, action, id); n != 1 {
			t.Errorf("payment_account.%s audit rows = %d, want 1", action, n)
		}
	}
	// Each account action records the address without its port and a request id.
	if n := f.count(`SELECT count(*) FROM audit_event WHERE target_type = 'payment_account' AND target_id = $1
		AND (ip <> '192.0.2.1' OR length(request_id) <> 32)`, id); n != 0 {
		t.Errorf("%d payment account audit rows lack the client address or a request id", n)
	}
}
