#!/usr/bin/env node
// Environment preflight for an SDLC repository: stale servers on its ports, the feature flags that are set, and how many
// e2e workers the machine can carry. Plain Node, no dependencies. Prints one JSON report on stdout and a summary on stderr.
//
//   node preflight.mjs [--repo <dir>] [--fix] [--ports-cmd <path>]
//
//   --repo       repository to read (default: the current directory); it holds docs/sdlc/environment.md
//   --fix        send SIGTERM to each listener that is stale: its cwd is inside the repo and it started before the newest build output
//   --ports-cmd  test only: an executable that prints "<port> <pid> <cwd> <startEpochSeconds>" per listener, replacing ss/lsof.
//                With it, --fix records the actions and signals nobody.
//
// docs/sdlc/environment.md may hold two optional lines:
//   Ports: 3100, 54321
//   Flags: NEXT_PUBLIC_PILOT_ENABLED, ENABLE_CONFIRMATIONS
//
// A process whose cwd is outside the repo is reported and never signalled. This is information, not a gate: the exit code is 0
// unless a flag is misused (2).

import { execFileSync } from "node:child_process";
import { existsSync, readFileSync, readlinkSync, realpathSync, statSync } from "node:fs";
import { availableParallelism, loadavg } from "node:os";
import { dirname, isAbsolute, join, relative, resolve, sep } from "node:path";
import { fileURLToPath } from "node:url";

const BUILD_DIRS = [".next", "dist", "build"];

