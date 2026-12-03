package zalo

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

// fakeToken is a made-up credential. Nothing in these tests reaches the real
// Zalo Bot API: every client points at an httptest server.
const fakeToken = "100200300:fake-secret-for-tests"

// walkErrorChain renders every error reachable from err, so a test can prove
// that no layer of the chain (not only the outermost Error()) carries a token.
func walkErrorChain(err error) string {
	var parts []string
	for err != nil {
		parts = append(parts, err.Error())
		err = errors.Unwrap(err)
	}
	return strings.Join(parts, " | ")
}

func TestZaloAPIGetMePostsToTokenPath(t *testing.T) {
	var gotMethod, gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod, gotPath = r.Method, r.URL.Path
		_, _ = w.Write([]byte(`{"ok":true,"result":{"id":"bot-1","account_name":"bot.demo","account_type":"BASIC"}}`))
	}))
	defer srv.Close()

	me, err := newAPIClient(srv.URL, fakeToken, srv.Client()).GetMe(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if gotMethod != http.MethodPost || gotPath != "/bot"+fakeToken+"/getMe" {
		t.Fatalf("request = %s %s", gotMethod, gotPath)
	}
	if me.ID != "bot-1" || me.Name != "bot.demo" {
		t.Fatalf("bot = %+v", me)
	}
}

func TestZaloAPIGetMeAcceptsNumericID(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"ok":true,"result":{"id":987654321,"display_name":"Demo"}}`))
	}))
	defer srv.Close()
	me, err := newAPIClient(srv.URL, fakeToken, srv.Client()).GetMe(context.Background())
	if err != nil || me.ID != "987654321" || me.Name != "Demo" {
		t.Fatalf("bot = %+v, err = %v", me, err)
	}
}

func TestZaloAPIErrorsNeverContainTheToken(t *testing.T) {
	cases := map[string]http.HandlerFunc{
		"description echoes the token": func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"ok":false,"error_code":401,"description":"bad token ` + fakeToken + ` for /bot` + fakeToken + `/getMe"}`))
		},
		"html error page": func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusBadGateway)
			_, _ = w.Write([]byte("<html>upstream " + fakeToken + " failed</html>"))
		},
		"server hangs up": func(w http.ResponseWriter, r *http.Request) {
			conn, _, _ := w.(http.Hijacker).Hijack()
			_ = conn.Close()
		},
	}
	for name, handler := range cases {
		t.Run(name, func(t *testing.T) {
			srv := httptest.NewServer(handler)
			defer srv.Close()
			_, err := newAPIClient(srv.URL, fakeToken, srv.Client()).GetMe(context.Background())
			if err == nil {
				t.Fatal("expected an error")
			}
			if chain := walkErrorChain(err); strings.Contains(chain, fakeToken) || strings.Contains(chain, "fake-secret") {
				t.Fatalf("error chain contains the token: %s", chain)
			}
		})
	}
}

func TestZaloAPITransportErrorNeverContainsTheToken(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	base := srv.URL
	srv.Close() // connection refused; net/http puts the full URL, token included, in this error

	_, err := newAPIClient(base, fakeToken, nil).GetMe(context.Background())
	if err == nil {
		t.Fatal("expected a transport error")
	}
	if chain := walkErrorChain(err); strings.Contains(chain, fakeToken) || strings.Contains(chain, "fake-secret") {
		t.Fatalf("error chain contains the token: %s", chain)
	}
	// Even the url.Error that net/http built, still reachable for
	// classification, must not hold the token.
	var ue *url.Error
	if errors.As(err, &ue) && strings.Contains(ue.URL, "fake-secret") {
		t.Fatalf("wrapped url.Error keeps the token: %s", ue.URL)
	}
}

func TestZaloAPICancellationStaysClassifiable(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	}))
	defer srv.Close()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := newAPIClient(srv.URL, fakeToken, srv.Client()).GetMe(ctx)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, want context.Canceled", err)
	}
}

