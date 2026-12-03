package zalo

import (
	"context"
	"encoding/json"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	db "github.com/TuPK/multica/server/pkg/db/generated"
)

// installationStore is the slice of generated queries the runtime paths need:
// read the installation that holds the bot token, and mark it broken.
type installationStore interface {
	GetChannelInstallation(ctx context.Context, arg db.GetChannelInstallationParams) (db.ChannelInstallation, error)
	SetChannelInstallationConfig(ctx context.Context, arg db.SetChannelInstallationConfigParams) error
	SetChannelInstallationStatus(ctx context.Context, arg db.SetChannelInstallationStatusParams) error
}

// markTokenRejected records that Zalo refused rejectedToken for the installation:
// the config gets ErrorTokenRejected and the installation is revoked, so the
// supervisor stops its polling loop, the webhook answers 403 and no sender
// calls Zalo again. The settings page shows the error and the person installs
// the bot again with the new token.
//
// It does nothing when the installation's token is no longer rejectedToken. A
// reinstall with a fresh token that lands while an old loop is still running
// must not be revoked by the old loop's failure.
func markTokenRejected(ctx context.Context, store installationStore, decrypt Decrypter, id pgtype.UUID, rejectedToken string, logger *slog.Logger) {
	if logger == nil {
		logger = slog.Default()
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	inst, err := store.GetChannelInstallation(ctx, db.GetChannelInstallationParams{ID: id, ChannelType: string(TypeZalo)})
	if err != nil || inst.Status != "active" {
		return
	}
	creds, err := decodeCredentials(inst.Config, decrypt)
	if err != nil || creds.BotToken != rejectedToken {
		return
	}
	var cfg installConfig
	if err := json.Unmarshal(inst.Config, &cfg); err != nil {
		return
	}
	cfg.Error = ErrorTokenRejected
	raw, err := json.Marshal(cfg)
	if err != nil {
		return
	}
	if err := store.SetChannelInstallationConfig(ctx, db.SetChannelInstallationConfigParams{ID: id, Config: raw}); err != nil {
		logger.Warn("zalo: could not record the rejected token", "installation_id", uuidString(id), "error", err)
		return
	}
	if err := store.SetChannelInstallationStatus(ctx, db.SetChannelInstallationStatusParams{ID: id, Status: "revoked"}); err != nil {
		logger.Warn("zalo: could not revoke the installation after a rejected token", "installation_id", uuidString(id), "error", err)
		return
	}
	logger.Warn("zalo: Zalo rejected the bot token; the installation is revoked until the bot is installed again", "installation_id", uuidString(id))
}
