package fleet

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/TuPK/multica/platform-management/internal/db"
)

// Node is the managed machine of one workspace.
type Node struct {
	ID, WorkspaceID, OwnerID, InstanceID, Name, Status string
	LastActiveAt, CreatedAt                            time.Time
	UpdatedAt                                          time.Time
}

// Identity is what a valid token resolves to. NodeID is the node's record id.
type Identity struct{ OwnerID, WorkspaceID, InstanceID, NodeID string }

// Reasons Verify gives for a token that is not valid.
const (
	ReasonNotFound = "token_not_found"
	ReasonRevoked  = "token_revoked"
	ReasonExpired  = "token_expired"
)

// Store reads and writes the fleet tables.
type Store struct{ q *db.Queries }

// NewStore returns a Store over a pool, connection or transaction.
func NewStore(pool db.DBTX) *Store { return &Store{q: db.New(pool)} }

func parseUUID(s string) (pgtype.UUID, error) {
	var u pgtype.UUID
	if err := u.Scan(s); err != nil || !u.Valid {
		return pgtype.UUID{}, fmt.Errorf("fleet: invalid uuid %q", s)
	}
	return u, nil
}

func uuidText(u pgtype.UUID) string {
	if !u.Valid {
		return ""
	}
	return u.String()
}

func nodeFrom(n db.PlatformNode) Node {
	return Node{
		ID: uuidText(n.ID), WorkspaceID: uuidText(n.WorkspaceID), OwnerID: uuidText(n.OwnerID),
		InstanceID: n.InstanceID, Name: n.Name, Status: n.Status,
		LastActiveAt: n.LastActiveAt.Time, CreatedAt: n.CreatedAt.Time, UpdatedAt: n.UpdatedAt.Time,
	}
}

// NewInstanceID returns a new machine name.
func NewInstanceID() (string, error) {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("fleet: read random bytes: %w", err)
	}
	return "node-" + hex.EncodeToString(b), nil
}

// Role returns the user's role in the workspace, and false when the user is not
// a member.
func (s *Store) Role(ctx context.Context, workspaceID, userID string) (string, bool, error) {
	ws, err := parseUUID(workspaceID)
	if err != nil {
		return "", false, err
	}
	user, err := parseUUID(userID)
	if err != nil {
		return "", false, err
	}
	role, err := s.q.GetMemberRole(ctx, db.GetMemberRoleParams{WorkspaceID: ws, UserID: user})
	if errors.Is(err, pgx.ErrNoRows) {
		return "", false, nil
	}
	return role, err == nil, err
}

// CreateNode makes the workspace's node in status pending. When the workspace
// already has a node, it returns that node and created is false. The unique
// index on workspace_id decides which of several concurrent callers creates.
func (s *Store) CreateNode(ctx context.Context, workspaceID, ownerID, instanceID, name string) (n Node, created bool, err error) {
	ws, err := parseUUID(workspaceID)
	if err != nil {
		return Node{}, false, err
	}
	owner, err := parseUUID(ownerID)
	if err != nil {
		return Node{}, false, err
	}
	row, err := s.q.InsertPlatformNode(ctx, db.InsertPlatformNodeParams{WorkspaceID: ws, OwnerID: owner, InstanceID: instanceID, Name: name})
	if err == nil {
		return nodeFrom(row), true, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return Node{}, false, err
	}
	existing, err := s.q.GetPlatformNodeByWorkspace(ctx, ws)
	if err != nil {
		return Node{}, false, err
	}
	return nodeFrom(existing), false, nil
}

// NodeByWorkspace returns the workspace's node.
func (s *Store) NodeByWorkspace(ctx context.Context, workspaceID string) (Node, bool, error) {
	ws, err := parseUUID(workspaceID)
	if err != nil {
		return Node{}, false, err
	}
	row, err := s.q.GetPlatformNodeByWorkspace(ctx, ws)
	return found(row, err)
}

// NodeByInstance returns the node with the instance id.
func (s *Store) NodeByInstance(ctx context.Context, instanceID string) (Node, bool, error) {
	row, err := s.q.GetPlatformNodeByInstance(ctx, instanceID)
	return found(row, err)
}

