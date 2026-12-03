package zalo

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/TuPK/multica/server/internal/integrations/channel/engine"
	"github.com/TuPK/multica/server/internal/integrations/connectaudit"
	"github.com/TuPK/multica/server/internal/util"
	"github.com/TuPK/multica/server/internal/util/secretbox"
	db "github.com/TuPK/multica/server/pkg/db/generated"
)

// This file is the Zalo install backend, mirroring telegram/install.go: the
// workspace owner or admin creates a bot in Zalo Bot Manager and pastes its
// token. The InstallService owns the at-rest encryption of the token, so no
// caller can write a channel_installation with a plaintext token, plus the
// install transaction and the list / get / revoke management surface.

var (
	// ErrInstallationNotFound surfaces "no row matches in this workspace".
	ErrInstallationNotFound = errors.New("zalo installation not found")
	// ErrInvalidBotToken: the pasted token is not shaped like a bot token.
	ErrInvalidBotToken = errors.New("zalo: bot token looks wrong; copy the whole token from Zalo Bot Manager")
	// ErrCredentialsRejected means Zalo itself rejected the token. It stays
	// distinct from an unreachable API so a valid token is never reported as bad
	// because the network or a proxy is down.
	ErrCredentialsRejected = errors.New("zalo: Zalo rejected this bot token")
	// ErrCredentialsUnverifiable means the live check could not be completed. The
	// token has not been saved.
	ErrCredentialsUnverifiable = errors.New("zalo: could not reach Zalo to verify this bot")
	// ErrWebhookRejected means Zalo would not take the webhook address. The
	// installation is removed again so the bot is not left connected but deaf.
	ErrWebhookRejected = errors.New("zalo: Zalo did not accept the webhook address")
	// ErrBotOwnedByAnotherWorkspace: the bot already belongs to a live agent in a
	// different workspace.
	ErrBotOwnedByAnotherWorkspace = errors.New("zalo: this bot is already connected to a different Delegora workspace")
	// ErrBotOwnedBySameWorkspace: the bot already belongs to another live agent in
	// this workspace.
	ErrBotOwnedBySameWorkspace = errors.New("zalo: this bot is already connected to another agent in this workspace")
	// ErrBotOwnedByArchivedAgent: the bot's owning agent is archived.
	ErrBotOwnedByArchivedAgent = errors.New("zalo: this bot is connected to an archived agent in this workspace")
)

// installQueries is the slice of generated queries InstallService needs,
// interface-shaped so tests inject a fake.
type installQueries interface {
	WithTx(tx pgx.Tx) installQueries
	UpsertChannelInstallation(ctx context.Context, arg db.UpsertChannelInstallationParams) (db.ChannelInstallation, error)
	ReclaimDeadChannelInstallationByAppID(ctx context.Context, arg db.ReclaimDeadChannelInstallationByAppIDParams) (pgtype.UUID, error)
	GetChannelInstallationOwnerByAppID(ctx context.Context, arg db.GetChannelInstallationOwnerByAppIDParams) (db.GetChannelInstallationOwnerByAppIDRow, error)
	ListChannelInstallationsByWorkspace(ctx context.Context, arg db.ListChannelInstallationsByWorkspaceParams) ([]db.ChannelInstallation, error)
	GetChannelInstallationInWorkspace(ctx context.Context, arg db.GetChannelInstallationInWorkspaceParams) (db.ChannelInstallation, error)
	SetChannelInstallationStatus(ctx context.Context, arg db.SetChannelInstallationStatusParams) error
	// RecordConnected writes the integration.connected audit row in the
	// transaction the receiver is bound to.
	RecordConnected(ctx context.Context, inst db.ChannelInstallation) error
}

type dbInstallQueries struct{ *db.Queries }

func (q dbInstallQueries) WithTx(tx pgx.Tx) installQueries {
	return dbInstallQueries{q.Queries.WithTx(tx)}
}

func (q dbInstallQueries) RecordConnected(ctx context.Context, inst db.ChannelInstallation) error {
	return connectaudit.Record(ctx, q.Queries, connectaudit.Connected{
		Provider: "zalo", WorkspaceID: inst.WorkspaceID, InstallationID: inst.ID, InstallerUserID: inst.InstallerUserID,
	})
}

// InstallService owns the at-rest encryption of the bot token and the install
// transaction. The box must be non-nil: plaintext storage is refused even in dev.
type InstallService struct {
	box    *secretbox.Box
	q      installQueries
	tx     engine.TxStarter
	logger *slog.Logger

	// newClient builds the Bot API client for a token. Tests replace it with a
	// fake; production builds the HTTP client.
	newClient func(token string) botAPI
}

// InstallOption adjusts an InstallService at construction.
type InstallOption func(*InstallService)

// WithAPIBase points the Bot API client at base (an httptest server in tests)
// with the given HTTP client. Production does not use it.
func WithAPIBase(base string, client *http.Client) InstallOption {
	return func(s *InstallService) {
		s.newClient = func(token string) botAPI { return newAPIClient(base, token, client) }
	}
}

