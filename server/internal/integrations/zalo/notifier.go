package zalo

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/TuPK/multica/server/internal/integrations/channel"
	db "github.com/TuPK/multica/server/pkg/db/generated"
)

// Notifier sends a message the person did not ask for (a notice that a job needs
// them) to their private chat with the bot. Zalo addresses a private chat by the
// person's user id, which is the binding's ChannelUserID.
type Notifier struct {
	store   installationStore
	decrypt Decrypter
	apiBase string
	client  *http.Client
	// Enabled reports whether the channel is on (the zalo_channel flag). Off,
	// nothing is sent and the failure is permanent. Nil means on.
	Enabled func(ctx context.Context) bool
}

var _ channel.Notifier = (*Notifier)(nil)

// NewNotifier builds the Zalo notifier. apiBase and client are test seams;
// production passes "" and nil.
func NewNotifier(store installationStore, decrypt Decrypter, apiBase string, client *http.Client) *Notifier {
	return &Notifier{store: store, decrypt: decrypt, apiBase: apiBase, client: client}
}

// Send posts msg. Failures come back as *channel.DeliveryError: an unusable
// binding or installation, a person who blocked the bot, and any other 4xx are
// permanent; a rate limit, a 5xx and a transport error are retryable.
//
// A text longer than Zalo's limit goes out as several messages. A failure after
// the first leaves a partial notice; a retry sends the whole text again.
func (n *Notifier) Send(ctx context.Context, b channel.Binding, msg channel.Message) error {
	if n.Enabled != nil && !n.Enabled(ctx) {
		return channel.PermanentDeliveryError(errors.New("zalo: the channel is off"))
	}
	if b.ChannelType != TypeZalo {
		return channel.PermanentDeliveryError(fmt.Errorf("zalo notifier given a %q binding", b.ChannelType))
	}
	if b.ChannelUserID == "" {
		return channel.PermanentDeliveryError(errors.New("zalo: binding has no chat id"))
	}
	text := notifierText(msg)
	if text == "" {
		return channel.PermanentDeliveryError(ErrMessageLength)
	}
	inst, err := n.store.GetChannelInstallation(ctx, db.GetChannelInstallationParams{ID: b.InstallationID, ChannelType: string(TypeZalo)})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return channel.PermanentDeliveryError(errors.New("zalo: installation not found"))
		}
		return fmt.Errorf("zalo: load installation: %w", err)
	}
	if inst.Status != "active" {
		return channel.PermanentDeliveryError(errors.New("zalo: installation is not active"))
	}
	creds, err := decodeCredentials(inst.Config, n.decrypt)
	if err != nil || creds.BotToken == "" {
		return channel.PermanentDeliveryError(errors.New("zalo: installation credentials unreadable"))
	}
	_, err = newSender(newAPIClient(n.apiBase, creds.BotToken, n.client)).Send(ctx, channel.OutboundMessage{ChatID: b.ChannelUserID, Text: text})
	if isTokenRejectedOnSend(err) {
		markTokenRejected(ctx, n.store, n.decrypt, inst.ID, creds.BotToken, nil)
	}
	return err
}

// notifierText is the message as plain text. Zalo's Bot API documents no
// buttons, so each one becomes a line with its label and a link: a link button
// uses its URL, a callback button its LinkURL (spec 2.7). A callback button with
// no link has nothing to open and is left out.
func notifierText(msg channel.Message) string {
	var b strings.Builder
	b.WriteString(strings.TrimSpace(msg.Text))
	for _, btn := range msg.Buttons {
		link := btn.URL
		if link == "" {
			link = btn.LinkURL
		}
		if link == "" {
			continue
		}
		if b.Len() > 0 {
			b.WriteString("\n")
		}
		b.WriteString(btn.Label + ": " + link)
	}
	return strings.TrimSpace(b.String())
}
