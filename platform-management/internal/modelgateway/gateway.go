package modelgateway

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/TuPK/multica/platform-management/internal/fleet"
)

// Pattern is the route of the gateway. It takes every method.
const Pattern = "/gateway/anthropic/"

const (
	// CapReachedMessage is the error message a call over a cap gets.
	CapReachedMessage = "model_cap_reached"
	// ReasonPriceUnconfigured is logged when a call names a model with no
	// configured price. The client is not told it is a cap.
	ReasonPriceUnconfigured = "price_unconfigured"

	maxRequestBytes  = 32 << 20
	maxErrorBytes    = 64 << 10
	maxJSONUsageBody = 8 << 20
	usageWriteTime   = 10 * time.Second
	redacted         = "[redacted]"
)

// The paths of the provider API a managed node may call, below Pattern.
const (
	pathMessages    = "v1/messages"
	pathCountTokens = "v1/messages/count_tokens"
)

// TokenVerifier resolves a node token. *fleet.Store is one.
type TokenVerifier interface {
	VerifyToken(ctx context.Context, plain string, now time.Time) (fleet.Identity, string, error)
}

// Config is what the operator sets.
type Config struct {
	// UpstreamURL is the provider's address, with no path after the host.
	UpstreamURL string
	// UpstreamKey is the provider key. It goes on the outbound request only.
	UpstreamKey string
	Prices      Prices
}

// Deps are the gateway's collaborators.
type Deps struct {
	Verifier TokenVerifier
	Store    Store
	// Caps is where the spending caps are read, for each request. The caps are set in
	// the console and kept in platform_model_cap; there is no other setting for them.
	Caps   CapSource
	Config Config
	// Client sends the outbound requests. The default has no overall timeout, so
	// a long stream is not cut off.
	Client *http.Client
	Now    func() time.Time
	Log    *slog.Logger
}

// Gateway serves Pattern.
type Gateway struct {
	d        Deps
	upstream *url.URL
}

// New checks the dependencies and returns the gateway.
func New(d Deps) (*Gateway, error) {
	if d.Verifier == nil || d.Store == nil || d.Caps == nil {
		return nil, errors.New("modelgateway: Verifier, Store and Caps are required")
	}
	u, err := url.Parse(d.Config.UpstreamURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil {
		return nil, errors.New("modelgateway: UpstreamURL must be an absolute http or https URL")
	}
	if d.Client == nil {
		d.Client = &http.Client{
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		}
	}
	if d.Now == nil {
		d.Now = time.Now
	}
	if d.Log == nil {
		d.Log = slog.Default()
	}
	return &Gateway{d: d, upstream: u}, nil
}

func writeError(w http.ResponseWriter, status int, typ, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"type": "error", "error": map[string]string{"type": typ, "message": message},
	})
}

func capReached(w http.ResponseWriter) {
	writeError(w, http.StatusPaymentRequired, "billing_error", CapReachedMessage)
}

// nodeToken returns the token the client sent. The Anthropic client sends its
// key as x-api-key, or as a bearer token when it is configured with one.
func nodeToken(r *http.Request) string {
	if v := strings.TrimSpace(r.Header.Get("x-api-key")); v != "" {
		return v
	}
	if v, ok := strings.CutPrefix(strings.TrimSpace(r.Header.Get("Authorization")), "Bearer "); ok {
		return strings.TrimSpace(v)
	}
	return ""
}

