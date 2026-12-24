// @vitest-environment node
import { readdirSync, readFileSync } from "node:fs";
import { resolve } from "node:path";
import { fileURLToPath } from "node:url";
import { describe, expect, it } from "vitest";
import { SDLC_BUILTIN_SKILLS } from "../catalog/generated/skills-builtin";
import { SDLC_AUTO_WORKFLOW, SQUAD_TEMPLATES } from "./templates";

// The bundle the quickstart imports is generated at build time (pnpm catalog:build) from the SKILL.md
// folders under catalog/skills/builtin. These tests check the generated bundle against the folders.
const skillsDir = fileURLToPath(new URL("../../../catalog/skills/builtin", import.meta.url));

const ROLE_SKILLS = [
  "sdlc-delivery-core",
  "sdlc-squad-lead",
  "sdlc-product-analysis",
  "sdlc-architecture",
  "sdlc-ux-design",
  "sdlc-development",
  "sdlc-bug-fix",
  "sdlc-code-review",
  "sdlc-qa-verification",
  "sdlc-security-review",
  "sdlc-devops-release",
  "sdlc-harness",
];

// The planning squad's procedure skills (planning-skills.test.ts owns their content).
const PLANNING_ROLE_SKILLS = [
  "planning-delivery-core",
  "planning-squad-lead",
  "planning-research",
  "planning-product",
  "planning-ux",
  "planning-architecture",
  "planning-readiness",
];

// Every file under a skill folder except SKILL.md, at any depth, as the generator reads it.
function skillFiles(dir: string, prefix = ""): string[] {
  return readdirSync(resolve(dir, prefix), { withFileTypes: true }).flatMap((entry) => {
    const rel = prefix ? `${prefix}/${entry.name}` : entry.name;
    if (entry.isDirectory()) return skillFiles(dir, rel);
    // The catalog's own manifest and translations are not part of an installed skill.
    return rel === "SKILL.md" || rel === "template.json" || rel.startsWith("i18n/") ? [] : [rel];
  });
}

