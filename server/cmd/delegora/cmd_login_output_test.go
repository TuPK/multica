package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

func newLoginOutputTestCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "login"}
	cmd.Flags().String("profile", "", "")
	cmd.Flags().String("server-url", "", "")
	cmd.Flags().String("token", "", "")
	cmd.Flags().String("output", "", "")
	cmd.Flags().Bool("browser", false, "")
	cmd.Flags().String(callbackHostFlag, "", "")
	return cmd
}

// captureLoginStdout returns what the function writes to os.Stdout, one line per entry.
func captureLoginStdout(t *testing.T, fn func()) []string {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("pipe: %v", err)
	}
	orig := os.Stdout
	os.Stdout = w
	done := make(chan []byte)
	go func() {
		data, _ := io.ReadAll(r)
		done <- data
	}()
	fn()
	os.Stdout = orig
	w.Close()
	data := <-done
	r.Close()

	var lines []string
	scanner := bufio.NewScanner(bytes.NewReader(data))
	for scanner.Scan() {
		lines = append(lines, scanner.Text())
	}
	return lines
}

func stubDeviceLoginServer(t *testing.T, startStatus int) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/auth/cli/device":
			if startStatus != http.StatusOK {
				w.WriteHeader(startStatus)
				_, _ = w.Write([]byte(`{"error":"unavailable"}`))
				return
			}
			_, _ = w.Write([]byte(`{"device_code":"dc-1","user_code":"ABCD-EFGH","expires_in":900,"interval":1}`))
		case "/auth/cli/device/token":
			_, _ = w.Write([]byte(`{"token":"mul_test_token"}`))
		case "/api/me":
			_, _ = w.Write([]byte(`{"name":"Test User","email":"user@example.invalid"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	return server
}

func TestLoginOutputJSONEmitsDeviceCodeThenSignedIn(t *testing.T) {
	redirectTestHome(t, t.TempDir())
	server := stubDeviceLoginServer(t, http.StatusOK)
	t.Setenv("DELEGORA_SERVER_URL", server.URL)
	t.Setenv("DELEGORA_APP_URL", "https://app.example.invalid")

	cmd := newLoginOutputTestCmd()
	_ = cmd.Flags().Set("output", "json")

	var runErr error
	lines := captureLoginStdout(t, func() { runErr = runLogin(cmd, nil) })
	if runErr != nil {
		t.Fatalf("runLogin: %v", runErr)
	}
	if len(lines) != 2 {
		t.Fatalf("stdout lines = %q, want a device_code and a signed_in event", lines)
	}

	var device map[string]any
	if err := json.Unmarshal([]byte(lines[0]), &device); err != nil {
		t.Fatalf("first line is not JSON: %v", err)
	}
	if device["event"] != "device_code" || device["code"] != "ABCD-EFGH" ||
		device["url"] != "https://app.example.invalid/device?code=ABCD-EFGH" || device["expires_in"] != float64(900) {
		t.Fatalf("device_code event = %v", device)
	}

	var signedIn map[string]any
	if err := json.Unmarshal([]byte(lines[1]), &signedIn); err != nil {
		t.Fatalf("second line is not JSON: %v", err)
	}
	if signedIn["event"] != "signed_in" || signedIn["name"] != "Test User" || signedIn["email"] != "user@example.invalid" {
		t.Fatalf("signed_in event = %v", signedIn)
	}
}

func TestLoginOutputJSONReportsStartFailureAsErrorEvent(t *testing.T) {
	redirectTestHome(t, t.TempDir())
	server := stubDeviceLoginServer(t, http.StatusInternalServerError)
	t.Setenv("DELEGORA_SERVER_URL", server.URL)
	t.Setenv("DELEGORA_APP_URL", "https://app.example.invalid")

	cmd := newLoginOutputTestCmd()
	_ = cmd.Flags().Set("output", "json")

	var runErr error
	lines := captureLoginStdout(t, func() { runErr = runLogin(cmd, nil) })
	if runErr == nil {
		t.Fatal("runLogin succeeded although the server refused the sign-in")
	}
	if len(lines) != 1 || !strings.Contains(lines[0], `"event":"error"`) {
		t.Fatalf("stdout = %q, want one error event", lines)
	}
}

func TestLoginOutputRejectsUnsupportedCombinations(t *testing.T) {
	redirectTestHome(t, t.TempDir())

	cmd := newLoginOutputTestCmd()
	_ = cmd.Flags().Set("output", "table")
	if err := runLogin(cmd, nil); err == nil {
		t.Fatal("--output table was accepted")
	}

	cmd = newLoginOutputTestCmd()
	_ = cmd.Flags().Set("output", "json")
	_ = cmd.Flags().Set("token", "mul_x")
	if err := runLogin(cmd, nil); err == nil {
		t.Fatal("--output json with --token was accepted")
	}
}
