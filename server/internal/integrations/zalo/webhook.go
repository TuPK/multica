package zalo

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"

	"github.com/TuPK/multica/server/internal/integrations/channel"
	"github.com/TuPK/multica/server/internal/util"
	db "github.com/TuPK/multica/server/pkg/db/generated"
)

const (
	// webhookSecretHeader carries the secret_token given to setWebhook.
	webhookSecretHeader = "X-Bot-Api-Secret-Token"
	// maxWebhookBody bounds one event. A Zalo event is a few hundred bytes.
	maxWebhookBody = 64 << 10
	// maxWebhookInFlight bounds events being processed after their 200. Over it,
	// the route answers 503 and Zalo redelivers.
	maxWebhookInFlight = 64
	// webhookProcessTimeout bounds the work done for one event after its 200.
	webhookProcessTimeout = 2 * time.Minute
)

// WebhookDeps configures the webhook route.
type WebhookDeps struct {
	ChannelDeps
	// Handler is the engine's shared inbound handler.
	Handler channel.InboundHandler
}

// Webhook serves POST /api/zalo/webhook/{installationId}. Zalo calls it for each
// event of a bot installed in webhook mode. The route is public: the secret_token
// in the header is the credential, and each installation has its own.
type Webhook struct {
	deps WebhookDeps
	in   *inbound
	sem  chan struct{}
	wg   sync.WaitGroup
}

func NewWebhook(deps WebhookDeps) *Webhook {
	return &Webhook{
		deps: deps,
		in:   newInbound(deps.Handler, deps.Dedup, deps.AcceptsMedia, deps.logger()).withReplies(deps.replyRouter()),
		sem:  make(chan struct{}, maxWebhookInFlight),
	}
}

// Wait blocks until every event accepted so far has been processed.
func (w *Webhook) Wait() { w.wg.Wait() }

// WaitWithTimeout is Wait with a bound; it reports whether the work finished.
func (w *Webhook) WaitWithTimeout(timeout time.Duration) bool {
	done := make(chan struct{})
	go func() { w.wg.Wait(); close(done) }()
	select {
	case <-done:
		return true
	case <-time.After(timeout):
		return false
	}
}

func (w *Webhook) ServeHTTP(rw http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	// Off answers 404, as every other Zalo route does.
	if !w.deps.enabled(ctx) {
		http.NotFound(rw, r)
		return
	}
	// A request that cannot be authenticated for any reason, including an id that
	// names nothing, gets the same 403, so the route is not a way to find ids.
	id, err := util.ParseUUID(chi.URLParam(r, "installationId"))
	if err != nil {
		http.Error(rw, "forbidden", http.StatusForbidden)
		return
	}
	inst, err := w.deps.Store.GetChannelInstallation(ctx, db.GetChannelInstallationParams{ID: id, ChannelType: string(TypeZalo)})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			http.Error(rw, "forbidden", http.StatusForbidden)
			return
		}
		w.deps.logger().ErrorContext(ctx, "zalo webhook: load installation failed", "error", err)
		http.Error(rw, "unavailable", http.StatusServiceUnavailable)
		return
	}
	creds, err := decodeCredentials(inst.Config, w.deps.Decrypt)
	if err != nil {
		w.deps.logger().ErrorContext(ctx, "zalo webhook: installation credentials unreadable", "installation_id", uuidString(id), "error", err)
		http.Error(rw, "forbidden", http.StatusForbidden)
		return
	}
	if inst.Status != "active" || creds.Mode != ModeWebhook || creds.WebhookSecret == "" || !secretMatches(r.Header.Get(webhookSecretHeader), creds.WebhookSecret) {
		http.Error(rw, "forbidden", http.StatusForbidden)
		return
	}

	if r.ContentLength > maxWebhookBody {
		http.Error(rw, "request too large", http.StatusRequestEntityTooLarge)
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(rw, r.Body, maxWebhookBody))
	if err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			http.Error(rw, "request too large", http.StatusRequestEntityTooLarge)
			return
		}
		http.Error(rw, "bad request", http.StatusBadRequest)
		return
	}
	var update Update
	if err := json.Unmarshal(body, &update); err != nil {
		// A body that can never parse is acknowledged: Zalo redelivers anything
		// that is not a 2xx, and a retry would fail the same way.
		w.deps.logger().WarnContext(ctx, "zalo webhook: unreadable event body", "installation_id", uuidString(id))
		rw.WriteHeader(http.StatusOK)
		return
	}
	select {
	case w.sem <- struct{}{}:
	default:
		http.Error(rw, "busy", http.StatusServiceUnavailable)
		return
	}

	api := newAPIClient(w.deps.APIBase, creds.BotToken, w.deps.HTTPClient)
	w.wg.Add(1)
	// The 200 goes out before the work starts: Zalo waits for it, and the engine
	// can take longer than Zalo is willing to wait. The work then runs detached
	// from the request, under its own deadline.
	rw.WriteHeader(http.StatusOK)
	go func() {
		defer w.wg.Done()
		defer func() { <-w.sem }()
		work, cancel := context.WithTimeout(context.WithoutCancel(ctx), webhookProcessTimeout)
		defer cancel()
		if err := w.in.dispatch(work, inst.ID, creds.BotID, api, update); err != nil {
			w.deps.logger().ErrorContext(work, "zalo webhook: processing an event failed", "installation_id", uuidString(inst.ID), "error", err)
		}
	}()
}

// secretMatches compares the header with the stored secret in constant time. Both
// sides are hashed first so the comparison does not depend on their lengths.
func secretMatches(got, want string) bool {
	if got == "" {
		return false
	}
	g, wnt := sha256.Sum256([]byte(got)), sha256.Sum256([]byte(want))
	return subtle.ConstantTimeCompare(g[:], wnt[:]) == 1
}
