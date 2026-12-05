package service

import (
	"context"
	"strings"
	"testing"

	"github.com/TuPK/multica/server/internal/featureflags"
	"github.com/TuPK/multica/server/internal/util"
	db "github.com/TuPK/multica/server/pkg/db/generated"
	"github.com/TuPK/multica/server/pkg/featureflag"
)

// TestWaitingDecisionBriefingListsPendingActions: an agent on an issue with an action waiting for
// a person is told the action and how to record a member's approving comment; with none waiting,
// the briefing has no such block.
func TestWaitingDecisionBriefingListsPendingActions(t *testing.T) {
	fx := newEffectFixture(t, "")
	issue := fx.Issue(t, "waiting actions briefing")
	t.Cleanup(func() {
		fx.Cleanup(t, `DELETE FROM effect_intent WHERE issue_id = $1`, issue)
	})
	ctx := context.Background()
	provider := featureflag.NewStaticProvider()
	provider.Set(featureflags.DurableEffects, featureflag.Rule{Default: true})
	flags := featureflag.NewService(provider)
	task := db.AgentTaskQueue{IssueID: util.MustParseUUID(issue)}

	hasWaiting := func() (bool, string) {
		for _, b := range DurableBriefingBlocks(ctx, fx.q, flags, task) {
			if b.Title == briefingWaitingTitle {
				return true, b.Body
			}
		}
		return false, ""
	}
	if ok, _ := hasWaiting(); ok {
		t.Fatalf("no action waits, but the briefing lists waiting actions")
	}

	var id string
	if err := fx.Pool.QueryRow(ctx, `INSERT INTO effect_intent
		(workspace_id, issue_id, source, target, effect_class, reversibility, call, call_sha256, preview, expires_at, state)
		VALUES ($1, $2, 'declared', 'github:TuPK/mua_ngon_ecommerce:main', 'share', 'reversible', '{}', '4347f36', '{}', now() + interval '1 day', 'pending')
		RETURNING id::text`, fx.WorkspaceID, issue).Scan(&id); err != nil {
		t.Fatalf("insert pending intent: %v", err)
	}

	ok, body := hasWaiting()
	if !ok {
		t.Fatalf("a pending action waits on the issue, but the briefing lists none")
	}
	for _, want := range []string{id, "github:TuPK/mua_ngon_ecommerce:main", "delegora effect approve", "--comment", "comment của chính bạn"} {
		if !strings.Contains(body, want) {
			t.Errorf("waiting-action block missing %q: %s", want, body)
		}
	}
}
