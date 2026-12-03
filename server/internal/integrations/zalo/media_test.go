package zalo

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/TuPK/multica/server/internal/integrations/channel"
	"github.com/TuPK/multica/server/internal/integrations/channel/engine"
)

type memStorage struct {
	mu      sync.Mutex
	objects map[string][]byte
	types   map[string]string
}

func (s *memStorage) Upload(_ context.Context, key string, data []byte, contentType, _ string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.objects == nil {
		s.objects, s.types = map[string][]byte{}, map[string]string{}
	}
	s.objects[key] = data
	s.types[key] = contentType
	return s.ObjectURL(key), nil
}
func (s *memStorage) ObjectURL(key string) string                              { return "https://objects.invalid/" + key }
func (s *memStorage) KeyFromURL(string) string                                 { return "" }
func (s *memStorage) GetReader(context.Context, string) (io.ReadCloser, error) { return nil, io.EOF }

type memLedger struct {
	mu   sync.Mutex
	keys []string
}

func (l *memLedger) RecordPendingMediaObject(_ context.Context, p engine.RecordPendingMediaObjectParams) (bool, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.keys = append(l.keys, p.StorageKey)
	return true, nil
}

func imageInbound(t *testing.T, photoURL string) channel.InboundMessage {
	t.Helper()
	raw, _ := json.Marshal(zaloRawEvent{BotID: "bot-77", EventType: EventImage, Media: []inboundMedia{{URL: photoURL, Kind: channel.MsgTypeImage}}})
	return channel.InboundMessage{
		MessageID: "m-img", Type: channel.MsgTypeImage, Text: "[Image]", Raw: raw,
		Source: channel.Source{ChannelType: TypeZalo, ChatID: "user-1", SenderID: "user-1", ChatType: channel.ChatTypeP2P},
	}
}

// mediaRig serves an image from a local server. The resolver's URL check is
// replaced because httptest listens on loopback over plain HTTP, which the real
// check refuses (see TestZaloMediaURLCheckRefusesNonPublicTargets).
type mediaRig struct {
	resolver engine.MediaResolver
	storage  *memStorage
	ledger   *memLedger
	cdn      *httptest.Server
	bot      *fakeBotServer
	inst     engine.ResolvedInstallation
}

func newMediaRig(t *testing.T, serve http.HandlerFunc) *mediaRig {
	t.Helper()
	box := testBox(t)
	r := &mediaRig{storage: &memStorage{}, ledger: &memLedger{}, bot: newFakeBotServer(t)}
	r.cdn = httptest.NewServer(serve)
	t.Cleanup(r.cdn.Close)
	row := testInstallation(t, box, ModePolling)
	r.inst = engine.ResolvedInstallation{ID: row.ID, WorkspaceID: row.WorkspaceID, AgentID: row.AgentID, Active: true, Platform: row}
	m := newMediaResolver(r.storage, r.ledger, ChannelDeps{Decrypt: box.Open, APIBase: r.bot.srv.URL, Logger: testLogger()}, r.cdn.Client(), func(string) error { return nil })
	r.resolver = m
	return r
}

func TestZaloImageIsDownloadedAndStoredAsMedia(t *testing.T) {
	png := append([]byte("\x89PNG\r\n\x1a\n"), []byte("not really a png")...)
	var sawAuth string
	rig := newMediaRig(t, func(w http.ResponseWriter, r *http.Request) {
		sawAuth = r.Header.Get("Authorization") + r.Header.Get("X-Bot-Api-Secret-Token")
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(png)
	})
	msg := imageInbound(t, rig.cdn.URL+"/p/photo")
	if !rig.resolver.HasMedia(msg) {
		t.Fatal("HasMedia = false for an image message")
	}
	chatMessageID := testUUID(7)
	out := rig.resolver.ResolveMedia(context.Background(), rig.inst, engine.ResolvedIdentity{}, pgtype.UUID{}, chatMessageID, msg)
	if len(out.MediaRefs) != 1 {
		t.Fatalf("media refs = %d, want 1", len(out.MediaRefs))
	}
	ref := out.MediaRefs[0]
	if ref.Type != channel.MsgTypeImage || ref.MimeType != "image/png" || ref.SizeBytes != int64(len(png)) || !strings.HasSuffix(ref.Filename, ".png") {
		t.Fatalf("ref = %+v", ref)
	}
	if got := rig.storage.objects[ref.StorageKey]; string(got) != string(png) {
		t.Fatalf("stored bytes differ (%d bytes)", len(got))
	}
	if len(rig.ledger.keys) != 1 || rig.ledger.keys[0] != ref.StorageKey {
		t.Fatalf("intent ledger = %v, want the stored key recorded first", rig.ledger.keys)
	}
	if sawAuth != "" {
		t.Fatalf("the bot token or secret was sent to the media host: %q", sawAuth)
	}
	if len(rig.bot.sentTexts()) != 0 {
		t.Fatalf("a good download sent a notice: %v", rig.bot.sentTexts())
	}
}

func TestZaloMediaThatIsNotAnImageOrIsTooLargeIsNotStoredAndTheSenderIsTold(t *testing.T) {
	cases := map[string]http.HandlerFunc{
		"html page": func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write([]byte("<html>hi</html>"))
		},
		"too large": func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "image/jpeg")
			buf := make([]byte, 1<<20)
			for i := 0; i <= maxMediaBytes>>20; i++ {
				_, _ = w.Write(buf)
			}
		},
		"not found": func(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) },
	}
	for name, serve := range cases {
		t.Run(name, func(t *testing.T) {
			rig := newMediaRig(t, serve)
			out := rig.resolver.ResolveMedia(context.Background(), rig.inst, engine.ResolvedIdentity{}, pgtype.UUID{}, testUUID(7), imageInbound(t, rig.cdn.URL+"/p"))
			if len(out.MediaRefs) != 0 || len(rig.storage.objects) != 0 {
				t.Fatalf("stored something: refs=%d objects=%d", len(out.MediaRefs), len(rig.storage.objects))
			}
			if got := rig.bot.sentTexts(); len(got) != 1 || got[0] != msgMediaUnavailable {
				t.Fatalf("notice = %v", got)
			}
		})
	}
}

func TestZaloMediaURLCheckRefusesNonPublicTargets(t *testing.T) {
	for _, u := range []string{
		"http://cdn.example/p.jpg",
		"https://127.0.0.1/p.jpg",
		"https://localhost/p.jpg",
		"https://10.0.0.5/p.jpg",
		"https://169.254.169.254/latest",
		"https://[::1]/p.jpg",
		"https://user:pw@cdn.example/p.jpg",
		"ftp://cdn.example/p.jpg",
		"",
	} {
		if err := requirePublicHTTPS(u); err == nil {
			t.Errorf("%q was accepted", u)
		}
	}
	if err := requirePublicHTTPS("https://cdn.example.com/p.jpg"); err != nil {
		t.Errorf("a public https URL was refused: %v", err)
	}
}

func TestZaloMediaDialGuardRefusesPrivateAddresses(t *testing.T) {
	for _, addr := range []string{"127.0.0.1:443", "10.1.2.3:443", "192.168.0.9:443", "169.254.169.254:80", "100.64.0.1:443", "[::1]:443", "[fd00::1]:443", "[::ffff:127.0.0.1]:443", "0.0.0.0:443"} {
		if err := refuseNonPublic("tcp", addr, nil); err == nil {
			t.Errorf("%s was allowed", addr)
		}
	}
	if err := refuseNonPublic("tcp", "93.184.216.34:443", nil); err != nil {
		t.Errorf("a public address was refused: %v", err)
	}
}
