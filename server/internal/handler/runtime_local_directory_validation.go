package handler

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/TuPK/multica/server/internal/logger"
	obsmetrics "github.com/TuPK/multica/server/internal/metrics"
	"github.com/TuPK/multica/server/pkg/protocol"
	"github.com/go-chi/chi/v5"
)

// Local directory validation store
//
// The web app types a folder path and names one of the user's machines. The
// path has to be checked on that machine, because only it can see the folder.
// The server cannot call the daemon, so this uses the same pending-request
// pattern as the model list: the request is queued, the daemon claims it on
// its next heartbeat, checks the path, and reports back. Unlike the model list,
// the caller waits here for the report, so the browser gets one response.
//
// Like the model list, the store must be shared across API replicas. The
// Redis-backed implementation is used when Redis is configured.

// LocalDirectoryValidationStatus is the lifecycle of one folder check.
type LocalDirectoryValidationStatus string

const (
	LocalDirectoryValidationPending   LocalDirectoryValidationStatus = "pending"
	LocalDirectoryValidationRunning   LocalDirectoryValidationStatus = "running"
	LocalDirectoryValidationCompleted LocalDirectoryValidationStatus = "completed"
	LocalDirectoryValidationFailed    LocalDirectoryValidationStatus = "failed"
	LocalDirectoryValidationTimeout   LocalDirectoryValidationStatus = "timeout"
)

// LocalDirectoryValidationRequest is one queued or finished folder check. The
// path is kept so the claiming heartbeat can hand it to the daemon.
type LocalDirectoryValidationRequest struct {
	ID           string                         `json:"id"`
	RuntimeID    string                         `json:"runtime_id"`
	Path         string                         `json:"path"`
	Status       LocalDirectoryValidationStatus `json:"status"`
	OK           bool                           `json:"ok"`
	Reason       string                         `json:"reason,omitempty"`
	Error        string                         `json:"error,omitempty"`
	CreatedAt    time.Time                      `json:"created_at"`
	UpdatedAt    time.Time                      `json:"updated_at"`
	RunStartedAt *time.Time                     `json:"run_started_at,omitempty"`
}

// localDirectoryValidationTimeout bounds the whole check. It applies both to a
// request nobody claims and to a claimed request whose report never arrives,
// and it is also how long the HTTP handler waits. Twenty seconds covers one
// scheduled heartbeat (15s) when the wakeup hint is dropped. A variable only so
// tests can shorten the wait.
var localDirectoryValidationTimeout = 20 * time.Second

const (
	// localDirectoryValidationStoreRetention bounds how long a record lives.
	// It is longer than the timeout so the final state can still be read.
	localDirectoryValidationStoreRetention = 2 * time.Minute
	// localDirectoryValidationPollInterval is how often the handler re-reads
	// the request while it waits for the daemon.
	localDirectoryValidationPollInterval = 200 * time.Millisecond
	// localDirectoryValidationMaxPathLength caps the path. Linux and macOS
	// limit a full path to PATH_MAX (4096 bytes); a longer string cannot name
	// a folder.
	localDirectoryValidationMaxPathLength = 4096
)

// localDirectoryValidationReasons are the reasons a daemon may report for a
// failed check. They match the desktop app's reasons, plus "unsupported", which
// the desktop also uses. The daemon does not send "unsupported" today.
var localDirectoryValidationReasons = map[string]bool{
	"not_absolute":    true,
	"not_found":       true,
	"not_a_directory": true,
	"not_readable":    true,
	"not_writable":    true,
	"error":           true,
	"unsupported":     true,
	"restricted":      true,
}

// LocalDirectoryValidationStore is the contract every backend satisfies.
type LocalDirectoryValidationStore interface {
	Create(ctx context.Context, runtimeID, path string) (*LocalDirectoryValidationRequest, error)
	Get(ctx context.Context, id string) (*LocalDirectoryValidationRequest, error)
	// HasPending is the cheap probe used by the heartbeat hot path.
	HasPending(ctx context.Context, runtimeID string) (bool, error)
	PopPending(ctx context.Context, runtimeID string) (*LocalDirectoryValidationRequest, error)
	Complete(ctx context.Context, id string, ok bool, reason string) error
	Fail(ctx context.Context, id string, errMsg string) error
}

func localDirectoryValidationTerminal(status LocalDirectoryValidationStatus) bool {
	return status == LocalDirectoryValidationCompleted ||
		status == LocalDirectoryValidationFailed ||
		status == LocalDirectoryValidationTimeout
}