func (g *Gateway) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	rest, ok := strings.CutPrefix(r.URL.Path, Pattern)
	if !ok || (rest != pathMessages && rest != pathCountTokens) || r.Method != http.MethodPost {
		writeError(w, http.StatusNotFound, "not_found_error", "not_found")
		return
	}
	ctx := r.Context()
	now := g.d.Now()

	id, reason, err := g.d.Verifier.VerifyToken(ctx, nodeToken(r), now)
	if err != nil {
		g.d.Log.Error("model gateway: verify node token failed", "error", g.redact(err.Error()))
		writeError(w, http.StatusServiceUnavailable, "api_error", "gateway_unavailable")
		return
	}
	if reason != "" || id.WorkspaceID == "" || id.NodeID == "" {
		g.d.Log.Info("model gateway: token refused", "reason", reason)
		writeError(w, http.StatusUnauthorized, "authentication_error", "invalid_token")
		return
	}
	log := g.d.Log.With("workspace_id", id.WorkspaceID, "node_id", id.NodeID)

	caps, err := g.d.Caps.Caps(ctx, id.WorkspaceID)
	if err != nil {
		log.Error("model gateway: read caps failed", "error", g.redact(err.Error()))
		writeError(w, http.StatusServiceUnavailable, "api_error", "gateway_unavailable")
		return
	}
	if !caps.Configured() {
		log.Warn("model gateway: refused, caps are not configured")
		capReached(w)
		return
	}
	if g.d.Config.UpstreamKey == "" {
		log.Error("model gateway: refused, no upstream key is configured")
		writeError(w, http.StatusServiceUnavailable, "api_error", "gateway_unavailable")
		return
	}

	// The body is read to find the model and sent on unchanged. It is held for
	// this request only and never stored.
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxRequestBytes))
	if err != nil {
		writeError(w, http.StatusRequestEntityTooLarge, "request_too_large", "request_too_large")
		return
	}
	metered := rest == pathMessages
	var price Price
	if metered {
		var req struct {
			Model string `json:"model"`
		}
		if json.Unmarshal(body, &req) != nil || req.Model == "" {
			writeError(w, http.StatusBadRequest, "invalid_request_error", "model_required")
			return
		}
		var priced bool
		if price, priced = g.d.Config.Prices[req.Model]; !priced {
			log.Error("model gateway: refused", "reason", ReasonPriceUnconfigured, "model", req.Model)
			writeError(w, http.StatusForbidden, "permission_error", "model_unavailable")
			return
		}
	}

	over, err := g.overCap(ctx, caps, id.WorkspaceID, now)
	if err != nil {
		log.Error("model gateway: read usage failed", "error", g.redact(err.Error()))
		writeError(w, http.StatusServiceUnavailable, "api_error", "gateway_unavailable")
		return
	}
	if over != "" {
		log.Info("model gateway: refused", "reason", over)
		capReached(w)
		return
	}

	g.forward(w, r, body, rest, metered, price, id, log, now)
}

// overCap names the cap that is reached, or returns "".
func (g *Gateway) overCap(ctx context.Context, caps Caps, workspaceID string, now time.Time) (string, error) {
	spent, err := g.d.Store.WorkspaceMonthMicroUSD(ctx, workspaceID, now)
	if err != nil {
		return "", err
	}
	if spent >= caps.workspaceMonthlyMicro() {
		return "workspace_monthly_cap", nil
	}
	spent, err = g.d.Store.GlobalDayMicroUSD(ctx, now)
	if err != nil {
		return "", err
	}
	if spent >= caps.globalDailyMicro() {
		return "global_daily_cap", nil
	}
	return "", nil
}

// hopByHop headers are not forwarded either way.
var hopByHop = []string{
	"Connection", "Proxy-Connection", "Keep-Alive", "Proxy-Authenticate", "Proxy-Authorization",
	"Te", "Trailer", "Transfer-Encoding", "Upgrade",
}

// outboundHeaders copies the client's headers except the ones that identify the
// client or the hop, then sets the provider key. The node token arrives as
// Authorization or x-api-key and is dropped with them.
func (g *Gateway) outboundHeaders(in http.Header) http.Header {
	out := in.Clone()
	for _, k := range hopByHop {
		out.Del(k)
	}
	for _, k := range []string{
		"Authorization", "X-Api-Key", "Cookie", "Host", "Content-Length", "Accept-Encoding",
		"Forwarded", "X-Forwarded-For", "X-Forwarded-Host", "X-Forwarded-Proto", "X-Real-Ip", "X-User-Id",
	} {
		out.Del(k)
	}
	out.Set("x-api-key", g.d.Config.UpstreamKey)
	return out
}

