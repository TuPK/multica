package main

import (
	"context"
	"log/slog"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/TuPK/multica/server/internal/events"
	"github.com/TuPK/multica/server/internal/featureflags"
	"github.com/TuPK/multica/server/internal/handler"
	"github.com/TuPK/multica/server/internal/integrations/channel"
	"github.com/TuPK/multica/server/internal/integrations/channel/engine"
	"github.com/TuPK/multica/server/internal/integrations/zalo"
	"github.com/TuPK/multica/server/internal/middleware"
	"github.com/TuPK/multica/server/internal/service"
	"github.com/TuPK/multica/server/internal/storage"
	"github.com/TuPK/multica/server/internal/util/secretbox"
	db "github.com/TuPK/multica/server/pkg/db/generated"
)

// The fork's Zalo channel wiring. router.go reaches this file through one-line
// calls: wireForkZalo (once, after the Telegram block) and the two
// registerForkZalo*Routes (next to the Telegram routes). registerForkPublicRoutes
// (router_fork.go) mounts the webhook, and main.go calls startForkZalo and
// joinForkZalo.

// wireForkZalo builds the Zalo services and hangs them on h. Without
// DELEGORA_ZALO_SECRET_KEY it does nothing: h.Zalo stays nil, no Zalo route is
// registered and no factory is registered, so the supervisor skips Zalo rows.
// Whether the channel is on is still decided by the zalo_channel flag, each time
// something would be received or sent.
//
// With the key it registers TypeZalo in the channel registry (one factory, which
// polls or idles by the installation's mode), adds the resolver set to the
// engine router, subscribes the outbound reply sender to the event bus, and builds
// the webhook and the notifier. Object storage, when there is one, switches on
// receiving pictures.
func wireForkZalo(h *handler.Handler, queries *db.Queries, pool *pgxpool.Pool, registry *channel.Registry, router *engine.Router, store storage.Storage, bus *events.Bus) {
	key, err := secretbox.LoadKey("DELEGORA_ZALO_SECRET_KEY")
	if err != nil {
		logSecretboxGateDisabled("zalo integration", "DELEGORA_ZALO_SECRET_KEY", err)
		return
	}
	box, err := newSecretBox("DELEGORA_ZALO_SECRET_KEY", key)
	if err != nil {
		slog.Error("zalo: secretbox.New failed; zalo integration disabled", "error", err)
		return
	}
	install, err := zalo.NewInstallService(queries, pool, box, slog.Default())
	if err != nil {
		slog.Error("zalo: InstallService init failed; zalo integration disabled", "error", err)
		return
	}
	bindings := zalo.NewBindingTokenService(queries, pool)
	enabled := func(ctx context.Context) bool { return featureflags.ZaloChannelEnabled(ctx, h.FeatureFlags) }
	deps := zalo.NewChannelDeps(queries, box.Open, slog.Default(), store != nil, enabled)
	// "XONG 3" and "SỬA 3 ..." answer a job notice; they change the job through
	// the app's own issue handlers, as the person.
	deps.Replies = zalo.JobReplier{Service: service.NewJobReplyService(queries, handler.NewJobReplyActions(h), appURLFromEnv())}

	var media engine.MediaResolver // stays nil without object storage
	if store != nil {
		media = zalo.NewMediaResolver(store, engine.NewDBMediaIntentLedger(queries), deps)
	}
	replier := zalo.NewReplier(zalo.ReplierConfig{Binding: bindings, Decrypt: box.Open, AppURL: appURLFromEnv(), Logger: slog.Default()})
	router.Register(zalo.TypeZalo, zalo.NewResolverSet(queries, pool, replier, media))
	zalo.RegisterZalo(registry, deps)

	outbound := zalo.NewOutbound(queries, box.Open, zalo.OutboundConfig{Logger: slog.Default(), Enabled: enabled})
	outbound.Register(bus)
	notifier := zalo.NewNotifier(queries, box.Open, "", nil)
	notifier.Enabled = enabled

	h.Zalo = &handler.ZaloChannel{
		Install:        install,
		Bindings:       bindings,
		WebhookBaseURL: zaloWebhookBase(os.Getenv("DELEGORA_PUBLIC_URL")),
		Webhook:        zalo.NewWebhook(zalo.WebhookDeps{ChannelDeps: deps, Handler: router.Handle}),
		Outbound:       outbound,
		Notifier:       notifier,
	}
	slog.Info("zalo integration configured (answers only while the zalo_channel flag is on)", "mode", zaloModeLabel(h.Zalo.WebhookBaseURL))
}

