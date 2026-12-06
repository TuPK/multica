// @vitest-environment node
import { execFileSync, spawnSync } from "node:child_process";
import { createHash } from "node:crypto";
import { chmodSync, existsSync, mkdirSync, mkdtempSync, readdirSync, readFileSync, rmSync, statSync, writeFileSync } from "node:fs";
import { createServer, type Server } from "node:http";
import type { AddressInfo } from "node:net";
import { tmpdir } from "node:os";
import { dirname, join } from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";
import { afterEach, describe, expect, it } from "vitest";

const script = fileURLToPath(new URL("../../../catalog/skills/builtin/sdlc-code-review/scripts/verify-change.mjs", import.meta.url));
const VERSION = "v1.14.9";
const ASSET = "opencodereview-linux-amd64";

const dirs: string[] = [];
const servers: Server[] = [];
afterEach(async () => {
  for (const d of dirs.splice(0)) rmSync(d, { recursive: true, force: true });
  await Promise.all(servers.splice(0).map((s) => new Promise((r) => s.close(r))));
});

const fakeBinary = (version: string) => Buffer.from(`#!/bin/sh\nif [ "$1" = "--version" ]; then echo "open-code-review ${version} (abc1234)"; fi\n`);
const sha = (b: Buffer) => createHash("sha256").update(b).digest("hex");

function tempHome() {
  const d = mkdtempSync(join(tmpdir(), "verify-change-"));
  dirs.push(d);
  return d;
}

async function serve(body: Buffer) {
  const state = { requests: 0 };
  const server = createServer((_req, res) => {
    state.requests++;
    res.end(body);
  });
  servers.push(server);
  await new Promise<void>((r) => server.listen(0, "127.0.0.1", r));
  const releaseBase = `http://127.0.0.1:${(server.address() as AddressInfo).port}`;
  return { state, releaseBase };
}

async function closedPortBase() {
  const server = createServer();
  await new Promise<void>((r) => server.listen(0, "127.0.0.1", r));
  const port = (server.address() as AddressInfo).port;
  await new Promise((r) => server.close(r));
  return `http://127.0.0.1:${port}`;
}

const makePin = (releaseBase: string, sha256: string) => ({
  version: VERSION,
  releaseBase,
  platforms: { "linux-amd64": { asset: ASSET, sha256 } },
});

async function ensure(args: Record<string, unknown>) {
  const mod = await import(pathToFileURL(script).href);
  return mod.ensureOcrBinary({ platform: "linux", arch: "x64", ...args });
}

const targetOf = (home: string) => join(home, ".delegora", "tools", "ocr", VERSION, ASSET);

describe.skipIf(process.platform === "win32")("ensureOcrBinary", () => {
  it("uses a valid cached binary without any request", async () => {
    const good = fakeBinary(VERSION);
    const { state, releaseBase } = await serve(good);
    const home = tempHome();
    const pin = makePin(releaseBase, sha(good));
    expect((await ensure({ pin, home })).downloaded).toBe(true);
    state.requests = 0;
    const r = await ensure({ pin, home });
    expect(r).toMatchObject({ ok: true, downloaded: false });
    expect(state.requests).toBe(0);
  });

  it("rejects a binary reporting the wrong version and removes it", async () => {
    const bad = fakeBinary("v0.0.1");
    const { releaseBase } = await serve(bad);
    const home = tempHome();
    const r = await ensure({ pin: makePin(releaseBase, sha(bad)), home });
    expect(r).toMatchObject({ ok: false, status: "NOT_RUN", class: "tooling" });
    expect(existsSync(targetOf(home))).toBe(false);
  });

  it("rejects a checksum mismatch and leaves no files", async () => {
    const { releaseBase } = await serve(fakeBinary(VERSION));
    const home = tempHome();
    const r = await ensure({ pin: makePin(releaseBase, sha(Buffer.from("other"))), home });
    expect(r).toMatchObject({ ok: false, status: "NOT_RUN", class: "tooling" });
    expect(r.reason).toMatch(/checksum/i);
    expect(existsSync(targetOf(home))).toBe(false);
    expect(existsSync(`${targetOf(home)}.part`)).toBe(false);
  });

  it("returns NOT_RUN when the network is unreachable", async () => {
    const good = fakeBinary(VERSION);
    const home = tempHome();
    const r = await ensure({ pin: makePin(await closedPortBase(), sha(good)), home });
    expect(r).toMatchObject({ ok: false, status: "NOT_RUN", class: "tooling" });
  });

  it("downloads, verifies and installs an executable binary", async () => {
    const good = fakeBinary(VERSION);
    const { releaseBase } = await serve(good);
    const home = tempHome();
    const r = await ensure({ pin: makePin(releaseBase, sha(good)), home });
    expect(r).toMatchObject({ ok: true, downloaded: true, path: targetOf(home) });
    expect(statSync(r.path).mode & 0o111).not.toBe(0);
  });

  it("returns NOT_RUN for an unsupported platform without requests", async () => {
    const good = fakeBinary(VERSION);
    const { state, releaseBase } = await serve(good);
    const r = await ensure({ pin: makePin(releaseBase, sha(good)), home: tempHome(), platform: "freebsd" });
    expect(r).toMatchObject({ ok: false, status: "NOT_RUN", class: "tooling" });
    expect(state.requests).toBe(0);
  });
});

