package zalo

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/TuPK/multica/server/internal/util/secretbox"
	db "github.com/TuPK/multica/server/pkg/db/generated"
)

func testUUID(b byte) pgtype.UUID {
	var id pgtype.UUID
	id.Bytes[0] = b
	id.Valid = true
	return id
}

func testLogger() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

func testBox(t *testing.T) *secretbox.Box {
	t.Helper()
	key := make([]byte, secretbox.KeySize)
	for i := range key {
		key[i] = byte(i + 7)
	}
	box, err := secretbox.New(key)
	if err != nil {
		t.Fatal(err)
	}
	return box
}

type fakeQueries struct {
	connected    []db.ChannelInstallation
	upsertCalled bool
	upsert       db.UpsertChannelInstallationParams
	rowID        pgtype.UUID
	appIDTaken   bool
	owner        db.GetChannelInstallationOwnerByAppIDRow
	ownerErr     error
	listed       []db.ChannelInstallation
	listParams   db.ListChannelInstallationsByWorkspaceParams
	got          db.ChannelInstallation
	getParams    db.GetChannelInstallationInWorkspaceParams
	getErr       error
	statusCalls  []db.SetChannelInstallationStatusParams
}

func (f *fakeQueries) WithTx(pgx.Tx) installQueries { return f }
func (f *fakeQueries) RecordConnected(_ context.Context, inst db.ChannelInstallation) error {
	f.connected = append(f.connected, inst)
	return nil
}
func (f *fakeQueries) ReclaimDeadChannelInstallationByAppID(context.Context, db.ReclaimDeadChannelInstallationByAppIDParams) (pgtype.UUID, error) {
	return pgtype.UUID{}, pgx.ErrNoRows
}
func (f *fakeQueries) UpsertChannelInstallation(_ context.Context, p db.UpsertChannelInstallationParams) (db.ChannelInstallation, error) {
	f.upsertCalled, f.upsert = true, p
	if f.appIDTaken {
		return db.ChannelInstallation{}, &pgconn.PgError{Code: pgUniqueViolation}
	}
	return db.ChannelInstallation{ID: f.rowID, WorkspaceID: p.WorkspaceID, AgentID: p.AgentID, ChannelType: p.ChannelType, Config: p.Config, InstallerUserID: p.InstallerUserID, Status: "active"}, nil
}
func (f *fakeQueries) GetChannelInstallationOwnerByAppID(context.Context, db.GetChannelInstallationOwnerByAppIDParams) (db.GetChannelInstallationOwnerByAppIDRow, error) {
	return f.owner, f.ownerErr
}
func (f *fakeQueries) ListChannelInstallationsByWorkspace(_ context.Context, p db.ListChannelInstallationsByWorkspaceParams) ([]db.ChannelInstallation, error) {
	f.listParams = p
	return f.listed, nil
}
func (f *fakeQueries) GetChannelInstallationInWorkspace(_ context.Context, p db.GetChannelInstallationInWorkspaceParams) (db.ChannelInstallation, error) {
	f.getParams = p
	return f.got, f.getErr
}
func (f *fakeQueries) SetChannelInstallationStatus(_ context.Context, p db.SetChannelInstallationStatusParams) error {
	f.statusCalls = append(f.statusCalls, p)
	return nil
}

type fakeTx struct {
	pgx.Tx
	committed bool
}

func (t *fakeTx) Commit(context.Context) error   { t.committed = true; return nil }
func (t *fakeTx) Rollback(context.Context) error { return nil }

type fakeTxStarter struct{ tx *fakeTx }

func (f fakeTxStarter) Begin(context.Context) (pgx.Tx, error) { return f.tx, nil }

// fakeBot is the Bot API double the install flow runs against. It records what
// the service asked for, so a test can state what must not have happened.
type fakeBot struct {
	me         Bot
	meErr      error
	webhookErr error
	getMeCalls int
	webhooks   []webhookCall
}

type webhookCall struct{ url, secret string }

func (b *fakeBot) GetMe(context.Context) (Bot, error) { b.getMeCalls++; return b.me, b.meErr }
func (b *fakeBot) SendMessage(context.Context, string, string) (string, error) {
	return "", errors.New("not used by install")
}
func (b *fakeBot) GetUpdates(context.Context, int) (*Update, error) {
	return nil, errors.New("not used by install")
}
func (b *fakeBot) SetWebhook(_ context.Context, url, secret string) error {
	b.webhooks = append(b.webhooks, webhookCall{url, secret})
	return b.webhookErr
}

