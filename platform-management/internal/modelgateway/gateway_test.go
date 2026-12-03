package modelgateway

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/TuPK/multica/platform-management/internal/fleet"
)

const (
	fakeKey   = "fake-provider-key-7d3f9a1c"
	testToken = "mcn_fake-node-token-0001"
	wsA       = "00000000-0000-0000-0000-0000000000a1"
	wsB       = "00000000-0000-0000-0000-0000000000b2"
	nodeA     = "00000000-0000-0000-0000-0000000000c1"
	nodeB     = "00000000-0000-0000-0000-0000000000c2"
	testModel = "fake-model"
)

type fakeVerifier map[string]fleet.Identity

func (v fakeVerifier) VerifyToken(_ context.Context, plain string, _ time.Time) (fleet.Identity, string, error) {
	if id, ok := v[plain]; ok {
		return id, "", nil
	}
	return fleet.Identity{}, fleet.ReasonNotFound, nil
}

// memStore keeps usage in memory, summed the way platform_model_usage is.
type memStore struct {
	mu   sync.Mutex
	rows []Usage
}

func (m *memStore) WorkspaceMonthMicroUSD(_ context.Context, ws string, at time.Time) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	from, to := monthRange(at)
	var sum int64
	for _, u := range m.rows {
		if u.WorkspaceID == ws && !u.Day.Before(from) && u.Day.Before(to) {
			sum += u.CostMicroUSD
		}
	}
	return sum, nil
}

func (m *memStore) GlobalDayMicroUSD(_ context.Context, at time.Time) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var sum int64
	for _, u := range m.rows {
		if u.Day.Equal(dayOf(at)) {
			sum += u.CostMicroUSD
		}
	}
	return sum, nil
}

func (m *memStore) AddUsage(_ context.Context, u Usage) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.rows = append(m.rows, u)
	return nil
}

// waitRows waits for n usage rows: the gateway writes usage after the last byte
// of a response with a length, so the client can be done a moment earlier.
func (m *memStore) waitRows(t *testing.T, n int) []Usage {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for len(m.snapshot()) < n && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	return m.snapshot()
}

func (m *memStore) snapshot() []Usage {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]Usage(nil), m.rows...)
}

// syncBuffer is a log sink the test reads while the handler writes.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

type harness struct {
	t        *testing.T
	gateway  *httptest.Server
	store    *memStore
	logs     *syncBuffer
	upstream *httptest.Server
	calls    int
	mu       sync.Mutex
	lastReq  http.Header
	lastBody string
	handler  http.HandlerFunc
}

func (h *harness) upstreamCalls() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.calls
}

// price is per million tokens: 1 USD per input token, 5 per output token, 0.5
// per cache read token, 2 per cache write token, in micro-USD per token.
var testPrices = Prices{testModel: {Input: 1, Output: 5, CacheRead: 0.5, CacheWrite: 2}}

var defaultCaps = Caps{WorkspaceMonthlyUSD: 1, GlobalDailyUSD: 10}

func newHarness(t *testing.T, caps Caps, up http.HandlerFunc) *harness {
	t.Helper()
	h := &harness{t: t, store: &memStore{}, logs: &syncBuffer{}, handler: up}
	h.upstream = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		h.mu.Lock()
		h.calls++
		h.lastReq, h.lastBody = r.Header.Clone(), string(b)
		h.mu.Unlock()
		h.handler(w, r)
	}))
	t.Cleanup(h.upstream.Close)
	g, err := New(Deps{
		Verifier: fakeVerifier{
			testToken:       {OwnerID: "u", WorkspaceID: wsA, NodeID: nodeA},
			"mcn_other-tok": {OwnerID: "u", WorkspaceID: wsB, NodeID: nodeB},
		},
		Store:  h.store,
		Caps:   staticCaps(caps),
		Config: Config{UpstreamURL: h.upstream.URL, UpstreamKey: fakeKey, Prices: testPrices},
		Log:    slog.New(slog.NewTextHandler(h.logs, &slog.HandlerOptions{Level: slog.LevelDebug})),
	})
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.Handle(Pattern, g)
	h.gateway = httptest.NewServer(mux)
	t.Cleanup(h.gateway.Close)
	return h
}

