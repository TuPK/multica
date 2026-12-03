package zalo

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/TuPK/multica/server/internal/integrations/channel"
	"github.com/TuPK/multica/server/internal/integrations/channel/engine"
	"github.com/TuPK/multica/server/internal/util/secretbox"
	db "github.com/TuPK/multica/server/pkg/db/generated"
)

// testWebhookSecret and fakeToken are made-up values. Every client in these
// tests points at an httptest server; nothing reaches the real Bot API.
const testWebhookSecret = "whsec-0123456789abcdef"

type botCall struct {
	Method string
	Body   map[string]any
}

// fakeBotServer is a stand-in for the Zalo Bot API. respond may be replaced to
// script an answer for one method.
type fakeBotServer struct {
	srv      *httptest.Server
	mu       sync.Mutex
	recorded []botCall
	respond  func(method string, body map[string]any) (status int, payload string)
	seq      int
}

func newFakeBotServer(t *testing.T) *fakeBotServer {
	t.Helper()
	f := &fakeBotServer{}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var body map[string]any
		_ = json.Unmarshal(raw, &body)
		method := r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]
		if !strings.HasPrefix(r.URL.Path, "/bot"+fakeToken+"/") {
			t.Errorf("unexpected path %q", r.URL.Path)
		}
		f.mu.Lock()
		f.recorded = append(f.recorded, botCall{Method: method, Body: body})
		f.seq++
		seq := f.seq
		respond := f.respond
		f.mu.Unlock()
		status, payload := http.StatusOK, ""
		if respond != nil {
			status, payload = respond(method, body)
		}
		if payload == "" {
			switch method {
			case "sendMessage":
				payload = fmt.Sprintf(`{"ok":true,"result":{"message_id":"out-%d"}}`, seq)
			default:
				payload = `{"ok":true,"result":null}`
			}
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(payload))
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeBotServer) calls(method string) []botCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []botCall
	for _, c := range f.recorded {
		if c.Method == method {
			out = append(out, c)
		}
	}
	return out
}

func (f *fakeBotServer) sentTexts() []string {
	var out []string
	for _, c := range f.calls("sendMessage") {
		out = append(out, fmt.Sprint(c.Body["text"]))
	}
	return out
}

// fakeStore is an in-memory installation store.
type fakeStore struct {
	mu      sync.Mutex
	rows    map[pgtype.UUID]db.ChannelInstallation
	statusW []db.SetChannelInstallationStatusParams
}

func newFakeStore(rows ...db.ChannelInstallation) *fakeStore {
	s := &fakeStore{rows: map[pgtype.UUID]db.ChannelInstallation{}}
	for _, r := range rows {
		s.rows[r.ID] = r
	}
	return s
}

func (s *fakeStore) GetChannelInstallation(_ context.Context, p db.GetChannelInstallationParams) (db.ChannelInstallation, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	row, ok := s.rows[p.ID]
	if !ok || row.ChannelType != p.ChannelType {
		return db.ChannelInstallation{}, pgx.ErrNoRows
	}
	return row, nil
}

func (s *fakeStore) SetChannelInstallationConfig(_ context.Context, p db.SetChannelInstallationConfigParams) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	row := s.rows[p.ID]
	row.Config = p.Config
	s.rows[p.ID] = row
	return nil
}

func (s *fakeStore) SetChannelInstallationStatus(_ context.Context, p db.SetChannelInstallationStatusParams) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	row := s.rows[p.ID]
	row.Status = p.Status
	s.rows[p.ID] = row
	s.statusW = append(s.statusW, p)
	return nil
}

func (s *fakeStore) get(id pgtype.UUID) db.ChannelInstallation {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.rows[id]
}

// testInstallation builds an active installation row whose token (and webhook
// secret, when the mode is webhook) are sealed with box.
func testInstallation(t *testing.T, box *secretbox.Box, mode string) db.ChannelInstallation {
	t.Helper()
	seal := func(s string) string {
		sealed, err := box.Seal([]byte(s))
		if err != nil {
			t.Fatal(err)
		}
		return base64.StdEncoding.EncodeToString(sealed)
	}
	cfg := installConfig{AppID: "bot-77", BotName: "bot.demo", Mode: mode, BotTokenEncrypted: seal(fakeToken)}
	if mode == ModeWebhook {
		cfg.WebhookSecretEncrypted = seal(testWebhookSecret)
	}
	raw, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return db.ChannelInstallation{
		ID: testUUID(1), WorkspaceID: testUUID(2), AgentID: testUUID(3),
		ChannelType: string(TypeZalo), Status: "active", Config: raw,
	}
}

// memDedup is an in-memory noticeDedup.
type memDedup struct {
	mu   sync.Mutex
	seen map[string]bool
}

func (d *memDedup) Claim(_ context.Context, inst pgtype.UUID, messageID string) (pgtype.UUID, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.seen == nil {
		d.seen = map[string]bool{}
	}
	key := fmt.Sprintf("%x/%s", inst.Bytes, messageID)
	if d.seen[key] {
		return pgtype.UUID{}, engine.ErrDuplicate
	}
	d.seen[key] = true
	return testUUID(9), nil
}

func (d *memDedup) Mark(context.Context, pgtype.UUID, string, pgtype.UUID) error { return nil }

func (d *memDedup) Release(_ context.Context, inst pgtype.UUID, messageID string, _ pgtype.UUID) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	delete(d.seen, fmt.Sprintf("%x/%s", inst.Bytes, messageID))
	return nil
}

// recordingHandler is a channel.InboundHandler that keeps what it was given.
type recordingHandler struct {
	mu   sync.Mutex
	msgs []channel.InboundMessage
	// block, when set, holds every call until it is closed.
	block chan struct{}
	got   chan struct{}
}

func newRecordingHandler() *recordingHandler { return &recordingHandler{got: make(chan struct{}, 16)} }

func (h *recordingHandler) Handle(_ context.Context, m channel.InboundMessage) error {
	h.got <- struct{}{}
	if h.block != nil {
		<-h.block
	}
	h.mu.Lock()
	h.msgs = append(h.msgs, m)
	h.mu.Unlock()
	return nil
}

func (h *recordingHandler) messages() []channel.InboundMessage {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]channel.InboundMessage(nil), h.msgs...)
}

func textUpdate(messageID, text string) Update {
	return Update{EventName: EventText, Message: &Message{
		MessageID: messageID, MessageType: "CHAT_TEXT", Text: text,
		From: &User{ID: "user-1", DisplayName: "Ted"}, Chat: Chat{ID: "user-1", ChatType: "PRIVATE"},
	}}
}

func eventUpdate(event, messageID string) Update {
	u := textUpdate(messageID, "")
	u.EventName = event
	return u
}
