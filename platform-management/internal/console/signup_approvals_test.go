package console

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/TuPK/multica/platform-management/internal/config"
	"github.com/TuPK/multica/platform-management/internal/mailer"
	"github.com/TuPK/multica/platform-management/internal/platformauth"
	"github.com/TuPK/multica/platform-management/internal/session"
	"github.com/TuPK/multica/platform-management/internal/signupapproval"
	"github.com/TuPK/multica/platform-management/internal/staff"
)

type fakeSignupStore struct {
	mu      sync.Mutex
	users   map[string]signupapproval.User
	notices map[string]*signupapproval.NoticeInfo
}

func (s *fakeSignupStore) Queue(context.Context, int32) ([]signupapproval.User, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]signupapproval.User, 0, len(s.users))
	for _, u := range s.users {
		if u.ApprovalStatus == signupapproval.StatePending {
			out = append(out, u)
		}
	}
	return out, nil
}

func (s *fakeSignupStore) Decide(_ context.Context, by signupapproval.Actor, id, state, _ string) (signupapproval.User, *signupapproval.NoticeInfo, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	u, ok := s.users[id]
	if !ok {
		return signupapproval.User{}, nil, signupapproval.ErrNotFound
	}
	if u.ApprovalStatus != signupapproval.StatePending {
		return signupapproval.User{}, nil, &signupapproval.Error{
			Status:  http.StatusConflict,
			Code:    signupapproval.CodeNotPending,
			Message: "the account has already been decided",
			Extra:   map[string]any{"approval_status": u.ApprovalStatus},
		}
	}
	now := t0
	u.ApprovalStatus = state
	u.DecidedAt = &now
	u.DecidedBy = by.ID
	s.users[id] = u
	if state == signupapproval.StateApproved {
		return u, s.notices[id], nil
	}
	return u, nil, nil
}

type recordedSignupEmail struct {
	To      []string `json:"to"`
	Subject string   `json:"subject"`
	HTML    string   `json:"html"`
}

type recordingMailHTTP struct {
	mu   sync.Mutex
	sent []recordedSignupEmail
}

func (r *recordingMailHTTP) Do(req *http.Request) (*http.Response, error) {
	var payload recordedSignupEmail
	if req.Body != nil {
		raw, _ := io.ReadAll(req.Body)
		_ = json.Unmarshal(raw, &payload)
	}
	r.mu.Lock()
	r.sent = append(r.sent, payload)
	r.mu.Unlock()
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"id":"ok"}`))}, nil
}

func TestApproveSignupEndpointSendsOneActivationEmail(t *testing.T) {
	pendingID := "11111111-1111-1111-1111-111111111111"
	rejectedID := "22222222-2222-2222-2222-222222222222"
	trialEnd := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)

	store := &fakeSignupStore{
		users: map[string]signupapproval.User{
			pendingID: {
				ID:             pendingID,
				Email:          "new-member@example.com",
				Name:           "New Member",
				ApprovalStatus: signupapproval.StatePending,
				CreatedAt:      t0,
			},
			rejectedID: {
				ID:             rejectedID,
				Email:          "other-member@example.com",
				Name:           "Other Member",
				ApprovalStatus: signupapproval.StatePending,
				CreatedAt:      t0,
			},
		},
		notices: map[string]*signupapproval.NoticeInfo{
			pendingID: {
				PlanKey:     "pro",
				PlanName:    "Pro",
				AccountKind: "business",
				Language:    "vi",
				TrialEndsAt: &trialEnd,
			},
		},
	}
	httpRec := &recordingMailHTTP{}
	discardLog := slog.New(slog.NewTextHandler(io.Discard, nil))
	m, err := mailer.New(
		config.Email{Provider: config.ProviderResend, From: "platform@example.com", ResendAPIKey: "re_test_key"},
		httpRec,
		nil,
		discardLog,
	)
	if err != nil {
		t.Fatalf("mailer.New: %v", err)
	}
	dir := &fakeDirectory{
		roles:  map[string]staff.Role{adminID: staff.RoleSystemAdmin},
		emails: map[string]string{adminID: adminMail},
	}
	auth := platformauth.New(platformauth.Deps{
		Config:    platformauth.Config{SessionSecret: secret, ConsoleOrigin: origin},
		Directory: dir,
		Guard:     activeGuard{},
		Log:       discardLog,
		Now:       func() time.Time { return t0 },
	})
	handler := New(Deps{
		RequireStaff:  auth.RequirePlatformStaff,
		RequireOrigin: auth.RequireOrigin,
		Emails:        dir,
		SignupApprovals: signupapproval.New(signupapproval.Deps{
			Store:  store,
			Mailer: m,
			AppURL: "https://app.example.com",
		}),
		Log: discardLog,
		Now: func() time.Time { return t0 },
	})
	call := func(method, path string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, path, nil)
		tok, err := platformauth.SignMFASession(secret, adminID, t0.Add(-time.Minute))
		if err != nil {
			t.Fatal(err)
		}
		req.AddCookie(&http.Cookie{Name: session.CookieName, Value: tok})
		if method != http.MethodGet {
			req.Header.Set("Origin", origin)
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}

	// Approve sends exactly one email with the activation notice, plan, and account kind.
	rec := call(http.MethodPost, "/api/platform/signup-approvals/"+pendingID+"/approve")
	wantStatus(t, rec, http.StatusOK)

	body := decode(t, rec)
	if body["approval_status"] != signupapproval.StateApproved {
		t.Fatalf("approval_status = %v, want approved", body["approval_status"])
	}

	httpRec.mu.Lock()
	if len(httpRec.sent) != 1 {
		httpRec.mu.Unlock()
		t.Fatalf("sent emails = %d, want 1", len(httpRec.sent))
	}
	email := httpRec.sent[0]
	httpRec.mu.Unlock()

	if len(email.To) != 1 || email.To[0] != "new-member@example.com" {
		t.Fatalf("email To = %v, want [new-member@example.com]", email.To)
	}
	for _, want := range []string{"kích hoạt", "Pro", "Doanh nghiệp", "08/12/2026", "https://app.example.com"} {
		if !strings.Contains(email.HTML, want) {
			t.Errorf("email body missing %q:\n%s", want, email.HTML)
		}
	}

	// Repeat approve answers 409 and sends no second email.
	rec2 := call(http.MethodPost, "/api/platform/signup-approvals/"+pendingID+"/approve")
	wantStatus(t, rec2, http.StatusConflict)

	// Reject answers 200 and sends no email.
	recReject := call(http.MethodPost, "/api/platform/signup-approvals/"+rejectedID+"/reject")
	wantStatus(t, recReject, http.StatusOK)

	httpRec.mu.Lock()
	defer httpRec.mu.Unlock()
	if len(httpRec.sent) != 1 {
		t.Fatalf("sent emails after repeat approve and reject = %d, want 1", len(httpRec.sent))
	}
}