func (h *harness) post(token, body string) *http.Response {
	h.t.Helper()
	req, _ := http.NewRequest(http.MethodPost, h.gateway.URL+"/gateway/anthropic/v1/messages", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("anthropic-version", "2023-06-01")
	if token != "" {
		req.Header.Set("x-api-key", token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		h.t.Fatal(err)
	}
	return resp
}

func readAll(t *testing.T, resp *http.Response) string {
	t.Helper()
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

const requestBody = `{"model":"fake-model","max_tokens":16,"stream":true,"messages":[{"role":"user","content":"SECRET-PROMPT-TEXT"}]}`

// sseStream is a stream in the shape the fleet spike recorded: usage in
// message_start, cumulative output_tokens in message_delta.
const sseStream = "event: message_start\n" +
	`data: {"type":"message_start","message":{"id":"m1","usage":{"input_tokens":12,"cache_read_input_tokens":4,"cache_creation_input_tokens":2,"output_tokens":1}}}` + "\n\n" +
	"event: content_block_delta\n" +
	`data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"SECRET-REPLY-TEXT"}}` + "\n\n" +
	"event: message_delta\n" +
	`data: {"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":3}}` + "\n\n" +
	"event: message_delta\n" +
	`data: {"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":5}}` + "\n\n" +
	"event: message_stop\n" + `data: {"type":"message_stop"}` + "\n\n"

func sseUpstream(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/event-stream")
	_, _ = io.WriteString(w, sseStream)
}

func TestProviderKeyIsOnlyOnTheOutboundRequest(t *testing.T) {
	h := newHarness(t, defaultCaps, func(w http.ResponseWriter, r *http.Request) {
		sseUpstream(w, r)
	})
	req, _ := http.NewRequest(http.MethodPost, h.gateway.URL+"/gateway/anthropic/v1/messages?beta=true", strings.NewReader(requestBody))
	req.Header.Set("x-api-key", testToken)
	req.Header.Set("Authorization", "Bearer "+testToken)
	req.Header.Set("Cookie", "session=abc")
	req.Header.Set("anthropic-beta", "tools-2024")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body := readAll(t, resp)

	if got := h.lastReq.Get("x-api-key"); got != fakeKey {
		t.Fatalf("outbound x-api-key = %q, want the provider key", got)
	}
	if got := h.lastReq.Get("Authorization"); got != "" {
		t.Fatalf("outbound Authorization = %q, want none", got)
	}
	if h.lastReq.Get("Cookie") != "" {
		t.Fatal("the client's cookie reached the provider")
	}
	if h.lastReq.Get("anthropic-beta") != "tools-2024" {
		t.Fatal("anthropic-beta was not forwarded")
	}
	for name, vs := range h.lastReq {
		for _, v := range vs {
			if strings.Contains(v, testToken) {
				t.Fatalf("the node token is in outbound header %s", name)
			}
		}
	}
	if strings.Contains(h.lastBody, testToken) || h.lastBody != requestBody {
		t.Fatal("the outbound body is not the client's body")
	}
	for name, vs := range resp.Header {
		for _, v := range vs {
			if strings.Contains(v, fakeKey) {
				t.Fatalf("the key is in response header %s", name)
			}
		}
	}
	if strings.Contains(body, fakeKey) {
		t.Fatal("the key is in the response body")
	}
	for _, secret := range []string{fakeKey, testToken} {
		if strings.Contains(h.logs.String(), secret) {
			t.Fatalf("a secret is in the log:\n%s", h.logs.String())
		}
	}
}

func TestProviderKeyIsCutFromUpstreamErrorsAndFailures(t *testing.T) {
	h := newHarness(t, defaultCaps, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Echo", r.Header.Get("x-api-key"))
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"error":{"message":"bad key `+r.Header.Get("x-api-key")+`"}}`)
	})
	resp := h.post(testToken, requestBody)
	body := readAll(t, resp)
	if resp.StatusCode != http.StatusUnauthorized || strings.Contains(body, fakeKey) || resp.Header.Get("X-Echo") != "" {
		t.Fatalf("status %d, body %q, X-Echo %q: the key leaked or the status changed", resp.StatusCode, body, resp.Header.Get("X-Echo"))
	}

	h.upstream.Close() // the provider is down
	resp = h.post(testToken, requestBody)
	body = readAll(t, resp)
	if resp.StatusCode != http.StatusBadGateway || strings.Contains(body, fakeKey) {
		t.Fatalf("status %d body %q, want a 502 without the key", resp.StatusCode, body)
	}
	if strings.Contains(h.logs.String(), fakeKey) {
		t.Fatalf("the key is in the log:\n%s", h.logs.String())
	}
}

func TestInvalidTokenIs401AndNothingIsForwarded(t *testing.T) {
	h := newHarness(t, defaultCaps, sseUpstream)
	for _, tok := range []string{"", "mcn_unknown", "mul_not-a-node-token"} {
		resp := h.post(tok, requestBody)
		if resp.StatusCode != http.StatusUnauthorized {
			t.Errorf("token %q: status %d, want 401", tok, resp.StatusCode)
		}
		resp.Body.Close()
	}
	if h.upstreamCalls() != 0 {
		t.Fatal("a call with an invalid token reached the provider")
	}
}

func TestChunksReachTheClientBeforeTheUpstreamStreamEnds(t *testing.T) {
	release := make(chan struct{})
	h := newHarness(t, defaultCaps, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "event: ping\ndata: {\"type\":\"ping\"}\n\n")
		w.(http.Flusher).Flush()
		select {
		case <-release:
		case <-r.Context().Done():
		}
		_, _ = io.WriteString(w, "event: message_stop\ndata: {\"type\":\"message_stop\"}\n\n")
	})
	resp := h.post(testToken, requestBody)
	defer resp.Body.Close()

	got := make(chan string, 1)
	go func() {
		buf := make([]byte, 256)
		n, _ := resp.Body.Read(buf)
		got <- string(buf[:n])
	}()
	select {
	case first := <-got:
		if !strings.Contains(first, "ping") {
			t.Fatalf("first chunk = %q", first)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("no chunk reached the client while the upstream stream was still open")
	}
	close(release)
	rest, _ := io.ReadAll(resp.Body)
	if !strings.Contains(string(rest), "message_stop") {
		t.Fatalf("rest = %q", rest)
	}
}

func TestUsageTakesStartInputAndTheLastDeltaOutputOnce(t *testing.T) {
	h := newHarness(t, defaultCaps, func(w http.ResponseWriter, r *http.Request) {
		// Split the stream at arbitrary points, mid-line, so the reader has to
		// carry partial lines between chunks.
		w.Header().Set("Content-Type", "text/event-stream")
		for i := 0; i < len(sseStream); i += 7 {
			end := min(i+7, len(sseStream))
			_, _ = io.WriteString(w, sseStream[i:end])
			w.(http.Flusher).Flush()
		}
	})
	body := readAll(t, h.post(testToken, requestBody))
	if body != sseStream {
		t.Fatalf("the stream was altered:\n%q", body)
	}
	rows := h.store.waitRows(t, 1)
	if len(rows) != 1 {
		t.Fatalf("usage rows = %d, want 1", len(rows))
	}
	u := rows[0]
	// 12 input, 4 cache read, 2 cache write, and output 5 (the last delta: not
	// 1+3+5, not 3+5).
	if u.Input != 12 || u.Output != 5 || u.CacheRead != 4 || u.CacheWrite != 2 {
		t.Fatalf("usage = %+v, want input 12, output 5, cache read 4, cache write 2", u)
	}
	// 12*1 + 5*5 + 4*0.5 + 2*2 = 43 micro-USD
	if u.CostMicroUSD != 43 {
		t.Fatalf("cost = %d micro-USD, want 43", u.CostMicroUSD)
	}
	if u.WorkspaceID != wsA || u.NodeID != nodeA || !u.Day.Equal(dayOf(time.Now())) {
		t.Fatalf("usage keys = %+v", u)
	}
}

func TestUsageOfAResponseThatIsNotAStream(t *testing.T) {
	h := newHarness(t, defaultCaps, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"id":"m1","usage":{"input_tokens":7,"output_tokens":9}}`)
	})
	readAll(t, h.post(testToken, strings.Replace(requestBody, `"stream":true`, `"stream":false`, 1)))
	rows := h.store.waitRows(t, 1)
	if len(rows) != 1 || rows[0].Input != 7 || rows[0].Output != 9 || rows[0].CostMicroUSD != 52 {
		t.Fatalf("rows = %+v, want input 7, output 9, cost 52", rows)
	}
}

