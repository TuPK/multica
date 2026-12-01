// Package managedagent holds the rules of managed agents that do not need the
// database: the operator identity, what a non-operator may see, how usage rows
// fold once a model is hidden, and the rating of a task charge. The enqueue
// refusal is enforced by the trigger in migration 1161. RefusalCode maps the
// error that trigger raises to its stable code.
package managedagent

import (
	"errors"

	"github.com/jackc/pgx/v5/pgconn"
)

// Refusal codes. The enqueue trigger raises each one as the message of a P0001
// error. The API returns them in the "code" field so clients can translate the
// message.
const (
	CodeManagedAgentPaused             = "managed_agent_paused"
	CodeManagedAgentFreeTaskCapReached = "managed_agent_free_task_cap_reached"
)

// RefusalCode returns the stable code of an enqueue refusal raised by the
// trigger, or "" for any other error. It matches through wrapping.
func RefusalCode(err error) string {
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) {
		return ""
	}
	switch pgErr.Message {
	case CodeManagedAgentPaused, CodeManagedAgentFreeTaskCapReached:
		return pgErr.Message
	default:
		return ""
	}
}