// applyLocalDirectoryValidationTimeout moves a request to timeout once it has
// waited past the threshold. It reports whether the record changed.
func applyLocalDirectoryValidationTimeout(req *LocalDirectoryValidationRequest, now time.Time) bool {
	switch req.Status {
	case LocalDirectoryValidationPending:
		if now.Sub(req.CreatedAt) > localDirectoryValidationTimeout {
			req.Status = LocalDirectoryValidationTimeout
			req.Error = "daemon did not respond in time"
			req.UpdatedAt = now
			return true
		}
	case LocalDirectoryValidationRunning:
		if req.RunStartedAt != nil && now.Sub(*req.RunStartedAt) > localDirectoryValidationTimeout {
			req.Status = LocalDirectoryValidationTimeout
			req.Error = "daemon did not finish in time"
			req.UpdatedAt = now
			return true
		}
	}
	return false
}

// InMemoryLocalDirectoryValidationStore is the single-node implementation. It
// is the default when Redis is not configured, and it suits self-hosted
// single-node installs and the test suite.
type InMemoryLocalDirectoryValidationStore struct {
	mu       sync.Mutex
	requests map[string]*LocalDirectoryValidationRequest
}

func NewInMemoryLocalDirectoryValidationStore() *InMemoryLocalDirectoryValidationStore {
	return &InMemoryLocalDirectoryValidationStore{requests: make(map[string]*LocalDirectoryValidationRequest)}
}

func (s *InMemoryLocalDirectoryValidationStore) Create(_ context.Context, runtimeID, path string) (*LocalDirectoryValidationRequest, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	for id, req := range s.requests {
		if time.Since(req.CreatedAt) > localDirectoryValidationStoreRetention {
			delete(s.requests, id)
		}
	}

	now := time.Now()
	req := &LocalDirectoryValidationRequest{
		ID:        randomID(),
		RuntimeID: runtimeID,
		Path:      path,
		Status:    LocalDirectoryValidationPending,
		CreatedAt: now,
		UpdatedAt: now,
	}
	s.requests[req.ID] = req
	return cloneLocalDirectoryValidationRequest(req), nil
}

func (s *InMemoryLocalDirectoryValidationStore) Get(_ context.Context, id string) (*LocalDirectoryValidationRequest, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	req, ok := s.requests[id]
	if !ok {
		return nil, nil
	}
	applyLocalDirectoryValidationTimeout(req, time.Now())
	return cloneLocalDirectoryValidationRequest(req), nil
}

func (s *InMemoryLocalDirectoryValidationStore) HasPending(_ context.Context, runtimeID string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	now := time.Now()
	for _, req := range s.requests {
		applyLocalDirectoryValidationTimeout(req, now)
		if req.RuntimeID == runtimeID && req.Status == LocalDirectoryValidationPending {
			return true, nil
		}
	}
	return false, nil
}

func (s *InMemoryLocalDirectoryValidationStore) PopPending(_ context.Context, runtimeID string) (*LocalDirectoryValidationRequest, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	var oldest *LocalDirectoryValidationRequest
	now := time.Now()
	for _, req := range s.requests {
		applyLocalDirectoryValidationTimeout(req, now)
		if req.RuntimeID == runtimeID && req.Status == LocalDirectoryValidationPending {
			if oldest == nil || req.CreatedAt.Before(oldest.CreatedAt) {
				oldest = req
			}
		}
	}
	if oldest == nil {
		return nil, nil
	}
	oldest.Status = LocalDirectoryValidationRunning
	startedAt := now
	oldest.RunStartedAt = &startedAt
	oldest.UpdatedAt = now
	return cloneLocalDirectoryValidationRequest(oldest), nil
}

func (s *InMemoryLocalDirectoryValidationStore) Complete(_ context.Context, id string, ok bool, reason string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if req, found := s.requests[id]; found {
		req.Status = LocalDirectoryValidationCompleted
		req.OK = ok
		req.Reason = reason
		req.UpdatedAt = time.Now()
	}
	return nil
}

func (s *InMemoryLocalDirectoryValidationStore) Fail(_ context.Context, id string, errMsg string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if req, found := s.requests[id]; found {
		req.Status = LocalDirectoryValidationFailed
		req.Error = errMsg
		req.UpdatedAt = time.Now()
	}
	return nil
}

// cloneLocalDirectoryValidationRequest returns a copy so a caller cannot race
// the store's own mutation of the record.
func cloneLocalDirectoryValidationRequest(req *LocalDirectoryValidationRequest) *LocalDirectoryValidationRequest {
	out := *req
	if req.RunStartedAt != nil {
		started := *req.RunStartedAt
		out.RunStartedAt = &started
	}
	return &out
}

// LocalDirectoryValidationResponse is the body of a successful check. Reason is
// set only when OK is false.
type LocalDirectoryValidationResponse struct {
	OK     bool   `json:"ok"`
	Reason string `json:"reason,omitempty"`
}

