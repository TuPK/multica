package zalo

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/TuPK/multica/server/internal/integrations/channel"
	"github.com/TuPK/multica/server/internal/integrations/channel/engine"
)

// Event names Zalo sends, from webhook bodies and from getUpdates alike.
const (
	EventText        = "message.text.received"
	EventImage       = "message.image.received"
	EventSticker     = "message.sticker.received"
	EventVoice       = "message.voice.received"
	EventFile        = "message.file.received"
	EventLink        = "message.link.received"
	EventUnsupported = "message.unsupported.received"
)

const chatTypePrivate = "PRIVATE"

// imagePlaceholder is the body of an image sent without a caption, so the turn
// is never empty. The picture itself is attached.
const imagePlaceholder = "[Image]"

// zaloRawEvent is the adapter's own record on InboundMessage.Raw. The resolvers
// route on BotID and the media resolver reads Media; the core never looks inside.
type zaloRawEvent struct {
	BotID     string         `json:"bot_id"`
	EventType string         `json:"event_type"`
	Media     []inboundMedia `json:"media,omitempty"`
}

// inboundMedia is one file an inbound message carries.
type inboundMedia struct {
	URL  string          `json:"url"`
	Kind channel.MsgType `json:"kind"`
}

// noticeDedup is the claim a reply that does not go through the engine takes, so
// a redelivered event gets one reply. The engine takes the same claim, keyed by
// (installation, message_id), for every message it handles itself.
type noticeDedup interface {
	Claim(ctx context.Context, installationID pgtype.UUID, messageID string) (pgtype.UUID, error)
	Mark(ctx context.Context, installationID pgtype.UUID, messageID string, claimToken pgtype.UUID) error
	Release(ctx context.Context, installationID pgtype.UUID, messageID string, claimToken pgtype.UUID) error
}

// inbound turns Zalo events into engine input. Webhook delivery and polling both
// end here, so the two modes treat a message the same way.
type inbound struct {
	handler      channel.InboundHandler
	dedup        noticeDedup
	acceptsMedia bool
	logger       *slog.Logger
	// replies reads "XONG 3" and "SỬA 3 ..." answers to job notices before a text
	// message reaches the conversation. Nil leaves every text to the conversation.
	replies *replyRouter
}

func newInbound(handler channel.InboundHandler, dedup noticeDedup, acceptsMedia bool, logger *slog.Logger) *inbound {
	if logger == nil {
		logger = slog.Default()
	}
	return &inbound{handler: handler, dedup: dedup, acceptsMedia: acceptsMedia, logger: logger}
}

// withReplies makes the inbound read answers to job notices.
func (in *inbound) withReplies(rr *replyRouter) *inbound {
	in.replies = rr
	return in
}

// dispatch handles one event for one bot. A non-nil error is an infrastructure
// failure from the engine; everything a person did wrong, or a kind of message
// that is not handled, returns nil.
//
// Zalo's message_id is the dedup key: it becomes InboundMessage.MessageID, and
// the engine claims (installation, message_id) before it does anything else, so
// the same event arriving twice is handled once. A message without an id is
// dropped, since nothing could make a second delivery harmless.
//
// Only private chats are served. Group chats are in Zalo's beta, and a link that
// binds a Zalo identity to a Delegora account must not be posted to a group.
func (in *inbound) dispatch(ctx context.Context, installationID pgtype.UUID, botID string, api botAPI, u Update) error {
	m := u.Message
	if m == nil || m.MessageID == "" || m.From == nil || m.From.ID == "" || m.From.IsBot || m.Chat.ID == "" {
		return nil
	}
	if !strings.EqualFold(m.Chat.ChatType, chatTypePrivate) {
		return nil
	}
	msg := channel.InboundMessage{
		EventID:   m.MessageID,
		MessageID: m.MessageID,
		Source: channel.Source{
			ChannelType: TypeZalo,
			ChatID:      m.Chat.ID,
			ChatType:    channel.ChatTypeP2P,
			SenderID:    m.From.ID,
		},
	}
	raw := zaloRawEvent{BotID: botID, EventType: u.EventName}

	switch u.EventName {
	case EventText:
		msg.Type, msg.Text = channel.MsgTypeText, strings.TrimSpace(m.Text)
		// An answer to a job notice is applied and answered here; any other text
		// goes on to the conversation below.
		if handled, err := in.replies.tryReply(ctx, in, installationID, api, m, msg.Text); handled || err != nil {
			return err
		}
	case EventLink:
		msg.Type = channel.MsgTypeText
		msg.Text = strings.TrimSpace(strings.TrimSpace(m.Title) + "\n" + strings.TrimSpace(m.LinkURL))
	case EventImage:
		if m.PhotoURL == "" || !in.acceptsMedia {
			return in.invite(ctx, installationID, api, m, msgTypeText)
		}
		msg.Type = channel.MsgTypeImage
		msg.Text = strings.TrimSpace(m.Caption)
		if msg.Text == "" {
			msg.Text = imagePlaceholder
		}
		raw.Media = []inboundMedia{{URL: m.PhotoURL, Kind: channel.MsgTypeImage}}
	default:
		// Voice, sticker, file, unsupported and anything Zalo adds later. Voice is
		// never processed; the sender is asked to type instead.
		return in.invite(ctx, installationID, api, m, msgTypeText)
	}
	if msg.Text == "" {
		return nil
	}
	encoded, err := json.Marshal(raw)
	if err != nil {
		return err
	}
	msg.Raw = encoded
	return in.handler(ctx, msg)
}

// invite answers a message the bot cannot read with a short request to type.
// The claim makes a redelivered event get one answer. A failed send is logged
// and not retried: it is a courtesy, not a delivery.
func (in *inbound) invite(ctx context.Context, installationID pgtype.UUID, api botAPI, m *Message, text string) error {
	claim, dup, err := in.claim(ctx, installationID, m.MessageID)
	if err != nil || dup {
		return err
	}
	in.send(ctx, installationID, api, m, text)
	in.settle(ctx, installationID, m.MessageID, claim)
	return nil
}

// claim takes the message's dedup claim. dup is true when another delivery of the
// same message already holds it.
func (in *inbound) claim(ctx context.Context, installationID pgtype.UUID, messageID string) (claim pgtype.UUID, dup bool, err error) {
	if in.dedup == nil {
		return pgtype.UUID{}, false, nil
	}
	token, err := in.dedup.Claim(ctx, installationID, messageID)
	if errors.Is(err, engine.ErrDuplicate) {
		return pgtype.UUID{}, true, nil
	}
	return token, false, err
}

// send posts a reply. A failed send is logged and not retried.
func (in *inbound) send(ctx context.Context, installationID pgtype.UUID, api botAPI, m *Message, text string) {
	if _, err := api.SendMessage(ctx, m.Chat.ID, text); err != nil {
		in.logger.WarnContext(ctx, "zalo: could not send a reply", "installation_id", uuidString(installationID), "error", err)
	}
}

func (in *inbound) settle(ctx context.Context, installationID pgtype.UUID, messageID string, claim pgtype.UUID) {
	if in.dedup == nil {
		return
	}
	if err := in.dedup.Mark(ctx, installationID, messageID, claim); err != nil {
		in.logger.WarnContext(ctx, "zalo: could not settle the reply claim", "installation_id", uuidString(installationID), "error", err)
	}
}
