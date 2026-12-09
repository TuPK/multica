// Validation of catalog manifests and content (spec layers L1 to L4 and L7). No dependencies:
// the build must run in a bare Node image (Dockerfile stage) without a pnpm install.
import { existsSync, readFileSync, readdirSync, statSync } from "node:fs";
import { join, relative } from "node:path";
import { frontmatterDescription } from "../../lib/skill-bundle.mjs";
import { KIND_DIRS, skillIdOfFolder } from "./discover.mjs";
import { blocksOf, validateAgent, validateCompany } from "./build-company.mjs";
import { validateContracts } from "./build-contracts.mjs";
import { validatePack } from "./build-packs.mjs";
import { validateWorkflow } from "./build-workflows.mjs";
import { validateRegulation } from "./build-regulations.mjs";
import { catalogDir, supportedLocalesFile } from "./paths.mjs";

const SEMVER = /^\d+\.\d+\.\d+(?:-[0-9A-Za-z.-]+)?$/;
const STATUSES = ["stable", "beta", "deprecated", "hidden"];
const ID_RULES = {
  skill: /^[a-z0-9][a-z0-9._-]*(?::[a-z0-9][a-z0-9._-]*)?$/,
  pack: /^[a-z][a-z0-9-]{1,47}$/,
  default: /^[a-z][a-z0-9_]{1,47}$/,
};
// Kinds whose title and description appear in the product, so every locale must carry them.
export const KINDS_WITH_UI_TEXT = ["collection", "squad", "pack", "workflow", "regulation"];

export { isNonEmptyString, isObject } from "./validate-shared.mjs";
import { isNonEmptyString, isObject } from "./validate-shared.mjs";

// SUPPORTED_LOCALES of packages/core/i18n/types.ts, read as text so this script needs no TypeScript.
export function supportedLocales() {
  const source = readFileSync(supportedLocalesFile, "utf8");
  const block = /SUPPORTED_LOCALES: SupportedLocale\[\] = \[([^\]]*)\]/.exec(source)?.[1];
  if (!block) throw new Error(`cannot read SUPPORTED_LOCALES from ${supportedLocalesFile}`);
  return [...block.matchAll(/"([^"]+)"/g)].map((match) => match[1]);
}

