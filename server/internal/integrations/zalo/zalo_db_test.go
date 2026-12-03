package zalo

// End-to-end tests over a real Postgres: a webhook delivery goes through the
// real engine.Router, this package's ResolverSet and the real chat session
// store. They run only when DATABASE_URL points at a migrated, disposable
// database; there is no default, so a plain `go test` never touches a shared
// database.

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/TuPK/multica/server/internal/events"
	"github.com/TuPK/multica/server/internal/integrations/channel/engine"
	"github.com/TuPK/multica/server/internal/service"
	dbfx "github.com/TuPK/multica/server/internal/testutil"
	"github.com/TuPK/multica/server/internal/util"
	"github.com/TuPK/multica/server/internal/util/secretbox"
	db "github.com/TuPK/multica/server/pkg/db/generated"
	"github.com/TuPK/multica/server/pkg/dbid"
	"github.com/TuPK/multica/server/pkg/protocol"
)

var testPool *pgxpool.Pool

func TestMain(m *testing.M) {
	if dsn := os.Getenv("DATABASE_URL"); dsn != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		if pool, err := pgxpool.New(ctx, dsn); err == nil {
			if pool.Ping(ctx) == nil {
				testPool = pool
			} else {
				pool.Close()
			}
		}
		cancel()
	}
	code := m.Run()
	if testPool != nil {
		testPool.Close()
	}
	os.Exit(code)
}

type noIssues struct{}

func (noIssues) Create(context.Context, service.IssueCreateParams, service.IssueCreateOpts) (service.IssueCreateResult, error) {
	return service.IssueCreateResult{}, errors.New("no /issue in this test")
}
func (noIssues) PublishAttachmentsChanged(context.Context, db.Issue, pgtype.UUID) {}

type fakeTasks struct {
	mu       sync.Mutex
	enqueued int
}

func (f *fakeTasks) EnqueueChannelChatTask(context.Context, db.ChatSession, pgtype.UUID, bool, int64, pgtype.UUID, int64) (db.AgentTaskQueue, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.enqueued++
	return db.AgentTaskQueue{}, nil
}
func (*fakeTasks) PrepareChatTaskEnqueue(context.Context, pgtype.UUID, pgtype.UUID) (service.PreparedChatTaskEnqueue, error) {
	return service.PreparedChatTaskEnqueue{}, nil
}
func (f *fakeTasks) EnqueuePreparedChannelChatTaskInTx(context.Context, pgx.Tx, db.ChatSession, pgtype.UUID, bool, int64, service.PreparedChatTaskEnqueue) (db.AgentTaskQueue, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.enqueued++
	return db.AgentTaskQueue{}, nil
}
func (*fakeTasks) FinalizeChatTaskEnqueue(context.Context, db.AgentTaskQueue)             {}
func (*fakeTasks) PromoteChannelChatTasksIfMediaReady(context.Context, pgtype.UUID) error { return nil }
func (*fakeTasks) PromoteDeferredChannelIssueTask(context.Context, pgtype.UUID) error     { return nil }
func (*fakeTasks) MemberMayInvokeAgent(context.Context, pgtype.UUID, pgtype.UUID) (bool, error) {
	return true, nil
}

type e2e struct {
	t       *testing.T
	f       *dbfx.Fixture
	q       *db.Queries
	box     *secretbox.Box
	inst    db.ChannelInstallation
	bot     *fakeBotServer
	cdn     *httptest.Server
	storage *memStorage
	router  *engine.Router
	webhook *Webhook
	http    http.Handler
	userID  string
	botID   string
}