// NewInstallService binds the service to queries, a tx starter and an
// encryption box.
func NewInstallService(q *db.Queries, tx engine.TxStarter, box *secretbox.Box, logger *slog.Logger, opts ...InstallOption) (*InstallService, error) {
	if q == nil {
		return nil, errors.New("zalo: InstallService requires queries")
	}
	return newInstallService(dbInstallQueries{q}, tx, box, logger, opts...)
}

func newInstallService(q installQueries, tx engine.TxStarter, box *secretbox.Box, logger *slog.Logger, opts ...InstallOption) (*InstallService, error) {
	if box == nil {
		return nil, errors.New("zalo: InstallService requires a non-nil secretbox.Box")
	}
	if q == nil {
		return nil, errors.New("zalo: InstallService requires queries")
	}
	if tx == nil {
		return nil, errors.New("zalo: InstallService requires a tx starter")
	}
	if logger == nil {
		logger = slog.Default()
	}
	s := &InstallService{box: box, q: q, tx: tx, logger: logger}
	s.newClient = func(token string) botAPI { return newAPIClient("", token, nil) }
	for _, opt := range opts {
		opt(s)
	}
	return s, nil
}

// RegisterParams are the inputs for a bot install: the agent this bot
// represents, who is installing, and the token pasted from Zalo Bot Manager.
type RegisterParams struct {
	WorkspaceID pgtype.UUID
	AgentID     pgtype.UUID
	InitiatorID pgtype.UUID
	BotToken    string
	// WebhookBaseURL is the public HTTPS origin Zalo can reach. Empty means the
	// deployment has none, and the installation polls instead.
	WebhookBaseURL string
}

// Register installs a workspace's Zalo bot for an agent: check the token's
// shape, verify it live with getMe (which yields the bot id), encrypt it, save
// the installation keyed by (workspace, agent) with the bot id in the routing
// slot, then, when there is a public URL, point Zalo's webhook at it.
//
// Nothing is saved unless getMe accepts the token. Errors carry no token.
func (s *InstallService) Register(ctx context.Context, p RegisterParams) (db.ChannelInstallation, error) {
	token := strings.TrimSpace(p.BotToken)
	if err := validateToken(token); err != nil {
		return db.ChannelInstallation{}, err
	}
	api := s.newClient(token)
	me, err := api.GetMe(ctx)
	if err != nil {
		return db.ChannelInstallation{}, fmt.Errorf("zalo getMe: %w", classifyCredentialVerificationError(err))
	}
	if me.ID == "" {
		return db.ChannelInstallation{}, fmt.Errorf("%w: the answer is not a bot", ErrCredentialsRejected)
	}

	cfg := installConfig{AppID: me.ID, BotName: me.Name, Mode: ModePolling}
	sealed, err := s.box.Seal([]byte(token))
	if err != nil {
		return db.ChannelInstallation{}, fmt.Errorf("encrypt zalo bot token: %w", err)
	}
	cfg.BotTokenEncrypted = base64.StdEncoding.EncodeToString(sealed)

	webhookSecret := ""
	if p.WebhookBaseURL != "" {
		if webhookSecret, err = randomWebhookSecret(); err != nil {
			return db.ChannelInstallation{}, fmt.Errorf("generate zalo webhook secret: %w", err)
		}
		sealedSecret, err := s.box.Seal([]byte(webhookSecret))
		if err != nil {
			return db.ChannelInstallation{}, fmt.Errorf("encrypt zalo webhook secret: %w", err)
		}
		cfg.Mode = ModeWebhook
		cfg.WebhookSecretEncrypted = base64.StdEncoding.EncodeToString(sealedSecret)
	}
	cfgJSON, err := json.Marshal(cfg)
	if err != nil {
		return db.ChannelInstallation{}, fmt.Errorf("encode zalo installation config: %w", err)
	}

	inst, err := s.persistInstall(ctx, installPersist{
		wsID:        p.WorkspaceID,
		agentID:     p.AgentID,
		installerID: p.InitiatorID,
		appIDKey:    me.ID,
		configJSON:  cfgJSON,
	})
	if err != nil {
		return db.ChannelInstallation{}, err
	}

	if p.WebhookBaseURL != "" {
		hookURL := strings.TrimRight(p.WebhookBaseURL, "/") + "/api/zalo/webhook/" + uuidString(inst.ID)
		if err := api.SetWebhook(ctx, hookURL, webhookSecret); err != nil {
			// The bot would be connected but never hear anything. Undo the install
			// rather than leave it looking healthy.
			if rerr := s.q.SetChannelInstallationStatus(context.WithoutCancel(ctx), db.SetChannelInstallationStatusParams{ID: inst.ID, Status: "revoked"}); rerr != nil {
				s.logger.Warn("zalo: could not revoke installation after webhook failure", "installation_id", uuidString(inst.ID), "error", rerr)
			}
			return db.ChannelInstallation{}, fmt.Errorf("%w: %v", ErrWebhookRejected, err)
		}
	}
	return inst, nil
}

