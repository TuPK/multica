package zalo

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/TuPK/multica/server/internal/integrations/channel"
)

func TestZaloSplitMessageBreaksAtLineBoundariesWithinTheLimit(t *testing.T) {
	line := strings.Repeat("a", 900)
	text := strings.Join([]string{line, line, line, line, line}, "\n")
	chunks := splitMessage(text)
	if len(chunks) < 3 {
		t.Fatalf("chunks = %d, want at least 3", len(chunks))
	}
	for i, c := range chunks {
		if n := utf8.RuneCountInString(c); n < 1 || n > MaxMessageChars {
			t.Fatalf("chunk %d has %d characters", i, n)
		}
		// Every chunk is made of whole lines.
		for _, l := range strings.Split(c, "\n") {
			if l != line {
				t.Fatalf("chunk %d cut a line: %d characters", i, len(l))
			}
		}
	}
	if got := strings.Join(chunks, "\n"); got != text {
		t.Fatal("joining the chunks does not give back the text")
	}
}

func TestZaloSplitMessageHardCutsALineLongerThanTheLimit(t *testing.T) {
	text := strings.Repeat("ệ", 4500) // multibyte: the limit counts characters
	chunks := splitMessage(text)
	if len(chunks) != 3 {
		t.Fatalf("chunks = %d, want 3", len(chunks))
	}
	for _, c := range chunks {
		if utf8.RuneCountInString(c) > MaxMessageChars || !utf8.ValidString(c) {
			t.Fatalf("bad chunk: %d characters, valid=%v", utf8.RuneCountInString(c), utf8.ValidString(c))
		}
	}
	if strings.Join(chunks, "") != text {
		t.Fatal("hard cut lost text")
	}
}

func TestZaloSplitMessageShortAndEmptyText(t *testing.T) {
	if got := splitMessage("hello"); len(got) != 1 || got[0] != "hello" {
		t.Fatalf("short text = %v", got)
	}
	if got := splitMessage("  \n "); len(got) != 0 {
		t.Fatalf("blank text = %v, want nothing to send", got)
	}
}

func TestZaloChannelSendSplitsLongRepliesIntoMessagesOfAtMost2000Characters(t *testing.T) {
	bot := newFakeBotServer(t)
	api := newAPIClient(bot.srv.URL, fakeToken, bot.srv.Client())
	line := strings.Repeat("b", 700)
	text := strings.Join([]string{line, line, line, line, line, line}, "\n") // 4205 characters

	res, err := newSender(api).Send(context.Background(), channel.OutboundMessage{ChatID: "user-1", Text: text})
	if err != nil {
		t.Fatal(err)
	}
	sent := bot.calls("sendMessage")
	if len(sent) < 3 {
		t.Fatalf("sendMessage calls = %d", len(sent))
	}
	for _, c := range sent {
		s := c.Body["text"].(string)
		if utf8.RuneCountInString(s) > MaxMessageChars {
			t.Fatalf("a message has %d characters", utf8.RuneCountInString(s))
		}
		if c.Body["chat_id"] != "user-1" {
			t.Fatalf("chat_id = %v", c.Body["chat_id"])
		}
	}
	if len(res.MessageIDs) != len(sent) || res.MessageID != res.MessageIDs[0] {
		t.Fatalf("result = %+v for %d messages", res, len(sent))
	}
}

func TestZaloClassifySendError(t *testing.T) {
	cases := []struct {
		name      string
		err       error
		permanent bool
		retryable bool
	}{
		{"nil", nil, false, false},
		{"blocked bot", &apiError{Code: 403, Description: "user blocked the bot"}, true, false},
		{"bad request", &apiError{Code: 400, Description: "chat not found"}, true, false},
		{"rate limited", &apiError{Code: 429, Description: "too many requests"}, false, true},
		{"server error", &apiError{Code: 503}, false, true},
		{"transport", &requestError{method: "sendMessage", cause: errors.New("connection reset")}, false, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := classifySendError(c.err)
			if c.err == nil {
				if got != nil {
					t.Fatalf("got %v", got)
				}
				return
			}
			if channel.IsPermanentDeliveryError(got) != c.permanent {
				t.Fatalf("permanent = %v, want %v (%v)", channel.IsPermanentDeliveryError(got), c.permanent, got)
			}
			var de *channel.DeliveryError
			if c.retryable && errors.As(got, &de) && de.Permanent {
				t.Fatal("a temporary failure was marked permanent")
			}
			if !errors.Is(got, c.err) {
				t.Fatalf("the cause was lost: %v", got)
			}
		})
	}
}

func TestZaloNotifierBlockedUserIsAPermanentDeliveryError(t *testing.T) {
	box := testBox(t)
	bot := newFakeBotServer(t)
	bot.respond = func(method string, _ map[string]any) (int, string) {
		return http.StatusForbidden, `{"ok":false,"error_code":403,"description":"Forbidden: user blocked the bot ` + fakeToken + `"}`
	}
	n := NewNotifier(newFakeStore(testInstallation(t, box, ModePolling)), box.Open, bot.srv.URL, bot.srv.Client())
	err := n.Send(context.Background(), channel.Binding{InstallationID: testUUID(1), ChannelType: TypeZalo, ChannelUserID: "user-1"}, channel.Message{Text: "hi"})
	if !channel.IsPermanentDeliveryError(err) {
		t.Fatalf("err = %v, want a permanent delivery error", err)
	}
	if strings.Contains(walkErrorChain(err), fakeToken) {
		t.Fatalf("the token leaked into the error: %v", err)
	}
}

