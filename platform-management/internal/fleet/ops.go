package fleet

import (
	"context"
	"errors"
	"fmt"
)

// Errors of the operator actions.
var (
	ErrNoSuchNode = errors.New("fleet: no such machine record")
	ErrNodeState  = errors.New("fleet: the machine is not in a state that allows this")
	// ErrHost wraps a failure of the machine host. The text after it is for the log only.
	ErrHost = errors.New("fleet: the machine host did not complete the call")
)

// lockedNode finds the machine and takes its workspace's lock, so an operator action
// and the lifecycle never work on the same machine at once. The node is read again
// under the lock. The caller releases the lock.
func (s *Service) lockedNode(ctx context.Context, nodeID string) (Node, func(), error) {
	node, found, err := s.Store.NodeByID(ctx, nodeID)
	if err != nil {
		return Node{}, nil, err
	}
	if !found {
		return Node{}, nil, ErrNoSuchNode
	}
	unlock := s.lock(node.WorkspaceID)
	node, found, err = s.Store.NodeByID(ctx, nodeID)
	if err != nil || !found {
		unlock()
		if err == nil {
			err = ErrNoSuchNode
		}
		return Node{}, nil, err
	}
	return node, unlock, nil
}

// StopNode stops the machine and keeps its data. A machine that is already stopped
// or is being removed is refused. The lifecycle starts a stopped machine again when
// its workspace has work waiting; RemoveNode ends it for good.
func (s *Service) StopNode(ctx context.Context, nodeID string) (Node, error) {
	node, unlock, err := s.lockedNode(ctx, nodeID)
	if err != nil {
		return Node{}, err
	}
	defer unlock()
	switch node.Status {
	case StatusStopped, StatusTerminating:
		return node, fmt.Errorf("%w: the machine is %s", ErrNodeState, node.Status)
	}
	previous := node.Status
	if _, err := s.Store.SetStatus(ctx, node.ID, StatusStopping); err != nil {
		return node, err
	}
	if err := s.Driver.Stop(ctx, node.InstanceID); err != nil {
		// The machine is as it was: say so, on a context that outlives the caller.
		if _, serr := s.Store.SetStatus(context.WithoutCancel(ctx), node.ID, previous); serr != nil {
			s.Log.Error("fleet: restore the status after a failed stop", "error", serr)
		}
		return node, fmt.Errorf("%w: %v", ErrHost, err)
	}
	return s.Store.SetStatus(ctx, node.ID, StatusStopped)
}

// RemoveNode revokes the machine's tokens, removes the machine keeping its data, and
// deletes its record. The tokens go first, so the machine stops being accepted at once.
// A machine whose removal failed is marked failed and can be removed again.
func (s *Service) RemoveNode(ctx context.Context, nodeID string) (Node, error) {
	node, unlock, err := s.lockedNode(ctx, nodeID)
	if err != nil {
		return Node{}, err
	}
	defer unlock()
	if err := s.Store.RevokeTokens(ctx, node.ID); err != nil {
		return node, err
	}
	if _, err := s.Store.SetStatus(ctx, node.ID, StatusTerminating); err != nil {
		return node, err
	}
	if err := s.Driver.Remove(ctx, node.InstanceID, true); err != nil {
		s.Reporter.Report(ctx, Report{Kind: ReportRemoveFailed, WorkspaceID: node.WorkspaceID, NodeID: node.ID, Detail: err.Error()})
		if _, serr := s.Store.SetStatus(context.WithoutCancel(ctx), node.ID, StatusFailed); serr != nil {
			s.Log.Error("fleet: mark a machine failed after a failed removal", "error", serr)
		}
		return node, fmt.Errorf("%w: %v", ErrHost, err)
	}
	if err := s.Store.DeleteNode(ctx, node.ID); err != nil {
		return node, err
	}
	return node, nil
}
