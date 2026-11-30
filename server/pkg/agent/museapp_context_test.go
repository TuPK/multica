package agent

import (
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestMuseAppTaskPromptRunsCLIWithTaskContext(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell execution")
	}
	cliPath := filepath.Join(t.TempDir(), "task cli's binary")
	script := "#!/bin/sh\nprintf '%s\\n' \"$DELEGORA_DAEMON_PORT\" \"$DELEGORA_TASK_ID\" \"$DELEGORA_AGENT_NAME\" \"$DELEGORA_TASK_CONFIG_ROOT\" \"$DELEGORA_SERVER_URL\" \"$DELEGORA_WORKSPACE_ID\" \"$DELEGORA_TOKEN\" \"$*\"\n"
	writeTestExecutable(t, cliPath, []byte(script))
	env := map[string]string{
		"DELEGORA_CLI_PATH": cliPath, "DELEGORA_DAEMON_PORT": "12345",
		"DELEGORA_TASK_ID": "task-current", "DELEGORA_AGENT_NAME": "Muse's agent $(exit 99); literal",
		"DELEGORA_TASK_CONFIG_ROOT": filepath.Join(t.TempDir(), "task's config"),
		"DELEGORA_MUSEAPP_ENDPOINT": "http://untrusted.invalid", "DELEGORA_MUSEAPP_TOKEN": "private-receptionist-token",
		"DELEGORA_TOKEN": "private-config-token", "OTHER_SECRET": "private-custom-secret",
	}
	opts := ExecOptions{TaskToken: "private-task-token", DelegoraServerURL: "http://127.0.0.1:8080", DelegoraWorkspaceID: "ws-current"}
	prompt := museappTaskPrompt("check out the repository", env, opts, "linux")
	for _, secret := range []string{opts.TaskToken, env["DELEGORA_TOKEN"], env["DELEGORA_MUSEAPP_TOKEN"], env["OTHER_SECRET"], env["DELEGORA_MUSEAPP_ENDPOINT"]} {
		if strings.Contains(prompt, secret) {
			t.Fatal("credential or unapproved config leaked into task prompt")
		}
	}
	_, rest, ok := strings.Cut(prompt, "```\n")
	if !ok {
		t.Fatal("missing CLI prefix")
	}
	prefix, _, ok := strings.Cut(rest, "\n```")
	if !ok {
		t.Fatal("unterminated CLI prefix")
	}
	cmd := exec.Command("sh", "-c", prefix+" repo checkout https://example.invalid/repo.git")
	cmd.Env = []string{"PATH=/usr/bin:/bin", "DELEGORA_TOKEN=mat_current_task"}
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("task CLI: %v: %s", err, output)
	}
	want := strings.Join([]string{env["DELEGORA_DAEMON_PORT"], env["DELEGORA_TASK_ID"], env["DELEGORA_AGENT_NAME"], env["DELEGORA_TASK_CONFIG_ROOT"], opts.DelegoraServerURL, opts.DelegoraWorkspaceID, "mat_current_task", "repo checkout https://example.invalid/repo.git", ""}, "\n")
	if string(output) != want {
		t.Fatalf("task CLI environment = %q, want %q", output, want)
	}
}

func TestMuseAppTaskPromptPowerShellContext(t *testing.T) {
	prompt := museappTaskPrompt("task", map[string]string{"DELEGORA_CLI_PATH": `C:\User's Files\delegora.exe`, "DELEGORA_DAEMON_PORT": "19514"}, ExecOptions{}, "windows")
	if !strings.Contains(prompt, `$env:DELEGORA_DAEMON_PORT = '19514'`) || !strings.Contains(prompt, `& 'C:\User''s Files\delegora.exe' @args }`) {
		t.Fatalf("missing quoted PowerShell context: %s", prompt)
	}
}