func TestZaloNotifierRateLimitAndServerErrorsAreRetryable(t *testing.T) {
	box := testBox(t)
	for _, code := range []int{http.StatusTooManyRequests, http.StatusBadGateway} {
		bot := newFakeBotServer(t)
		bot.respond = func(string, map[string]any) (int, string) {
			return code, fmt.Sprintf(`{"ok":false,"error_code":%d,"description":"later"}`, code)
		}
		n := NewNotifier(newFakeStore(testInstallation(t, box, ModePolling)), box.Open, bot.srv.URL, bot.srv.Client())
		err := n.Send(context.Background(), channel.Binding{InstallationID: testUUID(1), ChannelType: TypeZalo, ChannelUserID: "user-1"}, channel.Message{Text: "hi"})
		if err == nil || channel.IsPermanentDeliveryError(err) {
			t.Fatalf("HTTP %d: err = %v, want a retryable error", code, err)
		}
	}
}

func TestZaloNotifierSendsPlainTextAndTurnsButtonsIntoLinks(t *testing.T) {
	box := testBox(t)
	bot := newFakeBotServer(t)
	n := NewNotifier(newFakeStore(testInstallation(t, box, ModePolling)), box.Open, bot.srv.URL, bot.srv.Client())
	err := n.Send(context.Background(), channel.Binding{InstallationID: testUUID(1), ChannelType: TypeZalo, ChannelUserID: "user-1"}, channel.Message{
		Text: "Việc cần bạn",
		Buttons: []channel.Button{
			{Label: "Mở việc", URL: "https://app.example/issues/1"},
			{Label: "Duyệt", CallbackData: "approve:1", LinkURL: "https://app.example/decide/1"},
			{Label: "Bỏ", CallbackData: "skip:1"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	sent := bot.calls("sendMessage")
	if len(sent) != 1 {
		t.Fatalf("calls = %d", len(sent))
	}
	text := sent[0].Body["text"].(string)
	for _, want := range []string{"Việc cần bạn", "https://app.example/issues/1", "https://app.example/decide/1"} {
		if !strings.Contains(text, want) {
			t.Fatalf("text %q lacks %q", text, want)
		}
	}
	if strings.Contains(text, "approve:1") || strings.Contains(text, "skip:1") {
		t.Fatalf("callback data leaked into the message: %q", text)
	}
	for k := range sent[0].Body {
		if k != "chat_id" && k != "text" {
			t.Fatalf("sendMessage carried %q; Zalo has no buttons", k)
		}
	}
}

func TestZaloNotifierRefusesWrongChannelInactiveInstallationAndEmptyText(t *testing.T) {
	box := testBox(t)
	bot := newFakeBotServer(t)
	inst := testInstallation(t, box, ModePolling)
	revoked := inst
	revoked.ID = testUUID(5)
	revoked.Status = "revoked"
	n := NewNotifier(newFakeStore(inst, revoked), box.Open, bot.srv.URL, bot.srv.Client())
	send := func(b channel.Binding, text string) error {
		return n.Send(context.Background(), b, channel.Message{Text: text})
	}
	good := channel.Binding{InstallationID: testUUID(1), ChannelType: TypeZalo, ChannelUserID: "user-1"}
	for name, err := range map[string]error{
		"other channel": send(channel.Binding{InstallationID: testUUID(1), ChannelType: "telegram", ChannelUserID: "1"}, "hi"),
		"no chat id":    send(channel.Binding{InstallationID: testUUID(1), ChannelType: TypeZalo}, "hi"),
		"revoked":       send(channel.Binding{InstallationID: testUUID(5), ChannelType: TypeZalo, ChannelUserID: "u"}, "hi"),
		"missing":       send(channel.Binding{InstallationID: testUUID(6), ChannelType: TypeZalo, ChannelUserID: "u"}, "hi"),
		"empty":         send(good, " "),
	} {
		if !channel.IsPermanentDeliveryError(err) {
			t.Errorf("%s: err = %v, want permanent", name, err)
		}
	}
	if len(bot.calls("sendMessage")) != 0 {
		t.Fatal("a refused notification reached the Bot API")
	}
}

func TestZaloNotifierSendsNothingWhileTheChannelIsOff(t *testing.T) {
	box := testBox(t)
	bot := newFakeBotServer(t)
	n := NewNotifier(newFakeStore(testInstallation(t, box, ModePolling)), box.Open, bot.srv.URL, bot.srv.Client())
	n.Enabled = func(context.Context) bool { return false }
	err := n.Send(context.Background(), channel.Binding{InstallationID: testUUID(1), ChannelType: TypeZalo, ChannelUserID: "user-1"}, channel.Message{Text: "hi"})
	if !channel.IsPermanentDeliveryError(err) || len(bot.calls("sendMessage")) != 0 {
		t.Fatalf("err = %v, sends = %d", err, len(bot.calls("sendMessage")))
	}
}
