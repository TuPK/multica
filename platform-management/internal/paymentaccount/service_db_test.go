package paymentaccount

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/TuPK/multica/platform-management/audit"
	"github.com/TuPK/multica/platform-management/internal/db"
	"github.com/TuPK/multica/platform-management/internal/testdb"
)

// DB-backed: skipped unless PLATFORM_TEST_DATABASE_URL names a database ending in
// _test, as testdb.Open requires. Only vnd is a currency the platform sells in, so
// these tests use it and need the table to hold no active vnd row of anyone else.
// Every row a test writes has a change_reason that starts with svcReasonPrefix and is
// removed with its audit rows and orders when the test ends.

const (
	svcReasonPrefix = "svc-test: "
	svcCurrency     = "vnd"
)

var (
	actorA = Actor{ID: "aaaaaaaa-0000-0000-0000-00000000000a", Label: "a@example.test"}
	actorB = Actor{ID: "aaaaaaaa-0000-0000-0000-00000000000b", Label: "b@example.test"}
)

type svcFixture struct {
	t      *testing.T
	pool   *pgxpool.Pool
	svc    *Service
	cipher *Cipher
	admins []db.ListActiveSystemAdminsRow
	orders []string
}

func newSvcFixture(t *testing.T) *svcFixture {
	t.Helper()
	pool := testdb.Open(t)
	var foreign int
	if err := pool.QueryRow(context.Background(),
		`SELECT count(*) FROM platform_payment_account WHERE currency = $1 AND change_reason NOT LIKE $2`,
		svcCurrency, svcReasonPrefix+"%").Scan(&foreign); err != nil {
		t.Fatal(err)
	}
	if foreign > 0 {
		t.Skip("the test database holds vnd payment accounts that this test did not write")
	}
	f := &svcFixture{t: t, pool: pool, cipher: newCipher(t, sampleKey, CurrentKeyID)}
	f.svc = NewService(pool, f.cipher)
	f.setAdmins(actorA, actorB)
	f.clean()
	t.Cleanup(f.clean)
	return f
}

// setAdmins sets who counts as an active system administrator.
func (f *svcFixture) setAdmins(who ...Actor) {
	f.admins = nil
	for _, a := range who {
		var id pgtype.UUID
		if err := id.Scan(a.ID); err != nil {
			f.t.Fatal(err)
		}
		f.admins = append(f.admins, db.ListActiveSystemAdminsRow{UserID: id, Email: a.Label})
	}
	f.svc.admins = func(context.Context, *db.Queries) ([]db.ListActiveSystemAdminsRow, error) { return f.admins, nil }
}

func (f *svcFixture) clean() {
	ctx := context.Background()
	for _, q := range []string{
		`DELETE FROM billing_order_payment_account WHERE payment_account_id IN (SELECT id FROM platform_payment_account WHERE change_reason LIKE $1)`,
		`DELETE FROM audit_event WHERE target_type = 'payment_account' AND target_id IN (SELECT id::text FROM platform_payment_account WHERE change_reason LIKE $1)`,
		`DELETE FROM platform_payment_account WHERE change_reason LIKE $1`,
	} {
		if _, err := f.pool.Exec(ctx, q, svcReasonPrefix+"%"); err != nil {
			f.t.Fatalf("clean: %v", err)
		}
	}
	for _, o := range f.orders {
		f.pool.Exec(ctx, `DELETE FROM billing_order WHERE id = $1`, o)
	}
	f.orders = nil
}

func (f *svcFixture) create(by Actor, number string) Change {
	f.t.Helper()
	c, err := f.svc.Create(context.Background(), by, NewAccount{
		BankBIN: "970400", BankShortName: sampleBank, AccountNumber: number, AccountName: sampleName,
		Currency: svcCurrency, ChangeReason: svcReasonPrefix + "new account",
	})
	if err != nil {
		f.t.Fatalf("create: %v", err)
	}
	return c
}

