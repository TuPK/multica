package managedagent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/TuPK/multica/platform-management/audit"
	"github.com/TuPK/multica/platform-management/internal/db"
)

// Pool is what the PgxStore needs: transactions and reads. *pgxpool.Pool is one.
type Pool interface {
	Begin(ctx context.Context) (pgx.Tx, error)
	db.DBTX
}

// PgxStore is the Store over Postgres.
type PgxStore struct{ pool Pool }

// NewPgxStore returns a Store over pool.
func NewPgxStore(pool Pool) *PgxStore { return &PgxStore{pool: pool} }

// List implements Store.
func (p *PgxStore) List(ctx context.Context, workspaceID string) ([]Agent, error) {
	var ws pgtype.UUID
	if workspaceID != "" {
		id, err := parseUUID(workspaceID)
		if err != nil {
			return nil, errors.New("list managed agents: workspace filter is not a UUID")
		}
		ws = id
	}
	rows, err := db.New(p.pool).ListManagedAgents(ctx, ws)
	if err != nil {
		return nil, fmt.Errorf("list managed agents: %w", err)
	}
	out := make([]Agent, 0, len(rows))
	for _, r := range rows {
		out = append(out, toAgent(r.AgentID, r.WorkspaceID, r.WorkspaceName, r.RuntimeID, r.BillingMode, r.Status, r.FreeTaskCap, r.MeteredFrom, r.CreatedAt))
	}
	return out, nil
}

// Get implements Store. An id that is not a UUID names no row.
func (p *PgxStore) Get(ctx context.Context, agentID string) (Agent, error) {
	id, err := parseUUID(agentID)
	if err != nil {
		return Agent{}, ErrNotFound
	}
	r, err := db.New(p.pool).GetManagedAgentByAgentID(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return Agent{}, ErrNotFound
	}
	if err != nil {
		return Agent{}, fmt.Errorf("get managed agent: %w", err)
	}
	return toAgent(r.AgentID, r.WorkspaceID, r.WorkspaceName, r.RuntimeID, r.BillingMode, r.Status, r.FreeTaskCap, r.MeteredFrom, r.CreatedAt), nil
}

// InTx implements Store. The transaction commits when fn returns nil.
func (p *PgxStore) InTx(ctx context.Context, fn func(Tx) error) error {
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := fn(pgxTx{tx: tx}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// pgxTx is the Tx of one Postgres transaction.
type pgxTx struct{ tx pgx.Tx }

// Lock implements Tx.
func (t pgxTx) Lock(ctx context.Context, agentID string) (Agent, error) {
	id, err := parseUUID(agentID)
	if err != nil {
		return Agent{}, ErrNotFound
	}
	r, err := db.New(t.tx).LockManagedAgentByAgentID(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return Agent{}, ErrNotFound
	}
	if err != nil {
		return Agent{}, fmt.Errorf("lock managed agent: %w", err)
	}
	return toAgent(r.AgentID, r.WorkspaceID, r.WorkspaceName, r.RuntimeID, r.BillingMode, r.Status, r.FreeTaskCap, r.MeteredFrom, r.CreatedAt), nil
}

// SetFreeTaskCap implements Tx.
func (t pgxTx) SetFreeTaskCap(ctx context.Context, agentID string, cap int32) error {
	id, err := parseUUID(agentID)
	if err != nil {
		return ErrNotFound
	}
	n, err := db.New(t.tx).SetManagedAgentFreeTaskCap(ctx, db.SetManagedAgentFreeTaskCapParams{AgentID: id, FreeTaskCap: cap})
	if err != nil {
		return fmt.Errorf("set free task cap: %w", err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// SetStatus implements Tx.
func (t pgxTx) SetStatus(ctx context.Context, agentID, status string) error {
	id, err := parseUUID(agentID)
	if err != nil {
		return ErrNotFound
	}
	n, err := db.New(t.tx).SetManagedAgentStatus(ctx, db.SetManagedAgentStatusParams{AgentID: id, Status: status})
	if err != nil {
		return fmt.Errorf("set managed agent status: %w", err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// InsertAuditEvent implements audit.Writer inside the transaction.
func (t pgxTx) InsertAuditEvent(ctx context.Context, e audit.Entry) error {
	ws, err := optionalUUID(e.WorkspaceID)
	if err != nil {
		return err
	}
	tenant, err := optionalUUID(e.TenantID)
	if err != nil {
		return err
	}
	detail := e.Detail
	if detail == nil {
		detail = map[string]any{}
	}
	raw, err := json.Marshal(detail)
	if err != nil {
		return err
	}
	return db.New(t.tx).InsertAuditEvent(ctx, db.InsertAuditEventParams{
		WorkspaceID: ws, ActorType: e.ActorType, ActorID: pgtype.Text{String: e.ActorID, Valid: e.ActorID != ""},
		ActorLabel: e.ActorLabel, Action: e.Action, TargetType: e.TargetType, TargetID: e.TargetID,
		TargetLabel: e.TargetLabel, Detail: raw, Ip: e.IP, UserAgent: e.UserAgent, RequestID: e.RequestID, TenantID: tenant,
	})
}

func toAgent(agentID, workspaceID pgtype.UUID, workspaceName string, runtimeID pgtype.UUID,
	billingMode, status string, cap int32, meteredFrom, createdAt pgtype.Timestamptz) Agent {
	a := Agent{
		AgentID:       uuidText(agentID),
		WorkspaceID:   uuidText(workspaceID),
		WorkspaceName: workspaceName,
		RuntimeID:     uuidText(runtimeID),
		BillingMode:   billingMode,
		Status:        status,
		FreeTaskCap:   cap,
		CreatedAt:     createdAt.Time,
	}
	if meteredFrom.Valid {
		t := meteredFrom.Time
		a.MeteredFrom = &t
	}
	return a
}

// parseUUID reads a UUID in any text form Postgres accepts.
func parseUUID(s string) (pgtype.UUID, error) {
	var u pgtype.UUID
	if err := u.Scan(s); err != nil || !u.Valid {
		return pgtype.UUID{}, fmt.Errorf("invalid uuid %q", s)
	}
	return u, nil
}

// optionalUUID reads s, and returns the NULL UUID for "".
func optionalUUID(s string) (pgtype.UUID, error) {
	if s == "" {
		return pgtype.UUID{}, nil
	}
	return parseUUID(s)
}

// uuidText returns the lower-case text form of u, and "" for NULL.
func uuidText(u pgtype.UUID) string {
	if !u.Valid {
		return ""
	}
	b := u.Bytes
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}
