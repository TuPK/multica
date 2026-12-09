// @vitest-environment node
import { spawn, spawnSync, type ChildProcess } from "node:child_process";
import { chmodSync, mkdirSync, mkdtempSync, realpathSync, rmSync, utimesSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { fileURLToPath } from "node:url";
import { afterEach, describe, expect, it } from "vitest";
// @ts-expect-error plain Node script without types
import { classifyListener, parseEnvironmentMd, recommendWorkers } from "../../../catalog/skills/builtin/sdlc-devops-release/scripts/preflight.mjs";

const script = fileURLToPath(new URL("../../../catalog/skills/builtin/sdlc-devops-release/scripts/preflight.mjs", import.meta.url));

const dirs: string[] = [];
const children: ChildProcess[] = [];
afterEach(() => {
  for (const c of children.splice(0)) c.kill("SIGKILL");
  for (const d of dirs.splice(0)) rmSync(d, { recursive: true, force: true });
});

function tmp(files: Record<string, string> = {}) {
  const dir = realpathSync(mkdtempSync(join(tmpdir(), "preflight-")));
  dirs.push(dir);
  mkdirSync(join(dir, "docs/sdlc"), { recursive: true });
  for (const [rel, text] of Object.entries(files)) writeFileSync(join(dir, rel), text);
  return dir;
}

function run(dir: string, ...flags: string[]) {
  const res = spawnSync("node", [script, "--repo", dir, ...flags], { encoding: "utf8", env: { PATH: process.env.PATH } });
  return { code: res.status, out: res.stdout ? JSON.parse(res.stdout) : null, stderr: res.stderr };
}

/** A server this test owns, on an ephemeral port, with the given working directory. */
function listen(cwd: string): Promise<{ child: ChildProcess; port: number }> {
  const code = "const s=require('net').createServer().listen(0,'127.0.0.1',()=>console.log(s.address().port))";
  const child = spawn(process.execPath, ["-e", code], { cwd, stdio: ["ignore", "pipe", "ignore"] });
  children.push(child);
  return new Promise((done) => child.stdout!.once("data", (d) => done({ child, port: Number(d.toString().trim()) })));
}

const exited = (child: ChildProcess) =>
  child.exitCode !== null || child.signalCode !== null ? Promise.resolve() : new Promise<void>((done) => child.once("exit", () => done()));

describe("preflight", () => {
  it("reads Ports and Flags lines and ignores their absence", () => {
    expect(parseEnvironmentMd("Ports: 3100, 54321\nFlags: A_FLAG, B_FLAG")).toEqual({ ports: [3100, 54321], flags: ["A_FLAG", "B_FLAG"] });
    expect(parseEnvironmentMd("- Ports: `3100`\n- **Flags**: `A_FLAG`")).toEqual({ ports: [3100], flags: ["A_FLAG"] });
    expect(parseEnvironmentMd("Ensure command: make up")).toEqual({ ports: [], flags: [] });
  });

  it("recommends workers from free cores", () => {
    expect(recommendWorkers(12, 2)).toBe(5);
    expect(recommendWorkers(12, 30)).toBe(1);
    expect(recommendWorkers(4, 0)).toBe(2);
    expect(recommendWorkers(1, 0)).toBe(1);
  });

  it("never marks a process outside the repo as stale", () => {
    expect(classifyListener({ cwd: "/other", start: 1 }, "/repo", 100)).toBe("foreign");
    expect(classifyListener({ cwd: "/repo-two", start: 1 }, "/repo", 100)).toBe("foreign");
    expect(classifyListener({ cwd: "", start: 1 }, "/repo", 100)).toBe("foreign");
    expect(classifyListener({ cwd: "/repo/apps/web", start: 50 }, "/repo", 100)).toBe("stale");
    expect(classifyListener({ cwd: "/repo", start: 150 }, "/repo", 100)).toBe("current");
    expect(classifyListener({ cwd: "/repo", start: 1 }, "/repo", null)).toBe("current");
  });

  it("treats a nested checkout inside the repo as foreign", () => {
    const repo = tmp();
    mkdirSync(join(repo, "wt/app"), { recursive: true });
    writeFileSync(join(repo, "wt/.git"), "gitdir: elsewhere\n");
    expect(classifyListener({ cwd: join(repo, "wt/app"), start: 1 }, repo, 100)).toBe("foreign");
  });

  it("prints flag values from .env.local before .env and exits 0", () => {
    const dir = tmp({
      "docs/sdlc/environment.md": "Flags: A_FLAG, B_FLAG, C_FLAG\n",
      ".env.local": "A_FLAG=true\n",
      ".env": "A_FLAG=false\nexport C_FLAG=\"on\" # note\nSECRET=hidden\n",
    });
    const { code, out } = run(dir);
    expect(code).toBe(0);
    expect(out.flags).toEqual({ A_FLAG: "true", B_FLAG: "unset", C_FLAG: "on" });
    expect(out.workers).toBeGreaterThanOrEqual(1);
    expect(out.load.cores).toBeGreaterThanOrEqual(1);
    expect(out.actions).toEqual([]);
  });

  it("with --fix lists a SIGTERM action only for stale listeners", () => {
    const dir = tmp({ "docs/sdlc/environment.md": "Ports: 3100, 3200\n" });
    mkdirSync(join(dir, "dist"));
    const fake = join(dir, "ports.sh");
    // Pids that are never signalled: --ports-cmd only records actions.
    writeFileSync(fake, `#!/bin/sh\necho "3100 111111 ${dir} 1"\necho "3200 222222 /somewhere/else 1"\n`);
    chmodSync(fake, 0o755);
    const { code, out, stderr } = run(dir, "--fix", "--ports-cmd", fake);
    expect(code).toBe(0);
    expect(out.ports.map((p: { state: string }) => p.state)).toEqual(["stale", "foreign"]);
    expect(out.actions).toEqual([{ pid: 111111, signal: "SIGTERM" }]);
    expect(stderr).toContain("E2E_WORKERS=");
  });

  it.runIf(process.platform === "linux")("--fix terminates its stale server and leaves one outside the repo running", async () => {
    const dir = tmp();
    const inside = await listen(dir);
    const outside = await listen(tmp());
    writeFileSync(join(dir, "docs/sdlc/environment.md"), `Ports: ${inside.port}, ${outside.port}\n`);
    mkdirSync(join(dir, "dist"));
    const later = new Date(Date.now() + 60_000);
    utimesSync(join(dir, "dist"), later, later);

    const { out } = run(dir, "--fix");
    expect(out.actions).toEqual([{ pid: inside.child.pid, signal: "SIGTERM" }]);
    await exited(inside.child);
    expect(inside.child.signalCode).toBe("SIGTERM");
    expect(outside.child.exitCode).toBeNull();
    expect(outside.child.signalCode).toBeNull();
  });

  it("exits 2 on an unknown flag", () => {
    expect(spawnSync("node", [script, "--nope"], { encoding: "utf8" }).status).toBe(2);
  });
});
