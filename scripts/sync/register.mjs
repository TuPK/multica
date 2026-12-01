#!/usr/bin/env node
// `pnpm sync:register`: writes sync-contract checks for fork edits in this checkout that no
// check names yet, so a later upstream merge cannot drop them silently.
//   - a file that is new since the base gets an `exists` check in fork-contract.json;
//   - an existing file that gains enough substantive lines gets inline checks in fork-inline.json
//     (the same generator sync:coverage uses, but appended instead of regenerating the whole file).
// `--check` writes nothing and exits 1 when something is unregistered (use before a PR).
//
//   node scripts/sync/register.mjs [--check] [--base <ref>] [--min <added lines>]
import { execFileSync } from "node:child_process";
import { existsSync, readFileSync, writeFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { parseArgs } from "node:util";
import { fileURLToPath, pathToFileURL } from "node:url";
import { SKIP, coveredPaths, inlineChecks, uncovered } from "./coverage.mjs";
import { parseDiff } from "./surface.mjs";

const here = dirname(fileURLToPath(import.meta.url));
const WHY_NEW = "Fork-only file registered by sync:register; deleting it in a merge drops the feature. Edit this reason to name the feature.";
const WHY_INLINE = "Fork edits inside an upstream file (registered by sync:register); a failure means a merge dropped them.";

/**
 * Decides what to register. `added` lists files new since the base; `modified` maps existing
 * files to their added lines; `covered` is every path a contract or inline check already names.
 */
export function planRegistrations({ added, modified, covered, min = 15 }) {
  const contract = added
    .filter((file) => !SKIP.some((re) => re.test(file)) && !covered.has(file))
    .map((file) => ({ id: `file:${file}`, why: WHY_NEW, checks: [{ kind: "exists", path: file }] }));
  const inline = uncovered({ files: modified, covered, min })
    .map((row) => ({ id: `inline:${row.file}`, why: WHY_INLINE, checks: inlineChecks(row.file, modified.get(row.file).added) }))
    .filter((feature) => feature.checks.length);
  return { contract, inline };
}

/**
 * Appends feature entries to the `features` array of a JSON contract file without reformatting
 * the rest of the file. Refuses ids that already exist and validates the result.
 */
export function appendFeatures(text, entries) {
  if (!entries.length) return text;
  const before = JSON.parse(text).features;
  const existing = new Set(before.map((f) => f.id));
  const fresh = entries.filter((e) => !existing.has(e.id));
  if (!fresh.length) return text;
  const close = /\n( *)\]\n\}\s*$/.exec(text);
  if (!close) throw new Error("contract file does not end with a features array");
  const pad = `${close[1]}  `;
  const body = fresh.map((e) => JSON.stringify(e, null, 2).split("\n").map((line) => pad + line).join("\n")).join(",\n");
  const next = `${text.slice(0, close.index)},\n${body}${text.slice(close.index)}`;
  const parsed = JSON.parse(next).features;
  if (parsed.length !== before.length + fresh.length) throw new Error("appending features produced an unexpected count");
  return next;
}

export function main(argv) {
  const { values: v } = parseArgs({
    args: argv,
    options: { check: { type: "boolean", default: false }, base: { type: "string", default: "origin/main" }, min: { type: "string", default: "15" } },
  });
  const root = execFileSync("git", ["rev-parse", "--show-toplevel"], { encoding: "utf8" }).trim();
  const git = (...a) => execFileSync("git", a, { cwd: root, encoding: "utf8", maxBuffer: 1 << 30 });
  const added = [
    ...git("diff", "--name-only", "--no-renames", "--diff-filter=A", v.base).split("\n"),
    ...git("ls-files", "--others", "--exclude-standard").split("\n"),
  ].filter(Boolean);
  const addedSet = new Set(added);
  const modified = new Map([...parseDiff(git("diff", "-U0", "--no-renames", v.base))].filter(([file]) => !addedSet.has(file)));

  const contractPath = join(here, "fork-contract.json");
  const inlinePath = join(here, "fork-inline.json");
  const contractText = readFileSync(contractPath, "utf8");
  const inlineText = existsSync(inlinePath) ? readFileSync(inlinePath, "utf8") : null;
  const covered = coveredPaths({ features: [...JSON.parse(contractText).features, ...(inlineText ? JSON.parse(inlineText).features : [])] });
  const plan = planRegistrations({ added, modified: new Map([...modified].map(([f, d]) => [f, d])), covered, min: Number(v.min) });
  const total = plan.contract.length + plan.inline.length;

  if (!total) {
    console.log(`sync:register ok: every fork edit against ${v.base} is named by a check`);
    return 0;
  }
  for (const f of plan.contract) console.log(`unregistered new file: ${f.checks[0].path}`);
  for (const f of plan.inline) console.log(`unregistered edit: ${f.checks.map((c) => c.path).join(", ")}`);
  if (v.check) {
    console.error(`${total} fork edit(s) are not registered. Run \`pnpm sync:register\` and commit the result.`);
    return 1;
  }
  if (plan.contract.length) writeFileSync(contractPath, appendFeatures(contractText, plan.contract));
  if (plan.inline.length) {
    if (!inlineText) throw new Error("fork-inline.json is missing; run node scripts/sync/coverage.mjs --write once");
    writeFileSync(inlinePath, appendFeatures(inlineText, plan.inline));
  }
  console.log(`registered ${total} feature(s): ${plan.contract.length} file, ${plan.inline.length} inline`);
  return 0;
}

if (import.meta.url === pathToFileURL(process.argv[1] ?? "").href) process.exit(main(process.argv.slice(2)));
