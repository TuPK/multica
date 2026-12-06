#!/usr/bin/env node
import { execFileSync } from "node:child_process";
import { createHash } from "node:crypto";
import { existsSync, mkdirSync, mkdtempSync, readFileSync, writeFileSync } from "node:fs";
import { chmod, mkdir, readFile, rename, rm, writeFile } from "node:fs/promises";
import { homedir, tmpdir } from "node:os";
import { dirname, extname, join, resolve } from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";

const PLATFORM_KEYS = {
  "linux-x64": "linux-amd64",
  "linux-arm64": "linux-arm64",
  "darwin-x64": "darwin-amd64",
  "darwin-arm64": "darwin-arm64",
  "win32-x64": "windows-amd64",
};

const notRun = (reason) => ({ ok: false, status: "NOT_RUN", class: "tooling", reason });
const sha256 = (buf) => createHash("sha256").update(buf).digest("hex");

function versionMatches(file, version) {
  try {
    const out = execFileSync(file, ["--version"], { timeout: 10_000, encoding: "utf8" });
    return (out.split("\n")[0] ?? "").includes(`open-code-review ${version} `);
  } catch {
    return false;
  }
}

async function readIfExists(file) {
  try {
    return await readFile(file);
  } catch {
    return null;
  }
}

export async function ensureOcrBinary({ pin, home, platform, arch, releaseBase } = {}) {
  try {
    pin ??= JSON.parse(await readFile(join(dirname(fileURLToPath(import.meta.url)), "ocr-pin.json"), "utf8"));
    const key = PLATFORM_KEYS[`${platform ?? process.platform}-${arch ?? process.arch}`];
    const entry = key && pin.platforms?.[key];
    if (!entry) return notRun(`unsupported platform ${platform ?? process.platform}-${arch ?? process.arch}`);

    const target = join(home ?? homedir(), ".delegora", "tools", "ocr", pin.version, entry.asset);
    const part = `${target}.part`;

    const cached = await readIfExists(target);
    if (cached) {
      if (sha256(cached) === entry.sha256 && versionMatches(target, pin.version)) {
        return { ok: true, path: target, downloaded: false };
      }
      await rm(target, { force: true });
    }

    await mkdir(dirname(target), { recursive: true });
    try {
      const res = await fetch(`${releaseBase ?? pin.releaseBase}/${entry.asset}`, { signal: AbortSignal.timeout(300_000) });
      if (!res.ok) throw new Error(`download failed: HTTP ${res.status}`);
      await writeFile(part, Buffer.from(await res.arrayBuffer()));
    } catch (err) {
      await rm(part, { force: true });
      return notRun(`download failed: ${err?.message ?? err}`);
    }

    // Verify the checksum before the file can be executed or chmod-ed.
    if (sha256(await readFile(part)) !== entry.sha256) {
      await rm(part, { force: true });
      return notRun("checksum mismatch");
    }
    // The .part name keeps a partial download from ever being mistaken for a cached binary.
    await rename(part, target);
    if (process.platform !== "win32") await chmod(target, 0o755);
    if (!versionMatches(target, pin.version)) {
      await rm(target, { force: true });
      return notRun(`downloaded binary does not report open-code-review ${pin.version}`);
    }
    return { ok: true, path: target, downloaded: true };
  } catch (err) {
    return notRun(String(err?.message ?? err));
  }
}

// ---------------------------------------------------------------------------
// CLI: run | check | ensure
// ---------------------------------------------------------------------------

const USAGE = `usage:
  verify-change.mjs [ensure]
  verify-change.mjs run   --repo <dir> --commit <rev> --criteria <file> [--base <rev>] [--ocr <bin>] [--out <dir>]
  verify-change.mjs check --repo <dir> --commit <rev> [--pack <file>] [--file <file>]`;

const RUN_FLAGS = { required: ["repo", "commit", "criteria"], optional: ["base", "ocr", "out"] };
const CHECK_FLAGS = { required: ["repo", "commit"], optional: ["pack", "file"] };

