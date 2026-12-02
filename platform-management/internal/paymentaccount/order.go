package paymentaccount

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/TuPK/multica/platform-management/internal/db"
)

// OrderAccount is an opened account that an order's transfer instructions come
// from. It holds the whole number and the name, so printing or logging it shows
// no value.
type OrderAccount struct {
	PaymentAccountID string
	Version          int32
	BankBIN          string
	BankShortName    string
	AccountName      string
	AccountNumber    string
}

func (OrderAccount) String() string   { return redacted }
func (OrderAccount) GoString() string { return redacted }

// LogValue implements slog.LogValuer.
func (OrderAccount) LogValue() slog.Value { return slog.StringValue(redacted) }

// OrderAccounts is the result of Reader.ForOrders.
type OrderAccounts struct {
	// Found maps an order id to its account.
	Found map[string]OrderAccount
	// Unreadable lists the orders whose linked version does not open with the
	// configured key. They have no entry in Found.
	Unreadable []string
}

// Reader opens the account each order is linked to.
type Reader struct {
	q      db.DBTX
	cipher *Cipher
}

// NewReader returns a Reader over q. cipher may be nil, and then no linked
// version opens.
func NewReader(q db.DBTX, cipher *Cipher) *Reader { return &Reader{q: q, cipher: cipher} }

// ForOrders reads, for each order that has a link row, the exact version the row
// names, whatever state that version is in now, and opens it. An order with no
// link row has no entry anywhere. The error names no value.
func (r *Reader) ForOrders(ctx context.Context, orderIDs []string) (OrderAccounts, error) {
	out := OrderAccounts{Found: map[string]OrderAccount{}}
	ids := make([]pgtype.UUID, 0, len(orderIDs))
	for _, s := range orderIDs {
		id, err := parseUUID(s)
		if err != nil {
			return OrderAccounts{}, fmt.Errorf("order id: %w", err)
		}
		ids = append(ids, id)
	}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := db.New(r.q).ListPaymentAccountsOfOrders(ctx, ids)
	if err != nil {
		return OrderAccounts{}, fmt.Errorf("read the payment accounts of orders: %w", err)
	}
	for _, row := range rows {
		orderID := row.OrderID.String()
		if r.cipher == nil {
			out.Unreadable = append(out.Unreadable, orderID)
			continue
		}
		p, err := r.cipher.Open(row.PlatformPaymentAccount)
		if err != nil {
			out.Unreadable = append(out.Unreadable, orderID)
			continue
		}
		a := row.PlatformPaymentAccount
		out.Found[orderID] = OrderAccount{
			PaymentAccountID: a.ID.String(), Version: a.Version, BankBIN: a.BankBin, BankShortName: a.BankShortName,
			AccountName: p.AccountName, AccountNumber: p.AccountNumber,
		}
	}
	return out, nil
}
