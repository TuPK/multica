package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/TuPK/multica/server/internal/integrations/channel"
	"github.com/TuPK/multica/server/internal/issuestatus"
	"github.com/TuPK/multica/server/internal/workspaceguard"
	db "github.com/TuPK/multica/server/pkg/db/generated"
)

// A person answers a job notice from their chat app (phase 3 spec 5.4): "XONG 3"
// closes job #3, "SỬA 3 <text>" comments on it. This file decides what a reply
// means and whether it may be applied. Changing the job is done by JobIssueActions,
// which runs the app's own issue paths, so the status rules, the permission
// checks and the events are the ones a person working on the web gets.

// Reply verbs, as the chat adapter parses them.
const (
	JobReplyDone   = "done"
	JobReplyRevise = "revise"
)

// JobReply is a parsed answer to a job notice. It mirrors the chat adapter's
// reply; the adapter package cannot be imported here, so its caller converts.
type JobReply struct {
	Verb string
	// Ref is the notice's short number, or 0 when the person gave none.
	Ref  int
	Note string
}

// JobActionResult is what the app's issue path answered to a change.
type JobActionResult int

const (
	// JobActionApplied: the change was made.
	JobActionApplied JobActionResult = iota
	// JobActionRefused: the app would not make the change for this person (no
	// permission, job not visible, a workspace rule). Nothing changed.
	JobActionRefused
)

// JobIssueActions changes a job on behalf of a workspace member, through the same
// paths the web app uses. An error means the outcome is unknown or the server
// failed; a refusal is a result, not an error.
type JobIssueActions interface {
	// CloseIssue moves the job to done.
	CloseIssue(ctx context.Context, workspaceID, userID, issueID pgtype.UUID) (JobActionResult, error)
	// AddRevisionComment posts note as a comment by the member on the job.
	AddRevisionComment(ctx context.Context, workspaceID, userID, issueID pgtype.UUID, note string) (JobActionResult, error)
}

// JobReplyService applies replies to job notices.
type JobReplyService struct {
	Queries *db.Queries
	Actions JobIssueActions
	// AppURL is the web app origin the links in answers are built from.
	AppURL string

	now func() time.Time
}

func NewJobReplyService(q *db.Queries, actions JobIssueActions, appURL string) *JobReplyService {
	return &JobReplyService{Queries: q, Actions: actions, AppURL: appURL, now: time.Now}
}

func (s *JobReplyService) clock() time.Time {
	if s.now != nil {
		return s.now()
	}
	return time.Now()
}

// The answers sent back to the person. Short, in Vietnamese, in the voice of the
// other bot messages. Each one that changes nothing says so.
const (
	jobReplyNotMember  = "Bạn không còn là thành viên của workspace này nên mình chưa đổi gì."
	jobReplyViewerOnly = "Bạn chỉ có quyền xem trong workspace này nên không đóng hay sửa việc được. Mình chưa đổi gì."
	jobReplyNoneWait   = "Hiện không có việc nào đang chờ bạn trả lời. Mình chưa đổi gì."
	jobReplyNotFound   = "Mình không tìm thấy việc #%d của bạn. Bạn kiểm tra lại số trong tin thông báo nhé. Mình chưa đổi gì."
	jobReplyExpired    = "Số #%d đã hết hạn nên mình chưa đổi gì."
	jobReplyClosed     = "Việc #%d đã đóng rồi nên mình chưa đổi gì."
	jobReplyAsk        = "Bạn đang có %d việc chờ: %s. Bạn nhắn kèm số, ví dụ XONG %d hoặc SỬA %d <nội dung>. Mình chưa đổi gì."
	jobReplyNeedNote   = "Bạn muốn sửa gì ở việc #%d? Bạn nhắn SỬA %d kèm nội dung nhé. Mình chưa đổi gì."
	jobReplyDecision   = "Việc #%d là quyết định của công ty nên không trả lời qua tin nhắn được. Bạn mở liên kết để quyết định."
	jobReplyRefused    = "Bạn không có quyền đóng hoặc sửa việc #%d nên mình chưa đổi gì."
	jobReplyClosedOK   = "Đã đóng việc #%d: %s"
	jobReplyReviseOK   = "Đã gửi yêu cầu sửa vào việc #%d: %s"
)

