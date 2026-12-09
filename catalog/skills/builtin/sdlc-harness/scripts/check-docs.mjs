#!/usr/bin/env node
// Finds terms that an ADR retired but that still appear in documents or source. Plain Node, no dependencies.
//
//   node check-docs.mjs [--repo <dir>]
//
// docs/sdlc/retired-terms.md holds one line per term:
//   - `Realtime Presence` — retired by ADR-0008
//
// Prints { hits: [{ file, line, term, by, what, why, fix }] } on stdout. Exit 1 when there is a hit, 0 when there is none
// or when the repository has no retired-terms file, 2 on a usage error. Matching ignores case.
// Skipped: the retired-terms file, ADR folders and files under docs/, dot folders (.git, .next, ...), generated and vendored
// folders, files over 1 MB, and files that are not text of a known kind.

import { existsSync, readFileSync, readdirSync, statSync } from "node:fs";
import { join, resolve } from "node:path";
import { fileURLToPath } from "node:url";

const RETIRED_PATH = "docs/sdlc/retired-terms.md";
const SKIP_DIRS = new Set(["node_modules", "dist", "build", "out", "coverage", "target", "vendor", "__pycache__"]);
const TEXT_EXT = /\.(md|mdx|ts|tsx|js|jsx|mjs|cjs|go|css|json|html)$/i;
const MAX_BYTES = 1024 * 1024;
const WHY = "A document that still uses a term an ADR retired sends the next agent to something that no longer exists.";

/** Lines of the form: - `term` — retired by ADR-0008 */
export function parseRetiredTerms(text) {
  const terms = [];
  for (const line of text.split("\n")) {
    const m = /^\s*[-*]\s+`([^`]+)`\s*(?:[—–-]+\s*)?retired by\s+(\S+?)[.,;]?\s*$/i.exec(line);
    if (m) terms.push({ term: m[1].trim(), by: m[2] });
  }
  return terms;
}

const isAdrPath = (rel) => rel.startsWith("docs/") && (rel.split("/").slice(1, -1).some((d) => /^adrs?\b/i.test(d)) || /^adr[-_]?\d/i.test(rel.split("/").pop()));

function* walk(root, rel = "") {
  for (const entry of readdirSync(join(root, rel), { withFileTypes: true }).sort((a, b) => (a.name < b.name ? -1 : 1))) {
    const child = rel === "" ? entry.name : `${rel}/${entry.name}`;
    if (entry.isDirectory()) {
      if (!entry.name.startsWith(".") && !SKIP_DIRS.has(entry.name)) yield* walk(root, child);
    } else if (entry.isFile() && TEXT_EXT.test(entry.name)) yield child;
  }
}

export function checkDocs(root) {
  const listFile = join(root, RETIRED_PATH);
  if (!existsSync(listFile)) return [];
  const terms = parseRetiredTerms(readFileSync(listFile, "utf8")).map((t) => ({ ...t, needle: t.term.toLowerCase() }));
  const hits = [];
  if (terms.length === 0) return hits;
  for (const rel of walk(root)) {
    if (rel === RETIRED_PATH || isAdrPath(rel)) continue;
    const abs = join(root, rel);
    if (statSync(abs).size > MAX_BYTES) continue;
    readFileSync(abs, "utf8")
      .split("\n")
      .forEach((text, i) => {
        const lower = text.toLowerCase();
        for (const t of terms) {
          if (!lower.includes(t.needle)) continue;
          hits.push({
            file: rel,
            line: i + 1,
            term: t.term,
            by: t.by,
            what: `${rel}:${i + 1} uses "${t.term}", which ${t.by} retired`,
            why: WHY,
            fix: `Rewrite the line to match ${t.by}, or delete it. If the term is valid again, remove it from ${RETIRED_PATH}.`,
          });
        }
      });
  }
  return hits;
}

function main() {
  let root = process.cwd();
  const argv = process.argv.slice(2);
  for (let i = 0; i < argv.length; i++) {
    if (argv[i] === "--repo" && argv[i + 1]) root = resolve(argv[++i]);
    else {
      process.stderr.write(`check-docs: unknown or incomplete argument: ${argv[i]}\nusage: check-docs.mjs [--repo <dir>]\n`);
      process.exit(2);
    }
  }
  const hits = checkDocs(root);
  process.stdout.write(`${JSON.stringify({ hits }, null, 2)}\n`);
  if (hits.length > 0) process.stderr.write(`check-docs: ${hits.length} use(s) of a retired term\n`);
  process.exit(hits.length > 0 ? 1 : 0);
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) main();
