package zalo

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strings"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/TuPK/multica/server/internal/integrations/channel"
	"github.com/TuPK/multica/server/internal/integrations/channel/engine"
	"github.com/TuPK/multica/server/internal/util"
	db "github.com/TuPK/multica/server/pkg/db/generated"
)

// bindingMinter is the binding-token surface the replier needs.
// *BindingTokenService satisfies it.
type bindingMinter interface {
	Mint(ctx context.Context, workspaceID, installationID pgtype.UUID, zaloUserID string) (BindingToken, error)
}

// ReplierConfig configures the replier. Binding and AppURL are needed for the
// link-your-account message; without them that message is skipped and the other
// notices still go out.
type ReplierConfig struct {
	Binding bindingMinter
	Decrypt Decrypter
	// AppURL is the web app origin the account link points at.
	AppURL string
	// BindingPath is the web app page that redeems the link. Default "/zalo/bind".
	BindingPath string
	APIBase     string
	HTTPClient  *http.Client
	Logger      *slog.Logger
}

// Replier is the engine's OutboundReplier for Zalo: it answers what the engine
// decided about a message (needs a link, agent offline, issue created) in the
// chat the message came from.
type Replier struct {
	cfg ReplierConfig
}

var _ engine.OutboundReplier = (*Replier)(nil)

func NewReplier(cfg ReplierConfig) *Replier {
	cfg.AppURL = strings.TrimRight(cfg.AppURL, "/")
	if cfg.BindingPath == "" {
		cfg.BindingPath = "/zalo/bind"
	}
	if !strings.HasPrefix(cfg.BindingPath, "/") {
		cfg.BindingPath = "/" + cfg.BindingPath
	}
	if cfg.Logger == nil {
		cfg.Logger = slog.Default()
	}
	return &Replier{cfg: cfg}
}

// Reply sends the notice an outcome calls for. Errors are logged: the replier
// runs detached from the inbound path, and the person can simply write again.
func (r *Replier) Reply(ctx context.Context, inst engine.ResolvedInstallation, msg channel.InboundMessage, res engine.Result) {
	text := ""
	switch res.Outcome {
	case engine.OutcomeNeedsBinding:
		// The engine drops a duplicate message before it reaches this outcome, so
		// one message id gives one link.
		link, err := r.bindingPrompt(ctx, inst, msg, res)
		if err != nil {
			r.cfg.Logger.WarnContext(ctx, "zalo replier: link-your-account message failed", "installation_id", util.UUIDToString(inst.ID), "error", err)
			return
		}
		text = link
	case engine.OutcomeAgentOffline:
		text = msgAgentOffline
	case engine.OutcomeAgentArchived:
		text = msgAgentArchived
	case engine.OutcomeInvokeDenied:
		text = msgInvokeDenied
	case engine.OutcomeFreshPending:
		text = msgFreshPending
	case engine.OutcomeChatStarted:
		text = msgChatStarted
	case engine.OutcomeHelp:
		text = strings.ReplaceAll(engine.HelpTextEnglish, "`", "")
	case engine.OutcomeIssueUsage:
		text = msgIssueUsage
	case engine.OutcomeChatCommand:
		text = res.CommandReply
	case engine.OutcomeIngested:
		if res.IssueID.Valid {
			text = issueCreatedText(res)
		}
	case engine.OutcomeDropped:
		if res.DropReason == engine.DropReasonNonWorkspaceMember {
			text = msgNotMember
		}
	}
	if strings.TrimSpace(text) == "" {
		return
	}
	if err := r.post(ctx, inst, msg.Source.ChatID, text); err != nil {
		r.cfg.Logger.WarnContext(ctx, "zalo replier: reply failed", "installation_id", util.UUIDToString(inst.ID), "outcome", string(res.Outcome), "error", err)
	}
}

func (r *Replier) bindingPrompt(ctx context.Context, inst engine.ResolvedInstallation, msg channel.InboundMessage, res engine.Result) (string, error) {
	sender := res.Sender
	if sender == "" {
		sender = msg.Source.SenderID
	}
	switch {
	case sender == "":
		return "", errors.New("missing sender id")
	case r.cfg.Binding == nil:
		return "", errors.New("binding service not configured")
	case r.cfg.AppURL == "":
		return "", errors.New("app url not configured")
	}
	token, err := r.cfg.Binding.Mint(ctx, inst.WorkspaceID, inst.ID, sender)
	if err != nil {
		return "", fmt.Errorf("mint binding token: %w", err)
	}
	link := r.cfg.AppURL + r.cfg.BindingPath + "?token=" + url.QueryEscape(token.Raw)
	return "Xin chào! Để trò chuyện với mình, bạn liên kết tài khoản Zalo này với Delegora tại đây:\n" + link + "\n(Liên kết chỉ dùng được một lần và hết hạn sau 15 phút.)", nil
}

func (r *Replier) post(ctx context.Context, inst engine.ResolvedInstallation, chatID, text string) error {
	row, ok := inst.Platform.(db.ChannelInstallation)
	if !ok {
		return errors.New("installation row unavailable")
	}
	creds, err := decodeCredentials(row.Config, r.cfg.Decrypt)
	if err != nil {
		return fmt.Errorf("decode credentials: %w", err)
	}
	_, err = newSender(newAPIClient(r.cfg.APIBase, creds.BotToken, r.cfg.HTTPClient)).Send(ctx, channel.OutboundMessage{ChatID: chatID, Text: text})
	return err
}

func issueCreatedText(res engine.Result) string {
	id := res.IssueIdentifier
	if id == "" {
		id = fmt.Sprintf("#%d", res.IssueNumber)
	}
	title := strings.TrimSpace(res.IssueTitle)
	switch {
	case res.IssueDuplicate && title != "":
		return "Việc " + id + " đã có sẵn: " + title
	case res.IssueDuplicate:
		return "Việc " + id + " đã có sẵn."
	case title != "":
		return "Đã tạo việc " + id + ": " + title
	}
	return "Đã tạo việc " + id
}
