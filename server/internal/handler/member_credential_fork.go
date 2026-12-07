package handler

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/TuPK/multica/server/internal/projectaccess"
	"github.com/TuPK/multica/server/internal/service"
	db "github.com/TuPK/multica/server/pkg/db/generated"
)

// Professional credentials of workspace members over HTTP (profession packs, spec 7.1). Every route answers 404 while
// the profession_packs flag is off. A member declares their own credential; an owner or admin confirms or revokes it.
// The number and the issuer are shown only to the holder and to the owners and admins.

// credentialJSONBodyLimit caps the declaration body.
const credentialJSONBodyLimit = 16 << 10

type credentialResponse struct {
	ID          string     `json:"id"`
	UserID      string     `json:"user_id"`
	Kind        string     `json:"kind"`
	Number      *string    `json:"number"`
	Issuer      *string    `json:"issuer"`
	ValidUntil  *string    `json:"valid_until"`
	Status      string     `json:"status"`
	ConfirmedAt *time.Time `json:"confirmed_at"`
	RevokedAt   *time.Time `json:"revoked_at"`
	CreatedAt   time.Time  `json:"created_at"`
}

type credentialListResponse struct {
	Credentials []credentialResponse `json:"credentials"`
}

type declareCredentialRequest struct {
	Kind       string  `json:"kind"`
	Number     string  `json:"number"`
	Issuer     string  `json:"issuer"`
	ValidUntil *string `json:"valid_until"`
}

// credentialView renders a credential for viewer. Everyone sees the kind, the status and the dates; the number and the
// issuer only to the holder and to the owners and admins.
func credentialView(c db.MemberCredential, viewer db.Member, now time.Time) credentialResponse {
	out := credentialResponse{
		ID:        uuidToString(c.ID),
		UserID:    uuidToString(c.UserID),
		Kind:      c.Kind,
		Status:    service.CredentialStatusOf(c, now),
		CreatedAt: c.CreatedAt.Time,
	}
	if c.UserID == viewer.UserID || roleAllowed(viewer.Role, "owner", "admin") {
		number, issuer := c.Number, c.Issuer
		out.Number = &number
		out.Issuer = &issuer
	}
	if c.ValidUntil.Valid {
		day := c.ValidUntil.Time.Format(regulationDayLayout)
		out.ValidUntil = &day
	}
	if c.ConfirmedAt.Valid {
		t := c.ConfirmedAt.Time
		out.ConfirmedAt = &t
	}
	if c.RevokedAt.Valid {
		t := c.RevokedAt.Time
		out.RevokedAt = &t
	}
	return out
}

// credentialWriter returns the workspace member making a credential request. Agents and machine tokens are refused,
// and guests cannot declare. Confirming and revoking are for owners and admins.
func (h *Handler) credentialWriter(w http.ResponseWriter, r *http.Request, workspaceID string, adminOnly bool) (db.Member, bool) {
	if isMachineCredentialActor(r) {
		writeError(w, http.StatusForbidden, humanActorOnlyMessage)
		return db.Member{}, false
	}
	member, ok := h.workspaceMember(w, r, workspaceID)
	if !ok {
		return db.Member{}, false
	}
	if adminOnly {
		if !roleAllowed(member.Role, "owner", "admin") {
			writeErrorCode(w, http.StatusForbidden, "credential_admin_only", "only the owner or an admin can confirm or revoke a credential")
			return db.Member{}, false
		}
		return member, true
	}
	if projectaccess.IsGuestRole(member.Role) || !roleAllowed(member.Role, "owner", "admin", "member") {
		writeErrorCode(w, http.StatusForbidden, "credential_member_only", "only a workspace member can declare a credential")
		return db.Member{}, false
	}
	return member, true
}

// ListCredentials returns the workspace's credentials with their status today.
func (h *Handler) ListCredentials(w http.ResponseWriter, r *http.Request) {
	if !h.professionPacksEnabled(w, r) {
		return
	}
	workspaceID := workspaceIDFromURL(r, "id")
	viewer, ok := h.workspaceMember(w, r, workspaceID)
	if !ok {
		return
	}
	wsUUID, ok := parseUUIDOrBadRequest(w, workspaceID, "workspace id")
	if !ok {
		return
	}
	rows, err := h.credentialService().List(r.Context(), wsUUID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list credentials")
		return
	}
	now := time.Now()
	out := make([]credentialResponse, 0, len(rows))
	for _, c := range rows {
		out = append(out, credentialView(c, viewer, now))
	}
	writeJSON(w, http.StatusOK, credentialListResponse{Credentials: out})
}

