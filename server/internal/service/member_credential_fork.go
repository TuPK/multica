package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	db "github.com/TuPK/multica/server/pkg/db/generated"
	"github.com/TuPK/multica/server/pkg/dbid"
)

// Professional credentials of workspace members (profession packs, spec 7.1). A member declares a credential; an owner
// or admin confirms it; a confirmed, unrevoked, unexpired credential of the right kind may sign work off (spec 7.2).
// The number and the issuer are never shown to anyone but the holder and the workspace's owners and admins.

// Credential kinds a member can declare.
const (
	CredentialKindTaxAgent         = "tax_agent"
	CredentialKindAccountant       = "accountant"
	CredentialKindTeacher          = "teacher"
	CredentialKindRealEstateBroker = "real_estate_broker"
	CredentialKindLawyer           = "lawyer"
	CredentialKindOther            = "other"
)

// Credential statuses, as a reader sees them.
const (
	CredentialStatusPending   = "pending"
	CredentialStatusConfirmed = "confirmed"
	CredentialStatusExpired   = "expired"
	CredentialStatusRevoked   = "revoked"
)

// Field limits of a declared credential, in characters.
const (
	CredentialNumberMax = 64
	CredentialIssuerMax = 200
)

// Governance kinds of the credential lifecycle and of sign-off. The summaries never carry the number of the credential.
const (
	GovernanceKindCredentialConfirmed = "credential_confirmed"
	GovernanceKindCredentialRevoked   = "credential_revoked"
	// GovernanceKindSignoff records work a squad completed through a credentialed member (spec 7.2).
	GovernanceKindSignoff = "signoff"
)

// GovernanceSubjectCredential is the subject type of credential governance entries.
const GovernanceSubjectCredential = "member_credential"

var credentialKinds = map[string]bool{
	CredentialKindTaxAgent:         true,
	CredentialKindAccountant:       true,
	CredentialKindTeacher:          true,
	CredentialKindRealEstateBroker: true,
	CredentialKindLawyer:           true,
	CredentialKindOther:            true,
}

var (
	ErrCredentialNotFound = errors.New("credential not found")
	ErrCredentialRevoked  = errors.New("credential is revoked")
	ErrCredentialKind     = errors.New("credential kind is not supported")
	ErrCredentialNumber   = errors.New("credential number is required and at most 64 characters")
	ErrCredentialIssuer   = errors.New("credential issuer is at most 200 characters")
)

func init() {
	governanceKinds[GovernanceKindCredentialConfirmed] = true
	governanceKinds[GovernanceKindCredentialRevoked] = true
	governanceKinds[GovernanceKindSignoff] = true
}

// ValidCredentialKind reports whether kind is one a member can declare.
func ValidCredentialKind(kind string) bool {
	return credentialKinds[kind]
}

// CredentialDeclaration is what a member declares about their own credential.
type CredentialDeclaration struct {
	Kind       string
	Number     string
	Issuer     string
	ValidUntil pgtype.Date
}

// ValidateCredentialDeclaration checks the fields a declaration carries before anything is written.
func ValidateCredentialDeclaration(in CredentialDeclaration) error {
	if !ValidCredentialKind(in.Kind) {
		return ErrCredentialKind
	}
	number := strings.TrimSpace(in.Number)
	if number == "" || utf8.RuneCountInString(number) > CredentialNumberMax {
		return ErrCredentialNumber
	}
	if utf8.RuneCountInString(in.Issuer) > CredentialIssuerMax {
		return ErrCredentialIssuer
	}
	return nil
}

// CredentialStatusOf reads the status a credential shows at now: revoked wins, then pending, then expired.
func CredentialStatusOf(c db.MemberCredential, now time.Time) string {
	switch {
	case c.RevokedAt.Valid:
		return CredentialStatusRevoked
	case !c.ConfirmedAt.Valid:
		return CredentialStatusPending
	case credentialExpired(c, now):
		return CredentialStatusExpired
	default:
		return CredentialStatusConfirmed
	}
}

// credentialExpired reports whether now is after the credential's last day. A credential with no end date does not expire.
func credentialExpired(c db.MemberCredential, now time.Time) bool {
	if !c.ValidUntil.Valid {
		return false
	}
	return utcDay(now).After(c.ValidUntil.Time)
}

// credentialHolds reports whether a credential can sign at now: confirmed, not revoked, not expired.
func credentialHolds(c db.MemberCredential, now time.Time) bool {
	return c.ConfirmedAt.Valid && !c.RevokedAt.Valid && !credentialExpired(c, now)
}

