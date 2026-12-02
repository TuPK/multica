package paymentaccount

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/TuPK/multica/platform-management/internal/db"
)

// Sampler reads the rows that CheckKey needs. *db.Queries satisfies it.
type Sampler interface {
	CountPaymentAccounts(ctx context.Context) (int64, error)
	SamplePaymentAccount(ctx context.Context) (db.PlatformPaymentAccount, error)
}

// CheckKey is the start check. With no row in the table there is nothing to
// open, so it passes whether or not key is set. With rows, key must be set and
// must open the newest row. The errors name EnvKey, never the key or a value.
func CheckKey(ctx context.Context, key []byte, s Sampler) error {
	n, err := s.CountPaymentAccounts(ctx)
	if err != nil {
		return fmt.Errorf("check %s against platform_payment_account: %w", EnvKey, err)
	}
	if n == 0 {
		return nil
	}
	if len(key) == 0 {
		return fmt.Errorf("%s is required: platform_payment_account has rows that only it opens", EnvKey)
	}
	c, err := NewCipher(key, CurrentKeyID)
	if err != nil {
		return fmt.Errorf("%s is not a usable key", EnvKey)
	}
	row, err := s.SamplePaymentAccount(ctx)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("check %s against platform_payment_account: %w", EnvKey, err)
	}
	if _, err := c.Open(row); err != nil {
		return fmt.Errorf("%s does not open the payment account stored in platform_payment_account", EnvKey)
	}
	return nil
}