func TestUsageOfAStreamTheClientAbandonsIsStillRecorded(t *testing.T) {
	release := make(chan struct{})
	h := newHarness(t, defaultCaps, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, sseStream[:strings.Index(sseStream, "event: message_delta")])
		w.(http.Flusher).Flush()
		select {
		case <-release:
		case <-r.Context().Done():
		}
	})
	defer close(release)
	ctx, cancel := context.WithCancel(context.Background())
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, h.gateway.URL+"/gateway/anthropic/v1/messages", strings.NewReader(requestBody))
	req.Header.Set("x-api-key", testToken)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = resp.Body.Read(make([]byte, 64))
	cancel()
	deadline := time.Now().Add(3 * time.Second)
	for len(h.store.snapshot()) == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	rows := h.store.snapshot()
	if len(rows) != 1 || rows[0].Input != 12 || rows[0].Output != 1 {
		t.Fatalf("rows = %+v, want the usage seen so far: input 12, output 1", rows)
	}
}

func refuses402(t *testing.T, resp *http.Response) {
	t.Helper()
	body := readAll(t, resp)
	if resp.StatusCode != http.StatusPaymentRequired {
		t.Fatalf("status = %d, want 402; body %q", resp.StatusCode, body)
	}
	if !strings.Contains(body, `"type":"billing_error"`) || !strings.Contains(body, `"message":"model_cap_reached"`) {
		t.Fatalf("body = %q, want a billing_error model_cap_reached", body)
	}
}

