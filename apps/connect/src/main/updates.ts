import type { CliRun, CliRunner } from "./cli";

/** How often the app and the daemon look for a newer release, once checked at start. */
export const UPDATE_CHECK_INTERVAL_MS = 6 * 60 * 60 * 1000;

/**
 * The electron-updater channel for this platform, or null for the default
 * feed. Mirrors apps/desktop/src/main/updater.ts, which publishes the same
 * per-architecture metadata files.
 */
export function updaterChannel(platform: NodeJS.Platform, arch: string): string | null {
  if (platform === "win32" && arch === "arm64") return "latest-arm64";
  if (platform === "darwin" && arch === "x64") return "latest-x64";
  // Linux arm64 needs no channel: electron-updater already reads latest-linux-arm64.yml for it.
  return null;
}

export type AppUpdateAction =
  /** Download and install when the app quits. */
  | "install"
  /** Tell the user a version is ready and wait for them to press Update. */
  | "notify"
  /** Open the download page: this build cannot install itself. */
  | "download_page";

export interface AppUpdatePolicy {
  autoUpdate: boolean;
  platform: NodeJS.Platform;
  /** True when the macOS build is signed and notarized. Ignored on other platforms. */
  signed: boolean;
  /** Linux package format of the running build. Ignored on other platforms. */
  linuxFormat?: "appimage" | "deb" | "other";
}

/**
 * What to do with a newer app release. An unsigned macOS build and a Debian
 * package cannot replace themselves, so they send the user to the download
 * page. Without auto-update the app only reports the release.
 */
export function appUpdateAction(policy: AppUpdatePolicy): AppUpdateAction {
  if (!policy.autoUpdate) return "notify";
  if (policy.platform === "darwin" && !policy.signed) return "download_page";
  if (policy.platform === "linux" && policy.linuxFormat !== "appimage") return "download_page";
  return "install";
}

function requireOk(result: CliRun, what: string): void {
  if (result.code !== 0) {
    const reason = result.stderr.trim().split(/\r?\n/).pop() || `exit ${result.code}`;
    throw new Error(`${what} failed: ${reason}`);
  }
}

/**
 * Turns the daemon's own automatic update on or off. The daemon checks in both
 * cases; with it off, a newer release is only reported (see /health).
 */
export async function setDaemonAutoUpdate(run: CliRunner, on: boolean): Promise<void> {
  requireOk(await run(["config", "set", "disable_auto_update", on ? "false" : "true"]), "changing automatic updates");
}

/** Installs the newest daemon release now, as the Update button does. */
export async function updateDaemonNow(run: CliRunner): Promise<void> {
  requireOk(await run(["update"]), "updating");
}
