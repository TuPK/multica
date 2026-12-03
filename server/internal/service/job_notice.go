package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/TuPK/multica/server/internal/featureflags"
	"github.com/TuPK/multica/server/internal/integrations/channel"
	"github.com/TuPK/multica/server/internal/issuestatus"
	"github.com/TuPK/multica/server/internal/projectaccess"
	"github.com/TuPK/multica/server/internal/util"
	db "github.com/TuPK/multica/server/pkg/db/generated"
	"github.com/TuPK/multica/server/pkg/dbid"
	"github.com/TuPK/multica/server/pkg/featureflag"
)

// Job notices tell the person who asked for a job, in their chat app, that the
// job needs them or is done (phase 3 spec 5.3). A status change only queues a
// row; the retry job sends it. A failed send never changes the job, and a status
// change never waits on the chat platform.

// JobMilestone is the point in a job's life a notice announces.
type JobMilestone string

const (
	// JobMilestoneNeedsYou: the job waits for its requester (in review or blocked).
	JobMilestoneNeedsYou JobMilestone = "needs_you"
	// JobMilestoneDone: the job is finished.
	JobMilestoneDone JobMilestone = "done"
)

const (
	// jobNoticeMaxAttempts is the number of sends tried before a row is failed.
	jobNoticeMaxAttempts = 5
	// jobNoticeClaimBatch bounds the rows one run takes, so a backlog drains in
	// steps and one run stays inside its timeout.
	jobNoticeClaimBatch = 20
	// jobNoticeLease is how long a claimed row is held. A run that dies leaves
	// its rows to come back after this long.
	jobNoticeLease = 10 * time.Minute
	// jobNoticeSendTimeout bounds one platform call.
	jobNoticeSendTimeout = 20 * time.Second
	// jobNoticeRefTTL is how long a notice's short number answers.
	jobNoticeRefTTL = 7 * 24 * time.Hour
	// jobNoticeMaxRunes is the longest message the chat platform takes.
	jobNoticeMaxRunes = 2000
	// jobNoticeSummaryLines and jobNoticeSummaryLineRunes bound the summary.
	jobNoticeSummaryLines     = 3
	jobNoticeSummaryLineRunes = 160
	jobNoticeTitleRunes       = 120
	// jobNoticeErrorRunes caps last_error, which the table also limits.
	jobNoticeErrorRunes = 500
)

// The delivery states, as the job_notice_delivery.state CHECK spells them.
const (
	jobNoticeStatePending  = "pending"
	jobNoticeStateSent     = "sent"
	jobNoticeStateFailed   = "failed"
	jobNoticeStateDeferred = "deferred"
)

// jobNoticeBackoff is the wait after each failed attempt: 1, 2, 4 and 8
// minutes. The fifth failure is final.
var jobNoticeBackoff = []time.Duration{time.Minute, 2 * time.Minute, 4 * time.Minute, 8 * time.Minute}

// Reasons recorded on a row the job fails before it reaches the platform.
const (
	jobNoticeReasonOff       = "the person turned job notices off"
	jobNoticeReasonNotMember = "the person is no longer in the workspace"
	jobNoticeReasonNoBinding = "the person no longer has a chat linked on this bot"
	jobNoticeReasonNoIssue   = "the job no longer exists"
	jobNoticeReasonHidden    = "the person can no longer see the job's project"
	jobNoticeReasonExpired   = "the notice waited too long to be sent"
	jobNoticeReasonNoChannel = "no notice sender is installed for this chat app"
)

// JobNoticeService queues job notices on status changes and sends them from the
// retry job. Notice senders are keyed by chat app; a person whose chat app has
// none is not queued.
type JobNoticeService struct {
	Queries   *db.Queries
	TxStarter TxStarter
	Notifiers map[channel.Type]channel.Notifier
	// AppURL is the web app origin the message's link is built from.
	AppURL string
	// Flags decides whether notices run at all (the zalo_channel flag, which
	// gates the first chat app to use them). Without it nothing is queued or sent.
	Flags  *featureflag.Service
	Logger *slog.Logger

	now func() time.Time
}

