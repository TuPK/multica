package service

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/TuPK/multica/server/internal/util"
	db "github.com/TuPK/multica/server/pkg/db/generated"
)

type credentialFixture struct {
	principalFixture
	pool   *pgxpool.Pool
	ws     pgtype.UUID
	owner  pgtype.UUID
	member pgtype.UUID
}

func newCredentialFixture(t *testing.T) credentialFixture {
	t.Helper()
	f, owner := newPrincipalFixture(t)
	pool := newResolveOriginatorPool(t)
	member := f.member(t, "credential member")
	return credentialFixture{
		principalFixture: f,
		pool:             pool,
		ws:               credentialUUID(t, f.WorkspaceID),
		owner:            credentialUUID(t, owner),
		member:           credentialUUID(t, member),
	}
}

func credentialUUID(t *testing.T, s string) pgtype.UUID {
	t.Helper()
	u, err := util.ParseUUID(s)
	if err != nil {
		t.Fatalf("parse %q: %v", s, err)
	}
	return u
}

func (f credentialFixture) svc() *MemberCredentialService {
	return &MemberCredentialService{Queries: f.q, TxStarter: f.pool}
}

// declare records a credential for the member. The number and issuer are fixtures (P11).
func (f credentialFixture) declare(t *testing.T, kind string, validUntil pgtype.Date) db.MemberCredential {
	t.Helper()
	cred, err := f.svc().Declare(context.Background(), f.ws, f.member, CredentialDeclaration{
		Kind: kind, Number: "TST-001", Issuer: "TST issuer", ValidUntil: validUntil,
	}, time.Now())
	if err != nil {
		t.Fatalf("Declare: %v", err)
	}
	return cred
}

func (f credentialFixture) credentialGovernance(t *testing.T, kind string) int {
	t.Helper()
	var n int
	if err := f.pool.QueryRow(context.Background(),
		`SELECT count(*) FROM governance_event WHERE workspace_id = $1 AND kind = $2`, f.WorkspaceID, kind).Scan(&n); err != nil {
		t.Fatalf("count governance: %v", err)
	}
	return n
}

func (f credentialFixture) valid(t *testing.T, kind string, now time.Time) bool {
	t.Helper()
	_, ok, err := ValidCredential(context.Background(), f.q, f.ws, f.member, kind, now)
	if err != nil {
		t.Fatalf("ValidCredential: %v", err)
	}
	return ok
}

func TestDeclaredCredentialIsNotValidUntilConfirmed(t *testing.T) {
	f := newCredentialFixture(t)
	cred := f.declare(t, CredentialKindTaxAgent, pgtype.Date{})
	if cred.ConfirmedAt.Valid {
		t.Fatalf("a declared credential starts unconfirmed")
	}
	if f.valid(t, CredentialKindTaxAgent, time.Now()) {
		t.Fatalf("an unconfirmed credential must not sign")
	}

	if _, err := f.svc().Confirm(context.Background(), f.ws, cred.ID, GovernanceActor{Type: GovernanceActorMember, ID: f.owner}, time.Now()); err != nil {
		t.Fatalf("Confirm: %v", err)
	}
	if !f.valid(t, CredentialKindTaxAgent, time.Now()) {
		t.Fatalf("a confirmed credential of the right kind must sign")
	}
}

func TestValidCredentialRefusesWrongKind(t *testing.T) {
	f := newCredentialFixture(t)
	cred := f.declare(t, CredentialKindAccountant, pgtype.Date{})
	if _, err := f.svc().Confirm(context.Background(), f.ws, cred.ID, GovernanceActor{Type: GovernanceActorMember, ID: f.owner}, time.Now()); err != nil {
		t.Fatalf("Confirm: %v", err)
	}
	if f.valid(t, CredentialKindTaxAgent, time.Now()) {
		t.Fatalf("an accountant credential must not sign a tax_agent sign-off")
	}
}

func TestValidCredentialRefusesRevokedAndExpired(t *testing.T) {
	f := newCredentialFixture(t)
	ctx := context.Background()
	now := time.Date(2026, 12, 8, 9, 0, 0, 0, time.UTC)
	owner := GovernanceActor{Type: GovernanceActorMember, ID: f.owner}

	revoked := f.declare(t, CredentialKindTaxAgent, pgtype.Date{})
	if _, err := f.svc().Confirm(ctx, f.ws, revoked.ID, owner, now); err != nil {
		t.Fatalf("Confirm: %v", err)
	}
	if _, err := f.svc().Revoke(ctx, f.ws, revoked.ID, owner, now); err != nil {
		t.Fatalf("Revoke: %v", err)
	}
	if f.valid(t, CredentialKindTaxAgent, now) {
		t.Fatalf("a revoked credential must not sign")
	}
}