func (g *Gateway) forward(w http.ResponseWriter, r *http.Request, body []byte, rest string, metered bool, price Price, id fleet.Identity, log *slog.Logger, now time.Time) {
	target := *g.upstream
	target.Path = strings.TrimSuffix(g.upstream.Path, "/") + "/" + rest
	target.RawQuery = r.URL.RawQuery

	// The body is a one-way reader with no GetBody, so the transport cannot
	// replay the call on its own. The gateway never retries an upstream call.
	out, err := http.NewRequestWithContext(r.Context(), http.MethodPost, target.String(), io.NopCloser(bytes.NewReader(body)))
	if err != nil {
		log.Error("model gateway: build upstream request failed")
		writeError(w, http.StatusServiceUnavailable, "api_error", "gateway_unavailable")
		return
	}
	out.ContentLength = int64(len(body))
	out.Header = g.outboundHeaders(r.Header)

	resp, err := g.d.Client.Do(out)
	if err != nil {
		if r.Context().Err() == nil {
			log.Error("model gateway: upstream call failed", "error", g.redact(err.Error()))
		}
		writeError(w, http.StatusBadGateway, "api_error", "upstream_unavailable")
		return
	}
	defer resp.Body.Close()

	h := w.Header()
	for k, vs := range resp.Header {
		if g.leaksKey(vs) {
			continue
		}
		h[k] = vs
	}
	for _, k := range hopByHop {
		h.Del(k)
	}
	h.Del("Set-Cookie")

	if resp.StatusCode >= 300 {
		g.forwardError(w, resp, log)
		return
	}

	streaming := strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream")
	var sse streamUsage
	var jsonBody bytes.Buffer
	jsonTooBig := false
	if streaming {
		h.Del("Content-Length")
	}
	w.WriteHeader(resp.StatusCode)
	rc := http.NewResponseController(w)

	// Each read goes to the client and is flushed before the next read, so a
	// chunk reaches the client as soon as the provider sends it.
	buf := make([]byte, 32<<10)
	for {
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			chunk := buf[:n]
			if _, werr := w.Write(chunk); werr != nil {
				rerr = werr
			} else {
				_ = rc.Flush()
			}
			if metered {
				if streaming {
					_, _ = sse.Write(chunk)
				} else if !jsonTooBig {
					if jsonBody.Len()+n > maxJSONUsageBody {
						jsonTooBig = true
						jsonBody.Reset()
					} else {
						jsonBody.Write(chunk)
					}
				}
			}
		}
		if rerr != nil {
			break
		}
	}

	if !metered {
		return
	}
	var used tokenUsage
	switch {
	case streaming:
		used = sse.usage()
	case jsonTooBig:
		log.Error("model gateway: response too large to read its usage")
		return
	default:
		var ok bool
		if used, ok = jsonUsage(jsonBody.Bytes()); !ok {
			return
		}
	}
	// The usage is written even when the client has gone: the provider has
	// billed it.
	wctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), usageWriteTime)
	defer cancel()
	err = g.d.Store.AddUsage(wctx, Usage{
		WorkspaceID: id.WorkspaceID, NodeID: id.NodeID, Day: dayOf(now),
		Input: used.Input, Output: used.Output, CacheRead: used.CacheRead, CacheWrite: used.CacheWrite,
		CostMicroUSD: price.costMicroUSD(used),
	})
	if err != nil {
		log.Error("model gateway: write usage failed", "error", g.redact(err.Error()))
	}
}

// forwardError passes a provider error on with the provider key cut out of it.
func (g *Gateway) forwardError(w http.ResponseWriter, resp *http.Response, log *slog.Logger) {
	b, _ := io.ReadAll(io.LimitReader(resp.Body, maxErrorBytes))
	b = []byte(g.redact(string(b)))
	w.Header().Del("Content-Length")
	w.WriteHeader(resp.StatusCode)
	_, _ = w.Write(b)
	log.Info("model gateway: upstream error", "status", resp.StatusCode)
}

func (g *Gateway) leaksKey(values []string) bool {
	key := g.d.Config.UpstreamKey
	if key == "" {
		return false
	}
	for _, v := range values {
		if strings.Contains(v, key) {
			return true
		}
	}
	return false
}

// redact cuts the provider key out of text that may reach a log or a client.
func (g *Gateway) redact(s string) string {
	if key := g.d.Config.UpstreamKey; key != "" {
		return strings.ReplaceAll(s, key, redacted)
	}
	return s
}