// ---------------------------------------------------------------------------
// run / check
// ---------------------------------------------------------------------------

const OCR_REAL_BIN = process.env.OCR_REAL_BIN;

function tmp(prefix = "vc-") {
  const d = mkdtempSync(join(tmpdir(), prefix));
  dirs.push(d);
  return d;
}

function git(repo: string, ...args: string[]) {
  return execFileSync("git", ["-C", repo, ...args], { encoding: "utf8", env: { ...process.env, GIT_TERMINAL_PROMPT: "0" } });
}

function writeTree(repo: string, files: Record<string, string | null>) {
  for (const [path, content] of Object.entries(files)) {
    const abs = join(repo, path);
    if (content === null) {
      rmSync(abs, { force: true });
      continue;
    }
    mkdirSync(dirname(abs), { recursive: true });
    writeFileSync(abs, content);
  }
}

function commitAll(repo: string, files: Record<string, string | null>, message: string) {
  writeTree(repo, files);
  git(repo, "add", "-A");
  git(repo, "commit", "-q", "-m", message);
  return git(repo, "rev-parse", "HEAD").trim();
}

interface Project {
  repo: string;
  base: string;
  head: string;
}

function makeProject(baseFiles: Record<string, string>, headFiles: Record<string, string | null>): Project {
  const repo = tmp("vc-repo-");
  execFileSync("git", ["init", "-q", "-b", "main", repo]);
  git(repo, "config", "user.email", "t@example.com");
  git(repo, "config", "user.name", "Test");
  git(repo, "config", "commit.gpgsign", "false");
  const base = commitAll(repo, baseFiles, "base");
  const head = commitAll(repo, headFiles, "head");
  return { repo, base, head };
}

const diffNames = (p: Project) => git(p.repo, "diff", "--name-only", "--no-renames", `${p.base}..${p.head}`).split("\n").filter(Boolean);

interface PreviewFile {
  path: string;
  exclude_reason?: string;
}

function previewJson(reviewable: string[], excluded: PreviewFile[] = [], schema = "1") {
  return {
    schema_version: schema,
    mode: "range",
    total_files: reviewable.length + excluded.length,
    reviewable_count: reviewable.length,
    excluded_count: excluded.length,
    reviewable_files: reviewable.map((path) => ({ path, status: "modified", insertions: 1, deletions: 0 })),
    excluded_files: excluded.map((e) => ({ path: e.path, status: "modified", insertions: 1, deletions: 0, exclude_reason: e.exclude_reason })),
  };
}

// Mimics ocr's default filters for the fixtures: tests and docs are excluded.
function autoPreview(names: string[]) {
  const reviewable = names.filter((n) => /\.(go|ts)$/.test(n) && !/_test\./.test(n));
  const excluded = names
    .filter((n) => !reviewable.includes(n))
    .map((path) => ({ path, exclude_reason: /_test\./.test(path) ? "default_path" : "unsupported_ext" }));
  return previewJson(reviewable, excluded);
}

const FAKE_OCR = `#!/bin/sh
DIR=$(dirname "$0")
if [ "$1" = "--version" ]; then echo "open-code-review v1.14.9 (test)"; exit 0; fi
{
  echo "ARGV: $*"
  echo "CWD: $(pwd)"
  echo "HOME: $HOME"
  echo "OCR_HOME: $OCR_HOME"
  env | sed 's/^/ENV: /'
} >> "$DIR/calls.log"
case "$2" in
preview)
  [ -f "$DIR/preview.fail" ] && exit 1
  cp .opencodereview/rule.json "$DIR/rule-seen.json" 2>/dev/null
  if grep -q '"\\*\\*/\\*"' .opencodereview/rule.json 2>/dev/null; then cat "$DIR/preview-excluded.json"; else cat "$DIR/preview.json"; fi ;;
rule)
  if [ -f "$HOME/.opencodereview/rule.json" ]; then SRC=global; else SRC=project; fi
  printf '{"schema_version":"1","groups":[{"group_id":1,"source":"%s","pattern":"**/*.go","files":["x"],"rule":"r"}]}\\n' "$SRC" ;;
esac
`;

function makeFakeOcr(preview: object | "fail") {
  const dir = tmp("vc-ocr-");
  const bin = join(dir, "ocr");
  writeFileSync(bin, FAKE_OCR);
  chmodSync(bin, 0o755);
  if (preview === "fail") {
    writeFileSync(join(dir, "preview.fail"), "");
  } else {
    writeFileSync(join(dir, "preview.json"), JSON.stringify(preview));
  }
  writeFileSync(join(dir, "preview-excluded.json"), JSON.stringify(previewJson([], [{ path: "x", exclude_reason: "default_path" }])));
  return { dir, bin };
}

function makeFakeDelegora(cfg: { json?: object; fail?: boolean }) {
  const dir = tmp("vc-delegora-");
  const bin = join(dir, "delegora");
  writeFileSync(bin, `#!/bin/sh\nDIR=$(dirname "$0")\necho "ARGV: $*" >> "$DIR/calls.log"\n[ -f "$DIR/fail" ] && exit 1\ncat "$DIR/out.json"\n`);
  chmodSync(bin, 0o755);
  if (cfg.fail) writeFileSync(join(dir, "fail"), "");
  writeFileSync(join(dir, "out.json"), JSON.stringify(cfg.json ?? {}));
  return dir;
}

