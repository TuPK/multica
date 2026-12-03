package main

import (
	"log/slog"
	"net/url"
	"os"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/TuPK/multica/server/internal/handler"
	"github.com/TuPK/multica/server/internal/integrations/zalo"
	"github.com/TuPK/multica/server/internal/middleware"
	"github.com/TuPK/multica/server/internal/util/secretbox"
	db "github.com/TuPK/multica/server/pkg/db/generated"
)

// The fork's Zalo channel wiring. router.go reaches this file through three
// one-line calls: wireForkZalo (once, after the Telegram block), and the two
// registerForkZalo*Routes (next to the Telegram routes).

// wireForkZalo builds the Zalo services and hangs them on h. Without
// DELEGORA_ZALO_SECRET_KEY it does nothing: h.Zalo stays nil and no Zalo route
// is registered. Whether the channel is on for a request is still decided by
// the zalo_channel flag, per request.
func wireForkZalo(h *handler.Handler, queries *db.Queries, pool *pgxpool.Pool) {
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
	h.Zalo = &handler.ZaloChannel{
		Install:        install,
		Bindings:       zalo.NewBindingTokenService(queries, pool),
		WebhookBaseURL: zaloWebhookBase(os.Getenv("DELEGORA_PUBLIC_URL")),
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
