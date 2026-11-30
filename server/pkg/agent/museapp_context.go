package agent

import "strings"

// The receptionist does not spawn a daemon child, so cfg.Env is not inherited.
// Put the non-secret daemon task context in the prompt the existing worker
// already executes. A per-command prefix also works across independent shells.
// Credentials stay in task_token, never in model-visible command prefixes.
func museappTaskPrompt(prompt string, env map[string]string, opts ExecOptions, goos string) string {
	cliPath := env["DELEGORA_CLI_PATH"]
	if cliPath == "" {
		return prompt // Standalone Backend callers need not use the Delegora CLI.
	}
	keys := []string{
		"DELEGORA_CLI_PATH", "DELEGORA_DAEMON_PORT", "DELEGORA_TASK_ID",
		"DELEGORA_AGENT_ID", "DELEGORA_AGENT_NAME", "DELEGORA_TASK_SLOT",
		"DELEGORA_TASK_CONFIG_ROOT", "DELEGORA_TASK_WORKSPACES_ROOT",
		"DELEGORA_AUTOPILOT_ID", "DELEGORA_AUTOPILOT_RUN_ID",
		"DELEGORA_QUICK_CREATE_TASK_ID", "DELEGORA_QUICK_CREATE_ATTACHMENT_IDS",
		"DELEGORA_QUICK_CREATE_DEFAULT_ASSIGNEE_TYPE", "DELEGORA_QUICK_CREATE_DEFAULT_ASSIGNEE_ID",
	}
	values := make(map[string]string, len(keys)+2)
	for _, key := range keys {
		if value := env[key]; value != "" {
			values[key] = value
		}
	}
	keys = append(keys, "DELEGORA_SERVER_URL", "DELEGORA_WORKSPACE_ID")
	values["DELEGORA_SERVER_URL"] = opts.DelegoraServerURL
	values["DELEGORA_WORKSPACE_ID"] = opts.DelegoraWorkspaceID
	var command strings.Builder
	if goos == "windows" {
		command.WriteString("& { ")
		for _, key := range keys {
			if value := values[key]; value != "" {
				command.WriteString("$env:" + key + " = " + powerShellQuote(value) + "; ")
			}
		}
		command.WriteString("& " + powerShellQuote(cliPath) + " @args }")
	} else {
		command.WriteString("env")
		for _, key := range keys {
			if value := values[key]; value != "" {
				command.WriteString(" " + shellQuote(key+"="+value))
			}
		}
		command.WriteString(" " + shellQuote(cliPath))
	}
	return "[Delegora task CLI environment]\n" +
		"For every Delegora CLI command in the task or AGENTS.md, including commands shown as delegora or $DELEGORA_CLI_PATH, use the following prefix and append the original command arguments. Use it on every invocation, even in a new shell. The daemon and worker share these paths.\n\n" +
		"```\n" + command.String() + "\n```\n\n" +
		"In each shell invocation, set DELEGORA_TOKEN from this task's request.json task_token as instructed by the receptionist worker setup; do not rely on an earlier shell's exports. Never substitute an owner credential or an installed CLI for this task's credential and CLI.\n\n" + prompt
}
