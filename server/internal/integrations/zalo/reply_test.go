package zalo

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/TuPK/multica/server/internal/integrations/channel"
	db "github.com/TuPK/multica/server/pkg/db/generated"
)

func TestParseReply(t *testing.T) {
	cases := []struct {
		name string
		text string
		want Reply
		ok   bool
	}{
		{"done with a number", "XONG 3", Reply{Verb: ReplyDone, Ref: 3}, true},
		{"extra spaces and a full stop", "xong  3.", Reply{Verb: ReplyDone, Ref: 3}, true},
		{"done alone", "Xong", Reply{Verb: ReplyDone}, true},
		{"revise with marks", "SỬA 3 thêm giá", Reply{Verb: ReplyRevise, Ref: 3, Note: "thêm giá"}, true},
		{"revise without marks", "sua 3 thêm giá", Reply{Verb: ReplyRevise, Ref: 3, Note: "thêm giá"}, true},
		{"revise in capitals", "SUA 12 Đổi màu", Reply{Verb: ReplyRevise, Ref: 12, Note: "Đổi màu"}, true},
		{"words after done without a number are ignored", "xong rồi nhé bạn", Reply{Verb: ReplyDone}, true},
		{"revise with no content", "sửa", Reply{Verb: ReplyRevise}, true},
		{"revise with a number and no content", "sửa 3.", Reply{Verb: ReplyRevise, Ref: 3}, true},
		{"revise without a number", "sửa thêm giá vào bảng", Reply{Verb: ReplyRevise, Note: "thêm giá vào bảng"}, true},
		{"punctuation after the keyword", "Xong: 3", Reply{Verb: ReplyDone, Ref: 3}, true},
		{"number as printed in a notice", "xong #3", Reply{Verb: ReplyDone, Ref: 3}, true},
		{"surrounding whitespace", "  \n xong 7 \n", Reply{Verb: ReplyDone, Ref: 7}, true},
		{"note keeps its own punctuation", "sửa 2 giá có đúng không?", Reply{Verb: ReplyRevise, Ref: 2, Note: "giá có đúng không?"}, true},
		{"keyword not first", "tôi xong rồi", Reply{}, false},
		{"other message", "hôm nay thế nào", Reply{}, false},
		{"word that starts with the keyword", "xongxuoi 3", Reply{}, false},
		{"empty", "", Reply{}, false},
		{"zero is not a number", "xong 0", Reply{}, false},
		{"number too large", "xong 99999999999", Reply{}, false},
		{"digits glued to a letter are not a number", "xong 3a", Reply{Verb: ReplyDone}, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, ok := ParseReply(c.text)
			if ok != c.ok || got != c.want {
				t.Fatalf("ParseReply(%q) = %+v, %v; want %+v, %v", c.text, got, ok, c.want, c.ok)
			}
		})
	}
}

type fakeBindings struct {
	row db.ChannelUserBinding
	err error
	got []db.GetChannelUserBindingByUserIDParams
}

func (f *fakeBindings) GetChannelUserBindingByUserID(_ context.Context, a db.GetChannelUserBindingByUserIDParams) (db.ChannelUserBinding, error) {
	f.got = append(f.got, a)
	return f.row, f.err
}

type fakeApplier struct {
	answer  string
	handled bool
	err     error
	calls   []channel.Binding
	replies []Reply
}

func (f *fakeApplier) ApplyReply(_ context.Context, b channel.Binding, r Reply) (string, bool, error) {
	f.calls = append(f.calls, b)
	f.replies = append(f.replies, r)
	return f.answer, f.handled, f.err
}

func newReplyInbound(t *testing.T, applier *fakeApplier, bindings *fakeBindings) (*inbound, *recordingHandler, *fakeBotServer, botAPI) {
	t.Helper()
	in, h, bot, api := newTestInbound(t, true)
	in.replies = (ChannelDeps{Bindings: bindings, Replies: applier}).replyRouter()
	return in, h, bot, api
}

func boundRow() db.ChannelUserBinding {
	return db.ChannelUserBinding{
		ID: testUUID(5), WorkspaceID: testUUID(6), DelegoraUserID: testUUID(7),
		InstallationID: testUUID(1), ChannelType: string(TypeZalo), ChannelUserID: "user-1",
	}
}