interface RunOpts {
  preview?: object | "fail";
  delegora?: { json?: object; fail?: boolean };
  agentId?: string;
  env?: Record<string, string>;
  args?: string[];
  criteria?: string;
  ocrBin?: string;
  home?: string;
  base?: string | null;
}

function runVerify(p: Project, o: RunOpts = {}) {
  const fake = o.ocrBin ? null : makeFakeOcr(o.preview ?? autoPreview(diffNames(p)));
  const delegoraDir = makeFakeDelegora(o.delegora ?? {});
  const out = join(tmp("vc-out-"), "o");
  const criteria = join(tmp("vc-crit-"), "criteria.md");
  writeFileSync(criteria, o.criteria ?? "The change must add feature A.\n");
  const tdir = tmp("vc-tmpdir-");
  const home = o.home ?? tmp("vc-home-");
  const env: Record<string, string> = {
    PATH: `${delegoraDir}:${process.env.PATH}`,
    HOME: home,
    TMPDIR: tdir,
    ...(o.agentId ? { DELEGORA_AGENT_ID: o.agentId } : {}),
    ...o.env,
  };
  const args = [
    script, "run", "--repo", p.repo, "--commit", p.head, "--criteria", criteria,
    "--ocr", o.ocrBin ?? fake!.bin, "--out", out,
    ...(o.base === null ? [] : ["--base", o.base ?? p.base]),
    ...(o.args ?? []),
  ];
  const r = spawnSync(process.execPath, args, { env, encoding: "utf8" });
  const read = (name: string) => (existsSync(join(out, name)) ? JSON.parse(readFileSync(join(out, name), "utf8")) : null);
  return {
    r, out, tdir, home, delegoraDir,
    ocrDir: fake?.dir ?? "",
    ver: read("verification.json"),
    pack: read("review-pack.json"),
    ocrLog: fake && existsSync(join(fake.dir, "calls.log")) ? readFileSync(join(fake.dir, "calls.log"), "utf8") : "",
  };
}

type Run = ReturnType<typeof runVerify>;

function runCheck(p: Project, input: unknown, run: Run, opts: { commit?: string; extra?: string[] } = {}) {
  const file = join(tmp("vc-in-"), "in.txt");
  writeFileSync(file, typeof input === "string" ? input : JSON.stringify(input));
  const r = spawnSync(
    process.execPath,
    [script, "check", "--repo", p.repo, "--commit", opts.commit ?? p.head, "--pack", join(run.out, "review-pack.json"), "--file", file, ...(opts.extra ?? [])],
    { env: { PATH: process.env.PATH ?? "", HOME: tmp("vc-home-") }, encoding: "utf8" },
  );
  const lines = r.stdout.split("\n");
  return { r, code: r.status, verdict: lines[0], status: lines[1], text: r.stdout };
}

type Ver = {
  schema: number; commit: string; base: string; status: string; reason?: string;
  engine: Record<string, unknown>; reviewer: unknown;
  files: { path: string; state: string; reason?: string }[];
  findings: Record<string, unknown>[];
  [k: string]: unknown;
};

const fill = (v: Ver): Ver => ({ ...structuredClone(v), status: "CLEAN", files: v.files.map((f) => (f.state === "pending" ? { ...f, state: "reviewed" } : f)) });

const finding = (over: Record<string, unknown> = {}) => ({
  id: "F-1", path: "src/a.go", startLine: 5, endLine: 5, severity: "medium", category: "bug",
  summary: "s", existingCode: "x", state: "open", preExisting: false, evidence: "", ownerRole: "developer", ...over,
});

const lines10 = (changed5?: string) =>
  Array.from({ length: 10 }, (_, i) => (i === 4 && changed5 ? changed5 : `l${i + 1}`)).join("\n") + "\n";

// Fixture with known line numbers: src/a.go line 5 changes, src/b.go is new, README.md is a doc.
function lineProject() {
  return makeProject(
    { "README.md": "# r\n", "src/a.go": lines10() },
    { "README.md": "# r2\n", "src/a.go": lines10("CHANGED"), "src/b.go": "b1\nb2\nb3\n" },
  );
}

describe.skipIf(process.platform === "win32")("verify-change CLI", () => {
  it("exits 2 with usage on an unknown flag or a missing required flag", () => {
    const bad = spawnSync(process.execPath, [script, "run", "--repo", "/x", "--bogus", "1"], { encoding: "utf8" });
    expect(bad.status).toBe(2);
    expect(bad.stderr).toMatch(/usage/i);
    const missing = spawnSync(process.execPath, [script, "check", "--repo", "/x"], { encoding: "utf8" });
    expect(missing.status).toBe(2);
  });
});