func TestZaloAPIErrorCarriesCode(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"ok":false,"error_code":401,"description":"Unauthorized"}`))
	}))
	defer srv.Close()
	_, err := newAPIClient(srv.URL, fakeToken, srv.Client()).GetMe(context.Background())
	var ae *apiError
	if !errors.As(err, &ae) || ae.Code != http.StatusUnauthorized {
		t.Fatalf("error = %v, want *apiError with code 401", err)
	}
}

func TestZaloAPISendMessage(t *testing.T) {
	var body map[string]any
	var path string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.Path
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &body)
		_, _ = w.Write([]byte(`{"ok":true,"result":{"message_id":"m-42","date":1749632637199}}`))
	}))
	defer srv.Close()

	id, err := newAPIClient(srv.URL, fakeToken, srv.Client()).SendMessage(context.Background(), "chat-1", "xin chào")
	if err != nil || id != "m-42" {
		t.Fatalf("id = %q, err = %v", id, err)
	}
	if path != "/bot"+fakeToken+"/sendMessage" || body["chat_id"] != "chat-1" || body["text"] != "xin chào" {
		t.Fatalf("path = %s body = %v", path, body)
	}
}

func TestZaloAPISendMessageRefusesBadLengthBeforeNetwork(t *testing.T) {
	called := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { called = true }))
	defer srv.Close()
	api := newAPIClient(srv.URL, fakeToken, srv.Client())

	if _, err := api.SendMessage(context.Background(), "c", ""); !errors.Is(err, ErrMessageLength) {
		t.Fatalf("empty text error = %v", err)
	}
	// 2000 characters is the limit; Vietnamese letters are multi-byte, so a
	// byte count would refuse text Zalo accepts.
	if _, err := api.SendMessage(context.Background(), "c", strings.Repeat("ế", MaxMessageChars+1)); !errors.Is(err, ErrMessageLength) {
		t.Fatalf("long text error = %v", err)
	}
	if called {
		t.Fatal("an invalid message reached the network")
	}
}

func TestZaloAPISendMessageAcceptsExactLimitOfMultibyteText(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"ok":true,"result":{"message_id":"m"}}`))
	}))
	defer srv.Close()
	if _, err := newAPIClient(srv.URL, fakeToken, srv.Client()).SendMessage(context.Background(), "c", strings.Repeat("ế", MaxMessageChars)); err != nil {
		t.Fatal(err)
	}
}

func TestZaloAPIGetUpdates(t *testing.T) {
	t.Run("one event", func(t *testing.T) {
		var body map[string]any
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			raw, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(raw, &body)
			_, _ = w.Write([]byte(`{"ok":true,"result":{"event_name":"message.text.received","message":{"message_id":"m1","date":1,"from":{"id":"u1","display_name":"Ted","is_bot":false},"chat":{"id":"c1","chat_type":"PRIVATE"},"text":"Xin chào"}}}`))
		}))
		defer srv.Close()
		up, err := newAPIClient(srv.URL, fakeToken, srv.Client()).GetUpdates(context.Background(), 30)
		if err != nil || up == nil {
			t.Fatalf("update = %+v, err = %v", up, err)
		}
		if up.EventName != "message.text.received" || up.Message == nil || up.Message.Text != "Xin chào" ||
			up.Message.From == nil || up.Message.From.ID != "u1" || up.Message.Chat.ID != "c1" {
			t.Fatalf("update = %+v", up)
		}
		if body["timeout"] != float64(30) {
			t.Fatalf("timeout param = %v", body["timeout"])
		}
	})
	t.Run("nothing new", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(`{"ok":true,"result":null}`))
		}))
		defer srv.Close()
		up, err := newAPIClient(srv.URL, fakeToken, srv.Client()).GetUpdates(context.Background(), 1)
		if err != nil || up != nil {
			t.Fatalf("update = %+v, err = %v, want nil, nil", up, err)
		}
	})
}

func TestZaloAPISetWebhookSendsURLAndSecret(t *testing.T) {
	var body map[string]any
	var path string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.Path
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &body)
		_, _ = w.Write([]byte(`{"ok":true,"result":{"url":"https://hooks.example/z","verification":{"ok":false,"outcome":"webhook.unreachable"}}}`))
	}))
	defer srv.Close()
	err := newAPIClient(srv.URL, fakeToken, srv.Client()).SetWebhook(context.Background(), "https://hooks.example/z", "0123456789abcdef")
	if err != nil {
		t.Fatalf("a saved webhook whose probe failed is still saved: %v", err)
	}
	if path != "/bot"+fakeToken+"/setWebhook" || body["url"] != "https://hooks.example/z" || body["secret_token"] != "0123456789abcdef" {
		t.Fatalf("path = %s body = %v", path, body)
	}
}
