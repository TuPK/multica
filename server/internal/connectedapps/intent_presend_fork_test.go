package connectedapps

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5/pgtype"
)

func TestExecuteIntentMissingAccountWasNotSent(t *testing.T) {
	s := &Service{}
	_, err := s.ExecuteIntent(context.Background(), pgtype.UUID{}, pgtype.UUID{}, "gmail", CanonicalCall{Tool: "GMAIL_SEND_EMAIL"})
	if !errors.Is(err, ErrIntentNotSent) || !errors.Is(err, ErrAccountMissing) {
		t.Fatalf("error = %v, want a pre-send missing account error", err)
	}
}
