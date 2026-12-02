package billing

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"testing"
)

// A transfer whose note carries the verification code of a payment account is a check
// of that account. The bank accounts, codes and events here are made up; the webhook is
// simulated with a signature made from a test secret, and no bank is called.

type fakeVerifier struct {
	confirm bool
	err     error
	calls   []fakeVerifierCall
}

type fakeVerifierCall struct {
	provider, eventID, content, currency string
	amount                               int64
}

func (f *fakeVerifier) ConfirmTestTransfer(_ context.Context, provider, eventID, content string, amount int64, currency string) (bool, error) {
	f.calls = append(f.calls, fakeVerifierCall{provider, eventID, content, currency, amount})
	return f.confirm, f.err
}

func sepayBody(id int64, content string, amount int64) []byte {
	return []byte(fmt.Sprintf(`{"id":%d,"code":null,"content":%q,"transactionDate":"2026-11-17 09:30:15","transferType":"in","transferAmount":%d}`, id, content, amount))
}

func newVerifierWebhook(t *testing.T, store *fakeNoticeStore, v TestTransferConfirmer, logs *bytes.Buffer) (http.Handler, *fakeReconciler) {
	t.Helper()
	rec := &fakeReconciler{store: store}
	reg, err := NewRegistry("vnd=sepay", func(string) string { return testSePaySecret })
	if err != nil {
		t.Fatal(err)
	}
	return NewWebhookHandler(WebhookDeps{
		Registry: reg, Notices: store, Reconciler: rec, Verifier: v, Log: slog.New(slog.NewTextHandler(logs, nil)),
	}), rec
}

// A matched test transfer writes no notice and reconciles no order.
func TestMatchedTestTransferLeavesNoNoticeAndNoOrderLookup(t *testing.T) {
	store := newFakeNoticeStore()
	var logs bytes.Buffer
	v := &fakeVerifier{confirm: true}
	h, rec := newVerifierWebhook(t, store, v, &logs)
	body := sepayBody(7001, "ck VRFABCDEFGH MULABCDEFGH", 1000)

	resp := postWebhook(h, webhookTestPath, body, sepayHeaders(testSePaySecret, body))
	if resp.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.Code)
	}
	if store.insertCount() != 0 || len(rec.ids) != 0 || len(store.transitions) != 0 {
		t.Fatalf("a test transfer reached the order flow: %d inserts, %d reconciles, %d transitions", store.insertCount(), len(rec.ids), len(store.transitions))
	}
	want := fakeVerifierCall{"sepay", "7001", "ck VRFABCDEFGH MULABCDEFGH", "VND", 1000}
	if len(v.calls) != 1 || v.calls[0] != want {
		t.Fatalf("verifier calls = %+v, want %+v", v.calls, want)
	}
	if !strings.Contains(logs.String(), "verification_confirmed") || strings.Contains(logs.String(), "VRFABCDEFGH") {
		t.Fatalf("log = %s", logs.String())
	}
}

// A transfer that matches no version goes on as an ordinary transfer: it is stored and
// reconciled, so the money is not lost from view.
func TestUnmatchedTestTransferIsAnOrdinaryTransfer(t *testing.T) {
	store := newFakeNoticeStore()
	var logs bytes.Buffer
	v := &fakeVerifier{}
	h, rec := newVerifierWebhook(t, store, v, &logs)
	body := sepayBody(7002, "ck VRFABCDEFGH", 1000)

	if resp := postWebhook(h, webhookTestPath, body, sepayHeaders(testSePaySecret, body)); resp.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.Code)
	}
	if store.insertCount() != 1 || len(rec.ids) != 1 {
		t.Fatalf("%d inserts, %d reconciles, want 1 and 1", store.insertCount(), len(rec.ids))
	}
}

// A store error of the verifier is a 503, so the provider sends the event again, and
// nothing else is written.
func TestVerifierErrorIs503AndWritesNothing(t *testing.T) {
	store := newFakeNoticeStore()
	var logs bytes.Buffer
	h, rec := newVerifierWebhook(t, store, &fakeVerifier{err: errors.New("db down")}, &logs)
	body := sepayBody(7003, "VRFABCDEFGH", 1000)

	if resp := postWebhook(h, webhookTestPath, body, sepayHeaders(testSePaySecret, body)); resp.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503", resp.Code)
	}
	if store.insertCount() != 0 || len(rec.ids) != 0 {
		t.Fatal("a failed verification wrote a notice")
	}
}

// The signature is checked before the note is read: a forged transfer verifies nothing.
func TestForgedTestTransferIsNotPassedToTheVerifier(t *testing.T) {
	store := newFakeNoticeStore()
	var logs bytes.Buffer
	v := &fakeVerifier{confirm: true}
	h, _ := newVerifierWebhook(t, store, v, &logs)
	body := sepayBody(7004, "VRFABCDEFGH", 1000)

	if resp := postWebhook(h, webhookTestPath, body, sepayHeaders("not-the-secret", body)); resp.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", resp.Code)
	}
	if len(v.calls) != 0 {
		t.Fatalf("a forged transfer reached the verifier: %+v", v.calls)
	}
}

func TestSePayNotificationCarriesTheNote(t *testing.T) {
	body := sepayBody(7005, "ck VRFABCDEFGH", 1000)
	n, err := NewSePayProvider(testSePaySecret).ParseNotification(body, sepayHeaders(testSePaySecret, body))
	if err != nil || n.Content != "ck VRFABCDEFGH" || n.TransferCode != "" || n.Amount != 1000 {
		t.Fatalf("notification = %+v, %v", n, err)
	}
}
