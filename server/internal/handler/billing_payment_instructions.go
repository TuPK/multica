package handler

import (
	"encoding/json"
	"log/slog"
	"net/http"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/TuPK/multica/server/internal/cloudruntime"
	"github.com/TuPK/multica/server/internal/logger"
	db "github.com/TuPK/multica/server/pkg/db/generated"
)

// paymentInstructionsJSON is how to pay one order, as the platform returns it.
// The server forwards it unchanged and holds no bank configuration of its own.
type paymentInstructionsJSON struct {
	BankName      string `json:"bank_name"`
	BankShortName string `json:"bank_short_name,omitempty"`
	AccountName   string `json:"account_name"`
	AccountNumber string `json:"account_number"`
	Amount        int64  `json:"amount"`
	TransferCode  string `json:"transfer_code"`
	BankBIN       string `json:"bank_bin,omitempty"`
	QRPayload     string `json:"qr_payload,omitempty"`
}

type platformPaymentInstructions struct {
	Orders map[string]paymentInstructionsJSON `json:"orders"`
}

// paymentInstructionsFor asks the platform for the instructions of the pending
// orders among orders, keyed by order id. The orders were loaded for
// workspaceUUID, so the platform is asked about that workspace only. An order
// missing from the result, or any failure of the call, reads as empty
// instructions: the order page still renders and the failure is logged without
// the response body.
func (h *Handler) paymentInstructionsFor(r *http.Request, workspaceUUID pgtype.UUID, orders ...db.BillingOrder) map[string]paymentInstructionsJSON {
	pending := false
	for _, o := range orders {
		if o.Status == "pending" {
			pending = true
			break
		}
	}
	userID := requestUserID(r)
	if !pending || userID == "" || h.CloudRuntime == nil || !h.CloudRuntime.Enabled() {
		return nil
	}
	resp, err := h.CloudRuntime.Do(r.Context(), cloudruntime.Request{
		Method:    http.MethodGet,
		Path:      "/api/v1/subscriptions/" + uuidToString(workspaceUUID) + "/payment-instructions",
		UserID:    userID,
		RequestID: cloudRuntimeRequestID(r),
		Op:        "billing",
	})
	if err != nil {
		slog.Warn("read payment instructions failed", append(logger.RequestAttrs(r), "error", err)...)
		return nil
	}
	if resp.StatusCode != http.StatusOK {
		slog.Warn("read payment instructions refused", append(logger.RequestAttrs(r), "status", resp.StatusCode)...)
		return nil
	}
	var parsed platformPaymentInstructions
	if err := json.Unmarshal(resp.Body, &parsed); err != nil {
		slog.Warn("read payment instructions: malformed response", logger.RequestAttrs(r)...)
		return nil
	}
	// Only orders this caller was loaded with can be shown.
	out := make(map[string]paymentInstructionsJSON, len(orders))
	for _, o := range orders {
		id := uuidToString(o.ID)
		if pi, ok := parsed.Orders[id]; ok && o.Status == "pending" {
			out[id] = pi
		}
	}
	return out
}