func zaloModeLabel(webhookBase string) string {
	if webhookBase == "" {
		return zalo.ModePolling
	}
	return zalo.ModeWebhook
}

// zaloWebhookBase returns the origin Zalo can post webhooks to, or "" when the
// deployment has none. Zalo accepts only a public HTTPS address; it refuses
// localhost and private ranges, so those fall back to polling.
func zaloWebhookBase(publicURL string) string {
	publicURL = strings.TrimRight(strings.TrimSpace(publicURL), "/")
	u, err := url.Parse(publicURL)
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return ""
	}
	host := strings.ToLower(u.Hostname())
	switch {
	case host == "localhost", strings.HasSuffix(host, ".localhost"), strings.HasSuffix(host, ".local"), strings.HasSuffix(host, ".internal"),
		host == "::1", strings.HasPrefix(host, "127."), strings.HasPrefix(host, "10."), strings.HasPrefix(host, "192.168."), strings.HasPrefix(host, "169.254."):
		return ""
	}
	return publicURL
}

// registerForkZaloWorkspaceRoutes mounts the workspace-scoped Zalo routes inside
// the /api/workspaces/{id} group, as the Telegram routes are. Listing is for
// every member; install and disconnect are for owners and admins. Nothing is
// mounted unless Zalo is configured.
func registerForkZaloWorkspaceRoutes(r chi.Router, h *handler.Handler, queries *db.Queries) {
	if h.Zalo == nil {
		return
	}
	r.Group(func(r chi.Router) {
		r.Use(middleware.RequireWorkspaceMemberFromURL(queries, "id"))
		r.Use(handler.RequireHumanActor)
		r.Get("/zalo/installations", h.ListZaloInstallations)
		r.Get("/zalo/job-notice-preference", h.GetJobNoticePreference)
		r.Put("/zalo/job-notice-preference", h.PutJobNoticePreference)
	})
	r.Group(func(r chi.Router) {
		r.Use(middleware.RequireWorkspaceRoleFromURL(queries, "id", "owner", "admin"))
		r.Use(handler.RequireHumanActor)
		r.Post("/zalo/install", h.RegisterZaloBot)
		r.Delete("/zalo/installations/{installationId}", h.RevokeZaloInstallation)
	})
}

// registerForkZaloUserRoutes mounts the account-link redemption, inside the
// authenticated group. Like the other channels' it is not workspace-scoped: the
// person redeems it before choosing a workspace, and only a person may.
func registerForkZaloUserRoutes(r chi.Router, h *handler.Handler) {
	if h.Zalo == nil {
		return
	}
	r.With(handler.RequireHumanActor).Post("/api/zalo/binding/redeem", h.RedeemZaloBindingToken)
}

// registerForkZaloPublicRoutes mounts the webhook outside the authenticated
// groups: Zalo is the caller, and the per-installation secret_token header is the
// credential. Nothing is mounted unless Zalo is configured.
func registerForkZaloPublicRoutes(r chi.Router, h *handler.Handler) {
	if h.Zalo == nil || h.Zalo.Webhook == nil {
		return
	}
	r.Post("/api/zalo/webhook/{installationId}", h.Zalo.Webhook.ServeHTTP)
}

// startForkZalo lets the reply sender run until ctx ends.
func startForkZalo(h *handler.Handler, ctx context.Context) {
	if h.Zalo != nil && h.Zalo.Outbound != nil {
		h.Zalo.Outbound.Start(ctx)
	}
}

// joinForkZalo waits, for a bounded time, for the reply sender and the events
// the webhook accepted.
func joinForkZalo(h *handler.Handler) {
	if h.Zalo == nil {
		return
	}
	if h.Zalo.Outbound != nil && !h.Zalo.Outbound.WaitWithTimeout(5*time.Second) {
		slog.Warn("zalo outbound workers did not exit within shutdown timeout")
	}
	if h.Zalo.Webhook != nil && !h.Zalo.Webhook.WaitWithTimeout(5*time.Second) {
		slog.Warn("zalo webhook processing did not finish within shutdown timeout")
	}
}
