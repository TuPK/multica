package handler

import (
	"context"
	"log/slog"

	db "github.com/multica-ai/multica/server/pkg/db/generated"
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
	return resp
}
