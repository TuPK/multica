package middleware

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"strings"

	"github.com/TuPK/multica/server/internal/auth"
	"github.com/TuPK/multica/server/internal/util"
)

// Managed-node (mcn_) tokens are narrowed to one workspace and to the daemon
// routes: a node runs the daemon and nothing else. This file holds that
// scoping; Auth and DaemonAuth call enforceCloudPATScope from their mcn_
// branch.

const cloudPATDaemonRoot = "/api/daemon"

// cloudPATBodyInspectLimit bounds how much of a request body is read to find
// its workspace_id. A larger body is refused rather than passed unchecked.
const cloudPATBodyInspectLimit = 8 << 20

// cloudPATRouteAllowed reports whether a managed-node token may call the
// route. The allowlist is the whole /api/daemon group (the daemon's calls
// measured in docs/specs/non-tech-experience/fleet-spike.md are a subset of
// it); every other route, including token renewal and all user routes, is
// refused. pattern is the request path or the route pattern; any method is
// allowed on an allowed route.
func cloudPATRouteAllowed(method, pattern string) bool {
	_ = method
	if pattern != cloudPATDaemonRoot && !strings.HasPrefix(pattern, cloudPATDaemonRoot+"/") {
		return false
	}
	for _, seg := range strings.Split(pattern, "/") {
		if seg == ".." || seg == "." {
			return false
		}
	}
	return true
}

// canonicalWorkspaceID returns the canonical UUID text of s, or false when s
// is not a UUID (a slug or any other selector is not accepted).
func canonicalWorkspaceID(s string) (string, bool) {
	id, err := util.ParseUUID(s)
	if err != nil {
		return "", false
	}
	return util.UUIDToString(id), true
}

// cloudPATRequestWorkspaces collects every workspace the request names: the
// path, the query, the selector headers and the body's workspace_id. ok is
// false when a selector cannot be compared to a workspace id (a slug, a
// non-string body field) or the body is too large to inspect.
func cloudPATRequestWorkspaces(r *http.Request) (named []string, ok bool) {
	add := func(s string) bool {
		id, valid := canonicalWorkspaceID(s)
		if !valid {
			return false
		}
		named = append(named, id)
		return true
	}

	if rest, found := strings.CutPrefix(r.URL.Path, cloudPATDaemonRoot+"/workspaces/"); found {
		seg, _, _ := strings.Cut(rest, "/")
		if seg != "" && !add(seg) {
			return nil, false
		}
	}
	if v := r.URL.Query().Get("workspace_id"); v != "" && !add(v) {
		return nil, false
	}
	if v := r.Header.Get("X-Workspace-ID"); v != "" && !add(v) {
		return nil, false
	}
	// A slug cannot be compared to the token's workspace id without a lookup.
	if r.URL.Query().Get("workspace_slug") != "" || r.Header.Get("X-Workspace-Slug") != "" {
		return nil, false
	}

	if r.Body == nil || r.Body == http.NoBody || r.ContentLength == 0 {
		return named, true
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, cloudPATBodyInspectLimit+1))
	if err != nil || len(raw) > cloudPATBodyInspectLimit {
		return nil, false
	}
	// Hand the handler the same bytes it would have read.
	r.Body = io.NopCloser(bytes.NewReader(raw))

	if t := bytes.TrimSpace(raw); len(t) == 0 || t[0] != '{' {
		return named, true
	}
	// A struct decode matches the key the way the handlers' own decode does
	// (case-insensitively), so a differently cased key cannot slip past.
	var body struct {
		WorkspaceID json.RawMessage `json:"workspace_id"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		// Not valid JSON: the handler answers 400 and reads no workspace.
		return named, true
	}
	if len(body.WorkspaceID) == 0 || string(body.WorkspaceID) == "null" {
		return named, true
	}
	var s string
	if err := json.Unmarshal(body.WorkspaceID, &s); err != nil {
		return nil, false
	}
	if s != "" && !add(s) {
		return nil, false
	}
	return named, true
}

// enforceCloudPATScope applies the managed-node scope to a request the mcn_
// branch has authenticated. It refuses (403) any route outside the daemon
// group and any request naming a workspace other than the token's. On success
// it returns the request with the token's workspace and owner bound under the
// same context keys the mdt_ branch uses, so requireDaemonWorkspaceAccess and
// the daemon handlers apply unchanged.
func enforceCloudPATScope(w http.ResponseWriter, r *http.Request, identity auth.CloudPATIdentity) (*http.Request, bool) {
	refuse := func(reason string) (*http.Request, bool) {
		slog.Warn("cloud_pat: node token refused", "reason", reason,
			"method", r.Method, "path", r.URL.Path, "token_workspace_id", identity.WorkspaceID)
		writeError(w, http.StatusForbidden, "token not allowed for this request")
		return r, false
	}

	tokenWorkspace, valid := canonicalWorkspaceID(identity.WorkspaceID)
	if !valid {
		return refuse("token_workspace_missing")
	}
	// Check the decoded and the escaped path: the router may use either.
	if !cloudPATRouteAllowed(r.Method, r.URL.Path) || !cloudPATRouteAllowed(r.Method, r.URL.EscapedPath()) {
		return refuse("route_not_allowed")
	}

	named, ok := cloudPATRequestWorkspaces(r)
	if !ok {
		return refuse("workspace_unverifiable")
	}
	for _, id := range named {
		if id != tokenWorkspace {
			return refuse("workspace_mismatch")
		}
	}

	ctx := context.WithValue(r.Context(), ctxKeyDaemonWorkspaceID, tokenWorkspace)
	ctx = WithDaemonTokenOwnerID(ctx, identity.OwnerID)
	return r.WithContext(ctx), true
}
