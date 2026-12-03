// Package zalo is the Zalo integration for the channel-agnostic engine. It
// follows the Telegram BYO model: a workspace owner or admin creates a bot in
// Zalo Bot Manager and pastes its token into Delegora, and the installation is
// keyed by the bot's id. Inbound arrives by webhook when the deployment has a
// public HTTPS URL and by getUpdates polling otherwise.
//
// This package holds the Bot API client, the install service and the
// account-binding tokens. The token is stored encrypted with the key in
// DELEGORA_ZALO_SECRET_KEY; without that key the feature is off.
//
// Only Zalo's official Bot Platform is used (https://docs.zaloplatforms.com/docs/BOT).
package zalo

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/TuPK/multica/server/internal/integrations/channel"
)

// TypeZalo is the channel discriminator for the Zalo adapter. It is defined
// here, not in the channel core, so registering the platform never edits the core.
const TypeZalo channel.Type = "zalo"

// How inbound reaches this installation.
const (
	// ModeWebhook: Zalo posts events to /api/zalo/webhook/{installationId}.
	ModeWebhook = "webhook"
	// ModePolling: the server calls getUpdates. Used when the deployment has no
	// public HTTPS URL for Zalo to reach.
	ModePolling = "polling"
)

// installConfig is the JSON shape stored in channel_installation.config.
//
// app_id holds the bot's id. It fills the generic (channel_type, config->>'app_id')
// routing slot, whose unique index makes one bot belong to one agent across
// every workspace.
//
// bot_token_encrypted and webhook_secret_encrypted are base64 secretbox
// ciphertext, never plaintext.
type installConfig struct {
	AppID                  string `json:"app_id"`
	BotName                string `json:"bot_name,omitempty"`
	Mode                   string `json:"mode,omitempty"`
	BotTokenEncrypted      string `json:"bot_token_encrypted"`
	WebhookSecretEncrypted string `json:"webhook_secret_encrypted,omitempty"`
	// Error is why the installation stopped working, in a stable code the
	// settings page turns into words. Empty while the bot is healthy.
	Error string `json:"error,omitempty"`
}

// ErrorTokenRejected is installConfig.Error when Zalo refused the bot token,
// which happens when the token is reset in Zalo Bot Manager. The installation is
// revoked so nothing keeps calling Zalo with it; installing the bot again with
// the new token makes it work.
const ErrorTokenRejected = "token_rejected"

// credentials is the decoded form the transports run on.
type credentials struct {
	BotID         string
	BotName       string
	Mode          string
	BotToken      string
	WebhookSecret string
}

// Decrypter turns stored ciphertext into plaintext. The wiring injects a
// secretbox-backed implementation; tests may inject nil (stored bytes are then
// treated as plaintext).
type Decrypter func(ciphertext []byte) (plaintext []byte, err error)

// decodeCredentials parses the installation config and decrypts its secrets.
func decodeCredentials(raw json.RawMessage, decrypt Decrypter) (credentials, error) {
	if len(raw) == 0 {
		return credentials{}, errors.New("zalo: empty installation config")
	}
	var cfg installConfig
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return credentials{}, fmt.Errorf("decode zalo installation config: %w", err)
	}
	token, err := decryptToken(cfg.BotTokenEncrypted, decrypt)
	if err != nil {
		return credentials{}, fmt.Errorf("decrypt bot token: %w", err)
	}
	secret, err := decryptToken(cfg.WebhookSecretEncrypted, decrypt)
	if err != nil {
		return credentials{}, fmt.Errorf("decrypt webhook secret: %w", err)
	}
	return credentials{BotID: cfg.AppID, BotName: cfg.BotName, Mode: cfg.Mode, BotToken: token, WebhookSecret: secret}, nil
}

// PublicConfig is the non-secret subset of an installation config, safe to put
// on the management API.
type PublicConfig struct {
	BotID   string
	BotName string
	Mode    string
	// Error is an installConfig.Error code, or empty.
	Error string
}

// DecodePublicConfig extracts the display-safe fields. A decode miss yields a
// zero PublicConfig so the management list still renders the row.
func DecodePublicConfig(raw json.RawMessage) PublicConfig {
	var cfg installConfig
	_ = json.Unmarshal(raw, &cfg)
	return PublicConfig{BotID: cfg.AppID, BotName: cfg.BotName, Mode: cfg.Mode, Error: cfg.Error}
}

// decryptToken base64-decodes stored ciphertext and runs it through decrypt.
func decryptToken(enc string, decrypt Decrypter) (string, error) {
	if enc == "" {
		return "", nil
	}
	ciphertext, err := base64.StdEncoding.DecodeString(stripWhitespace(enc))
	if err != nil {
		return "", fmt.Errorf("base64 decode: %w", err)
	}
	if decrypt == nil {
		return string(ciphertext), nil
	}
	plaintext, err := decrypt(ciphertext)
	if err != nil {
		return "", err
	}
	return string(plaintext), nil
}

func stripWhitespace(s string) string {
	return strings.Map(func(r rune) rune {
		switch r {
		case ' ', '\t', '\n', '\r':
			return -1
		}
		return r
	}, s)
}

// Bounds on a pasted token. The token becomes a URL path segment, so only
// characters that are safe there are accepted; anything else is refused before
// a request is built.
const (
	minTokenLen = 8
	maxTokenLen = 200
)

// validateToken checks the shape of a pasted bot token. It does not prove the
// token works; getMe does that.
func validateToken(token string) error {
	if len(token) < minTokenLen || len(token) > maxTokenLen {
		return ErrInvalidBotToken
	}
	for _, r := range token {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
		case r == ':' || r == '-' || r == '_' || r == '.':
		default:
			return ErrInvalidBotToken
		}
	}
	return nil
}
