// Package fleetadmin is what the staff console does to the managed machines and
// the model caps: list the machines with their model spend, stop and remove one,
// read and set the caps. Every write puts an audit entry in the audit log.
package fleetadmin

import (
	"context"
	"fmt"
	"log/slog"
	"sort"
	"time"

	"github.com/TuPK/multica/platform-management/audit"
	"github.com/TuPK/multica/platform-management/internal/fleet"
	"github.com/TuPK/multica/platform-management/internal/modelgateway"
)

const (
	// TargetNode and TargetCap are the target types of the audit entries.
	TargetNode = "fleet_node"
	TargetCap  = "model_cap"
)

// Actor is the staff member who makes a change.
type Actor struct{ ID, Label string }

// NodeView is a machine as the console lists it.
type NodeView struct {
	fleet.Node
	// MonthCostMicroUSD is the model spend of the machine's workspace this UTC month.
	MonthCostMicroUSD int64
}

// SetCapInput is the change of one cap.
type SetCapInput = modelgateway.SetCap

// NodeService stops and removes machines. *fleet.Service is one.
type NodeService interface {
	StopNode(ctx context.Context, nodeID string) (fleet.Node, error)
	RemoveNode(ctx context.Context, nodeID string) (fleet.Node, error)
}

// NodeLister lists every machine. *fleet.Store is one.
type NodeLister interface {
	ListAllNodes(ctx context.Context) ([]fleet.Node, error)
}

// UsageReader reads the model spend. *modelgateway.PgStore is one.
type UsageReader interface {
	WorkspaceMonthsMicroUSD(ctx context.Context, at time.Time) (map[string]int64, error)
	GlobalDayMicroUSD(ctx context.Context, at time.Time) (int64, error)
}

// CapStore reads and writes the caps. *modelgateway.PgCapStore is one.
type CapStore interface {
	List(ctx context.Context) ([]modelgateway.CapRow, error)
	Set(ctx context.Context, in modelgateway.SetCap, entry func(old *int64) audit.Entry) error
}

// Deps are the Admin's collaborators.
type Deps struct {
	Nodes  NodeService
	Lister NodeLister
	Usage  UsageReader
	Caps   CapStore
	// Audit records a node action after the machine host has done it.
	Audit audit.Writer
	Now   func() time.Time
	Log   *slog.Logger
}

// Admin serves the console's fleet routes.
type Admin struct{ Deps }

// New returns an Admin.
func New(d Deps) *Admin {
	if d.Now == nil {
		d.Now = time.Now
	}
	if d.Log == nil {
		d.Log = slog.Default()
	}
	return &Admin{Deps: d}
}

