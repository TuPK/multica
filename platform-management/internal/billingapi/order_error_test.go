package billingapi

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/TuPK/multica/platform-management/internal/billing"
)

func TestNoProviderIs503WithRetryAfter(t *testing.T) {
	h := &Handler{Deps{Log: slog.New(slog.NewTextHandler(io.Discard, nil))}}
	w := httptest.NewRecorder()
	h.orderError(w, httptest.NewRequest(http.MethodPost, "/x", nil), billing.ErrNoProvider)
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503", w.Code)
	}
	if w.Header().Get("Retry-After") == "" {
		t.Fatal("no Retry-After header")
	}
	if !strings.Contains(w.Body.String(), codePaymentProviderUnavailable) {
		t.Fatalf("body %q does not name %s", w.Body.String(), codePaymentProviderUnavailable)
	}
}

func TestOtherOrderErrorIsInternal(t *testing.T) {
	h := &Handler{Deps{Log: slog.New(slog.NewTextHandler(io.Discard, nil))}}
	w := httptest.NewRecorder()
	h.orderError(w, httptest.NewRequest(http.MethodPost, "/x", nil), errors.New("db down"))
	if w.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", w.Code)
	}
}

func TestNoPaymentAccountIs503WithItsOwnCode(t *testing.T) {
	h := &Handler{Deps{Log: slog.New(slog.NewTextHandler(io.Discard, nil))}}
	wrapped := fmt.Errorf("billing: create order: %w", billing.ErrPaymentAccountNotConfigured)
	for name, answer := range map[string]func(w http.ResponseWriter, r *http.Request){
		"order":       func(w http.ResponseWriter, r *http.Request) { h.orderError(w, r, wrapped) },
		"plan change": func(w http.ResponseWriter, r *http.Request) { h.fail(w, r, "create the change order", wrapped) },
	} {
		w := httptest.NewRecorder()
		answer(w, httptest.NewRequest(http.MethodPost, "/x", nil))
		if w.Code != http.StatusServiceUnavailable || w.Header().Get("Retry-After") == "" {
			t.Fatalf("%s: status = %d, Retry-After = %q", name, w.Code, w.Header().Get("Retry-After"))
		}
		if !strings.Contains(w.Body.String(), `"code":"payment_account_not_configured"`) {
			t.Fatalf("%s: body %q does not carry the code", name, w.Body.String())
		}
	}
}