func newTestService(t *testing.T, q installQueries, bot botAPI) *InstallService {
	t.Helper()
	svc, err := newInstallService(q, fakeTxStarter{tx: &fakeTx{}}, testBox(t), testLogger())
	if err != nil {
		t.Fatal(err)
	}
	svc.newClient = func(string) botAPI { return bot }
	return svc
}

func registerParams(token string) RegisterParams {
	return RegisterParams{WorkspaceID: testUUID(1), AgentID: testUUID(2), InitiatorID: testUUID(3), BotToken: token}
}

func goodBot() *fakeBot { return &fakeBot{me: Bot{ID: "bot-77", Name: "bot.demo"}} }

func TestZaloRegisterWrongTokenIsAReadableErrorAndNothingIsSaved(t *testing.T) {
	q := &fakeQueries{}
	bot := &fakeBot{meErr: &apiError{Code: http.StatusUnauthorized, Description: "Unauthorized"}}
	svc := newTestService(t, q, bot)

	_, err := svc.Register(context.Background(), registerParams(fakeToken))
	if !errors.Is(err, ErrCredentialsRejected) {
		t.Fatalf("error = %v, want ErrCredentialsRejected", err)
	}
	if q.upsertCalled || len(bot.webhooks) != 0 {
		t.Fatalf("a rejected token was saved or got a webhook: upsert=%v webhooks=%v", q.upsertCalled, bot.webhooks)
	}
}

func TestZaloRegisterUnreachableZaloIsNotReportedAsABadToken(t *testing.T) {
	q := &fakeQueries{}
	bot := &fakeBot{meErr: &requestError{method: "getMe", cause: errors.New("connection refused")}}
	svc := newTestService(t, q, bot)

	_, err := svc.Register(context.Background(), registerParams(fakeToken))
	if !errors.Is(err, ErrCredentialsUnverifiable) || errors.Is(err, ErrCredentialsRejected) {
		t.Fatalf("error = %v, want ErrCredentialsUnverifiable only", err)
	}
	if q.upsertCalled {
		t.Fatal("an unverified token was saved")
	}
}

func TestZaloRegisterRejectsMalformedTokenBeforeNetwork(t *testing.T) {
	q := &fakeQueries{}
	bot := goodBot()
	svc := newTestService(t, q, bot)
	for _, token := range []string{"", "   ", "short", "has space inside:abcdef", "a/b:cdefgh12", "tok?en=1:abcdefgh", strings.Repeat("a", 300)} {
		if _, err := svc.Register(context.Background(), registerParams(token)); !errors.Is(err, ErrInvalidBotToken) {
			t.Errorf("token %q error = %v, want ErrInvalidBotToken", token, err)
		}
	}
	if bot.getMeCalls != 0 || q.upsertCalled {
		t.Fatalf("a malformed token reached the network (%d calls) or storage (%v)", bot.getMeCalls, q.upsertCalled)
	}
}

func TestZaloRegisterStoresTheTokenEncrypted(t *testing.T) {
	q := &fakeQueries{rowID: testUUID(9)}
	svc := newTestService(t, q, goodBot())

	row, err := svc.Register(context.Background(), registerParams("  "+fakeToken+"  "))
	if err != nil {
		t.Fatal(err)
	}
	if !q.upsertCalled || row.ID != q.rowID || q.upsert.ChannelType != string(TypeZalo) {
		t.Fatalf("row = %+v params = %+v", row, q.upsert)
	}
	raw := string(q.upsert.Config)
	if strings.Contains(raw, fakeToken) || strings.Contains(raw, "fake-secret") {
		t.Fatalf("the stored config holds the token in the clear: %s", raw)
	}
	var cfg installConfig
	if err := json.Unmarshal(q.upsert.Config, &cfg); err != nil {
		t.Fatal(err)
	}
	if cfg.AppID != "bot-77" || cfg.BotName != "bot.demo" || cfg.BotTokenEncrypted == "" {
		t.Fatalf("config = %+v", cfg)
	}
	plain, err := decryptToken(cfg.BotTokenEncrypted, svc.box.Open)
	if err != nil || plain != fakeToken {
		t.Fatalf("decrypted token = %q, %v", plain, err)
	}
	if len(q.connected) != 1 {
		t.Fatalf("connect audit rows = %d, want 1", len(q.connected))
	}
}

