package zalo

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/TuPK/multica/server/internal/integrations/channel"
)

type webhookRig struct {
	router  http.Handler
	webhook *Webhook
	handler *recordingHandler
	bot     *fakeBotServer
	store   *fakeStore
	enabled bool
}

func newWebhookRig(t *testing.T, mode string) *webhookRig {
	t.Helper()
	box := testBox(t)
	rig := &webhookRig{handler: newRecordingHandler(), bot: newFakeBotServer(t), enabled: true}
	rig.store = newFakeStore(testInstallation(t, box, mode))
	rig.webhook = NewWebhook(WebhookDeps{
		ChannelDeps: ChannelDeps{
			Store: rig.store, Decrypt: box.Open, Logger: testLogger(),
			APIBase: rig.bot.srv.URL, Dedup: &memDedup{}, AcceptsMedia: true,
			Enabled: func(context.Context) bool { return rig.enabled },
		},
		Handler: rig.handler.Handle,
	})
	r := chi.NewRouter()
	r.Post("/api/zalo/webhook/{installationId}", rig.webhook.ServeHTTP)
	rig.router = r
	return rig
}

func (r *webhookRig) post(secret string, body []byte) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/api/zalo/webhook/"+uuidString(testUUID(1)), bytes.NewReader(body))
	if secret != "" {
		req.Header.Set("X-Bot-Api-Secret-Token", secret)
	}
	rec := httptest.NewRecorder()
	r.router.ServeHTTP(rec, req)
	return rec
}

const textEventBody = `{"event_name":"message.text.received","message":{"message_id":"m-1","date":1750316131602,"message_type":"CHAT_TEXT","from":{"id":"user-1","display_name":"Ted","is_bot":false},"chat":{"id":"user-1","chat_type":"PRIVATE"},"text":"Xin chào"}}`

func TestZaloWebhookRejectsWrongOrMissingSecretWithoutProcessing(t *testing.T) {
	for name, secret := range map[string]string{"missing": "", "wrong": "not-the-secret", "prefix": testWebhookSecret[:8]} {
		t.Run(name, func(t *testing.T) {
			rig := newWebhookRig(t, ModeWebhook)
			rec := rig.post(secret, []byte(textEventBody))
			if rec.Code != http.StatusForbidden {
				t.Fatalf("status = %d, want 403", rec.Code)
			}
			rig.webhook.Wait()
			if n := len(rig.handler.messages()); n != 0 {
				t.Fatalf("handler ran %d times for a bad secret", n)
			}
		})
	}
}

func TestZaloWebhookAnswers403ForUnknownRevokedAndPollingInstallations(t *testing.T) {
	rig := newWebhookRig(t, ModeWebhook)
	// Unknown installation: same answer as a wrong secret, so the route does not
	// reveal which ids exist.
	req := httptest.NewRequest(http.MethodPost, "/api/zalo/webhook/"+uuidString(testUUID(42)), strings.NewReader(textEventBody))
	req.Header.Set("X-Bot-Api-Secret-Token", testWebhookSecret)
	rec := httptest.NewRecorder()
	rig.router.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("unknown installation: status = %d, want 403", rec.Code)
	}

	row := rig.store.get(testUUID(1))
	row.Status = "revoked"
	rig.store.rows[row.ID] = row
	if rec := rig.post(testWebhookSecret, []byte(textEventBody)); rec.Code != http.StatusForbidden {
		t.Fatalf("revoked installation: status = %d, want 403", rec.Code)
	}

	polling := newWebhookRig(t, ModePolling)
	if rec := polling.post(testWebhookSecret, []byte(textEventBody)); rec.Code != http.StatusForbidden {
		t.Fatalf("polling installation: status = %d, want 403 (webhook and polling exclude each other)", rec.Code)
	}
	polling.webhook.Wait()
	if len(polling.handler.messages()) != 0 {
		t.Fatal("a polling installation processed a webhook event")
	}
}

func TestZaloWebhookAnswers200BeforeProcessingFinishes(t *testing.T) {
	rig := newWebhookRig(t, ModeWebhook)
	rig.handler.block = make(chan struct{})

	done := make(chan *httptest.ResponseRecorder, 1)
	go func() { done <- rig.post(testWebhookSecret, []byte(textEventBody)) }()

	select {
	case rec := <-done:
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", rec.Code)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("the response waited for processing")
	}
	// Processing is still blocked: the handler was entered but has not returned.
	select {
	case <-rig.handler.got:
	case <-time.After(3 * time.Second):
		t.Fatal("the event was never processed")
	}
	if n := len(rig.handler.messages()); n != 0 {
		t.Fatalf("handler finished while blocked: %d", n)
	}
	close(rig.handler.block)
	rig.webhook.Wait()
	msgs := rig.handler.messages()
	if len(msgs) != 1 {
		t.Fatalf("processed %d messages, want 1", len(msgs))
	}
	m := msgs[0]
	if m.MessageID != "m-1" || m.Text != "Xin chào" || m.Type != channel.MsgTypeText ||
		m.Source.ChannelType != TypeZalo || m.Source.ChatID != "user-1" || m.Source.SenderID != "user-1" ||
		m.Source.ChatType != channel.ChatTypeP2P {
		t.Fatalf("inbound message = %+v", m)
	}
}

func TestZaloWebhookRejectsBodiesOver64KiB(t *testing.T) {
	rig := newWebhookRig(t, ModeWebhook)
	big := `{"event_name":"message.text.received","message":{"message_id":"m-big","text":"` + strings.Repeat("a", 64<<10) + `"}}`
	rec := rig.post(testWebhookSecret, []byte(big))
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("status = %d, want 413", rec.Code)
	}
	rig.webhook.Wait()
	if len(rig.handler.messages()) != 0 {
		t.Fatal("an oversized body was processed")
	}
	// A body just under the cap is accepted.
	ok := `{"event_name":"message.text.received","message":{"message_id":"m-ok","from":{"id":"u"},"chat":{"id":"u","chat_type":"PRIVATE"},"text":"` + strings.Repeat("a", 60<<10) + `"}}`
	if rec := rig.post(testWebhookSecret, []byte(ok)); rec.Code != http.StatusOK {
		t.Fatalf("a 60 KiB body: status = %d, want 200", rec.Code)
	}
	rig.webhook.Wait()
}

func TestZaloWebhookIsNotFoundWhileTheChannelIsOff(t *testing.T) {
	rig := newWebhookRig(t, ModeWebhook)
	rig.enabled = false
	if rec := rig.post(testWebhookSecret, []byte(textEventBody)); rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
	rig.webhook.Wait()
	if len(rig.handler.messages()) != 0 {
		t.Fatal("a disabled channel processed an event")
	}
}

func TestZaloWebhookMalformedBodyIsAcknowledgedAndIgnored(t *testing.T) {
	rig := newWebhookRig(t, ModeWebhook)
	// Zalo retries anything that is not a 2xx; a body that can never parse must
	// not make it retry forever.
	if rec := rig.post(testWebhookSecret, []byte(`{not json`)); rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	rig.webhook.Wait()
	if len(rig.handler.messages()) != 0 {
		t.Fatal("malformed body reached the handler")
	}
}
