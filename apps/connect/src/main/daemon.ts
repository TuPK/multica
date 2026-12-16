import type { CliRun, CliRunner } from "./cli";

/** The part of `delegora daemon status --output json` the app reads. */
export interface DaemonHealth {
  status: string;
  cli_version?: string;
  active_task_count?: number;
  agents?: string[];
  skipped_agents?: Record<string, string>;
  update_available?: string;
  auto_update_enabled?: boolean;
}

export type DaemonSetupResult = "started" | "already_running" | "restarted" | "busy";

/** The running daemon's status, or null when it is not running. */
export async function daemonHealth(run: CliRunner): Promise<DaemonHealth | null> {
  const result = await run(["daemon", "status", "--output", "json"]);
  if (result.code !== 0) return null;
  try {
    const parsed = JSON.parse(result.stdout) as DaemonHealth | null;
    if (!parsed || (parsed.status !== "running" && parsed.status !== "starting")) return null;
    return parsed;
  } catch {
    return null;
  }
}

function require(result: CliRun, what: string): void {
  if (result.code !== 0) {
    const reason = result.stderr.trim().split(/\r?\n/).pop() || `exit ${result.code}`;
    throw new Error(`${what} failed: ${reason}`);
  }
}

/**
 * Makes the daemon run on this computer and start with it, using the CLI the
 * app manages.
 *
 *  - allow_no_agents is set, so the daemon starts before any AI tool exists.
 *  - A daemon that is already running with this CLI is left alone.
 *  - A daemon running another CLI version is replaced only when no task is
 *    running, so work in progress is never interrupted.
 *  - Start-at-login is enabled for the daemon.
 */
export async function ensureDaemon(run: CliRunner, bundledVersion: string): Promise<DaemonSetupResult> {
  require(await run(["config", "set", "allow_no_agents", "true"]), "setting up the daemon");

  const health = await daemonHealth(run);
  let result: DaemonSetupResult;
  if (health && health.cli_version === bundledVersion) {
    result = "already_running";
  } else if (health && (health.active_task_count ?? 0) > 0) {
    return "busy";
  } else {
    if (health) {
      require(await run(["daemon", "stop"]), "stopping the daemon");
    }
    require(await run(["daemon", "start"]), "starting the daemon");
    result = health ? "restarted" : "started";
  }

  require(await run(["daemon", "autostart", "enable"]), "turning on start-at-login");
  return result;
}
