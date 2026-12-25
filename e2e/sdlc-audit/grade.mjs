#!/usr/bin/env node
// node e2e/sdlc-audit/grade.mjs <run-dir>: compares the findings of a rehearsal with the seeded
// defects. <run-dir> is what rehearse.mjs wrote: rehearsal.json, the report set in report/ and the
// restored audit in .audit/, which is read when there is no report yet.
import { existsSync, readFileSync, readdirSync } from "node:fs";
import { join, resolve } from "node:path";
import { fileURLToPath } from "node:url";

const AREA = { COD: "code", DOC: "docs", TRC: "trace", TST: "test", PRF: "perf", OPS: "ops" };

// Findings the tool makes itself carry no part, only the checklist whose question they answer.
const CHECKLIST = { rtm: "trace", testcase: "test", uiux: "test", "perf-script": "perf", sizing: "ops", install: "ops", operate: "ops", sla: "ops", devproc: "ops" };

/** The area a finding belongs to: that of its criterion, or of the part that wrote it. */
export function areaOf(finding) {
  const [part] = finding.id.split("-");
  const [list, question] = (finding.criterion ?? "").split("/");
  if (part === "TOOL" && question) return CHECKLIST[list] ?? "docs";
  return AREA[list.split("-")[0]] ?? part.toLowerCase();
}

/** The last revision of each finding that still stands. */
export function standing(lines) {
  const last = new Map();
  for (const f of lines) if (!last.has(f.id) || (f.revision ?? 0) >= (last.get(f.id).revision ?? 0)) last.set(f.id, f);
  return [...last.values()].filter((f) => f.status !== "withdrawn");
}

const says = (finding, defect) =>
  JSON.stringify([finding.statement, finding.evidence ?? []]).toLowerCase().includes(JSON.stringify(defect.locate).slice(1, -1).toLowerCase());

/**
 * Pairs defects and findings: the same area, and the defect's `locate` in the finding. A finding stands
 * for one defect only, so the pairing looks for the largest set.
 */
export function grade(defects, findings, tasks = []) {
  const seeded = defects.filter((d) => d.id.startsWith("DEF-"));
  const candidates = new Map(seeded.map((d) => [d.id, findings.filter((f) => areaOf(f) === d.area && says(f, d))]));
  const owner = new Map(); // finding id -> defect id
  const place = (defect, tried) => {
    for (const f of candidates.get(defect)) {
      if (tried.has(f.id)) continue;
      tried.add(f.id);
      if (!owner.has(f.id) || place(owner.get(f.id), tried)) {
        owner.set(f.id, defect);
        return true;
      }
    }
    return false;
  };
  for (const d of seeded) place(d.id, new Set());
  const by = new Map([...owner].map(([f, d]) => [d, f]));
  const missed = seeded.filter((d) => !by.has(d.id));
  return {
    found: [...by].map(([defect, finding]) => ({ defect, finding })).sort((a, b) => a.defect.localeCompare(b.defect)),
    missed: missed.map(({ id, severity, summary }) => ({ id, severity, summary })),
    criticalMissed: missed.filter((d) => d.severity === "critical").map((d) => d.id),
    // Not wrong by itself: a person reads these and says which are true.
    unmatched: findings.filter((f) => !owner.has(f.id)).map(({ id, criterion, severity, statement }) => ({ id, criterion, severity, statement })),
    overlaps: overlaps(tasks),
  };
}

/** Pairs of tasks that used the test environment at the same time. */
export function overlaps(tasks) {
  const exclusive = tasks.filter((t) => ["web", "page", "load"].includes(t.key) && t.started && t.ended);
  return exclusive.flatMap((a, i) =>
    exclusive.slice(i + 1).filter((b) => a.started < b.ended && b.started < a.ended).map((b) => [a.key, b.key]),
  );
}

/** Every finding of the report set, the restricted ones too. */
function reported(dir) {
  if (!existsSync(dir)) return [];
  return readdirSync(dir, { recursive: true })
    .filter((f) => /(^|[/\\])ket-qua(-attt)?\.json$/.test(f))
    .flatMap((f) => JSON.parse(readFileSync(join(dir, f), "utf8")).findings ?? []);
}

export function gradeRun(dir) {
  let findings = reported(join(dir, "report"));
  if (!findings.length) {
    const audit = join(dir, ".audit");
    findings = readdirSync(audit)
      .filter((f) => /^findings-.*\.jsonl$/.test(f))
      .flatMap((f) => readFileSync(join(audit, f), "utf8").split("\n").filter(Boolean).map((l) => JSON.parse(l)));
  }
  const log = join(dir, "rehearsal.json");
  const tasks = existsSync(log) ? JSON.parse(readFileSync(log, "utf8")).tasks : [];
  const defects = JSON.parse(readFileSync(new URL("./defects.json", import.meta.url), "utf8"));
  return grade(defects, standing(findings), tasks);
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  if (!process.argv[2]) {
    console.error("usage: grade.mjs <run-dir>");
    process.exit(1);
  }
  console.log(JSON.stringify(gradeRun(resolve(process.argv[2])), null, 2));
}
