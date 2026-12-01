package managedagent

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// Test values only: a fake operator token and fake UUIDs.
const (
	testToken     = "mul_test0000000000000000000000000000000000"
	testWorkspace = "bbbbbbbb-0000-4000-8000-000000000001"
	testRuntime   = "cdcdcd00-0000-4000-8000-000000000001"
	testAgent     = "ababab00-0000-4000-8000-000000000001"
	createdAgent  = "ababab00-0000-4000-8000-000000000002"
)

// recorded is one request the test server received.
type recorded struct {
	method, path, auth, workspace, contentType string
	body                                       map[string]any
}

// serverFor returns a Client for a test server that answers each request with
// status and body, and records what it received.
func serverFor(t *testing.T, status int, body string) (*Client, *[]recorded) {
	t.Helper()
	var got []recorded
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var parsed map[string]any
		if len(raw) > 0 {
			if err := json.Unmarshal(raw, &parsed); err != nil {
				t.Errorf("request body is not JSON: %v", err)
			}
		}
		got = append(got, recorded{
			method: r.Method, path: r.URL.Path, auth: r.Header.Get("Authorization"),
			workspace: r.Header.Get("X-Workspace-ID"), contentType: r.Header.Get("Content-Type"), body: parsed,
		})
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(srv.Close)
	return NewClient(srv.URL, testToken), &got
}

func TestClientHasTheFifteenSecondTimeout(t *testing.T) {
	c := NewClient("http://127.0.0.1:1", testToken)
	if c.http.Timeout != 15*time.Second {
		t.Errorf("timeout = %v, want 15s", c.http.Timeout)
	}
}

func TestCreateAgentSendsTheOperatorRequest(t *testing.T) {
	c, got := serverFor(t, http.StatusCreated, `{"id":"`+createdAgent+`","name":"Test Robot"}`)
	id, err := c.CreateAgent(context.Background(), CreateInput{
		WorkspaceID: testWorkspace, RuntimeID: testRuntime, Name: "Test Robot", Model: "model-x", FreeTaskCap: 2, Description: "note",
	})
	if err != nil {
		t.Fatalf("CreateAgent: %v", err)
	}
	if id != createdAgent {
		t.Errorf("id = %q, want %q", id, createdAgent)
	}
	if len(*got) != 1 {
		t.Fatalf("requests = %d", len(*got))
	}
	r := (*got)[0]
	if r.method != http.MethodPost || r.path != "/api/managed-agents" {
		t.Errorf("request = %s %s", r.method, r.path)
	}
	if r.auth != "Bearer "+testToken || r.workspace != testWorkspace || r.contentType != "application/json" {
		t.Errorf("headers: auth %q workspace %q type %q", r.auth, r.workspace, r.contentType)
	}
	want := map[string]any{"name": "Test Robot", "model": "model-x", "runtime_id": testRuntime, "free_task_cap": float64(2), "description": "note"}
	if !reflect.DeepEqual(r.body, want) {
		t.Errorf("body = %v, want %v", r.body, want)
	}
}

func TestCreateAgentOmitsAnEmptyDescription(t *testing.T) {
	c, got := serverFor(t, http.StatusCreated, `{"id":"`+createdAgent+`"}`)
	if _, err := c.CreateAgent(context.Background(), CreateInput{WorkspaceID: testWorkspace, RuntimeID: testRuntime, Name: "n", Model: "m"}); err != nil {
		t.Fatal(err)
	}
	if _, ok := (*got)[0].body["description"]; ok {
		t.Errorf("body has a description: %v", (*got)[0].body)
	}
}

func TestUpdateAgentSendsOnlyTheChangedFields(t *testing.T) {
	c, got := serverFor(t, http.StatusOK, `{"id":"`+testAgent+`"}`)
	name := "Renamed"
	if err := c.UpdateAgent(context.Background(), testWorkspace, testAgent, ServerUpdate{Name: &name}); err != nil {
		t.Fatalf("UpdateAgent: %v", err)
	}
	r := (*got)[0]
	if r.method != http.MethodPut || r.path != "/api/agents/"+testAgent {
		t.Errorf("request = %s %s", r.method, r.path)
	}
	if r.auth != "Bearer "+testToken || r.workspace != testWorkspace {
		t.Errorf("headers: auth %q workspace %q", r.auth, r.workspace)
	}
	if !reflect.DeepEqual(r.body, map[string]any{"name": "Renamed"}) {
		t.Errorf("body = %v, want only name", r.body)
	}
}

