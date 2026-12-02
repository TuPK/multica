package paymentaccount

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/TuPK/multica/platform-management/audit"
	"github.com/TuPK/multica/platform-management/internal/db"
	"github.com/TuPK/multica/platform-management/internal/money"
)

// Events of a Change, the suffix of the audit action payment_account.<event>.
const (
	EventCreated   = "created"
	EventApproved  = "approved"
	EventActivated = "activated"
	EventRetired   = "retired"
)

// SingleAdminAssumption labels an approval that the rule of a second system
// administrator did not cover because the creator was the only active one. It is
// written to the audit detail and to the notice, so the relaxed rule is visible.
const (
	SingleAdminAssumption      = "single_admin"
	SingleAdminAssumptionLabel = "giả định: một quản trị viên"
)

// Error codes of the payment account routes.
const (
	CodeInvalid        = "invalid_payment_account"
	CodeNotConfigured  = "payment_key_not_configured"
	CodeNotPending     = "not_pending_activation"
	CodeNotRetirable   = "not_retirable"
	CodeAlreadyOK      = "already_approved"
	CodeApprovalNeeded = "approval_required"
	CodeSecondApprover = "second_approver_required"
	CodeStaleVersion   = "stale_version"
	CodeUnreadable     = "account_unreadable"
	CodeConflict       = "conflict"
)

// ErrNotFound is returned for an id that names no account.
var ErrNotFound = errors.New("paymentaccount: not found")

// Error is a refusal with an HTTP status and a stable code. Its message names no
// value of an account.
type Error struct {
	Status  int
	Code    string
	Message string
}

func (e *Error) Error() string { return e.Code + ": " + e.Message }

func refuse(status int, code, msg string) *Error {
	return &Error{Status: status, Code: code, Message: msg}
}

func invalid(msg string) *Error { return refuse(http.StatusBadRequest, CodeInvalid, msg) }

// Actor is the system administrator who makes a change, for the audit row.
type Actor struct {
	ID    string
	Label string
	// Origin is where the request came from; it fills the ip, user agent and request id of
	// the audit row. It may be zero.
	Origin audit.Origin
}

// NewAccount is the input of a new version. It holds the whole number and the
// name, so printing or logging it shows no value.
type NewAccount struct {
	BankBIN       string
	BankShortName string
	AccountNumber string
	AccountName   string
	Currency      string
	ChangeReason  string
}

func (NewAccount) String() string   { return redacted }
func (NewAccount) GoString() string { return redacted }

// LogValue implements slog.LogValuer.
func (NewAccount) LogValue() slog.Value { return slog.StringValue(redacted) }

const (
	maxBankNameChars = 50
	maxAccountName   = 100
	maxReasonChars   = 1000
)

var (
	binPattern    = regexp.MustCompile(`^[0-9]{6,8}$`)
	numberPattern = regexp.MustCompile(`^[0-9A-Za-z]{6,30}$`)
)

// CheckNew trims and checks the input of a new version. The messages name the
// field and never the value.
func CheckNew(in NewAccount) (NewAccount, *Error) {
	in.BankBIN = strings.TrimSpace(in.BankBIN)
	in.BankShortName = strings.TrimSpace(in.BankShortName)
	in.AccountNumber = strings.TrimSpace(in.AccountNumber)
	in.AccountName = strings.TrimSpace(in.AccountName)
	in.Currency = strings.ToLower(strings.TrimSpace(in.Currency))
	in.ChangeReason = strings.TrimSpace(in.ChangeReason)

	if !binPattern.MatchString(in.BankBIN) {
		return NewAccount{}, invalid("bank_bin must be 6 to 8 digits")
	}
	if n := utf8.RuneCountInString(in.BankShortName); n == 0 || n > maxBankNameChars || hasControl(in.BankShortName) {
		return NewAccount{}, invalid("bank_short_name must be 1 to 50 characters")
	}
	if !numberPattern.MatchString(in.AccountNumber) {
		return NewAccount{}, invalid("account_number must be 6 to 30 letters or digits")
	}
	if n := utf8.RuneCountInString(in.AccountName); n == 0 || n > maxAccountName || hasControl(in.AccountName) {
		return NewAccount{}, invalid("account_name must be 1 to 100 characters")
	}
	if _, err := money.Exponent(in.Currency); err != nil {
		return NewAccount{}, invalid("currency is not a currency the platform sells in")
	}
	if n := utf8.RuneCountInString(in.ChangeReason); n == 0 || n > maxReasonChars || hasControl(in.ChangeReason) {
		return NewAccount{}, refuse(http.StatusBadRequest, "reason_required", "change_reason must be 1 to 1000 characters")
	}
	// The reason is stored and listed in the clear, so it must not carry the number.
	if strings.Contains(in.ChangeReason, in.AccountNumber) {
		return NewAccount{}, refuse(http.StatusBadRequest, "reason_has_account", "change_reason must not contain the account number")
	}
	return in, nil
}