func newE2E(t *testing.T, serveMedia http.HandlerFunc) *e2e {
	t.Helper()
	if testPool == nil {
		t.Skip("DATABASE_URL pointing to a migrated, disposable test database is required")
	}
	x := &e2e{t: t, q: db.New(testPool), box: testBox(t), bot: newFakeBotServer(t), storage: &memStorage{}}
	suffix := util.UUIDToString(dbid.NewV7())
	x.botID = "bot-" + suffix
	f := dbfx.New(testPool, "", "")
	f.UserID = f.User(t, "Zalo test", suffix+"@example.test")
	f.WorkspaceID = f.Workspace(t, "Zalo test", "zalo-"+suffix)
	f.Member(t, f.WorkspaceID, f.UserID, "member")
	agent := f.Agent(t, "Mika", "")
	x.f, x.userID = f, f.UserID

	seal := func(s string) string {
		sealed, err := x.box.Seal([]byte(s))
		if err != nil {
			t.Fatal(err)
		}
		return base64.StdEncoding.EncodeToString(sealed)
	}
	cfg, _ := json.Marshal(installConfig{AppID: x.botID, BotName: "bot.demo", Mode: ModeWebhook, BotTokenEncrypted: seal(fakeToken), WebhookSecretEncrypted: seal(testWebhookSecret)})
	var instID string
	f.QueryRow(t, `INSERT INTO channel_installation (workspace_id, agent_id, channel_type, config, installer_user_id, status)
		VALUES ($1, $2, 'zalo', $3::jsonb, $4, 'active') RETURNING id`, f.WorkspaceID, agent, string(cfg), f.UserID).Scan(&instID)
	f.Cleanup(t, `DELETE FROM channel_installation WHERE id = $1`, instID)
	f.Cleanup(t, `DELETE FROM channel_inbound_message_dedup WHERE installation_id = $1`, instID)
	f.Cleanup(t, `DELETE FROM channel_binding_token WHERE installation_id = $1`, instID)
	f.Cleanup(t, `DELETE FROM channel_user_binding WHERE installation_id = $1`, instID)
	f.Cleanup(t, `DELETE FROM channel_media_pending_object WHERE workspace_id = $1`, f.WorkspaceID)
	f.Cleanup(t, `DELETE FROM attachment WHERE workspace_id = $1`, f.WorkspaceID)
	f.Cleanup(t, `DELETE FROM chat_message WHERE chat_session_id IN (SELECT id FROM chat_session WHERE workspace_id = $1)`, f.WorkspaceID)
	f.Cleanup(t, `DELETE FROM channel_chat_session_binding WHERE installation_id = $1`, instID)
	f.Cleanup(t, `DELETE FROM chat_session WHERE workspace_id = $1`, f.WorkspaceID)
	var err error
	x.inst, err = x.q.GetChannelInstallation(context.Background(), db.GetChannelInstallationParams{ID: testIDFromString(t, instID), ChannelType: string(TypeZalo)})
	if err != nil {
		t.Fatal(err)
	}

	deps := NewChannelDeps(x.q, x.box.Open, testLogger(), true, nil)
	deps.APIBase = x.bot.srv.URL
	var media engine.MediaResolver
	if serveMedia != nil {
		x.cdn = httptest.NewServer(serveMedia)
		t.Cleanup(x.cdn.Close)
		media = newMediaResolver(x.storage, engine.NewDBMediaIntentLedger(x.q), deps, x.cdn.Client(), func(string) error { return nil })
	}
	replier := NewReplier(ReplierConfig{Binding: NewBindingTokenService(x.q, testPool), Decrypt: x.box.Open, AppURL: "https://app.example", APIBase: x.bot.srv.URL, Logger: testLogger()})
	x.router = engine.NewRouter(noIssues{}, &fakeTasks{}, x.q, engine.RouterConfig{Logger: testLogger(), MediaTimeout: 10 * time.Second})
	x.router.Register(TypeZalo, NewResolverSet(x.q, testPool, replier, media))
	x.webhook = NewWebhook(WebhookDeps{ChannelDeps: deps, Handler: x.router.Handle})
	r := chi.NewRouter()
	r.Post("/api/zalo/webhook/{installationId}", x.webhook.ServeHTTP)
	x.http = r
	return x
}