// Apply answers one reply from the person bound to binding, in the binding's
// workspace only. handled is false for a message that is not an answer, so the
// caller sends it on to the conversation; every answer this method makes has
// handled true, and a text to send back. A returned error means nothing is known
// to have changed or the outcome is unclear, and answer is empty.
//
// A number names a notice by (workspace, person, number), so another person's
// number, or the same number in another workspace, is "not found" and reveals
// nothing. Without a number the reply applies to the only job still waiting for
// the person, and asks for a number when there are several.
func (s *JobReplyService) Apply(ctx context.Context, binding channel.Binding, r JobReply) (answer string, handled bool, err error) {
	if r.Verb != JobReplyDone && r.Verb != JobReplyRevise {
		return "", false, nil
	}
	ws, user := binding.WorkspaceID, binding.DelegoraUserID

	// A binding no longer proves membership, and a viewer reads only.
	member, err := s.Queries.GetMemberByUserAndWorkspace(ctx, db.GetMemberByUserAndWorkspaceParams{UserID: user, WorkspaceID: ws})
	if errors.Is(err, pgx.ErrNoRows) {
		return jobReplyNotMember, true, nil
	}
	if err != nil {
		return "", true, fmt.Errorf("load member: %w", err)
	}
	if member.Role == workspaceguard.RoleViewer {
		return jobReplyViewerOnly, true, nil
	}

	ref, issueID, answer, err := s.resolve(ctx, ws, user, r.Ref)
	if err != nil || answer != "" {
		return answer, true, err
	}
	issue, err := s.Queries.GetIssue(ctx, issueID)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && issue.WorkspaceID != ws) {
		return fmt.Sprintf(jobReplyNotFound, ref), true, nil
	}
	if err != nil {
		return "", true, fmt.Errorf("load issue: %w", err)
	}
	switch issuestatus.Category(ctx, s.Queries, ws, issue.Status) {
	case issuestatus.CategoryDone, issuestatus.CategoryClosed:
		return fmt.Sprintf(jobReplyClosed, ref), true, nil
	}

	link := s.issueLink(ctx, issue)
	decision, err := s.Queries.HasOpenProposalForIssue(ctx, db.HasOpenProposalForIssueParams{WorkspaceID: ws, IssueID: issue.ID})
	if err != nil {
		return "", true, fmt.Errorf("check decision: %w", err)
	}
	if decision {
		return withLink(fmt.Sprintf(jobReplyDecision, ref), link), true, nil
	}

	title := cutRunes(oneLine(issue.Title), jobNoticeTitleRunes)
	switch r.Verb {
	case JobReplyDone:
		res, err := s.Actions.CloseIssue(ctx, ws, user, issue.ID)
		if err != nil {
			return "", true, fmt.Errorf("close job: %w", err)
		}
		if res != JobActionApplied {
			return withLink(fmt.Sprintf(jobReplyRefused, ref), link), true, nil
		}
		return fmt.Sprintf(jobReplyClosedOK, ref, title), true, nil
	default:
		note := strings.TrimSpace(r.Note)
		if note == "" {
			return fmt.Sprintf(jobReplyNeedNote, ref, ref), true, nil
		}
		res, err := s.Actions.AddRevisionComment(ctx, ws, user, issue.ID, note)
		if err != nil {
			return "", true, fmt.Errorf("comment on job: %w", err)
		}
		if res != JobActionApplied {
			return withLink(fmt.Sprintf(jobReplyRefused, ref), link), true, nil
		}
		return fmt.Sprintf(jobReplyReviseOK, ref, title), true, nil
	}
}

// resolve finds the job a reply means. A non-empty answer is the reply to send
// instead of changing anything.
func (s *JobReplyService) resolve(ctx context.Context, ws, user pgtype.UUID, ref int) (int, pgtype.UUID, string, error) {
	now := s.clock()
	if ref > 0 {
		d, err := s.Queries.GetJobNoticeByRef(ctx, db.GetJobNoticeByRefParams{WorkspaceID: ws, UserID: user, RefNumber: int32(ref)})
		if errors.Is(err, pgx.ErrNoRows) {
			return ref, pgtype.UUID{}, fmt.Sprintf(jobReplyNotFound, ref), nil
		}
		if err != nil {
			return ref, pgtype.UUID{}, "", fmt.Errorf("load notice: %w", err)
		}
		if !d.ExpiresAt.Time.After(now) {
			return ref, pgtype.UUID{}, fmt.Sprintf(jobReplyExpired, ref), nil
		}
		return ref, d.IssueID, "", nil
	}

	waiting, err := s.Queries.ListWaitingJobNoticeRefs(ctx, db.ListWaitingJobNoticeRefsParams{WorkspaceID: ws, UserID: user, Now: pgtype.Timestamptz{Time: now, Valid: true}})
	if err != nil {
		return 0, pgtype.UUID{}, "", fmt.Errorf("list waiting jobs: %w", err)
	}
	switch len(waiting) {
	case 0:
		return 0, pgtype.UUID{}, jobReplyNoneWait, nil
	case 1:
		return int(waiting[0].RefNumber), waiting[0].IssueID, "", nil
	}
	refs := make([]string, len(waiting))
	for i, w := range waiting {
		refs[i] = fmt.Sprintf("#%d", w.RefNumber)
	}
	first := waiting[0].RefNumber
	return 0, pgtype.UUID{}, fmt.Sprintf(jobReplyAsk, len(waiting), strings.Join(refs, ", "), first, first), nil
}

func (s *JobReplyService) issueLink(ctx context.Context, issue db.Issue) string {
	workspace, err := s.Queries.GetWorkspace(ctx, issue.WorkspaceID)
	if err != nil {
		return ""
	}
	return channel.IssueWebLink(s.AppURL, workspace.Slug, IssueIdentifier(workspace.IssuePrefix, issue.Number))
}

func withLink(text, link string) string {
	if link == "" {
		return text
	}
	return text + "\n" + link
}
