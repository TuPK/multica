package managedagent

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
)

const (
	clientTimeout = 15 * time.Second
	// maxResponseBytes bounds the answer read from the server. The platform
	// reads one id, or nothing, from it.
	maxResponseBytes = 1 << 20

	pathManagedAgents = "/api/managed-agents"
	pathAgents        = "/api/agents/"
	headerWorkspace   = "X-Workspace-ID"

	// Refusal texts the Delegora server sends in its {"error": ...} body. The
	// platform matches them and never returns them.
	serverInvalidRuntime = "invalid runtime_id"
	serverRuntimeOffline = "runtime is offline"
)

// Client calls the Delegora server's managed agent routes as the operator. It
// implements Server.
type Client struct {
	baseURL string
	token   string
	http    *http.Client
}

// NewClient returns a Client for the Delegora server at baseURL, with no trailing
// slash, that authenticates with the operator's personal access token. The token
// is sent only as a bearer header.
func NewClient(baseURL, token string) *Client {
	return &Client{baseURL: baseURL, token: token, http: &http.Client{Timeout: clientTimeout}}
}

// createRequest is the body of POST /api/managed-agents.
type createRequest struct {
	Name        string `json:"name"`
	Model       string `json:"model"`
	RuntimeID   string `json:"runtime_id"`
	FreeTaskCap int32  `json:"free_task_cap"`
	Description string `json:"description,omitempty"`
}

// updateRequest is the body of PUT /api/agents/{agent_id}: only the changed fields.
type updateRequest struct {
	Name  *string `json:"name,omitempty"`
	Model *string `json:"model,omitempty"`
}

// CreateAgent implements Server. It returns the id of the agent the server created.
func (c *Client) CreateAgent(ctx context.Context, in CreateInput) (string, error) {
	status, body, err := c.do(ctx, http.MethodPost, c.baseURL+pathManagedAgents, in.WorkspaceID, createRequest{
		Name: in.Name, Model: in.Model, RuntimeID: in.RuntimeID, FreeTaskCap: in.FreeTaskCap, Description: in.Description,
	})
	if err != nil {
		return "", err
	}
	if rf := c.refusalOf(createOp, status, body); rf != nil {
		return "", rf
	}
	var out struct {
		ID string `json:"id"`
	}
	if json.Unmarshal(body, &out) != nil || !validUUID(out.ID) {
		return "", &Error{Status: 502, Code: CodeAPIError, Message: "the Delegora server answered with no agent id", Upstream: status}
	}
	return out.ID, nil
}

// UpdateAgent implements Server.
func (c *Client) UpdateAgent(ctx context.Context, workspaceID, agentID string, in ServerUpdate) error {
	if !validUUID(agentID) {
		return notFound()
	}
	status, body, err := c.do(ctx, http.MethodPut, c.baseURL+pathAgents+agentID, workspaceID, updateRequest{Name: in.Name, Model: in.Model})
	if err != nil {
		return err
	}
	if rf := c.refusalOf(updateOp, status, body); rf != nil {
		return rf
	}
	return nil
}

type op int

const (
	createOp op = iota
	updateOp
)

// do sends one authenticated JSON request and returns the status and the body of
// the answer. A failure to reach the server is a delegora_api_error with no
// detail: the transport error text can carry the URL.
func (c *Client) do(ctx context.Context, method, url, workspaceID string, payload any) (int, []byte, error) {
	raw, err := json.Marshal(payload)
	if err != nil {
		return 0, nil, transportFailure()
	}
	req, err := http.NewRequestWithContext(ctx, method, url, bytes.NewReader(raw))
	if err != nil {
		return 0, nil, transportFailure()
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set(headerWorkspace, workspaceID)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return 0, nil, transportFailure()
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return 0, nil, transportFailure()
	}
	return resp.StatusCode, body, nil
}

// refusalOf maps a 4xx or 5xx answer of the server to the contract's error, and
// returns nil for a 2xx answer. The mapping follows the contract (Phase 1):
//
//	400 "invalid runtime_id"      -> 400 invalid_runtime
//	409 "runtime is offline"     -> 409 runtime_offline (create only)
//	403                          -> 403 forbidden
//	404 (update)                 -> 404 managed_agent_not_found
//	anything else                -> 502 delegora_api_error
//
// The 404 of a create means the server's flag is off, not a missing agent, so it
// is delegora_api_error.
func (c *Client) refusalOf(o op, status int, body []byte) *Error {
	if status >= 200 && status < 300 {
		return nil
	}
	text := serverErrorText(body)
	switch {
	case status == http.StatusBadRequest && text == serverInvalidRuntime:
		return &Error{Status: 400, Code: CodeInvalidRuntime, Message: "the runtime is not in this workspace", Upstream: status}
	case status == http.StatusConflict && o == createOp && text == serverRuntimeOffline:
		return &Error{Status: 409, Code: CodeRuntimeOffline, Message: "the runtime is offline", Upstream: status}
	case status == http.StatusForbidden:
		return &Error{Status: 403, Code: CodeForbidden, Message: "the Delegora server does not allow this write for the operator", Upstream: status}
	case status == http.StatusNotFound && o == updateOp:
		return &Error{Status: 404, Code: CodeNotFound, Message: "the Delegora server has no agent with this id", Upstream: status}
	default:
		return &Error{Status: 502, Code: CodeAPIError, Message: "the Delegora server refused or failed the write", Upstream: status}
	}
}

// serverErrorText returns the "error" text of a server answer, or "" when the body
// is not that JSON. The text is compared with the known refusals and never returned.
func serverErrorText(body []byte) string {
	var out struct {
		Error string `json:"error"`
	}
	if json.Unmarshal(body, &out) != nil {
		return ""
	}
	return out.Error
}

func transportFailure() *Error {
	return &Error{Status: 502, Code: CodeAPIError, Message: "the Delegora server could not be reached"}
}

func validUUID(s string) bool {
	var u pgtype.UUID
	return u.Scan(s) == nil && u.Valid
}
