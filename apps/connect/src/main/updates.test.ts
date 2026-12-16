import { describe, expect, it } from "vitest";
import type { CliRun, CliRunner, CliRunOptions } from "./cli";
import {
  appUpdateAction,
  setDaemonAutoUpdate,
  UPDATE_CHECK_INTERVAL_MS,
  updateDaemonNow,
  updaterChannel,
} from "./updates";

function recorder(result: Partial<CliRun> = {}): { run: CliRunner; calls: string[][] } {
  const calls: string[][] = [];
  const run = async (args: string[], _options?: CliRunOptions) => {
    calls.push(args);
    return { code: 0, stdout: "", stderr: "", ...result };
  };
  return { run, calls };
}

describe("appUpdateAction", () => {
  it("installs on its own when auto-update is on", () => {
    expect(appUpdateAction({ autoUpdate: true, platform: "win32", signed: true })).toBe("install");
    expect(appUpdateAction({ autoUpdate: true, platform: "linux", signed: false, linuxFormat: "appimage" })).toBe("install");
    expect(appUpdateAction({ autoUpdate: true, platform: "darwin", signed: true })).toBe("install");
  });

  it("only notifies when auto-update is off", () => {
    expect(appUpdateAction({ autoUpdate: false, platform: "win32", signed: true })).toBe("notify");
    expect(appUpdateAction({ autoUpdate: false, platform: "darwin", signed: false })).toBe("notify");
  });

  it("sends an unsigned macOS build to the download page", () => {
    expect(appUpdateAction({ autoUpdate: true, platform: "darwin", signed: false })).toBe("download_page");
  });

  it("sends a Debian package to the download page", () => {
    expect(appUpdateAction({ autoUpdate: true, platform: "linux", signed: false, linuxFormat: "deb" })).toBe("download_page");
  });
});

describe("updaterChannel", () => {
  it("selects the per-architecture feed where the release publishes one", () => {
    expect(updaterChannel("win32", "arm64")).toBe("latest-arm64");
    expect(updaterChannel("darwin", "x64")).toBe("latest-x64");
  });

  it("uses the default feed otherwise", () => {
    expect(updaterChannel("win32", "x64")).toBeNull();
    expect(updaterChannel("darwin", "arm64")).toBeNull();
    expect(updaterChannel("linux", "x64")).toBeNull();
    // electron-updater maps linux arm64 to latest-linux-arm64.yml on its own.
    expect(updaterChannel("linux", "arm64")).toBeNull();
  });
});

describe("daemon update controls", () => {
  it("checks every six hours", () => {
    expect(UPDATE_CHECK_INTERVAL_MS).toBe(6 * 60 * 60 * 1000);
  });

  it("turns the daemon's automatic update off by disabling it", async () => {
    const { run, calls } = recorder();
    await setDaemonAutoUpdate(run, false);
    expect(calls).toEqual([["config", "set", "disable_auto_update", "true"]]);
  });

  it("turns it back on by clearing the override", async () => {
    const { run, calls } = recorder();
    await setDaemonAutoUpdate(run, true);
    expect(calls).toEqual([["config", "set", "disable_auto_update", "false"]]);
  });

  it("runs the CLI update when asked", async () => {
    const { run, calls } = recorder();
    await updateDaemonNow(run);
    expect(calls).toEqual([["update"]]);
  });

  it("reports the CLI's reason when an update fails", async () => {
    const { run } = recorder({ code: 1, stderr: "checksum mismatch" });
    await expect(updateDaemonNow(run)).rejects.toThrow("updating failed: checksum mismatch");
  });
});