export function skillFrontmatter(content) {
  const lines = content.split("\n");
  if (lines[0]?.trim() !== "---") return {};
  const end = lines.indexOf("---", 1);
  const block = lines.slice(1, end === -1 ? undefined : end);
  const nameLine = block.find((line) => line.startsWith("name:"));
  const name = nameLine?.slice("name:".length).trim().replace(/^["']|["']$/g, "");
  return { name };
}

// Each `kind:id` of the catalog, to resolve references.
const keyOf = (kind, id) => `${kind}:${id}`;

export function validateEnvelope(entry, problems) {
  const { manifest, kind, folder, path } = entry;
  const err = (message) => problems.errors.push(`${path}: ${message}`);
  if (!isObject(manifest)) return err("manifest must be a JSON object");
  if (manifest.schemaVersion !== 1) err(`schemaVersion must be 1, got ${JSON.stringify(manifest.schemaVersion)}`);
  if (manifest.kind !== kind) err(`kind must be "${kind}" (the folder it sits in), got ${JSON.stringify(manifest.kind)}`);
  const idRule = ID_RULES[kind] ?? ID_RULES.default;
  if (!isNonEmptyString(manifest.id) || !idRule.test(manifest.id)) {
    err(`id ${JSON.stringify(manifest.id)} does not match ${idRule}`);
  } else if (kind === "skill" ? skillIdOfFolder(folder) !== manifest.id : folder !== manifest.id) {
    err(`id "${manifest.id}" must equal the folder name "${folder}"${kind === "skill" ? " (a ':' is stored as '--')" : ""}`);
  }
  if (!isNonEmptyString(manifest.version) || !SEMVER.test(manifest.version)) err(`version must be semver, got ${JSON.stringify(manifest.version)}`);
  if (manifest.status !== undefined && !STATUSES.includes(manifest.status)) err(`status must be one of ${STATUSES.join(", ")}`);
  if (manifest.order !== undefined && typeof manifest.order !== "number") err("order must be a number");
  for (const field of ["tags", "contracts", "aliases"]) {
    if (manifest[field] !== undefined && !(Array.isArray(manifest[field]) && manifest[field].every(isNonEmptyString))) {
      err(`${field} must be an array of strings`);
    }
  }
  validateContracts(entry, problems);
  if (manifest.requires !== undefined) {
    const ok = Array.isArray(manifest.requires) && manifest.requires.every((item) => isObject(item) && isNonEmptyString(item.kind) && isNonEmptyString(item.id));
    if (!ok) err("requires must be an array of { kind, id }");
  }
  if (manifest.source !== undefined) {
    const source = manifest.source;
    if (!isObject(source) || !["authored", "vendored"].includes(source.type)) err('source.type must be "authored" or "vendored"');
  }
}

function listTextFiles(dir) {
  const out = [];
  const walk = (current) => {
    for (const name of readdirSync(current)) {
      const path = join(current, name);
      if (statSync(path).isDirectory()) walk(path);
      else out.push(path);
    }
  };
  walk(dir);
  return out;
}

// The secret-looking text we refuse to ship in a template. Deliberately narrow: a wide net flags the
// example tokens that vendored skills print on purpose.
const SECRET_PATTERNS = [
  [/AKIA[0-9A-Z]{16}/, "an AWS access key id"],
  [/-----BEGIN (?:RSA |EC |OPENSSH |DSA )?PRIVATE KEY-----/, "a private key"],
  [/\bsk-ant-[A-Za-z0-9_-]{20,}/, "an Anthropic API key"],
  [/\bghp_[A-Za-z0-9]{36}\b/, "a GitHub token"],
];

function validateSkill(entry, problems, context) {
  const { manifest, dir, path } = entry;
  const err = (message) => problems.errors.push(`${path}: ${message}`);
  const content = readFileSync(join(dir, "SKILL.md"), "utf8");
  const { name } = skillFrontmatter(content);
  const after = manifest.id?.includes(":") ? manifest.id.split(":").pop() : manifest.id;
  if (name !== manifest.id && name !== after) err(`SKILL.md frontmatter name ${JSON.stringify(name)} must equal the id or the part after ':'`);
  try {
    if (!frontmatterDescription(content, entry.folder)) err("SKILL.md has an empty description");
  } catch (e) {
    err(e.message);
  }
  if (!Array.isArray(manifest.sets) || manifest.sets.length === 0 || !manifest.sets.every(isNonEmptyString)) {
    err("sets must list at least one skillset");
  } else {
    for (const set of manifest.sets) {
      if (!context.ids.has(keyOf("skillset", set))) err(`sets names unknown skillset "${set}"`);
    }
    // A skill of a chunk skillset is loaded from that module alone, so it cannot also be a plain quickstart skill.
    const chunks = manifest.sets.filter((set) => context.entries.some((e) => e.kind === "skillset" && e.manifest.id === set && e.manifest.chunk === true));
    const quickstartSets = manifest.sets.filter((set) => context.entries.some((e) => e.kind === "skillset" && e.manifest.id === set && e.manifest.target === "quickstart"));
    if (chunks.length > 0 && quickstartSets.length > 1) err(`a skill of the chunk skillset "${chunks[0]}" must name no other quickstart skillset`);
  }
  if (manifest.source?.type === "vendored") {
    for (const field of ["repo", "ref", "license"]) {
      if (!isNonEmptyString(manifest.source[field])) err(`vendored source needs ${field}`);
      else if (manifest.source[field] === "TODO") err(`vendored source ${field} is still TODO`);
    }
    // Not errors, but a person should look: no pin, no licence file upstream, or a licence with limits.
    if (manifest.source.ref === "unpinned") context.unpinned.add(manifest.id);
    if (manifest.source.license === "none-detected") context.noLicense.add(manifest.source.repo);
    if (String(manifest.source.license).startsWith("LicenseRef-")) context.restricted.add(`${manifest.id} (${manifest.source.license})`);
  }
  for (const file of listTextFiles(dir)) {
    const buffer = readFileSync(file);
    if (buffer.includes(0)) {
      err(`${relative(dir, file)} looks binary; skills carry text only`);
      continue;
    }
    const text = buffer.toString("utf8");
    for (const [pattern, label] of SECRET_PATTERNS) {
      if (pattern.test(text)) err(`${relative(dir, file)} contains ${label}`);
    }
  }
}

function validateSkillset(entry, problems) {
  const { manifest, path } = entry;
  if (!["quickstart", "starter"].includes(manifest.target)) problems.errors.push(`${path}: target must be "quickstart" or "starter"`);
  if (manifest.chunk !== undefined) {
    if (typeof manifest.chunk !== "boolean") problems.errors.push(`${path}: chunk must be a boolean`);
    else if (manifest.chunk && manifest.target !== "quickstart") problems.errors.push(`${path}: a chunk skillset must have target "quickstart"`);
  }
}

// The i18n files of a template: { title, description } for every locale, nothing else, no blank value.
// A collection heading is a title alone; every other template shows a title and a description.
const I18N_KEYS = { collection: ["title"] };

export function validateI18n(entry, locales, problems) {
  const required = I18N_KEYS[entry.kind] ?? ["description", "title"];
  const dir = join(entry.dir, "i18n");
  const err = (message) => problems.errors.push(`${entry.path}: ${message}`);
  if (!existsSync(dir)) return err(`i18n/ is missing; every locale (${locales.join(", ")}) is required`);
  const present = readdirSync(dir).filter((file) => file.endsWith(".json")).map((file) => file.replace(/\.json$/, ""));
  for (const locale of locales) {
    if (!present.includes(locale)) {
      err(`i18n/${locale}.json is missing (no fallback to another language)`);
      continue;
    }
    let data;
    try {
      data = JSON.parse(readFileSync(join(dir, `${locale}.json`), "utf8"));
    } catch (e) {
      err(`i18n/${locale}.json is not valid JSON (${e.message})`);
      continue;
    }
    const keys = isObject(data) ? Object.keys(data).sort().join(",") : "";
    const want = [...required].sort().join(",");
    if (keys !== want) err(`i18n/${locale}.json must hold exactly ${required.map((k) => `"${k}"`).join(" and ")}, has: ${keys || "nothing"}`);
    else if (!required.every((key) => isNonEmptyString(data[key]))) err(`i18n/${locale}.json has an empty ${required.join(" or ")}`);
  }
  for (const locale of present) if (!locales.includes(locale)) err(`i18n/${locale}.json is not a supported locale`);
}

function validateBundle(entry, problems) {
  const bundle = entry.manifest.bundle;
  const err = (message) => problems.errors.push(`${entry.path}: ${message}`);
  if (!isObject(bundle)) return err("bundle block is missing");
  for (const field of ["marketplaces", "plugins", "skills"]) if (!Array.isArray(bundle[field])) err(`bundle.${field} must be an array`);
  if (!isObject(bundle.claude_code) || !isNonEmptyString(bundle.claude_code.npm_package)) err("bundle.claude_code.npm_package is required");
}

function validateCollection(entry, problems) {
  if (entry.manifest.for !== "squad") problems.errors.push(`${entry.path}: for must be "squad"`);
}

// A domain is a folder of templates (squads, skills, a skillset, packs) that share a README, a set of
// markets and the templates outside it that the domain's map points at (`related`). Its members name it
// with `domain`; the domain itself holds no content, so it has no translations.
const MARKET_ROLES = ["primary", "expansion"];

function validateDomain(entry, problems, context) {
  const { manifest, dir, path } = entry;
  const err = (message) => problems.errors.push(`${path}: ${message}`);
  if (!existsSync(join(dir, "README.md"))) err("README.md is missing; the domain's README is its front page");
  if (!Array.isArray(manifest.markets) || manifest.markets.length === 0) return err("markets must be a non-empty array of { id, role }");
  const ids = new Set();
  for (const market of manifest.markets) {
    if (!isObject(market) || !isNonEmptyString(market.id) || !MARKET_ROLES.includes(market.role)) {
      err(`each market needs an id and a role of ${MARKET_ROLES.join(" or ")}`);
      continue;
    }
    if (ids.has(market.id)) err(`market "${market.id}" is listed twice`);
    ids.add(market.id);
  }
  const primaries = manifest.markets.filter((m) => m?.role === "primary").length;
  if (primaries !== 1) err(`exactly one market is primary, got ${primaries}`);
  if (manifest.related !== undefined) {
    if (!Array.isArray(manifest.related)) return err("related must be an array of { kind, id, note }");
    for (const item of manifest.related) {
      if (!isObject(item) || !isNonEmptyString(item.kind) || !isNonEmptyString(item.id)) {
        err("each related item needs a kind and an id");
        continue;
      }
      if (!context.ids.has(keyOf(item.kind, item.id))) err(`related names ${item.kind} "${item.id}", which does not exist`);
    }
  }
}

// `domain` and `markets` on a member template (squad, skill, skillset, pack). The domain must exist; a
// market must be one the domain lists. A squad of a domain sits in the collection of the same id (D2).
function validateMembership(entry, problems, context) {
  const { manifest, path } = entry;
  const err = (message) => problems.errors.push(`${path}: ${message}`);
  if (manifest.domain === undefined && manifest.markets === undefined) return;
  if (manifest.domain === undefined) return err("markets needs a domain: name the domain the template belongs to");
  if (!isNonEmptyString(manifest.domain) || !context.ids.has(keyOf("domain", manifest.domain))) {
    return err(`domain "${manifest.domain}" does not exist`);
  }
  const domainMarkets = new Set(context.domains.get(manifest.domain)?.markets?.map((m) => m.id) ?? []);
  if (manifest.markets !== undefined) {
    if (!Array.isArray(manifest.markets) || !manifest.markets.every(isNonEmptyString)) return err("markets must be an array of market ids");
    for (const market of manifest.markets) {
      if (!domainMarkets.has(market)) err(`market "${market}" is not a market of domain "${manifest.domain}"`);
    }
  }
  if (entry.kind === "squad" && manifest.collection !== manifest.domain) {
    err(`a squad of domain "${manifest.domain}" must sit in collection "${manifest.domain}", not "${manifest.collection}"`);
  }
}

// The skills a squad names by hand (`extra`, `leader`, `byRole`) must be quickstart skills that exist, and
// byRole may only name the squad's own roles. Without this a wrong name shows up only when the quickstart runs.
function validateSquadSkillNames(skills, roleKeys, context, err) {
  const quickstartSets = new Set(context.entries.filter((e) => e.kind === "skillset" && e.manifest.target === "quickstart").map((e) => e.manifest.id));
  const quickstartSkills = new Set(
    context.entries.filter((e) => e.kind === "skill" && (e.manifest.sets ?? []).some((set) => quickstartSets.has(set))).map((e) => e.manifest.id),
  );
  const check = (where, names) => {
    for (const name of names) if (!quickstartSkills.has(name)) err(`${where} names "${name}", which is not a skill of a quickstart skillset`);
  };
  for (const field of ["extra", "leader"]) {
    if (skills[field] === undefined) continue;
    if (!Array.isArray(skills[field]) || !skills[field].every(isNonEmptyString)) err(`squad.skills.${field} must be an array of skill ids`);
    else check(`squad.skills.${field}`, skills[field]);
  }
  if (skills.byRole === undefined) return;
  if (!isObject(skills.byRole)) return err("squad.skills.byRole must be an object of role key to skill ids");
  for (const [role, names] of Object.entries(skills.byRole)) {
    if (!roleKeys.has(role)) err(`squad.skills.byRole names role "${role}", which is not a role of this squad`);
    if (!Array.isArray(names) || !names.every(isNonEmptyString)) err(`squad.skills.byRole.${role} must be an array of skill ids`);
    else check(`squad.skills.byRole.${role}`, names);
  }
}

// `includes`: the squads a set installs with this one (E9). One level: an included squad has none of its own,
// and every one is in the same domain, so a set never reaches into another domain.
function validateIncludes(entry, context, err) {
  const { manifest } = entry;
  if (!Array.isArray(manifest.includes) || !manifest.includes.every(isNonEmptyString)) return err("includes must be an array of squad ids");
  if (manifest.includes.length > 0 && manifest.domain === undefined) err("includes needs a domain: a set holds the squads of one domain");
  if (new Set(manifest.includes).size !== manifest.includes.length) err("includes lists a squad twice");
  for (const id of manifest.includes) {
    if (id === manifest.id) {
      err("includes names the squad itself");
      continue;
    }
    const target = context.entries.find((e) => e.kind === "squad" && e.manifest?.id === id);
    if (!target) err(`includes names squad "${id}", which does not exist`);
    else if (target.manifest.domain !== manifest.domain) err(`includes "${id}", which is not in domain "${manifest.domain}"`);
    else if (target.manifest.includes !== undefined) err(`includes "${id}", which includes squads of its own; a set is one level deep`);
  }
}

// The criteria a squad template gives an issue it receives (durable spec 2.5). A criterion
// names the role whose work it judges; the kinds are the outcome check kinds.
const OUTCOME_CHECK_KINDS = ["manual", "agent_judgment", "command", "artifact", "metric"];

function validateOutcomeCriteria(criteria, roleKeys, err) {
  if (!Array.isArray(criteria)) return err("squad.outcomeCriteria must be an array");
  criteria.forEach((c, i) => {
    if (!isObject(c)) return err(`squad.outcomeCriteria[${i}] must be an object`);
    if (!roleKeys.has(c.role)) err(`squad.outcomeCriteria[${i}].role "${c.role}" is not one of the squad's roles`);
    if (!isNonEmptyString(c.text) || c.text.length > 500) err(`squad.outcomeCriteria[${i}].text must be 1 to 500 characters`);
    if (!OUTCOME_CHECK_KINDS.includes(c.check_kind)) err(`squad.outcomeCriteria[${i}].check_kind must be one of ${OUTCOME_CHECK_KINDS.join(", ")}`);
    if (c.check_spec !== undefined && !isObject(c.check_spec)) err(`squad.outcomeCriteria[${i}].check_spec must be an object`);
  });
}

// The credential kinds a member can declare (profession packs, spec 7.1). Kept in step with the service's kinds in Go.
export const CREDENTIAL_KINDS = ["tax_agent", "accountant", "teacher", "real_estate_broker", "lawyer", "other"];

// True when a flow moves its request into the done group. A sign-off squad's flow never does: the signer completes the work.
export function flowReachesDone(flow) {
  return (flow?.steps ?? []).some((step) => step.statusKey === "done" || step.status?.key === "done" || step.status?.category === "done" || (step.transitions ?? []).some((tr) => tr?.to === "done"));
}

// A squad whose finished work needs a credentialed member (profession packs, spec 7.2).
function validateSignoff(signoff, manifest, context, err) {
  if (!isObject(signoff) || !CREDENTIAL_KINDS.includes(signoff.credential)) return err(`squad.signoff.credential must be one of ${CREDENTIAL_KINDS.join(", ")}`);
  const flow = context.entries.find((e) => e.kind === "workflow" && e.manifest?.id === `flow_${manifest.id}`);
  if (flow && flowReachesDone(flow.manifest.flow)) err(`squad.signoff: ${flow.manifest.id} moves work to done; a sign-off squad's flow stops in review`);
}

function validateSquad(entry, problems, context) {
  const { manifest, path } = entry;
  const err = (message) => problems.errors.push(`${path}: ${message}`);
  if (!context.ids.has(keyOf("collection", manifest.collection))) err(`collection "${manifest.collection}" does not exist`);
  if (manifest.expertReview !== undefined && typeof manifest.expertReview !== "boolean") err("expertReview must be a boolean");
  const squad = manifest.squad;
  if (!isObject(squad)) return err("squad block is missing");
  for (const field of ["name", "description"]) if (!isNonEmptyString(squad[field])) err(`squad.${field} must be a non-empty string`);
  if (squad.floorName !== null && !isNonEmptyString(squad.floorName)) err("squad.floorName must be a string or null");
  if (squad.workflow !== null) {
    const target = context.entries.find((e) => e.kind === "workflow" && e.manifest?.id === squad.workflow);
    if (!target || target.manifest.workflow === undefined) err(`squad.workflow "${squad.workflow}" is not an executable workflow in the catalog`);
  }
  if (squad.operatingReview !== undefined && typeof squad.operatingReview !== "boolean") err("squad.operatingReview must be a boolean");
  if (!Array.isArray(squad.routines)) err("squad.routines must be an array");
  if (squad.signoff !== undefined) validateSignoff(squad.signoff, manifest, context, err);
  if (!isObject(squad.charter)) err("squad.charter must be an object");
  const kitviet = manifest.adapter?.type === "kitviet";
  if (manifest.adapter !== undefined && !kitviet) err('adapter.type must be "kitviet"');
  if (!Array.isArray(squad.roles) || squad.roles.length === 0) return err("squad.roles must list at least one role");
  const keys = new Set();
  for (const role of squad.roles) {
    if (!isObject(role) || !isNonEmptyString(role.key)) { err("every role needs a key"); continue; }
    if (keys.has(role.key)) err(`role ${role.key} is listed twice`);
    keys.add(role.key);
    const needed = kitviet ? ["description", "role"] : ["agentTemplate", "name", "description", "role"];
    for (const field of needed) if (!isNonEmptyString(role[field])) err(`role ${role.key}: ${field} must be a non-empty string`);
    if (kitviet) for (const field of ["agentTemplate", "name"]) if (role[field] !== undefined) err(`role ${role.key}: ${field} comes from the Kit Viet pack, not the manifest`);
    // A role used by several squads (the SDLC squads share theirs) must be defined the same way everywhere.
    const seen = context.roleDefinitions.get(role.key);
    if (seen && JSON.stringify(seen.role) !== JSON.stringify(role)) err(`role ${role.key} is defined differently in ${seen.path}`);
    else if (!seen) context.roleDefinitions.set(role.key, { role, path });
  }
  if (!keys.has(squad.leader)) err(`squad.leader "${squad.leader}" is not one of its roles`);
  if (squad.outcomeCriteria !== undefined) validateOutcomeCriteria(squad.outcomeCriteria, keys, err);
  if (squad.outcomeVerification !== undefined && squad.outcomeVerification !== "workflow_qa") err('squad.outcomeVerification must be "workflow_qa"');
  if (kitviet) {
    if (squad.skills !== undefined) err("squad.skills comes from the Kit Viet pack for a Kit Viet squad");
  } else {
    const skills = squad.skills;
    if (!isObject(skills) || !Array.isArray(skills.sets)) err("squad.skills.sets must be an array of skillset ids");
    else for (const set of skills.sets) if (!context.ids.has(keyOf("skillset", set))) err(`squad.skills names unknown skillset "${set}"`);
    if (isObject(skills)) validateSquadSkillNames(skills, keys, context, err);
    if (!existsSync(join(entry.dir, "instructions.md"))) err("instructions.md is missing");
  }
  if (manifest.includes !== undefined) validateIncludes(entry, context, err);
  if (kitviet && existsSync(join(entry.dir, "instructions.md"))) err("a Kit Viet squad's instructions come from the pack; remove instructions.md");
  const rolesDir = join(entry.dir, "roles");
  if (existsSync(rolesDir)) {
    if (kitviet) err("a Kit Viet squad's role instructions come from the pack; remove roles/");
    for (const file of readdirSync(rolesDir)) {
      const key = file.replace(/\.md$/, "");
      if (!file.endsWith(".md") || !keys.has(key)) { err(`roles/${file} is not the instructions of one of the squad's roles`); continue; }
      if (readFileSync(join(rolesDir, file), "utf8").trim() === "") err(`roles/${file} is empty`);
      const first = context.roleInstructionFiles.get(key);
      if (first && first !== path) err(`role ${key} has instructions in ${first} too; keep them in one squad`);
      else context.roleInstructionFiles.set(key, path);
    }
  }
}

// A job card is a form of the simple interface (spec non-tech-experience 6.5): the fields a person fills in, the
// squad that takes the issue, the workflow switches it asks for, and the title and body of the issue. Its text
// is by locale, so a field's label and default sit in i18n/<locale>.json next to the issue templates.
const PROFESSIONS = ["teacher", "real_estate", "household_tax"];
const FIELD_TYPES = ["text", "textarea"];
const JOB_TEXT_KEYS = ["description", "fields", "issueBody", "issueTitle", "title"];
const PLACEHOLDER = /\{\{([^{}]*)\}\}/g;

// The switches must exist in the squad's flow with an allowed value; without a flow there is nothing to check.
function validateJobSwitches(switches, squadId, context, err) {
  const flow = context.entries.find((e) => e.kind === "workflow" && e.manifest?.id === `flow_${squadId}`)?.manifest?.flow;
  for (const [key, value] of Object.entries(switches)) {
    if (!/^[a-z][a-z0-9_]{0,31}$/.test(key)) err(`switch "${key}" must look like a workflow switch key`);
    if (typeof value !== "string" && typeof value !== "boolean") err(`switch "${key}" must be a string or a boolean`);
  }
  const declared = flow?.config?.switches;
  if (!Array.isArray(declared)) return;
  for (const [key, value] of Object.entries(switches)) {
    const def = declared.find((d) => d.key === key);
    if (!def) err(`switch "${key}" is not a switch of flow_${squadId}`);
    else if (def.type === "bool" && typeof value !== "boolean") err(`switch ${key}=${value} must be a boolean`);
    else if (def.type === "enum" && !(def.values ?? []).includes(value)) err(`switch ${key}=${value} is not one of: ${(def.values ?? []).join(", ")}`);
  }
}

function validateJobText(entry, locale, data, fieldKeys, switches, err) {
  const at = `i18n/${locale}.json`;
  const keys = isObject(data) ? Object.keys(data).sort().join(",") : "";
  if (keys !== JOB_TEXT_KEYS.join(",")) return err(`${at} must hold exactly ${JOB_TEXT_KEYS.map((k) => `"${k}"`).join(", ")}, has: ${keys || "nothing"}`);
  for (const key of ["title", "description", "issueTitle", "issueBody"]) if (!isNonEmptyString(data[key])) err(`${at} has an empty ${key}`);
  if (!isObject(data.fields)) return err(`${at}: fields must be an object of field key to { label, default }`);
  for (const key of Object.keys(data.fields)) if (!fieldKeys.has(key)) err(`${at}: "${key}" is not a field of this job`);
  for (const field of entry.manifest.fields.filter(isObject)) {
    const text = data.fields[field.key];
    if (!isObject(text) || !isNonEmptyString(text.label)) err(`${at}: field "${field.key}" needs a label`);
    else if (text.default !== undefined && !isNonEmptyString(text.default)) err(`${at}: field "${field.key}" has an empty default`);
    else if (field.assumption === true && text.default === undefined) err(`${at}: field "${field.key}" is an assumption and needs a default`);
  }
  const used = new Set();
  for (const part of ["issueTitle", "issueBody"]) {
    if (typeof data[part] !== "string") continue;
    for (const [, key] of data[part].matchAll(PLACEHOLDER)) {
      used.add(key);
      if (!fieldKeys.has(key)) err(`${at}: ${part} uses {{${key}}}, which is not a field of this job`);
    }
  }
  for (const key of fieldKeys) if (!used.has(key)) err(`${at}: field "${key}" is not used in issueTitle or issueBody`);
  // The lead reads the switch values from the issue, in any language.
  for (const [key, value] of Object.entries(switches)) {
    if (typeof data.issueBody === "string" && !data.issueBody.includes(`${key}=${value}`)) err(`${at}: issueBody must state ${key}=${value}`);
  }
}

function validateJob(entry, problems, context) {
  const { manifest, dir, path } = entry;
  const err = (message) => problems.errors.push(`${path}: ${message}`);
  if (!PROFESSIONS.includes(manifest.profession)) err(`profession must be one of ${PROFESSIONS.join(", ")}`);
  const squadExists = isNonEmptyString(manifest.squad) && context.entries.some((e) => e.kind === "squad" && e.manifest?.id === manifest.squad);
  if (!squadExists) err(`squad "${manifest.squad}" does not exist`);
  const switches = manifest.switches ?? {};
  if (!isObject(switches)) err("switches must be an object of switch key to a string or a boolean");
  else validateJobSwitches(switches, manifest.squad, context, err);
  if (!Array.isArray(manifest.fields) || manifest.fields.length === 0) return err("fields must be a non-empty array of { key, type, required, assumption }");
  const keys = new Set();
  manifest.fields.forEach((field, i) => {
    if (!isObject(field)) return err(`fields[${i}] must be an object`);
    if (!isNonEmptyString(field.key) || !/^[a-z][a-z0-9_]{0,31}$/.test(field.key)) err(`fields[${i}].key must look like a lowercase identifier`);
    else if (keys.has(field.key)) err(`field "${field.key}" is listed twice`);
    else keys.add(field.key);
    if (!FIELD_TYPES.includes(field.type)) err(`fields[${i}].type must be text or textarea`);
    for (const flag of ["required", "assumption"]) if (typeof field[flag] !== "boolean") err(`fields[${i}].${flag} must be a boolean`);
  });
  const i18n = join(dir, "i18n");
  if (!existsSync(i18n)) return err(`i18n/ is missing; every locale (${context.locales.join(", ")}) is required`);
  const present = readdirSync(i18n).filter((file) => file.endsWith(".json")).map((file) => file.replace(/\.json$/, ""));
  for (const locale of context.locales) {
    if (!present.includes(locale)) {
      err(`i18n/${locale}.json is missing (no fallback to another language)`);
      continue;
    }
    let data;
    try {
      data = JSON.parse(readFileSync(join(i18n, `${locale}.json`), "utf8"));
    } catch (e) {
      err(`i18n/${locale}.json is not valid JSON (${e.message})`);
      continue;
    }
    validateJobText(entry, locale, data, keys, isObject(switches) ? switches : {}, err);
  }
  for (const locale of present) if (!context.locales.includes(locale)) err(`i18n/${locale}.json is not a supported locale`);
}

// The validators of the other kinds register themselves here as the catalog grows.
export const kindValidators = { skill: validateSkill, skillset: validateSkillset, collection: validateCollection, squad: validateSquad, agent: validateAgent, company: validateCompany, bundle: validateBundle, workflow: validateWorkflow, pack: validatePack, domain: validateDomain, job: validateJob, regulation: validateRegulation };
const MEMBER_KINDS = ["squad", "skill", "skillset", "pack"];

export function validateCatalog({ entries, discoverErrors = [], config, root = catalogDir, regulationBase, today }) {
  const problems = { errors: [...discoverErrors], warnings: [] };
  const locales = supportedLocales();
  if (JSON.stringify(config.locales) !== JSON.stringify(locales)) {
    problems.errors.push(`registry.config.json locales ${JSON.stringify(config.locales)} must equal SUPPORTED_LOCALES ${JSON.stringify(locales)}`);
  }

  const ids = new Set();
  for (const entry of entries) {
    validateEnvelope(entry, problems);
    const key = keyOf(entry.kind, entry.manifest?.id);
    if (ids.has(key)) problems.errors.push(`${entry.path}: duplicate ${entry.kind} id "${entry.manifest?.id}"`);
    ids.add(key);
  }
  const removed = new Set(config.removed ?? []);
  for (const entry of entries) {
    if (removed.has(keyOf(entry.kind, entry.manifest?.id))) problems.errors.push(`${entry.path}: id was removed (registry.config.json) and cannot be reused`);
  }

  const domains = new Map(entries.filter((e) => e.kind === "domain").map((e) => [e.manifest?.id, e.manifest]));
  const context = { ids, entries, config, locales, domains, regulationBase, today, unpinned: new Set(), noLicense: new Set(), restricted: new Set(), roleDefinitions: new Map(), roleInstructionFiles: new Map(), flowSquads: new Map(), blocks: blocksOf(root) };
  for (const entry of entries) {
    for (const required of entry.manifest?.requires ?? []) {
      if (!ids.has(keyOf(required.kind, required.id))) problems.errors.push(`${entry.path}: requires unknown ${required.kind} "${required.id}"`);
    }
    kindValidators[entry.kind]?.(entry, problems, context);
    if (MEMBER_KINDS.includes(entry.kind)) validateMembership(entry, problems, context);
    if (KINDS_WITH_UI_TEXT.includes(entry.kind) && !(entry.kind === "workflow" && entry.manifest?.ui === false)) {
      validateI18n(entry, locales, problems);
    }
  }

  // Skills that no skillset claims, and skillsets that no skill claims.
  const used = new Set(entries.filter((e) => e.kind === "skill").flatMap((e) => e.manifest.sets ?? []));
  for (const entry of entries.filter((e) => e.kind === "skillset")) {
    if (!used.has(entry.manifest.id)) problems.warnings.push(`${entry.path}: no skill belongs to this skillset`);
  }
  if (context.unpinned.size > 0) problems.warnings.push(`${context.unpinned.size} vendored skills name no commit or version (ref "unpinned"): ${[...context.unpinned].slice(0, 4).join(", ")}...`);
  if (context.noLicense.size > 0) problems.warnings.push(`upstream repos with no licence file (check before shipping): ${[...context.noLicense].join(", ")}`);
  if (context.restricted.size > 0) problems.warnings.push(`vendored skills under a licence with limits: ${[...context.restricted].join(", ")}`);
  return { ...problems, context };
}

export { catalogDir };