// validateLocalDirectoryValidationPath returns the reason a path cannot be
// checked, or "" when it can. The daemon checks existence; this only rejects
// input that could never name a folder.
func validateLocalDirectoryValidationPath(path string) string {
	switch {
	case path == "":
		return "path is required"
	case len(path) > localDirectoryValidationMaxPathLength:
		return "path is too long"
	case strings.ContainsRune(path, 0):
		return "path must not contain NUL characters"
	case !isAbsoluteLocalPath(path):
		return "path must be absolute"
	}
	return ""
}

// restrictedLocalDirectoryRoots are OS folders no project lives in. Each entry
// is refused together with everything under it. The exact-only entries are
// refused as themselves only, since /var/www or /home/me/project are ordinary
// project folders. Paths are compared after cleaning; the list is per OS family.
var (
	restrictedPosixSubtrees = []string{"/bin", "/boot", "/dev", "/etc", "/lib", "/lib64", "/private/etc", "/proc", "/sbin", "/sys", "/usr", "/System", "/Library"}
	restrictedPosixExact    = []string{"/", "/root", "/home", "/Users", "/Users/Shared", "/var", "/tmp", "/private"}
	restrictedWindowsTrees  = []string{`c:\windows`, `c:\program files`, `c:\program files (x86)`, `c:\programdata`}
	restrictedWindowsExact  = []string{`c:\users`}
)

// restrictedLocalDirectoryPath reports whether a folder path names an OS root or
// system folder. The server refuses these before asking any daemon, so the
// check needs no machine. Drive roots such as "D:\" are restricted too.
func restrictedLocalDirectoryPath(p string) bool {
	if w, ok := normalizeWindowsDrivePath(p); ok {
		if len(w) == 2 { // a drive root, e.g. "D:\"
			return true
		}
		return containsPathOrTree(w, restrictedWindowsExact, nil) || containsPathOrTree(w, nil, restrictedWindowsTrees)
	}
	clean := filepath.Clean(p)
	return containsPathOrTree(clean, restrictedPosixExact, nil) || containsPathOrTree(clean, nil, restrictedPosixSubtrees)
}

