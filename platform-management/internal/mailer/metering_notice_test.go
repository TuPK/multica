package mailer

import (
	"context"
	"encoding/json"
	"regexp"
	"strings"
	"testing"
	"time"
)

// styleAttr matches an inline style attribute, which holds layout, not copy.
var styleAttr = regexp.MustCompile(`style="[^"]*"`)

// The metering notice gives the date and nothing else of the switch: no price, rate
// or margin. The test date is a fixed test value.
func TestSendMeteringNoticeGivesOnlyTheDate(t *testing.T) {
	from := time.Date(2001, 3, 15, 9, 30, 0, 0, time.UTC)
	const wantDay = "March 15, 2001"

	t.Run("resend", func(t *testing.T) {
		h := &fakeHTTP{}
		logger, buf := capture()
		m, _ := New(resendConfig(), h, nil, logger)
		if err := m.SendMeteringNotice(context.Background(), to, from); err != nil {
			t.Fatalf("SendMeteringNotice: %v", err)
		}
		var body struct {
			To      []string `json:"to"`
			Subject string   `json:"subject"`
			HTML    string   `json:"html"`
		}
		if err := json.Unmarshal(h.body, &body); err != nil {
			t.Fatalf("body: %v", err)
		}
		if len(body.To) != 1 || body.To[0] != to {
			t.Errorf("to = %v", body.To)
		}
		if !strings.Contains(body.Subject, wantDay) {
			t.Errorf("subject lacks the date: %q", body.Subject)
		}
		if !strings.Contains(body.HTML, wantDay) {
			t.Errorf("html lacks the date: %s", body.HTML)
		}
		// The words are checked in the copy the customer reads, not in the CSS of the layout.
		copy := strings.ToLower(body.Subject + styleAttr.ReplaceAllString(body.HTML, ""))
		for _, word := range []string{"vnd", "price", "rate", "margin", "fee", "%"} {
			if strings.Contains(copy, word) {
				t.Errorf("the notice names %q: %s", word, body.HTML)
			}
		}
		assertLogClean(t, buf.String(), apiKey)
	})

	t.Run("smtp", func(t *testing.T) {
		s := &fakeSession{}
		logger, buf := capture()
		m, _ := New(smtpConfig(), nil, &fakeDialer{sessions: []*fakeSession{s}}, logger)
		if err := m.SendMeteringNotice(context.Background(), to, from); err != nil {
			t.Fatalf("SendMeteringNotice: %v", err)
		}
		msg := s.data.String()
		if !strings.Contains(msg, "To: "+to+"\r\n") || !strings.Contains(msg, "March 15, 2001") {
			t.Errorf("message lacks the recipient or the date:\n%s", msg)
		}
		assertLogClean(t, buf.String(), password)
	})

	t.Run("rejects a display name", func(t *testing.T) {
		h := &fakeHTTP{}
		m, _ := New(resendConfig(), h, nil, nil)
		if err := m.SendMeteringNotice(context.Background(), "Owner <"+to+">", from); err == nil {
			t.Fatal("a display name was accepted as a recipient")
		}
		if h.req != nil {
			t.Error("a refused recipient still reached the provider")
		}
	})
}