func hasControl(s string) bool {
	for _, r := range s {
		if unicode.IsControl(r) && r != '\n' && r != '\t' {
			return true
		}
	}
	return false
}

// Change is the result of one write: the version it is about and what the console
// and the notice to the administrators need to say.
type Change struct {
	// Event is one of the Event constants.
	Event   string
	Account PaymentAccount
	// Retired is the version that an activation replaced, nil when there was none.
	Retired *PaymentAccount
	// ActiveBeforeLast4 and ActiveAfterLast4 are the last four characters of the
	// account that received transfers before and after the change; "" for none.
	ActiveBeforeLast4 string
	ActiveAfterLast4  string
	// PendingOrders counts the pending orders whose instructions came from the
	// account that an activation or a retirement took out of use.
	PendingOrders int64
	// SingleAdminAssumed is true when the creator approved or activated their own
	// version because they were the only active system administrator.
	SingleAdminAssumed bool
}

// Notice is what the mail to the administrators states. It holds no number and no
// account name.
type Notice struct {
	Event              string
	Version            int32
	Currency           string
	BankShortName      string
	Last4              string
	ActiveBeforeLast4  string
	ActiveAfterLast4   string
	PendingOrders      int64
	SingleAdminAssumed bool
	// ActorLabel is the email of the administrator who made the change.
	ActorLabel string
}

// Notice returns the mail content of the change made by actorLabel.
func (c Change) Notice(actorLabel string) Notice {
	return Notice{
		Event: c.Event, Version: c.Account.Version, Currency: c.Account.Currency,
		BankShortName: c.Account.BankShortName, Last4: c.Account.Last4,
		ActiveBeforeLast4: c.ActiveBeforeLast4, ActiveAfterLast4: c.ActiveAfterLast4,
		PendingOrders: c.PendingOrders, SingleAdminAssumed: c.SingleAdminAssumed,
		ActorLabel: actorLabel,
	}
}

// Beginner opens a transaction; *pgxpool.Pool is one.
type Beginner interface {
	Begin(ctx context.Context) (pgx.Tx, error)
}

// Pool is what the Service needs: transactions and reads; *pgxpool.Pool is one.
type Pool interface {
	Beginner
	db.DBTX
}

// Service writes the versions of the receiving accounts and the audit rows that
// record each change, in one transaction per change.
type Service struct {
	pool Pool
	// cipher is nil when PLATFORM_PAYMENT_CONFIG_KEY is not set. Creating and
	// activating need it; listing, approving and retiring do not.
	cipher *Cipher

	// admins lists the active system administrators; the tests replace it.
	admins func(ctx context.Context, q *db.Queries) ([]db.ListActiveSystemAdminsRow, error)
	// record writes an audit entry in the transaction; the tests replace it to fail.
	record func(ctx context.Context, tx pgx.Tx, e audit.Entry) error
}

// NewService returns a Service. cipher may be nil.
func NewService(pool Pool, cipher *Cipher) *Service {
	return &Service{
		pool: pool, cipher: cipher,
		admins: func(ctx context.Context, q *db.Queries) ([]db.ListActiveSystemAdminsRow, error) {
			return q.ListActiveSystemAdmins(ctx)
		},
		record: func(ctx context.Context, tx pgx.Tx, e audit.Entry) error {
			return audit.Record(ctx, txWriter{tx: tx}, e)
		},
	}
}

