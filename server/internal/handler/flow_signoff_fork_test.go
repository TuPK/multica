package handler

import (
	"context"
	"errors"
	"testing"

	"github.com/TuPK/multica/server/internal/issuestatus"
	"github.com/TuPK/multica/server/internal/service"
	"github.com/TuPK/multica/server/internal/util"
	db "github.com/TuPK/multica/server/pkg/db/generated"
)

// flowActorContext carries the actor a flow write runs for, as withFlowActorContext does for a request.
func flowActorContext(t *testing.T, actorType, actorID string) context.Context {
	t.Helper()
	id, err := util.ParseUUID(actorID)
	if err != nil {
		t.Fatalf("actor id: %v", err)
	}
	return context.WithValue(t.Context(), flowActorCtxKey{}, flowIssueActor{
		actor: service.GovernanceActor{Type: actorType, ID: id},
	})
}

func loadSignoffRequest(t *testing.T, issueID string) db.Issue {
	t.Helper()
	id, err := util.ParseUUID(issueID)
	if err != nil {
		t.Fatalf("issue id: %v", err)
	}
	issue, err := testHandler.Queries.GetIssue(t.Context(), id)
	if err != nil {
		t.Fatalf("load request: %v", err)
	}
	return issue
}

// TestFlowMoveIntoDoneNeedsSignoff: a flow that would move a signed squad's request into done passes the sign-off rule
// the direct move passes. Before the gate a flow could finish such a request without a credentialed member.
func TestFlowMoveIntoDoneNeedsSignoff(t *testing.T) {
	env := setupSignoffTest(t)
	request := loadSignoffRequest(t, env.issue)

	refused := func(ctx context.Context, label string) {
		t.Helper()
		err := testHandler.flowSignoffGate(ctx, request, issuestatus.Done)
		var rej *flowRejection
		if !errors.As(err, &rej) || rej.Code != "signoff_required" {
			t.Fatalf("%s: err = %v, want signoff_required", label, err)
		}
	}
	refused(flowActorContext(t, service.GovernanceActorAgent, env.agent), "the squad's agent")
	refused(flowActorContext(t, service.GovernanceActorMember, env.plain), "a member without a credential")
	refused(flowActorContext(t, service.GovernanceActorMember, env.guest), "a guest")
	refused(t.Context(), "a write with no actor")

	// A move that does not reach done is not gated.
	if err := testHandler.flowSignoffGate(flowActorContext(t, service.GovernanceActorAgent, env.agent), request, issuestatus.InReview); err != nil {
		t.Fatalf("move into in_review: err = %v, want nil", err)
	}

	holdCredential(t, env.signer, service.CredentialKindTaxAgent, nil)
	if err := testHandler.flowSignoffGate(flowActorContext(t, service.GovernanceActorMember, env.signer), request, issuestatus.Done); err != nil {
		t.Fatalf("credentialed member: err = %v, want nil", err)
	}

	// While profession_packs is off the gate does nothing.
	prior := testHandler.FeatureFlags
	testHandler.FeatureFlags = regulationFlags(false)
	t.Cleanup(func() { testHandler.FeatureFlags = prior })
	if err := testHandler.flowSignoffGate(flowActorContext(t, service.GovernanceActorAgent, env.agent), request, issuestatus.Done); err != nil {
		t.Fatalf("flag off: err = %v, want nil", err)
	}
}
