// Regulation registers (catalog/regulations/<id>): the rules a pack relies on, each row with its legal basis, its
// effective dates and the version of the register it last changed in. The build writes them to regulations.json for
// the server, which serves the rows that hold on a given day. Row codes (HKD-012) are fixed: work cites them.
import { execFileSync } from "node:child_process";
import { existsSync, readFileSync } from "node:fs";
import { join } from "node:path";
import { repoRoot } from "./paths.mjs";
import { isNonEmptyString, isObject } from "./validate-shared.mjs";

const SEMVER = /^\d+\.\d+\.\d+(?:-[0-9A-Za-z.-]+)?$/;
const DAY = /^\d{4}-\d{2}-\d{2}$/;
const ROW_ID = /^[A-Z]{2,6}-[0-9]{3}$/;
const ROW_KEY = /^[a-z][a-z0-9_]{1,63}$/;
const ROW_TOPICS = ["threshold", "rate", "deadline", "form", "invoice", "bookkeeping", "other"];
const ROW_STATUSES = ["active", "scheduled", "expired", "withdrawn"];
const VALUE_TYPES = ["money", "percent", "date", "days", "text"];
const MAINTAINER_FIELDS = ["role", "count"];
const VALUE_FIELDS = ["type", "amount", "unit"];
const TEXT_MAX = 1000;
const CHECKED_WARN_DAYS = 180;
const DAY_MS = 24 * 60 * 60 * 1000;

export const todayDay = () => new Date().toISOString().slice(0, 10);

// A calendar day written YYYY-MM-DD that exists (2026-02-30 does not).
export function isDay(value) {
  if (typeof value !== "string" || !DAY.test(value)) return false;
  const time = Date.parse(`${value}T00:00:00Z`);
  return !Number.isNaN(time) && new Date(time).toISOString().slice(0, 10) === value;
}

// Compares the major, minor and patch numbers; a pre-release tag does not decide the order here.
export function compareVersions(a, b) {
  const parts = (v) => v.split("-")[0].split(".").map(Number);
  const x = parts(a);
  const y = parts(b);
  for (let i = 0; i < 3; i++) if (x[i] !== y[i]) return x[i] - y[i];
  return 0;
}

// JSON with sorted keys, for comparing a row with its copy in the base ref.
const canonical = (value) => {
  if (Array.isArray(value)) return `[${value.map(canonical).join(",")}]`;
  if (isObject(value)) return `{${Object.keys(value).sort().map((k) => `${JSON.stringify(k)}:${canonical(value[k])}`).join(",")}}`;
  return JSON.stringify(value);
};
const withoutChangedIn = (row) => {
  const copy = { ...row };
  delete copy.changed_in;
  return copy;
};

function validateValue(value, at, err) {
  if (value === undefined) return;
  if (!isObject(value) || !VALUE_TYPES.includes(value.type)) return err(`${at}: value needs a type of ${VALUE_TYPES.join(", ")}`);
  for (const key of Object.keys(value)) if (!VALUE_FIELDS.includes(key)) err(`${at}: value.${key} is not a field of a value`);
  if (value.amount !== undefined && typeof value.amount !== "number") err(`${at}: value.amount must be a number`);
  if (value.unit !== undefined && !isNonEmptyString(value.unit)) err(`${at}: value.unit must be a non-empty string`);
}

function validateBasis(basis, at, err) {
  if (!Array.isArray(basis) || basis.length === 0) return err(`${at}: basis must list at least one source`);
  basis.forEach((item, i) => {
    if (!isObject(item) || !isNonEmptyString(item.doc) || !isNonEmptyString(item.url)) {
      err(`${at}: basis[${i}] needs a doc and a url`);
    }
    if (item?.article !== undefined && !isNonEmptyString(item.article)) err(`${at}: basis[${i}].article must be a non-empty string`);
  });
}