func found(row db.PlatformNode, err error) (Node, bool, error) {
	if errors.Is(err, pgx.ErrNoRows) {
		return Node{}, false, nil
	}
	if err != nil {
		return Node{}, false, err
	}
	return nodeFrom(row), true, nil
}

// ListNodes returns the nodes of the workspaces in which the user is an owner
// or admin, newest first. A non-empty workspaceID narrows the list.
func (s *Store) ListNodes(ctx context.Context, userID, workspaceID string, limit, offset int32) ([]Node, error) {
	user, err := parseUUID(userID)
	if err != nil {
		return nil, err
	}
	var ws pgtype.UUID
	if workspaceID != "" {
		if ws, err = parseUUID(workspaceID); err != nil {
			return nil, err
		}
	}
	rows, err := s.q.ListPlatformNodesForUser(ctx, db.ListPlatformNodesForUserParams{UserID: user, WorkspaceID: ws, Limit: limit, Offset: offset})
	if err != nil {
		return nil, err
	}
	out := make([]Node, 0, len(rows))
	for _, r := range rows {
		out = append(out, nodeFrom(r))
	}
	return out, nil
}

// SetStatus sets the node's status and returns the node.
func (s *Store) SetStatus(ctx context.Context, nodeID, status string) (Node, error) {
	if !ValidStatus(status) {
		return Node{}, fmt.Errorf("fleet: unknown status %q", status)
	}
	id, err := parseUUID(nodeID)
	if err != nil {
		return Node{}, err
	}
	row, err := s.q.SetPlatformNodeStatus(ctx, db.SetPlatformNodeStatusParams{ID: id, Status: status})
	if err != nil {
		return Node{}, err
	}
	return nodeFrom(row), nil
}

// DeleteNode removes the node and its tokens. The tokens go first, so a failure
// between the two statements leaves a node nobody can sign in as.
func (s *Store) DeleteNode(ctx context.Context, nodeID string) error {
	id, err := parseUUID(nodeID)
	if err != nil {
		return err
	}
	if _, err := s.q.DeletePlatformNodeTokens(ctx, id); err != nil {
		return err
	}
	_, err = s.q.DeletePlatformNode(ctx, id)
	return err
}

// IssueToken makes a token for the node and returns its plaintext. Only the
// hash is stored, so this is the one time the plaintext exists in the platform.
func (s *Store) IssueToken(ctx context.Context, nodeID string, expiresAt time.Time) (string, error) {
	id, err := parseUUID(nodeID)
	if err != nil {
		return "", err
	}
	plain, hash, err := NewToken()
	if err != nil {
		return "", err
	}
	err = s.q.InsertPlatformNodeToken(ctx, db.InsertPlatformNodeTokenParams{
		NodeID: id, TokenHash: hash, ExpiresAt: pgtype.Timestamptz{Time: expiresAt, Valid: true},
	})
	if err != nil {
		return "", err
	}
	return plain, nil
}

// VerifyToken resolves a token with one lookup by its hash. For a token that is
// not valid it returns the zero Identity and one of the Reason values.
func (s *Store) VerifyToken(ctx context.Context, plain string, now time.Time) (Identity, string, error) {
	if !strings.HasPrefix(plain, TokenPrefix) {
		return Identity{}, ReasonNotFound, nil
	}
	row, err := s.q.VerifyPlatformNodeToken(ctx, HashToken(plain))
	if errors.Is(err, pgx.ErrNoRows) {
		return Identity{}, ReasonNotFound, nil
	}
	if err != nil {
		return Identity{}, "", err
	}
	if row.RevokedAt.Valid {
		return Identity{}, ReasonRevoked, nil
	}
	if !row.ExpiresAt.Time.After(now) {
		return Identity{}, ReasonExpired, nil
	}
	return Identity{
		OwnerID: uuidText(row.OwnerID), WorkspaceID: uuidText(row.WorkspaceID),
		InstanceID: row.InstanceID, NodeID: uuidText(row.NodeID),
	}, "", nil
}

// RevokeTokens revokes every live token of the node.
func (s *Store) RevokeTokens(ctx context.Context, nodeID string) error {
	id, err := parseUUID(nodeID)
	if err != nil {
		return err
	}
	_, err = s.q.RevokePlatformNodeTokens(ctx, id)
	return err
}