// Rules from the branch under review are removed; these are appended to the base rule so that
// tests and build definitions are reviewable (spec 3.9, AC-4).
const INCLUDE_PATTERNS = [
  "**/*_test.*", "**/*.test.*", "**/*.spec.*", "**/__tests__/**", "**/tests/**",
  "**/Makefile", "**/package.json", ".github/workflows/**",
];
const OCR_CALL_TIMEOUT_MS = 120_000; // GIẢ ĐỊNH: per-call timeout; the spec says "tổng 2 phút" without defining it.
const CRITERIA_MAX = 8000;
const NON_CODE_EXTENSIONS = new Set([".md", ".txt", ".rst"]);
const NON_CODE_REASONS = new Set(["secret_exclude", "binary"]);

class Usage extends Error {}
class NotRun extends Error {}

function parseFlags(argv, { required, optional }) {
  const allowed = new Set([...required, ...optional]);
  const flags = {};
  for (let i = 0; i < argv.length; i += 2) {
    const key = argv[i];
    if (!key?.startsWith("--") || !allowed.has(key.slice(2))) throw new Usage(`unknown flag: ${key}`);
    if (argv[i + 1] === undefined) throw new Usage(`missing value for ${key}`);
    flags[key.slice(2)] = argv[i + 1];
  }
  for (const key of required) if (!flags[key]) throw new Usage(`missing required flag --${key}`);
  return flags;
}

const git = (repo, args, opts = {}) =>
  execFileSync("git", ["-C", repo, ...args], {
    encoding: "utf8",
    maxBuffer: 256 * 1024 * 1024,
    timeout: OCR_CALL_TIMEOUT_MS,
    stdio: ["ignore", "pipe", "pipe"],
    ...opts,
    env: { ...process.env, GIT_TERMINAL_PROMPT: "0", ...opts.env },
  });

function resolveCommit(repo, rev) {
  // A leading "-" would be read as an option by git.
  if (rev.startsWith("-")) return null;
  try {
    return git(repo, ["rev-parse", "--verify", "--quiet", `${rev}^{commit}`]).trim() || null;
  } catch {
    return null;
  }
}

const diffNamesOf = (repo, base, commit) =>
  git(repo, ["-c", "core.quotepath=false", "diff", "--name-only", "--no-renames", `${base}..${commit}`]).split("\n").filter(Boolean);

const writeJson = (file, value) => writeFileSync(file, `${JSON.stringify(value, null, 2)}\n`);

function readPin() {
  return JSON.parse(readFileSync(join(dirname(fileURLToPath(import.meta.url)), "ocr-pin.json"), "utf8"));
}

function sanitizeCriteria(raw) {
  // GIẢ ĐỊNH: the spec says "làm sạch" without defining it; drop control characters except \n and \t, cap the length.
  const clean = raw.replace(/[\u0000-\u0008\u000B-\u001F\u007F]/g, "");
  return { text: clean.slice(0, CRITERIA_MAX), truncated: clean.length > CRITERIA_MAX };
}

function readReviewer() {
  const id = process.env.DELEGORA_AGENT_ID;
  if (!id) return null;
  try {
    const out = execFileSync("delegora", ["agent", "get", id, "--output", "json"], {
      timeout: 30_000,
      env: process.env,
      encoding: "utf8",
      stdio: ["ignore", "pipe", "ignore"],
    });
    const json = JSON.parse(out);
    return { runtimeId: json.runtime_id || null, model: json.model || null, thinkingLevel: json.thinking_level || null };
  } catch {
    return null;
  }
}

function runOcr(bin, args, cwd, env, label) {
  let out;
  try {
    out = execFileSync(bin, args, { cwd, env, encoding: "utf8", timeout: OCR_CALL_TIMEOUT_MS, maxBuffer: 256 * 1024 * 1024, stdio: ["ignore", "pipe", "pipe"] });
  } catch (err) {
    throw new NotRun(`tooling: ocr delegate ${label} failed (${err?.status ?? err?.code ?? "error"})`);
  }
  let json;
  try {
    json = JSON.parse(out);
  } catch {
    throw new NotRun(`tooling: ocr delegate ${label} returned invalid JSON`);
  }
  if (json?.schema_version !== "1") throw new NotRun(`tooling: ocr delegate ${label} schema_version is not "1"`);
  return json;
}