// Each refusal of the server maps to the contract's code and status.
func TestCreateAgentMapsServerRefusals(t *testing.T) {
	cases := []struct {
		name     string
		status   int
		body     string
		code     string
		httpCode int
	}{
		{"invalid runtime", 400, `{"error":"invalid runtime_id"}`, CodeInvalidRuntime, 400},
		{"other 400", 400, `{"error":"name is required"}`, CodeAPIError, 502},
		{"runtime offline", 409, `{"error":"runtime is offline"}`, CodeRuntimeOffline, 409},
		{"other 409", 409, `{"error":"name taken"}`, CodeAPIError, 502},
		{"forbidden", 403, `{"error":"only the managed agent operator can create managed agents"}`, CodeForbidden, 403},
		{"flag off", 404, `{"error":"not found"}`, CodeAPIError, 502},
		{"server error", 500, `boom`, CodeAPIError, 502},
		{"created but not JSON", 201, `not json`, CodeAPIError, 502},
		{"created with no uuid", 201, `{"id":"nope"}`, CodeAPIError, 502},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := serverFor(t, tc.status, tc.body)
			id, err := c.CreateAgent(context.Background(), CreateInput{WorkspaceID: testWorkspace, RuntimeID: testRuntime, Name: "n", Model: "m"})
			var me *Error
			if !errors.As(err, &me) {
				t.Fatalf("err = %v (id %q), want *Error", err, id)
			}
			if me.Code != tc.code || me.Status != tc.httpCode {
				t.Errorf("error = %d %s, want %d %s", me.Status, me.Code, tc.httpCode, tc.code)
			}
		})
	}
}

func TestCreateAgentSuccessReturnsNoError(t *testing.T) {
	c, _ := serverFor(t, http.StatusCreated, `{"id":"`+createdAgent+`"}`)
	if _, err := c.CreateAgent(context.Background(), CreateInput{WorkspaceID: testWorkspace, RuntimeID: testRuntime, Name: "n", Model: "m"}); err != nil {
		t.Fatalf("err = %v", err)
	}
}

func TestUpdateAgentMapsServerRefusals(t *testing.T) {
	cases := []struct {
		name     string
		status   int
		body     string
		code     string
		httpCode int
	}{
		{"not found", 404, `{"error":"agent not found"}`, CodeNotFound, 404},
		{"forbidden", 403, `{"error":"not allowed"}`, CodeForbidden, 403},
		{"runtime offline is not an update refusal", 409, `{"error":"runtime is offline"}`, CodeAPIError, 502},
		{"server error", 500, `boom`, CodeAPIError, 502},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := serverFor(t, tc.status, tc.body)
			name := "x"
			err := c.UpdateAgent(context.Background(), testWorkspace, testAgent, ServerUpdate{Name: &name})
			var me *Error
			if !errors.As(err, &me) {
				t.Fatalf("err = %v, want *Error", err)
			}
			if me.Code != tc.code || me.Status != tc.httpCode || me.Upstream != tc.status {
				t.Errorf("error = %d %s upstream %d, want %d %s upstream %d", me.Status, me.Code, me.Upstream, tc.httpCode, tc.code, tc.status)
			}
		})
	}
}

func TestUpdateAgentOKReturnsNoError(t *testing.T) {
	c, _ := serverFor(t, http.StatusOK, `{}`)
	name := "x"
	if err := c.UpdateAgent(context.Background(), testWorkspace, testAgent, ServerUpdate{Name: &name}); err != nil {
		t.Fatalf("err = %v", err)
	}
}

// An id that is not a UUID is never put into the URL: no request is sent.
func TestUpdateAgentRejectsAMalformedIDWithoutARequest(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { calls.Add(1) }))
	t.Cleanup(srv.Close)
	c := NewClient(srv.URL, testToken)
	name := "x"
	err := c.UpdateAgent(context.Background(), testWorkspace, "../admin", ServerUpdate{Name: &name})
	var me *Error
	if !errors.As(err, &me) || me.Code != CodeNotFound {
		t.Fatalf("err = %v, want managed_agent_not_found", err)
	}
	if calls.Load() != 0 {
		t.Fatalf("server got %d requests", calls.Load())
	}
}

// Neither a refusal nor an unreachable server shows the token, the server's body
// or the URL in the error text.
func TestClientErrorsNeverShowTheTokenOrTheBody(t *testing.T) {
	const leakyBody = `{"error":"echoed ` + testToken + ` and the secret detail"}`
	for _, status := range []int{400, 403, 404, 409, 500} {
		c, _ := serverFor(t, status, leakyBody)
		name := "x"
		err := c.UpdateAgent(context.Background(), testWorkspace, testAgent, ServerUpdate{Name: &name})
		assertNoLeak(t, err)
		_, err = c.CreateAgent(context.Background(), CreateInput{WorkspaceID: testWorkspace, RuntimeID: testRuntime, Name: "n", Model: "m"})
		assertNoLeak(t, err)
	}

	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	url := srv.URL
	srv.Close()
	c := NewClient(url, testToken)
	name := "x"
	err := c.UpdateAgent(context.Background(), testWorkspace, testAgent, ServerUpdate{Name: &name})
	assertNoLeak(t, err)
	if strings.Contains(err.Error(), url) {
		t.Errorf("transport error shows the server address: %v", err)
	}
}

func assertNoLeak(t *testing.T, err error) {
	t.Helper()
	if err == nil {
		t.Fatal("want an error")
	}
	for _, leaked := range []string{testToken, "secret detail", "echoed"} {
		if strings.Contains(err.Error(), leaked) {
			t.Fatalf("error text leaks %q: %v", leaked, err)
		}
	}
}