// utcDay is the calendar day of t in UTC, at midnight.
func utcDay(t time.Time) time.Time {
	y, m, d := t.UTC().Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

// ValidCredential returns the newest credential of the user in the workspace that is of the kind and holds at now.
// Work is signed by it; it reports false when the user has none.
func ValidCredential(ctx context.Context, q *db.Queries, ws, user pgtype.UUID, kind string, now time.Time) (db.MemberCredential, bool, error) {
	rows, err := q.ListMemberCredentialsOfUser(ctx, db.ListMemberCredentialsOfUserParams{WorkspaceID: ws, UserID: user})
	if err != nil {
		return db.MemberCredential{}, false, fmt.Errorf("list member credentials: %w", err)
	}
	for _, c := range rows {
		if c.Kind == kind && credentialHolds(c, now) {
			return c, true, nil
		}
	}
	return db.MemberCredential{}, false, nil
}

// MemberCredentialService declares, confirms, revokes and lists credentials. Confirm and revoke write their governance
// entry in the same transaction as the change.
type MemberCredentialService struct {
	Queries   *db.Queries
	TxStarter TxStarter
}

// Declare records a credential of the user. It is unconfirmed until an owner or admin confirms it.
func (s *MemberCredentialService) Declare(ctx context.Context, ws, user pgtype.UUID, in CredentialDeclaration, now time.Time) (db.MemberCredential, error) {
	if err := ValidateCredentialDeclaration(in); err != nil {
		return db.MemberCredential{}, err
	}
	cred, err := s.Queries.InsertMemberCredential(ctx, db.InsertMemberCredentialParams{
		ID:          dbid.NewV7(),
		WorkspaceID: ws,
		UserID:      user,
		Kind:        in.Kind,
		Number:      strings.TrimSpace(in.Number),
		Issuer:      strings.TrimSpace(in.Issuer),
		ValidUntil:  in.ValidUntil,
		CreatedAt:   pgtype.Timestamptz{Time: now, Valid: true},
	})
	if err != nil {
		return db.MemberCredential{}, fmt.Errorf("insert member credential: %w", err)
	}
	return cred, nil
}

// Confirm marks a credential confirmed by actor. A credential already confirmed is returned unchanged, with no new
// entry. A revoked credential cannot be confirmed.
func (s *MemberCredentialService) Confirm(ctx context.Context, ws, id pgtype.UUID, actor GovernanceActor, now time.Time) (db.MemberCredential, error) {
	return s.change(ctx, ws, id, func(qtx *db.Queries, cur db.MemberCredential) (db.MemberCredential, string, error) {
		if cur.RevokedAt.Valid {
			return db.MemberCredential{}, "", ErrCredentialRevoked
		}
		if cur.ConfirmedAt.Valid {
			return cur, "", nil
		}
		updated, err := qtx.ConfirmMemberCredential(ctx, db.ConfirmMemberCredentialParams{
			ID:          cur.ID,
			WorkspaceID: ws,
			ConfirmedBy: actor.ID,
			ConfirmedAt: pgtype.Timestamptz{Time: now, Valid: true},
		})
		if err != nil {
			return db.MemberCredential{}, "", fmt.Errorf("confirm member credential: %w", err)
		}
		return updated, GovernanceKindCredentialConfirmed, nil
	}, actor)
}

// Revoke withdraws a credential. A credential already revoked is returned unchanged, with no new entry.
func (s *MemberCredentialService) Revoke(ctx context.Context, ws, id pgtype.UUID, actor GovernanceActor, now time.Time) (db.MemberCredential, error) {
	return s.change(ctx, ws, id, func(qtx *db.Queries, cur db.MemberCredential) (db.MemberCredential, string, error) {
		if cur.RevokedAt.Valid {
			return cur, "", nil
		}
		updated, err := qtx.RevokeMemberCredential(ctx, db.RevokeMemberCredentialParams{
			ID:          cur.ID,
			WorkspaceID: ws,
			RevokedAt:   pgtype.Timestamptz{Time: now, Valid: true},
		})
		if err != nil {
			return db.MemberCredential{}, "", fmt.Errorf("revoke member credential: %w", err)
		}
		return updated, GovernanceKindCredentialRevoked, nil
	}, actor)
}

// change locks the credential, applies step, and writes the governance entry step names (if any) in the same transaction.
func (s *MemberCredentialService) change(ctx context.Context, ws, id pgtype.UUID,
	step func(qtx *db.Queries, cur db.MemberCredential) (db.MemberCredential, string, error), actor GovernanceActor) (db.MemberCredential, error) {
	tx, err := s.TxStarter.Begin(ctx)
	if err != nil {
		return db.MemberCredential{}, fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback(ctx)
	qtx := s.Queries.WithTx(tx)
	cur, err := qtx.LockMemberCredentialInWorkspace(ctx, db.LockMemberCredentialInWorkspaceParams{ID: id, WorkspaceID: ws})
	if errors.Is(err, pgx.ErrNoRows) {
		return db.MemberCredential{}, ErrCredentialNotFound
	}
	if err != nil {
		return db.MemberCredential{}, fmt.Errorf("lock member credential: %w", err)
	}
	out, kind, err := step(qtx, cur)
	if err != nil {
		return db.MemberCredential{}, err
	}
	if kind == "" {
		return out, nil
	}
	if err := NewGovernanceLog().Record(ctx, qtx, GovernanceEvent{
		WorkspaceID: ws,
		Kind:        kind,
		ActorType:   actor.Type,
		ActorID:     actor.ID,
		SubjectType: GovernanceSubjectCredential,
		SubjectID:   cur.ID,
		Summary:     credentialGovernanceSummary(kind, cur.Kind),
		Details:     map[string]any{"kind": cur.Kind},
	}); err != nil {
		return db.MemberCredential{}, fmt.Errorf("record credential governance: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return db.MemberCredential{}, fmt.Errorf("commit: %w", err)
	}
	return out, nil
}

func credentialGovernanceSummary(kind, credentialKind string) string {
	if kind == GovernanceKindCredentialRevoked {
		return "Professional credential revoked: " + credentialKind
	}
	return "Professional credential confirmed: " + credentialKind
}

// List returns every credential of the workspace, newest first.
func (s *MemberCredentialService) List(ctx context.Context, ws pgtype.UUID) ([]db.MemberCredential, error) {
	rows, err := s.Queries.ListMemberCredentialsInWorkspace(ctx, ws)
	if err != nil {
		return nil, fmt.Errorf("list member credentials: %w", err)
	}
	return rows, nil
}
