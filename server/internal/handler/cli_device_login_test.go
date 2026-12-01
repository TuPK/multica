package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/TuPK/multica/server/internal/auth"
)

func TestNormalizeCLIUserCode(t *testing.T) {
	cases := []struct {
		in   string
		want string
		ok   bool
	}{
		{"BCDF-GHJK", "BCDFGHJK", true},
		{"bcdf ghjk", "BCDFGHJK", true},
		{"BCDFGHJK", "BCDFGHJK", true},
		{"BCDF-GHJ", "", false},   // too short
		{"BCDF-GHJKL", "", false}, // too long
		{"AEIO-UUUU", "", false},  // vowels are not in the alphabet
		{"0000-0000", "", false},  // zero and one are excluded
	}
	for _, c := range cases {
		got, ok := normalizeCLIUserCode(c.in)
		if got != c.want || ok != c.ok {
			t.Errorf("normalizeCLIUserCode(%q) = (%q, %v), want (%q, %v)", c.in, got, ok, c.want, c.ok)
		}
	}
}

func TestNewCLIUserCodeUsesAlphabet(t *testing.T) {
	for i := 0; i < 50; i++ {
		code, err := newCLIUserCode()
		if err != nil {
			t.Fatalf("newCLIUserCode: %v", err)
		}
		if len(code) != cliUserCodeLength {
			t.Fatalf("code %q has length %d, want %d", code, len(code), cliUserCodeLength)
		}
		if _, ok := normalizeCLIUserCode(formatCLIUserCode(code)); !ok {
			t.Fatalf("generated code %q does not round-trip through normalize", code)
		}
	}
}

func postJSONRequest(t *testing.T, path string, body any, userID string) *httptest.ResponseRecorder {
	t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatalf("marshal body: %v", err)
	}
	req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	if userID != "" {
		req.Header.Set("X-User-ID", userID)
	}
	rec := httptest.NewRecorder()
	switch path {
	case "/api/auth/cli/device":
		testHandler.CreateCLIDeviceLogin(rec, req)
	case "/api/auth/cli/device/token":
		testHandler.PollCLIDeviceLogin(rec, req)
	case "/api/auth/cli/device/approve":
		testHandler.ApproveCLIDeviceLogin(rec, req)
	default:
		t.Fatalf("unknown path %s", path)
	}
	return rec
}

func TestCLIDeviceLoginApproveThenPoll(t *testing.T) {
	ctx := context.Background()

	rec := postJSONRequest(t, "/api/auth/cli/device", map[string]string{"client_name": "test-host"}, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("create: status %d body %s", rec.Code, rec.Body)
	}
	var created CreateCLIDeviceLoginResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode create: %v", err)
	}
	if created.DeviceCode == "" || created.UserCode == "" || created.Interval != cliDevicePollSecs {
		t.Fatalf("unexpected create response: %+v", created)
	}
	t.Cleanup(func() {
		testPool.Exec(ctx, `DELETE FROM cli_device_login WHERE device_code_hash = $1`, auth.HashToken(created.DeviceCode))
	})

	// Before approval the CLI is told to keep waiting.
	assertPollError(t, created.DeviceCode, "authorization_pending")

	// A machine-free human session approves the code, with the dash typed.
	approve := postJSONRequest(t, "/api/auth/cli/device/approve", map[string]string{"user_code": created.UserCode}, testUserID)
	if approve.Code != http.StatusOK {
		t.Fatalf("approve: status %d body %s", approve.Code, approve.Body)
	}

	// The poll now returns a personal access token for that user, once.
	poll := postJSONRequest(t, "/api/auth/cli/device/token", map[string]string{"device_code": created.DeviceCode}, "")
	if poll.Code != http.StatusOK {
		t.Fatalf("poll after approve: status %d body %s", poll.Code, poll.Body)
	}
	var issued struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(poll.Body.Bytes(), &issued); err != nil {
		t.Fatalf("decode token: %v", err)
	}
	if !strings.HasPrefix(issued.Token, "mul_") {
		t.Fatalf("token %q does not have the PAT prefix", issued.Token)
	}
	t.Cleanup(func() {
		testPool.Exec(ctx, `DELETE FROM personal_access_token WHERE token_hash = $1`, auth.HashToken(issued.Token))
	})

	var owner string
	if err := testPool.QueryRow(ctx, `SELECT user_id::text FROM personal_access_token WHERE token_hash = $1`, auth.HashToken(issued.Token)).Scan(&owner); err != nil {
		t.Fatalf("read issued token owner: %v", err)
	}
	if owner != testUserID {
		t.Fatalf("token owner = %s, want %s", owner, testUserID)
	}

	// The same device code cannot be exchanged twice.
	assertPollError(t, created.DeviceCode, "invalid_device_code")
}

func TestCLIDeviceLoginApproveRejectsUnknownCode(t *testing.T) {
	rec := postJSONRequest(t, "/api/auth/cli/device/approve", map[string]string{"user_code": "BCDF-GHJK"}, testUserID)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("approve unknown code: status %d, want 404; body %s", rec.Code, rec.Body)
	}
}

func TestCLIDeviceLoginPollRejectsUnknownDeviceCode(t *testing.T) {
	assertPollError(t, "not-a-real-device-code", "invalid_device_code")
}

func assertPollError(t *testing.T, deviceCode, want string) {
	t.Helper()
	rec := postJSONRequest(t, "/api/auth/cli/device/token", map[string]string{"device_code": deviceCode}, "")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("poll: status %d, want 400; body %s", rec.Code, rec.Body)
	}
	var body cliDeviceError
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode poll error: %v", err)
	}
	if body.Error != want {
		t.Fatalf("poll error = %q, want %q", body.Error, want)
	}
}
