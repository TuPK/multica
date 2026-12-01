package handler

import (
	"context"
	"log/slog"

	db "github.com/TuPK/multica/server/pkg/db/generated"
)

func (h *Handler) userResponseForRequest(ctx context.Context, u db.User) UserResponse {
	resp := h.userToResponse(u)
	if h.Queries == nil {
		return resp
	}
	isStaff, err := h.Queries.IsPlatformStaff(ctx, u.ID)
	if err != nil {
		slog.Warn("failed to check platform staff status", "user_id", uuidToString(u.ID), "error", err)
		return resp
	}
	resp.IsPlatformStaff = isStaff
	if isAdmin, err := h.Queries.IsPlatformSystemAdmin(ctx, u.ID); err != nil {
		slog.Warn("failed to check system admin status", "user_id", uuidToString(u.ID), "error", err)
	} else {
		resp.IsPlatformSystemAdmin = isAdmin
	}
	h.applyTrialState(ctx, &resp, u)
	return resp
}
