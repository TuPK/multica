package zalo

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/TuPK/multica/server/internal/integrations/channel"
)

func newTestInbound(t *testing.T, acceptsMedia bool) (*inbound, *recordingHandler, *fakeBotServer, botAPI) {
	t.Helper()
	h := newRecordingHandler()
	bot := newFakeBotServer(t)
	in := newInbound(h.Handle, &memDedup{}, acceptsMedia, testLogger())
	return in, h, bot, newAPIClient(bot.srv.URL, fakeToken, bot.srv.Client())
}

func TestZaloTextMessageBecomesAChatTurnForTheAgent(t *testing.T) {
	in, h, _, api := newTestInbound(t, true)
	if err := in.dispatch(context.Background(), testUUID(1), "bot-77", api, textUpdate("m-1", "Xin chào")); err != nil {
		t.Fatal(err)
	}
	msgs := h.messages()
	if len(msgs) != 1 {
		t.Fatalf("handler calls = %d, want 1", len(msgs))
	}
	m := msgs[0]
	if m.Type != channel.MsgTypeText || m.Text != "Xin chào" || m.MessageID != "m-1" || m.EventID != "m-1" {
		t.Fatalf("message = %+v", m)
	}
	if m.Source.ChannelType != TypeZalo || m.Source.ChatID != "user-1" || m.Source.SenderID != "user-1" || m.Source.ChatType != channel.ChatTypeP2P {
		t.Fatalf("source = %+v", m.Source)
	}
	var raw zaloRawEvent
	if err := json.Unmarshal(m.Raw, &raw); err != nil || raw.BotID != "bot-77" || raw.EventType != EventText {
		t.Fatalf("raw = %s (%v); the resolvers route on the bot id", m.Raw, err)
	}
}

func TestZaloImageMessageCarriesTheMediaURLForTheResolver(t *testing.T) {
	in, h, bot, api := newTestInbound(t, true)
	u := eventUpdate(EventImage, "m-img")
	u.Message.PhotoURL = "https://cdn.example/photo.jpg"
	u.Message.Caption = "Ảnh sản phẩm"
	if err := in.dispatch(context.Background(), testUUID(1), "bot-77", api, u); err != nil {
		t.Fatal(err)
	}
	msgs := h.messages()
	if len(msgs) != 1 || msgs[0].Type != channel.MsgTypeImage || msgs[0].Text != "Ảnh sản phẩm" {
		t.Fatalf("messages = %+v", msgs)
	}
	var raw zaloRawEvent
	_ = json.Unmarshal(msgs[0].Raw, &raw)
	if len(raw.Media) != 1 || raw.Media[0].URL != "https://cdn.example/photo.jpg" || raw.Media[0].Kind != channel.MsgTypeImage {
		t.Fatalf("raw media = %+v", raw.Media)
	}
	if len(bot.sentTexts()) != 0 {
		t.Fatalf("an image got a reply: %v", bot.sentTexts())
	}

	// With no caption the body is a placeholder, so the turn is never empty.
	u2 := eventUpdate(EventImage, "m-img-2")
	u2.Message.PhotoURL = "https://cdn.example/other.jpg"
	_ = in.dispatch(context.Background(), testUUID(1), "bot-77", api, u2)
	if got := h.messages()[1].Text; got != "[Image]" {
		t.Fatalf("captionless image text = %q", got)
	}
}

func TestZaloImageWithoutStorageGetsTheTypeATextInvitation(t *testing.T) {
	in, h, bot, api := newTestInbound(t, false)
	u := eventUpdate(EventImage, "m-img")
	u.Message.PhotoURL = "https://cdn.example/photo.jpg"
	_ = in.dispatch(context.Background(), testUUID(1), "bot-77", api, u)
	if len(h.messages()) != 0 {
		t.Fatal("an image was ingested although nothing can store it")
	}
	if len(bot.sentTexts()) != 1 {
		t.Fatalf("replies = %v, want one invitation", bot.sentTexts())
	}
}

func TestZaloVoiceStickerFileAndUnsupportedGetAShortInvitationToTypeText(t *testing.T) {
	for _, event := range []string{EventVoice, EventSticker, EventUnsupported, EventFile} {
		t.Run(event, func(t *testing.T) {
			in, h, bot, api := newTestInbound(t, true)
			u := eventUpdate(event, "m-x")
			u.Message.VoiceURL = "https://cdn.example/voice.aac"
			if err := in.dispatch(context.Background(), testUUID(1), "bot-77", api, u); err != nil {
				t.Fatal(err)
			}
			if len(h.messages()) != 0 {
				t.Fatalf("%s reached the agent; voice content is never processed", event)
			}
			sent := bot.calls("sendMessage")
			if len(sent) != 1 {
				t.Fatalf("replies = %d, want 1", len(sent))
			}
			if sent[0].Body["chat_id"] != "user-1" || sent[0].Body["text"] != msgTypeText {
				t.Fatalf("reply = %+v", sent[0].Body)
			}
			// No buttons or keyboards: the Bot API documents none.
			for k := range sent[0].Body {
				if k != "chat_id" && k != "text" {
					t.Fatalf("sendMessage carried %q", k)
				}
			}
		})
	}
}

func TestZaloInvitationIsSentOncePerMessageID(t *testing.T) {
	in, _, bot, api := newTestInbound(t, true)
	u := eventUpdate(EventVoice, "m-voice")
	for i := 0; i < 3; i++ {
		_ = in.dispatch(context.Background(), testUUID(1), "bot-77", api, u)
	}
	if n := len(bot.sentTexts()); n != 1 {
		t.Fatalf("a redelivered voice message got %d replies, want 1", n)
	}
}

func TestZaloIgnoresBotsGroupsAndMessagesWithoutAnID(t *testing.T) {
	in, h, bot, api := newTestInbound(t, true)
	fromBot := textUpdate("m-1", "hi")
	fromBot.Message.From.IsBot = true
	group := textUpdate("m-2", "hi")
	group.Message.Chat.ChatType = "GROUP"
	noID := textUpdate("", "hi")
	noSender := textUpdate("m-3", "hi")
	noSender.Message.From = nil
	empty := textUpdate("m-4", "   ")
	for _, u := range []Update{fromBot, group, noID, noSender, empty, {EventName: EventText}} {
		if err := in.dispatch(context.Background(), testUUID(1), "bot-77", api, u); err != nil {
			t.Fatal(err)
		}
	}
	if len(h.messages()) != 0 || len(bot.sentTexts()) != 0 {
		t.Fatalf("handled %d messages and sent %v", len(h.messages()), bot.sentTexts())
	}
}

func TestZaloLinkMessageIsTextWithTheLink(t *testing.T) {
	in, h, _, api := newTestInbound(t, true)
	u := eventUpdate(EventLink, "m-link")
	u.Message.LinkURL = "https://example.com/a"
	u.Message.Title = "Bài viết"
	_ = in.dispatch(context.Background(), testUUID(1), "bot-77", api, u)
	msgs := h.messages()
	if len(msgs) != 1 || !strings.Contains(msgs[0].Text, "https://example.com/a") || msgs[0].Type != channel.MsgTypeText {
		t.Fatalf("messages = %+v", msgs)
	}
}
