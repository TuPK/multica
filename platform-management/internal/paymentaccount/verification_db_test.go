package paymentaccount

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/TuPK/multica/platform-management/audit"
)

// DB-backed, on the fixture of service_db_test.go. The codes, numbers and references
// are made up; no transfer happens, a provider event is only simulated by a call.

const (
	provider = "sepay"
	// testAmount is the technical test amount, as the bank would report it.
	testAmount = VerificationAmount
)

func (f *svcFixture) code(id string) string {
	f.t.Helper()
	v, err := f.svc.CreateVerification(context.Background(), actorA, id)
	if err != nil {
		f.t.Fatalf("create verification: %v", err)
	}
	return v.Code
}

func (f *svcFixture) verifiedAt(id string) (verified bool, by string) {
	f.t.Helper()
	var b *string
	if err := f.pool.QueryRow(context.Background(),
		`SELECT verified_at IS NOT NULL, verified_by FROM platform_payment_account WHERE id = $1`, id).Scan(&verified, &b); err != nil {
		f.t.Fatal(err)
	}
	if b != nil {
		by = *b
	}
	return verified, by
}

func (f *svcFixture) expire(id string) {
	f.t.Helper()
	if _, err := f.pool.Exec(context.Background(),
		`UPDATE platform_payment_account SET verification_expires_at = now() - interval '1 minute' WHERE id = $1`, id); err != nil {
		f.t.Fatal(err)
	}
}

func (f *svcFixture) transfer(event, content string, amount int64, currency string) TestTransferOutcome {
	f.t.Helper()
	out, err := f.svc.MatchTestTransfer(context.Background(), provider, event, content, amount, currency)
	if err != nil {
		f.t.Fatalf("MatchTestTransfer: %v", err)
	}
	return out
}

func TestActivationNeedsAVerifiedVersion(t *testing.T) {
	f := newSvcFixture(t)
	ctx := context.Background()
	c := f.create(actorA, sampleNumber)
	if _, err := f.svc.Approve(ctx, actorB, c.Account.ID); err != nil {
		t.Fatal(err)
	}

	_, err := f.svc.Activate(ctx, actorB, c.Account.ID)
	wantRefusal(t, err, http.StatusConflict, CodeVerificationRequired)
	// A code that was made but not matched does not verify either.
	f.code(c.Account.ID)
	_, err = f.svc.Activate(ctx, actorB, c.Account.ID)
	wantRefusal(t, err, http.StatusConflict, CodeVerificationRequired)
	if f.state(c.Account.ID) != StatePendingActivation || len(f.activeIDs()) != 0 {
		t.Fatal("a refused activation changed the version")
	}

	f.verify(c.Account.ID)
	if _, err := f.svc.Activate(ctx, actorB, c.Account.ID); err != nil {
		t.Fatalf("activate a verified version: %v", err)
	}
}

// Only a transfer with the right code, amount and currency sets verified_at.
func TestVerifiedAtComesOnlyFromAMatchingTransfer(t *testing.T) {
	f := newSvcFixture(t)
	c := f.create(actorA, sampleNumber)
	code := f.code(c.Account.ID)

	out := f.transfer("1001", "chuyen khoan "+code, testAmount, "VND")
	if !out.Confirmed || out.PaymentAccountID != c.Account.ID {
		t.Fatalf("outcome = %+v", out)
	}
	verified, by := f.verifiedAt(c.Account.ID)
	if !verified || by != "sepay:1001" {
		t.Fatalf("verified = %v by %q", verified, by)
	}

	// The audit row is the provider's, as a system actor, and holds no code.
	rows := f.auditRows(audit.ActionPaymentAccountVerificationConfirmed, c.Account.ID)
	if len(rows) != 1 || !strings.Contains(rows[0], `"event_id": "1001"`) || strings.Contains(rows[0], code) {
		t.Fatalf("confirmed audit = %v", rows)
	}
	var actorType, label string
	if err := f.pool.QueryRow(context.Background(), `SELECT actor_type, actor_label FROM audit_event WHERE action = $1 AND target_id = $2`,
		audit.ActionPaymentAccountVerificationConfirmed, c.Account.ID).Scan(&actorType, &label); err != nil || actorType != audit.ActorSystem || label != "provider:sepay" {
		t.Fatalf("actor = %q %q, %v", actorType, label, err)
	}
}

