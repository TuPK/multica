package agent

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
)

// Kiro CLI v2 exposes reasoning metadata through the same model options
// extension its TUI uses, rather than ACP configOptions. Observed on 2.34.0.
//
// It returns errACPEffortDiscoveryIncomplete when the request failed and no
// other source described any model: the capabilities are unknown, not absent.
func enrichKiroModelThinking(ctx context.Context, request acpRequestFn, models []Model, session json.RawMessage) error {
	sessionID := extractACPSessionID(session)
	if sessionID == "" {
		return nil
	}
	raw, err := request(ctx, "_kiro.dev/commands/options", map[string]any{
		"sessionId": sessionID,
		"command":   "model",
	})
	if err != nil {
		slog.Warn("kiro model effort request failed", "error", err)
		// -32601 is an older CLI without the method, which has no effort dial.
		var rpcErr *acpRPCError
		if errors.As(err, &rpcErr) && rpcErr.Code == -32601 {
			return nil
		}
		for _, m := range models {
			if m.Thinking != nil {
				return nil
			}
		}
		return errACPEffortDiscoveryIncomplete
	}
	thinking, err := parseKiroModelThinking(raw)
	if err != nil {
		return nil
	}
	applyKiroThinking(models, thinking)
	return nil
}

// Kiro 3.8 answers session/new with the model catalog under configOptions and
// carries each model's effort in the option's _meta.kiro block. Reading it
// needs no extra request, so it works where the options call above does not.
func annotateKiroConfigOptionThinking(models []Model, session json.RawMessage) {
	thinking, err := parseKiroConfigOptionThinking(session)
	if err != nil {
		return
	}
	applyKiroThinking(models, thinking)
}

// applyKiroThinking sets effort only for models the map covers. A model that
// one source does not answer for keeps what another source already set.
func applyKiroThinking(models []Model, byModel map[string]*ModelThinking) {
	for i := range models {
		if thinking, ok := byModel[models[i].ID]; ok {
			models[i].Thinking = thinking
		}
	}
}

func parseKiroModelThinking(raw json.RawMessage) (map[string]*ModelThinking, error) {
	var result struct {
		Options []struct {
			Value     string `json:"value"`
			Reasoning struct {
				EffortLevels  []string `json:"effortLevels"`
				DefaultEffort string   `json:"defaultEffort"`
			} `json:"reasoning"`
		} `json:"options"`
	}
	if err := json.Unmarshal(raw, &result); err != nil {
		return nil, err
	}
	byModel := make(map[string]*ModelThinking)
	for _, option := range result.Options {
		id := strings.TrimSpace(option.Value)
		if id == "" {
			continue
		}
		if thinking := kiroThinking(option.Reasoning.EffortLevels, option.Reasoning.DefaultEffort); thinking != nil {
			byModel[id] = thinking
		}
	}
	return byModel, nil
}

func parseKiroConfigOptionThinking(raw json.RawMessage) (map[string]*ModelThinking, error) {
	var result struct {
		ConfigOptions []struct {
			Category string `json:"category"`
			Options  []struct {
				Value string `json:"value"`
				Meta  struct {
					Kiro struct {
						EffortLevels       []string `json:"effortLevels"`
						DefaultEffortLevel string   `json:"defaultEffortLevel"`
					} `json:"kiro"`
				} `json:"_meta"`
			} `json:"options"`
		} `json:"configOptions"`
	}
	if err := json.Unmarshal(raw, &result); err != nil {
		return nil, err
	}
	byModel := make(map[string]*ModelThinking)
	for _, option := range result.ConfigOptions {
		if !strings.EqualFold(strings.TrimSpace(option.Category), "model") {
			continue
		}
		for _, choice := range option.Options {
			id := strings.TrimSpace(choice.Value)
			if id == "" {
				continue
			}
			if thinking := kiroThinking(choice.Meta.Kiro.EffortLevels, choice.Meta.Kiro.DefaultEffortLevel); thinking != nil {
				byModel[id] = thinking
			}
		}
	}
	return byModel, nil
}

// kiroThinking turns Kiro's raw effort list into a catalog. It returns nil when
// no level survives validation, so a model without reasoning metadata gets no
// thinking at all.
func kiroThinking(levels []string, defaultLevel string) *ModelThinking {
	thinking := &ModelThinking{}
	seen := make(map[string]bool)
	for _, value := range levels {
		value = strings.TrimSpace(value)
		// `default` is an internal schema value, not a selectable effort.
		if value == "" || value == "default" || seen[value] || !isValidDynamicThinkingValue(value) {
			continue
		}
		seen[value] = true
		thinking.SupportedLevels = append(thinking.SupportedLevels, ThinkingLevel{
			Value: value,
			Label: strings.Title(value), //nolint:staticcheck
		})
	}
	if len(thinking.SupportedLevels) == 0 {
		return nil
	}
	if value := strings.TrimSpace(defaultLevel); seen[value] {
		thinking.DefaultLevel = value
	}
	return thinking
}

// Apply to the live session after model selection, including resumed sessions.
// The effort command changes this session without saving a CLI-wide default.
func applyKiroEffort(ctx context.Context, request acpRequestFn, logger *slog.Logger, sessionID, level string) {
	if level == "" {
		return
	}
	raw, err := request(ctx, "_kiro.dev/commands/execute", map[string]any{
		"sessionId": sessionID,
		"command": map[string]any{
			"command": "effort",
			"args":    map[string]any{"level": level},
		},
	})
	var result struct {
		Success bool   `json:"success"`
		Message string `json:"message"`
	}
	if err == nil {
		err = json.Unmarshal(raw, &result)
	}
	if err != nil || !result.Success {
		logger.Warn("kiro did not apply the requested reasoning effort; sending the prompt anyway",
			"requested_level", level, "error", err, "message", result.Message)
		return
	}
	logger.Info("kiro session reasoning effort applied", "level", level)
}