// List returns every version, newest first, as the masked view.
func (s *Service) List(ctx context.Context) ([]PaymentAccount, error) {
	rows, err := db.New(s.pool).ListPaymentAccounts(ctx)
	if err != nil {
		return nil, fmt.Errorf("list payment accounts: %w", err)
	}
	out := make([]PaymentAccount, len(rows))
	for i, r := range rows {
		out[i] = FromRow(r)
	}
	return out, nil
}

// AdminEmails returns the email of every active system administrator, who all
// receive the notice of a change.
func (s *Service) AdminEmails(ctx context.Context) ([]string, error) {
	admins, err := s.admins(ctx, db.New(s.pool))
	if err != nil {
		return nil, fmt.Errorf("list system administrators: %w", err)
	}
	out := make([]string, len(admins))
	for i, a := range admins {
		out[i] = a.Email
	}
	return out, nil
}

// Create stores a new version in pending_activation. The version number is one
// more than the highest of the currency.
func (s *Service) Create(ctx context.Context, by Actor, in NewAccount) (Change, error) {
	if s.cipher == nil {
		return Change{}, errNotConfigured()
	}
	in, e := CheckNew(in)
	if e != nil {
		return Change{}, e
	}
	creator, err := parseUUID(by.ID)
	if err != nil {
		return Change{}, fmt.Errorf("actor id: %w", err)
	}
	var out Change
	err = s.inTx(ctx, func(tx pgx.Tx) error {
		q := db.New(tx)
		if err := q.LockPaymentAccountCurrency(ctx, in.Currency); err != nil {
			return fmt.Errorf("lock currency: %w", err)
		}
		version, err := q.NextPaymentAccountVersion(ctx, in.Currency)
		if err != nil {
			return fmt.Errorf("next version: %w", err)
		}
		id, err := newUUID()
		if err != nil {
			return err
		}
		sealed, err := s.cipher.Seal(id, version, in.AccountNumber, in.AccountName)
		if err != nil {
			return fmt.Errorf("seal account: %w", err)
		}
		row, err := q.InsertPaymentAccount(ctx, db.InsertPaymentAccountParams{
			ID: id, Version: version, Currency: in.Currency, BankBin: in.BankBIN, BankShortName: in.BankShortName,
			AccountNumberSealed: sealed.AccountNumberSealed, AccountNameSealed: sealed.AccountNameSealed,
			KeyID: sealed.KeyID, AccountLast4: sealed.AccountLast4, Fingerprint: sealed.Fingerprint,
			CreatedBy: creator, ChangeReason: in.ChangeReason,
		})
		if err != nil {
			return mapWriteError("insert payment account", err)
		}
		active, hasActive, err := activeOf(ctx, q, in.Currency)
		if err != nil {
			return err
		}
		out = Change{Event: EventCreated, Account: FromRow(row), ActiveBeforeLast4: active.AccountLast4, ActiveAfterLast4: active.AccountLast4}
		return s.record(ctx, tx, entry(by, audit.ActionPaymentAccountCreated, out.Account, active.Fingerprint, hasActive, nil))
	})
	return out, err
}

// Approve records the second administrator's approval of a version that waits for
// activation. The creator approves their own version only when they are the only
// active system administrator, and the approval is then labelled as an assumption.
func (s *Service) Approve(ctx context.Context, by Actor, id string) (Change, error) {
	actorID, err := parseUUID(by.ID)
	if err != nil {
		return Change{}, fmt.Errorf("actor id: %w", err)
	}
	var out Change
	err = s.withAccount(ctx, id, func(tx pgx.Tx, q *db.Queries, row db.PlatformPaymentAccount) error {
		if row.State != StatePendingActivation {
			return refuse(http.StatusConflict, CodeNotPending, "only a version that waits for activation can be approved")
		}
		if row.ApprovedAt.Valid {
			return refuse(http.StatusConflict, CodeAlreadyOK, "this version is already approved")
		}
		assumed, err := s.checkApprover(ctx, q, actorID, row)
		if err != nil {
			return err
		}
		if err := approve(ctx, q, row.ID, actorID, assumed); err != nil {
			return err
		}
		row, err = q.GetPaymentAccount(ctx, row.ID)
		if err != nil {
			return fmt.Errorf("reread payment account: %w", err)
		}
		active, hasActive, err := activeOf(ctx, q, row.Currency)
		if err != nil {
			return err
		}
		out = Change{
			Event: EventApproved, Account: FromRow(row), SingleAdminAssumed: assumed,
			ActiveBeforeLast4: active.AccountLast4, ActiveAfterLast4: active.AccountLast4,
		}
		return s.record(ctx, tx, entry(by, audit.ActionPaymentAccountApproved, out.Account, active.Fingerprint, hasActive, assumptionDetail(assumed)))
	})
	return out, err
}

