package service

import (
	"context"
	"testing"

	db "github.com/TuPK/multica/server/pkg/db/generated"
	"github.com/google/uuid"
)

// Principal routine tasks carry their workspace only in the context, so scope
// resolution has to read it from there.
func TestResolveTaskScope_PrincipalRoutineTasksCarryTheirWorkspace(t *testing.T) {
	ws := uuid.NewString()
	s := &TaskService{}
	for _, kind := range []string{principalPredictionKind, principalLearningKind} {
		task := db.AgentTaskQueue{Context: []byte(`{"kind":"` + kind + `","workspace_id":"` + ws + `"}`)}
		scope, err := s.ResolveTaskScopeChecked(context.Background(), task)
		if err != nil || scope.WorkspaceID != ws {
			t.Fatalf("%s: scope = %q, err %v; want %q", kind, scope.WorkspaceID, err, ws)
		}
	}
}

func TestResolveTaskScope_OtherUnlinkedTasksStayUnresolved(t *testing.T) {
	ws := uuid.NewString()
	s := &TaskService{}
	for _, raw := range []string{
		`{"kind":"unknown_routine","workspace_id":"` + ws + `"}`,
		`{"kind":"principal_prediction","workspace_id":"not-a-uuid"}`,
		`{"kind":"principal_prediction"}`,
		``,
	} {
		task := db.AgentTaskQueue{Context: []byte(raw)}
		scope, err := s.ResolveTaskScopeChecked(context.Background(), task)
		if err != nil || scope.WorkspaceID != "" {
			t.Fatalf("context %q: scope = %q, err %v; want unresolved", raw, scope.WorkspaceID, err)
		}
	}
}
