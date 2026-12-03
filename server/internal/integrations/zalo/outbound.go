package zalo

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/TuPK/multica/server/internal/events"
	"github.com/TuPK/multica/server/internal/integrations/channel/engine"
	"github.com/TuPK/multica/server/internal/util"
	db "github.com/TuPK/multica/server/pkg/db/generated"
	"github.com/TuPK/multica/server/pkg/dbid"
	"github.com/TuPK/multica/server/pkg/protocol"
)

// Outbound sends the agent's answer back to the person on Zalo. It listens for the
// end of a chat run on the event bus and sends the final reply only: Zalo has no
// message edit, and spec 5.6 sends no step-by-step progress over Zalo. The shared
// reply-delivery lease fences replicas and retries, and a send whose outcome is
// unknown is never replayed.
//
// The shape follows weixin/outbound.go, which is the same kind of channel: one
// final message per turn, no edits.
type Outbound struct {
	q       *db.Queries
	decrypt Decrypter
	cfg     OutboundConfig

	mu       sync.Mutex
	ctx      context.Context // set by Start; events arriving before it are dropped
	sessions map[string]*outboundSession
	wg       sync.WaitGroup
}

// OutboundConfig carries the test seams and the logger.
type OutboundConfig struct {
	APIBase    string
	HTTPClient *http.Client
	Logger     *slog.Logger
	// Enabled reports whether the channel is on (the zalo_channel flag). Off,
	// no reply is sent. Nil means on.
	Enabled func(ctx context.Context) bool
}

const (
	outboundSessionQueueDepth = 32
	outboundSessionLimit      = 64
	outboundPrepareTimeout    = 5 * time.Second
	outboundSessionTimeout    = 10 * time.Minute
)

type outboundSession struct{ queue []events.Event }

type outboundReply struct {
	event    events.Event
	content  string
	taskID   pgtype.UUID
	delivery db.ChannelTaskDelivery
}

func NewOutbound(q *db.Queries, decrypt Decrypter, cfg OutboundConfig) *Outbound {
	if cfg.Logger == nil {
		cfg.Logger = slog.Default()
	}
	return &Outbound{q: q, decrypt: decrypt, cfg: cfg, sessions: map[string]*outboundSession{}}
}

// Register subscribes to the events that end a run.
func (o *Outbound) Register(bus *events.Bus) {
	for _, typ := range []string{protocol.EventChatDone, protocol.EventTaskFailed, protocol.EventTaskCancelled} {
		bus.Subscribe(typ, o.enqueue)
	}
}

// Start lets the outbound workers run until ctx ends.
func (o *Outbound) Start(ctx context.Context) {
	o.mu.Lock()
	o.ctx = ctx
	o.mu.Unlock()
}

// WaitWithTimeout waits for the running workers; it reports whether they finished.
func (o *Outbound) WaitWithTimeout(timeout time.Duration) bool {
	done := make(chan struct{})
	go func() { o.wg.Wait(); close(done) }()
	select {
	case <-done:
		return true
	case <-time.After(timeout):
		return false
	}
}