// Activate makes an approved version the one account of its currency that receives
// transfers. In one transaction it retires the active version, activates this one
// and writes the audit rows; any failure leaves the previous active version in use.
// Orders that already point at the retired version keep it. The Change counts the
// pending orders that did.
func (s *Service) Activate(ctx context.Context, by Actor, id string) (Change, error) {
	if s.cipher == nil {
		return Change{}, errNotConfigured()
	}
	actorID, err := parseUUID(by.ID)
	if err != nil {
		return Change{}, fmt.Errorf("actor id: %w", err)
	}
	var out Change
	err = s.withAccount(ctx, id, func(tx pgx.Tx, q *db.Queries, row db.PlatformPaymentAccount) error {
		if row.State != StatePendingActivation {
			return refuse(http.StatusConflict, CodeNotPending, "only a version that waits for activation can be activated")
		}
		if !row.VerifiedAt.Valid {
			return refuse(http.StatusConflict, CodeVerificationRequired, "a matching test transfer must verify this version before it is activated")
		}
		assumed := row.SingleAdminAssumed
		if !row.ApprovedAt.Valid {
			// An unapproved version activates only when the creator is the only
			// active system administrator: that activation is the approval.
			if row.CreatedBy != actorID {
				return refuse(http.StatusConflict, CodeApprovalNeeded, "a second system administrator must approve this version before it is activated")
			}
			a, err := s.checkApprover(ctx, q, actorID, row)
			if err != nil {
				return err
			}
			if err := approve(ctx, q, row.ID, actorID, a); err != nil {
				return err
			}
			assumed = a
		}
		if _, err := s.cipher.Open(row); err != nil {
			return refuse(http.StatusConflict, CodeUnreadable, "this version cannot be opened with the configured key")
		}
		old, hadOld, err := activeOf(ctx, q, row.Currency)
		if err != nil {
			return err
		}
		if hadOld && old.Version >= row.Version {
			return refuse(http.StatusConflict, CodeStaleVersion, "a newer version of this currency is already active")
		}
		if hadOld {
			if n, err := q.RetirePaymentAccount(ctx, old.ID); err != nil || n != 1 {
				return mapWriteError("retire active payment account", err)
			}
		}
		if n, err := q.ActivatePaymentAccount(ctx, db.ActivatePaymentAccountParams{ID: row.ID, ActivatedBy: actorID}); err != nil || n != 1 {
			return mapWriteError("activate payment account", err)
		}
		var pending int64
		if hadOld {
			if pending, err = q.CountPendingOrdersOnPaymentAccount(ctx, old.ID); err != nil {
				return fmt.Errorf("count pending orders: %w", err)
			}
		}
		fresh, err := q.GetPaymentAccount(ctx, row.ID)
		if err != nil {
			return fmt.Errorf("reread payment account: %w", err)
		}
		out = Change{
			Event: EventActivated, Account: FromRow(fresh), PendingOrders: pending, SingleAdminAssumed: assumed,
			ActiveBeforeLast4: old.AccountLast4, ActiveAfterLast4: fresh.AccountLast4,
		}
		detail := assumptionDetail(assumed)
		detail["pending_orders_affected"] = pending
		if hadOld {
			retired, err := q.GetPaymentAccount(ctx, old.ID)
			if err != nil {
				return fmt.Errorf("reread retired payment account: %w", err)
			}
			r := FromRow(retired)
			out.Retired = &r
			detail["retired_payment_account_id"] = r.ID
			detail["retired_version"] = r.Version
		}
		if err := s.record(ctx, tx, entry(by, audit.ActionPaymentAccountActivated, out.Account, old.Fingerprint, hadOld, detail)); err != nil {
			return err
		}
		if hadOld {
			return s.record(ctx, tx, entry(by, audit.ActionPaymentAccountRetired, *out.Retired, old.Fingerprint, true, map[string]any{"superseded_by_version": out.Account.Version}))
		}
		return nil
	})
	return out, err
}

