package paymentaccount

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/TuPK/multica/platform-management/audit"
	"github.com/TuPK/multica/platform-management/internal/db"
)

// maxVerifyChars bounds the number to compare; a longer value cannot be a number
// that was stored, and the limit keeps the fingerprint work small.
const maxVerifyChars = 64

// Verify reports whether number is the account number of the version with this id,
// by comparing fingerprints. It never returns or logs the stored number, and the
// audit row holds only the id, the version and the result. The version may be in
// any state.
func (s *Service) Verify(ctx context.Context, by Actor, id, number string) (match bool, _ error) {
	if s.cipher == nil {
		return false, errNotConfigured()
	}
	number = strings.TrimSpace(number)
	if number == "" || len([]rune(number)) > maxVerifyChars {
		return false, invalid("account_number must be 1 to 64 characters")
	}
	uid, err := parseUUID(id)
	if err != nil {
		return false, ErrNotFound
	}
	err = s.inTx(ctx, func(tx pgx.Tx) error {
		row, err := db.New(tx).GetPaymentAccount(ctx, uid)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("read payment account: %w", err)
		}
		match = s.cipher.fingerprintEqual(number, row.Fingerprint)
		return s.record(ctx, tx, by.Origin.Apply(audit.Entry{
			ActorType: audit.ActorStaff, ActorID: by.ID, ActorLabel: by.Label,
			Action: audit.ActionPaymentAccountVerified, TargetType: "payment_account", TargetID: row.ID.String(),
			Detail: map[string]any{"payment_account_id": row.ID.String(), "version": row.Version, "match": match},
		}))
	})
	if err != nil {
		return false, err
	}
	return match, nil
}