func testIDFromString(t *testing.T, s string) pgtype.UUID {
	t.Helper()
	id, err := util.ParseUUID(s)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func (x *e2e) bind(zaloUser string) {
	x.t.Helper()
	x.f.Exec(x.t, `INSERT INTO channel_user_binding (workspace_id, multica_user_id, installation_id, channel_type, channel_user_id)
		VALUES ($1, $2, $3, 'zalo', $4)`, x.f.WorkspaceID, x.userID, x.inst.ID, zaloUser)
}

func (x *e2e) deliver(event, messageID string, message map[string]any) int {
	x.t.Helper()
	message["message_id"] = messageID
	if _, ok := message["from"]; !ok {
		message["from"] = map[string]any{"id": "zu-1", "display_name": "Ted", "is_bot": false}
		message["chat"] = map[string]any{"id": "zu-1", "chat_type": "PRIVATE"}
	}
	body, _ := json.Marshal(map[string]any{"event_name": event, "message": message})
	req := httptest.NewRequest(http.MethodPost, "/api/zalo/webhook/"+util.UUIDToString(x.inst.ID), strings.NewReader(string(body)))
	req.Header.Set("X-Bot-Api-Secret-Token", testWebhookSecret)
	rec := httptest.NewRecorder()
	x.http.ServeHTTP(rec, req)
	x.webhook.Wait()
	return rec.Code
}

func (x *e2e) waitFor(what string, ok func() bool) {
	x.t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			x.t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(25 * time.Millisecond)
	}
}

func (x *e2e) userMessages() []string {
	rows, err := testPool.Query(context.Background(), `
		SELECT cm.content FROM chat_message cm JOIN chat_session cs ON cs.id = cm.chat_session_id
		WHERE cs.workspace_id = $1 AND cm.role = 'user' ORDER BY cm.created_at`, x.f.WorkspaceID)
	if err != nil {
		x.t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var s string
		_ = rows.Scan(&s)
		out = append(out, s)
	}
	return out
}

func TestZaloE2ETextMessageStartsAChatWithTheInstallationsAgent(t *testing.T) {
	x := newE2E(t, nil)
	x.bind("zu-1")
	if code := x.deliver(EventText, "m-text-1", map[string]any{"message_type": "CHAT_TEXT", "text": "Xin chào Mika"}); code != http.StatusOK {
		t.Fatalf("status = %d", code)
	}
	x.waitFor("the chat message", func() bool { return len(x.userMessages()) == 1 })
	if got := x.userMessages(); got[0] != "Xin chào Mika" {
		t.Fatalf("messages = %v", got)
	}
	var agentID pgtype.UUID
	var bindings int
	x.f.QueryRow(t, `SELECT cs.agent_id FROM chat_session cs WHERE cs.workspace_id = $1`, x.f.WorkspaceID).Scan(&agentID)
	x.f.QueryRow(t, `SELECT count(*) FROM channel_chat_session_binding WHERE installation_id = $1 AND channel_chat_id = 'zu-1'`, x.inst.ID).Scan(&bindings)
	if agentID != x.inst.AgentID || bindings != 1 {
		t.Fatalf("session agent = %v (want the installation's agent %v), bindings = %d", agentID, x.inst.AgentID, bindings)
	}
}

func TestZaloE2ESameMessageIDTwiceIsProcessedOnce(t *testing.T) {
	x := newE2E(t, nil)
	x.bind("zu-1")
	for i := 0; i < 3; i++ {
		if code := x.deliver(EventText, "m-dup", map[string]any{"message_type": "CHAT_TEXT", "text": "một lần thôi"}); code != http.StatusOK {
			t.Fatalf("delivery %d: status = %d", i, code)
		}
	}
	x.waitFor("the chat message", func() bool { return len(x.userMessages()) >= 1 })
	time.Sleep(200 * time.Millisecond)
	if got := x.userMessages(); len(got) != 1 {
		t.Fatalf("a redelivered message_id produced %d chat messages: %v", len(got), got)
	}
	// A different message_id is a new message.
	x.deliver(EventText, "m-other", map[string]any{"message_type": "CHAT_TEXT", "text": "tin khác"})
	x.waitFor("the second message", func() bool { return len(x.userMessages()) == 2 })
}

func TestZaloE2EUnlinkedPersonGetsOneLinkPerMessage(t *testing.T) {
	x := newE2E(t, nil)
	for i := 0; i < 3; i++ {
		x.deliver(EventText, "m-unbound", map[string]any{"message_type": "CHAT_TEXT", "text": "chào"})
	}
	x.waitFor("the link", func() bool { return len(x.bot.sentTexts()) >= 1 })
	time.Sleep(300 * time.Millisecond)
	sent := x.bot.sentTexts()
	if len(sent) != 1 {
		t.Fatalf("a redelivered message got %d replies, want exactly 1: %v", len(sent), sent)
	}
	if !strings.Contains(sent[0], "https://app.example/zalo/bind?token=") {
		t.Fatalf("reply = %q, want a one-time link", sent[0])
	}
	if got := x.userMessages(); len(got) != 0 {
		t.Fatalf("an unlinked person's message became a chat turn: %v", got)
	}
	var tokens int
	x.f.QueryRow(t, `SELECT count(*) FROM channel_binding_token WHERE installation_id = $1`, x.inst.ID).Scan(&tokens)
	if tokens != 1 {
		t.Fatalf("binding tokens minted = %d, want 1", tokens)
	}
}

