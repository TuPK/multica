package mailer

import (
	"context"
	"encoding/json"
	"io"
	"mime"
	"mime/quotedprintable"
	"strings"
	"testing"
	"time"
)

func sentSignupApproved(t *testing.T, msg SignupApprovedEmail) (htmlBody, subj string) {
	t.Helper()
	h := &fakeHTTP{}
	logger, _ := capture()
	m, err := New(resendConfig(), h, nil, logger)
	if err != nil {
		t.Fatal(err)
	}
	if err := m.SendSignupApproved(context.Background(), to, msg); err != nil {
		t.Fatalf("SendSignupApproved: %v", err)
	}
	if h.req == nil {
		t.Fatal("SendSignupApproved sent nothing")
	}
	var body struct {
		To      []string `json:"to"`
		Subject string   `json:"subject"`
		HTML    string   `json:"html"`
	}
	if err := json.Unmarshal(h.body, &body); err != nil {
		t.Fatalf("unmarshal resend payload: %v", err)
	}
	if len(body.To) != 1 || body.To[0] != to {
		t.Fatalf("to = %v, want [%s]", body.To, to)
	}
	return body.HTML, body.Subject
}

func TestSendSignupApprovedVietnameseDefaultAndFields(t *testing.T) {
	trialEnd := time.Date(2026, 12, 8, 18, 0, 0, 0, time.UTC) // 2026-12-09 in ICT (UTC+7)
	htmlBody, subj := sentSignupApproved(t, SignupApprovedEmail{
		PlanKey:     "pro",
		PlanName:    "Pro <Team>",
		AccountKind: "business",
		AppURL:      "https://app.example.com",
		TrialEndsAt: &trialEnd,
	})

	if !strings.Contains(subj, "Tài khoản Delegora đã được kích hoạt") {
		t.Errorf("subject = %q", subj)
	}
	for _, want := range []string{
		"Tài khoản Delegora của bạn đã được kích hoạt",
		"Pro &lt;Team&gt;",
		"Doanh nghiệp",
		"09/12/2026",
		"https://app.example.com",
	} {
		if !strings.Contains(htmlBody, want) {
			t.Errorf("body lacks %q: %s", want, htmlBody)
		}
	}
	if strings.Contains(htmlBody, "<Team>") {
		t.Errorf("plan name was not escaped: %s", htmlBody)
	}
}

func TestSendSignupApprovedEnglishAndPlanFallbacks(t *testing.T) {
	htmlBody, subj := sentSignupApproved(t, SignupApprovedEmail{
		PlanKey:     "",
		PlanName:    "",
		AccountKind: "individual",
		Language:    "en",
	})

	if subj != signupApprovedSubjectEN {
		t.Errorf("subject = %q, want %q", subj, signupApprovedSubjectEN)
	}
	for _, want := range []string{
		"Your Delegora account has been activated",
		"Plan: <strong>Free</strong>",
		"Account type: <strong>Individual</strong>",
	} {
		if !strings.Contains(htmlBody, want) {
			t.Errorf("body lacks %q: %s", want, htmlBody)
		}
	}
	if strings.Contains(htmlBody, "Trial ends") {
		t.Errorf("unexpected trial line when TrialEndsAt is nil: %s", htmlBody)
	}
}

func TestSendSignupApprovedRejectsBadAppURL(t *testing.T) {
	for _, bad := range []string{
		"ftp://app.example.com",
		"https://app.example.com?next=/x",
		"https://user:pass@app.example.com",
		"/relative",
	} {
		h := &fakeHTTP{}
		logger, _ := capture()
		m, err := New(resendConfig(), h, nil, logger)
		if err != nil {
			t.Fatal(err)
		}
		err = m.SendSignupApproved(context.Background(), to, SignupApprovedEmail{
			PlanKey: "free",
			AppURL:  bad,
		})
		if err == nil {
			t.Errorf("SendSignupApproved accepted invalid AppURL %q", bad)
		}
		if h.req != nil {
			t.Errorf("SendSignupApproved hit transport on invalid AppURL %q", bad)
		}
	}
}

func TestSendSignupApprovedSMTPEncodesUTF8(t *testing.T) {
	sess := &fakeSession{}
	dialer := &fakeDialer{sessions: []*fakeSession{sess}}
	logger, _ := capture()
	m, err := New(smtpConfig(), nil, dialer, logger)
	if err != nil {
		t.Fatal(err)
	}

	err = m.SendSignupApproved(context.Background(), to, SignupApprovedEmail{
		PlanKey:     "free",
		AccountKind: "individual",
		Language:    "vi",
	})
	if err != nil {
		t.Fatalf("SendSignupApproved over SMTP: %v", err)
	}

	raw := sess.data.String()
	if !strings.Contains(raw, "Content-Transfer-Encoding: quoted-printable\r\n") {
		t.Fatalf("expected quoted-printable header in raw SMTP message:\n%s", raw)
	}
	headerAndBody := strings.SplitN(raw, "\r\n\r\n", 2)
	if len(headerAndBody) != 2 {
		t.Fatalf("malformed SMTP message:\n%s", raw)
	}
	var subjLine string
	for _, line := range strings.Split(headerAndBody[0], "\r\n") {
		if strings.HasPrefix(line, "Subject: ") {
			subjLine = strings.TrimPrefix(line, "Subject: ")
			break
		}
	}
	dec := new(mime.WordDecoder)
	decodedSubj, err := dec.DecodeHeader(subjLine)
	if err != nil {
		t.Fatalf("decode subject %q: %v", subjLine, err)
	}
	if decodedSubj != signupApprovedSubjectVI {
		t.Errorf("decoded subject = %q, want %q", decodedSubj, signupApprovedSubjectVI)
	}

	decodedBodyBytes, err := io.ReadAll(quotedprintable.NewReader(strings.NewReader(headerAndBody[1])))
	if err != nil {
		t.Fatalf("decode quoted-printable body: %v", err)
	}
	decodedBody := string(decodedBodyBytes)
	for _, want := range []string{"kích hoạt", "Free", "Cá nhân"} {
		if !strings.Contains(decodedBody, want) {
			t.Errorf("decoded SMTP body lacks %q:\n%s", want, decodedBody)
		}
	}
}
