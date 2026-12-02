package handler

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math/big"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/TuPK/multica/platform-management/audit"
	"github.com/TuPK/multica/server/internal/auth"
	db "github.com/TuPK/multica/server/pkg/db/generated"
)

// Device-code sign-in for the delegora CLI. `delegora login` asks the server for
// a device code and a short user code, shows the user code, and polls with the
// device code. The signed-in user enters the user code on the web (/device).
// The CLI never receives a browser callback, so this works over SSH and from
// any machine that can reach the server.
const (
	cliDeviceCodeTTL    = 10 * time.Minute
	cliDevicePollSecs   = 5
	cliDevicePATDays    = 90
	cliDeviceNameMax    = 100
	cliUserCodeLength   = 8
	cliUserCodeAlphabet = "BCDFGHJKLMNPQRSTVWXZ23456789"
)

// cliDeviceError is the JSON error body the poll endpoint returns, using the
// OAuth device-flow error names the CLI branches on.
type cliDeviceError struct {
	Error string `json:"error"`
}

type CreateCLIDeviceLoginResponse struct {
	DeviceCode string `json:"device_code"`
	UserCode   string `json:"user_code"`
	ExpiresIn  int    `json:"expires_in"`
	Interval   int    `json:"interval"`
}

// CreateCLIDeviceLogin starts a device login. It is unauthenticated, so it is
// rate limited at the route. Only a hash of the device code is stored.
func (h *Handler) CreateCLIDeviceLogin(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ClientName string `json:"client_name"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(r.Body).Decode(&req)
	}
	clientName := strings.TrimSpace(req.ClientName)
	if clientName == "" {
		clientName = "unknown"
	}
	if len(clientName) > cliDeviceNameMax {
		clientName = clientName[:cliDeviceNameMax]
	}

	deviceCode, err := randomHex(32)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to start sign-in")
		return
	}
	userCode, err := newCLIUserCode()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to start sign-in")
		return
	}

	expiresAt := time.Now().Add(cliDeviceCodeTTL)
	if _, err := h.Queries.InsertCLIDeviceLogin(r.Context(), db.InsertCLIDeviceLoginParams{
		DeviceCodeHash: auth.HashToken(deviceCode),
		UserCode:       userCode,
		ClientName:     clientName,
		ExpiresAt:      pgtype.Timestamptz{Time: expiresAt, Valid: true},
	}); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to start sign-in")
		return
	}

	writeJSON(w, http.StatusOK, CreateCLIDeviceLoginResponse{
		DeviceCode: deviceCode,
		UserCode:   formatCLIUserCode(userCode),
		ExpiresIn:  int(cliDeviceCodeTTL.Seconds()),
		Interval:   cliDevicePollSecs,
	})
}

// PollCLIDeviceLogin is called by the CLI until the user approves. Pending and
// expired states are 400 responses with an OAuth-style error. On approval the
// login row is consumed and a personal access token is issued in the same
// transaction, so a token is returned at most once.
func (h *Handler) PollCLIDeviceLogin(w http.ResponseWriter, r *http.Request) {
	var req struct {
		DeviceCode string `json:"device_code"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.DeviceCode == "" {
		writeJSON(w, http.StatusBadRequest, cliDeviceError{Error: "invalid_request"})
		return
	}

	login, err := h.Queries.GetCLIDeviceLoginByDeviceCodeHash(r.Context(), auth.HashToken(req.DeviceCode))
	if errors.Is(err, pgx.ErrNoRows) {
		writeJSON(w, http.StatusBadRequest, cliDeviceError{Error: "invalid_device_code"})
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to check sign-in")
		return
	}
	if login.Status == "consumed" {
		writeJSON(w, http.StatusBadRequest, cliDeviceError{Error: "invalid_device_code"})
		return
	}
	if !login.ExpiresAt.Valid || !time.Now().Before(login.ExpiresAt.Time) {
		writeJSON(w, http.StatusBadRequest, cliDeviceError{Error: "expired_token"})
		return
	}
	if login.Status != "approved" {
		writeJSON(w, http.StatusBadRequest, cliDeviceError{Error: "authorization_pending"})
		return
	}

	token, err := h.issueCLIDeviceToken(r, login)
	if errors.Is(err, pgx.ErrNoRows) {
		// Another poll consumed the row first.
		writeJSON(w, http.StatusBadRequest, cliDeviceError{Error: "invalid_device_code"})
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to issue token")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"token": token})
}

// issueCLIDeviceToken consumes an approved login and mints its PAT in one
// transaction. It returns pgx.ErrNoRows when the login was already consumed.
func (h *Handler) issueCLIDeviceToken(r *http.Request, login db.CliDeviceLogin) (string, error) {
	rawToken, err := auth.GeneratePATToken()
	if err != nil {
		return "", err
	}
	prefix := rawToken
	if len(prefix) > 12 {
		prefix = prefix[:12]
	}

	tx, err := h.TxStarter.Begin(r.Context())
	if err != nil {
		return "", err
	}
	defer tx.Rollback(r.Context())

	qtx := h.Queries.WithTx(tx)
	if _, err := qtx.ConsumeCLIDeviceLogin(r.Context(), login.ID); err != nil {
		return "", err
	}
	pat, err := qtx.CreatePersonalAccessToken(r.Context(), db.CreatePersonalAccessTokenParams{
		UserID:      login.UserID,
		Name:        "CLI (" + login.ClientName + ")",
		TokenHash:   auth.HashToken(rawToken),
		TokenPrefix: prefix,
		ExpiresAt:   pgtype.Timestamptz{Time: time.Now().Add(cliDevicePATDays * 24 * time.Hour), Valid: true},
	})
	if err != nil {
		return "", err
	}
	// The poll request carries no session, so the audit actor is the approving
	// user, read from the same transaction.
	user, err := qtx.GetUser(r.Context(), login.UserID)
	if err != nil {
		return "", err
	}
	if err := h.recordAudit(r, tx, audit.Entry{
		ActorType:   audit.ActorMember,
		ActorID:     uuidToString(user.ID),
		ActorLabel:  user.Email,
		Action:      audit.ActionPATCreated,
		TargetType:  "personal_access_token",
		TargetID:    uuidToString(pat.ID),
		TargetLabel: pat.Name,
	}); err != nil {
		return "", err
	}
	if err := tx.Commit(r.Context()); err != nil {
		return "", err
	}
	return rawToken, nil
}

// ApproveCLIDeviceLogin binds a pending user code to the signed-in person. Only
// a human session may approve, so an agent run cannot sign a CLI in as its owner.
func (h *Handler) ApproveCLIDeviceLogin(w http.ResponseWriter, r *http.Request) {
	if isMachineCredentialActor(r) {
		writeError(w, http.StatusForbidden, humanActorOnlyMessage)
		return
	}
	userID, ok := requireUserID(w, r)
	if !ok {
		return
	}

	var req struct {
		UserCode string `json:"user_code"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	code, ok := normalizeCLIUserCode(req.UserCode)
	if !ok {
		writeErrorCode(w, http.StatusBadRequest, "invalid_code", "the device code is not valid")
		return
	}

	_, err := h.Queries.ApproveCLIDeviceLogin(r.Context(), db.ApproveCLIDeviceLoginParams{
		UserCode: code,
		UserID:   parseUUID(userID),
	})
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusNotFound, "code not found or expired")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to approve sign-in")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "approved"})
}

// newCLIUserCode returns a random user code of cliUserCodeLength characters
// from cliUserCodeAlphabet. The alphabet drops vowels and look-alike digits so
// the code is easy to read and type.
func newCLIUserCode() (string, error) {
	var b strings.Builder
	max := big.NewInt(int64(len(cliUserCodeAlphabet)))
	for i := 0; i < cliUserCodeLength; i++ {
		n, err := rand.Int(rand.Reader, max)
		if err != nil {
			return "", err
		}
		b.WriteByte(cliUserCodeAlphabet[n.Int64()])
	}
	return b.String(), nil
}

// formatCLIUserCode renders a stored code as XXXX-XXXX for display.
func formatCLIUserCode(code string) string {
	if len(code) != cliUserCodeLength {
		return code
	}
	return code[:4] + "-" + code[4:]
}

// normalizeCLIUserCode accepts a code typed with or without the dash, in any
// case, and returns the stored form. ok is false if it has the wrong shape.
func normalizeCLIUserCode(input string) (string, bool) {
	code := strings.ToUpper(strings.NewReplacer("-", "", " ", "").Replace(strings.TrimSpace(input)))
	if len(code) != cliUserCodeLength {
		return "", false
	}
	for _, c := range code {
		if !strings.ContainsRune(cliUserCodeAlphabet, c) {
			return "", false
		}
	}
	return code, true
}

func randomHex(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}
