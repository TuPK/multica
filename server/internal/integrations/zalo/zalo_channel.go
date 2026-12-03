package zalo

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/TuPK/multica/server/internal/integrations/channel"
	db "github.com/TuPK/multica/server/pkg/db/generated"
)

const (
	// pollTimeoutSecs is how long one getUpdates call is held open by Zalo.
	pollTimeoutSecs = 30
	// pollRetryDelay spaces the retry after a transient getUpdates failure,
	// before the error goes to the supervisor's backoff.
	pollRetryDelay = 2 * time.Second
	// pollMinInterval keeps an answer that returns at once from turning the loop
	// into a busy one.
	pollMinInterval = time.Second
	// pollRateLimitPause is how long the loop waits after a 429.
	pollRateLimitPause = 10 * time.Second
	// flagRecheck is how often a paused loop looks at the flag again.
	flagRecheck = 30 * time.Second
)

// ChannelDeps are the shared dependencies of the Zalo factory and the webhook.
type ChannelDeps struct {
	Store   installationStore
	Decrypt Decrypter
	Logger  *slog.Logger
	// APIBase overrides the Bot API host (tests). Empty uses production.
	APIBase string
	// HTTPClient overrides the Bot API client (tests).
	HTTPClient *http.Client
	// AcceptsMedia says the deployment can store what people send: object
	// storage exists and a media resolver is registered. Without it an image is
	// answered with the type-text request instead of being accepted and lost.
	AcceptsMedia bool
	// Dedup claims a message id for a reply that does not go through the engine.
	Dedup noticeDedup
	// Bindings and Replies let a text such as "XONG 3" answer a job notice. When
	// either is nil, every text goes to the conversation.
	Bindings bindingLookup
	Replies  ReplyApplier
	// Enabled reports whether the channel is on (the zalo_channel flag). Off, the
	// webhook answers 404, polling pauses and nothing is sent. Nil means on.
	Enabled func(ctx context.Context) bool
}

func (d ChannelDeps) enabled(ctx context.Context) bool { return d.Enabled == nil || d.Enabled(ctx) }

// NewChannelDeps is the production wiring of ChannelDeps: queries as the
// installation store, and the engine's message-id claim for replies.
func NewChannelDeps(q *db.Queries, decrypt Decrypter, logger *slog.Logger, acceptsMedia bool, enabled func(context.Context) bool) ChannelDeps {
	return ChannelDeps{Store: q, Decrypt: decrypt, Logger: logger, AcceptsMedia: acceptsMedia, Dedup: &deduper{q: q}, Bindings: q, Enabled: enabled}
}

func (d ChannelDeps) logger() *slog.Logger {
	if d.Logger != nil {
		return d.Logger
	}
	return slog.Default()
}

// RegisterZalo registers the Zalo factory so the supervisor builds one channel
// per active Zalo installation. A webhook installation's channel does not poll:
// its Connect only holds the supervisor's slot until cancelled, because Zalo
// does not allow getUpdates and a webhook at the same time. The webhook route
// (webhook.go) takes its events.
func RegisterZalo(reg *channel.Registry, deps ChannelDeps) {
	reg.Register(TypeZalo, func(cfg channel.Config) (channel.Channel, error) {
		creds, err := decodeCredentials(cfg.Raw, deps.Decrypt)
		if err != nil {
			return nil, fmt.Errorf("zalo: %w", err)
		}
		if creds.BotToken == "" {
			return nil, errors.New("zalo: installation has no bot token")
		}
		if creds.BotID == "" {
			return nil, errors.New("zalo: installation has no bot id")
		}
		api := newAPIClient(deps.APIBase, creds.BotToken, deps.HTTPClient)
		return &zaloChannel{
			id:         cfg.ID,
			creds:      creds,
			api:        api,
			handler:    cfg.Handler,
			in:         newInbound(cfg.Handler, deps.Dedup, deps.AcceptsMedia, deps.logger()).withReplies(deps.replyRouter()),
			deps:       deps,
			logger:     deps.logger(),
			retryDelay: pollRetryDelay,
			minPoll:    pollMinInterval,
			rateLimit:  pollRateLimitPause,
			idleWait:   flagRecheck,
		}, nil
	})
}

