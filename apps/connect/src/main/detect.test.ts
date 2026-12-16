import { describe, expect, it } from "vitest";
import type { CliRun, CliRunner } from "./cli";
import { detectTools } from "./detect";

function runnerReturning(result: Partial<CliRun>): { run: CliRunner; calls: string[][] } {
  const calls: string[][] = [];
  const run: CliRunner = async (args) => {
    calls.push(args);
    return { code: 0, stdout: "", stderr: "", ...result };
  };
  return { run, calls };
}

describe("detectTools", () => {
  it("returns the provider ids the daemon probe found", async () => {
    const { run, calls } = runnerReturning({
      stdout: JSON.stringify({ probe_result: "success", runtime_count: 2, provider_summary: { claude: 1, kiro: 1 } }),
    });

    await expect(detectTools(run)).resolves.toEqual(["claude", "kiro"]);
    expect(calls).toEqual([["daemon", "probe-runtimes"]]);
  });

  it("returns nothing when the probe fails", async () => {
    const { run } = runnerReturning({ code: 1, stdout: "{}" });
    await expect(detectTools(run)).resolves.toEqual([]);
  });

  it("returns nothing for output that is not the probe's JSON", async () => {
    const { run } = runnerReturning({ stdout: "not json" });
    await expect(detectTools(run)).resolves.toEqual([]);
  });

  it("returns nothing when provider_summary is missing", async () => {
    const { run } = runnerReturning({ stdout: JSON.stringify({ runtime_count: 0 }) });
    await expect(detectTools(run)).resolves.toEqual([]);
  });
});
