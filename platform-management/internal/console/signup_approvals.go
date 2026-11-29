package console

import (
	"context"
	"errors"
	"net/http"

	"github.com/multica-ai/multica/platform-management/internal/signupapproval"
	"github.com/multica-ai/multica/platform-management/internal/staff"
)

// Signup approvals: an operator approves or rejects an account created by public
// signup (see signupapproval). The decision is the owner's required human wait.
// Read is for system_admin, admin and support; deciding is for system_admin and
// admin.

// SignupApprovals is the signup approval service of the console. *signupapproval.Service is one.
type SignupApprovals interface {
	Queue(ctx context.Context, limit int32) ([]signupapproval.User, error)
	Approve(ctx context.Context, by signupapproval.Actor, id string) (signupapproval.User, error)
	Reject(ctx context.Context, by signupapproval.Actor, id string) (signupapproval.User, error)
}

// signupQueueLimit bounds one answer of the pending queue. Accounts beyond it
// show after the operator decides the first page.
const signupQueueLimit = 200

// listSignupApprovals returns the pending signup accounts, oldest first.
func (h *Handler) listSignupApprovals(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.scopeFor(w, r, staff.ActionSignupApprovalsRead); !ok {
		return
	}
	users, err := h.SignupApprovals.Queue(r.Context(), signupQueueLimit)
	if err != nil {
		h.fail(w, r, "list signup approvals", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"users": users})
}

func (h *Handler) approveSignupApproval(w http.ResponseWriter, r *http.Request) {
	h.decideSignup(w, r, true)
}

func (h *Handler) rejectSignupApproval(w http.ResponseWriter, r *http.Request) {
	h.decideSignup(w, r, false)
}

func (h *Handler) decideSignup(w http.ResponseWriter, r *http.Request, approve bool) {
	if _, ok := h.scopeFor(w, r, staff.ActionSignupApprovalsDecide); !ok {
		return
	}
	id, perr := pathID(r, "id")
	if perr != nil {
		writeError(w, perr)
		return
	}
	a, err := h.currentActor(r)
	if err != nil {
		h.fail(w, r, "resolve staff actor", err)
		return
	}
	by := signupapproval.Actor{ID: a.ID, Label: a.Email}
	var user signupapproval.User
	if approve {
		user, err = h.SignupApprovals.Approve(r.Context(), by, id)
	} else {
		user, err = h.SignupApprovals.Reject(r.Context(), by, id)
	}
	if err != nil {
		h.failSignup(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, user)
}

// failSignup answers a refused decision with its status and code, an unknown
// account with 404, and anything else as fail does.
func (h *Handler) failSignup(w http.ResponseWriter, r *http.Request, err error) {
	var se *signupapproval.Error
	switch {
	case errors.As(err, &se):
		body := map[string]any{"error": se.Message, "code": se.Code}
		for k, v := range se.Extra {
			body[k] = v
		}
		writeJSON(w, se.Status, body)
	case errors.Is(err, signupapproval.ErrNotFound):
		writeError(w, notFound())
	default:
		h.fail(w, r, "decide signup approval", err)
	}
}
