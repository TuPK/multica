package modelgateway

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/TuPK/multica/platform-management/audit"
	"github.com/TuPK/multica/platform-management/internal/db"
	"github.com/TuPK/multica/platform-management/internal/fleet"
)

// The kinds of cap in platform_model_cap.
const (
	CapKindGlobalDaily      = "global_daily"
	CapKindWorkspaceDefault = "workspace_monthly_default"
	CapKindWorkspace        = "workspace_monthly"
)

// NilWorkspaceID is the workspace_id of a cap that belongs to no workspace.
const NilWorkspaceID = "00000000-0000-0000-0000-000000000000"

// MaxCapAge is the longest a cap read may be reused.
const MaxCapAge = 30 * time.Second

// maxCachedWorkspaces bounds the cap cache; it is emptied when it grows past this.
const maxCachedWorkspaces = 4096

// ErrInvalidCap is returned for a change that the table would not hold. The text
// after it says which rule it broke and holds no value that was sent.
var ErrInvalidCap = errors.New("modelgateway: invalid cap")

// CapRow is one setting of platform_model_cap.
type CapRow struct {
	Kind        string
	WorkspaceID string
	CapMicroUSD int64
	UpdatedAt   time.Time
}

// SetCap is a change of one cap. WorkspaceID is set for CapKindWorkspace and empty
// for the other kinds.
type SetCap struct {
	Kind        string
	WorkspaceID string
	CapMicroUSD int64
}

// CapPool is what the cap store needs: reads and transactions. *pgxpool.Pool is one.
type CapPool interface {
	db.DBTX
	Begin(ctx context.Context) (pgx.Tx, error)
}

// PgCapStore reads and writes platform_model_cap.
type PgCapStore struct{ pool CapPool }

// NewPgCapStore returns a store over pool.
func NewPgCapStore(pool CapPool) *PgCapStore { return &PgCapStore{pool: pool} }

func microToUSD(v int64) float64 { return float64(v) / microPerUSD }

// Caps implements CapSource, reading the table on every call. A cap with no row
// comes back as zero, which counts as not configured. A workspace's own monthly
// cap wins over the default.
func (s *PgCapStore) Caps(ctx context.Context, workspaceID string) (Caps, error) {
	ws, err := uuidOf(workspaceID)
	if err != nil {
		return Caps{}, err
	}
	rows, err := db.New(s.pool).ListPlatformModelCapsForWorkspace(ctx, ws)
	if err != nil {
		return Caps{}, fmt.Errorf("read model caps: %w", err)
	}
	var global, def, own int64
	for _, r := range rows {
		switch r.Kind {
		case CapKindGlobalDaily:
			global = r.CapMicroUsd
		case CapKindWorkspaceDefault:
			def = r.CapMicroUsd
		case CapKindWorkspace:
			own = r.CapMicroUsd
		}
	}
	monthly := def
	if own > 0 {
		monthly = own
	}
	return Caps{WorkspaceMonthlyUSD: microToUSD(monthly), GlobalDailyUSD: microToUSD(global)}, nil
}

// List returns every setting, by kind and workspace.
func (s *PgCapStore) List(ctx context.Context) ([]CapRow, error) {
	rows, err := db.New(s.pool).ListPlatformModelCaps(ctx)
	if err != nil {
		return nil, fmt.Errorf("list model caps: %w", err)
	}
	out := make([]CapRow, 0, len(rows))
	for _, r := range rows {
		out = append(out, CapRow{Kind: r.Kind, WorkspaceID: uuidString(r.WorkspaceID), CapMicroUSD: r.CapMicroUsd, UpdatedAt: r.UpdatedAt.Time})
	}
	return out, nil
}