// verify makes a verification code for the version and has the other administrator
// confirm the test transfer by hand, so the version may be activated.
func (f *svcFixture) verify(id string) {
	f.t.Helper()
	ctx := context.Background()
	if _, err := f.svc.CreateVerification(ctx, actorA, id); err != nil {
		f.t.Fatalf("create verification: %v", err)
	}
	if _, err := f.svc.ConfirmVerification(ctx, actorB, id, "test reference"); err != nil {
		f.t.Fatalf("confirm verification: %v", err)
	}
}

// ready creates a version, verifies it and has the other administrator approve it.
func (f *svcFixture) ready(number string) Change {
	f.t.Helper()
	c := f.create(actorA, number)
	f.verify(c.Account.ID)
	if _, err := f.svc.Approve(context.Background(), actorB, c.Account.ID); err != nil {
		f.t.Fatalf("approve: %v", err)
	}
	return c
}

// activeIDs returns the ids of the active vnd rows.
func (f *svcFixture) activeIDs() []string {
	f.t.Helper()
	rows, err := f.pool.Query(context.Background(), `SELECT id::text FROM platform_payment_account WHERE currency = $1 AND state = 'active'`, svcCurrency)
	if err != nil {
		f.t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			f.t.Fatal(err)
		}
		out = append(out, id)
	}
	return out
}

func (f *svcFixture) state(id string) string {
	f.t.Helper()
	var s string
	if err := f.pool.QueryRow(context.Background(), `SELECT state FROM platform_payment_account WHERE id = $1`, id).Scan(&s); err != nil {
		f.t.Fatal(err)
	}
	return s
}

// order inserts an order of a fake workspace and, when account is not empty, links it.
func (f *svcFixture) order(status, account string, version int32) {
	f.t.Helper()
	var id string
	if err := f.pool.QueryRow(context.Background(), `
		INSERT INTO billing_order (id, workspace_id, kind, plan_key, interval, amount, currency, status, provider, transfer_code)
		VALUES (gen_random_uuid(), gen_random_uuid(), 'subscription', 'pro', 'month', 1000, 'vnd', $1, 'manual', 'svc' || substr(md5(random()::text), 1, 12))
		RETURNING id::text`, status).Scan(&id); err != nil {
		f.t.Fatalf("insert order: %v", err)
	}
	f.orders = append(f.orders, id)
	if account != "" {
		if _, err := f.pool.Exec(context.Background(),
			`INSERT INTO billing_order_payment_account (order_id, payment_account_id, payment_account_version) VALUES ($1, $2, $3)`,
			id, account, version); err != nil {
			f.t.Fatalf("link order: %v", err)
		}
	}
}

// auditRows returns the detail of every audit row of the account with the action.
func (f *svcFixture) auditRows(action, account string) []string {
	f.t.Helper()
	rows, err := f.pool.Query(context.Background(),
		`SELECT detail::text FROM audit_event WHERE action = $1 AND target_id = $2 ORDER BY created_at`, action, account)
	if err != nil {
		f.t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var d string
		if err := rows.Scan(&d); err != nil {
			f.t.Fatal(err)
		}
		out = append(out, d)
	}
	return out
}

func wantRefusal(t *testing.T, err error, status int, code string) {
	t.Helper()
	var e *Error
	if !errors.As(err, &e) || e.Status != status || e.Code != code {
		t.Fatalf("error = %v, want %d %s", err, status, code)
	}
}