describe("built-in SDLC skills", () => {
  it("ships one skill per SDLC role plus the shared core, and the planning role skills", () => {
    const names = SDLC_BUILTIN_SKILLS.map((s) => s.name);
    expect(names).toEqual(expect.arrayContaining([...ROLE_SKILLS, ...PLANNING_ROLE_SKILLS]));
    expect(new Set(names).size).toBe(names.length);
  });

  it("carries every skill folder, unchanged, as the generated bundle", () => {
    const folders = readdirSync(skillsDir, { withFileTypes: true })
      .filter((entry) => entry.isDirectory())
      .map((entry) => entry.name)
      .sort();
    expect(SDLC_BUILTIN_SKILLS.map((s) => s.name)).toEqual(folders.map((f) => f.replaceAll("--", ":")));

    for (const skill of SDLC_BUILTIN_SKILLS) {
      const dir = resolve(skillsDir, skill.name.replaceAll(":", "--"));
      expect(skill.content, skill.name).toBe(readFileSync(resolve(dir, "SKILL.md"), "utf8"));
      const files = skillFiles(dir)
        .sort()
        .map((file) => ({ path: file, content: readFileSync(resolve(dir, file), "utf8") }));
      expect(skill.files, skill.name).toEqual(files);
    }
  });

  it("has frontmatter whose name matches its folder and whose description says when to use it", () => {
    for (const skill of SDLC_BUILTIN_SKILLS) {
      // A plugin-qualified name (`superpowers:brainstorming`) keeps its short name in the frontmatter.
      const shortName = skill.name.split(":").pop();
      expect(skill.content, skill.name).toMatch(new RegExp(`^---\nname: ${shortName}\n`));
      expect(skill.description, skill.name).not.toBe("");
      if (ROLE_SKILLS.includes(skill.name)) expect(skill.description, skill.name).toMatch(/^Use (when|on) /);
    }
  });

  it("makes every role skill load the shared core first", () => {
    for (const skill of SDLC_BUILTIN_SKILLS.filter((s) => ROLE_SKILLS.includes(s.name))) {
      if (skill.name === "sdlc-delivery-core") continue;
      expect(skill.content, skill.name).toContain("sdlc-delivery-core");
    }
  });

  it("gives the squad lead the route playbook and the report templates", () => {
    const lead = SDLC_BUILTIN_SKILLS.find((s) => s.name === "sdlc-squad-lead")!;
    expect(lead.files.map((f) => f.path).sort()).toEqual(["reference.md", "team-playbook.md"]);
    expect(lead.content).toContain("reference.md");
    expect(lead.content).toContain("delegora issue queue <issue> --after <issue>");
    expect(lead.files[0]!.content).toContain("Plan A: BMAD epics exist");
  });

  it("makes the lead turn a request into queued issues and leave the request alone", () => {
    const lead = SDLC_BUILTIN_SKILLS.find((s) => s.name === "sdlc-squad-lead")!.content;
    expect(lead).toContain("## Your whole job: turn the request into issues");
    expect(lead).toContain("Never change its assignee");
    expect(lead).toContain("Plan A and maintenance close\nas done");
    expect(lead).toContain("--start-status");
    expect(lead).toContain("delegora issue queue <issue> --after <issue>");
    for (const status of ["analysis", "design", "architecture", "plan_review", "todo", "qa", "security_review", "release_prep"]) {
      expect(lead, status).toContain("`" + status + "`");
    }
    expect(lead).toContain("--until-issue-state ended");
    expect(lead).toContain("Folder mode `in_place`: one issue at a time, always");
    expect(lead).toContain("resource_ref.execution_mode");
  });

  it("queues a Developer issue at in_progress, the status the SDLC Auto workflow hands to the developer, never at todo", () => {
    const lead = SDLC_BUILTIN_SKILLS.find((s) => s.name === "sdlc-squad-lead")!;
    const skill = lead.content;
    const reference = lead.files.find((f) => f.path === "reference.md")!.content;
    const squadRole = readFileSync(
      fileURLToPath(new URL("../../../catalog/squads/sdlc_greenfield/roles/lead.md", import.meta.url)),
      "utf8",
    );
    expect(skill).toContain("| Developer | an epic or a story | `in_progress` |");
    expect(skill).not.toContain("| Developer | an epic or a story | `todo` |");
    expect(reference).toContain("--start-status in_progress");
    expect(reference).not.toContain("--start-status todo");
    expect(squadRole).toContain("--start-status in_progress");
    expect(squadRole).not.toContain("--start-status todo");
    const developerStep = SDLC_AUTO_WORKFLOW.steps.find((s) => "key" in s.status && s.status.key === "in_progress");
    expect(developerStep?.handler).toBe("developer");
  });

  it("keeps the unattended rules in the shared core, so no role waits for approval", () => {
    const core = SDLC_BUILTIN_SKILLS.find((s) => s.name === "sdlc-delivery-core")!;
    expect(core.content).toContain("Do not wait for an approval");
    expect(core.content).toContain("Stop only for what cannot be undone");
    expect(core.content).toContain("Report format");
  });

  it("keeps the rules that stop a role from doing another role's work", () => {
    const get = (name: string) => SDLC_BUILTIN_SKILLS.find((s) => s.name === name)!.content;
    expect(get("sdlc-squad-lead")).toContain("You never build");
    expect(get("sdlc-development")).toContain("Close an epic yourself");
    expect(get("sdlc-code-review")).toContain("you do not fix");
    expect(get("sdlc-qa-verification")).toContain("Edit product code");
    expect(get("sdlc-security-review")).toContain("You advise and gate; you do not build");
    expect(get("sdlc-devops-release")).toContain("Deploy the published image by its digest");
  });

  it("lets an owner decision replace a specialist finding, and keeps controls within the agent's permissions", () => {
    const get = (name: string) => SDLC_BUILTIN_SKILLS.find((s) => s.name === name)!.content;
    expect(get("sdlc-delivery-core")).toContain("## Owner decisions");
    expect(get("sdlc-delivery-core")).toContain("Owner waiver O-<n>");
    expect(get("sdlc-delivery-core")).toContain("## Proportion");
    expect(get("sdlc-squad-lead")).toContain("is applied, not argued");
    expect(get("sdlc-squad-lead")).toContain("must be doable with the");
    expect(get("sdlc-squad-lead")).toContain("a refused filing is not a reason to stop");
    expect(get("sdlc-security-review")).toContain("## Context and severity");
    expect(get("sdlc-security-review")).toContain("**Required**");
  });

  it("keeps the autonomy rules: evidence ladder, release conditions, park and proceed, one request", () => {
    const get = (name: string) => SDLC_BUILTIN_SKILLS.find((s) => s.name === name)!.content;
    const core = get("sdlc-delivery-core");
    expect(core).toContain("## Evidence ladder");
    expect(core).toContain("reached L2; L1 not run because");
    expect(core).toContain("## Release conditions");
    expect(core).toContain("Never add a gate that the acceptance criteria");
    const lead = get("sdlc-squad-lead");
    expect(lead).toContain("**Capability preflight.**");
    expect(lead).toContain("**Park and proceed.**");
    expect(lead).toContain("**One request for the boss.**");
    expect(lead).toContain("**Block budget.**");
    expect(lead).toContain("Never forbid the lower level");
    expect(get("sdlc-qa-verification")).toContain("release condition");
    expect(get("sdlc-devops-release")).toContain("**Reach L2 yourself.**");
    expect(get("sdlc-squad-lead")).toContain("docs/sdlc/parked.md");
    expect(lead).toContain("An epic that stays blocked after its retrospective is accepted is your error");
    expect(lead).toContain("No issue is left at blocked whose cause is gone");
    expect(lead).toContain("**Provider limits.**");
    expect(lead).toContain("**Stalls.**");
    expect(get("sdlc-bug-fix")).toContain("not finished at a ruling that still needs code");
  });

  it("watches for stalled work instead of a timed check", () => {
    const lead = SDLC_BUILTIN_SKILLS.find((s) => s.name === "sdlc-squad-lead")!.content;
    expect(lead).toContain("--until-stalled");
    expect(lead).not.toMatch(/--kind every --every 2h/);
    expect(lead).not.toMatch(/Watchdog: read the unblock issue/);
    expect(lead).toContain("delegora project watch <project>");
    expect(lead).not.toMatch(/Retry the runs that failed on the provider limit/);
    expect(lead).toContain("The platform resumes it when the limit reopens");
  });

  it("keeps project-wide rules out of issue descriptions and records acceptance criteria on the issue", () => {
    const lead = SDLC_BUILTIN_SKILLS.find((s) => s.name === "sdlc-squad-lead")!.content;
    expect(lead).toMatch(/project-wide rules .* live in `AGENTS\.md`/is);
    expect(lead).toContain("delegora criteria add <issue>");
    expect(lead).toContain("Reclassify a blocker before you count it");
  });

  it("classes a failing repo check as tooling or defect", () => {
    const core = SDLC_BUILTIN_SKILLS.find((s) => s.name === "sdlc-delivery-core")!.content;
    expect(core).toMatch(/failing check of the repository .* `tooling` .* `defect`/s);
  });

  it("no sdlc skill forbids pushing to main on its own", () => {
    for (const skill of SDLC_BUILTIN_SKILLS.filter((s) => s.name.startsWith("sdlc-"))) {
      expect(skill.content, skill.name).not.toMatch(/(do not|never) push (to )?`?main/i);
    }
    const core = SDLC_BUILTIN_SKILLS.find((s) => s.name === "sdlc-delivery-core")!.content;
    expect(core).toContain("Where the repository's `AGENTS.md` names `main` as the working branch");
  });

  it("lands the DevOps release record on main through the devops role of the push guard", () => {
    const devops = SDLC_BUILTIN_SKILLS.find((s) => s.name === "sdlc-devops-release")!.content;
    expect(devops).toContain("SDLC_ROLE=devops git push origin <commit>:main");
    const core = SDLC_BUILTIN_SKILLS.find((s) => s.name === "sdlc-delivery-core")!.content;
    expect(core).toContain("the DevOps release record moves it with `SDLC_ROLE=devops`");
  });

  it("looks up rulings before blocking, and the lead reads the result", () => {
    const get = (name: string) => SDLC_BUILTIN_SKILLS.find((s) => s.name === name)!.content;
    expect(get("sdlc-delivery-core")).toContain("scripts/find-ruling.mjs");
    expect(get("sdlc-delivery-core")).toMatch(/^Searched: <find-ruling output, or none>$/m);
    expect(get("sdlc-squad-lead")).toContain("Read the `Searched:` line first");
  });

  it("gives each ruling a Topic and a Supersedes line", () => {
    const core = SDLC_BUILTIN_SKILLS.find((s) => s.name === "sdlc-delivery-core")!.content;
    expect(core).toMatch(/^Topic: <slug of what the ruling decides>$/m);
    expect(core).toMatch(/^Supersedes: <R-n, or none>$/m);
  });

  it("gives every role skill a self-check before it reports", () => {
    for (const skill of SDLC_BUILTIN_SKILLS.filter((s) => ROLE_SKILLS.includes(s.name))) {
      expect(skill.content, skill.name).toContain("Self-check before you report");
    }
  });

  // The classes a blocked issue can carry. The core defines them, the lead's playbook routes them,
  // and the workflow brief points at both: one list, so the three cannot drift apart.
  const BLOCKER_CLASSES = [
    "environment",
    "tooling",
    "requirement",
    "design",
    "ux",
    "security",
    "verification",
    "defect",
    "rework-loop",
    "review-capacity",
    "capability",
    "irreversible",
  ];

  it("defines one set of blocker classes in the core and routes each one in the lead playbook", () => {
    const core = SDLC_BUILTIN_SKILLS.find((s) => s.name === "sdlc-delivery-core")!.content;
    const line = core.match(/^Blocker-class: (.+)$/m);
    expect(line).not.toBeNull();
    expect(line![1]!.split(" | ")).toEqual(BLOCKER_CLASSES);
    const playbook = SDLC_BUILTIN_SKILLS.find((s) => s.name === "sdlc-squad-lead")!.files.find(
      (f) => f.path === "team-playbook.md",
    )!.content;
    const routed = playbook.split("## Route a blocker")[1]!.split("## Substitutes")[0]!;
    for (const cls of BLOCKER_CLASSES) {
      expect(routed, cls).toContain("| `" + cls + "` |");
    }
  });

  it("routes every class to a status the SDLC Auto workflow has, and to a role every SDLC template creates", () => {
    const playbook = SDLC_BUILTIN_SKILLS.find((s) => s.name === "sdlc-squad-lead")!.files.find(
      (f) => f.path === "team-playbook.md",
    )!.content;
    const routed = playbook.split("## Route a blocker")[1]!.split("## Substitutes")[0]!;
    const statusKeys = new Set(
      SDLC_AUTO_WORKFLOW.steps.map((s) =>
        "key" in s.status ? s.status.key : s.status.name.toLowerCase().replaceAll(" ", "_"),
      ),
    );
    const startStatuses = [...routed.matchAll(/`(analysis|design|architecture|plan_review|security_review|environment|qa|todo)`/g)].map(
      (m) => m[1]!,
    );
    expect(startStatuses.length).toBeGreaterThan(0);
    for (const key of startStatuses) expect(statusKeys.has(key), key).toBe(true);
    for (const id of ["sdlc_greenfield", "sdlc_maintenance"] as const) {
      const roles = SQUAD_TEMPLATES.find((t) => t.id === id)!.roles;
      for (const role of ["analyst", "ux", "architect", "developer", "reviewer", "qa", "security", "devops"] as const) {
        expect(roles, `${id}: ${role}`).toContain(role);
      }
    }
  });

  it("gives every specialist a Ruling mode, and DevOps an Environment mode", () => {
    for (const name of [
      "sdlc-product-analysis",
      "sdlc-architecture",
      "sdlc-ux-design",
      "sdlc-security-review",
      "sdlc-qa-verification",
      "sdlc-bug-fix",
      "sdlc-code-review",
    ]) {
      const skill = SDLC_BUILTIN_SKILLS.find((s) => s.name === name)!;
      expect(skill.content, name).toContain("## Ruling mode (unblock issues)");
    }
    const devops = SDLC_BUILTIN_SKILLS.find((s) => s.name === "sdlc-devops-release")!.content;
    expect(devops).toContain("## Mode 1: Environment");
    expect(devops).toContain("## Mode 2: Release");
  });

  it("lets the lead unblock through a specialist and keeps the unblock issue out of the in_place chain", () => {
    const lead = SDLC_BUILTIN_SKILLS.find((s) => s.name === "sdlc-squad-lead")!.content;
    expect(lead).toContain("[Unblock <identifier>]");
    expect(lead).toContain("Unblock issues are the exception");
    expect(lead).toContain("--blocked-by <unblock issue>");
    expect(lead).toContain("Readiness checks");
  });

  it("ships the harness skill with its checker, template and profiles", () => {
    const harness = SDLC_BUILTIN_SKILLS.find((s) => s.name === "sdlc-harness")!;
    expect(harness.files.map((f) => f.path).sort()).toEqual([
      "references/agents-md-template.md",
      "references/lint-pack-web.md",
      "references/profile-baas.md",
      "references/profile-backend.md",
      "references/profile-mobile.md",
      "references/profile-web.md",
      "scripts/check-docs.mjs",
      "scripts/check-harness.mjs",
      "scripts/guard-push.sh",
      "scripts/harness-metrics.mjs",
      "scripts/install-guard.sh",
    ]);
    expect(harness.content).toContain("## Headless");
    expect(harness.content).toContain("check-harness --quick");
    // Three levels: the gate stops a Developer, cert is what the stage must satisfy, warnings never block.
    for (const id of ["H1", "H3", "H4"]) {
      expect(harness.content, id).toMatch(new RegExp(`\\| ${id} \\|.*\\| gate \\|$`, "m"));
    }
    for (const id of ["H6", "H7", "H10", "H14", "E1", "E2"]) {
      expect(harness.content, id).toMatch(new RegExp(`\\| ${id} \\|.*\\| cert \\|$`, "m"));
    }
    for (const id of ["H2", "H5", "H8", "H9", "H11", "H12", "H13", "H15", "H16", "H17", "H18", "H20"]) {
      expect(harness.content, id).toMatch(new RegExp(`\\| ${id} \\|.*\\| warns \\|$`, "m"));
    }
    // The content rules and the smoke negative step are what keep the file small and the Done command honest.
    expect(harness.content).toContain("No overview");
    expect(harness.content).toContain("Enforced by:");
    expect(harness.content).toContain("**Negative step:**");
    expect(harness.content).toContain("--cert --run --write-cert");
    expect(harness.content.split("\n").length).toBeLessThan(500);
    expect(harness.content).not.toContain("| blocks |");
  });

  it("runs check-docs for retired terms in the Harness stage and has the Architect feed it", () => {
    const harness = SDLC_BUILTIN_SKILLS.find((s) => s.name === "sdlc-harness")!;
    expect(harness.content).toContain("docs/sdlc/retired-terms.md");
    expect(harness.content).toContain("scripts/check-docs.mjs");
    expect(SDLC_BUILTIN_SKILLS.find((s) => s.name === "sdlc-architecture")!.content).toContain("docs/sdlc/retired-terms.md");
  });

  it("points the web profile and the Harness stage at the lint pack", () => {
    const harness = SDLC_BUILTIN_SKILLS.find((s) => s.name === "sdlc-harness")!;
    const file = (path: string) => harness.files.find((f) => f.path === path)!.content;
    expect(file("references/profile-web.md")).toContain("lint-pack-web.md");
    expect(harness.content).toMatch(/6\. \*\*Collect the Rules\.\*\*[\s\S]*?references\/lint-pack-web\.md[\s\S]*?7\. /);
    expect(harness.content).toContain("Prefer a rule from `references/lint-pack-web.md`");
    const pack = file("references/lint-pack-web.md");
    for (const part of ["testing-library/no-node-access", "testing-library/no-container", "no-restricted-syntax", "expectNoHorizontalOverflow"]) {
      expect(pack, part).toContain(part);
    }
  });

  it("gates the Developer on the harness and adds no blocker class for it", () => {
    const get = (name: string) => SDLC_BUILTIN_SKILLS.find((s) => s.name === name)!;
    const lead = get("sdlc-squad-lead");
    expect(lead.content).toContain("**Harness gate.**");
    expect(lead.content).toContain("create no Developer issue queued at `in_progress`, and no Bug Fixer issue at `todo`.");
    expect(lead.content).toContain("While `check-harness` fails a `gate` check");
    expect(lead.content).toContain("stops nobody");
    expect(lead.content).toContain("harness-metrics.mjs --parent <epic>");
    expect(lead.content).toMatch(/\| Architect \| harness: .* \| `harness` \|/);
    expect(lead.content).toContain("`check-harness --refresh`");
    expect(lead.files.find((f) => f.path === "reference.md")!.content).toContain("Route 0. Audit the harness");
    expect(lead.files.find((f) => f.path === "team-playbook.md")!.content).toContain("`check-harness` ids");
    expect(get("sdlc-delivery-core").content).toContain("`check-harness --quick`");
    expect(get("sdlc-development").content).toContain("Run `check-harness --quick`");
    expect(get("sdlc-development").content).toContain("block with class `tooling`");
    expect(get("sdlc-development").content).toContain("A `cert` or `warning`\n   failure does not stop you.");
    expect(get("sdlc-delivery-core").content).toContain("A `cert` or `warning` failure does not stop the work.");
    expect(get("sdlc-devops-release").content).toContain("Ensure command:");
    expect(get("sdlc-architecture").content).toContain("sdlc-harness");
    expect(get("planning-architecture").content).toContain("Do not write `AGENTS.md`");
    expect(get("planning-architecture").content).toContain("Non-default conventions");
    expect(get("planning-architecture").content).toContain("Verification strategy");
    expect(get("sdlc-architecture").content).toContain("`check-harness --cert --run`");
    // The harness failure uses an existing class: the list stays the one the core defines.
    const line = get("sdlc-delivery-core").content.match(/^Blocker-class: (.+)$/m)!;
    expect(line[1]!.split(" | ")).not.toContain("harness");
  });

  it("starts the Harness status after Environment, handled by the Architect", () => {
    const keys = SDLC_AUTO_WORKFLOW.steps.map((s) => ("key" in s.status ? s.status.key : s.status.name));
    expect(keys.indexOf("Harness")).toBe(keys.indexOf("Environment") + 1);
    const step = SDLC_AUTO_WORKFLOW.steps[keys.indexOf("Harness")]!;
    expect(step.handler).toBe("architect");
    expect(step.instructions).toContain("sdlc-harness");
  });
  describe("Verify pass", () => {
    const skill = (name: string) => SDLC_BUILTIN_SKILLS.find((s) => s.name === name)!.content;
    const section = (text: string, heading: string) => text.split(heading)[1]!.split("\n## ")[0]!;

    it("makes the Reviewer run the verify pass and never pass over a blocking finding", () => {
      const content = skill("sdlc-code-review");
      for (const text of [
        "verify-change.mjs run",
        "verify-change.mjs check",
        "review-pack.json",
        "git --no-pager diff --no-ext-diff --no-textconv --no-color",
        "Do not use `--analysis`",
        "Never give PASS or PASS_WITH_CONDITIONS while a blocking finding is open",
        "Never give PASS or PASS_WITH_CONDITIONS when the status is `INCOMPLETE`",
        "Do not stop after the first finding",
        "`reviewed`",
        "`skipped`",
        "Verify pass: not verified",
        "## Verify pass",
      ]) {
        expect(content).toContain(text);
      }
      for (const status of ["CLEAN", "FINDINGS", "INCOMPLETE", "NOT_RUN", "PENDING"]) {
        expect(content).toContain(`\`${status}\``);
      }
    });

    it("names no model, effort or runtime", () => {
      const content = skill("sdlc-code-review");
      expect(content).not.toMatch(/claude-|gpt-|gemini|opus|sonnet|haiku|effort|--model|thinking|runtime/i);
    });

    it("makes QA run the verify check before Landing and read NOT_RUN and PENDING", () => {
      const qa = skill("sdlc-qa-verification");
      const check = qa.indexOf("verify-change.mjs check");
      expect(check).toBeGreaterThan(-1);
      expect(check).toBeLessThan(qa.indexOf("## Landing (after GO)"));
      for (const text of ["NOT_RUN", "PENDING", "Verify pass not run", "High-risk", "block with class", "`tooling`"]) {
        expect(qa).toContain(text);
      }
    });

    it("makes High-risk changes need a verification record and the final report count them", () => {
      const lead = skill("sdlc-squad-lead");
      expect(section(lead, "## Step 6: Verify every report")).toContain("High-risk change needs a verification record");
      const step8 = section(lead, "## Step 8: The final report");
      expect(step8).toContain("verification records");
      expect(step8).toContain("`NOT_RUN`");
    });

    it("says the rule file is a check definition", () => {
      expect(skill("sdlc-delivery-core")).toContain(".opencodereview/rule.json` is a check definition");
    });
  });
});