func TestWrongExpiredAndUsedCodesDoNotVerify(t *testing.T) {
	f := newSvcFixture(t)
	c := f.create(actorA, sampleNumber)
	code := f.code(c.Account.ID)
	other := f.create(actorA, "5550000077")

	wrong := "VRFJKLMNPQR"
	if wrong == code {
		wrong = "VRFJKLMNPQS"
	}
	for _, tc := range []struct {
		name, content string
		amount        int64
		currency      string
		reason        string
	}{
		{"wrong code", "ck " + wrong, testAmount, "VND", "no_match"},
		{"no code", "chuyen khoan", testAmount, "VND", "not_a_test_transfer"},
		{"order transfer code only", "MULABCDEFGH", testAmount, "VND", "not_a_test_transfer"},
		{"amount below", code, testAmount - 1, "VND", "amount_mismatch"},
		{"amount above", code, testAmount + 1, "VND", "amount_mismatch"},
		{"currency", code, testAmount, "USD", "currency_mismatch"},
	} {
		got := f.transfer("2000", tc.content, tc.amount, tc.currency)
		if got.Confirmed || got.Reason != tc.reason {
			t.Errorf("%s: outcome = %+v, want not confirmed with %s", tc.name, got, tc.reason)
		}
		if v, _ := f.verifiedAt(c.Account.ID); v {
			t.Fatalf("%s verified the version", tc.name)
		}
	}
	if v, _ := f.verifiedAt(other.Account.ID); v {
		t.Fatal("a transfer verified a version that has no code")
	}

	// A refused transfer leaves the code alive: the right one still works afterwards.
	if out := f.transfer("2001", code, testAmount, "vnd"); !out.Confirmed {
		t.Fatalf("the right transfer after the wrong ones: %+v", out)
	}
	// A code works one time, whatever event brings it.
	if out := f.transfer("2002", code, testAmount, "VND"); out.Confirmed {
		t.Fatalf("a used code verified again: %+v", out)
	}
	if rows := f.auditRows(audit.ActionPaymentAccountVerificationConfirmed, c.Account.ID); len(rows) != 1 {
		t.Fatalf("confirmed audit rows = %d, want 1", len(rows))
	}
	var stored *string
	if err := f.pool.QueryRow(context.Background(), `SELECT verification_code FROM platform_payment_account WHERE id = $1`, c.Account.ID).Scan(&stored); err != nil || stored != nil {
		t.Fatalf("the used code is still stored: %v %v", stored, err)
	}
}

func TestExpiredCodeDoesNotVerify(t *testing.T) {
	f := newSvcFixture(t)
	c := f.create(actorA, sampleNumber)
	code := f.code(c.Account.ID)
	f.expire(c.Account.ID)

	if out := f.transfer("3000", code, testAmount, "VND"); out.Confirmed || out.Reason != "no_match" {
		t.Fatalf("outcome = %+v", out)
	}
	if v, _ := f.verifiedAt(c.Account.ID); v {
		t.Fatal("an expired code verified the version")
	}
	_, err := f.svc.ConfirmVerification(context.Background(), actorB, c.Account.ID, "ref")
	wantRefusal(t, err, http.StatusConflict, CodeVerificationExpired)

	// A new code works.
	if out := f.transfer("3001", f.code(c.Account.ID), testAmount, "VND"); !out.Confirmed {
		t.Fatalf("the new code: %+v", out)
	}
}

// A new code replaces the old one, and the table holds only a hash of it.
func TestNewCodeReplacesTheOldAndOnlyAHashIsStored(t *testing.T) {
	f := newSvcFixture(t)
	c := f.create(actorA, sampleNumber)
	first := f.code(c.Account.ID)
	second := f.code(c.Account.ID)
	if first == second {
		t.Fatal("two codes are equal")
	}
	if out := f.transfer("4000", first, testAmount, "VND"); out.Confirmed {
		t.Fatal("a replaced code verified")
	}
	var stored string
	var amount int64
	if err := f.pool.QueryRow(context.Background(), `SELECT verification_code, verification_amount FROM platform_payment_account WHERE id = $1`, c.Account.ID).Scan(&stored, &amount); err != nil {
		t.Fatal(err)
	}
	if stored == second || strings.Contains(stored, second) || len(stored) != 64 || amount != VerificationAmount {
		t.Fatalf("stored code %q, amount %d", stored, amount)
	}
	for _, row := range f.auditRows(audit.ActionPaymentAccountVerificationCreated, c.Account.ID) {
		if strings.Contains(row, first) || strings.Contains(row, second) {
			t.Fatalf("audit shows a code: %s", row)
		}
	}
	if rows := f.auditRows(audit.ActionPaymentAccountVerificationCreated, c.Account.ID); len(rows) != 2 {
		t.Fatalf("created audit rows = %d, want 2", len(rows))
	}
}

// The same provider event twice, also at the same time, verifies once.
func TestRepeatOfTheSameEventConfirmsOnce(t *testing.T) {
	f := newSvcFixture(t)
	c := f.create(actorA, sampleNumber)
	code := f.code(c.Account.ID)

	for range 3 {
		if out := f.transfer("5000", code, testAmount, "VND"); !out.Confirmed {
			t.Fatalf("a repeat of the event: %+v", out)
		}
	}
	if rows := f.auditRows(audit.ActionPaymentAccountVerificationConfirmed, c.Account.ID); len(rows) != 1 {
		t.Fatalf("confirmed audit rows = %d, want 1", len(rows))
	}
}

