// Package managedagent is the platform's side of managed agents (managed agents
// spec, platform API Phase 1).
//
// The Delegora server creates a managed agent with its managed_agent row, and
// renames it or changes its model. The platform reads the row, changes its free
// task cap and status, and records every write in the audit log. The platform
// never writes the agent table, and it reads no content table.
package managedagent

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/TuPK/multica/platform-management/audit"
)

// Error codes of the platform API contract (Phase 1).
const (
	CodeUnconfigured   = "managed_agent_api_unconfigured"
	CodeInvalidRuntime = "invalid_runtime"
	CodeRuntimeOffline = "runtime_offline"
	CodeNotFound       = "managed_agent_not_found"
	CodeForbidden      = "forbidden"
	CodeAPIError       = "delegora_api_error"
)

// Status values of a managed row.
const (
	StatusActive = "active"
	StatusPaused = "paused"
)

// targetManagedAgent is the audit target type of a managed agent.
const targetManagedAgent = "managed_agent"

// ErrNotFound means no managed row has the agent id.
var ErrNotFound = errors.New("managed agent not found")

// Error is a refusal the platform answers with. Its message never holds a token,
// a model, custom args or a Delegora server response body. Upstream is the HTTP
// status the Delegora server answered with, and 0 when the server was not reached.
type Error struct {
	Status   int
	Code     string
	Message  string
	Upstream int
}

func (e *Error) Error() string { return e.Code + ": " + e.Message }

func refusal(status int, code, message string) *Error {
	return &Error{Status: status, Code: code, Message: message}
}

func unconfigured() *Error {
	return refusal(503, CodeUnconfigured, "the managed agent API is not configured")
}

func notFound() *Error {
	return refusal(404, CodeNotFound, "no managed agent has this id")
}

// Agent is a managed agent as the platform reads it: the managed row and the name
// of its workspace. It carries no model, custom args, env or MCP config.
type Agent struct {
	AgentID       string
	WorkspaceID   string
	WorkspaceName string
	RuntimeID     string
	BillingMode   string
	Status        string
	FreeTaskCap   int32
	MeteredFrom   *time.Time
	CreatedAt     time.Time
}

// Actor is the staff member who makes a write, as the audit log records them.
type Actor struct {
	ID    string
	Label string
}

// CreateInput is a validated create request. Description is optional.
type CreateInput struct {
	WorkspaceID string
	RuntimeID   string
	Name        string
	Model       string
	FreeTaskCap int32
	Description string
}

// UpdateInput is a validated change. A nil field is left as it is.
type UpdateInput struct {
	FreeTaskCap *int32
	Name        *string
	Model       *string
}

// ServerUpdate is the change of the name or the model sent to the Delegora server.
// A nil field is left as it is.
type ServerUpdate struct {
	Name  *string
	Model *string
}

// Server is the Delegora server API the operator writes through. Client is one.
type Server interface {
	// CreateAgent creates the agent in in.WorkspaceID and returns its id. The
	// server also writes the managed row.
	CreateAgent(ctx context.Context, in CreateInput) (agentID string, err error)
	// UpdateAgent changes the name or the model of an agent in workspaceID.
	UpdateAgent(ctx context.Context, workspaceID, agentID string, in ServerUpdate) error
}

// Store reads managed agents and runs the transactions of the platform's writes.
type Store interface {
	// List returns the managed agents, newest first. A workspaceID of "" lists
	// every workspace.
	List(ctx context.Context, workspaceID string) ([]Agent, error)
	// Get returns the managed agent of agentID, or ErrNotFound.
	Get(ctx context.Context, agentID string) (Agent, error)
	// InTx runs fn in one transaction. Its Tx holds the row locks and the audit
	// writes of the change.
	InTx(ctx context.Context, fn func(Tx) error) error
}