func TestWorkspaceOverItsMonthlyCapGets402(t *testing.T) {
	h := newHarness(t, Caps{WorkspaceMonthlyUSD: 1, GlobalDailyUSD: 100}, sseUpstream)
	_ = h.store.AddUsage(context.Background(), Usage{WorkspaceID: wsA, NodeID: nodeA, Day: dayOf(time.Now()), CostMicroUSD: 1_000_000})
	refuses402(t, h.post(testToken, requestBody))
	if h.upstreamCalls() != 0 {
		t.Fatal("a refused call reached the provider")
	}
	// Another workspace is not affected.
	resp := h.post("mcn_other-tok", requestBody)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("other workspace: status %d, want 200", resp.StatusCode)
	}
	readAll(t, resp)
}

func TestUsageOfAnEarlierMonthDoesNotCount(t *testing.T) {
	h := newHarness(t, Caps{WorkspaceMonthlyUSD: 1, GlobalDailyUSD: 100}, sseUpstream)
	from, _ := monthRange(time.Now())
	_ = h.store.AddUsage(context.Background(), Usage{WorkspaceID: wsA, NodeID: nodeA, Day: from.AddDate(0, 0, -1), CostMicroUSD: 5_000_000})
	resp := h.post(testToken, requestBody)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d, want 200", resp.StatusCode)
	}
	readAll(t, resp)
}

func TestGlobalDailyCapGets402(t *testing.T) {
	h := newHarness(t, Caps{WorkspaceMonthlyUSD: 100, GlobalDailyUSD: 1}, sseUpstream)
	_ = h.store.AddUsage(context.Background(), Usage{WorkspaceID: wsB, NodeID: nodeB, Day: dayOf(time.Now()), CostMicroUSD: 1_000_000})
	refuses402(t, h.post(testToken, requestBody))
	if h.upstreamCalls() != 0 {
		t.Fatal("a refused call reached the provider")
	}
}

func TestCapsNotConfiguredRefuseEveryRequest(t *testing.T) {
	for name, caps := range map[string]Caps{
		"none":             {},
		"no workspace cap": {GlobalDailyUSD: 10},
		"no global cap":    {WorkspaceMonthlyUSD: 10},
		"negative":         {WorkspaceMonthlyUSD: -1, GlobalDailyUSD: 10},
	} {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t, caps, sseUpstream)
			refuses402(t, h.post(testToken, requestBody))
			if h.upstreamCalls() != 0 {
				t.Fatal("a refused call reached the provider")
			}
		})
	}
}

func TestModelWithoutAPriceIsRefusedWithItsOwnReason(t *testing.T) {
	h := newHarness(t, defaultCaps, sseUpstream)
	resp := h.post(testToken, strings.Replace(requestBody, "fake-model", "unpriced-model", 1))
	body := readAll(t, resp)
	if resp.StatusCode == http.StatusOK || resp.StatusCode == http.StatusPaymentRequired {
		t.Fatalf("status = %d, want a refusal that is not a cap", resp.StatusCode)
	}
	if strings.Contains(body, CapReachedMessage) || strings.Contains(body, ReasonPriceUnconfigured) {
		t.Fatalf("body %q tells the client a cap or the price reason", body)
	}
	if !strings.Contains(h.logs.String(), "reason="+ReasonPriceUnconfigured) {
		t.Fatalf("the reason is not logged:\n%s", h.logs.String())
	}
	if h.upstreamCalls() != 0 || len(h.store.snapshot()) != 0 {
		t.Fatal("a refused call reached the provider or was metered")
	}
}