// enqueue runs on the event bus, which is synchronous, so it only queues. A full
// queue drops the event and says so: the answer stays in the Delegora chat.
func (o *Outbound) enqueue(e events.Event) {
	if e.ChatSessionID == "" {
		return
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.ctx == nil || o.ctx.Err() != nil {
		return
	}
	s := o.sessions[e.ChatSessionID]
	if s == nil {
		if len(o.sessions) >= outboundSessionLimit {
			o.cfg.Logger.Error("zalo: outbound session capacity exceeded", "task_id", e.TaskID)
			return
		}
		s = &outboundSession{}
		o.sessions[e.ChatSessionID] = s
		o.wg.Add(1)
		go o.run(o.ctx, e.ChatSessionID, s)
	}
	if len(s.queue) >= outboundSessionQueueDepth {
		o.cfg.Logger.Error("zalo: outbound session queue capacity exceeded", "task_id", e.TaskID)
		return
	}
	s.queue = append(s.queue, e)
}

// run serves one chat session's events in order, so two answers to the same
// person never overtake each other, and one slow send blocks nobody else.
func (o *Outbound) run(ctx context.Context, key string, s *outboundSession) {
	defer o.wg.Done()
	for {
		o.mu.Lock()
		if ctx.Err() != nil || len(s.queue) == 0 {
			delete(o.sessions, key)
			o.mu.Unlock()
			return
		}
		e := s.queue[0]
		s.queue = s.queue[1:]
		o.mu.Unlock()

		prep, cancel := context.WithTimeout(ctx, outboundPrepareTimeout)
		reply, err := o.prepareEvent(prep, e)
		cancel()
		if err != nil {
			o.cfg.Logger.WarnContext(ctx, "zalo: reply routing failed", "task_id", e.TaskID, "error", err)
			continue
		}
		if reply == nil {
			continue
		}
		call, cancel := context.WithTimeout(ctx, outboundSessionTimeout)
		if err := o.deliverReply(call, *reply); err != nil {
			o.cfg.Logger.WarnContext(ctx, "zalo: reply delivery failed", "task_id", e.TaskID, "error", err)
		}
		cancel()
	}
}

// completion is the part of a chat event's payload the reply needs.
type completion struct {
	Content      string `json:"content"`
	RetryPending bool   `json:"retry_pending"`
}

// prepareEvent returns the reply to deliver for e, or nil when e is not an
// answer to a Zalo conversation.
func (o *Outbound) prepareEvent(ctx context.Context, e events.Event) (*outboundReply, error) {
	if o.cfg.Enabled != nil && !o.cfg.Enabled(ctx) {
		return nil, nil
	}
	var payload completion
	raw, _ := json.Marshal(e.Payload)
	if json.Unmarshal(raw, &payload) != nil || payload.RetryPending {
		return nil, nil
	}
	taskID, err := util.ParseUUID(e.TaskID)
	if err != nil || !taskID.Valid {
		return nil, nil
	}
	delivery, err := o.q.GetChannelTaskDelivery(ctx, taskID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if delivery.ChannelType != string(TypeZalo) {
		return nil, nil
	}
	return &outboundReply{event: e, content: payload.Content, taskID: taskID, delivery: delivery}, nil
}

func (o *Outbound) deliverReply(ctx context.Context, reply outboundReply) error {
	event, taskID, delivery := reply.event, reply.taskID, reply.delivery
	task, err := o.q.GetAgentTask(ctx, taskID)
	if err != nil {
		return err
	}
	fromChannel, err := engine.TaskInputIsChannelIngested(ctx, o.q, task)
	if err != nil || !fromChannel {
		return err
	}
	inst, err := o.q.GetChannelInstallation(ctx, db.GetChannelInstallationParams{ID: delivery.InstallationID, ChannelType: string(TypeZalo)})
	if err != nil {
		return err
	}
	if inst.Status != "active" || delivery.ChannelChatID == "" {
		return nil
	}
	creds, err := decodeCredentials(inst.Config, o.decrypt)
	if err != nil {
		return err
	}
	turn, err := o.q.GetChannelReplyTurn(ctx, taskID)
	if err != nil {
		return err
	}
	if !turn.TurnID.Valid {
		return errors.New("zalo: reply turn not found")
	}
	owner := dbid.NewV7()
	lease, err := o.q.AcquireChannelReplyDelivery(ctx, db.AcquireChannelReplyDeliveryParams{
		TurnID: turn.TurnID, TaskID: taskID, AttemptDepth: int32(turn.AttemptDepth), BindingID: delivery.BindingID,
		InstallationID: inst.ID, ChannelType: string(TypeZalo), ChatID: delivery.ChannelChatID,
		Phase: "terminal", OwnerToken: owner, LeaseSeconds: 60,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil // settled already, or another worker owns it
	}
	if err != nil {
		return err
	}
	record := func() (context.Context, context.CancelFunc) {
		return context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	}
	defer func() {
		c, cancel := record()
		defer cancel()
		_, _ = o.q.ReleaseChannelReplyDelivery(c, db.ReleaseChannelReplyDeliveryParams{TurnID: turn.TurnID, OwnerToken: owner})
	}()
	settle := func(reason string) error {
		c, cancel := record()
		defer cancel()
		_, err := o.q.SettleChannelReplyDelivery(c, db.SettleChannelReplyDeliveryParams{TurnID: turn.TurnID, OwnerToken: owner, SettledReason: reason})
		return err
	}
	if lease.SendState == "in_flight" || lease.SendState == "unknown" {
		return settle("send_result_unknown")
	}
	content := reply.content
	switch event.Type {
	case protocol.EventTaskCancelled:
		return settle("cancelled")
	case protocol.EventTaskFailed:
		content = msgJobFailed
	}
	chunks := splitMessage(content)
	if len(chunks) == 0 {
		return settle("empty")
	}
	api := newAPIClient(o.cfg.APIBase, creds.BotToken, o.cfg.HTTPClient)
	for i := int(lease.ChunksSent); i < len(chunks); i++ {
		// Check the installation again before every send: a disconnect, or a token
		// change, between two chunks must stop the rest.
		current, err := o.q.GetChannelInstallation(ctx, db.GetChannelInstallationParams{ID: inst.ID, ChannelType: string(TypeZalo)})
		if err != nil {
			return err
		}
		if current.Status != "active" {
			return settle("installation_inactive")
		}
		rows, err := o.q.RenewChannelReplyDelivery(ctx, db.RenewChannelReplyDeliveryParams{TurnID: turn.TurnID, OwnerToken: owner, LeaseSeconds: 60})
		if err != nil || rows != 1 {
			return err
		}
		rows, err = o.q.MarkChannelReplyDeliverySending(ctx, db.MarkChannelReplyDeliverySendingParams{TurnID: turn.TurnID, OwnerToken: owner})
		if err != nil || rows != 1 {
			return err
		}
		messageID, sendErr := api.SendMessage(ctx, delivery.ChannelChatID, chunks[i])
		c, cancel := record()
		if sendErr != nil {
			// Do not infer non-delivery from a timeout or a malformed answer. An
			// ambiguous send stays unknown and is never replayed.
			_, _ = o.q.MarkChannelReplyDeliverySendUnknown(c, turn.TurnID)
			cancel()
			_ = settle("send_result_unknown")
			if isTokenRejectedOnSend(sendErr) {
				markTokenRejected(ctx, o.q, o.decrypt, inst.ID, creds.BotToken, o.cfg.Logger)
			}
			return classifySendError(sendErr)
		}
		rows, err = o.q.RecordChannelReplyDeliveryChunk(c, db.RecordChannelReplyDeliveryChunkParams{TurnID: turn.TurnID, OwnerToken: owner, MessageID: messageID, ChunksSent: int32(i + 1)})
		if err == nil && rows == 1 && messageID != "" {
			err = o.q.RecordChannelOutboundMessage(c, db.RecordChannelOutboundMessageParams{
				OutboundInstallationID: inst.ID, OutboundChannelType: string(TypeZalo), OutboundMessageID: messageID,
				OutboundBindingID: delivery.BindingID, OutboundRouteRevision: delivery.RouteRevision,
				OutboundTaskID: taskID, OutboundKind: "task_reply",
			})
		}
		cancel()
		if err != nil {
			return err
		}
		if rows != 1 {
			return errors.New("zalo: reply delivery lease lost")
		}
	}
	return settle("delivered")
}
