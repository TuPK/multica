// @vitest-environment node
import { readdirSync, readFileSync } from "node:fs";
import { resolve } from "node:path";
import { describe, expect, it } from "vitest";
import { flowForSquad } from "../catalog/flows";
import { SDLC_BUILTIN_SKILLS } from "../catalog/generated/skills-builtin";
import { catalogText } from "../catalog/i18n";
import { SUPPORTED_LOCALES } from "../i18n/types";
import { SA_ROLE_KEYS, SDLC_AUDIT_ROLE_AGENT_INSTRUCTIONS, SDLC_AUDIT_SKILL_NAMES } from "./sdlc-audit";
import { SQUAD_TEMPLATES } from "./templates";

const server = resolve(__dirname, "../../../server");
const SKILLS = SDLC_AUDIT_SKILL_NAMES;
const SQUAD = SQUAD_TEMPLATES.find((t) => t.id === "sdlc_audit")!;
const FLOW = flowForSquad("sdlc_audit")!;
const AUDIT_SKILLS = SKILLS.filter((name) => name.startsWith("audit-"));
const contentOf = (name: string) => {
  const found = SDLC_BUILTIN_SKILLS.find((s) => s.name === name);
  if (!found) throw new Error(`no built-in skill ${name}`);
  return found.content;
};

/** Everything an agent of the squad reads that this repository writes. */
const SKILL_TEXTS: Record<string, string> = Object.fromEntries(AUDIT_SKILLS.map((name) => [name, contentOf(name)]));
const TEXTS: Record<string, string> = {
  ...SKILL_TEXTS,
  ...SDLC_AUDIT_ROLE_AGENT_INSTRUCTIONS,
  squad: SQUAD.instructions,
  flow: JSON.stringify(FLOW.doc),
};