// Tx is the write side of one transaction.
type Tx interface {
	audit.Writer
	// Lock returns the managed agent of agentID and locks its row until the
	// transaction ends. ErrNotFound when there is none.
	Lock(ctx context.Context, agentID string) (Agent, error)
	// SetFreeTaskCap sets the monthly free task cap of the managed row.
	SetFreeTaskCap(ctx context.Context, agentID string, cap int32) error
	// SetStatus sets the status of the managed row to StatusActive or StatusPaused.
	SetStatus(ctx context.Context, agentID, status string) error
}

// Deps are the service's dependencies. Server is nil when the Delegora server API
// is not configured.
//
// The Phase 2 dependencies serve the billing routes. Billing, Mail and Contacts are
// needed for them; Mail is nil when no email provider is configured, and a switch
// to metering is then refused. Now defaults to time.Now.
type Deps struct {
	Store    Store
	Server   Server
	Log      *slog.Logger
	Billing  BillingStore
	Mail     MeteringMailer
	Contacts Contacts
	Now      func() time.Time
}

// Service applies the write rules of managed agents and records each write.
type Service struct {
	store    Store
	server   Server
	log      *slog.Logger
	billing  BillingStore
	mail     MeteringMailer
	contacts Contacts
	now      func() time.Time
}

// New returns a Service. A nil Log uses slog.Default, and a nil Now uses time.Now.
func New(d Deps) *Service {
	if d.Log == nil {
		d.Log = slog.Default()
	}
	if d.Now == nil {
		d.Now = time.Now
	}
	return &Service{
		store: d.Store, server: d.Server, log: d.Log,
		billing: d.Billing, mail: d.Mail, contacts: d.Contacts, now: d.Now,
	}
}

// List returns the managed agents, newest first. A workspaceID of "" lists every
// workspace.
func (s *Service) List(ctx context.Context, workspaceID string) ([]Agent, error) {
	return s.store.List(ctx, workspaceID)
}

// Create has the Delegora server create the agent, which also writes its managed
// row with the cap. The platform writes only the audit row.
func (s *Service) Create(ctx context.Context, by Actor, in CreateInput) (Agent, error) {
	if s.server == nil {
		return Agent{}, unconfigured()
	}
	agentID, err := s.server.CreateAgent(ctx, in)
	if err != nil {
		s.logRefusal("create", err)
		return Agent{}, err
	}
	row, err := s.store.Get(ctx, agentID)
	if errors.Is(err, ErrNotFound) {
		s.log.Error("managed agent: the Delegora server created an agent with no managed row", "agent_id", agentID)
		return Agent{}, refusal(502, CodeAPIError, "the Delegora server did not record the managed agent")
	}
	if err != nil {
		return Agent{}, fmt.Errorf("read created managed agent: %w", err)
	}
	err = s.store.InTx(ctx, func(tx Tx) error {
		return audit.Record(ctx, tx, s.entry(by, row, audit.ActionManagedAgentCreated, map[string]any{
			"runtime_id": row.RuntimeID, "free_task_cap": row.FreeTaskCap,
		}))
	})
	if err != nil {
		// The server has created the agent; only its audit row is missing.
		s.log.Error("managed agent: audit write failed after the server created the agent", "agent_id", agentID, "error", err)
		return Agent{}, fmt.Errorf("audit managed agent create: %w", err)
	}
	return row, nil
}