func TestZaloRegisterRefusesABotAnotherWorkspaceOwns(t *testing.T) {
	q := &fakeQueries{appIDTaken: true, owner: db.GetChannelInstallationOwnerByAppIDRow{WorkspaceID: testUUID(50)}}
	svc := newTestService(t, q, goodBot())

	_, err := svc.Register(context.Background(), registerParams(fakeToken))
	if !errors.Is(err, ErrBotOwnedByAnotherWorkspace) {
		t.Fatalf("error = %v, want ErrBotOwnedByAnotherWorkspace", err)
	}
}

func TestZaloRegisterWithPublicURLSetsAWebhookWithAStoredSecret(t *testing.T) {
	q := &fakeQueries{rowID: testUUID(9)}
	bot := goodBot()
	svc := newTestService(t, q, bot)
	p := registerParams(fakeToken)
	p.WebhookBaseURL = "https://app.example.test/"

	if _, err := svc.Register(context.Background(), p); err != nil {
		t.Fatal(err)
	}
	if len(bot.webhooks) != 1 {
		t.Fatalf("setWebhook calls = %d, want 1", len(bot.webhooks))
	}
	call := bot.webhooks[0]
	wantURL := "https://app.example.test/api/zalo/webhook/" + uuidString(q.rowID)
	if call.url != wantURL {
		t.Fatalf("webhook url = %q, want %q", call.url, wantURL)
	}
	if n := len(call.secret); n < 8 || n > 256 {
		t.Fatalf("webhook secret length = %d, Zalo accepts 8 to 256", n)
	}
	var cfg installConfig
	if err := json.Unmarshal(q.upsert.Config, &cfg); err != nil {
		t.Fatal(err)
	}
	if cfg.Mode != ModeWebhook || strings.Contains(string(q.upsert.Config), call.secret) {
		t.Fatalf("mode = %q, or the webhook secret is stored in the clear: %s", cfg.Mode, q.upsert.Config)
	}
	stored, err := decryptToken(cfg.WebhookSecretEncrypted, svc.box.Open)
	if err != nil || stored != call.secret {
		t.Fatalf("stored webhook secret = %q, %v; sent %q", stored, err, call.secret)
	}
}

func TestZaloRegisterWithoutPublicURLPollsAndSetsNoWebhook(t *testing.T) {
	q := &fakeQueries{rowID: testUUID(9)}
	bot := goodBot()
	svc := newTestService(t, q, bot)

	if _, err := svc.Register(context.Background(), registerParams(fakeToken)); err != nil {
		t.Fatal(err)
	}
	var cfg installConfig
	if err := json.Unmarshal(q.upsert.Config, &cfg); err != nil {
		t.Fatal(err)
	}
	if len(bot.webhooks) != 0 || cfg.Mode != ModePolling || cfg.WebhookSecretEncrypted != "" {
		t.Fatalf("webhooks = %v, mode = %q, secret = %q", bot.webhooks, cfg.Mode, cfg.WebhookSecretEncrypted)
	}
}

func TestZaloRegisterRevokesTheInstallationWhenTheWebhookIsRefused(t *testing.T) {
	q := &fakeQueries{rowID: testUUID(9)}
	bot := goodBot()
	bot.webhookErr = &apiError{Code: 400, Description: "url must be public"}
	svc := newTestService(t, q, bot)
	p := registerParams(fakeToken)
	p.WebhookBaseURL = "https://app.example.test"

	_, err := svc.Register(context.Background(), p)
	if !errors.Is(err, ErrWebhookRejected) {
		t.Fatalf("error = %v, want ErrWebhookRejected", err)
	}
	if len(q.statusCalls) != 1 || q.statusCalls[0].ID != q.rowID || q.statusCalls[0].Status != "revoked" {
		t.Fatalf("status calls = %+v, want one revoke of the new installation", q.statusCalls)
	}
}