// NewJobNoticeService returns a service with no senders. Add each chat app's
// with RegisterNotifier.
func NewJobNoticeService(q *db.Queries, tx TxStarter, appURL string, flags *featureflag.Service) *JobNoticeService {
	return &JobNoticeService{
		Queries:   q,
		TxStarter: tx,
		Notifiers: map[channel.Type]channel.Notifier{},
		AppURL:    appURL,
		Flags:     flags,
		Logger:    slog.Default(),
		now:       time.Now,
	}
}

// RegisterNotifier makes a chat app able to receive job notices.
func (s *JobNoticeService) RegisterNotifier(t channel.Type, n channel.Notifier) {
	s.Notifiers[t] = n
}

func (s *JobNoticeService) clock() time.Time {
	if s.now != nil {
		return s.now()
	}
	return time.Now()
}

func (s *JobNoticeService) enabled(ctx context.Context) bool {
	return s.Flags != nil && featureflags.ZaloChannelEnabled(ctx, s.Flags)
}

// jobMilestoneFor maps a status to the milestone it announces, as the simple
// mode's task state does: in_review and blocked need the person, the done
// category is done, and everything else (including cancelled) is quiet. category
// is the status category as the issue payload carries it, in the lifecycle or
// the legacy wire spelling; empty means the status is judged by its own key.
func jobMilestoneFor(status, category string) (JobMilestone, bool) {
	lifecycle, ok := issuestatus.ParseCategory(category)
	if !ok {
		lifecycle, _ = issuestatus.CategoryForBehavior(status)
	}
	switch {
	case lifecycle == issuestatus.CategoryDone:
		return JobMilestoneDone, true
	case lifecycle == issuestatus.CategoryClosed:
		return "", false
	case status == issuestatus.InReview || status == issuestatus.Blocked:
		return JobMilestoneNeedsYou, true
	}
	return "", false
}

// OnIssueStatus queues a notice when the issue entered a status that announces a
// milestone. It writes one row for the person who asked for the job, when they
// are a member with a chat linked and notices on, and writes nothing otherwise.
// The row for one (issue, person, milestone) exists once: asking again, or a
// status that flips back, adds nothing. It does no network I/O.
func (s *JobNoticeService) OnIssueStatus(ctx context.Context, issueID pgtype.UUID, status, category string) error {
	if !s.enabled(ctx) || len(s.Notifiers) == 0 {
		return nil
	}
	milestone, ok := jobMilestoneFor(status, category)
	if !ok {
		return nil
	}
	issue, err := s.Queries.GetIssue(ctx, issueID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("load issue: %w", err)
	}
	requester := jobRequester(issue)
	if !requester.Valid {
		return nil
	}
	if _, err := s.Queries.GetMemberByUserAndWorkspace(ctx, db.GetMemberByUserAndWorkspaceParams{
		UserID: requester, WorkspaceID: issue.WorkspaceID,
	}); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		return fmt.Errorf("check membership: %w", err)
	}
	pref, err := s.preference(ctx, issue.WorkspaceID, requester)
	if err != nil {
		return err
	}
	if !pref.Enabled {
		return nil
	}
	binding, found, err := s.findBinding(ctx, issue.WorkspaceID, requester)
	if err != nil || !found {
		return err
	}

	return s.queue(ctx, issue, requester, binding.InstallationID, milestone)
}

// queue writes the row. The short number is the person's next one, so their
// notices are queued one at a time: a bulk status change closing many of one
// person's jobs makes many events at once.
func (s *JobNoticeService) queue(ctx context.Context, issue db.Issue, requester, installationID pgtype.UUID, milestone JobMilestone) error {
	tx, err := s.TxStarter.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin job notice queue: %w", err)
	}
	defer tx.Rollback(ctx)
	q := s.Queries.WithTx(tx)
	if err := q.LockJobNoticeRefs(ctx, "job_notice_ref:"+util.UUIDToString(issue.WorkspaceID)+":"+util.UUIDToString(requester)); err != nil {
		return fmt.Errorf("lock job notice numbers: %w", err)
	}
	now := s.clock()
	if _, err := q.CreateJobNoticeDelivery(ctx, db.CreateJobNoticeDeliveryParams{
		ID:             dbid.NewV7(),
		WorkspaceID:    issue.WorkspaceID,
		IssueID:        issue.ID,
		UserID:         requester,
		InstallationID: installationID,
		Milestone:      string(milestone),
		Now:            briefPushTimestamp(now),
		ExpiresAt:      briefPushTimestamp(now.Add(jobNoticeRefTTL)),
	}); err != nil {
		return fmt.Errorf("queue job notice: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit job notice: %w", err)
	}
	return nil
}