// Retire takes a version that waits for activation or is active out of use. The row
// stays, in state retired. The Change counts the pending orders that point at an
// active version that was retired.
func (s *Service) Retire(ctx context.Context, by Actor, id string) (Change, error) {
	var out Change
	err := s.withAccount(ctx, id, func(tx pgx.Tx, q *db.Queries, row db.PlatformPaymentAccount) error {
		active, hasActive, err := activeOf(ctx, q, row.Currency)
		if err != nil {
			return err
		}
		var pending int64
		after := active.AccountLast4
		switch row.State {
		case StatePendingActivation:
			if n, err := q.RetirePendingPaymentAccount(ctx, row.ID); err != nil || n != 1 {
				return mapWriteError("retire pending payment account", err)
			}
		case StateActive:
			if n, err := q.RetirePaymentAccount(ctx, row.ID); err != nil || n != 1 {
				return mapWriteError("retire active payment account", err)
			}
			after = ""
			if pending, err = q.CountPendingOrdersOnPaymentAccount(ctx, row.ID); err != nil {
				return fmt.Errorf("count pending orders: %w", err)
			}
		default:
			return refuse(http.StatusConflict, CodeNotRetirable, "only a version that waits for activation or is active can be retired")
		}
		fresh, err := q.GetPaymentAccount(ctx, row.ID)
		if err != nil {
			return fmt.Errorf("reread payment account: %w", err)
		}
		out = Change{
			Event: EventRetired, Account: FromRow(fresh), PendingOrders: pending,
			ActiveBeforeLast4: active.AccountLast4, ActiveAfterLast4: after,
		}
		detail := map[string]any{"pending_orders_affected": pending}
		return s.record(ctx, tx, entry(by, audit.ActionPaymentAccountRetired, out.Account, active.Fingerprint, hasActive, detail))
	})
	return out, err
}

// checkApprover applies the second-approver rule: someone other than the creator
// approves; the creator approves their own version only as the only active system
// administrator, and that is reported as an assumption.
func (s *Service) checkApprover(ctx context.Context, q *db.Queries, actor pgtype.UUID, row db.PlatformPaymentAccount) (assumed bool, _ error) {
	if actor != row.CreatedBy {
		return false, nil
	}
	admins, err := s.admins(ctx, q)
	if err != nil {
		return false, fmt.Errorf("list system administrators: %w", err)
	}
	if len(admins) <= 1 {
		return true, nil
	}
	return false, refuse(http.StatusForbidden, CodeSecondApprover, "a system administrator other than the creator must approve this version")
}

func approve(ctx context.Context, q *db.Queries, id, by pgtype.UUID, assumed bool) error {
	n, err := q.ApprovePaymentAccount(ctx, db.ApprovePaymentAccountParams{ID: id, ApprovedBy: by, SingleAdminAssumed: assumed})
	if err != nil || n != 1 {
		return mapWriteError("approve payment account", err)
	}
	return nil
}

// withAccount runs fn in a transaction with the currency lock taken and the row
// locked, so changes of one currency run one after another.
func (s *Service) withAccount(ctx context.Context, id string, fn func(tx pgx.Tx, q *db.Queries, row db.PlatformPaymentAccount) error) error {
	uid, err := parseUUID(id)
	if err != nil {
		return ErrNotFound
	}
	return s.inTx(ctx, func(tx pgx.Tx) error {
		q := db.New(tx)
		row, err := q.GetPaymentAccount(ctx, uid)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("read payment account: %w", err)
		}
		if err := q.LockPaymentAccountCurrency(ctx, row.Currency); err != nil {
			return fmt.Errorf("lock currency: %w", err)
		}
		// Read again under the lock: the row may have changed while this call waited.
		row, err = q.GetPaymentAccountForUpdate(ctx, uid)
		if err != nil {
			return fmt.Errorf("lock payment account: %w", err)
		}
		return fn(tx, q, row)
	})
}

