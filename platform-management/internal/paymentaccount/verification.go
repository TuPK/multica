package paymentaccount

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/TuPK/multica/platform-management/audit"
	"github.com/TuPK/multica/platform-management/internal/db"
)

// A version cannot be activated before a test transfer proves that someone controls
// the account: a staff member makes a verification code, a transfer of
// VerificationAmount with the code in its note arrives (the provider's webhook reports
// it) or a second staff member confirms by hand, and only then is verified_at set.
// The transfer is a check, never a payment: it creates no order and pays none.

const (
	// VerificationAmount is the test amount, in the smallest unit of the version's
	// currency. It is a technical constant of this check, not a price.
	VerificationAmount int64 = 1000
	// VerificationTTL is how long a verification code works.
	VerificationTTL = 72 * time.Hour

	verificationPrefix = "VRF"
	verificationLen    = 8
	// verificationAlphabet is the alphabet of the order transfer codes: A-Z and 2-9
	// without I and O, 32 symbols, so one random byte maps to a symbol without bias.
	verificationAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"

	maxReferenceChars = 100
)

// Error codes of the verification routes.
const (
	CodeVerificationRequired = "verification_required"
	CodeAlreadyVerified      = "already_verified"
	CodeNoVerification       = "no_verification_code"
	CodeVerificationExpired  = "verification_expired"
	CodeSecondConfirmer      = "second_confirmer_required"
)

// ManualProvider is the provider name of a confirmation by a staff member.
const ManualProvider = "manual"

// NewVerificationCode returns the code for the transfer note: VRF and eight random
// symbols, 40 bits.
func NewVerificationCode() (string, error) {
	var b [verificationLen]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("verification code: %w", err)
	}
	var sb strings.Builder
	sb.WriteString(verificationPrefix)
	for _, v := range b {
		sb.WriteByte(verificationAlphabet[v&31])
	}
	return sb.String(), nil
}

// ValidVerificationCode reports whether s has the shape NewVerificationCode makes.
func ValidVerificationCode(s string) bool {
	if len(s) != len(verificationPrefix)+verificationLen || !strings.HasPrefix(s, verificationPrefix) {
		return false
	}
	for _, c := range s[len(verificationPrefix):] {
		if !strings.ContainsRune(verificationAlphabet, c) {
			return false
		}
	}
	return true
}

// ExtractVerificationCode finds the verification code in a transfer note, ignoring
// case, spaces and hyphens. It returns "" when the note has none or has two
// different ones.
func ExtractVerificationCode(content string) string {
	norm := strings.ToUpper(strings.NewReplacer(" ", "", "-", "", "\t", "", "\n", "", "\r", "").Replace(content))
	size := len(verificationPrefix) + verificationLen
	found := ""
	for i := 0; i+size <= len(norm); i++ {
		c := norm[i : i+size]
		if !ValidVerificationCode(c) {
			continue
		}
		if found != "" && found != c {
			return ""
		}
		found = c
	}
	return found
}

// hashVerificationCode is what the table stores in place of the code: a SHA-256 of
// the code salted with the version id, in hex.
func hashVerificationCode(id pgtype.UUID, code string) string {
	sum := sha256.Sum256([]byte("platform_payment_account/verification/" + id.String() + "/" + code))
	return hex.EncodeToString(sum[:])
}

func hashEqual(a, b string) bool { return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1 }

// Verification is the instruction to make the test transfer. Code is shown once, when
// it is made; the table keeps only its hash. String and LogValue hide the code.
type Verification struct {
	PaymentAccountID string
	Code             string
	Amount           int64
	Currency         string
	BankShortName    string
	// AccountMasked is the masked number; the instruction never repeats the whole
	// number.
	AccountMasked string
	ExpiresAt     time.Time
}

func (Verification) String() string   { return "[redacted verification]" }
func (Verification) GoString() string { return "[redacted verification]" }

// LogValue implements slog.LogValuer.
func (v Verification) LogValue() slog.Value {
	return slog.GroupValue(slog.String("payment_account_id", v.PaymentAccountID), slog.Time("expires_at", v.ExpiresAt))
}