func uuidString(u pgtype.UUID) string {
	b := u.Bytes
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

// MaxCapMicroUSD is the largest cap that can be set: one billion US dollars.
const MaxCapMicroUSD = 1_000_000_000 * microPerUSD

// ValidateSetCap returns ErrInvalidCap, with the rule that was broken, when the table
// would not hold the change.
func ValidateSetCap(in SetCap) error {
	_, err := checkSetCap(in)
	return err
}

// checkSetCap returns the workspace id the row is keyed by, or ErrInvalidCap.
func checkSetCap(in SetCap) (pgtype.UUID, error) {
	invalid := func(why string) (pgtype.UUID, error) { return pgtype.UUID{}, fmt.Errorf("%w: %s", ErrInvalidCap, why) }
	if in.CapMicroUSD <= 0 {
		return invalid("the cap must be more than zero")
	}
	if in.CapMicroUSD > MaxCapMicroUSD {
		return invalid("the cap is larger than the most that can be set")
	}
	switch in.Kind {
	case CapKindGlobalDaily, CapKindWorkspaceDefault:
		if in.WorkspaceID != "" {
			return invalid("this kind of cap belongs to no workspace")
		}
		return uuidOf(NilWorkspaceID)
	case CapKindWorkspace:
		ws, err := uuidOf(in.WorkspaceID)
		if err != nil || strings.EqualFold(in.WorkspaceID, NilWorkspaceID) {
			return invalid("a workspace id is required")
		}
		return ws, nil
	}
	return invalid("unknown kind of cap")
}

// Set writes the cap and its audit entry in one transaction: when the audit entry
// cannot be written, the cap is not changed. entry receives the value the cap had,
// or nil when it had none, and returns the entry to record.
func (s *PgCapStore) Set(ctx context.Context, in SetCap, entry func(old *int64) audit.Entry) error {
	ws, err := checkSetCap(in)
	if err != nil {
		return err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	q := db.New(tx)
	var old *int64
	switch v, err := q.LockPlatformModelCap(ctx, db.LockPlatformModelCapParams{Kind: in.Kind, WorkspaceID: ws}); {
	case err == nil:
		old = &v
	case !errors.Is(err, pgx.ErrNoRows):
		return fmt.Errorf("read the current cap: %w", err)
	}
	if err := q.UpsertPlatformModelCap(ctx, db.UpsertPlatformModelCapParams{Kind: in.Kind, WorkspaceID: ws, CapMicroUsd: in.CapMicroUSD}); err != nil {
		return fmt.Errorf("write the cap: %w", err)
	}
	if err := audit.Record(ctx, fleet.AuditWriter(tx), entry(old)); err != nil {
		return fmt.Errorf("audit the cap change: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit: %w", err)
	}
	return nil
}

// CachedCaps reuses what a CapSource returned for a workspace for up to ttl, at
// most MaxCapAge. A ttl of zero or less reads every time. An error is not kept.
type CachedCaps struct {
	src CapSource
	ttl time.Duration
	now func() time.Time

	mu      sync.Mutex
	entries map[string]cachedCaps
}

type cachedCaps struct {
	caps Caps
	at   time.Time
}

// NewCachedCaps wraps src. A nil now uses time.Now.
func NewCachedCaps(src CapSource, ttl time.Duration, now func() time.Time) *CachedCaps {
	if ttl > MaxCapAge {
		ttl = MaxCapAge
	}
	if now == nil {
		now = time.Now
	}
	return &CachedCaps{src: src, ttl: ttl, now: now, entries: map[string]cachedCaps{}}
}

// Caps implements CapSource.
func (c *CachedCaps) Caps(ctx context.Context, workspaceID string) (Caps, error) {
	if c.ttl <= 0 {
		return c.src.Caps(ctx, workspaceID)
	}
	at := c.now()
	c.mu.Lock()
	e, ok := c.entries[workspaceID]
	c.mu.Unlock()
	if ok && at.Sub(e.at) < c.ttl && at.Sub(e.at) >= 0 {
		return e.caps, nil
	}
	caps, err := c.src.Caps(ctx, workspaceID)
	if err != nil {
		return Caps{}, err
	}
	c.mu.Lock()
	if len(c.entries) >= maxCachedWorkspaces {
		c.entries = map[string]cachedCaps{}
	}
	c.entries[workspaceID] = cachedCaps{caps: caps, at: at}
	c.mu.Unlock()
	return caps, nil
}
