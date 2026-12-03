package modelgateway

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// staticCaps is a cap source that always answers the same caps.
type staticCaps Caps

func (s staticCaps) Caps(context.Context, string) (Caps, error) { return Caps(s), nil }

// capTable stands in for platform_model_cap: it answers what is set and counts the reads.
type capTable struct {
	mu    sync.Mutex
	caps  Caps
	err   error
	reads map[string]int
}

func (c *capTable) Caps(_ context.Context, ws string) (Caps, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.reads == nil {
		c.reads = map[string]int{}
	}
	c.reads[ws]++
	return c.caps, c.err
}

func (c *capTable) set(caps Caps) {
	c.mu.Lock()
	c.caps = caps
	c.mu.Unlock()
}

func (c *capTable) readCount(ws string) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.reads[ws]
}

// sourceGateway is a gateway whose caps come from src, in front of a counting upstream.
func sourceGateway(t *testing.T, src CapSource) (post func() *http.Response, upstreamCalls func() int) {
	t.Helper()
	var mu sync.Mutex
	calls := 0
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		calls++
		mu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, sseStream)
	}))
	t.Cleanup(up.Close)
	g, err := New(Deps{
		Verifier: fakeVerifier{testToken: {OwnerID: "u", WorkspaceID: wsA, NodeID: nodeA}},
		Store:    &memStore{},
		Caps:     src,
		Config:   Config{UpstreamURL: up.URL, UpstreamKey: fakeKey, Prices: testPrices},
		Log:      slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(g)
	t.Cleanup(srv.Close)
	post = func() *http.Response {
		req, _ := http.NewRequest(http.MethodPost, srv.URL+"/gateway/anthropic/v1/messages", strings.NewReader(requestBody))
		req.Header.Set("x-api-key", testToken)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return resp
	}
	return post, func() int { mu.Lock(); defer mu.Unlock(); return calls }
}

func TestGatewayRefusesWithNoCapSettingAndAcceptsOnceItIsSet(t *testing.T) {
	table := &capTable{}
	post, upstreamCalls := sourceGateway(t, table)

	resp := post()
	body := readAll(t, resp)
	if resp.StatusCode != http.StatusPaymentRequired || !strings.Contains(body, CapReachedMessage) {
		t.Fatalf("with no setting: %d %s, want 402 %s", resp.StatusCode, body, CapReachedMessage)
	}
	if n := upstreamCalls(); n != 0 {
		t.Fatalf("a refused call reached the provider (%d calls)", n)
	}

	table.set(Caps{WorkspaceMonthlyUSD: 1, GlobalDailyUSD: 10})
	resp = post()
	body = readAll(t, resp)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("with both caps set: %d %s, want 200", resp.StatusCode, body)
	}
	if n := upstreamCalls(); n != 1 {
		t.Fatalf("provider calls = %d, want 1", n)
	}

	// One of the two missing is still not configured.
	table.set(Caps{GlobalDailyUSD: 10})
	resp = post()
	readAll(t, resp)
	if resp.StatusCode != http.StatusPaymentRequired {
		t.Fatalf("with only the global cap: %d, want 402", resp.StatusCode)
	}
}

func TestGatewayFailsClosedWhenTheCapsCannotBeRead(t *testing.T) {
	table := &capTable{caps: Caps{WorkspaceMonthlyUSD: 1, GlobalDailyUSD: 10}, err: errors.New("db down")}
	post, upstreamCalls := sourceGateway(t, table)
	resp := post()
	body := readAll(t, resp)
	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503; %s", resp.StatusCode, body)
	}
	if strings.Contains(body, "db down") {
		t.Fatalf("the read error reached the client: %s", body)
	}
	if n := upstreamCalls(); n != 0 {
		t.Fatalf("a call went to the provider with unreadable caps (%d)", n)
	}
}

func TestNewRequiresACapSource(t *testing.T) {
	_, err := New(Deps{Verifier: fakeVerifier{}, Store: &memStore{}, Config: Config{UpstreamURL: "https://provider.example.test"}})
	if err == nil {
		t.Fatal("New accepted a gateway with no cap source")
	}
}

func TestCachedCapsReuseARead(t *testing.T) {
	table := &capTable{caps: Caps{WorkspaceMonthlyUSD: 1, GlobalDailyUSD: 10}}
	now := time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)
	c := NewCachedCaps(table, MaxCapAge, func() time.Time { return now })
	ctx := context.Background()

	for i := 0; i < 3; i++ {
		if got, err := c.Caps(ctx, wsA); err != nil || !got.Configured() {
			t.Fatalf("Caps = %+v, %v", got, err)
		}
	}
	if n := table.readCount(wsA); n != 1 {
		t.Fatalf("reads within the age = %d, want 1", n)
	}

	now = now.Add(MaxCapAge - time.Second)
	_, _ = c.Caps(ctx, wsA)
	if n := table.readCount(wsA); n != 1 {
		t.Fatalf("reads just inside the age = %d, want 1", n)
	}
	now = now.Add(2 * time.Second)
	_, _ = c.Caps(ctx, wsA)
	if n := table.readCount(wsA); n != 2 {
		t.Fatalf("reads past the age = %d, want 2", n)
	}

	// The workspace is part of the key: its own override may differ.
	_, _ = c.Caps(ctx, wsB)
	if n := table.readCount(wsB); n != 1 {
		t.Fatalf("reads of another workspace = %d, want 1", n)
	}
}

func TestCachedCapsNeverKeepMoreThanThirtySeconds(t *testing.T) {
	table := &capTable{caps: Caps{WorkspaceMonthlyUSD: 1, GlobalDailyUSD: 10}}
	now := time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)
	c := NewCachedCaps(table, time.Hour, func() time.Time { return now })
	_, _ = c.Caps(context.Background(), wsA)
	now = now.Add(31 * time.Second)
	_, _ = c.Caps(context.Background(), wsA)
	if n := table.readCount(wsA); n != 2 {
		t.Fatalf("reads after 31s with ttl=1h = %d, want 2", n)
	}
}

func TestCachedCapsDoNotKeepAnError(t *testing.T) {
	table := &capTable{err: errors.New("db down")}
	now := time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)
	c := NewCachedCaps(table, MaxCapAge, func() time.Time { return now })
	if _, err := c.Caps(context.Background(), wsA); err == nil {
		t.Fatal("the error was swallowed")
	}
	table.mu.Lock()
	table.err, table.caps = nil, Caps{WorkspaceMonthlyUSD: 1, GlobalDailyUSD: 10}
	table.mu.Unlock()
	got, err := c.Caps(context.Background(), wsA)
	if err != nil || !got.Configured() {
		t.Fatalf("after recovery: %+v, %v; the error was cached", got, err)
	}
}
