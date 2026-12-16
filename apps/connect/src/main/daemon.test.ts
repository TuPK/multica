import { describe, expect, it } from "vitest";
import type { CliRun, CliRunner } from "./cli";
import { daemonHealth, ensureDaemon } from "./daemon";

/** A runner that answers each command from a table; unknown commands succeed. */
function fakeCli(answers: Record<string, Partial<CliRun>>): { run: CliRunner; calls: string[] } {
  const calls: string[] = [];
  const run: CliRunner = async (args) => {
    const key = args.join(" ");
    calls.push(key);
    return { code: 0, stdout: "", stderr: "", ...answers[key] };
  };
  return { run, calls };
}

const RUNNING = (version: string, tasks = 0) =>
  JSON.stringify({ status: "running", cli_version: version, active_task_count: tasks, agents: ["claude"] });

describe("daemonHealth", () => {
  it("returns the health of a running daemon", async () => {
    const { run } = fakeCli({ "daemon status --output json": { stdout: RUNNING("1.261216.54") } });
    await expect(daemonHealth(run)).resolves.toMatchObject({ status: "running", cli_version: "1.261216.54" });
  });

  it("returns null when the daemon is stopped", async () => {
    const { run } = fakeCli({ "daemon status --output json": { stdout: JSON.stringify({ status: "stopped" }) } });
    await expect(daemonHealth(run)).resolves.toBeNull();
  });

  it("returns null for output that is not JSON", async () => {
    const { run } = fakeCli({ "daemon status --output json": { stdout: "Daemon: stopped" } });
    await expect(daemonHealth(run)).resolves.toBeNull();
  });
});

describe("ensureDaemon", () => {
  it("allows startup without an AI tool, starts the daemon and enables start-at-login", async () => {
    const { run, calls } = fakeCli({
      "daemon status --output json": { stdout: JSON.stringify({ status: "stopped" }) },
    });

    await expect(ensureDaemon(run, "1.261216.54")).resolves.toBe("started");
    expect(calls).toEqual([
      "config set allow_no_agents true",
      "daemon status --output json",
      "daemon start",
      "daemon autostart enable",
    ]);
  });

  it("does not start a second daemon when the same CLI is already running", async () => {
    const { run, calls } = fakeCli({
      "daemon status --output json": { stdout: RUNNING("1.261216.54") },
    });

    await expect(ensureDaemon(run, "1.261216.54")).resolves.toBe("already_running");
    expect(calls).not.toContain("daemon start");
    expect(calls).not.toContain("daemon stop");
  });

  it("restarts a daemon from another CLI version when it is idle", async () => {
    const { run, calls } = fakeCli({
      "daemon status --output json": { stdout: RUNNING("1.261215.1", 0) },
    });

    await expect(ensureDaemon(run, "1.261216.54")).resolves.toBe("restarted");
    expect(calls).toEqual(expect.arrayContaining(["daemon stop", "daemon start"]));
  });

  it("leaves a busy daemon from another version running", async () => {
    const { run, calls } = fakeCli({
      "daemon status --output json": { stdout: RUNNING("1.261215.1", 2) },
    });

    await expect(ensureDaemon(run, "1.261216.54")).resolves.toBe("busy");
    expect(calls).not.toContain("daemon stop");
    expect(calls).not.toContain("daemon start");
  });

  it("fails with the CLI's reason when the daemon cannot start", async () => {
    const { run } = fakeCli({
      "daemon status --output json": { stdout: JSON.stringify({ status: "stopped" }) },
      "daemon start": { code: 1, stderr: "no workspace\nlogin first" },
    });

    await expect(ensureDaemon(run, "1.261216.54")).rejects.toThrow("starting the daemon failed: login first");
  });
});