// Update changes the free task cap, and the name or the model. A name or model
// change goes to the Delegora server first; a refusal there changes nothing. A cap
// change never reaches the server.
func (s *Service) Update(ctx context.Context, by Actor, agentID string, in UpdateInput) (Agent, error) {
	row, err := s.get(ctx, agentID)
	if err != nil {
		return Agent{}, err
	}
	if in.Name != nil || in.Model != nil {
		if s.server == nil {
			return Agent{}, unconfigured()
		}
		if err := s.server.UpdateAgent(ctx, row.WorkspaceID, agentID, ServerUpdate{Name: in.Name, Model: in.Model}); err != nil {
			s.logRefusal("update", err)
			return Agent{}, err
		}
		var fields []string
		if in.Name != nil {
			fields = append(fields, "name")
		}
		if in.Model != nil {
			fields = append(fields, "model")
		}
		err := s.store.InTx(ctx, func(tx Tx) error {
			return audit.Record(ctx, tx, s.entry(by, row, audit.ActionManagedAgentUpdated, map[string]any{"fields": fields}))
		})
		if err != nil {
			// The server has applied the change; only its audit row is missing.
			s.log.Error("managed agent: audit write failed after the server updated the agent", "agent_id", agentID, "error", err)
			return Agent{}, fmt.Errorf("audit managed agent update: %w", err)
		}
	}
	if in.FreeTaskCap != nil {
		err := s.store.InTx(ctx, func(tx Tx) error {
			locked, err := tx.Lock(ctx, agentID)
			if err != nil {
				return err
			}
			if err := tx.SetFreeTaskCap(ctx, agentID, *in.FreeTaskCap); err != nil {
				return err
			}
			return audit.Record(ctx, tx, s.entry(by, locked, audit.ActionManagedAgentFreeTaskCap, map[string]any{
				"from": locked.FreeTaskCap, "to": *in.FreeTaskCap,
			}))
		})
		if errors.Is(err, ErrNotFound) {
			return Agent{}, notFound()
		}
		if err != nil {
			return Agent{}, fmt.Errorf("set managed agent free task cap: %w", err)
		}
	}
	return s.get(ctx, agentID)
}

// Pause sets the managed agent to paused. Only the managed row changes.
func (s *Service) Pause(ctx context.Context, by Actor, agentID string) (Agent, error) {
	return s.setStatus(ctx, by, agentID, StatusPaused, audit.ActionManagedAgentPaused)
}

// Resume sets the managed agent to active. Only the managed row changes.
func (s *Service) Resume(ctx context.Context, by Actor, agentID string) (Agent, error) {
	return s.setStatus(ctx, by, agentID, StatusActive, audit.ActionManagedAgentResumed)
}

func (s *Service) setStatus(ctx context.Context, by Actor, agentID, to, action string) (Agent, error) {
	err := s.store.InTx(ctx, func(tx Tx) error {
		locked, err := tx.Lock(ctx, agentID)
		if err != nil {
			return err
		}
		if err := tx.SetStatus(ctx, agentID, to); err != nil {
			return err
		}
		return audit.Record(ctx, tx, s.entry(by, locked, action, map[string]any{
			"from": locked.Status, "to": to,
		}))
	})
	if errors.Is(err, ErrNotFound) {
		return Agent{}, notFound()
	}
	if err != nil {
		return Agent{}, fmt.Errorf("set managed agent status: %w", err)
	}
	return s.get(ctx, agentID)
}

// get returns the managed agent, or the 404 refusal when there is none.
func (s *Service) get(ctx context.Context, agentID string) (Agent, error) {
	row, err := s.store.Get(ctx, agentID)
	if errors.Is(err, ErrNotFound) {
		return Agent{}, notFound()
	}
	if err != nil {
		return Agent{}, fmt.Errorf("read managed agent: %w", err)
	}
	return row, nil
}

// entry is the audit row of a write on row. The actor is the staff member. The
// workspace is left empty: a workspace's own audit log would otherwise show its
// owners that the agent is managed, which spec FR4 forbids. The row still appears
// in the staff audit log, keyed by the agent.
func (s *Service) entry(by Actor, row Agent, action string, detail map[string]any) audit.Entry {
	return audit.Entry{
		WorkspaceID: "",
		ActorType:   audit.ActorStaff,
		ActorID:     by.ID,
		ActorLabel:  by.Label,
		Action:      action,
		TargetType:  targetManagedAgent,
		TargetID:    row.AgentID,
		TargetLabel: row.WorkspaceName,
		Detail:      detail,
	}
}

// logRefusal records a refusal of the Delegora server with its status. The error
// text is not logged: it is the platform's own message, and the server's body
// never reaches it.
func (s *Service) logRefusal(op string, err error) {
	var me *Error
	if errors.As(err, &me) && me.Upstream != 0 {
		s.log.Warn("managed agent: Delegora server did not complete the write",
			"op", op, "code", me.Code, "upstream_status", me.Upstream)
	}
}