func TestZaloE2EVoiceStickerAndUnsupportedGetTheInvitationOnce(t *testing.T) {
	x := newE2E(t, nil)
	x.bind("zu-1")
	x.deliver(EventVoice, "m-v", map[string]any{"message_type": "CHAT_VOICE", "voice_url": "https://cdn.example/v.aac"})
	x.deliver(EventVoice, "m-v", map[string]any{"message_type": "CHAT_VOICE", "voice_url": "https://cdn.example/v.aac"})
	x.deliver(EventSticker, "m-s", map[string]any{"message_type": "CHAT_STICKER", "sticker": "s1"})
	x.deliver(EventUnsupported, "m-u", map[string]any{})
	sent := x.bot.sentTexts()
	if len(sent) != 3 {
		t.Fatalf("replies = %d, want 3 (one per distinct message): %v", len(sent), sent)
	}
	for _, s := range sent {
		if s != msgTypeText {
			t.Fatalf("reply = %q", s)
		}
	}
	if got := x.userMessages(); len(got) != 0 {
		t.Fatalf("non-text messages became chat turns: %v", got)
	}
}

func TestZaloE2EImageIsStoredAsAnAttachmentOnTheChatMessage(t *testing.T) {
	png := append([]byte("\x89PNG\r\n\x1a\n"), []byte("pixels")...)
	x := newE2E(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(png)
	})
	x.bind("zu-1")
	x.deliver(EventImage, "m-img", map[string]any{"message_type": "CHAT_PHOTO", "photo_url": x.cdn.URL + "/photo.png", "caption": "Ảnh hóa đơn"})
	var attachments int
	x.waitFor("the attachment", func() bool {
		x.f.QueryRow(t, `SELECT count(*) FROM attachment a JOIN chat_message cm ON cm.id = a.chat_message_id
			JOIN chat_session cs ON cs.id = cm.chat_session_id WHERE cs.workspace_id = $1`, x.f.WorkspaceID).Scan(&attachments)
		return attachments == 1
	})
	if got := x.userMessages(); len(got) != 1 || got[0] != "Ảnh hóa đơn" {
		t.Fatalf("messages = %v", got)
	}
	if len(x.storage.objects) != 1 {
		t.Fatalf("objects stored = %d", len(x.storage.objects))
	}
}

// ---- outbound: the agent's answer goes back to Zalo ----

func (x *e2e) completedTask(t *testing.T, content string) events.Event {
	t.Helper()
	f := x.f
	agent := util.UUIDToString(x.inst.AgentID)
	session := f.ChatSession(t, agent)
	binding := f.Insert(t, "channel_chat_session_binding", dbfx.Cols{"chat_session_id": session, "installation_id": x.inst.ID, "channel_type": "zalo", "channel_chat_id": "zu-1", "chat_type": "p2p"})
	taskID := f.Task(t, agent, dbfx.Cols{"chat_session_id": session, "status": "completed", "runtime_id": f.Runtime(t, "test runtime")})
	f.Exec(t, `UPDATE agent_task_queue SET chat_input_task_id = id WHERE id = $1`, taskID)
	f.Insert(t, "chat_message", dbfx.Cols{"chat_session_id": session, "role": "user", "content": "hello", "task_id": taskID, "channel_ingested": true})
	f.InsertNoID(t, "channel_task_delivery", dbfx.Cols{"task_id": taskID, "binding_id": binding, "installation_id": x.inst.ID, "channel_type": "zalo", "channel_chat_id": "zu-1", "chat_type": "p2p", "route_revision": 1, "config": dbfx.Raw("'{}'::jsonb")}, "task_id=$1", taskID)
	f.Cleanup(t, `DELETE FROM channel_reply_delivery WHERE turn_id=$1`, taskID)
	f.Cleanup(t, `DELETE FROM channel_outbound_message WHERE installation_id=$1`, x.inst.ID)
	return events.Event{Type: protocol.EventChatDone, WorkspaceID: f.WorkspaceID, ChatSessionID: session, TaskID: taskID, Payload: map[string]any{"content": content}}
}