func TestZaloReplyIsAppliedAndAnsweredWithoutReachingTheConversation(t *testing.T) {
	applier := &fakeApplier{answer: "Đã đóng việc #3: Báo giá", handled: true}
	bindings := &fakeBindings{row: boundRow()}
	in, h, bot, api := newReplyInbound(t, applier, bindings)

	if err := in.dispatch(context.Background(), testUUID(1), "bot-77", api, textUpdate("m-1", "XONG 3.")); err != nil {
		t.Fatal(err)
	}
	if len(applier.calls) != 1 || applier.replies[0] != (Reply{Verb: ReplyDone, Ref: 3}) {
		t.Fatalf("replies = %+v", applier.replies)
	}
	b := applier.calls[0]
	if b.WorkspaceID != testUUID(6) || b.DelegoraUserID != testUUID(7) || b.ChannelUserID != "user-1" || b.ChannelType != TypeZalo {
		t.Fatalf("binding = %+v; the reply must run as the linked person in that workspace", b)
	}
	if len(bindings.got) != 1 || bindings.got[0].InstallationID != testUUID(1) || bindings.got[0].ChannelUserID != "user-1" {
		t.Fatalf("binding lookup = %+v; the person is found by this bot and sender", bindings.got)
	}
	if got := bot.sentTexts(); len(got) != 1 || got[0] != "Đã đóng việc #3: Báo giá" {
		t.Fatalf("sent = %v", got)
	}
	if n := len(h.messages()); n != 0 {
		t.Fatalf("a reply reached the conversation (%d messages)", n)
	}

	// The same event again is applied once.
	if err := in.dispatch(context.Background(), testUUID(1), "bot-77", api, textUpdate("m-1", "XONG 3.")); err != nil {
		t.Fatal(err)
	}
	if len(applier.calls) != 1 || len(bot.sentTexts()) != 1 {
		t.Fatalf("a redelivered reply was applied again: %d applies, %d sends", len(applier.calls), len(bot.sentTexts()))
	}
}

func TestZaloTextThatIsNotAReplyGoesToTheConversation(t *testing.T) {
	applier := &fakeApplier{handled: true, answer: "x"}
	in, h, bot, api := newReplyInbound(t, applier, &fakeBindings{row: boundRow()})
	for i, text := range []string{"hôm nay thế nào", "tôi xong rồi"} {
		if err := in.dispatch(context.Background(), testUUID(1), "bot-77", api, textUpdate(fmt.Sprintf("m-%d", i), text)); err != nil {
			t.Fatal(err)
		}
	}
	if len(applier.calls) != 0 || len(bot.sentTexts()) != 0 {
		t.Fatalf("applies = %d, sends = %v", len(applier.calls), bot.sentTexts())
	}
	if n := len(h.messages()); n != 2 {
		t.Fatalf("conversation messages = %d, want 2", n)
	}
}

func TestZaloReplyFromAnUnlinkedPersonGoesToTheConversation(t *testing.T) {
	applier := &fakeApplier{handled: true, answer: "x"}
	in, h, _, api := newReplyInbound(t, applier, &fakeBindings{err: pgx.ErrNoRows})
	if err := in.dispatch(context.Background(), testUUID(1), "bot-77", api, textUpdate("m-1", "xong 3")); err != nil {
		t.Fatal(err)
	}
	if len(applier.calls) != 0 || len(h.messages()) != 1 {
		t.Fatalf("applies = %d, conversation = %d; the unlinked person gets the link prompt there", len(applier.calls), len(h.messages()))
	}
}

func TestZaloReplyThatIsNotHandledGoesToTheConversationOnce(t *testing.T) {
	applier := &fakeApplier{handled: false}
	in, h, bot, api := newReplyInbound(t, applier, &fakeBindings{row: boundRow()})
	if err := in.dispatch(context.Background(), testUUID(1), "bot-77", api, textUpdate("m-1", "xong 3")); err != nil {
		t.Fatal(err)
	}
	if len(h.messages()) != 1 || len(bot.sentTexts()) != 0 {
		t.Fatalf("conversation = %d, sends = %v", len(h.messages()), bot.sentTexts())
	}
}

func TestZaloReplyFailureSaysNothingChangedAndSkipsTheConversation(t *testing.T) {
	applier := &fakeApplier{err: errors.New("database down")}
	in, h, bot, api := newReplyInbound(t, applier, &fakeBindings{row: boundRow()})
	if err := in.dispatch(context.Background(), testUUID(1), "bot-77", api, textUpdate("m-1", "xong 3")); err != nil {
		t.Fatal(err)
	}
	got := bot.sentTexts()
	if len(got) != 1 || got[0] != msgReplyFailed || strings.Contains(got[0], "database") {
		t.Fatalf("sent = %v", got)
	}
	if len(h.messages()) != 0 {
		t.Fatal("a failed reply reached the conversation")
	}
}

func TestZaloWithoutReplyWiringEveryTextGoesToTheConversation(t *testing.T) {
	in, h, bot, api := newTestInbound(t, true)
	if err := in.dispatch(context.Background(), testUUID(1), "bot-77", api, textUpdate("m-1", "xong 3")); err != nil {
		t.Fatal(err)
	}
	if len(h.messages()) != 1 || len(bot.sentTexts()) != 0 {
		t.Fatalf("conversation = %d, sends = %v", len(h.messages()), bot.sentTexts())
	}
}
