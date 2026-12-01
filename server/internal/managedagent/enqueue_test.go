package managedagent

import (
	"errors"
	"fmt"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
)

// pgRaise builds the error the enqueue trigger returns for a refusal.
func pgRaise(message string) error {
	return fmt.Errorf("insert task: %w", &pgconn.PgError{Code: "P0001", Message: message})
}

func TestRefusalCode(t *testing.T) {
	if got := RefusalCode(pgRaise("managed_agent_paused")); got != "managed_agent_paused" {
		t.Fatalf("paused code = %q", got)
	}
	if got := RefusalCode(pgRaise("managed_agent_free_task_cap_reached")); got != "managed_agent_free_task_cap_reached" {
		t.Fatalf("cap code = %q", got)
	}
	if got := RefusalCode(&pgconn.PgError{Code: "P0001", Message: "some other raise"}); got != "" {
		t.Fatalf("unknown raise code = %q, want empty", got)
	}
	if got := RefusalCode(errors.New("other")); got != "" {
		t.Fatalf("unrelated error code = %q, want empty", got)
	}
	if got := RefusalCode(nil); got != "" {
		t.Fatalf("nil error code = %q, want empty", got)
	}
}