// A new version waits for activation, gets the next version number, opens under the
// key, and the list, the audit row and the formatted change show no whole number and no name.
func TestServiceCreateSealsListsAndAuditsWithoutTheNumber(t *testing.T) {
	f := newSvcFixture(t)
	ctx := context.Background()
	first := f.create(actorA, sampleNumber)
	second := f.create(actorA, "9876500011")

	if first.Account.Version != 1 || second.Account.Version != 2 {
		t.Fatalf("versions = %d, %d, want 1, 2", first.Account.Version, second.Account.Version)
	}
	if first.Account.State != StatePendingActivation || first.Account.Last4 != "0067" {
		t.Fatalf("created = %+v", first.Account)
	}
	var row db.PlatformPaymentAccount
	uid, _ := parseUUID(first.Account.ID)
	row, err := db.New(f.pool).GetPaymentAccount(ctx, uid)
	if err != nil {
		t.Fatal(err)
	}
	if opened, err := f.cipher.Open(row); err != nil || opened.AccountNumber != sampleNumber || opened.AccountName != sampleName {
		t.Fatalf("stored row does not open: %v", err)
	}

	list, err := f.svc.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(list)
	shown := string(raw) + fmt.Sprintf("%+v %v", list, first)
	for _, leaked := range []string{sampleNumber, sampleName, "9876500011"} {
		if strings.Contains(shown, leaked) {
			t.Fatalf("the list shows %q: %s", leaked, shown)
		}
	}

	rows := f.auditRows(audit.ActionPaymentAccountCreated, first.Account.ID)
	if len(rows) != 1 {
		t.Fatalf("%d created audit rows, want 1", len(rows))
	}
	var detail map[string]any
	if err := json.Unmarshal([]byte(rows[0]), &detail); err != nil {
		t.Fatal(err)
	}
	var keys []string
	for k := range detail {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	want := "account_last4,bank_bin,currency,fingerprint_new,fingerprint_old,payment_account_id,state,version"
	if strings.Join(keys, ",") != want {
		t.Fatalf("audit keys = %v, want %s", keys, want)
	}
	if detail["fingerprint_new"] != first.Account.Fingerprint || detail["account_last4"] != "0067" || detail["bank_bin"] != "970400" {
		t.Fatalf("audit detail = %v", detail)
	}
	for _, leaked := range []string{sampleNumber, sampleName} {
		if strings.Contains(rows[0], leaked) {
			t.Fatalf("audit shows %q: %s", leaked, rows[0])
		}
	}
	var actorID, label string
	if err := f.pool.QueryRow(ctx, `SELECT actor_id, actor_label FROM audit_event WHERE action = $1 AND target_id = $2`,
		audit.ActionPaymentAccountCreated, first.Account.ID).Scan(&actorID, &label); err != nil || actorID != actorA.ID || label != actorA.Label {
		t.Fatalf("actor = %q %q, %v", actorID, label, err)
	}
}

// Q17: with two or more system administrators the creator cannot approve; another one can.
func TestServiceCreatorCannotApproveWithTwoAdministrators(t *testing.T) {
	f := newSvcFixture(t)
	ctx := context.Background()
	c := f.create(actorA, sampleNumber)
	f.verify(c.Account.ID)

	_, err := f.svc.Approve(ctx, actorA, c.Account.ID)
	wantRefusal(t, err, http.StatusForbidden, CodeSecondApprover)
	_, err = f.svc.Activate(ctx, actorA, c.Account.ID)
	wantRefusal(t, err, http.StatusForbidden, CodeSecondApprover)
	_, err = f.svc.Activate(ctx, actorB, c.Account.ID)
	wantRefusal(t, err, http.StatusConflict, CodeApprovalNeeded)
	if f.state(c.Account.ID) != StatePendingActivation || len(f.activeIDs()) != 0 {
		t.Fatal("a refused approval changed the version")
	}

	got, err := f.svc.Approve(ctx, actorB, c.Account.ID)
	if err != nil {
		t.Fatalf("second administrator: %v", err)
	}
	if got.SingleAdminAssumed || got.Account.ApprovedBy != actorB.ID || got.Account.ApprovedAt == nil {
		t.Fatalf("approval = %+v", got)
	}
	_, err = f.svc.Approve(ctx, actorB, c.Account.ID)
	wantRefusal(t, err, http.StatusConflict, CodeAlreadyOK)
	if rows := f.auditRows(audit.ActionPaymentAccountApproved, c.Account.ID); len(rows) != 1 || strings.Contains(rows[0], "assumption") {
		t.Fatalf("approved audit rows = %v", rows)
	}
}

// Q17: the only active system administrator is not blocked; the approval carries the label
// in the audit row and in the notice.
func TestServiceSingleAdministratorApprovesAndActivatesWithLabel(t *testing.T) {
	f := newSvcFixture(t)
	ctx := context.Background()
	f.setAdmins(actorA)

	c := f.create(actorA, sampleNumber)
	got, err := f.svc.Approve(ctx, actorA, c.Account.ID)
	if err != nil || !got.SingleAdminAssumed || !got.Account.SingleAdminAssumed {
		t.Fatalf("approve = %+v, %v", got, err)
	}
	if n := got.Notice(actorA.Label); !n.SingleAdminAssumed {
		t.Fatal("the notice does not carry the assumption")
	}
	rows := f.auditRows(audit.ActionPaymentAccountApproved, c.Account.ID)
	if len(rows) != 1 || !strings.Contains(rows[0], SingleAdminAssumptionLabel) || !strings.Contains(rows[0], SingleAdminAssumption) {
		t.Fatalf("approved audit = %v", rows)
	}

	// Activation without a prior approval is the approval, with the same label.
	d := f.create(actorA, "9876500011")
	f.verify(d.Account.ID)
	act, err := f.svc.Activate(ctx, actorA, d.Account.ID)
	if err != nil {
		t.Fatalf("activate: %v", err)
	}
	if !act.SingleAdminAssumed || act.Account.State != StateActive {
		t.Fatalf("activation = %+v", act)
	}
	rows = f.auditRows(audit.ActionPaymentAccountActivated, d.Account.ID)
	if len(rows) != 1 || !strings.Contains(rows[0], SingleAdminAssumptionLabel) {
		t.Fatalf("activated audit = %v", rows)
	}
}

// Q18: activation retires the active version, leaves orders on it alone, and counts the
// pending ones. Exactly one version is active afterwards and the old one still opens.
func TestServiceActivateRetiresOldAndCountsPendingOrders(t *testing.T) {
	f := newSvcFixture(t)
	ctx := context.Background()
	old := f.ready(sampleNumber)
	if _, err := f.svc.Activate(ctx, actorB, old.Account.ID); err != nil {
		t.Fatalf("first activation: %v", err)
	}
	other := f.ready("5550000077")

	f.order("pending", old.Account.ID, old.Account.Version)
	f.order("pending", old.Account.ID, old.Account.Version)
	f.order("paid", old.Account.ID, old.Account.Version)
	f.order("pending", other.Account.ID, other.Account.Version)
	f.order("pending", "", 0)

	got, err := f.svc.Activate(ctx, actorB, other.Account.ID)
	if err != nil {
		t.Fatalf("activate: %v", err)
	}
	if got.PendingOrders != 2 {
		t.Fatalf("pending orders affected = %d, want 2", got.PendingOrders)
	}
	if got.Retired == nil || got.Retired.ID != old.Account.ID || got.Retired.State != StateRetired {
		t.Fatalf("retired = %+v", got.Retired)
	}
	if got.ActiveBeforeLast4 != "0067" || got.ActiveAfterLast4 != "0077" {
		t.Fatalf("last4 before/after = %s/%s", got.ActiveBeforeLast4, got.ActiveAfterLast4)
	}
	if active := f.activeIDs(); len(active) != 1 || active[0] != other.Account.ID {
		t.Fatalf("active = %v, want only %s", active, other.Account.ID)
	}
	if f.state(old.Account.ID) != StateRetired {
		t.Fatal("the old version is not retired")
	}
	// An order that kept the old version can still open it.
	uid, _ := parseUUID(old.Account.ID)
	row, err := db.New(f.pool).GetPaymentAccount(ctx, uid)
	if err != nil {
		t.Fatal(err)
	}
	if opened, err := f.cipher.Open(row); err != nil || opened.AccountNumber != sampleNumber {
		t.Fatalf("retired version no longer opens: %v", err)
	}
	if got.Account.ActivatedBy != actorB.ID || got.Account.ActivatedAt == nil {
		t.Fatalf("activation record = %+v", got.Account)
	}

	rows := f.auditRows(audit.ActionPaymentAccountActivated, other.Account.ID)
	if len(rows) != 1 {
		t.Fatalf("activated audit rows = %v", rows)
	}
	var detail map[string]any
	_ = json.Unmarshal([]byte(rows[0]), &detail)
	if detail["fingerprint_old"] != old.Account.Fingerprint || detail["fingerprint_new"] != other.Account.Fingerprint || detail["pending_orders_affected"] != float64(2) {
		t.Fatalf("activated detail = %v", detail)
	}
	if r := f.auditRows(audit.ActionPaymentAccountRetired, old.Account.ID); len(r) != 1 {
		t.Fatalf("retired audit rows for the old version = %v", r)
	}
	for _, leaked := range []string{sampleNumber, "5550000077", sampleName} {
		if strings.Contains(rows[0], leaked) {
			t.Fatalf("audit shows %q", leaked)
		}
	}
}

// Only a version that waits for activation activates, and an older version cannot
// replace a newer active one.
func TestServiceActivateOnlyPendingAndNotStale(t *testing.T) {
	f := newSvcFixture(t)
	ctx := context.Background()
	older := f.ready(sampleNumber)
	newer := f.ready("5550000077")
	if _, err := f.svc.Activate(ctx, actorB, newer.Account.ID); err != nil {
		t.Fatal(err)
	}

	_, err := f.svc.Activate(ctx, actorB, newer.Account.ID)
	wantRefusal(t, err, http.StatusConflict, CodeNotPending)
	_, err = f.svc.Activate(ctx, actorB, older.Account.ID)
	wantRefusal(t, err, http.StatusConflict, CodeStaleVersion)
	if active := f.activeIDs(); len(active) != 1 || active[0] != newer.Account.ID {
		t.Fatalf("active = %v", active)
	}
	if _, err := f.svc.Retire(ctx, actorB, older.Account.ID); err != nil {
		t.Fatal(err)
	}
	_, err = f.svc.Activate(ctx, actorB, older.Account.ID)
	wantRefusal(t, err, http.StatusConflict, CodeNotPending)
	_, err = f.svc.Approve(ctx, actorB, older.Account.ID)
	wantRefusal(t, err, http.StatusConflict, CodeNotPending)
}

// A failure in the middle of an activation rolls back every write: the old version
// stays active, the new one waits, there is one active row and no audit row of the change.
func TestServiceActivateFailureLeavesOneActiveVersion(t *testing.T) {
	for _, failOn := range []string{audit.ActionPaymentAccountActivated, audit.ActionPaymentAccountRetired} {
		t.Run(failOn, func(t *testing.T) {
			f := newSvcFixture(t)
			ctx := context.Background()
			old := f.ready(sampleNumber)
			if _, err := f.svc.Activate(ctx, actorB, old.Account.ID); err != nil {
				t.Fatal(err)
			}
			next := f.ready("5550000077")

			real := f.svc.record
			f.svc.record = func(ctx context.Context, tx pgx.Tx, e audit.Entry) error {
				if e.Action == failOn {
					return errors.New("injected failure")
				}
				return real(ctx, tx, e)
			}
			if _, err := f.svc.Activate(ctx, actorB, next.Account.ID); err == nil {
				t.Fatal("the failed activation succeeded")
			}
			if active := f.activeIDs(); len(active) != 1 || active[0] != old.Account.ID {
				t.Fatalf("active after the failure = %v, want only the old version %s", active, old.Account.ID)
			}
			if f.state(next.Account.ID) != StatePendingActivation {
				t.Fatalf("new version state = %s, want pending_activation", f.state(next.Account.ID))
			}
			for _, a := range []string{audit.ActionPaymentAccountActivated, audit.ActionPaymentAccountRetired} {
				if rows := f.auditRows(a, next.Account.ID); len(rows) != 0 {
					t.Fatalf("%s audit rows of the new version survived: %v", a, rows)
				}
			}
			if rows := f.auditRows(audit.ActionPaymentAccountRetired, old.Account.ID); len(rows) != 0 {
				t.Fatalf("the old version has a retired audit row: %v", rows)
			}

			// With the failure gone the same activation works.
			f.svc.record = real
			if _, err := f.svc.Activate(ctx, actorB, next.Account.ID); err != nil {
				t.Fatalf("retry: %v", err)
			}
			if active := f.activeIDs(); len(active) != 1 || active[0] != next.Account.ID {
				t.Fatalf("active after the retry = %v", active)
			}
		})
	}
}

// Retire takes a pending or an active version out of use and keeps the row.
func TestServiceRetirePendingAndActive(t *testing.T) {
	f := newSvcFixture(t)
	ctx := context.Background()
	live := f.ready(sampleNumber)
	if _, err := f.svc.Activate(ctx, actorB, live.Account.ID); err != nil {
		t.Fatal(err)
	}
	waiting := f.create(actorA, "5550000077")
	f.order("pending", live.Account.ID, live.Account.Version)

	got, err := f.svc.Retire(ctx, actorB, waiting.Account.ID)
	if err != nil || got.Account.State != StateRetired || got.PendingOrders != 0 || got.ActiveAfterLast4 != "0067" {
		t.Fatalf("retire pending = %+v, %v", got, err)
	}
	if len(f.activeIDs()) != 1 {
		t.Fatal("retiring a waiting version changed the active one")
	}

	got, err = f.svc.Retire(ctx, actorB, live.Account.ID)
	if err != nil || got.Account.State != StateRetired || got.PendingOrders != 1 || got.ActiveAfterLast4 != "" || got.Account.RetiredAt == nil {
		t.Fatalf("retire active = %+v, %v", got, err)
	}
	if len(f.activeIDs()) != 0 {
		t.Fatal("an account is still active after the retirement")
	}
	_, err = f.svc.Retire(ctx, actorB, live.Account.ID)
	wantRefusal(t, err, http.StatusConflict, CodeNotRetirable)

	var n int
	if err := f.pool.QueryRow(ctx, `SELECT count(*) FROM platform_payment_account WHERE change_reason LIKE $1`, svcReasonPrefix+"%").Scan(&n); err != nil || n != 2 {
		t.Fatalf("rows = %d, %v; retiring must not delete a row", n, err)
	}
	if rows := f.auditRows(audit.ActionPaymentAccountRetired, live.Account.ID); len(rows) != 1 {
		t.Fatalf("retired audit rows = %v", rows)
	}
	_, err = f.svc.Retire(ctx, actorB, "not-a-uuid")
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("malformed id: %v", err)
	}
}