function isCodeFile(entry) {
  return !NON_CODE_REASONS.has(entry.exclude_reason) && !NON_CODE_EXTENSIONS.has(extname(entry.path).toLowerCase());
}

async function runCommand(argv) {
  const flags = parseFlags(argv, RUN_FLAGS);
  const repo = resolve(flags.repo);
  const sha = resolveCommit(repo, flags.commit);
  if (!sha) throw new Usage(`cannot resolve --commit ${flags.commit}`);
  const baseArg = flags.base ? resolveCommit(repo, flags.base) : null;
  if (flags.base && !baseArg) throw new Usage(`cannot resolve --base ${flags.base}`);
  const criteria = sanitizeCriteria(readFileSync(flags.criteria, "utf8"));
  const pin = readPin();
  const outDir = flags.out ? resolve(flags.out) : join(homedir(), ".delegora", "verify", sha);

  const state = {
    status: "NOT_RUN", reason: "", base: baseArg, ruleConfigSha256: null,
    files: [], findings: [], reviewable: [], excluded: [], groups: [],
  };
  const created = [];
  const mk = (prefix) => {
    const dir = mkdtempSync(join(tmpdir(), prefix));
    created.push(dir);
    return dir;
  };

  try {
    try {
      let ocrBin;
      if (flags.ocr) {
        if (!versionMatches(flags.ocr, pin.version)) throw new NotRun(`tooling: ${flags.ocr} does not report open-code-review ${pin.version}`);
        ocrBin = flags.ocr;
      } else {
        const ensured = await ensureOcrBinary();
        if (!ensured.ok) throw new NotRun(`tooling: ${ensured.reason}`);
        ocrBin = ensured.path;
      }

      const work = mk("delegora-verify-");
      const clone = join(work, "repo");
      git(repo, ["clone", "--local", "--no-checkout", repo, clone]);
      try {
        const url = git(repo, ["remote", "get-url", "origin"]).trim();
        if (url) git(clone, ["remote", "set-url", "origin", url]);
      } catch {
        // No origin remote: the clone keeps the project path as origin.
      }
      try {
        git(clone, ["fetch", "origin"]);
      } catch {
        // Best effort; the project's own refs are already in the clone.
      }

      let base = baseArg;
      if (!base) {
        try {
          base = git(clone, ["merge-base", "origin/main", sha]).trim();
        } catch {
          // GIẢ ĐỊNH: a missing base is a clear failure, not a silent fallback to another base.
          throw new NotRun("tooling: base not resolvable, pass --base");
        }
      }
      state.base = base;
      try {
        git(clone, ["checkout", "--detach", sha]);
      } catch {
        throw new NotRun("tooling: cannot check out commit in the clone");
      }

      // The rule under review must not configure its own review: use the base's rule only.
      await rm(join(clone, ".opencodereview"), { recursive: true, force: true });
      let baseRule = {};
      let baseHasRule = true;
      try {
        git(clone, ["cat-file", "-e", `${base}:.opencodereview/rule.json`]);
      } catch {
        baseHasRule = false;
      }
      if (baseHasRule) {
        try {
          baseRule = JSON.parse(git(clone, ["show", `${base}:.opencodereview/rule.json`]));
          if (!baseRule || typeof baseRule !== "object" || Array.isArray(baseRule)) throw new Error("not an object");
        } catch {
          throw new NotRun("tooling: base rule.json is not valid JSON");
        }
      }
      const ruleBytes = Buffer.from(`${JSON.stringify({ ...baseRule, include: [...(baseRule.include ?? []), ...INCLUDE_PATTERNS] }, null, 2)}\n`);
      mkdirSync(join(clone, ".opencodereview"), { recursive: true });
      writeFileSync(join(clone, ".opencodereview", "rule.json"), ruleBytes);
      state.ruleConfigSha256 = sha256(ruleBytes);

      const names = diffNamesOf(repo, base, sha);
      const changedCheck = names.find((n) => n.startsWith(".opencodereview/"));
      if (changedCheck) {
        state.findings.push({
          id: "V-0",
          path: changedCheck,
          // GIẢ ĐỊNH: lines 0,0 are exempt from the hunk check; a deleted file has no new-side hunk.
          startLine: 0,
          endLine: 0,
          severity: "high",
          category: "maintainability",
          summary: "Diff changes .opencodereview/ (a check definition); needs an Architect ruling",
          existingCode: "",
          state: "open",
          preExisting: false,
          evidence: "",
          ownerRole: "architect",
        });
      }

      // Only these variables reach ocr; LLM variables are ignored by delegate mode and are not passed on.
      const env = { PATH: process.env.PATH, HOME: mk("delegora-verify-home-"), OCR_HOME: mk("delegora-verify-ocr-") };
      const preview = runOcr(ocrBin, ["delegate", "preview", "--format", "json", "--from", base, "--to", sha], clone, env, "preview");
      if (!Array.isArray(preview.reviewable_files) || !Array.isArray(preview.excluded_files)) {
        throw new NotRun("tooling: ocr delegate preview returned no file lists");
      }
      state.reviewable = preview.reviewable_files;
      state.excluded = preview.excluded_files;

      const byReviewable = new Set(state.reviewable.map((f) => f.path));
      const byExcluded = new Map(state.excluded.map((f) => [f.path, f]));
      state.files = names.map((path) =>
        byReviewable.has(path)
          ? { path, state: "pending" }
          : byExcluded.has(path)
            ? { path, state: "excluded", reason: byExcluded.get(path).exclude_reason }
            : { path, state: "excluded", reason: "not reported by ocr preview" },
      );

      if (preview.reviewable_count === 0 && names.length > 0 && state.excluded.some(isCodeFile)) {
        throw new NotRun("tooling: no reviewable code files reported by ocr, but code files changed");
      }
      if (names.length === 0) {
        state.status = "CLEAN";
        state.reason = "no changes in range";
      } else if (preview.reviewable_count === 0) {
        state.status = "CLEAN";
        state.reason = "no reviewable code files";
      } else {
        // `delegate rule` requires at least one path, so it only runs when something is reviewable.
        const rules = runOcr(
          ocrBin,
          ["delegate", "rule", "--format", "json", "--from", base, "--to", sha, ...state.reviewable.map((f) => f.path)],
          clone, env, "rule",
        );
        state.groups = Array.isArray(rules.groups) ? rules.groups : [];
        state.status = "PENDING";
      }
    } catch (err) {
      if (!(err instanceof NotRun)) throw err;
      state.status = "NOT_RUN";
      state.reason = err.message;
    }

    const verification = {
      schema: 1,
      commit: sha,
      base: state.base,
      status: state.status,
      ...(state.status === "NOT_RUN" || state.status === "CLEAN" ? { reason: state.reason } : {}),
      engine: { name: "open-code-review", version: pin.version.replace(/^v/, ""), mode: "delegate", ruleConfigSha256: state.ruleConfigSha256 },
      reviewer: readReviewer(),
      files: state.files,
      findings: state.findings,
    };
    const reviewPack = {
      schema: 1,
      commit: sha,
      base: state.base,
      criteria,
      reviewable_files: state.reviewable,
      excluded_files: state.excluded,
      rule_groups: state.groups,
      diff_commands: state.reviewable.map((f) => `git -C ${repo} --no-pager diff --no-ext-diff --no-textconv --no-color ${state.base}..${sha} -- ${f.path}`),
      show_commands: state.reviewable.map((f) => `git -C ${repo} show ${sha}:${f.path}`),
    };
    mkdirSync(outDir, { recursive: true });
    const verificationPath = join(outDir, "verification.json");
    const packPath = join(outDir, "review-pack.json");
    writeJson(verificationPath, verification);
    writeJson(packPath, reviewPack);
    console.log(`verification: ${verificationPath}`);
    console.log(`review-pack: ${packPath}`);
    console.log(`status=${state.status} reviewable=${state.reviewable.length} excluded=${state.excluded.length}`);
  } finally {
    for (const dir of created) await rm(dir, { recursive: true, force: true });
  }
}

