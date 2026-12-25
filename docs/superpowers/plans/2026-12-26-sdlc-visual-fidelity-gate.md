# SDLC Visual Fidelity Gate Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** An SDLC squad cannot finish a UI story that does not match its visual reference.

**Architecture:** Text changes to the built-in SDLC skills: the reference is named where work is planned, compared where it is built, and checked where it is accepted. No server code, workflow status or human wait is added.

**Tech Stack:** `catalog/skills/builtin/sdlc-*`, `pnpm catalog:check`.

**Spec:** Automation First in `AGENTS.md`; `catalog/README.md`.

## Global Constraints

- A "visual reference" is a mockup or design file in the project repo. With none, the screen spec and the existing app screens are the reference.
- The gate rejects only what the builder can fix; a difference required by a spec or an accessibility rule is recorded, not rejected.
- No step waits for a person.
- Bump `version` in the `template.json` of every changed skill. Keep each addition short; skills are loaded into every run.

## Review Focus

1. A project with no mockup: the squad still finishes.
2. A backend-only story: no screenshot is demanded.
3. A mockup with hard-coded numbers: the look is copied, the values are not.
4. An empty database: screenshots of empty states are not accepted as evidence of a populated screen.
5. A builder or reviewer that cannot view images: it records the structural checklist result and says the images were not viewed.

---

### Task 1: Name the reference where work is planned

**Files:** Modify `catalog/skills/builtin/{sdlc-product-analysis,sdlc-squad-lead,sdlc-ux-design}/SKILL.md` and their `template.json`.

- [ ] **Step 1:** `sdlc-product-analysis`: a story with a user interface names its reference in the story file, as `UI reference: <mockup file and view> | <screen spec>`.
- [ ] **Step 2:** `sdlc-squad-lead`: a build issue for UI stories lists those paths under its required reading; when two or more screens share components, one story that builds the shared components comes first in the queue.
- [ ] **Step 3:** `sdlc-ux-design`: each screen spec links its reference; a screen the existing mockup lacks gets one (step 6 is not skipped); the look document lists for each shared component its parts (icon, accent, badge, subtitle), not only tokens.
- [ ] **Step 4:** `pnpm catalog:check` passes. Commit `feat(catalog): name the UI reference in planning and design`.

### Task 2: Compare where it is built and accepted

**Files:** Modify `catalog/skills/builtin/{sdlc-development,sdlc-code-review,sdlc-qa-verification}/SKILL.md` and their `template.json`.

- [ ] **Step 1:** `sdlc-development`, steps 7 and 8: before screenshots, load realistic synthetic data; capture the route and its reference side by side at 1440px and 390px; list every element the reference has and the screen lacks (navigation icons, headings and subtitles, cards, badges, tabs, charts, typeface); fix each or cite the spec line that removes it; record the pair paths.
- [ ] **Step 2:** `sdlc-code-review`: a UI change with no comparison evidence is a missing input; a screen styled outside the shared components without a stated reason is a finding.
- [ ] **Step 3:** `sdlc-qa-verification`: take its own pairs; a missing reference element with no cited reason is a fail that returns to the developer; an empty screen is not evidence for a populated one.
- [ ] **Step 4:** `pnpm catalog:check` and `pnpm catalog:build` pass; `go test ./internal/catalog/...` from `server/` passes. Commit `feat(catalog): gate UI stories on their visual reference`.

### Task 3: Deliver to a workspace

The quickstart rewrites a skill whose `config.source` is `sdlc_built_in` (`packages/core/squads/quickstart.ts`).

- [ ] **Step 1:** Read each of the six workspace skills with `delegora skill get <id> --with-content` and compare with the catalog file before this change; keep any local edit.
- [ ] **Step 2:** Update each with `delegora skill update <id> --content-file <path> --base-revision <n>`. This changes the live workspace: do it only after the user agrees.
- [ ] **Step 3:** `delegora skill get` shows the new text and revision for all six.