// Creating at the same moment gives distinct, consecutive versions.
func TestServiceConcurrentCreatesGetDistinctVersions(t *testing.T) {
	f := newSvcFixture(t)
	const n = 6
	versions := make([]int32, n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c, err := f.svc.Create(context.Background(), actorA, NewAccount{
				BankBIN: "970400", BankShortName: sampleBank, AccountNumber: fmt.Sprintf("55500000%02d", i), AccountName: sampleName,
				Currency: svcCurrency, ChangeReason: svcReasonPrefix + "parallel",
			})
			if err != nil {
				t.Errorf("create %d: %v", i, err)
				return
			}
			versions[i] = c.Account.Version
		}()
	}
	wg.Wait()
	sort.Slice(versions, func(a, b int) bool { return versions[a] < versions[b] })
	for i, v := range versions {
		if v != int32(i+1) {
			t.Fatalf("versions = %v, want 1..%d", versions, n)
		}
	}
}

// With no key the service refuses to seal or activate, and a key that does not open the
// row refuses to activate it. Neither changes a row.
func TestServiceKeyRules(t *testing.T) {
	f := newSvcFixture(t)
	ctx := context.Background()
	c := f.ready(sampleNumber)

	noKey := NewService(f.pool, nil)
	noKey.admins = f.svc.admins
	_, err := noKey.Create(ctx, actorA, NewAccount{BankBIN: "970400", BankShortName: sampleBank, AccountNumber: sampleNumber,
		AccountName: sampleName, Currency: svcCurrency, ChangeReason: svcReasonPrefix + "x"})
	wantRefusal(t, err, http.StatusServiceUnavailable, CodeNotConfigured)
	_, err = noKey.Activate(ctx, actorB, c.Account.ID)
	wantRefusal(t, err, http.StatusServiceUnavailable, CodeNotConfigured)

	wrong := NewService(f.pool, newCipher(t, otherKey, CurrentKeyID))
	wrong.admins = f.svc.admins
	_, err = wrong.Activate(ctx, actorB, c.Account.ID)
	wantRefusal(t, err, http.StatusConflict, CodeUnreadable)
	if f.state(c.Account.ID) != StatePendingActivation || len(f.activeIDs()) != 0 {
		t.Fatal("a refused activation changed a row")
	}
	// Approving and retiring need no key.
	if _, err := noKey.Retire(ctx, actorB, c.Account.ID); err != nil {
		t.Fatalf("retire without key: %v", err)
	}
}