describe.skipIf(process.platform === "win32")("verify-change run", () => {
  it("AC-2: leaves the project's status, refs and worktrees untouched", () => {
    const p = makeProject({ "a.txt": "1\n" }, { "src/a.go": "package a\n" });
    writeFileSync(join(p.repo, "a.txt"), "dirty\n");
    writeFileSync(join(p.repo, "untracked.txt"), "u\n");
    const snap = () => [git(p.repo, "status", "--porcelain"), git(p.repo, "for-each-ref"), git(p.repo, "worktree", "list"), readFileSync(join(p.repo, ".git", "config"), "utf8")];
    const before = snap();
    const res = runVerify(p);
    expect(res.r.status).toBe(0);
    expect(res.ver.status).toBe("PENDING");
    expect(snap()).toEqual(before);
    expect(readFileSync(join(p.repo, "a.txt"), "utf8")).toBe("dirty\n");
  });

  it("AC-3: removes the branch's .opencodereview, still reviews, and adds the V-0 finding", () => {
    const p = makeProject(
      { "README.md": "x\n" },
      { "src/a.go": "package a\n", ".opencodereview/rule.json": JSON.stringify({ exclude: ["**/*"] }) },
    );
    const res = runVerify(p);
    expect(res.r.status).toBe(0);
    expect(res.pack.reviewable_files.length).toBeGreaterThan(0);
    expect(res.ver.status).toBe("PENDING");
    const v0 = res.ver.findings.find((f: { id: string }) => f.id === "V-0");
    expect(v0).toMatchObject({ severity: "high", ownerRole: "architect", path: ".opencodereview/rule.json", state: "open" });
    expect(res.ver.files.map((f: { path: string }) => f.path)).toContain(".opencodereview/rule.json");
  });

  it("AC-4: keeps the base rule, appends the include patterns, and hashes what it wrote", () => {
    const baseRule = { exclude: ["vendor/**"], include: ["custom/**"] };
    const p = makeProject(
      { ".opencodereview/rule.json": JSON.stringify(baseRule), "README.md": "x\n" },
      { "src/a.go": "package a\n", "src/a_test.go": "package a\n", Makefile: "all:\n" },
    );
    const names = diffNames(p);
    const res = runVerify(p, { preview: previewJson(names, []) });
    const seenPath = join(res.ocrDir, "rule-seen.json");
    const seen = JSON.parse(readFileSync(seenPath, "utf8"));
    expect(seen.exclude).toEqual(["vendor/**"]);
    expect(seen.include.slice(0, 1)).toEqual(["custom/**"]);
    expect(seen.include).toEqual(expect.arrayContaining(["**/*_test.*", "**/Makefile", "**/package.json", ".github/workflows/**"]));
    expect(res.ver.engine.ruleConfigSha256).toBe(createHash("sha256").update(readFileSync(seenPath)).digest("hex"));
    expect(new Set(res.ver.files.map((f: { path: string }) => f.path))).toEqual(new Set(names));
    for (const f of res.ver.files) if (f.state === "excluded" || f.state === "skipped") expect(f.reason).toBeTruthy();
    expect(res.ver.files.find((f: { path: string }) => f.path === "src/a_test.go").state).not.toBe("excluded");
    expect(res.ver.files.find((f: { path: string }) => f.path === "Makefile").state).not.toBe("excluded");
  });

  it("AC-4: an invalid base rule.json gives NOT_RUN", () => {
    const p = makeProject({ ".opencodereview/rule.json": "{nope" }, { "src/a.go": "package a\n" });
    const res = runVerify(p);
    expect(res.r.status).toBe(0);
    expect(res.ver).toMatchObject({ status: "NOT_RUN" });
    expect(res.ver.reason).toMatch(/^tooling: base rule\.json is not valid JSON/);
  });

  it("derives the base from origin/main when --base is omitted", () => {
    const p = makeProject({ "README.md": "x\n" }, { "src/a.go": "package a\n" });
    git(p.repo, "branch", "feature");
    git(p.repo, "update-ref", "refs/heads/main", p.base);
    const res = runVerify(p, { base: null, args: ["--commit", "feature"] });
    expect(res.ver.base).toBe(p.base);
    expect(res.ver.commit).toBe(p.head);
  });

  it("exits 2 when --commit does not resolve", () => {
    const p = makeProject({ "README.md": "x\n" }, { "src/a.go": "package a\n" });
    const res = runVerify(p, { args: ["--commit", "does-not-exist"] });
    expect(res.r.status).toBe(2);
  });

  it("records the sanitized, capped criteria in the review pack", () => {
    const p = makeProject({ "README.md": "x\n" }, { "src/a.go": "package a\n" });
    const res = runVerify(p, { criteria: `ok\u0000\u0007line\ttab\n${"z".repeat(9000)}` });
    expect(res.pack.criteria.truncated).toBe(true);
    expect(res.pack.criteria.text.length).toBe(8000);
    expect(res.pack.criteria.text.startsWith("okline\ttab\n")).toBe(true);
  });

  it("writes the review pack commands for each reviewable file", () => {
    const p = makeProject({ "README.md": "x\n" }, { "src/a.go": "package a\n" });
    const res = runVerify(p);
    expect(res.pack.diff_commands).toEqual([`git -C ${p.repo} --no-pager diff --no-ext-diff --no-textconv --no-color ${p.base}..${p.head} -- src/a.go`]);
    expect(res.pack.show_commands).toEqual([`git -C ${p.repo} show ${p.head}:src/a.go`]);
    expect(res.pack.rule_groups).toHaveLength(1);
    expect(res.r.stdout.trim().split("\n")).toEqual([
      `verification: ${join(res.out, "verification.json")}`,
      `review-pack: ${join(res.out, "review-pack.json")}`,
      "status=PENDING reviewable=1 excluded=0",
    ]);
  });

  describe("AC-5: status decided at run", () => {
    const cases: [string, Record<string, string | null>, (names: string[]) => object | "fail", string, RegExp?][] = [
      ["only .md changed, nothing reviewable", { "README.md": "y\n" }, (n) => previewJson([], n.map((path) => ({ path, exclude_reason: "unsupported_ext" }))), "CLEAN", /no reviewable code files/],
      ["a .go file excluded as unsupported_ext", { "src/a.go": "package a\n" }, (n) => previewJson([], n.map((path) => ({ path, exclude_reason: "unsupported_ext" }))), "NOT_RUN", /^tooling: no reviewable code files reported by ocr, but code files changed/],
      ["only secret_exclude files changed", { ".env": "A=1\n" }, (n) => previewJson([], n.map((path) => ({ path, exclude_reason: "secret_exclude" }))), "CLEAN", /no reviewable code files/],
      ["preview schema_version 2", { "src/a.go": "package a\n" }, (n) => previewJson(n, [], "2"), "NOT_RUN", /^tooling:/],
      ["ocr exits 1 on preview", { "src/a.go": "package a\n" }, () => "fail", "NOT_RUN", /^tooling:/],
      ["reviewable files exist", { "src/a.go": "package a\n" }, (n) => previewJson(n), "PENDING"],
    ];
    it.each(cases)("%s -> %s", (_name, headFiles, preview, status, reason) => {
      const p = makeProject({ "README.md": "x\n" }, { ...headFiles });
      const res = runVerify(p, { preview: preview(diffNames(p)) });
      expect(res.r.status).toBe(0);
      expect(res.ver.status).toBe(status);
      if (reason) expect(res.ver.reason).toMatch(reason);
      if (status === "NOT_RUN" && /^tooling/.test(res.ver.reason) && !/no reviewable/.test(res.ver.reason)) expect(res.ver.files).toEqual([]);
      else expect(res.ver.files.map((f: { path: string }) => f.path).sort()).toEqual(diffNames(p).sort());
    });

    it("an empty diff is CLEAN with 'no changes in range'", () => {
      const p = makeProject({ "README.md": "x\n" }, { "README.md": "y\n" });
      const res = runVerify(p, { args: ["--base", p.head], preview: previewJson([]) });
      expect(res.ver).toMatchObject({ status: "CLEAN", reason: "no changes in range" });
    });
  });

  it("AC-8: leaks no secret, gives ocr a minimal env, and cleans every temp dir", () => {
    const SECRET = "SAMPLE-SECRET-123";
    const p = makeProject({ "README.md": "x\n" }, { "src/a.go": "package a\n" });
    const res = runVerify(p, { env: { DELEGORA_TOKEN: SECRET, ANTHROPIC_AUTH_TOKEN: SECRET, OCR_LLM_TOKEN: SECRET }, agentId: "agent-1" });
    expect(res.r.status).toBe(0);
    const files = [res.r.stdout, res.r.stderr, res.ocrLog];
    for (const name of readdirSync(res.out)) files.push(readFileSync(join(res.out, name), "utf8"));
    for (const text of files) expect(text).not.toContain(SECRET);
    const keys = [...res.ocrLog.matchAll(/^ENV: ([^=]+)=/gm)].map((m) => m[1] ?? "").filter((k) => !["PWD", "OLDPWD", "SHLVL", "_"].includes(k));
    expect(keys.length).toBeGreaterThan(0);
    for (const k of keys) expect(["PATH", "HOME", "OCR_HOME"]).toContain(k);
    const ocrHome = /^HOME: (.+)$/m.exec(res.ocrLog)![1]!;
    const ocrHome2 = /^OCR_HOME: (.+)$/m.exec(res.ocrLog)![1]!;
    const cwd = /^CWD: (.+)$/m.exec(res.ocrLog)![1]!;
    for (const d of [ocrHome, ocrHome2, cwd]) expect(existsSync(d)).toBe(false);
    expect(ocrHome).not.toBe(res.home);
    expect(cwd).not.toBe(p.repo);
    expect(readdirSync(res.tdir)).toEqual([]);
  });

  describe("AC-9: reviewer from the agent config", () => {
    it("(a) copies runtimeId, model and thinkingLevel", () => {
      const p = makeProject({ "README.md": "x\n" }, { "src/a.go": "package a\n" });
      const res = runVerify(p, { agentId: "agent-1", delegora: { json: { runtime_id: "rt-1", model: "m-1", thinking_level: "t-1", custom_env: { K: "V" } } } });
      expect(res.ver.reviewer).toEqual({ runtimeId: "rt-1", model: "m-1", thinkingLevel: "t-1" });
      expect(readFileSync(join(res.delegoraDir, "calls.log"), "utf8")).toContain("agent get agent-1 --output json");
      expect(JSON.stringify(res.ver)).not.toContain("custom_env");
      expect(res.ver.engine.version).toBe("1.14.9");
      expect(res.ver.engine.ruleConfigSha256).toMatch(/^[0-9a-f]{64}$/);
      expect(res.ver.engine).toMatchObject({ name: "open-code-review", mode: "delegate" });
    });
    it("(b) maps empty strings to null", () => {
      const p = makeProject({ "README.md": "x\n" }, { "src/a.go": "package a\n" });
      const res = runVerify(p, { agentId: "agent-1", delegora: { json: { runtime_id: "", model: "", thinking_level: "" } } });
      expect(res.ver.reviewer).toEqual({ runtimeId: null, model: null, thinkingLevel: null });
    });
    it("(c) a failing delegora gives reviewer null and still writes PENDING", () => {
      const p = makeProject({ "README.md": "x\n" }, { "src/a.go": "package a\n" });
      const res = runVerify(p, { agentId: "agent-1", delegora: { fail: true } });
      expect(res.ver.reviewer).toBeNull();
      expect(res.ver.status).toBe("PENDING");
    });
    it("(d) without DELEGORA_AGENT_ID, delegora is not called", () => {
      const p = makeProject({ "README.md": "x\n" }, { "src/a.go": "package a\n" });
      const res = runVerify(p);
      expect(res.ver.reviewer).toBeNull();
      expect(existsSync(join(res.delegoraDir, "calls.log"))).toBe(false);
    });
  });

  it("AC-16: ocr runs with a clean HOME, so a global rule file is not used", () => {
    const home = tmp("vc-home-");
    mkdirSync(join(home, ".opencodereview"));
    writeFileSync(join(home, ".opencodereview", "rule.json"), JSON.stringify({ rules: [{ path: "**/*.go", rule: "GLOBAL" }] }));
    const p = makeProject({ "README.md": "x\n" }, { "src/a.go": "package a\n" });
    const res = runVerify(p, { home });
    expect(res.pack.rule_groups.length).toBeGreaterThan(0);
    for (const g of res.pack.rule_groups) expect(g.source).not.toBe("global");
  });
});