// One row of rows.json; problems go to err.
function validateRow(row, version, today, err, at) {
  if (!isObject(row)) return err(`${at} must be an object`);
  const name = `row ${row.id}`;
  if (!ROW_ID.test(row.id ?? "")) err(`${at}: id ${JSON.stringify(row.id)} does not match ${ROW_ID}`);
  if (!ROW_TOPICS.includes(row.topic)) err(`${at}: topic must be one of ${ROW_TOPICS.join(", ")}`);
  if (row.key !== undefined && !ROW_KEY.test(row.key)) err(`${at}: key must match ${ROW_KEY}`);
  if (!isNonEmptyString(row.text) || row.text.length > TEXT_MAX) err(`${name}: text must be 1 to ${TEXT_MAX} characters`);
  validateValue(row.value, name, err);
  validateBasis(row.basis, name, err);
  if (!isDay(row.effective_from)) err(`${name}: effective_from must be a day YYYY-MM-DD`);
  if (row.effective_to !== undefined) {
    if (!isDay(row.effective_to)) err(`${name}: effective_to must be a day YYYY-MM-DD`);
    else if (isDay(row.effective_from) && row.effective_to < row.effective_from) err(`${name}: effective_to is before effective_from`);
  }
  if (!isDay(row.checked_at)) err(`${name}: checked_at must be a day YYYY-MM-DD`);
  else if (row.checked_at > today) err(`${name}: checked_at ${row.checked_at} is after the build day ${today}`);
  if (row.supersedes !== undefined && !(Array.isArray(row.supersedes) && row.supersedes.every((code) => ROW_ID.test(code)))) {
    err(`${name}: supersedes must be an array of row codes`);
  }
  if (typeof row.changed_in !== "string" || !SEMVER.test(row.changed_in)) err(`${name}: changed_in must be a semver version`);
  else if (compareVersions(row.changed_in, version) > 0) err(`${name}: changed_in ${row.changed_in} is later than the version ${version}`);
  if (!ROW_STATUSES.includes(row.status)) err(`${name}: status must be one of ${ROW_STATUSES.join(", ")}`);
}

// Two active rows with the same topic and key must not hold on the same day.
function overlapProblems(rows, err) {
  const active = rows.filter((r) => r?.status === "active" && r.key !== undefined && isDay(r.effective_from));
  for (let i = 0; i < active.length; i++) {
    for (let j = i + 1; j < active.length; j++) {
      const a = active[i];
      const b = active[j];
      if (a.topic !== b.topic || a.key !== b.key) continue;
      const aEnd = a.effective_to ?? "9999-12-31";
      const bEnd = b.effective_to ?? "9999-12-31";
      if (a.effective_from <= bEnd && b.effective_from <= aEnd) err(`rows ${a.id} and ${b.id} are both active for ${a.topic}/${a.key} on the same days`);
    }
  }
}

// Compares the register with its copy in the base ref (`--base`): rows must not vanish, a changed rows.json needs a
// higher version, and every row that differs from the base must say it changed in this version.
function baseProblems(entry, rows, base, err) {
  const { version } = entry.manifest;
  const byId = new Map(rows.map((r) => [r?.id, r]));
  for (const old of base.rows) {
    if (!byId.has(old.id)) err(`row ${old.id} is gone since ${base.version}; keep it with status "withdrawn"`);
  }
  const rowsChanged = canonical(rows) !== canonical(base.rows);
  if (rowsChanged && compareVersions(version, base.version) <= 0) {
    err(`rows.json changed since ${base.version} but the version is still ${version}; raise the version`);
  }
  const oldById = new Map(base.rows.map((r) => [r.id, r]));
  for (const row of rows) {
    const old = oldById.get(row?.id);
    if (old && canonical(withoutChangedIn(row)) === canonical(withoutChangedIn(old))) continue;
    if (row?.changed_in !== version) err(`row ${row?.id} changed since ${base.version}; its changed_in must be ${version}`);
  }
}

