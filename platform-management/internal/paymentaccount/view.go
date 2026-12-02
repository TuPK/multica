package paymentaccount

import (
	"fmt"
	"log/slog"
	"time"

	"github.com/TuPK/multica/platform-management/internal/db"
)

// Account states, as the CHECK constraint on platform_payment_account lists them.
const (
	StatePendingActivation = "pending_activation"
	StateActive            = "active"
	StateRetired           = "retired"
)

// PaymentAccount is what the platform may show and log about an account: the
// bank, the last four characters, the state and who changed it. It carries
// neither the number nor the name, and String and LogValue show the masked
// number, so a struct that is logged whole leaks neither.
type PaymentAccount struct {
	ID            string
	Version       int32
	State         string
	Currency      string
	BankBIN       string
	BankShortName string
	KeyID         int32
	Last4         string
	Fingerprint   string
	CreatedBy     string
	ActivatedBy   string
	ApprovedBy    string
	CreatedAt     time.Time
	ActivatedAt   *time.Time
	ApprovedAt    *time.Time
	RetiredAt     *time.Time
	ChangeReason  string
	// VerifiedAt is when a test transfer or a second confirmation verified the
	// version; VerifiedBy is "<provider>:<event id>" or "manual:<staff id>".
	VerifiedAt *time.Time
	VerifiedBy string
	// VerificationExpiresAt is set while a verification code is waiting for its
	// transfer. It never holds the code.
	VerificationExpiresAt *time.Time
	// SingleAdminAssumed is true when the creator approved their own version as
	// the only active system administrator.
	SingleAdminAssumed bool
}

// FromRow copies the non-sensitive columns of row.
func FromRow(row db.PlatformPaymentAccount) PaymentAccount {
	a := PaymentAccount{
		ID:            row.ID.String(),
		Version:       row.Version,
		State:         row.State,
		Currency:      row.Currency,
		BankBIN:       row.BankBin,
		BankShortName: row.BankShortName,
		KeyID:         row.KeyID,
		Last4:         row.AccountLast4,
		Fingerprint:   row.Fingerprint,
		CreatedBy:     row.CreatedBy.String(),
		CreatedAt:     row.CreatedAt.Time,
		ChangeReason:  row.ChangeReason,

		SingleAdminAssumed: row.SingleAdminAssumed,
	}
	if row.ApprovedBy.Valid {
		a.ApprovedBy = row.ApprovedBy.String()
	}
	if row.ApprovedAt.Valid {
		t := row.ApprovedAt.Time
		a.ApprovedAt = &t
	}
	if row.VerifiedAt.Valid {
		t := row.VerifiedAt.Time
		a.VerifiedAt = &t
		a.VerifiedBy = row.VerifiedBy.String
	}
	if row.VerificationCode.Valid && row.VerificationExpiresAt.Valid {
		t := row.VerificationExpiresAt.Time
		a.VerificationExpiresAt = &t
	}
	if row.ActivatedBy.Valid {
		a.ActivatedBy = row.ActivatedBy.String()
	}
	if row.ActivatedAt.Valid {
		t := row.ActivatedAt.Time
		a.ActivatedAt = &t
	}
	if row.RetiredAt.Valid {
		t := row.RetiredAt.Time
		a.RetiredAt = &t
	}
	return a
}

// masked is the account number as shown to people: four stars and the last four
// characters, or four stars alone when there are none.
func (a PaymentAccount) masked() string {
	if a.Last4 == "" {
		return maskStars
	}
	return maskStars + a.Last4
}

// String is "<bank> ****<last4>", for example "Fakebank ****0067".
func (a PaymentAccount) String() string {
	return a.BankShortName + " " + a.masked()
}

// GoString keeps %#v from printing more than String does.
func (a PaymentAccount) GoString() string {
	return fmt.Sprintf("paymentaccount.PaymentAccount{%s v%d %s}", a.String(), a.Version, a.State)
}

// LogValue implements slog.LogValuer.
func (a PaymentAccount) LogValue() slog.Value {
	return slog.GroupValue(
		slog.String("id", a.ID),
		slog.Int("version", int(a.Version)),
		slog.String("state", a.State),
		slog.String("currency", a.Currency),
		slog.String("bank", a.BankShortName),
		slog.String("account", a.masked()),
		slog.String("fingerprint", a.Fingerprint),
	)
}