// CreateVerification makes a verification code for a version that waits for
// activation and is not verified yet. A new code replaces an earlier one.
func (s *Service) CreateVerification(ctx context.Context, by Actor, id string) (Verification, error) {
	creator, err := parseUUID(by.ID)
	if err != nil {
		return Verification{}, fmt.Errorf("actor id: %w", err)
	}
	code, err := NewVerificationCode()
	if err != nil {
		return Verification{}, err
	}
	var out Verification
	err = s.withAccount(ctx, id, func(tx pgx.Tx, q *db.Queries, row db.PlatformPaymentAccount) error {
		if row.State != StatePendingActivation {
			return refuse(http.StatusConflict, CodeNotPending, "only a version that waits for activation can be verified")
		}
		if row.VerifiedAt.Valid {
			return refuse(http.StatusConflict, CodeAlreadyVerified, "this version is already verified")
		}
		n, err := q.SetPaymentAccountVerification(ctx, db.SetPaymentAccountVerificationParams{
			VerificationCode:      pgtype.Text{String: hashVerificationCode(row.ID, code), Valid: true},
			VerificationAmount:    pgtype.Int8{Int64: VerificationAmount, Valid: true},
			TtlSeconds:            VerificationTTL.Seconds(),
			VerificationCreatedBy: creator,
			ID:                    row.ID,
		})
		if err != nil || n != 1 {
			return mapWriteError("set verification code", err)
		}
		fresh, err := q.GetPaymentAccount(ctx, row.ID)
		if err != nil {
			return fmt.Errorf("reread payment account: %w", err)
		}
		view := FromRow(fresh)
		out = Verification{
			PaymentAccountID: view.ID, Code: code, Amount: VerificationAmount, Currency: view.Currency,
			BankShortName: view.BankShortName, AccountMasked: view.masked(), ExpiresAt: fresh.VerificationExpiresAt.Time,
		}
		return s.record(ctx, tx, entry(by, audit.ActionPaymentAccountVerificationCreated, view, "", false, map[string]any{
			"verification_amount": VerificationAmount,
			"expires_at":          fresh.VerificationExpiresAt.Time.UTC().Format(time.RFC3339),
		}))
	})
	return out, err
}

// ManualConfirmation is the result of ConfirmVerification.
type ManualConfirmation struct {
	Account PaymentAccount
	// SingleAdminAssumed is true when the person who made the code confirmed it
	// because they are the only active system administrator.
	SingleAdminAssumed bool
}

// ConfirmVerification records that a staff member saw the test transfer arrive, for a
// version whose provider sends no webhook. It needs an unexpired code that was not
// used. The confirmer is a system administrator other than the one who made the code,
// unless that one is the only active system administrator; the result says so.
// reference is what the confirmer read on the bank statement.
func (s *Service) ConfirmVerification(ctx context.Context, by Actor, id, reference string) (ManualConfirmation, error) {
	actor, err := parseUUID(by.ID)
	if err != nil {
		return ManualConfirmation{}, fmt.Errorf("actor id: %w", err)
	}
	reference = strings.TrimSpace(reference)
	if n := utf8.RuneCountInString(reference); n == 0 || n > maxReferenceChars || hasControl(reference) {
		return ManualConfirmation{}, invalid("bank_reference must be 1 to 100 characters")
	}
	var out ManualConfirmation
	err = s.withAccount(ctx, id, func(tx pgx.Tx, q *db.Queries, row db.PlatformPaymentAccount) error {
		if row.State != StatePendingActivation {
			return refuse(http.StatusConflict, CodeNotPending, "only a version that waits for activation can be verified")
		}
		if row.VerifiedAt.Valid {
			return refuse(http.StatusConflict, CodeAlreadyVerified, "this version is already verified")
		}
		if !row.VerificationCode.Valid {
			return refuse(http.StatusConflict, CodeNoVerification, "make a verification code first")
		}
		if !time.Now().Before(row.VerificationExpiresAt.Time) {
			return refuse(http.StatusConflict, CodeVerificationExpired, "the verification code has expired; make a new one")
		}
		assumed := false
		if row.VerificationCreatedBy.Valid && row.VerificationCreatedBy == actor {
			admins, err := s.admins(ctx, q)
			if err != nil {
				return fmt.Errorf("list system administrators: %w", err)
			}
			if len(admins) > 1 {
				return refuse(http.StatusForbidden, CodeSecondConfirmer, "a system administrator other than the one who made the code must confirm the transfer")
			}
			assumed = true
		}
		n, err := q.MarkPaymentAccountVerified(ctx, db.MarkPaymentAccountVerifiedParams{
			VerifiedBy:       pgtype.Text{String: ManualProvider + ":" + by.ID, Valid: true},
			ID:               row.ID,
			VerificationCode: row.VerificationCode,
		})
		if err != nil || n != 1 {
			return mapWriteError("mark payment account verified", err)
		}
		fresh, err := q.GetPaymentAccount(ctx, row.ID)
		if err != nil {
			return fmt.Errorf("reread payment account: %w", err)
		}
		out = ManualConfirmation{Account: FromRow(fresh), SingleAdminAssumed: assumed}
		detail := assumptionDetail(assumed)
		detail["provider"] = ManualProvider
		detail["bank_reference"] = reference
		detail["verification_amount"] = row.VerificationAmount.Int64
		return s.record(ctx, tx, entry(by, audit.ActionPaymentAccountVerificationConfirmed, out.Account, "", false, detail))
	})
	return out, err
}

