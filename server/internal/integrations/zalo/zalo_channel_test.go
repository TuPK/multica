package zalo

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/TuPK/multica/server/internal/integrations/channel"
)

func buildChannel(t *testing.T, mode string, bot *fakeBotServer, store *fakeStore, h channel.InboundHandler) (channel.Channel, *fakeStore) {
	t.Helper()
	box := testBox(t)
	inst := testInstallation(t, box, mode)
	if store == nil {
		store = newFakeStore(inst)
	}
	reg := channel.NewRegistry()
	RegisterZalo(reg, ChannelDeps{
		Store: store, Decrypt: box.Open, Logger: testLogger(), APIBase: bot.srv.URL,
		Dedup: &memDedup{}, AcceptsMedia: true,
	})
	ch, err := reg.Build(channel.Config{Type: TypeZalo, ID: inst.ID, Raw: inst.Config, Handler: h})
	if err != nil {
		t.Fatal(err)
	}
	return ch, store
}

func TestZaloChannelIsRegisteredWithTextAndAttachmentCapabilities(t *testing.T) {
	bot := newFakeBotServer(t)
	ch, _ := buildChannel(t, ModePolling, bot, nil, newRecordingHandler().Handle)
	if ch.Type() != TypeZalo {
		t.Fatalf("type = %q", ch.Type())
	}
	if got, want := ch.Capabilities(), channel.CapText|channel.CapAttachment; got != want {
		t.Fatalf("capabilities = %v, want %v (no buttons, edits or typing)", got, want)
	}
	var _ channel.Notifier = (*Notifier)(nil)
	if err := ch.Disconnect(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestZaloFactoryRefusesAnInstallationWithoutAUsableToken(t *testing.T) {
	box := testBox(t)
	reg := channel.NewRegistry()
	RegisterZalo(reg, ChannelDeps{Store: newFakeStore(), Decrypt: box.Open, Logger: testLogger()})
	for name, raw := range map[string]string{"empty": ``, "no token": `{"app_id":"b"}`, "garbage": `{"app_id":"b","bot_token_encrypted":"!!"}`} {
		if _, err := reg.Build(channel.Config{Type: TypeZalo, Raw: json.RawMessage(raw)}); err == nil {
			t.Errorf("%s: built a channel", name)
		}
	}
}

func TestZaloPollingLoopDeliversUpdatesToTheHandler(t *testing.T) {
	bot := newFakeBotServer(t)
	var polls atomic.Int32
	bot.respond = func(method string, _ map[string]any) (int, string) {
		if method != "getUpdates" {
			return http.StatusOK, ""
		}
		n := polls.Add(1)
		if n <= 2 {
			return http.StatusOK, fmt.Sprintf(`{"ok":true,"result":{"event_name":"message.text.received","message":{"message_id":"m-%d","from":{"id":"u-1"},"chat":{"id":"u-1","chat_type":"PRIVATE"},"text":"hello %d"}}}`, n, n)
		}
		return http.StatusOK, `{"ok":true,"result":null}`
	}
	h := newRecordingHandler()
	ch, _ := buildChannel(t, ModePolling, bot, nil, h.Handle)

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- ch.Connect(ctx) }()
	deadline := time.After(5 * time.Second)
	for len(h.messages()) < 2 {
		select {
		case <-deadline:
			t.Fatalf("handled %d updates", len(h.messages()))
		case <-time.After(10 * time.Millisecond):
		}
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Connect on cancel = %v, want nil", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Connect did not stop on cancel")
	}
	if got := h.messages()[0].Text; got != "hello 1" {
		t.Fatalf("first text = %q", got)
	}
}

func TestZaloWebhookModeNeverPolls(t *testing.T) {
	bot := newFakeBotServer(t)
	ch, _ := buildChannel(t, ModeWebhook, bot, nil, newRecordingHandler().Handle)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- ch.Connect(ctx) }()
	time.Sleep(150 * time.Millisecond)
	select {
	case <-done:
		t.Fatal("Connect returned while the context was live; the supervisor would restart it in a loop")
	default:
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatalf("Connect = %v", err)
	}
	if n := len(bot.calls("getUpdates")); n != 0 {
		t.Fatalf("a webhook installation called getUpdates %d times; the two modes exclude each other", n)
	}
}

