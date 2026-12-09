#!/usr/bin/env node
// Look up what the project already decided before you block on a question.
// Usage: node find-ruling.mjs [--repo <dir>] <term> [<term>...]
// Searches docs/sdlc/rulings.md, docs/sdlc/assumptions.md, files with "adr" in their path under docs/, and
// docs/**/architecture*.md. Prints at most 20 `file:line: text` lines, the lines matching more terms first, or `none`.
// Exit 0 always, 2 on wrong usage. It informs the agent; it blocks nothing.
import { existsSync, readFileSync, readdirSync, statSync } from "node:fs";
import { join, resolve } from "node:path";
import { fileURLToPath } from "node:url";

const MAX_LINES = 20;
const MAX_BYTES = 1024 * 1024;

/** Lines matching at least one term (case-insensitive), most terms first, ties in file and line order. */
export function rankHits(lines, terms) {
  const needles = terms.map((t) => t.toLowerCase()).filter(Boolean);
  return lines
    .map((l) => {
      const text = l.text.toLowerCase();
      return { ...l, score: needles.filter((n) => text.includes(n)).length };
    })
    .filter((l) => l.score > 0)
    .sort((a, b) => b.score - a.score || (a.file < b.file ? -1 : a.file > b.file ? 1 : a.line - b.line));
}

function walk(root, rel, out = []) {
  const abs = join(root, rel);
  if (!existsSync(abs)) return out;
  for (const name of readdirSync(abs).sort()) {
    const next = `${rel}/${name}`;
    const stat = statSync(join(root, next));
    if (stat.isDirectory()) walk(root, next, out);
    else out.push(next);
  }
  return out;
}

function candidateFiles(root) {
  const fixed = ["docs/sdlc/rulings.md", "docs/sdlc/assumptions.md"];
  const docs = walk(root, "docs").filter((f) => {
    if (fixed.includes(f) || !/\.md$/i.test(f)) return false;
    return /adr/i.test(f) || /(^|\/)architecture[^/]*\.md$/i.test(f);
  });
  return [...fixed.filter((f) => existsSync(join(root, f))), ...docs];
}

function main(argv) {
  let repo = process.cwd();
  const terms = [];
  for (let i = 0; i < argv.length; i++) {
    if (argv[i] === "--repo") {
      repo = argv[++i];
      if (!repo) return usage();
    } else if (argv[i].startsWith("--")) return usage();
    else terms.push(argv[i]);
  }
  if (terms.length === 0) return usage();
  const root = resolve(repo);
  const lines = [];
  for (const file of candidateFiles(root)) {
    const abs = join(root, file);
    if (statSync(abs).size > MAX_BYTES) continue;
    readFileSync(abs, "utf8")
      .split("\n")
      .forEach((text, i) => {
        if (text.trim() !== "") lines.push({ file, line: i + 1, text: text.trim() });
      });
  }
  const hits = rankHits(lines, terms).slice(0, MAX_LINES);
  process.stdout.write(hits.length === 0 ? "none\n" : `${hits.map((h) => `${h.file}:${h.line}: ${h.text}`).join("\n")}\n`);
  return 0;
}

function usage() {
  process.stderr.write("usage: find-ruling.mjs [--repo <dir>] <term> [<term>...]\n");
  return 2;
}

if (process.argv[1] === fileURLToPath(import.meta.url)) process.exitCode = main(process.argv.slice(2));
