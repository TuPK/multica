package console

import (
	"net/http"
	"time"

	"github.com/TuPK/multica/platform-management/audit"
	"github.com/TuPK/multica/platform-management/internal/staff"
)

// Trial extension (matrix action users.trial_extend). Only system_admin extends
// trials from the console; the server's POST /api/trial-extensions is the same
// rule for the app. A request names accounts and days. An account with a trial
// is extended; an account with none starts a trial that ends days from now. An
// id that matches no account is reported as skipped. Each account that changed
// gets one audit row, written in the same transaction as the change.

const (
	maxTrialExtendUsers = 100
	maxTrialExtendDays  = 365
)

type extendTrialsBody struct {
	UserIDs []string `json:"user_ids"`
	Days    int      `json:"days"`
}

// parseTrialExtendUserIDs returns the account ids in canonical form, without
// duplicates and in the order they were sent.
func parseTrialExtendUserIDs(raw []string) ([]string, *apiError) {
	if len(raw) == 0 || len(raw) > maxTrialExtendUsers {
		return nil, badRequest("invalid_user_ids", "user_ids must hold 1 to 100 accounts")
	}
	seen := make(map[string]bool, len(raw))
	out := make([]string, 0, len(raw))
	for _, s := range raw {
		id, err := parseUUID(s)
		if err != nil {
			return nil, badRequest("invalid_user_ids", "user_ids must hold account ids")
		}
		c := uuidText(id)
		if !seen[c] {
			seen[c] = true
			out = append(out, c)
		}
	}
	return out, nil
}

// extendUserTrials handles POST /users/trial-extensions.
func (h *Handler) extendUserTrials(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.scopeFor(w, r, staff.ActionUsersTrialExtend); !ok {
		return
	}
	var body extendTrialsBody
	if perr := decodeBody(w, r, &body); perr != nil {
		writeError(w, perr)
		return
	}
	ids, perr := parseTrialExtendUserIDs(body.UserIDs)
	if perr != nil {
		writeError(w, perr)
		return
	}
	if body.Days < 1 || body.Days > maxTrialExtendDays {
		writeError(w, badRequest("invalid_days", "days must be between 1 and 365"))
		return
	}
	a, err := h.currentActor(r)
	if err != nil {
		h.fail(w, r, "resolve staff actor", err)
		return
	}

	var moved []TrialExtended
	err = h.Runner.InTx(r.Context(), func(tx Tx) error {
		m, err := tx.ExtendUserTrials(r.Context(), ids, body.Days)
		if err != nil {
			return err
		}
		moved = m
		for _, t := range m {
			if err := audit.Record(r.Context(), tx, a.staffEntry(audit.Entry{
				Action:     audit.ActionUserTrialExtended,
				TargetType: targetUser,
				TargetID:   t.ID,
				Detail: map[string]any{
					"days":          body.Days,
					"trial_ends_at": t.TrialEndsAt.UTC().Format(time.RFC3339),
					"new_trial":     t.NewTrial,
				},
			})); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		h.fail(w, r, "extend user trials", err)
		return
	}

	updated := make([]map[string]any, 0, len(moved))
	extended := make(map[string]bool, len(moved))
	for _, t := range moved {
		extended[t.ID] = true
		updated = append(updated, map[string]any{
			"user_id":       t.ID,
			"trial_ends_at": t.TrialEndsAt.UTC().Format(time.RFC3339),
			"new_trial":     t.NewTrial,
		})
	}
	skipped := make([]string, 0)
	for _, id := range ids {
		if !extended[id] {
			skipped = append(skipped, id)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"updated": updated, "skipped": skipped})
}