// The recipients of the notice are the active system administrators and nobody else.
func TestAdminEmailsListsActiveSystemAdminsOnly(t *testing.T) {
	pool := testdb.Open(t)
	ctx := context.Background()
	svc := NewService(pool, nil)
	suffix := fmt.Sprint(time.Now().UnixNano())
	mk := func(label, role string, revoked bool, accountStatus string) string {
		email := "pa-" + label + "-" + suffix + "@example.test"
		var id string
		if err := pool.QueryRow(ctx, `INSERT INTO "user" (name, email) VALUES ('Payment Account Test', $1) RETURNING id::text`, email).Scan(&id); err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, `INSERT INTO platform_staff (user_id, role, revoked_at) VALUES ($1, $2, CASE WHEN $3 THEN now() END)`, id, role, revoked); err != nil {
			t.Fatal(err)
		}
		if accountStatus != "" {
			if _, err := pool.Exec(ctx, `INSERT INTO platform_account (user_id, status) VALUES ($1, $2)`, id, accountStatus); err != nil {
				t.Fatal(err)
			}
		}
		t.Cleanup(func() {
			pool.Exec(ctx, `DELETE FROM platform_account WHERE user_id = $1`, id)
			pool.Exec(ctx, `DELETE FROM platform_staff WHERE user_id = $1`, id)
			pool.Exec(ctx, `DELETE FROM "user" WHERE id = $1`, id)
		})
		return email
	}
	active := mk("active", "system_admin", false, "")
	notSuspended := mk("ok-status", "system_admin", false, "active")
	revoked := mk("revoked", "system_admin", true, "")
	support := mk("support", "support", false, "")
	billing := mk("billing", "billing", false, "")
	suspended := mk("suspended", "system_admin", false, "suspended")

	emails, err := svc.AdminEmails(ctx)
	if err != nil {
		t.Fatal(err)
	}
	have := map[string]bool{}
	for _, e := range emails {
		have[e] = true
	}
	for _, want := range []string{active, notSuspended} {
		if !have[want] {
			t.Errorf("%s is an active system administrator and is missing from the recipients", want)
		}
	}
	for _, not := range []string{revoked, support, billing, suspended} {
		if have[not] {
			t.Errorf("%s must not receive the notice", not)
		}
	}
}