func (s *Service) inTx(ctx context.Context, fn func(pgx.Tx) error) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := fn(tx); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit: %w", err)
	}
	return nil
}

func activeOf(ctx context.Context, q *db.Queries, currency string) (db.PlatformPaymentAccount, bool, error) {
	row, err := q.GetActivePaymentAccount(ctx, currency)
	if errors.Is(err, pgx.ErrNoRows) {
		return db.PlatformPaymentAccount{}, false, nil
	}
	if err != nil {
		return db.PlatformPaymentAccount{}, false, fmt.Errorf("read active payment account: %w", err)
	}
	return row, true, nil
}

// mapWriteError turns a lost race into a 409 and keeps any other error as it is.
// A statement that matched no row (err is nil) lost a race: the row changed state
// after it was read.
func mapWriteError(op string, err error) error {
	var pg *pgconn.PgError
	switch {
	case err == nil:
		return refuse(http.StatusConflict, CodeConflict, "the version changed while this request ran; read it again")
	case errors.As(err, &pg) && pg.Code == "23505":
		return refuse(http.StatusConflict, CodeConflict, "another version of this currency is already active")
	default:
		return fmt.Errorf("%s: %w", op, err)
	}
}

func errNotConfigured() *Error {
	return refuse(http.StatusServiceUnavailable, CodeNotConfigured, EnvKey+" is not set")
}

func assumptionDetail(assumed bool) map[string]any {
	d := map[string]any{}
	if assumed {
		d["assumption"] = SingleAdminAssumption
		d["assumption_label"] = SingleAdminAssumptionLabel
	}
	return d
}

// entry builds the audit entry of a change. The detail holds ids, the version, the
// state, the currency, the bank code, the last four characters and the fingerprints
// of the account in use before the change and of this version; never the number or
// the name.
func entry(by Actor, action string, a PaymentAccount, oldFingerprint string, hasOld bool, extra map[string]any) audit.Entry {
	detail := map[string]any{
		"payment_account_id": a.ID,
		"version":            a.Version,
		"state":              a.State,
		"currency":           a.Currency,
		"bank_bin":           a.BankBIN,
		"account_last4":      a.Last4,
		"fingerprint_old":    "",
		"fingerprint_new":    a.Fingerprint,
	}
	if hasOld {
		detail["fingerprint_old"] = oldFingerprint
	}
	for k, v := range extra {
		detail[k] = v
	}
	return by.Origin.Apply(audit.Entry{
		ActorType: audit.ActorStaff, ActorID: by.ID, ActorLabel: by.Label,
		Action: action, TargetType: "payment_account", TargetID: a.ID, TargetLabel: a.String(),
		Detail: detail,
	})
}

func parseUUID(s string) (pgtype.UUID, error) {
	var u pgtype.UUID
	if err := u.Scan(s); err != nil || !u.Valid {
		return pgtype.UUID{}, errors.New("invalid uuid")
	}
	return u, nil
}

// newUUID returns a random version 4 UUID.
func newUUID() (pgtype.UUID, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return pgtype.UUID{}, fmt.Errorf("random id: %w", err)
	}
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return pgtype.UUID{Bytes: b, Valid: true}, nil
}

// txWriter is the audit writer of a transaction.
type txWriter struct{ tx pgx.Tx }

// InsertAuditEvent implements audit.Writer inside the transaction.
func (w txWriter) InsertAuditEvent(ctx context.Context, e audit.Entry) error {
	actor := pgtype.Text{String: e.ActorID, Valid: e.ActorID != ""}
	raw, err := json.Marshal(e.Detail)
	if err != nil {
		return err
	}
	return db.New(w.tx).InsertAuditEvent(ctx, db.InsertAuditEventParams{
		ActorType: e.ActorType, ActorID: actor, ActorLabel: e.ActorLabel, Action: e.Action,
		TargetType: e.TargetType, TargetID: e.TargetID, TargetLabel: e.TargetLabel,
		Detail: raw, Ip: e.IP, UserAgent: e.UserAgent, RequestID: e.RequestID, TenantID: pgtype.UUID{},
	})
}