var _ channel.Channel = (*zaloChannel)(nil)

// zaloChannel is one installation's connection.
type zaloChannel struct {
	id      pgtype.UUID
	creds   credentials
	api     botAPI
	handler channel.InboundHandler
	in      *inbound
	deps    ChannelDeps
	logger  *slog.Logger

	retryDelay time.Duration
	minPoll    time.Duration
	rateLimit  time.Duration
	idleWait   time.Duration
}

func (c *zaloChannel) Type() channel.Type { return TypeZalo }

// Capabilities: text in and out, and pictures in. Zalo's Bot API documents no
// buttons, no message edit and no typing indicator, so none is claimed.
func (c *zaloChannel) Capabilities() channel.Capability {
	return channel.CapText | channel.CapAttachment
}

func (c *zaloChannel) Disconnect(context.Context) error { return nil }

func (c *zaloChannel) Send(ctx context.Context, out channel.OutboundMessage) (channel.SendResult, error) {
	return newSender(c.api).Send(ctx, out)
}

// Connect receives events until ctx is cancelled (nil) or the link fails in a way
// the supervisor should back off from (the error).
//
// In webhook mode there is nothing to poll. Connect waits for cancellation and
// returns nil, so the supervisor sees a live connection rather than one that
// ends and is restarted.
//
// In polling mode it calls getUpdates in a loop. If Zalo refuses the token, the
// installation is marked with ErrorTokenRejected and revoked, and the loop stops
// calling Zalo: Connect waits for the supervisor to cancel it, which the next
// sweep does because the installation is no longer active.
func (c *zaloChannel) Connect(ctx context.Context) error {
	if c.handler == nil {
		return errors.New("zalo: inbound handler not configured")
	}
	if c.creds.Mode == ModeWebhook {
		<-ctx.Done()
		return nil
	}
	for ctx.Err() == nil {
		if !c.deps.enabled(ctx) {
			if !sleepCtx(ctx, c.idleWait) {
				return nil
			}
			continue
		}
		started := time.Now()
		update, err := c.api.GetUpdates(ctx, pollTimeoutSecs)
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			if isTokenRejectedOnPoll(err) {
				c.logger.WarnContext(ctx, "zalo: getUpdates refused the bot token; polling stops", "bot_id", c.creds.BotID)
				markTokenRejected(ctx, c.deps.Store, c.deps.Decrypt, c.id, c.creds.BotToken, c.logger)
				<-ctx.Done()
				return nil
			}
			var ae *apiError
			if errors.As(err, &ae) && ae.Code == http.StatusTooManyRequests {
				c.logger.WarnContext(ctx, "zalo: getUpdates rate limited", "bot_id", c.creds.BotID)
				if !sleepCtx(ctx, c.rateLimit) {
					return nil
				}
				continue
			}
			c.logger.WarnContext(ctx, "zalo: getUpdates failed", "bot_id", c.creds.BotID, "error", err)
			if !sleepCtx(ctx, c.retryDelay) {
				return nil
			}
			return fmt.Errorf("zalo: getUpdates: %w", err)
		}
		if update != nil {
			if err := c.in.dispatch(ctx, c.id, c.creds.BotID, c.api, *update); err != nil {
				if ctx.Err() != nil {
					return nil
				}
				return err
			}
			continue
		}
		if wait := c.minPoll - time.Since(started); wait > 0 && !sleepCtx(ctx, wait) {
			return nil
		}
	}
	return nil
}

// sleepCtx sleeps for d or until ctx is done; false means ctx ended first.
func sleepCtx(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}