func (x *e2e) outbound() *Outbound {
	return NewOutbound(x.q, x.box.Open, OutboundConfig{APIBase: x.bot.srv.URL, Logger: testLogger()})
}

func TestZaloE2EAnswerIsSentBackInMessagesOfAtMost2000CharactersSplitAtLines(t *testing.T) {
	x := newE2E(t, nil)
	line := strings.Repeat("c", 600)
	answer := strings.Join([]string{line, line, line, line, line, line, line}, "\n")
	ev := x.completedTask(t, answer)
	o := x.outbound()
	reply, err := o.prepareEvent(context.Background(), ev)
	if err != nil || reply == nil {
		t.Fatalf("prepareEvent = %v, %v", reply, err)
	}
	if err := o.deliverReply(context.Background(), *reply); err != nil {
		t.Fatal(err)
	}
	sent := x.bot.sentTexts()
	if len(sent) < 3 {
		t.Fatalf("messages = %d", len(sent))
	}
	for _, s := range sent {
		if utf8.RuneCountInString(s) > MaxMessageChars {
			t.Fatalf("a message has %d characters", utf8.RuneCountInString(s))
		}
	}
	if strings.Join(sent, "\n") != answer {
		t.Fatal("the pieces do not add up to the answer")
	}
	// Delivering the same event again sends nothing more.
	if err := o.deliverReply(context.Background(), *reply); err != nil {
		t.Fatal(err)
	}
	if again := len(x.bot.sentTexts()); again != len(sent) {
		t.Fatalf("a second delivery sent %d more messages", again-len(sent))
	}
}

func TestZaloE2EOutboundIgnoresTasksOfOtherChannels(t *testing.T) {
	x := newE2E(t, nil)
	ev := x.completedTask(t, "x")
	x.f.Exec(t, `UPDATE channel_task_delivery SET channel_type = 'telegram' WHERE task_id = $1`, ev.TaskID)
	reply, err := x.outbound().prepareEvent(context.Background(), ev)
	if err != nil || reply != nil {
		t.Fatalf("prepareEvent = %v, %v", reply, err)
	}
}

func TestZaloE2EOutboundRejectedTokenMarksTheInstallation(t *testing.T) {
	x := newE2E(t, nil)
	x.bot.respond = func(string, map[string]any) (int, string) {
		return http.StatusUnauthorized, `{"ok":false,"error_code":401,"description":"Unauthorized"}`
	}
	ev := x.completedTask(t, "answer")
	o := x.outbound()
	reply, _ := o.prepareEvent(context.Background(), ev)
	if err := o.deliverReply(context.Background(), *reply); err == nil {
		t.Fatal("a rejected token was reported as delivered")
	}
	inst, err := x.q.GetChannelInstallation(context.Background(), db.GetChannelInstallationParams{ID: x.inst.ID, ChannelType: string(TypeZalo)})
	if err != nil {
		t.Fatal(err)
	}
	if inst.Status != "revoked" || DecodePublicConfig(inst.Config).Error != ErrorTokenRejected {
		t.Fatalf("installation = %s / %q", inst.Status, DecodePublicConfig(inst.Config).Error)
	}
}

func TestZaloE2EOutboundSendsNothingWhileTheChannelIsOff(t *testing.T) {
	x := newE2E(t, nil)
	ev := x.completedTask(t, "answer")
	o := NewOutbound(x.q, x.box.Open, OutboundConfig{APIBase: x.bot.srv.URL, Logger: testLogger(), Enabled: func(context.Context) bool { return false }})
	if reply, err := o.prepareEvent(context.Background(), ev); err != nil || reply != nil {
		t.Fatalf("prepareEvent = %v, %v", reply, err)
	}
	if len(x.bot.sentTexts()) != 0 {
		t.Fatal("a disabled channel sent a message")
	}
}