// classifyCredentialVerificationError separates Zalo's authoritative rejection
// of a credential from a failure that gave no verdict (network, proxy, 5xx,
// rate limit), so the user is told the right next step.
func classifyCredentialVerificationError(err error) error {
	var apiErr *apiError
	if errors.As(err, &apiErr) {
		switch apiErr.Code {
		case http.StatusBadRequest, http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound:
			return fmt.Errorf("%w: %v", ErrCredentialsRejected, err)
		}
	}
	return fmt.Errorf("%w: %v", ErrCredentialsUnverifiable, err)
}

// randomWebhookSecret returns 64 hex characters, inside Zalo's 8 to 256.
func randomWebhookSecret() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

func uuidString(id pgtype.UUID) string { return util.UUIDToString(id) }

// installPersist carries the resolved fields persistInstall writes.
type installPersist struct {
	wsID        pgtype.UUID
	agentID     pgtype.UUID
	installerID pgtype.UUID
	appIDKey    string
	configJSON  []byte
}

const pgUniqueViolation = "23505"

// persistInstall upserts the installation keyed by (workspace_id, agent_id,
// channel_type): one Zalo bot per agent. A unique violation on the
// (channel_type, app_id) routing index means the bot already belongs to another
// live agent or workspace; refuse rather than take it over.
func (s *InstallService) persistInstall(ctx context.Context, p installPersist) (db.ChannelInstallation, error) {
	tx, err := s.tx.Begin(ctx)
	if err != nil {
		return db.ChannelInstallation{}, fmt.Errorf("begin install tx: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	qtx := s.q.WithTx(tx)

	// Free the routing slot from a dead prior owner before the upsert.
	if _, err := qtx.ReclaimDeadChannelInstallationByAppID(ctx, db.ReclaimDeadChannelInstallationByAppIDParams{
		ChannelType: string(TypeZalo),
		AppID:       p.appIDKey,
		WorkspaceID: p.wsID,
		AgentID:     p.agentID,
	}); err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return db.ChannelInstallation{}, fmt.Errorf("reclaim dead zalo installation: %w", err)
	}

	inst, err := qtx.UpsertChannelInstallation(ctx, db.UpsertChannelInstallationParams{
		WorkspaceID:     p.wsID,
		AgentID:         p.agentID,
		ChannelType:     string(TypeZalo),
		Config:          p.configJSON,
		InstallerUserID: p.installerID,
	})
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == pgUniqueViolation {
			return db.ChannelInstallation{}, s.liveOwnerConflictErr(ctx, p.wsID, p.appIDKey)
		}
		return db.ChannelInstallation{}, fmt.Errorf("upsert zalo installation: %w", err)
	}
	// The audit row commits with the installation; a failed write rolls it back.
	if err := qtx.RecordConnected(ctx, inst); err != nil {
		return db.ChannelInstallation{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return db.ChannelInstallation{}, fmt.Errorf("commit zalo install: %w", err)
	}
	return inst, nil
}

// liveOwnerConflictErr classifies who holds the routing slot so the handler
// renders an accurate message. A failed lookup answers "another workspace",
// which reveals nothing about the owner.
func (s *InstallService) liveOwnerConflictErr(ctx context.Context, requestingWorkspaceID pgtype.UUID, appID string) error {
	owner, err := s.q.GetChannelInstallationOwnerByAppID(ctx, db.GetChannelInstallationOwnerByAppIDParams{
		ChannelType: string(TypeZalo),
		AppID:       appID,
	})
	if err != nil {
		return ErrBotOwnedByAnotherWorkspace
	}
	switch {
	case owner.WorkspaceID != requestingWorkspaceID:
		return ErrBotOwnedByAnotherWorkspace
	case owner.AgentArchivedAt.Valid:
		return ErrBotOwnedByArchivedAgent
	default:
		return ErrBotOwnedBySameWorkspace
	}
}

// ListByWorkspace returns every Zalo installation in the workspace.
func (s *InstallService) ListByWorkspace(ctx context.Context, wsID pgtype.UUID) ([]db.ChannelInstallation, error) {
	return s.q.ListChannelInstallationsByWorkspace(ctx, db.ListChannelInstallationsByWorkspaceParams{
		WorkspaceID: wsID,
		ChannelType: string(TypeZalo),
	})
}

// GetInWorkspace is the workspace-scoped lookup: an id from another workspace
// is NotFound, not a leak that it exists.
func (s *InstallService) GetInWorkspace(ctx context.Context, id, wsID pgtype.UUID) (db.ChannelInstallation, error) {
	inst, err := s.q.GetChannelInstallationInWorkspace(ctx, db.GetChannelInstallationInWorkspaceParams{
		ID:          id,
		WorkspaceID: wsID,
		ChannelType: string(TypeZalo),
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return db.ChannelInstallation{}, ErrInstallationNotFound
		}
		return db.ChannelInstallation{}, err
	}
	return inst, nil
}