func TestZaloRejectedTokenMarksTheInstallationAndStopsPolling(t *testing.T) {
	bot := newFakeBotServer(t)
	bot.respond = func(method string, _ map[string]any) (int, string) {
		return http.StatusUnauthorized, `{"ok":false,"error_code":401,"description":"Unauthorized ` + fakeToken + `"}`
	}
	h := newRecordingHandler()
	ch, store := buildChannel(t, ModePolling, bot, nil, h.Handle)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- ch.Connect(ctx) }()

	deadline := time.After(5 * time.Second)
	for store.get(testUUID(1)).Status != "revoked" {
		select {
		case <-deadline:
			t.Fatal("the installation was never marked")
		case <-time.After(10 * time.Millisecond):
		}
	}
	info := DecodePublicConfig(store.get(testUUID(1)).Config)
	if info.Error != ErrorTokenRejected {
		t.Fatalf("recorded error = %q, want %q (the settings page reads it)", info.Error, ErrorTokenRejected)
	}
	if info.BotID != "bot-77" || info.Mode != ModePolling {
		t.Fatalf("the marker dropped the rest of the config: %+v", info)
	}
	if strings.Contains(string(store.get(testUUID(1)).Config), fakeToken) {
		t.Fatal("the stored config holds the plaintext token")
	}

	// The loop is over: no more calls, and Connect does not spin through the
	// supervisor's reconnect either.
	calls := len(bot.calls("getUpdates"))
	time.Sleep(200 * time.Millisecond)
	if after := len(bot.calls("getUpdates")); after != calls || calls != 1 {
		t.Fatalf("getUpdates calls = %d then %d, want exactly 1", calls, after)
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Connect = %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Connect did not return after cancel")
	}
}

func TestZaloTransientPollFailureIsReturnedForBackoffAndDoesNotMarkTheInstallation(t *testing.T) {
	bot := newFakeBotServer(t)
	bot.respond = func(string, map[string]any) (int, string) {
		return http.StatusBadGateway, `{"ok":false,"error_code":502,"description":"bad gateway"}`
	}
	ch, store := buildChannel(t, ModePolling, bot, nil, newRecordingHandler().Handle)
	zc := ch.(*zaloChannel)
	zc.retryDelay = time.Millisecond
	err := ch.Connect(context.Background())
	if err == nil {
		t.Fatal("a failing poll returned nil")
	}
	var ae *apiError
	if !errors.As(err, &ae) || ae.Code != 502 {
		t.Fatalf("err = %v", err)
	}
	if store.get(testUUID(1)).Status != "active" {
		t.Fatal("a 502 marked the installation as broken")
	}
}

func TestZaloChannelSendUsesThisInstallationsToken(t *testing.T) {
	bot := newFakeBotServer(t)
	ch, _ := buildChannel(t, ModePolling, bot, nil, newRecordingHandler().Handle)
	res, err := ch.Send(context.Background(), channel.OutboundMessage{ChatID: "u-1", Text: "xin chào"})
	if err != nil || res.MessageID == "" {
		t.Fatalf("send = %+v, %v", res, err)
	}
	if got := bot.sentTexts(); len(got) != 1 || got[0] != "xin chào" {
		t.Fatalf("sent = %v", got)
	}
}

func TestZaloPollingPausesWhileTheChannelIsOff(t *testing.T) {
	bot := newFakeBotServer(t)
	box := testBox(t)
	inst := testInstallation(t, box, ModePolling)
	var on atomic.Bool
	reg := channel.NewRegistry()
	RegisterZalo(reg, ChannelDeps{
		Store: newFakeStore(inst), Decrypt: box.Open, Logger: testLogger(), APIBase: bot.srv.URL,
		Enabled: func(context.Context) bool { return on.Load() },
	})
	ch, err := reg.Build(channel.Config{Type: TypeZalo, ID: inst.ID, Raw: inst.Config, Handler: newRecordingHandler().Handle})
	if err != nil {
		t.Fatal(err)
	}
	ch.(*zaloChannel).idleWait = 10 * time.Millisecond
	ch.(*zaloChannel).minPoll = 10 * time.Millisecond
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- ch.Connect(ctx) }()
	time.Sleep(100 * time.Millisecond)
	if n := len(bot.calls("getUpdates")); n != 0 {
		t.Fatalf("a channel that is off polled %d times", n)
	}
	on.Store(true)
	deadline := time.After(3 * time.Second)
	for len(bot.calls("getUpdates")) == 0 {
		select {
		case <-deadline:
			t.Fatal("polling did not resume when the flag came on")
		case <-time.After(10 * time.Millisecond):
		}
	}
	cancel()
	<-done
}