// ---------------------------------------------------------------------------
// check
// ---------------------------------------------------------------------------

const STATUSES = new Set(["CLEAN", "FINDINGS", "INCOMPLETE", "NOT_RUN", "PENDING"]);
const FILE_STATES = new Set(["pending", "reviewed", "skipped", "excluded"]);
const SEVERITIES = new Set(["critical", "high", "medium", "low"]);
const CATEGORIES = new Set(["bug", "security", "performance", "maintainability", "test", "style", "documentation", "other"]);
const FINDING_STATES = new Set(["open", "false-positive", "accepted-risk", "waived"]);
const isObject = (v) => v !== null && typeof v === "object" && !Array.isArray(v);
const nonEmpty = (v) => typeof v === "string" && v.trim() !== "";

function blocksOf(text, createdAt) {
  const out = [];
  for (const m of text.matchAll(/```verification[^\n]*\n([\s\S]*?)```/g)) {
    try {
      out.push({ obj: JSON.parse(m[1]), createdAt });
    } catch {
      out.push({ obj: null, createdAt });
    }
  }
  return out;
}

function candidatesOf(input) {
  let parsed;
  try {
    parsed = JSON.parse(input);
  } catch {
    return blocksOf(input);
  }
  const out = [];
  const add = (el) => {
    if (isObject(el) && typeof el.content === "string") out.push(...blocksOf(el.content, el.created_at));
    else if (isObject(el) && "schema" in el) out.push({ obj: el });
  };
  if (Array.isArray(parsed)) parsed.forEach(add);
  else add(parsed);
  return out;
}

