// Package fleet runs the managed machine of a workspace: its record, the tokens
// it signs in with, and the HTTP routes the Delegora server calls through
// DELEGORA_CLOUD_URL (/api/v1/nodes and /api/v1/pat/verify).
package fleet

import (
	"context"
	"errors"
)

// Node statuses. pending, launching, stopping and terminating are the statuses
// the web client keeps polling on (PENDING_NODE_STATUSES in
// packages/core/runtimes/cloud-runtime.ts).
const (
	StatusPending     = "pending"
	StatusLaunching   = "launching"
	StatusRunning     = "running"
	StatusStopping    = "stopping"
	StatusStopped     = "stopped"
	StatusFailed      = "failed"
	StatusTerminating = "terminating"
)

// Statuses lists every status a node can have.
var Statuses = []string{StatusPending, StatusLaunching, StatusRunning, StatusStopping, StatusStopped, StatusFailed, StatusTerminating}

// ValidStatus reports whether s is one of Statuses.
func ValidStatus(s string) bool {
	for _, v := range Statuses {
		if v == s {
			return true
		}
	}
	return false
}

// NodeSpec is what a driver needs to create one machine. Token is the plaintext
// node token; the driver hands it to the machine and keeps no copy.
type NodeSpec struct {
	InstanceID, WorkspaceID, Token, APIURL, GatewayURL string
}

// Driver runs machines on a host. Status returns one of Statuses.
//
// SetToken replaces the token in a machine's configuration while it is not
// running, so the next Start signs in with it. Create writes the first token
// from NodeSpec.
type Driver interface {
	Create(ctx context.Context, spec NodeSpec) error
	SetToken(ctx context.Context, instanceID, token string) error
	Start(ctx context.Context, instanceID string) error
	Stop(ctx context.Context, instanceID string) error
	Remove(ctx context.Context, instanceID string, keepData bool) error
	Status(ctx context.Context, instanceID string) (string, error)
}

// ErrDriverUnavailable is what UnavailableDriver returns for every call.
var ErrDriverUnavailable = errors.New("fleet: no machine driver is configured")

// UnavailableDriver is the driver of a platform that has no machine host yet:
// every call fails, so no machine is ever started.
type UnavailableDriver struct{}

func (UnavailableDriver) Create(context.Context, NodeSpec) error { return ErrDriverUnavailable }
func (UnavailableDriver) SetToken(context.Context, string, string) error {
	return ErrDriverUnavailable
}
func (UnavailableDriver) Start(context.Context, string) error        { return ErrDriverUnavailable }
func (UnavailableDriver) Stop(context.Context, string) error         { return ErrDriverUnavailable }
func (UnavailableDriver) Remove(context.Context, string, bool) error { return ErrDriverUnavailable }
func (UnavailableDriver) Status(context.Context, string) (string, error) {
	return "", ErrDriverUnavailable
}
