package handler

import (
	"net/http"

	"github.com/TuPK/multica/server/internal/projectaccess"
)

// refuseUploadOverQuota answers an upload the locked quota check refused after
// its object was stored, and takes the object back.
func (h *Handler) refuseUploadOverQuota(w http.ResponseWriter, r *http.Request, err error, role, link string) bool {
	if !writeStorageLimitReached(w, err, !projectaccess.IsGuestRole(role)) {
		return false
	}
	h.deleteS3Objects(r.Context(), []string{link})
	return true
}