// GIẢ ĐỊNH: the spec leaves the choice open; the newest created_at wins, else the last block in input order.
function pickCandidate(cands) {
  let best = null;
  for (const c of cands) {
    const t = Date.parse(c.createdAt ?? "");
    if (Number.isNaN(t)) continue;
    if (!best || t >= best.t) best = { c, t };
  }
  return best ? best.c : cands[cands.length - 1];
}

function newSideRanges(repo, base, commit, path) {
  const out = git(repo, ["-c", "core.quotepath=false", "diff", "-U0", "--no-renames", `${base}..${commit}`, "--", path]);
  const ranges = [];
  for (const m of out.matchAll(/^@@ -\d+(?:,\d+)? \+(\d+)(?:,(\d+))? @@/gm)) {
    const start = Number(m[1]);
    const len = m[2] === undefined ? 1 : Number(m[2]);
    if (len > 0) ranges.push([start, start + len - 1]);
  }
  return ranges;
}

function evaluate({ repo, commit, pack, record }) {
  const fails = [];
  const incompletes = [];
  const done = (status) => ({ status, fails, incompletes });
  const v = record;

  if (!isObject(v)) {
    fails.push("verification block is not a JSON object");
    return done("UNKNOWN");
  }
  const schemaErrors = [];
  if (v.schema !== 1) schemaErrors.push("schema must be 1");
  if (!SHA40.test(v.commit ?? "") || v.commit !== commit) schemaErrors.push("commit does not match the checked commit");
  if (!SHA40.test(v.base ?? "") || v.base !== pack.base) schemaErrors.push("base does not match the review pack");
  if (!STATUSES.has(v.status)) schemaErrors.push("status is not a known value");
  if (v.engine?.name !== "open-code-review") schemaErrors.push("engine.name must be open-code-review");
  if (!Array.isArray(v.files)) schemaErrors.push("files must be an array");
  if (!Array.isArray(v.findings)) schemaErrors.push("findings must be an array");
  // reviewer is for reference only: its shape is checked, its values never drive a decision.
  if (v.reviewer !== null && !isObject(v.reviewer)) schemaErrors.push("reviewer must be an object or null");
  if (schemaErrors.length) {
    for (const e of schemaErrors) fails.push(`schema: ${e}`);
    return done(STATUSES.has(v.status) ? v.status : "UNKNOWN");
  }
  if (v.status === "PENDING") {
    fails.push("PENDING: reviewer did not fill the record");
    return done("PENDING");
  }
  if (v.status === "NOT_RUN") {
    fails.push(`NOT_RUN: ${v.reason ?? ""}`);
    return done("NOT_RUN");
  }

  const names = diffNamesOf(repo, v.base, commit);
  const nameSet = new Set(names);
  const reviewable = new Set((pack.reviewable_files ?? []).map((f) => f.path));
  const seen = new Map();
  for (const f of v.files) {
    if (!isObject(f) || typeof f.path !== "string") {
      fails.push("files entry without a path");
      continue;
    }
    if (seen.has(f.path)) fails.push(`duplicate files entry: ${f.path}`);
    seen.set(f.path, f);
  }
  for (const name of names) if (!seen.has(name)) incompletes.push(`file missing from files: ${name}`);
  for (const path of reviewable) {
    const f = seen.get(path);
    if (!f) {
      if (!nameSet.has(path)) incompletes.push(`file missing from files: ${path}`);
      else if (!incompletes.includes(`file missing from files: ${path}`)) incompletes.push(`file missing from files: ${path}`);
    } else if (!["pending", "reviewed", "skipped"].includes(f.state)) {
      incompletes.push(`reviewable file has state ${f.state}: ${path}`);
    }
  }
  for (const [path, f] of seen) {
    if (!nameSet.has(path)) fails.push(`file not in diff: ${path}`);
    if (!FILE_STATES.has(f.state)) {
      fails.push(`invalid file state for ${path}: ${f.state}`);
      continue;
    }
    if (f.state === "pending") fails.push(`file still pending: ${path}`);
    if ((f.state === "skipped" || f.state === "excluded") && !nonEmpty(f.reason)) incompletes.push(`reason required: ${path}`);
    // GIẢ ĐỊNH: a state that contradicts the review pack is INCOMPLETE, not FAIL.
    if ((f.state === "reviewed" || f.state === "skipped") && !reviewable.has(path)) incompletes.push(`${f.state} file is not reviewable in the review pack: ${path}`);
    if (f.state === "excluded" && reviewable.has(path)) incompletes.push(`excluded file is reviewable in the review pack: ${path}`);
  }

  const ranges = new Map();
  for (const f of v.findings) {
    const id = isObject(f) && typeof f.id === "string" ? f.id : "?";
    const problems = [];
    if (!isObject(f)) problems.push("not an object");
    else {
      if (typeof f.id !== "string") problems.push("id must be a string");
      if (typeof f.path !== "string") problems.push("path must be a string");
      if (!Number.isInteger(f.startLine) || !Number.isInteger(f.endLine)) problems.push("startLine and endLine must be integers");
      else if (f.startLine > f.endLine) problems.push("startLine is after endLine");
      if (!SEVERITIES.has(f.severity)) problems.push("unknown severity");
      if (!CATEGORIES.has(f.category)) problems.push("unknown category");
      if (!FINDING_STATES.has(f.state)) problems.push("unknown state");
      if ("preExisting" in f && typeof f.preExisting !== "boolean") problems.push("preExisting must be a boolean");
    }
    if (problems.length) {
      fails.push(`invalid finding ${id}: ${problems.join(", ")}`);
      continue;
    }
    if (f.id !== "V-0") {
      if (!nameSet.has(f.path)) fails.push(`finding ${id} path is not in the diff: ${f.path}`);
      else {
        if (!ranges.has(f.path)) ranges.set(f.path, newSideRanges(repo, v.base, commit, f.path));
        if (!ranges.get(f.path).some(([a, b]) => f.startLine >= a && f.endLine <= b)) fails.push(`finding ${id} outside new-side hunk`);
      }
    }
    if ((f.severity === "critical" || f.severity === "high") && f.state === "open" && f.preExisting !== true) fails.push(`open blocking finding ${id}`);
    if (f.state === "false-positive" && !(typeof f.evidence === "string" && /^\S+:\d+/.test(f.evidence))) fails.push(`false-positive ${id} needs evidence file:line`);
    if ((f.state === "accepted-risk" || f.state === "waived") && !(typeof f.ownerWaiver === "string" && /^O-\d+$/.test(f.ownerWaiver))) {
      fails.push(`${f.state} ${id} needs ownerWaiver O-<n>`);
    }
  }
  if (names.some((n) => n.startsWith(".opencodereview/"))) {
    const v0 = v.findings.find((f) => isObject(f) && f.id === "V-0" && f.severity === "high" && f.ownerRole === "architect" && typeof f.path === "string" && f.path.startsWith(".opencodereview/"));
    if (!v0) fails.push("V-0 required: diff changes .opencodereview/");
    else if (v0.state === "false-positive") fails.push("V-0 cannot be closed as false-positive");
  }

  const blocking = v.findings.some((f) => isObject(f) && (f.severity === "critical" || f.severity === "high"));
  return done(incompletes.length ? "INCOMPLETE" : blocking ? "FINDINGS" : "CLEAN");
}