func TestVerificationNeedsAVersionThatWaits(t *testing.T) {
	f := newSvcFixture(t)
	ctx := context.Background()
	c := f.ready(sampleNumber)
	_, err := f.svc.CreateVerification(ctx, actorA, c.Account.ID)
	wantRefusal(t, err, http.StatusConflict, CodeAlreadyVerified)
	_, err = f.svc.ConfirmVerification(ctx, actorB, c.Account.ID, "ref")
	wantRefusal(t, err, http.StatusConflict, CodeAlreadyVerified)

	d := f.create(actorA, "5550000077")
	if _, err := f.svc.Retire(ctx, actorB, d.Account.ID); err != nil {
		t.Fatal(err)
	}
	_, err = f.svc.CreateVerification(ctx, actorA, d.Account.ID)
	wantRefusal(t, err, http.StatusConflict, CodeNotPending)

	_, err = f.svc.CreateVerification(ctx, actorA, "not-a-uuid")
	if err != ErrNotFound {
		t.Fatalf("malformed id: %v", err)
	}
}

// Manual provider: someone other than the person who made the code confirms.
func TestManualConfirmationNeedsAnotherAdministrator(t *testing.T) {
	f := newSvcFixture(t)
	ctx := context.Background()
	c := f.create(actorA, sampleNumber)

	_, err := f.svc.ConfirmVerification(ctx, actorB, c.Account.ID, "ref")
	wantRefusal(t, err, http.StatusConflict, CodeNoVerification)

	f.code(c.Account.ID)
	_, err = f.svc.ConfirmVerification(ctx, actorA, c.Account.ID, "ref")
	wantRefusal(t, err, http.StatusForbidden, CodeSecondConfirmer)
	if v, _ := f.verifiedAt(c.Account.ID); v {
		t.Fatal("the person who made the code verified the version")
	}
	for _, bad := range []string{"", "   ", strings.Repeat("x", 101)} {
		_, err = f.svc.ConfirmVerification(ctx, actorB, c.Account.ID, bad)
		wantRefusal(t, err, http.StatusBadRequest, CodeInvalid)
	}

	got, err := f.svc.ConfirmVerification(ctx, actorB, c.Account.ID, "  statement line 7 ")
	if err != nil || got.SingleAdminAssumed || got.Account.VerifiedAt == nil || got.Account.VerifiedBy != "manual:"+actorB.ID {
		t.Fatalf("confirm = %+v, %v", got, err)
	}
	rows := f.auditRows(audit.ActionPaymentAccountVerificationConfirmed, c.Account.ID)
	if len(rows) != 1 || !strings.Contains(rows[0], `"provider": "manual"`) || !strings.Contains(rows[0], "statement line 7") || strings.Contains(rows[0], "assumption") {
		t.Fatalf("confirmed audit = %v", rows)
	}
	// The code was used.
	_, err = f.svc.ConfirmVerification(ctx, actorB, c.Account.ID, "ref")
	wantRefusal(t, err, http.StatusConflict, CodeAlreadyVerified)
}

// With one active system administrator the same person may confirm, and the
// confirmation carries the label of the assumption, as an approval does.
func TestManualConfirmationBySoleAdministratorCarriesTheLabel(t *testing.T) {
	f := newSvcFixture(t)
	ctx := context.Background()
	f.setAdmins(actorA)
	c := f.create(actorA, sampleNumber)
	f.code(c.Account.ID)

	got, err := f.svc.ConfirmVerification(ctx, actorA, c.Account.ID, "ref")
	if err != nil || !got.SingleAdminAssumed || got.Account.VerifiedAt == nil {
		t.Fatalf("confirm = %+v, %v", got, err)
	}
	rows := f.auditRows(audit.ActionPaymentAccountVerificationConfirmed, c.Account.ID)
	if len(rows) != 1 || !strings.Contains(rows[0], SingleAdminAssumptionLabel) {
		t.Fatalf("confirmed audit = %v", rows)
	}
}

// The view shows when a code waits and when the version was verified, never the code.
func TestViewShowsVerificationState(t *testing.T) {
	f := newSvcFixture(t)
	c := f.create(actorA, sampleNumber)
	list := func() PaymentAccount {
		rows, err := f.svc.List(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range rows {
			if r.ID == c.Account.ID {
				return r
			}
		}
		t.Fatal("version not listed")
		return PaymentAccount{}
	}
	if a := list(); a.VerifiedAt != nil || a.VerificationExpiresAt != nil {
		t.Fatalf("a new version = %+v", a)
	}
	f.code(c.Account.ID)
	if a := list(); a.VerifiedAt != nil || a.VerificationExpiresAt == nil {
		t.Fatalf("with a code = %+v", a)
	}
	f.verify(c.Account.ID)
	if a := list(); a.VerifiedAt == nil || a.VerifiedBy == "" {
		t.Fatalf("verified = %+v", a)
	}
}