// normalizeWindowsDrivePath returns the lower-case canonical form of a Windows
// drive path, as the OS resolves it: either slash, repeated and trailing
// separators, "." and ".." segments, the \\?\ prefix, and trailing dots or spaces
// on a segment (Windows drops them) all collapse. ".." stops at the drive root.
// The result has no trailing separator, so a drive root is just "c:". ok is false
// when p does not start with a drive letter.
func normalizeWindowsDrivePath(p string) (string, bool) {
	p = strings.ReplaceAll(p, "/", `\`)
	p = strings.TrimPrefix(strings.TrimPrefix(p, `\\?\`), `\\.\`)
	if len(p) < 2 || p[1] != ':' || !isASCIILetter(p[0]) {
		return "", false
	}
	var kept []string
	for _, seg := range strings.Split(p[2:], `\`) {
		switch seg {
		case "", ".":
			continue
		case "..":
			if len(kept) > 0 {
				kept = kept[:len(kept)-1]
			}
			continue
		}
		if seg = strings.TrimRight(seg, ". "); seg != "" {
			kept = append(kept, seg)
		}
	}
	out := strings.ToLower(p[:2])
	for _, seg := range kept {
		out += `\` + strings.ToLower(seg)
	}
	return out, true
}

// containsPathOrTree reports whether p equals one of exact or is one of tree or
// under it. Tree entries are separated by the path separator implied by their
// form: a backslash for drive paths, a slash otherwise.
func containsPathOrTree(p string, exact, tree []string) bool {
	for _, e := range exact {
		if p == e {
			return true
		}
	}
	for _, t := range tree {
		if p == t || strings.HasPrefix(p, t+string(separatorFor(t))) {
			return true
		}
	}
	return false
}

func separatorFor(root string) byte {
	if strings.Contains(root, `\`) {
		return '\\'
	}
	return '/'
}

func isASCIILetter(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}

// ValidateRuntimeLocalDirectory asks the machine behind a runtime whether a
// folder path is an existing folder the daemon can read and write. The caller
// waits for the daemon's report, bounded by localDirectoryValidationTimeout.
//
// Only the runtime's owner may run it. The check reveals whether a path exists
// on that machine, which is the same privacy line the local-skills import draws.
func (h *Handler) ValidateRuntimeLocalDirectory(w http.ResponseWriter, r *http.Request) {
	runtimeID := chi.URLParam(r, "runtimeId")
	rt, ok := h.requireRuntimeLocalSkillAccess(w, r, obsmetrics.RuntimeLookupSourceRuntimeAPI, runtimeID)
	if !ok {
		return
	}

	var body struct {
		Path string `json:"path"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	// Trim as resource creation does, so the path checked is the path saved.
	path := strings.TrimSpace(body.Path)
	if msg := validateLocalDirectoryValidationPath(path); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	// Refused without a daemon round trip: no machine can make an OS folder a project.
	if restrictedLocalDirectoryPath(path) {
		writeJSON(w, http.StatusOK, LocalDirectoryValidationResponse{OK: false, Reason: "restricted"})
		return
	}
	if rt.status != "online" {
		writeError(w, http.StatusServiceUnavailable, "runtime is offline")
		return
	}

	req, err := h.LocalDirectoryValidationStore.Create(r.Context(), rt.runtimeID, path)
	if err != nil {
		if writeRequestCancellation(w, r, err) {
			return
		}
		slog.Warn("enqueue local directory validation failed", append(logger.RequestAttrs(r), "error", err)...)
		writeError(w, http.StatusInternalServerError, "failed to enqueue folder check")
		return
	}
	h.requestDaemonPendingWork(rt.runtimeID, protocol.PendingWorkKindLocalDirectoryValidation)

	final, err := h.awaitLocalDirectoryValidation(r.Context(), req.ID)
	if err != nil {
		if writeRequestCancellation(w, r, err) {
			return
		}
		slog.Warn("load local directory validation failed", append(logger.RequestAttrs(r), "error", err)...)
		writeError(w, http.StatusInternalServerError, "failed to load folder check")
		return
	}
	switch {
	case final == nil || !localDirectoryValidationTerminal(final.Status):
		writeError(w, http.StatusGatewayTimeout, "the machine did not check the folder in time; make sure it is online")
	case final.Status == LocalDirectoryValidationCompleted:
		writeJSON(w, http.StatusOK, LocalDirectoryValidationResponse{OK: final.OK, Reason: final.Reason})
	case final.Status == LocalDirectoryValidationFailed:
		writeError(w, http.StatusBadGateway, "the machine could not check the folder")
	default:
		writeError(w, http.StatusGatewayTimeout, "the machine did not check the folder in time; make sure it is online")
	}
}

// awaitLocalDirectoryValidation polls the store until the request reaches a
// terminal state or the wait ends. A nil request with a nil error means the wait
// ended first.
func (h *Handler) awaitLocalDirectoryValidation(ctx context.Context, id string) (*LocalDirectoryValidationRequest, error) {
	deadline := time.NewTimer(localDirectoryValidationTimeout)
	defer deadline.Stop()
	poll := time.NewTicker(localDirectoryValidationPollInterval)
	defer poll.Stop()
	for {
		req, err := h.LocalDirectoryValidationStore.Get(ctx, id)
		if err != nil {
			return nil, err
		}
		if req != nil && localDirectoryValidationTerminal(req.Status) {
			return req, nil
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-deadline.C:
			return nil, nil
		case <-poll.C:
		}
	}
}

// ReportLocalDirectoryValidationResult receives a folder check from the daemon.
func (h *Handler) ReportLocalDirectoryValidationResult(w http.ResponseWriter, r *http.Request) {
	runtimeID := chi.URLParam(r, "runtimeId")
	if _, ok := h.requireDaemonRuntimeAccess(w, r, runtimeID); !ok {
		return
	}
	requestID := chi.URLParam(r, "requestId")

	existing, err := h.LocalDirectoryValidationStore.Get(r.Context(), requestID)
	if err != nil {
		slog.Warn("load local directory validation failed", append(logger.RequestAttrs(r), "error", err)...)
		writeError(w, http.StatusInternalServerError, "failed to load request")
		return
	}
	if existing == nil || existing.RuntimeID != runtimeID {
		writeError(w, http.StatusNotFound, "request not found")
		return
	}
	if localDirectoryValidationTerminal(existing.Status) {
		// A retried report for a check that already finished or timed out.
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
		return
	}

	var body struct {
		Status string `json:"status"` // "completed" or "failed"
		OK     bool   `json:"ok"`
		Reason string `json:"reason"`
		Error  string `json:"error"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	switch body.Status {
	case "completed":
		reason := ""
		if !body.OK {
			if !localDirectoryValidationReasons[body.Reason] {
				writeError(w, http.StatusBadRequest, "unknown validation reason")
				return
			}
			reason = body.Reason
		}
		if err := h.LocalDirectoryValidationStore.Complete(r.Context(), requestID, body.OK, reason); err != nil {
			slog.Error("LocalDirectoryValidationStore Complete failed", "error", err, "request_id", requestID)
			writeError(w, http.StatusInternalServerError, "failed to persist completion")
			return
		}
	case "failed":
		if err := h.LocalDirectoryValidationStore.Fail(r.Context(), requestID, body.Error); err != nil {
			slog.Error("LocalDirectoryValidationStore Fail failed", "error", err, "request_id", requestID)
			writeError(w, http.StatusInternalServerError, "failed to persist failure")
			return
		}
	default:
		writeError(w, http.StatusBadRequest, "status must be completed or failed")
		return
	}

	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}
