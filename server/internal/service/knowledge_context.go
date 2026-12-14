package service

import (
	"context"
	"log/slog"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/TuPK/multica/server/internal/util"
)

// Automatic context for an issue run. The server runs one retrieval with the
// issue's title and description and hands the best few passages to the run.
// Retrieval always returns its closest matches however weak, so a score floor
// decides what is worth the agent's attention.
const (
	// knowledgeIssueContextTimeout bounds the retrieval so a slow sidecar
	// delays the claim by at most this long and never fails it.
	knowledgeIssueContextTimeout = 2 * time.Second
	// knowledgeIssueContextLimit is how many passages from the company bases a run receives.
	knowledgeIssueContextLimit = 3
	// knowledgeIssueLessonLimit is how many lessons from earlier failed work a run receives. Lessons
	// have their own slots, so a crowded search cannot push out the one a run most needs.
	knowledgeIssueLessonLimit = 2
	// knowledgeIssueSearchLimit is how many candidates the one retrieval returns before the slots
	// are filled, so a lesson outside the top few general matches still gets considered.
	knowledgeIssueSearchLimit = 10
	// knowledgeIssueContextMinScore is the lowest score a passage needs to be
	// attached. Below it the match is noise, and the run is better without it.
	knowledgeIssueContextMinScore = 0.5
	// knowledgeIssueQueryRunes caps the query, so a long description cannot
	// make the retrieval itself slow or unfocused.
	knowledgeIssueQueryRunes = 500
)

// knowledgeIssueQuery is the retrieval query for an issue: its title and
// description, flattened to one line. Empty when the issue has no title.
func knowledgeIssueQuery(title, description string) string {
	if strings.TrimSpace(title) == "" {
		return ""
	}
	query := strings.Join(strings.Fields(title+" "+description), " ")
	return truncateForSummary(query, knowledgeIssueQueryRunes)
}

// selectIssueContext keeps the best passages that clear the score floor, best first. Lessons fill
// their own slots and the other bases fill theirs, so each kind of passage gets a fair share. It
// returns an empty slice when nothing clears the floor, which is the common case for an unrelated issue.
func selectIssueContext(hits []KnowledgeHitView) []KnowledgeHitView {
	eligible := make([]KnowledgeHitView, 0, len(hits))
	for _, hit := range hits {
		if hit.Score >= knowledgeIssueContextMinScore {
			eligible = append(eligible, hit)
		}
	}
	sort.SliceStable(eligible, func(i, j int) bool { return eligible[i].Score > eligible[j].Score })
	out := make([]KnowledgeHitView, 0, knowledgeIssueContextLimit+knowledgeIssueLessonLimit)
	general, lessons := 0, 0
	for _, hit := range eligible {
		if hit.KnowledgeBase == LessonsKnowledgeKey {
			if lessons < knowledgeIssueLessonLimit {
				out = append(out, hit)
				lessons++
			}
			continue
		}
		if general < knowledgeIssueContextLimit {
			out = append(out, hit)
			general++
		}
	}
	return out
}

// IssueContext returns the company knowledge an issue run starts with. Any
// failure (knowledge not ready, the sidecar down, the two-second budget spent,
// a malformed response) yields nil and is logged at debug level: automatic
// context is an aid, and the run must proceed without it.
func (s *KnowledgeService) IssueContext(ctx context.Context, workspaceID pgtype.UUID, title, description string) []KnowledgeHitView {
	query := knowledgeIssueQuery(title, description)
	if query == "" {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, knowledgeIssueContextTimeout)
	defer cancel()
	// Search checks readiness itself, so a workspace without knowledge stops
	// here with an error that is dropped below.
	// Automatic context is not any one agent's reading: it sees the
	// workspace-visible bases only, never a restricted one.
	result, err := s.SearchKindFor(ctx, workspaceID, KnowledgeActor{Type: KnowledgeActorAgent}, query, "", "", knowledgeIssueSearchLimit)
	if err != nil {
		slog.Debug("knowledge: issue context skipped", "workspace_id", util.UUIDToString(workspaceID), "error", err)
		return nil
	}
	if result.State != KnowledgeStateReady {
		return nil
	}
	return selectIssueContext(result.Hits)
}