// jobRequester is the person who asked for the job: the recorded requester, or
// the member who created it. A job an agent made on its own has none.
func jobRequester(issue db.Issue) pgtype.UUID {
	if issue.RequesterUserID.Valid {
		return issue.RequesterUserID
	}
	if issue.CreatorType == "member" && issue.CreatorID.Valid {
		return issue.CreatorID
	}
	return pgtype.UUID{}
}

// jobNoticePreference is a person's choice. Without a row, notices are on with a
// summary.
type jobNoticePreference struct {
	Enabled        bool
	IncludeSummary bool
}

func (s *JobNoticeService) preference(ctx context.Context, ws, userID pgtype.UUID) (jobNoticePreference, error) {
	row, err := s.Queries.GetJobNoticePreference(ctx, db.GetJobNoticePreferenceParams{WorkspaceID: ws, UserID: userID})
	if errors.Is(err, pgx.ErrNoRows) {
		return jobNoticePreference{Enabled: true, IncludeSummary: true}, nil
	}
	if err != nil {
		return jobNoticePreference{}, fmt.Errorf("load job notice preference: %w", err)
	}
	return jobNoticePreference{Enabled: row.Enabled, IncludeSummary: row.IncludeSummary}, nil
}

// findBinding is the person's chat link in the workspace on an app that can
// receive notices, the newest one when they have several.
func (s *JobNoticeService) findBinding(ctx context.Context, ws, userID pgtype.UUID) (db.ChannelUserBinding, bool, error) {
	types := make([]string, 0, len(s.Notifiers))
	for t := range s.Notifiers {
		types = append(types, string(t))
	}
	sort.Strings(types)
	var best db.ChannelUserBinding
	found := false
	for _, t := range types {
		b, err := s.Queries.FindChannelBindingForMember(ctx, db.FindChannelBindingForMemberParams{
			WorkspaceID: ws, DelegoraUserID: userID, ChannelType: t,
		})
		if errors.Is(err, pgx.ErrNoRows) {
			continue
		}
		if err != nil {
			return db.ChannelUserBinding{}, false, fmt.Errorf("find chat binding: %w", err)
		}
		if !found || b.BoundAt.Time.After(best.BoundAt.Time) {
			best, found = b, true
		}
	}
	return best, found, nil
}