// TestTransferOutcome says what a test transfer did. Reason is set when Confirmed is
// false: not_a_test_transfer, no_match, amount_mismatch or currency_mismatch. It names
// no value.
type TestTransferOutcome struct {
	Confirmed        bool
	PaymentAccountID string
	Reason           string
}

// ConfirmTestTransfer reports whether an incoming transfer verified a version. content
// is the note, amount the sum in the smallest unit of currency, and provider and
// eventID name the provider's transaction. See MatchTestTransfer.
func (s *Service) ConfirmTestTransfer(ctx context.Context, provider, eventID, content string, amount int64, currency string) (bool, error) {
	out, err := s.MatchTestTransfer(ctx, provider, eventID, content, amount, currency)
	return out.Confirmed, err
}

// MatchTestTransfer sets verified_at on the version that the code in the note belongs
// to, when the code is unexpired and unused and the transfer has the test amount in
// the version's currency. A transfer that does not match changes nothing; the caller
// then treats it as any other transfer. It writes no order and no payment notice. The
// audit row names the provider as a system actor. A repeat of the event that verified
// a version confirms it again without writing.
func (s *Service) MatchTestTransfer(ctx context.Context, provider, eventID, content string, amount int64, currency string) (TestTransferOutcome, error) {
	code := ExtractVerificationCode(content)
	if code == "" {
		return TestTransferOutcome{Reason: "not_a_test_transfer"}, nil
	}
	if provider == "" || eventID == "" {
		return TestTransferOutcome{Reason: "no_match"}, nil
	}
	by := provider + ":" + eventID
	q := db.New(s.pool)
	prior, err := q.GetPaymentAccountVerifiedBy(ctx, pgtype.Text{String: by, Valid: true})
	switch {
	case err == nil:
		return TestTransferOutcome{Confirmed: true, PaymentAccountID: prior.ID.String()}, nil
	case !errors.Is(err, pgx.ErrNoRows):
		return TestTransferOutcome{}, fmt.Errorf("read verified payment account: %w", err)
	}
	rows, err := q.ListPaymentAccountsAwaitingTransfer(ctx)
	if err != nil {
		return TestTransferOutcome{}, fmt.Errorf("list payment accounts awaiting a transfer: %w", err)
	}
	var target db.PlatformPaymentAccount
	found := false
	for _, r := range rows {
		if hashEqual(r.VerificationCode.String, hashVerificationCode(r.ID, code)) {
			target, found = r, true
			break
		}
	}
	if !found {
		return TestTransferOutcome{Reason: "no_match"}, nil
	}
	out := TestTransferOutcome{Reason: "no_match"}
	err = s.withAccount(ctx, target.ID.String(), func(tx pgx.Tx, q *db.Queries, row db.PlatformPaymentAccount) error {
		if row.VerifiedAt.Valid && row.VerifiedBy.String == by {
			// A concurrent delivery of the same event won.
			out = TestTransferOutcome{Confirmed: true, PaymentAccountID: row.ID.String()}
			return nil
		}
		if row.State != StatePendingActivation || row.VerifiedAt.Valid || !hashEqual(row.VerificationCode.String, hashVerificationCode(row.ID, code)) {
			return nil
		}
		if amount != row.VerificationAmount.Int64 {
			out.Reason = "amount_mismatch"
			return nil
		}
		if !strings.EqualFold(currency, row.Currency) {
			out.Reason = "currency_mismatch"
			return nil
		}
		n, err := q.MarkPaymentAccountVerified(ctx, db.MarkPaymentAccountVerifiedParams{
			VerifiedBy: pgtype.Text{String: by, Valid: true}, ID: row.ID, VerificationCode: row.VerificationCode,
		})
		if err != nil {
			return mapWriteError("mark payment account verified", err)
		}
		if n != 1 {
			return nil // expired between the read and the write
		}
		fresh, err := q.GetPaymentAccount(ctx, row.ID)
		if err != nil {
			return fmt.Errorf("reread payment account: %w", err)
		}
		e := entry(Actor{}, audit.ActionPaymentAccountVerificationConfirmed, FromRow(fresh), "", false, map[string]any{
			"provider": provider, "event_id": eventID, "verification_amount": amount,
		})
		e.ActorType, e.ActorID, e.ActorLabel = audit.ActorSystem, "", "provider:"+provider
		if err := s.record(ctx, tx, e); err != nil {
			return err
		}
		out = TestTransferOutcome{Confirmed: true, PaymentAccountID: row.ID.String()}
		return nil
	})
	if err != nil {
		return TestTransferOutcome{}, err
	}
	return out, nil
}