func TestZaloRegisterErrorsNeverContainTheToken(t *testing.T) {
	// The real client against a hung-up server: the transport error net/http
	// builds carries the request URL, which holds the token.
	srv := httptest.NewServer(http.NotFoundHandler())
	base := srv.URL
	srv.Close()

	svc, err := newInstallService(&fakeQueries{}, fakeTxStarter{tx: &fakeTx{}}, testBox(t), testLogger(), WithAPIBase(base, nil))
	if err != nil {
		t.Fatal(err)
	}
	_, err = svc.Register(context.Background(), registerParams(fakeToken))
	if !errors.Is(err, ErrCredentialsUnverifiable) {
		t.Fatalf("error = %v", err)
	}
	if chain := walkErrorChain(err); strings.Contains(chain, fakeToken) || strings.Contains(chain, "fake-secret") {
		t.Fatalf("error chain contains the token: %s", chain)
	}
}

func TestZaloInstallationManagementStaysWorkspaceAndChannelScoped(t *testing.T) {
	q := &fakeQueries{
		listed: []db.ChannelInstallation{{ID: testUUID(9)}},
		got:    db.ChannelInstallation{ID: testUUID(8)},
	}
	svc := newTestService(t, q, goodBot())
	ws, inst := testUUID(1), testUUID(2)

	rows, err := svc.ListByWorkspace(context.Background(), ws)
	if err != nil || len(rows) != 1 || q.listParams.WorkspaceID != ws || q.listParams.ChannelType != string(TypeZalo) {
		t.Fatalf("list = %+v, %v, params = %+v", rows, err, q.listParams)
	}
	if _, err := svc.GetInWorkspace(context.Background(), inst, ws); err != nil {
		t.Fatal(err)
	}
	if q.getParams.ID != inst || q.getParams.WorkspaceID != ws || q.getParams.ChannelType != string(TypeZalo) {
		t.Fatalf("get params = %+v", q.getParams)
	}
	q.getErr = pgx.ErrNoRows
	if _, err := svc.GetInWorkspace(context.Background(), inst, ws); !errors.Is(err, ErrInstallationNotFound) {
		t.Fatalf("missing row error = %v", err)
	}
}

func TestZaloLiveBotOwnerConflictIsClassified(t *testing.T) {
	ws := testUUID(1)
	tests := []struct {
		name  string
		owner db.GetChannelInstallationOwnerByAppIDRow
		err   error
		want  error
	}{
		{"same workspace", db.GetChannelInstallationOwnerByAppIDRow{WorkspaceID: ws}, nil, ErrBotOwnedBySameWorkspace},
		{"same workspace, archived agent", db.GetChannelInstallationOwnerByAppIDRow{WorkspaceID: ws, AgentArchivedAt: pgtype.Timestamptz{Time: time.Now(), Valid: true}}, nil, ErrBotOwnedByArchivedAgent},
		{"another workspace", db.GetChannelInstallationOwnerByAppIDRow{WorkspaceID: testUUID(2)}, nil, ErrBotOwnedByAnotherWorkspace},
		{"lookup failure reveals nothing", db.GetChannelInstallationOwnerByAppIDRow{}, errors.New("db down"), ErrBotOwnedByAnotherWorkspace},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			svc := newTestService(t, &fakeQueries{owner: tc.owner, ownerErr: tc.err}, goodBot())
			if err := svc.liveOwnerConflictErr(context.Background(), ws, "bot-77"); !errors.Is(err, tc.want) {
				t.Fatalf("error = %v, want %v", err, tc.want)
			}
		})
	}
}

func TestZaloDecodePublicConfigHidesSecrets(t *testing.T) {
	raw := json.RawMessage(`{"app_id":"bot-77","bot_name":"bot.demo","mode":"webhook","bot_token_encrypted":"cipher-sentinel","webhook_secret_encrypted":"cipher-sentinel-2"}`)
	pub := DecodePublicConfig(raw)
	if pub.BotID != "bot-77" || pub.BotName != "bot.demo" || pub.Mode != ModeWebhook {
		t.Fatalf("public config = %+v", pub)
	}
	out, _ := json.Marshal(pub)
	if strings.Contains(string(out), "sentinel") {
		t.Fatalf("public config exposes a stored secret: %s", out)
	}
}