// Deliver sends the due notices. It is the retry job's handler. A row that fails
// to send is recorded and does not stop the run; the error is for the run as a
// whole (a failed claim, or a row whose outcome could not be written).
func (s *JobNoticeService) Deliver(ctx context.Context) error {
	if !s.enabled(ctx) {
		return nil
	}
	now := s.clock()
	rows, err := s.Queries.ClaimDueJobNoticeDeliveries(ctx, db.ClaimDueJobNoticeDeliveriesParams{
		DueAt:      briefPushTimestamp(now),
		LeaseUntil: briefPushTimestamp(now.Add(jobNoticeLease)),
		RowLimit:   jobNoticeClaimBatch,
	})
	if err != nil {
		return fmt.Errorf("claim job notices: %w", err)
	}
	var errs []error
	for _, d := range rows {
		if ctx.Err() != nil {
			// The run is over. Unsent rows keep their lease and come back.
			errs = append(errs, ctx.Err())
			break
		}
		if err := s.deliver(ctx, d); err != nil {
			s.Logger.Warn("job notice: could not deliver", "delivery_id", util.UUIDToString(d.ID), "error", err)
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// deliver makes one attempt. Each check that fails before the platform is
// reached settles the row as failed without counting an attempt. Everything is
// read again at send time, so a person who left the workspace, unlinked the chat
// or turned notices off after the row was queued receives nothing.
func (s *JobNoticeService) deliver(ctx context.Context, d db.JobNoticeDelivery) error {
	now := s.clock()
	ws := d.WorkspaceID

	if !d.ExpiresAt.Time.After(now) {
		return s.settleUnsent(ctx, d, jobNoticeStateFailed, jobNoticeReasonExpired, time.Time{})
	}
	pref, err := s.preference(ctx, ws, d.UserID)
	if err != nil {
		return err
	}
	if !pref.Enabled {
		return s.settleUnsent(ctx, d, jobNoticeStateFailed, jobNoticeReasonOff, time.Time{})
	}
	member, err := s.Queries.GetMemberByUserAndWorkspace(ctx, db.GetMemberByUserAndWorkspaceParams{UserID: d.UserID, WorkspaceID: ws})
	if errors.Is(err, pgx.ErrNoRows) {
		return s.settleUnsent(ctx, d, jobNoticeStateFailed, jobNoticeReasonNotMember, time.Time{})
	}
	if err != nil {
		return fmt.Errorf("check membership: %w", err)
	}
	binding, err := s.Queries.GetJobNoticeBinding(ctx, db.GetJobNoticeBindingParams{
		WorkspaceID: ws, UserID: d.UserID, InstallationID: d.InstallationID,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return s.settleUnsent(ctx, d, jobNoticeStateFailed, jobNoticeReasonNoBinding, time.Time{})
	}
	if err != nil {
		return fmt.Errorf("load chat binding: %w", err)
	}
	notifier, ok := s.Notifiers[channel.Type(binding.ChannelType)]
	if !ok {
		return s.settleUnsent(ctx, d, jobNoticeStateFailed, jobNoticeReasonNoChannel, time.Time{})
	}
	issue, err := s.Queries.GetIssue(ctx, d.IssueID)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && util.UUIDToString(issue.WorkspaceID) != util.UUIDToString(ws)) {
		return s.settleUnsent(ctx, d, jobNoticeStateFailed, jobNoticeReasonNoIssue, time.Time{})
	}
	if err != nil {
		return fmt.Errorf("load issue: %w", err)
	}
	hidden, err := projectaccess.ForMember(ctx, s.Queries, member)
	if err != nil {
		return fmt.Errorf("compute recipient scope: %w", err)
	}
	if !hidden.CanSeeProject(issue.ProjectID) {
		return s.settleUnsent(ctx, d, jobNoticeStateFailed, jobNoticeReasonHidden, time.Time{})
	}

	until, quiet, err := s.quietUntil(ctx, d, now)
	if err != nil {
		return err
	}
	if quiet {
		return s.settleUnsent(ctx, d, jobNoticeStateDeferred, "", until)
	}

	msg, err := s.compose(ctx, d, issue, pref)
	if err != nil {
		return err
	}
	sendCtx, cancel := context.WithTimeout(ctx, jobNoticeSendTimeout)
	sendErr := notifier.Send(sendCtx, channel.Binding{
		ID:             binding.ID,
		WorkspaceID:    binding.WorkspaceID,
		DelegoraUserID: binding.DelegoraUserID,
		InstallationID: binding.InstallationID,
		ChannelType:    channel.Type(binding.ChannelType),
		ChannelUserID:  binding.ChannelUserID,
	}, msg)
	cancel()
	return s.recordAttempt(ctx, d, now, sendErr)
}

// recordAttempt settles a row after a send. A success is sent. A permanent
// failure is failed at once. Anything else is retried with backoff, honouring a
// retry_after the platform gave, and is failed once the attempt cap is reached.
func (s *JobNoticeService) recordAttempt(ctx context.Context, d db.JobNoticeDelivery, now time.Time, sendErr error) error {
	attempts := int(d.Attempts) + 1
	params := db.RecordJobNoticeDeliveryOutcomeParams{ID: d.ID, Attempts: int32(attempts)}
	switch {
	case sendErr == nil:
		params.State = jobNoticeStateSent
		params.NextAttemptAt = briefPushTimestamp(now)
		params.DeliveredAt = briefPushTimestamp(now)
	case channel.IsPermanentDeliveryError(sendErr) || attempts >= jobNoticeMaxAttempts:
		params.State = jobNoticeStateFailed
		params.NextAttemptAt = briefPushTimestamp(now)
		params.LastError = cutRunes(sendErr.Error(), jobNoticeErrorRunes)
	default:
		wait := jobNoticeBackoffFor(attempts)
		if retryAfter := channel.DeliveryRetryAfter(sendErr); retryAfter > wait {
			wait = retryAfter
		}
		params.State = jobNoticeStatePending
		params.NextAttemptAt = briefPushTimestamp(now.Add(wait))
		params.LastError = cutRunes(sendErr.Error(), jobNoticeErrorRunes)
	}
	_, err := s.Queries.RecordJobNoticeDeliveryOutcome(ctx, params)
	return wrapJobNoticeOutcome(err)
}

// settleUnsent records a row that never reached the platform. It keeps the
// attempt count. A zero until means the row is failed; otherwise it is deferred
// to until.
func (s *JobNoticeService) settleUnsent(ctx context.Context, d db.JobNoticeDelivery, state, reason string, until time.Time) error {
	if until.IsZero() {
		until = s.clock()
	}
	_, err := s.Queries.RecordJobNoticeDeliveryOutcome(ctx, db.RecordJobNoticeDeliveryOutcomeParams{
		ID:            d.ID,
		State:         state,
		Attempts:      d.Attempts,
		NextAttemptAt: briefPushTimestamp(until),
		LastError:     reason,
	})
	return wrapJobNoticeOutcome(err)
}

func wrapJobNoticeOutcome(err error) error {
	if err != nil {
		return fmt.Errorf("record job notice outcome: %w", err)
	}
	return nil
}

// jobNoticeBackoffFor is the wait after the given failed attempt, which is
// between 1 and jobNoticeMaxAttempts-1.
func jobNoticeBackoffFor(attempt int) time.Duration {
	if attempt < 1 {
		attempt = 1
	}
	if attempt > len(jobNoticeBackoff) {
		return jobNoticeBackoff[len(jobNoticeBackoff)-1]
	}
	return jobNoticeBackoff[attempt-1]
}

// quietUntil reports whether the notice is held back by quiet hours and, if so,
// when the latest open window ends. Two windows apply, as they do to a brief:
// the workspace's daily window, and the person's own quiet hours for chat pushes.
func (s *JobNoticeService) quietUntil(ctx context.Context, d db.JobNoticeDelivery, now time.Time) (time.Time, bool, error) {
	var until time.Time
	quiet := false
	hold := func(end time.Time) {
		quiet = true
		if end.After(until) {
			until = end
		}
	}

	company, err := s.Queries.GetWorkspaceCompanyState(ctx, d.WorkspaceID)
	if err != nil {
		return time.Time{}, false, fmt.Errorf("load quiet hours: %w", err)
	}
	if end, ok := workspaceQuietEnd(quietHoursOf(company.QuietEnabled, company.QuietStart, company.QuietEnd, company.QuietTimezone), now); ok {
		hold(end)
	}

	pref, err := s.Queries.GetBriefPushPreference(ctx, db.GetBriefPushPreferenceParams{WorkspaceID: d.WorkspaceID, MemberID: d.UserID})
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return time.Time{}, false, fmt.Errorf("load quiet hours: %w", err)
	}
	if err == nil && pref.QuietHoursStart.Valid && pref.QuietHoursEnd.Valid {
		loc := s.userLocation(ctx, d.UserID)
		if end, ok := quietWindowEnd(now, loc, int(pref.QuietHoursStart.Int16), int(pref.QuietHoursEnd.Int16)); ok {
			hold(end)
		}
	}
	return until, quiet, nil
}

// workspaceQuietEnd reports whether now is inside the workspace's quiet window
// and, if so, the instant the window ends.
func workspaceQuietEnd(qh QuietHours, now time.Time) (time.Time, bool) {
	if !quietWindowOpen(qh, now) {
		return time.Time{}, false
	}
	end, err := parseClockMinutes(qh.End)
	if err != nil {
		return time.Time{}, false
	}
	loc, err := time.LoadLocation(qh.Timezone)
	if err != nil {
		loc = time.UTC
	}
	local := now.In(loc)
	until := time.Date(local.Year(), local.Month(), local.Day(), end/60, end%60, 0, 0, loc)
	if !until.After(now) {
		until = until.AddDate(0, 0, 1)
	}
	return until, true
}

// userLocation is the person's saved timezone, or UTC when there is none or it
// does not load.
func (s *JobNoticeService) userLocation(ctx context.Context, userID pgtype.UUID) *time.Location {
	user, err := s.Queries.GetUser(ctx, userID)
	if err != nil || !user.Timezone.Valid {
		return time.UTC
	}
	loc, err := time.LoadLocation(user.Timezone.String)
	if err != nil {
		return time.UTC
	}
	return loc
}

// compose builds the notice for a row. It reads the title and the summary at
// send time. Only the first lines of the agent's latest comment go out, and only
// for a job that needs the person and whose person kept the summary on.
func (s *JobNoticeService) compose(ctx context.Context, d db.JobNoticeDelivery, issue db.Issue, pref jobNoticePreference) (channel.Message, error) {
	workspace, err := s.Queries.GetWorkspace(ctx, d.WorkspaceID)
	if err != nil {
		return channel.Message{}, fmt.Errorf("load workspace: %w", err)
	}
	var summary []string
	if JobMilestone(d.Milestone) == JobMilestoneNeedsYou && pref.IncludeSummary {
		content, err := s.Queries.GetJobNoticeSummarySource(ctx, db.GetJobNoticeSummarySourceParams{IssueID: issue.ID, WorkspaceID: d.WorkspaceID})
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return channel.Message{}, fmt.Errorf("load summary source: %w", err)
		}
		summary = jobNoticeSummary(content)
	}
	link := channel.IssueWebLink(s.AppURL, workspace.Slug, IssueIdentifier(workspace.IssuePrefix, issue.Number))
	return channel.Message{Text: renderJobNotice(int(d.RefNumber), issue.Title, JobMilestone(d.Milestone), summary, link)}, nil
}

var (
	jobNoticeLinkPattern = regexp.MustCompile(`!?\[([^\]]*)\]\([^)]*\)`)
	jobNoticeMarkup      = strings.NewReplacer("**", "", "__", "", "`", "")
)

// jobNoticeSummary is the first lines of a comment, cleaned of markdown, at most
// jobNoticeSummaryLines of them and each cut short. Links keep their text and
// lose their target.
func jobNoticeSummary(content string) []string {
	var out []string
	for _, line := range strings.Split(content, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "```") {
			continue
		}
		line = jobNoticeLinkPattern.ReplaceAllString(line, "$1")
		line = jobNoticeMarkup.Replace(line)
		line = oneLine(strings.TrimLeft(strings.TrimSpace(line), "#>-*• \t"))
		if line == "" {
			continue
		}
		out = append(out, cutRunes(line, jobNoticeSummaryLineRunes))
		if len(out) == jobNoticeSummaryLines {
			break
		}
	}
	return out
}

// renderJobNotice lays out the message: the short number and title, the state in
// plain words, the summary lines and a link to open the job. The text stays
// inside the platform's limit; when a long link would push it over, the summary
// goes first. It is pure, so the format is tested without a database. Zalo's
// readers write Vietnamese, so the words are Vietnamese.
func renderJobNotice(ref int, title string, milestone JobMilestone, summary []string, link string) string {
	build := func(summary []string) string {
		var b strings.Builder
		fmt.Fprintf(&b, "#%d · %s\n", ref, oneLine(cutRunes(title, jobNoticeTitleRunes)))
		if milestone == JobMilestoneDone {
			b.WriteString("Việc này đã xong.")
		} else {
			b.WriteString("Việc này cần bạn xem.")
		}
		for _, line := range summary {
			b.WriteString("\n• ")
			b.WriteString(line)
		}
		if link != "" {
			b.WriteString("\n\nMở trong ứng dụng: ")
			b.WriteString(link)
		}
		return b.String()
	}
	text := build(summary)
	if utf8.RuneCountInString(text) > jobNoticeMaxRunes {
		text = build(nil)
	}
	return cutRunes(text, jobNoticeMaxRunes)
}