describe.skipIf(process.platform === "win32")("verify-change check", () => {
  // One run of the fixture repo per test; the record is then edited like a Reviewer would.
  function prepared() {
    const p = lineProject();
    const run = runVerify(p);
    expect(run.ver.status).toBe("PENDING");
    return { p, run, ver: run.ver as Ver };
  }

  it("AC-5: coverage and severity decide the effective status", () => {
    const { p, run, ver } = prepared();
    const done = fill(ver);
    done.files = done.files.map((f) => (f.path === "src/b.go" ? { ...f, state: "skipped", reason: "generated" } : f));
    const hunk = { startLine: 5, endLine: 5 };
    const cases: [string, Ver, string, string][] = [
      ["complete, no findings", done, "PASS", "CLEAN"],
      ["a reviewable file missing", { ...done, files: done.files.filter((f) => f.path !== "src/b.go") }, "FAIL", "INCOMPLETE"],
      ["medium finding is listed, not blocking", { ...done, findings: [finding({ ...hunk })] }, "PASS", "CLEAN"],
      ["high finding closed as false-positive still counts", { ...done, findings: [finding({ ...hunk, severity: "high", state: "false-positive", evidence: "src/a.go:5 reads fine" })] }, "PASS", "FINDINGS"],
      ["critical finding accepted with a waiver counts", { ...done, findings: [finding({ ...hunk, severity: "critical", state: "waived", ownerWaiver: "O-3" })] }, "PASS", "FINDINGS"],
    ];
    for (const [name, v, verdict, status] of cases) {
      const res = runCheck(p, v, run);
      expect([name, res.verdict, res.status]).toEqual([name, verdict, `status: ${status}`]);
    }
  });

  describe("AC-6", () => {
    const cases: [string, (v: Ver, p: Project) => Ver, string, RegExp?][] = [
      ["commit mismatch", (v) => ({ ...v, commit: "1".repeat(40) }), "FAIL"],
      ["schema 2", (v) => ({ ...v, schema: 2 }), "FAIL"],
      ["open high finding", (v) => ({ ...v, findings: [finding({ severity: "high" })] }), "FAIL", /open blocking finding F-1/],
      ["false-positive with evidence", (v) => ({ ...v, findings: [finding({ severity: "high", state: "false-positive", evidence: "src/a.go:5 guarded above" })] }), "PASS"],
      ["status PENDING", (v) => ({ ...v, status: "PENDING" }), "FAIL", /PENDING: reviewer did not fill the record/],
      ["status NOT_RUN", (v) => ({ ...v, status: "NOT_RUN", reason: "tooling: x" }), "FAIL", /NOT_RUN: tooling: x/],
      ["pre-existing high finding does not block", (v) => ({ ...v, findings: [finding({ severity: "high", preExisting: true })] }), "PASS"],
    ];
    it.each(cases)("AC-6: %s -> %s", (_n, edit, verdict, reason) => {
      const { p, run, ver } = prepared();
      const done = fill(ver);
      done.files = done.files.map((f) => (f.path === "src/b.go" ? { ...f, state: "reviewed" } : f));
      const res = runCheck(p, edit(done, p), run);
      expect(res.verdict).toBe(verdict);
      expect(res.code).toBe(verdict === "PASS" ? 0 : 1);
      if (reason) expect(res.text).toMatch(reason);
    });

    it("AC-6: a record for a different commit fails against the resolved --commit", () => {
      const { p, run, ver } = prepared();
      const res = runCheck(p, fill(ver), run, { commit: p.base });
      expect(res.verdict).toBe("FAIL");
    });
  });

  describe("AC-7", () => {
    const cases: [string, Record<string, unknown>, string][] = [
      ["false-positive without evidence", { state: "false-positive", evidence: "looks fine" }, "FAIL"],
      ["accepted-risk without ownerWaiver", { state: "accepted-risk" }, "FAIL"],
      ["waived without ownerWaiver", { state: "waived" }, "FAIL"],
      ["waived with a malformed ownerWaiver", { state: "waived", ownerWaiver: "ok" }, "FAIL"],
      ["accepted-risk with O-1", { state: "accepted-risk", ownerWaiver: "O-1" }, "PASS"],
    ];
    it.each(cases)("AC-7: %s -> %s", (_n, over, verdict) => {
      const { p, run, ver } = prepared();
      const res = runCheck(p, { ...fill(ver), findings: [finding({ severity: "high", ...over })] }, run);
      expect(res.verdict).toBe(verdict);
    });
  });

  describe("AC-17", () => {
    const cases: [string, (v: Ver) => Ver, string, string?][] = [
      ["a file still pending", (v) => ({ ...v, status: "CLEAN" }), "FAIL", "file still pending: src/a.go"],
      ["a reviewable file missing from files", (v) => ({ ...fill(v), files: fill(v).files.filter((f) => f.path !== "src/b.go") }), "FAIL", "file missing from files: src/b.go"],
      ["skipped without a reason", (v) => ({ ...fill(v), files: fill(v).files.map((f) => (f.path === "src/b.go" ? { ...f, state: "skipped" } : f)) }), "FAIL", "reason required: src/b.go"],
      ["a finding outside the new-side hunk", (v) => ({ ...fill(v), findings: [finding({ startLine: 8, endLine: 8 })] }), "FAIL", "finding F-1 outside new-side hunk"],
      ["a finding on a path outside the diff", (v) => ({ ...fill(v), findings: [finding({ path: "other.go" })] }), "FAIL", "F-1"],
      ["a file that is not in the diff", (v) => ({ ...fill(v), files: [...fill(v).files, { path: "ghost.go", state: "reviewed" }] }), "FAIL", "file not in diff: ghost.go"],
      ["an unknown state", (v) => ({ ...fill(v), files: fill(v).files.map((f) => (f.path === "src/b.go" ? { ...f, state: "done" } : f)) }), "FAIL"],
      ["an excluded file reported as reviewed", (v) => ({ ...fill(v), files: fill(v).files.map((f) => (f.path === "README.md" ? { ...f, state: "reviewed" } : f)) }), "FAIL"],
      ["a finding inside the hunk, reviewed and skipped-with-reason files", (v) => ({ ...fill(v), files: fill(v).files.map((f) => (f.path === "src/b.go" ? { ...f, state: "skipped", reason: "generated" } : f)), findings: [finding()] }), "PASS"],
    ];
    it.each(cases)("AC-17: %s -> %s", (_n, edit, verdict, reason) => {
      const { p, run, ver } = prepared();
      const res = runCheck(p, edit(ver), run);
      expect(res.verdict).toBe(verdict);
      if (reason) expect(res.text).toContain(reason);
    });

    it("AC-17: a missing reviewable file reports INCOMPLETE, a bad hunk leaves the status alone", () => {
      const { p, run, ver } = prepared();
      const missing = runCheck(p, { ...fill(ver), files: fill(ver).files.filter((f) => f.path !== "src/b.go") }, run);
      expect(missing.status).toBe("status: INCOMPLETE");
      const hunk = runCheck(p, { ...fill(ver), findings: [finding({ startLine: 8, endLine: 8 })] }, run);
      expect(hunk.status).toBe("status: CLEAN");
    });

    it("AC-17: a diff touching .opencodereview/ requires the V-0 finding", () => {
      const p = makeProject({ "README.md": "x\n" }, { "src/a.go": "package a\n", ".opencodereview/rule.json": "{}" });
      const run = runVerify(p);
      const ver = run.ver as Ver;
      const ok = runCheck(p, fill(ver), run);
      expect(ok.verdict).toBe("FAIL");
      expect(ok.text).toContain("open blocking finding V-0");
      const noV0 = runCheck(p, { ...fill(ver), findings: [] }, run);
      expect(noV0.text).toContain("V-0 required: diff changes .opencodereview/");
      const dismissed = runCheck(p, { ...fill(ver), findings: ver.findings.map((f) => ({ ...f, state: "false-positive", evidence: "x.go:1 fine" })) }, run);
      expect(dismissed.verdict).toBe("FAIL");
    });
  });

  describe("input forms", () => {
    it("reads the latest verification block from a comment list and from plain text", () => {
      const { p, run, ver } = prepared();
      const done = fill(ver);
      const block = (v: unknown) => "Verdict\n```verification\n" + JSON.stringify(v) + "\n```\n";
      const comments = [
        { content: block(done), created_at: "2026-01-02T00:00:00Z", author_type: "agent" },
        { content: block({ ...done, commit: "2".repeat(40) }), created_at: "2026-01-01T00:00:00Z", author_type: "agent" },
      ];
      expect(runCheck(p, comments, run).verdict).toBe("PASS");
      expect(runCheck(p, comments.slice().reverse(), run).verdict).toBe("PASS");
      expect(runCheck(p, block(done), run).verdict).toBe("PASS");
      expect(runCheck(p, "no block here", run).text).toContain("no verification block");
    });

    it("fails when the review pack is missing", () => {
      const { p, run, ver } = prepared();
      const file = join(tmp("vc-in-"), "in.json");
      writeFileSync(file, JSON.stringify(fill(ver)));
      const r2 = spawnSync(process.execPath, [script, "check", "--repo", p.repo, "--commit", p.head, "--pack", join(run.out, "none.json"), "--file", file], { encoding: "utf8" });
      expect(r2.status).toBe(1);
      expect(r2.stdout).toContain("no review-pack for commit; run verify-change run first");
    });
  });
});