export function validateRegulation(entry, problems, context) {
  const { manifest, dir, path } = entry;
  const err = (message) => problems.errors.push(`${path}: ${message}`);
  const reg = manifest.regulation;
  if (!isObject(reg)) return err("regulation block is missing");
  if (!isNonEmptyString(reg.jurisdiction)) err("regulation.jurisdiction must be a non-empty string");
  if (!isNonEmptyString(reg.domain)) err("regulation.domain must be a non-empty string");
  if (!isDay(reg.as_of)) err("regulation.as_of must be a day YYYY-MM-DD");
  if (!Array.isArray(reg.sources) || reg.sources.length === 0 || !reg.sources.every(isNonEmptyString)) err("regulation.sources must list at least one source");
  if (!Array.isArray(reg.maintainers)) err("regulation.maintainers must be an array of { role, count }");
  else {
    for (const m of reg.maintainers) {
      if (!isObject(m) || !isNonEmptyString(m.role) || !Number.isInteger(m.count) || m.count < 1) err("each maintainer needs a role and a count of at least 1");
      else for (const key of Object.keys(m)) if (!MAINTAINER_FIELDS.includes(key)) err(`maintainers may hold only role and count, not "${key}"`);
    }
  }

  const rowsPath = join(dir, "rows.json");
  if (!existsSync(rowsPath)) return err("rows.json is missing");
  let rows;
  try {
    rows = JSON.parse(readFileSync(rowsPath, "utf8"));
  } catch (e) {
    return err(`rows.json is not valid JSON (${e.message})`);
  }
  if (!Array.isArray(rows)) return err("rows.json must be an array of rows");

  const today = context.today ?? todayDay();
  rows.forEach((row, i) => validateRow(row, manifest.version, today, err, `rows.json[${i}]`));
  const seen = new Set();
  for (const row of rows) {
    if (!isObject(row) || !ROW_ID.test(row.id ?? "")) continue;
    if (seen.has(row.id)) err(`row ${row.id} is listed twice`);
    seen.add(row.id);
    if (isDay(row.checked_at) && row.checked_at <= today) {
      const age = Math.floor((Date.parse(`${today}T00:00:00Z`) - Date.parse(`${row.checked_at}T00:00:00Z`)) / DAY_MS);
      if (age > CHECKED_WARN_DAYS) problems.warnings.push(`${path}: row ${row.id} was last checked ${age} days ago; check it again`);
    }
  }
  overlapProblems(rows, err);

  const base = context.regulationBase?.get(manifest.id);
  if (base) baseProblems(entry, rows, base, err);
}

// The rows of a register, as the server reads them. Rows keep the order of rows.json.
function readRows(dir) {
  return JSON.parse(readFileSync(join(dir, "rows.json"), "utf8"));
}

export function regulationsIndex(entries) {
  const out = {};
  const registers = entries.filter((e) => e.kind === "regulation").sort((a, b) => (a.manifest.id < b.manifest.id ? -1 : 1));
  for (const entry of registers) {
    const reg = entry.manifest.regulation;
    out[entry.manifest.id] = {
      version: entry.manifest.version,
      as_of: reg.as_of,
      jurisdiction: reg.jurisdiction,
      domain: reg.domain,
      rows: readRows(entry.dir),
    };
  }
  return out;
}

// The registers each squad template needs (its `requires` of kind regulation). The server writes a row for each
// register when a squad of the template is installed.
export function squadRegulationsIndex(entries) {
  const out = {};
  const squads = entries.filter((e) => e.kind === "squad").sort((a, b) => (a.manifest.id < b.manifest.id ? -1 : 1));
  for (const entry of squads) {
    const ids = [...new Set((entry.manifest.requires ?? []).filter((r) => r.kind === "regulation").map((r) => r.id))].sort();
    if (ids.length > 0) out[entry.manifest.id] = ids;
  }
  return out;
}

// The registers' state at a git ref, for `check --base`. A register that does not exist at the ref has no entry.
export function readRegulationBase(base, ids) {
  const out = new Map();
  const show = (id, file) => {
    try {
      return execFileSync("git", ["show", `${base}:catalog/regulations/${id}/${file}`], { cwd: repoRoot, encoding: "utf8", stdio: ["ignore", "pipe", "ignore"] });
    } catch {
      return null;
    }
  };
  for (const id of ids) {
    const template = show(id, "template.json");
    const rows = show(id, "rows.json");
    if (template === null || rows === null) continue;
    out.set(id, { version: JSON.parse(template).version, rows: JSON.parse(rows) });
  }
  return out;
}