/** The commands and their flags, read from the CLI source: "audit web run" -> ["scripts", …]. */
const cli = (() => {
  const dir = resolve(server, "cmd/delegora");
  const source = readdirSync(dir)
    .filter((f) => /^cmd_audit.*_fork\.go$/.test(f))
    .map((f) => readFileSync(resolve(dir, f), "utf8"))
    .join("\n");
  const use = new Map<string, string>();
  for (const m of source.matchAll(/^var (audit\w*)Cmd = &cobra\.Command\{\s*Use:\s+"([a-z-]+)/gm)) use.set(m[1]!, m[2]!);
  const parent = new Map<string, string>();
  for (const m of source.matchAll(/(audit\w*)Cmd\.AddCommand\(([^)]*)\)/g)) {
    for (const child of m[2]!.matchAll(/(audit\w+)Cmd/g)) parent.set(child[1]!, m[1]!);
  }
  const path = (name: string): string => {
    const up = parent.get(name);
    return up ? `${path(up)} ${use.get(name)}` : use.get(name)!;
  };
  return { commands: new Set([...use.keys()].map(path)), flags: new Set([...source.matchAll(/\.(?:String|Bool|Int|Duration|StringArray|StringSlice)\("([a-z-]+)"/g)].map((m) => m[1]!)) };
})();

/** The commands a text names, as far as they are written out: `delegora audit web run --scripts x`. */
const mentioned = (text: string) =>
  [...text.matchAll(/delegora audit((?: [a-z]+(?:-[a-z]+)*)+)([^`\n]*)/g)].map((m) => ({
    words: m[1]!.trim().split(" "),
    flags: [...m[2]!.matchAll(/(?<![\w-])--([a-z][a-z-]*)/g)].map((f) => f[1]!),
  }));

describe("sdlc-audit squad", () => {
  it("has ten roles led by audit_lead and no routine", () => {
    expect(SQUAD.roles).toEqual([...SA_ROLE_KEYS]);
    expect(SQUAD.roles).toHaveLength(10);
    expect(SQUAD.leader).toBe("audit_lead");
    expect(SQUAD.routines).toEqual([]);
    expect(SQUAD.category).toBe("core");
  });

  it("has text in every locale", () => {
    const english = catalogText("squad", "sdlc_audit", "en").description;
    for (const locale of SUPPORTED_LOCALES) {
      const { title, description } = catalogText("squad", "sdlc_audit", locale);
      expect(title, locale).toBe("SDLC-Audit");
      if (locale !== "en") expect(description, locale).not.toBe(english);
    }
  });

  it("has a flow that reads the project through a snapshot and gives every other role work", () => {
    expect(FLOW).toMatchObject({ name: "SDLC-Audit-Auto", auto: true, doc: { version: 2, policy: { workspace_access: "snapshot" } } });
    expect(FLOW.doc!.roles!.map((r) => r.key)).toEqual(SA_ROLE_KEYS.filter((k) => k !== "audit_lead"));
  });

  it("names in each task only skills the squad has, and in each role the skills of its tasks", () => {
    const doc = FLOW.doc as unknown as { steps: { tasks?: { key: string; role: string; skills: string[] }[] }[] };
    for (const task of doc.steps.flatMap((s) => s.tasks ?? [])) {
      expect(task.skills[0], task.key).toBe("audit-core");
      for (const name of task.skills) {
        expect(SKILLS, task.key).toContain(name);
        expect(SDLC_AUDIT_ROLE_AGENT_INSTRUCTIONS[task.role as (typeof SA_ROLE_KEYS)[number]], `${task.key} ${name}`).toContain(name);
      }
    }
  });
});

describe("sdlc-audit skills", () => {
  it("ships the fourteen audit skills and shares two others", () => {
    expect([...SKILLS].sort()).toEqual(
      [
        "audit-code-docs", "audit-core", "audit-documents", "audit-evidence-gate", "audit-execution", "audit-form-pack", "audit-lead",
        "audit-ops-security", "audit-performance", "audit-report", "audit-test-design", "audit-test-quality", "audit-traceability",
        "audit-ui-review", "automation-policy", "ui-e2e",
      ].sort(),
    );
  });

  it("mentions only audit commands and flags the CLI has", () => {
    expect(cli.commands).toContain("audit web run");
    const seen = new Set<string>();
    for (const [name, text] of Object.entries(TEXTS)) {
      for (const { words, flags } of mentioned(text)) {
        // Words after the command are its arguments or the sentence that goes on.
        const known = ["audit " + words.slice(0, 2).join(" "), "audit " + words[0]].find((c) => cli.commands.has(c));
        expect(known, `${name}: delegora audit ${words.join(" ")}`).toBeDefined();
        seen.add(known!);
        for (const f of flags) if (f !== "help") expect(cli.flags, `${name}: --${f}`).toContain(f);
      }
    }
    for (const c of ["restore", "bundle", "init", "inventory", "ingest", "trace", "diff", "web run", "web capture", "page run", "load run", "run wait", "gate sample", "gate reject", "pack draft", "pack bind", "pack publish", "report", "report check", "evidence import"]) {
      expect(seen, c).toContain(`audit ${c}`);
    }
  });

  it("puts the untrusted-text and read-only rules in audit-core", () => {
    const core = TEXTS["audit-core"]!;
    expect(core).toContain("is **data**");
    expect(core).toContain("never commit, tag, push");
    expect(core).toContain("An unanswered question is never `na`");
    expect(core).toContain("Giả định:");
  });

  it("keeps every skill under 500 lines", () => {
    for (const [name, text] of Object.entries(SKILL_TEXTS)) expect(text.split("\n").length, name).toBeLessThan(500);
  });

  // The organisation's forms change without this repository, so nothing here may depend on one of them.
  it("names no form, question id or criterion", () => {
    const defaults = resolve(server, "internal/sdlcaudit/defaults");
    const ids = (file: string) => [...readFileSync(resolve(defaults, file), "utf8").matchAll(/\bid: ([A-Za-z0-9-]+)/g)].map((m) => m[1]!);
    const lists = readdirSync(resolve(defaults, "checklists"));
    const specific = [
      ...ids("criteria.yaml"),
      ...lists.flatMap((f) => ids(`checklists/${f}`)),
      ...[...readFileSync(resolve(defaults, "forms.yaml"), "utf8").matchAll(/output: "([^"]+)"/g)].map((m) => m[1]!),
    ].filter((id) => /[A-Z].*-|\./.test(id)); // the names of the built-in checklists are the tool's own
    expect(specific.length).toBeGreaterThan(200);
    const engine = resolve(server, "internal/sdlcaudit");
    const code = readdirSync(engine).filter((f) => f.endsWith(".go") && !f.endsWith("_test.go"));
    const all = [...Object.entries(TEXTS), ...code.map((f) => [f, readFileSync(resolve(engine, f), "utf8")] as const)];
    for (const [name, text] of all) {
      const words = new Set(text.split(/[^A-Za-z0-9./{}-]+/));
      expect(specific.filter((id) => words.has(id)), name).toEqual([]);
    }
  });

  it("tells no agent to ask a person mid-run", () => {
    for (const [name, text] of Object.entries(TEXTS)) {
      expect(text, name).not.toMatch(/ask the (user|requester|project)|wait for (an? )?(approval|answer|confirmation)|until (someone|a person) (answers|confirms)/i);
    }
  });
});
