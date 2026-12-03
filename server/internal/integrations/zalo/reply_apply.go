package zalo

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/TuPK/multica/server/internal/integrations/channel"
	"github.com/TuPK/multica/server/internal/service"
	db "github.com/TuPK/multica/server/pkg/db/generated"
)

// msgReplyFailed answers a reply the server could not finish. The answer to an
// error never says the job changed.
const msgReplyFailed = "Mình chưa xử lý được tin này. Bạn thử lại sau hoặc mở việc trên web nhé."

// ReplyApplier applies a parsed reply for the person a binding names and returns
// the text to send back. handled false means the message is not an answer.
type ReplyApplier interface {
	ApplyReply(ctx context.Context, binding channel.Binding, r Reply) (answer string, handled bool, err error)
}

// bindingLookup finds the person a Zalo user is linked to on one bot.
type bindingLookup interface {
	GetChannelUserBindingByUserID(ctx context.Context, arg db.GetChannelUserBindingByUserIDParams) (db.ChannelUserBinding, error)
}

// JobReplier is the production ReplyApplier: the job reply service, with the
// reply converted to the service's own type.
type JobReplier struct{ Service *service.JobReplyService }

func (j JobReplier) ApplyReply(ctx context.Context, b channel.Binding, r Reply) (string, bool, error) {
	return j.Service.Apply(ctx, b, service.JobReply{Verb: r.Verb, Ref: r.Ref, Note: r.Note})
}

// replyRouter sends answers to job notices to the applier. A nil router sends
// nothing.
type replyRouter struct {
	bindings bindingLookup
	applier  ReplyApplier
}

func (d ChannelDeps) replyRouter() *replyRouter {
	if d.Bindings == nil || d.Replies == nil {
		return nil
	}
	return &replyRouter{bindings: d.Bindings, applier: d.Replies}
}

// tryReply handles text when it is an answer to a job notice from a person linked
// on this bot, and reports whether it did. The answer is sent back and the message
// goes no further. Text from a person who is not linked, and every other text, is
// left to the conversation, which asks the unlinked person to link.
//
// The message's dedup claim is taken before anything changes, so a redelivered
// event is applied once. When the text turns out not to be an answer the claim is
// given back for the conversation to take.
func (rr *replyRouter) tryReply(ctx context.Context, in *inbound, installationID pgtype.UUID, api botAPI, m *Message, text string) (bool, error) {
	if rr == nil {
		return false, nil
	}
	reply, ok := ParseReply(text)
	if !ok {
		return false, nil
	}
	row, err := rr.bindings.GetChannelUserBindingByUserID(ctx, db.GetChannelUserBindingByUserIDParams{
		InstallationID: installationID,
		ChannelUserID:  m.From.ID,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	binding := channel.Binding{
		ID:             row.ID,
		WorkspaceID:    row.WorkspaceID,
		DelegoraUserID: row.DelegoraUserID,
		InstallationID: row.InstallationID,
		ChannelType:    TypeZalo,
		ChannelUserID:  row.ChannelUserID,
	}

	claim, dup, err := in.claim(ctx, installationID, m.MessageID)
	if err != nil {
		return false, err
	}
	if dup {
		return true, nil
	}
	answer, handled, err := rr.applier.ApplyReply(ctx, binding, reply)
	if err != nil {
		in.logger.WarnContext(ctx, "zalo: could not apply a job reply", "installation_id", uuidString(installationID), "error", err)
		answer, handled = msgReplyFailed, true
	}
	if !handled {
		if in.dedup != nil {
			if err := in.dedup.Release(ctx, installationID, m.MessageID, claim); err != nil {
				return false, err
			}
		}
		return false, nil
	}
	in.send(ctx, installationID, api, m, answer)
	in.settle(ctx, installationID, m.MessageID, claim)
	return true, nil
}