const lineValue = (text, name) => {
  const m = new RegExp(`^\\s*(?:[-*]\\s+)?\\**${name}\\**\\s*[:=]\\s*(.+)$`, "im").exec(text);
  return m ? m[1].split(",").map((s) => s.replace(/[`*\s]/g, "")).filter(Boolean) : [];
};

/** The optional `Ports:` and `Flags:` lines of docs/sdlc/environment.md. */
export function parseEnvironmentMd(text) {
  const ports = lineValue(text, "Ports").map(Number).filter((n) => Number.isInteger(n) && n > 0 && n < 65536);
  return { ports, flags: lineValue(text, "Flags").filter((f) => /^[A-Za-z_][A-Za-z0-9_]*$/.test(f)) };
}

/** Free cores after the one-minute load, halved, never above half the cores and never below one. */
export function recommendWorkers(cores, load1) {
  return Math.max(1, Math.min(Math.floor((cores - load1) / 2), Math.floor(cores / 2)));
}

/**
 * foreign: not ours to touch (cwd outside the repo, unknown, or inside a nested checkout that has its own .git).
 * stale: ours and started before the newest build output. current: ours and not older than the build (or there is no build).
 * `start` and `buildMtime` are epoch seconds.
 */
export function classifyListener(listener, repo, buildMtime) {
  const { cwd, start } = listener;
  if (!cwd || !isAbsolute(cwd)) return "foreign";
  const rel = relative(repo, cwd);
  if (rel === ".." || rel.startsWith(`..${sep}`) || isAbsolute(rel)) return "foreign";
  for (let dir = cwd; dir !== repo && dir !== dirname(dir); dir = dirname(dir)) {
    if (existsSync(join(dir, ".git"))) return "foreign";
  }
  return buildMtime !== null && start < buildMtime ? "stale" : "current";
}

function readText(path) {
  try {
    return existsSync(path) && statSync(path).isFile() ? readFileSync(path, "utf8") : null;
  } catch {
    return null;
  }
}

function parseEnvFile(text) {
  const out = {};
  for (const raw of text.split("\n")) {
    const m = /^\s*(?:export\s+)?([A-Za-z_][A-Za-z0-9_]*)\s*=\s*(.*)$/.exec(raw);
    if (!m) continue;
    let v = m[2].trim();
    const q = /^(["'])(.*?)\1/.exec(v);
    v = q ? q[2] : v.replace(/\s+#.*$/, "");
    out[m[1]] = v;
  }
  return out;
}

/** Flag values, in order: .env.local, .env, the process environment. Only the named flags are read. */
function flagValues(repo, names) {
  const files = [".env.local", ".env"].map((f) => parseEnvFile(readText(join(repo, f)) ?? ""));
  const result = {};
  for (const name of names) {
    const hit = files.find((f) => name in f);
    const value = hit ? hit[name] : process.env[name];
    result[name] = value === undefined || value === "" ? "unset" : value;
  }
  return result;
}

function buildMtime(repo) {
  const times = BUILD_DIRS.map((d) => join(repo, d)).filter((p) => existsSync(p) && statSync(p).isDirectory()).map((p) => Math.floor(statSync(p).mtimeMs / 1000));
  return times.length > 0 ? Math.max(...times) : null;
}

const run = (cmd, args) => execFileSync(cmd, args, { encoding: "utf8", stdio: ["ignore", "pipe", "ignore"], env: { ...process.env, LC_ALL: "C" } });

function processCwd(pid) {
  try {
    if (process.platform === "linux") return readlinkSync(`/proc/${pid}/cwd`);
    const m = /^n(.+)$/m.exec(run("lsof", ["-a", "-p", String(pid), "-d", "cwd", "-Fn"]));
    return m ? m[1] : "";
  } catch {
    return "";
  }
}

function processStart(pid) {
  try {
    const t = Date.parse(run("ps", ["-o", "lstart=", "-p", String(pid)]).trim());
    return Number.isFinite(t) ? Math.floor(t / 1000) : 0;
  } catch {
    return 0;
  }
}

/** Listeners on the given ports: [{ port, pid, cwd, start }]. Without permission to see a pid, it is 0 and the listener is foreign. */
function listeners(ports, portsCmd) {
  if (portsCmd) {
    return run(portsCmd, [])
      .split("\n")
      .map((l) => /^(\d+)\s+(\d+)\s+(.*)\s+(\d+)$/.exec(l.trim()))
      .filter(Boolean)
      .map((m) => ({ port: Number(m[1]), pid: Number(m[2]), cwd: m[3], start: Number(m[4]) }))
      .filter((l) => ports.includes(l.port));
  }
  const found = [];
  try {
    if (process.platform === "linux") {
      for (const line of run("ss", ["-ltnpH"]).split("\n")) {
        const cols = line.trim().split(/\s+/);
        const port = Number(/:(\d+)$/.exec(cols[3] ?? "")?.[1]);
        if (!ports.includes(port)) continue;
        const pids = [...line.matchAll(/pid=(\d+)/g)].map((m) => Number(m[1]));
        for (const pid of pids.length > 0 ? pids : [0]) found.push({ port, pid });
      }
    } else {
      for (const port of ports) {
        try {
          for (const m of run("lsof", ["-nP", `-iTCP:${port}`, "-sTCP:LISTEN", "-Fp"]).matchAll(/^p(\d+)$/gm)) found.push({ port, pid: Number(m[1]) });
        } catch {
          // lsof exits 1 when nothing listens.
        }
      }
    }
  } catch {
    return [];
  }
  return found.map(({ port, pid }) => ({ port, pid, cwd: pid ? processCwd(pid) : "", start: pid ? processStart(pid) : 0 }));
}

function parseArgs(argv) {
  const args = { repo: process.cwd(), fix: false, portsCmd: null };
  for (let i = 0; i < argv.length; i++) {
    const a = argv[i];
    if (a === "--fix") args.fix = true;
    else if (a === "--repo" || a === "--ports-cmd") {
      const v = argv[++i];
      if (!v) throw new Error(`${a} needs a value`);
      if (a === "--repo") args.repo = resolve(v);
      else args.portsCmd = resolve(v);
    } else throw new Error(`unknown argument: ${a}`);
  }
  return args;
}

function main() {
  let args;
  try {
    args = parseArgs(process.argv.slice(2));
  } catch (err) {
    process.stderr.write(`preflight: ${err.message}\nusage: preflight.mjs [--repo <dir>] [--fix]\n`);
    process.exit(2);
  }
  if (process.platform === "win32") {
    process.stderr.write("preflight: unsupported platform\n");
    process.stdout.write(`${JSON.stringify({ unsupported: "win32" })}\n`);
    return;
  }
  const repo = existsSync(args.repo) ? realpathSync(args.repo) : args.repo;
  const { ports, flags } = parseEnvironmentMd(readText(join(repo, "docs/sdlc/environment.md")) ?? "");
  const mtime = buildMtime(repo);
  const found = listeners(ports, args.portsCmd).map((l) => ({ port: l.port, pid: l.pid, cwd: l.cwd, state: classifyListener(l, repo, mtime) }));
  const actions = [];
  if (args.fix) {
    for (const l of found) {
      if (l.state !== "stale" || actions.some((a) => a.pid === l.pid)) continue;
      actions.push({ pid: l.pid, signal: "SIGTERM" });
      if (!args.portsCmd) {
        try {
          process.kill(l.pid, "SIGTERM");
        } catch {
          // The process ended on its own.
        }
      }
    }
  }
  const cores = availableParallelism();
  const load1 = Math.round(loadavg()[0] * 100) / 100;
  const workers = recommendWorkers(cores, load1);
  const report = { ports: found, flags: flagValues(repo, flags), load: { cores, load1 }, workers, actions };
  const count = (state) => found.filter((l) => l.state === state).length;
  process.stderr.write(
    `preflight: ${found.length} listener(s) on ${ports.length} port(s), ${count("stale")} stale, ${count("foreign")} foreign, ${actions.length} signalled; load ${load1}/${cores}; E2E_WORKERS=${workers}\n`,
  );
  process.stdout.write(`${JSON.stringify(report, null, 2)}\n`);
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) main();