// DeclareCredential records a credential of the caller. It is unconfirmed until an owner or admin confirms it.
func (h *Handler) DeclareCredential(w http.ResponseWriter, r *http.Request) {
	if !h.professionPacksEnabled(w, r) {
		return
	}
	workspaceID := workspaceIDFromURL(r, "id")
	member, ok := h.credentialWriter(w, r, workspaceID, false)
	if !ok {
		return
	}
	wsUUID, ok := parseUUIDOrBadRequest(w, workspaceID, "workspace id")
	if !ok {
		return
	}
	var req declareCredentialRequest
	r.Body = http.MaxBytesReader(w, r.Body, credentialJSONBodyLimit)
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	in := service.CredentialDeclaration{Kind: req.Kind, Number: req.Number, Issuer: req.Issuer}
	if req.ValidUntil != nil && *req.ValidUntil != "" {
		day, err := time.Parse(regulationDayLayout, *req.ValidUntil)
		if err != nil {
			writeErrorCode(w, http.StatusBadRequest, "credential_valid_until_invalid", "valid_until must be a day, YYYY-MM-DD")
			return
		}
		in.ValidUntil = pgtype.Date{Time: day, Valid: true}
	}
	cred, err := h.credentialService().Declare(r.Context(), wsUUID, member.UserID, in, time.Now())
	if code, msg, bad := credentialInputError(err); bad {
		writeErrorCode(w, http.StatusBadRequest, code, msg)
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to declare the credential")
		return
	}
	writeJSON(w, http.StatusCreated, credentialView(cred, member, time.Now()))
}

// ConfirmCredential marks a credential confirmed by the caller, an owner or admin.
func (h *Handler) ConfirmCredential(w http.ResponseWriter, r *http.Request) {
	h.changeCredential(w, r, func(ctx context.Context, svc *service.MemberCredentialService, ws, id pgtype.UUID, actor service.GovernanceActor, now time.Time) (db.MemberCredential, error) {
		return svc.Confirm(ctx, ws, id, actor, now)
	})
}

// RevokeCredential withdraws a credential. A revoked credential cannot sign again.
func (h *Handler) RevokeCredential(w http.ResponseWriter, r *http.Request) {
	h.changeCredential(w, r, func(ctx context.Context, svc *service.MemberCredentialService, ws, id pgtype.UUID, actor service.GovernanceActor, now time.Time) (db.MemberCredential, error) {
		return svc.Revoke(ctx, ws, id, actor, now)
	})
}

// changeCredential runs a confirm or revoke for the caller, an owner or admin, and writes the credential's new view.
func (h *Handler) changeCredential(w http.ResponseWriter, r *http.Request,
	change func(ctx context.Context, svc *service.MemberCredentialService, ws, id pgtype.UUID, actor service.GovernanceActor, now time.Time) (db.MemberCredential, error)) {
	if !h.professionPacksEnabled(w, r) {
		return
	}
	workspaceID := workspaceIDFromURL(r, "id")
	member, ok := h.credentialWriter(w, r, workspaceID, true)
	if !ok {
		return
	}
	wsUUID, ok := parseUUIDOrBadRequest(w, workspaceID, "workspace id")
	if !ok {
		return
	}
	credID, ok := parseUUIDOrBadRequest(w, chi.URLParam(r, "credentialId"), "credential id")
	if !ok {
		return
	}
	actor := service.GovernanceActor{Type: service.GovernanceActorMember, ID: member.UserID}
	now := time.Now()
	cred, err := change(r.Context(), h.credentialService(), wsUUID, credID, actor, now)
	switch {
	case errors.Is(err, service.ErrCredentialNotFound):
		writeErrorCode(w, http.StatusNotFound, "credential_not_found", "credential not found")
		return
	case errors.Is(err, service.ErrCredentialRevoked):
		writeErrorCode(w, http.StatusConflict, "credential_revoked", "the credential is revoked")
		return
	case err != nil:
		writeError(w, http.StatusInternalServerError, "failed to change the credential")
		return
	}
	writeJSON(w, http.StatusOK, credentialView(cred, member, now))
}

// credentialInputError maps a declaration the service refused to a 400 code. ok is false for any other error.
func credentialInputError(err error) (code, msg string, ok bool) {
	switch {
	case errors.Is(err, service.ErrCredentialKind):
		return "credential_kind_invalid", "kind is not a supported credential kind", true
	case errors.Is(err, service.ErrCredentialNumber):
		return "credential_number_invalid", "number is required and at most 64 characters", true
	case errors.Is(err, service.ErrCredentialIssuer):
		return "credential_issuer_invalid", "issuer is at most 200 characters", true
	}
	return "", "", false
}

func (h *Handler) credentialService() *service.MemberCredentialService {
	return &service.MemberCredentialService{Queries: h.Queries, TxStarter: h.TxStarter}
}