func TestCapReachedMidStreamEndsTheStreamAndTheNextCallGets402(t *testing.T) {
	h := newHarness(t, Caps{WorkspaceMonthlyUSD: 0.00004, GlobalDailyUSD: 100}, sseUpstream) // 40 micro-USD
	body := readAll(t, h.post(testToken, requestBody))
	if body != sseStream {
		t.Fatal("the running stream was cut short")
	}
	refuses402(t, h.post(testToken, requestBody)) // the call cost 43 micro-USD
	if h.upstreamCalls() != 1 {
		t.Fatalf("upstream calls = %d, want 1", h.upstreamCalls())
	}
}

func TestTheGatewayNeverRetriesAnUpstreamCall(t *testing.T) {
	h := newHarness(t, defaultCaps, func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	})
	resp := h.post(testToken, requestBody)
	readAll(t, resp)
	if resp.StatusCode != http.StatusInternalServerError || h.upstreamCalls() != 1 {
		t.Fatalf("status %d after %d upstream calls, want 500 after 1", resp.StatusCode, h.upstreamCalls())
	}

	// A connection the provider drops without a reply is not replayed either.
	h2 := newHarness(t, defaultCaps, func(w http.ResponseWriter, r *http.Request) {
		conn, _, _ := w.(http.Hijacker).Hijack()
		conn.Close()
	})
	resp = h2.post(testToken, requestBody)
	readAll(t, resp)
	if resp.StatusCode != http.StatusBadGateway || h2.upstreamCalls() != 1 {
		t.Fatalf("status %d after %d upstream calls, want 502 after 1", resp.StatusCode, h2.upstreamCalls())
	}
}

func TestOnlyTheMessagesCallsAreForwarded(t *testing.T) {
	h := newHarness(t, defaultCaps, sseUpstream)
	for _, c := range []struct{ method, path string }{
		{http.MethodGet, "/gateway/anthropic/v1/messages"},
		{http.MethodPost, "/gateway/anthropic/v1/messages/batches"},
		{http.MethodPost, "/gateway/anthropic/v1/files"},
		{http.MethodPost, "/gateway/anthropic/v1/messages/../files"},
		{http.MethodPost, "/gateway/anthropic/"},
	} {
		req, _ := http.NewRequest(c.method, h.gateway.URL+c.path, strings.NewReader(requestBody))
		req.Header.Set("x-api-key", testToken)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode == http.StatusOK {
			t.Errorf("%s %s was forwarded", c.method, c.path)
		}
	}
	if h.upstreamCalls() != 0 {
		t.Fatal("a path outside the allowed ones reached the provider")
	}
}

func TestCountTokensIsForwardedWithoutMetering(t *testing.T) {
	h := newHarness(t, defaultCaps, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"input_tokens":3}`)
	})
	req, _ := http.NewRequest(http.MethodPost, h.gateway.URL+"/gateway/anthropic/v1/messages/count_tokens", strings.NewReader(`{"messages":[]}`))
	req.Header.Set("x-api-key", testToken)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	readAll(t, resp)
	if resp.StatusCode != http.StatusOK || len(h.store.snapshot()) != 0 {
		t.Fatalf("status %d, rows %d", resp.StatusCode, len(h.store.snapshot()))
	}
}

func TestStoredUsageHasNoRequestOrResponseContent(t *testing.T) {
	h := newHarness(t, defaultCaps, sseUpstream)
	readAll(t, h.post(testToken, requestBody))
	rows := h.store.waitRows(t, 1)
	if len(rows) != 1 {
		t.Fatalf("rows = %d", len(rows))
	}
	dump := strings.Join([]string{rows[0].WorkspaceID, rows[0].NodeID, rows[0].Day.String()}, " ")
	if strings.Contains(dump, "SECRET") || strings.Contains(h.logs.String(), "SECRET-PROMPT-TEXT") || strings.Contains(h.logs.String(), "SECRET-REPLY-TEXT") {
		t.Fatal("request or response content was stored or logged")
	}
}

func TestNewRejectsAMissingVerifierOrBadUpstream(t *testing.T) {
	if _, err := New(Deps{Store: &memStore{}, Config: Config{UpstreamURL: "https://provider.example.test"}}); err == nil {
		t.Error("no verifier accepted")
	}
	if _, err := New(Deps{Verifier: fakeVerifier{}, Store: &memStore{}, Config: Config{UpstreamURL: "provider"}}); err == nil {
		t.Error("a relative upstream URL accepted")
	}
}
