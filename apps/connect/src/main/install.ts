import { INSTALL_HOSTS, type InstallStep, type Tool } from "../shared/tool-catalog";
import type { ToolState } from "../shared/ipc";
import type { CliRun, CliRunOptions } from "./cli";

/** What setUpTool needs from the system. The app wires the real versions; tests pass fakes. */
export interface ToolDeps {
  platform: NodeJS.Platform;
  /** Fetches the installer script. Rejects on a network or HTTP error. */
  download(url: string): Promise<Buffer>;
  /** Writes the installer to a temporary file and returns its path. */
  saveScript(name: string, data: Buffer): Promise<string>;
  /** Runs `file` with `args`, with no shell. A bare command name resolves through PATH. */
  run(file: string, args: string[], options: CliRunOptions): Promise<CliRun>;
  /** Provider ids of the AI tools found on this computer. */
  detect(): Promise<string[]>;
}

export type OnToolState = (state: ToolState, detail?: string) => void;

/** True for an installer that is HTTPS and on one of the vendors' hosts. */
export function isAllowedInstall(step: InstallStep): boolean {
  let url: URL;
  try {
    url = new URL(step.url);
  } catch {
    return false;
  }
  return url.protocol === "https:" && INSTALL_HOSTS.includes(url.hostname);
}

/** The interpreter and arguments that run a downloaded installer file. */
export function interpreterFor(step: InstallStep, scriptPath: string): { file: string; args: string[] } {
  switch (step.shell) {
    case "sh":
      return { file: "sh", args: [scriptPath] };
    case "bash":
      return { file: "bash", args: [scriptPath] };
    case "powershell":
      return {
        file: "powershell.exe",
        args: ["-NoProfile", "-ExecutionPolicy", "Bypass", "-File", scriptPath],
      };
  }
}

/** The installer for this platform, if the tool has one. */
export function installFor(tool: Tool, platform: NodeJS.Platform): InstallStep | undefined {
  return (tool.install as Partial<Record<NodeJS.Platform, InstallStep>>)[platform];
}

function lastLines(output: string, count = 3): string {
  return output.trim().split(/\r?\n/).slice(-count).join("\n");
}

function firstUrl(line: string): string | undefined {
  return /https:\/\/[^\s"'<>]+/.exec(line)?.[0];
}

/**
 * Installs one tool if it is missing, then signs in to it. It reports each
 * state to `onState` and returns the final one:
 *
 *   ready        the tool is found and signed in (or needs no sign-in)
 *   needs_login  the tool is installed and the sign-in is running
 *   failed       the install or sign-in failed; `detail` says why
 *   missing      the run was aborted; the child process is stopped
 *
 * Nothing runs unless the tool is missing and has an installer for this
 * platform. The installer must come from HTTPS on a vendor host.
 */
export async function setUpTool(
  tool: Tool,
  deps: ToolDeps,
  onState: OnToolState,
  signal: AbortSignal,
): Promise<ToolState> {
  const finish = (state: ToolState, detail?: string): ToolState => {
    onState(state, detail);
    return state;
  };

  if (!(await deps.detect()).includes(tool.id)) {
    const step = installFor(tool, deps.platform);
    if (!step) return finish("failed", "no installer for this computer");
    if (!isAllowedInstall(step)) return finish("failed", "installer address is not allowed");

    onState("installing");
    let script: Buffer;
    try {
      script = await deps.download(step.url);
    } catch (error) {
      if (signal.aborted) return finish("missing");
      return finish("failed", `download: ${error instanceof Error ? error.message : String(error)}`);
    }
    if (signal.aborted) return finish("missing");

    const scriptPath = await deps.saveScript(`${tool.id}-install${step.shell === "powershell" ? ".ps1" : ".sh"}`, script);
    const { file, args } = interpreterFor(step, scriptPath);
    const installer = await deps.run(file, args, { signal });
    if (signal.aborted) return finish("missing");
    if (installer.code !== 0) {
      return finish("failed", lastLines(installer.stdout + installer.stderr) || `exit ${installer.code}`);
    }
    if (!(await deps.detect()).includes(tool.id)) {
      return finish("failed", "the installer finished but the tool was not found");
    }
  }

  return signIn(tool, deps, onState, signal);
}

async function signIn(tool: Tool, deps: ToolDeps, onState: OnToolState, signal: AbortSignal): Promise<ToolState> {
  const finish = (state: ToolState, detail?: string): ToolState => {
    onState(state, detail);
    return state;
  };

  if (tool.status) {
    const status = await deps.run(tool.command, tool.status, { signal });
    if (signal.aborted) return finish("missing");
    if (status.code === 0) return finish("ready");
  }
  if (!tool.login) return finish("ready");

  onState("needs_login");
  let shownUrl: string | undefined;
  const login = await deps.run(tool.command, tool.login, {
    signal,
    onLine: (line) => {
      const url = firstUrl(line);
      if (url && url !== shownUrl) {
        shownUrl = url;
        onState("needs_login", url);
      }
    },
  });
  if (signal.aborted) return finish("missing");
  if (login.code !== 0) return finish("failed", lastLines(login.stdout + login.stderr) || `exit ${login.code}`);
  return finish("ready");
}

/**
 * Sets up each tool in turn. A failure does not stop the next tool. Returns the
 * final state of each tool by id.
 */
export async function setUpTools(
  tools: Tool[],
  deps: ToolDeps,
  onState: (id: string, state: ToolState, detail?: string) => void,
  signal: AbortSignal,
): Promise<Map<string, ToolState>> {
  const results = new Map<string, ToolState>();
  for (const tool of tools) {
    if (signal.aborted) break;
    const state = await setUpTool(tool, deps, (s, detail) => onState(tool.id, s, detail), signal);
    results.set(tool.id, state);
  }
  return results;
}