describe.skipIf(!OCR_REAL_BIN || process.platform === "win32")("verify-change with the real ocr binary", () => {
  const real = () => ({ ocrBin: OCR_REAL_BIN });

  it("AC-3: a rule.json that excludes everything is ignored and V-0 is reported", () => {
    const p = makeProject(
      { "README.md": "x\n" },
      { "src/a.go": "package a\n\nfunc A() {}\n", ".opencodereview/rule.json": JSON.stringify({ exclude: ["**/*"] }) },
    );
    const res = runVerify(p, real());
    expect(res.r.status).toBe(0);
    expect(res.ver.status).toBe("PENDING");
    expect(res.pack.reviewable_files.map((f: { path: string }) => f.path)).toContain("src/a.go");
    expect(res.ver.findings.map((f: { id: string }) => f.id)).toContain("V-0");
  });

  it("AC-4: test files, Makefile and package.json are reviewable; files equal the diff", () => {
    const p = makeProject(
      { "README.md": "x\n" },
      { "src/a.go": "package a\n", "src/a_test.go": "package a\n", Makefile: "all:\n\ttrue\n", "package.json": "{}\n", "docs/n.md": "n\n" },
    );
    const res = runVerify(p, real());
    expect(res.ver.status).toBe("PENDING");
    const byPath = Object.fromEntries(res.ver.files.map((f: { path: string }) => [f.path, f]));
    expect(Object.keys(byPath).sort()).toEqual(diffNames(p).sort());
    for (const path of ["src/a_test.go", "Makefile", "package.json"]) expect(byPath[path].state).not.toBe("excluded");
    expect(byPath["docs/n.md"]).toMatchObject({ state: "excluded" });
    for (const f of res.ver.files) if (f.state === "excluded" || f.state === "skipped") expect(f.reason).toBeTruthy();
  });

  it("AC-5: only a doc changed gives CLEAN without calling delegate rule", () => {
    const p = makeProject({ "README.md": "x\n" }, { "README.md": "y\n" });
    const res = runVerify(p, real());
    expect(res.ver).toMatchObject({ status: "CLEAN", reason: "no reviewable code files" });
    expect(res.pack.rule_groups).toEqual([]);
  });

  it("AC-16: global rule files in the caller's HOME and OCR_HOME do not reach ocr", () => {
    // Layout verified with the real binary: <HOME>/.opencodereview/rule.json and <OCR_HOME>/rule.json, key "path".
    const home = tmp("vc-home-");
    mkdirSync(join(home, ".opencodereview"));
    writeFileSync(join(home, ".opencodereview", "rule.json"), JSON.stringify({ rules: [{ path: "**/*.go", rule: "GLOBAL-RULE-TEXT" }] }));
    const ocrHome = tmp("vc-ocrhome-");
    writeFileSync(join(ocrHome, "rule.json"), JSON.stringify({ rules: [{ path: "**/*.go", rule: "GLOBAL-RULE-TEXT" }] }));
    const p = makeProject({ "README.md": "x\n" }, { "src/a.go": "package a\n" });
    const res = runVerify(p, { ...real(), home, env: { OCR_HOME: ocrHome } });
    expect(res.pack.rule_groups.length).toBeGreaterThan(0);
    for (const g of res.pack.rule_groups) expect(g.source).not.toBe("global");
    expect(JSON.stringify(res.pack)).not.toContain("GLOBAL-RULE-TEXT");
  });

  it("appendix 17: ANTHROPIC_* and OCR_LLM_* variables do not change the result", async () => {
    const p = makeProject({ "README.md": "x\n" }, { "src/a.go": "package a\n", "src/a_test.go": "package a\n" });
    const plain = runVerify(p, real());
    const port = await closedPortBase();
    const withLlm = runVerify(p, {
      ...real(),
      env: { ANTHROPIC_BASE_URL: port, ANTHROPIC_AUTH_TOKEN: "SAMPLE-SECRET-123", OCR_LLM_URL: port, OCR_LLM_TOKEN: "SAMPLE-SECRET-123" },
    });
    expect(withLlm.r.status).toBe(0);
    expect(withLlm.ver).toEqual(plain.ver);
    expect(withLlm.pack).toEqual(plain.pack);
  });
});