// ListNodes returns every machine, newest first, with its workspace's spend this month.
func (a *Admin) ListNodes(ctx context.Context) ([]NodeView, error) {
	nodes, err := a.Lister.ListAllNodes(ctx)
	if err != nil {
		return nil, fmt.Errorf("list machines: %w", err)
	}
	spend, err := a.Usage.WorkspaceMonthsMicroUSD(ctx, a.Now())
	if err != nil {
		return nil, fmt.Errorf("read model usage: %w", err)
	}
	out := make([]NodeView, 0, len(nodes))
	for _, n := range nodes {
		out = append(out, NodeView{Node: n, MonthCostMicroUSD: spend[n.WorkspaceID]})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out, nil
}

func (a *Admin) nodeEntry(by Actor, action string, n fleet.Node) audit.Entry {
	return audit.Entry{
		ActorType: audit.ActorStaff, ActorID: by.ID, ActorLabel: by.Label,
		Action: action, TargetType: TargetNode, TargetID: n.ID, TargetLabel: n.InstanceID,
		Detail: map[string]any{"workspace_id": n.WorkspaceID},
	}
}

// StopNode stops a machine, keeping its data, and records it. Nothing is recorded
// when the stop fails. When only the record fails, the machine is stopped and the
// error says so.
func (a *Admin) StopNode(ctx context.Context, by Actor, nodeID string) (fleet.Node, error) {
	n, err := a.Nodes.StopNode(ctx, nodeID)
	if err != nil {
		return n, err
	}
	return n, a.record(ctx, a.nodeEntry(by, audit.ActionFleetNodeStopped, n))
}

// RemoveNode removes a machine, keeping its data, and records it. Nothing is
// recorded when the removal fails.
func (a *Admin) RemoveNode(ctx context.Context, by Actor, nodeID string) (fleet.Node, error) {
	n, err := a.Nodes.RemoveNode(ctx, nodeID)
	if err != nil {
		return n, err
	}
	return n, a.record(ctx, a.nodeEntry(by, audit.ActionFleetNodeRemoved, n))
}

// record writes an entry on a context that outlives a caller that has gone: the
// machine action it describes has already happened.
func (a *Admin) record(ctx context.Context, e audit.Entry) error {
	if err := audit.Record(context.WithoutCancel(ctx), a.Audit, e); err != nil {
		a.Log.Error("fleet: audit of a machine action failed after the action was done",
			"action", e.Action, "node_id", e.TargetID, "error", err)
		return fmt.Errorf("audit %s: %w", e.Action, err)
	}
	return nil
}

// ListCaps returns every cap setting.
func (a *Admin) ListCaps(ctx context.Context) ([]modelgateway.CapRow, error) {
	return a.Caps.List(ctx)
}

// SetCap changes a cap. The cap and its audit entry are written together: when the
// entry cannot be written, the cap does not change.
func (a *Admin) SetCap(ctx context.Context, by Actor, in SetCapInput) error {
	return a.Caps.Set(ctx, in, func(old *int64) audit.Entry {
		detail := map[string]any{"new_cap_micro_usd": in.CapMicroUSD}
		if old != nil {
			detail["old_cap_micro_usd"] = *old
		}
		if in.WorkspaceID != "" {
			detail["workspace_id"] = in.WorkspaceID
		}
		return audit.Entry{
			ActorType: audit.ActorStaff, ActorID: by.ID, ActorLabel: by.Label,
			Action: audit.ActionModelCapChanged, TargetType: TargetCap, TargetID: in.Kind, Detail: detail,
		}
	})
}

// Running counts the machines that are running, for the metrics.
func (a *Admin) Running(ctx context.Context) (int, error) {
	nodes, err := a.Lister.ListAllNodes(ctx)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, node := range nodes {
		if node.Status == fleet.StatusRunning {
			n++
		}
	}
	return n, nil
}

// UsageSnapshot compares the model spend with the caps, for the metrics. A cap that
// is not set leaves its ratio at zero. Only ratios and a count leave this function.
func (a *Admin) UsageSnapshot(ctx context.Context) (fleet.UsageSnapshot, error) {
	rows, err := a.Caps.List(ctx)
	if err != nil {
		return fleet.UsageSnapshot{}, err
	}
	var global, def int64
	override := map[string]int64{}
	for _, r := range rows {
		switch r.Kind {
		case modelgateway.CapKindGlobalDaily:
			global = r.CapMicroUSD
		case modelgateway.CapKindWorkspaceDefault:
			def = r.CapMicroUSD
		case modelgateway.CapKindWorkspace:
			override[r.WorkspaceID] = r.CapMicroUSD
		}
	}
	now := a.Now()
	day, err := a.Usage.GlobalDayMicroUSD(ctx, now)
	if err != nil {
		return fleet.UsageSnapshot{}, err
	}
	months, err := a.Usage.WorkspaceMonthsMicroUSD(ctx, now)
	if err != nil {
		return fleet.UsageSnapshot{}, err
	}
	var snap fleet.UsageSnapshot
	if global > 0 {
		snap.GlobalDayRatio = float64(day) / float64(global)
	}
	for ws, spent := range months {
		limit := def
		if v, ok := override[ws]; ok {
			limit = v
		}
		if limit <= 0 {
			continue
		}
		ratio := float64(spent) / float64(limit)
		if ratio > snap.WorkspaceMonthMaxRatio {
			snap.WorkspaceMonthMaxRatio = ratio
		}
		if spent >= limit {
			snap.WorkspacesOverCap++
		}
	}
	return snap, nil
}
