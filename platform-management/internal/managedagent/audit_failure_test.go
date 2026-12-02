package managedagent

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
)

// auditFailStore fails the audit transaction that follows a write the Delegora
// server has already made.
type auditFailStore struct{ *fakeStore }

func (s auditFailStore) InTx(context.Context, func(Tx) error) error {
	return errors.New("audit transaction failed")
}

// The server's write has committed when the audit row is written in a separate
// transaction. If that fails, the log names the agent, so the missing audit row
// can be traced and repaired by hand.
func TestAuditFailureAfterServerWriteLogsTheAgent(t *testing.T) {
	cases := map[string]func(*Service) error{
		"create": func(svc *Service) error {
			_, err := svc.Create(context.Background(), svcActor, CreateInput{WorkspaceID: svcWorkspace, RuntimeID: svcRuntime, Name: "n", Model: "m"})
			return err
		},
		"update": func(svc *Service) error {
			_, err := svc.Update(context.Background(), svcActor, svcAgent, UpdateInput{Name: strp("renamed")})
			return err
		},
	}
	for name, run := range cases {
		var logs bytes.Buffer
		svc := New(Deps{
			Store:  auditFailStore{newFakeStore(svcRow(StatusActive, 2))},
			Server: &fakeServer{createdID: svcAgent},
			Log:    slog.New(slog.NewTextHandler(&logs, nil)),
		})
		if err := run(svc); err == nil {
			t.Fatalf("%s: want the audit failure returned", name)
		}
		out := logs.String()
		if !strings.Contains(out, "level=ERROR") || !strings.Contains(out, "agent_id="+svcAgent) {
			t.Errorf("%s: log = %q, want an error line with agent_id=%s", name, out, svcAgent)
		}
	}
}
