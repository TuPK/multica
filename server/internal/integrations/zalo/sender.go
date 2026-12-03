package zalo

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/TuPK/multica/server/internal/integrations/channel"
)

// Texts the bot sends on its own. Zalo's users are Vietnamese speakers, so
// these are Vietnamese. None carries data from the workspace.
const (
	msgTypeText         = "Mình chưa đọc được loại tin nhắn này. Bạn nhắn bằng chữ giúp mình nhé."
	msgMediaUnavailable = "Mình chưa tải được ảnh này nên trợ lý sẽ không thấy nó. Bạn thử gửi lại, hoặc mô tả bằng chữ nhé."
	msgAgentOffline     = "Trợ lý đang tạm nghỉ. Tin của bạn đã được nhận và sẽ được xử lý khi trợ lý hoạt động trở lại."
	msgAgentArchived    = "Trợ lý này đã ngừng hoạt động. Bạn liên hệ quản trị viên workspace nhé."
	msgInvokeDenied     = "Bạn chưa có quyền dùng trợ lý này. Bạn kiểm tra quyền truy cập trong Delegora nhé."
	msgFreshPending     = "Đã sẵn sàng bắt đầu lại. Tin nhắn tiếp theo của bạn sẽ chạy không kèm nội dung cũ."
	msgChatStarted      = "Đã mở cuộc trò chuyện mới. Tin nhắn tiếp theo của bạn sẽ vào đó."
	msgIssueUsage       = "Bạn ghi tiêu đề sau lệnh nhé:\n\n/issue <tiêu đề>\n[mô tả] (không bắt buộc)"
	msgNotMember        = "Bạn không còn là thành viên của workspace Delegora này. Hãy nhờ quản trị viên mời lại bạn."
	msgJobFailed        = "Lần chạy này gặp lỗi. Bạn mở Delegora để xem chi tiết và thử lại nhé."
)

// sender delivers text through one bot. Zalo takes at most MaxMessageChars per
// sendMessage and has no way to edit a sent message, so a long reply goes out as
// several messages.
type sender struct{ api botAPI }

func newSender(api botAPI) *sender { return &sender{api: api} }

// Send posts out.Text to out.ChatID, one message per chunk, in order. On a
// failure partway through, the result holds the ids already delivered.
func (s *sender) Send(ctx context.Context, out channel.OutboundMessage) (channel.SendResult, error) {
	chunks := splitMessage(out.Text)
	if len(chunks) == 0 {
		return channel.SendResult{}, channel.PermanentDeliveryError(ErrMessageLength)
	}
	var res channel.SendResult
	for _, chunk := range chunks {
		id, err := s.api.SendMessage(ctx, out.ChatID, chunk)
		if err != nil {
			return res, classifySendError(err)
		}
		if res.MessageID == "" {
			res.MessageID = id
		}
		res.MessageIDs = append(res.MessageIDs, id)
	}
	return res, nil
}

// splitMessage cuts text into pieces of at most MaxMessageChars characters. A
// piece is made of whole lines when it can be: lines are packed until the next
// one would not fit. A single line longer than the limit is cut by characters.
// Pieces joined with "\n" give back the text, except where a line was cut. Blank
// pieces are dropped, because sendMessage refuses an empty text.
func splitMessage(text string) []string {
	var chunks []string
	var cur strings.Builder
	curLen := 0
	flush := func() {
		if s := strings.Trim(cur.String(), "\n"); strings.TrimSpace(s) != "" {
			chunks = append(chunks, s)
		}
		cur.Reset()
		curLen = 0
	}
	for _, line := range strings.Split(text, "\n") {
		n := utf8.RuneCountInString(line)
		switch {
		case n > MaxMessageChars:
			flush()
			runes := []rune(line)
			for len(runes) > 0 {
				k := min(MaxMessageChars, len(runes))
				chunks = append(chunks, string(runes[:k]))
				runes = runes[k:]
			}
		case curLen == 0 && cur.Len() == 0:
			cur.WriteString(line)
			curLen = n
		case curLen+1+n <= MaxMessageChars:
			cur.WriteByte('\n')
			cur.WriteString(line)
			curLen += 1 + n
		default:
			flush()
			cur.WriteString(line)
			curLen = n
		}
	}
	flush()
	return chunks
}

// classifySendError turns a Bot API failure into the retry decision. A 4xx other
// than a rate limit will not change on a retry (the person blocked the bot, the
// chat is gone, the message is refused), so it is permanent. A rate limit and
// every 5xx or transport failure may pass, so they are not. Zalo's own codes for
// these cases are not documented in detail, so the HTTP-style code is what is
// read; the tests pin that reading.
func classifySendError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, ErrMessageLength) {
		return channel.PermanentDeliveryError(err)
	}
	var ae *apiError
	if errors.As(err, &ae) {
		switch {
		case ae.Code == http.StatusTooManyRequests:
			return &channel.DeliveryError{Err: err}
		case ae.Code >= 500:
			return err
		case ae.Code >= 400:
			return channel.PermanentDeliveryError(err)
		}
	}
	return err
}

// isTokenRejectedOnSend reports whether a sendMessage failure is Zalo refusing
// the bot token itself. Only a 401 counts: a 403 on a send is the person having
// blocked the bot, which says nothing about the token.
func isTokenRejectedOnSend(err error) bool {
	var ae *apiError
	return errors.As(err, &ae) && ae.Code == http.StatusUnauthorized
}

// isTokenRejectedOnPoll reports whether a getUpdates failure is Zalo refusing
// the bot token. getUpdates is not addressed to a person, so a 403 there is the
// bot being refused. A network failure or a 5xx says nothing about the token.
func isTokenRejectedOnPoll(err error) bool {
	var ae *apiError
	return errors.As(err, &ae) && (ae.Code == http.StatusUnauthorized || ae.Code == http.StatusForbidden)
}