func TestValidCredentialExpiresAfterItsLastDay(t *testing.T) {
	f := newCredentialFixture(t)
	ctx := context.Background()
	now := time.Date(2026, 12, 8, 9, 0, 0, 0, time.UTC)
	owner := GovernanceActor{Type: GovernanceActorMember, ID: f.owner}

	// Valid through its last day, refused the day after.
	last := f.declare(t, CredentialKindTaxAgent, pgtype.Date{Time: now, Valid: true})
	if _, err := f.svc().Confirm(ctx, f.ws, last.ID, owner, now); err != nil {
		t.Fatalf("Confirm: %v", err)
	}
	if !f.valid(t, CredentialKindTaxAgent, now) {
		t.Fatalf("a credential is valid on its last day")
	}
	if f.valid(t, CredentialKindTaxAgent, now.AddDate(0, 0, 1)) {
		t.Fatalf("a credential expired the day after its last day")
	}
}

func TestConfirmIsIdempotentAndRecordsOneGovernanceEntry(t *testing.T) {
	f := newCredentialFixture(t)
	ctx := context.Background()
	owner := GovernanceActor{Type: GovernanceActorMember, ID: f.owner}
	cred := f.declare(t, CredentialKindLawyer, pgtype.Date{})

	before := f.credentialGovernance(t, GovernanceKindCredentialConfirmed)
	if _, err := f.svc().Confirm(ctx, f.ws, cred.ID, owner, time.Now()); err != nil {
		t.Fatalf("Confirm: %v", err)
	}
	if _, err := f.svc().Confirm(ctx, f.ws, cred.ID, owner, time.Now()); err != nil {
		t.Fatalf("second Confirm: %v", err)
	}
	if got := f.credentialGovernance(t, GovernanceKindCredentialConfirmed) - before; got != 1 {
		t.Fatalf("governance entries for one confirmation = %d, want 1", got)
	}
}

func TestRevokedCredentialCannotBeConfirmed(t *testing.T) {
	f := newCredentialFixture(t)
	ctx := context.Background()
	owner := GovernanceActor{Type: GovernanceActorMember, ID: f.owner}
	cred := f.declare(t, CredentialKindTeacher, pgtype.Date{})
	if _, err := f.svc().Revoke(ctx, f.ws, cred.ID, owner, time.Now()); err != nil {
		t.Fatalf("Revoke: %v", err)
	}
	if _, err := f.svc().Confirm(ctx, f.ws, cred.ID, owner, time.Now()); !errors.Is(err, ErrCredentialRevoked) {
		t.Fatalf("Confirm after revoke = %v, want ErrCredentialRevoked", err)
	}
}

func TestCredentialLookupIsScopedToTheWorkspace(t *testing.T) {
	f := newCredentialFixture(t)
	cred := f.declare(t, CredentialKindOther, pgtype.Date{})
	other := credentialUUID(t, "00000000-0000-4000-8000-000000000001")
	owner := GovernanceActor{Type: GovernanceActorMember, ID: f.owner}
	if _, err := f.svc().Confirm(context.Background(), other, cred.ID, owner, time.Now()); !errors.Is(err, ErrCredentialNotFound) {
		t.Fatalf("Confirm from another workspace = %v, want ErrCredentialNotFound", err)
	}
}

func TestValidateCredentialDeclaration(t *testing.T) {
	long := strings.Repeat("n", CredentialNumberMax+1)
	cases := []struct {
		name string
		in   CredentialDeclaration
		want error
	}{
		{"valid", CredentialDeclaration{Kind: CredentialKindTaxAgent, Number: "TST-001", Issuer: "TST"}, nil},
		{"unknown kind", CredentialDeclaration{Kind: "surgeon", Number: "TST-001"}, ErrCredentialKind},
		{"empty number", CredentialDeclaration{Kind: CredentialKindTaxAgent, Number: "  "}, ErrCredentialNumber},
		{"number too long", CredentialDeclaration{Kind: CredentialKindTaxAgent, Number: long}, ErrCredentialNumber},
		{"issuer too long", CredentialDeclaration{Kind: CredentialKindTaxAgent, Number: "TST-001", Issuer: strings.Repeat("i", CredentialIssuerMax+1)}, ErrCredentialIssuer},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := ValidateCredentialDeclaration(tc.in)
			if !errors.Is(err, tc.want) && !(tc.want == nil && err == nil) {
				t.Fatalf("ValidateCredentialDeclaration = %v, want %v", err, tc.want)
			}
		})
	}
}