function checkCommand(argv) {
  const flags = parseFlags(argv, CHECK_FLAGS);
  const repo = resolve(flags.repo);
  const commit = resolveCommit(repo, flags.commit);
  if (!commit) throw new Usage(`cannot resolve --commit ${flags.commit}`);
  const report = (verdict, status, reasons) => {
    console.log([verdict, `status: ${status}`, ...reasons.map((r) => `reason: ${r}`)].join("\n"));
    return verdict === "PASS" ? 0 : 1;
  };

  // GIẢ ĐỊNH: check takes no preview input, so the reviewable list comes from the review pack written by run.
  const packPath = flags.pack ? resolve(flags.pack) : join(homedir(), ".delegora", "verify", commit, "review-pack.json");
  let pack = null;
  try {
    pack = JSON.parse(readFileSync(packPath, "utf8"));
  } catch {
    // Reported below.
  }
  if (!isObject(pack) || pack.commit !== commit || !SHA40.test(pack.base ?? "")) {
    return report("FAIL", "UNKNOWN", ["no review-pack for commit; run verify-change run first"]);
  }

  const input = readFileSync(flags.file ?? 0, "utf8");
  const candidates = candidatesOf(input);
  if (!candidates.length) return report("FAIL", "UNKNOWN", ["no verification block"]);
  const chosen = pickCandidate(candidates);
  if (chosen.obj === null) return report("FAIL", "UNKNOWN", ["verification block is not valid JSON"]);

  const { status, fails, incompletes } = evaluate({ repo, commit, pack, record: chosen.obj });
  // GIẢ ĐỊNH: INCOMPLETE reasons also make check FAIL (spec 6.4: Reviewer and QA may not pass an INCOMPLETE record).
  const reasons = [...fails, ...incompletes];
  return report(reasons.length ? "FAIL" : "PASS", status, reasons);
}

const SHA40 = /^[0-9a-f]{40}$/;

async function main(argv) {
  const [command = "ensure", ...rest] = argv;
  try {
    if (command === "ensure" && rest.length === 0) console.log(JSON.stringify(await ensureOcrBinary()));
    else if (command === "run") await runCommand(rest);
    else if (command === "check") process.exitCode = checkCommand(rest);
    else throw new Usage(`unknown command: ${command}`);
  } catch (err) {
    if (err instanceof Usage) {
      console.error(`${err.message}\n${USAGE}`);
      process.exitCode = 2;
    } else {
      console.error(`verify-change: ${err?.message ?? err}`);
      process.exitCode = 1;
    }
  }
}

if (import.meta.url === pathToFileURL(process.argv[1] ?? "").href) {
  await main(process.argv.slice(2));
}
