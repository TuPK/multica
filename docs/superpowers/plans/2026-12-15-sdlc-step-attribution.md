# SDLC step attribution, batched checks, and agent evolution Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:executing-plans (inline, the user asked to follow this plan step by step). Steps use checkbox (`- [ ]`) syntax for tracking. Each phase ends with a gate; do not start the next phase before its gate passes and the user has seen the result.

**Goal:** Replace the per-issue verifier run at `done` with zero-token step records, structured verdicts from Reviewer and QA, batched off-path checks, and an agent evolution view that shows one agent's quality by project over time.

**Architecture:** A background job turns each completed agent task into a `work_step` row (no LLM). Reviewer and QA report a structured verdict with reason codes through a new CLI command during the work they already do. Step verdicts are derived from those verdicts and from issue transitions (a return to in_progress counts as a fail). Lessons are written when a step fails, from the reason code, through the existing lesson writer. Agent-judgment checks move to hourly batches per project that run on a read-only worktree, never on the in_place directory. Evolution API and panel read `work_step` only.

**Tech Stack:** Go (chi, sqlc, pgx), PostgreSQL migrations with `CREATE INDEX CONCURRENTLY`, Cobra CLI (`server/cmd/delegora`), TypeScript/React in `packages/core` and `packages/views`, zod schemas, Vitest, Markdown catalog skills under `catalog/skills/builtin`.

**Spec:** Section 1 of this file (no separate spec file exists yet). The design decisions in section 1 are the source; if a task contradicts them, stop and ask.

---

## 1. Design decisions (the spec)

1. **No verifier at `done`.** Moving an issue to done no longer enqueues any agent verification task. Settlement reads step verdicts and system checks only.
2. **Step record per completed task.** Every completed agent task on an issue produces one `work_step` row. Stage comes from the squad role of the agent (`lead`, `analyst`, `ux`, `architect`, `developer`, `reviewer`, `qa`, `security`, `devops`). Agents outside a squad get a row with empty stage.
3. **Structured verdicts, no extra run.** Reviewer and QA record pass/partial/fail plus reason codes with `delegora step verdict`, as the last step of the review or QA work they already do.
4. **Fixed reason-code taxonomy** (8 codes): `missing_test`, `criteria_unmet`, `spec_mismatch`, `build_break`, `regression`, `security`, `env_config`, `scope_creep`. Unknown codes are rejected. Repeat counts depend on this list staying fixed.
5. **Step verdict rules** (pure function, table-tested):
   - Developer step is `fail` if a Reviewer or QA step on the same issue is `fail`, or the issue moves from a review status back to in_progress or blocked after that step. A pass by QA later does not cancel the fail.
   - Reviewer step is `fail` if the change it approved is later reopened or fails QA.
   - QA step is `fail` if its verdict is fail and the issue is reopened after done.
   - Other stages: `pass` if the issue reaches done without a return, `fail` if it is reopened, `unverified` when none of these signals exist.
6. **Lessons at the failing step.** A lesson is written when a step gets `fail` and has reason codes. It is attributed to the step's agent, not to the agent that moved the issue to done. It reuses `recordAgentLesson` and the shared lesson base key.
7. **Track records stay on outcomes in this plan.** `ModeFor` and the verification mode keep their current inputs. Moving track records to steps is a later decision, after step data exists.
8. **Batched agent checks.** Agent-judgment and command criteria go into one verification task per project per hour, at most 10 criteria per task. The task uses a read-only worktree (never `in_place`) and the Secretary or the configured pool verifier.
9. **Token budget.** A per-workspace daily cap on verification tokens. When the cap is hit, batches are skipped and recorded as `unable: budget`. The cap value is set in the workspace setting, not hardcoded.
10. **Evolution view.** Per agent: status chip (`good`, `watch`, `insufficient`), first-pass rate, review loops per story, repeated reason codes this project vs the previous one, tokens per accepted story, project strip in chronological order. Status needs at least 5 settled steps, otherwise `insufficient`.

Decisions still open (defaults used unless the user changes them):
- D1: Developer fail on reviewer rejection even if QA passes later. Default: yes (decision 5).
- D2: Batch interval 1 hour, 10 criteria per task. Default as written.
- D3: Verifier agent. Default: Secretary until the user approves a dedicated verifier on a runtime without quota limits.

## Global Constraints

- Every new index is `CREATE [UNIQUE] INDEX CONCURRENTLY`, one statement per migration file, registered in `server/cmd/migrate/main.go` (`concurrentIndexCleanups` up, `concurrentDownIndexCleanups` down).
- No foreign keys, no cascading deletes or updates. Validate relations in application code.
- New migration number: next after `1205` (confirm with `ls server/migrations | grep -E '^1[0-9]{3}_' | sort -n | tail -3` before creating). Rebase on `origin/main` first.
- Fork-only code goes in `*_fork.go` files. Upstream files change only by a one-line hook.
- `make sqlc` after SQL changes. Do not commit `server/go.mod` changes from sqlc (`git checkout -- server/go.mod` after running sqlc with `GOFLAGS=-mod=mod`).
- DB-backed Go tests: `DATABASE_URL` set to the test DSN derived from `.env` by replacing `delegora_multica_51?` with `delegora_multica_51_test?`. Never the dev database `multica`. Run with `-p 1`.
- A new migration needs `go run ./cmd/migrate up` against the test DSN before DB tests.
- Public repository writing rules: no production IDs, hosts, logs or business detail in code, tests, comments, or commit messages. Fixtures use generated data.
- Commit only when the user asks. This plan file is not committed until the user asks.
- Production changes (config, skill updates, deploys) need explicit approval for each step.
- Replies to the user are in Vietnamese.

## Review Focus

Input classes and failure modes that no task's tests exercise yet, most likely to bite first:

1. A squad issue with a single task (developer only, no reviewer or QA). Expected: developer step gets `unverified`, no lesson, no crash. Pinned in Task 3.
2. An issue reopened twice. Expected: step verdicts are recomputed from the latest transitions, not appended. Pinned in Task 3.
3. A task completed with no usage rows (`task_usage` empty). Expected: tokens are 0, row still written. Pinned in Task 2.
4. A reason code with wrong case or extra spaces (`Missing_Test `). Expected: normalised or rejected with 400, never stored raw. Pinned in Task 4.
5. An in_place project with a verification batch pending while a work task runs. Expected: the batch never requests the in_place directory mode. Pinned in Task 8.

---

## Phase 0: Step records, measurement only (no behaviour change)

Gate: step rows exist for new completed tasks on the test DB; baseline numbers captured; no change in outcome verdicts.

### Task 0.1: Migration for `work_step`

**Files:**
- Create: `server/migrations/1206_work_step.up.sql`, `server/migrations/1206_work_step.down.sql`
- Create: `server/migrations/1207_work_step_task_uidx.up.sql` (unique concurrent index on `task_id`), `.down.sql`
- Create: `server/migrations/1208_work_step_agent_completed_idx.up.sql` (concurrent index), `.down.sql`
- Modify: `server/cmd/migrate/main.go` (register 1207 and 1208 in `concurrentIndexCleanups`; down drops need no hook, same as 1205)
- Test: `go test ./cmd/migrate ./internal/migrations -count=1` from `server/`

**Interfaces:**
- Produces: table `work_step` with columns `id uuid pk`, `workspace_id`, `issue_id`, `task_id`, `agent_id`, `squad_id uuid null`, `project_id uuid null`, `stage text` (empty when the agent is not an SDLC role), `kind text` (`work` or `verification`), `verdict text` (`none|pass|partial|fail|unverified`, default `none`), `reason_codes text[] not null default '{}'`, `tokens_in bigint`, `tokens_out bigint`, `completed_at timestamptz`, `created_at timestamptz`.
- Deviation (made in Phase 0): no `cost_micros`, no `role_key`. Cost is not measured in this phase; the stage is the only role field.
- Uniqueness on `task_id` is a `CREATE UNIQUE INDEX CONCURRENTLY` (AGENTS.md: no inline UNIQUE constraint, its index would not be concurrent).

- [ ] **Step 1: Write the migration files** (table in `1206`, concurrent index in `1207`, each file one statement; `1206` contains only `CREATE TABLE`, the unique constraint on `task_id` is inline).
- [ ] **Step 2: Register `1207` in `server/cmd/migrate/main.go`** in both cleanup maps.
- [ ] **Step 3: Run migration tests**: `cd server && go test ./cmd/migrate ./internal/migrations -count=1`. Expected: PASS.
- [ ] **Step 4: Apply to the test DB**: `cd server && DATABASE_URL=<test DSN> go run ./cmd/migrate up`. Expected: `1206` and `1207` applied, no error.
- [ ] **Step 5: Run `make sqlc`** only after Task 0.2's queries exist (generated code follows queries).

### Task 0.2: sqlc queries for step ingest and reads

**Files:**
- Create: `server/pkg/db/queries/durable_step.sql`
- Generated: `server/pkg/db/generated/durable_step.sql.go` (via `make sqlc`)

**Interfaces:**
- Produces (as built in Phase 0):
  - `ListCompletedTasksForSteps(after_at, after_id, row_limit)`: completed tasks in `(completed_at, id)` order, with workspace, project, squad (when the issue is assigned to a squad), agent name and `durable_kind`.
  - `SumTaskUsageTokens(task_id) (tokens_in, tokens_out)`: 0 when no usage rows.
  - `InsertWorkStepIfAbsent(...)`: `ON CONFLICT (task_id) DO NOTHING`.
  - `ListWorkStepsForIssue` and `UpdateWorkStepVerdict` are not written in Phase 0. They are written in Phase 2 and Phase 3.

- [ ] **Step 1: Write the queries** with the signatures above, named per sqlc conventions (`-- name: ...`).
- [ ] **Step 2: Run `make sqlc`**, then `git checkout -- server/go.mod` if it changed.
- [ ] **Step 3: Build**: `cd server && env -u GOFLAGS go build ./...`. Expected: no errors.

### Task 0.3: Step ingest job

**Files:**
- Create: `server/internal/service/durable_step_fork.go` (`StepService`)
- Create: `server/internal/service/durable_step_fork_test.go`
- Create: `server/internal/scheduler/jobs_durable_step_fork.go` (job `durable_step_ingest`, every minute)
- Modify: `server/cmd/server/durable_wiring_fork.go` (construct `StepService` and register the job). The wiring is in this file, not `main.go`, so `main.go` is untouched.

**Interfaces (as built):**
- `func (s *StepService) Ingest(ctx context.Context) (int, error)` — up to 10 pages of 200 tasks per run, from an in-memory cursor. A fresh process starts from the beginning of time: the first run backfills history, later runs are short. Re-reads write nothing because of the unique `task_id`.
- Stage comes from the agent name (`sdlcStageByRoleName`, copy suffix `(SDLC_n)` stripped). Reason: `squad_member.role` holds only `leader`, `reviewer` or `member`, never the role key. A later phase may store the role key on the squad membership; until then the name mapping is the source.
- Scheduler interface: `StepIngester interface { Ingest(ctx) (int, error) }`.

- [ ] **Step 1: Failing test** `TestIngestWritesOneStepPerCompletedTask`: fixture with one squad, one agent, one completed task with two `task_usage` rows; expect one `work_step` row, tokens summed, `stage = "developer"` when the agent's squad role is developer.
- [ ] **Step 2: Run** `cd server && DATABASE_URL=<test DSN> go test ./internal/service -run TestIngestWritesOneStepPerCompletedTask -p 1 -count=1`. Expected: FAIL (`StepService` undefined).
- [ ] **Step 3: Implement** `Ingest` with keyset paging and `InsertWorkStepIfAbsent`.
- [ ] **Step 4: Run the test**. Expected: PASS.
- [ ] **Step 5: Add tests** (each one first red, then green):
  - `TestIngestIsIdempotent`: second call writes 0 rows.
  - `TestIngestSkipsFailedAndCancelledTasks`: only `completed` tasks produce rows.
  - `TestIngestTaskWithoutUsageHasZeroTokens`: Review Focus item 3.
  - `TestIngestNonSquadAgentHasEmptyStage`: stage empty, row still written.
- [ ] **Step 6: Register the job** and run `cd server && env -u GOFLAGS go test ./internal/scheduler -count=1`. Expected: PASS.

### Task 0.4: Baseline capture

**Files:**
- Create: `docs/superpowers/plans/baseline-2026-12-15.md` (not committed; numbers and no IDs)

- [ ] **Step 1: Read-only production query** for the last 14 days on the SDLC squads: count of verification tasks (`durable_kind = verification`), their tokens (from `task_usage`), count by status, count of verification results recorded, count of outcomes by verdict. Use the stdin pattern from earlier sessions; never write.
- [ ] **Step 2: Save numbers** to the baseline file. Gate for Phase 1 is that these numbers exist.
- [ ] **Step 3: Report to the user** the baseline in Vietnamese; wait for the go-ahead before Phase 1.

**Phase 0 gate:** `cd server && DATABASE_URL=<test DSN> go test ./internal/service ./internal/scheduler -run 'Ingest|Step' -p 1 -count=1` passes; baseline saved; the user has read it.

---

## Phase 1: Stop verification at done (behaviour change, flag-gated)

Gate: with flag on, no `EnqueueVerificationTask` call on done for agent-judgment criteria; all Phase 0 tests still pass; production change approved and applied separately.

### Task 1.1: Flag

**Files:**
- Modify: `server/internal/featureflags/keys_fork.go` (add `DurableBatchChecks = "durable_batch_checks"`, default off, add to `durableFrontendFlags` only if the UI reads it; it does not in this plan)
- Test: `server/internal/featureflags` existing tests

- [ ] **Step 1: Add the key** and a test that the default is off.
- [ ] **Step 2: Run** `cd server && env -u GOFLAGS go test ./internal/featureflags -count=1`. Expected: PASS.

### Task 1.2: Skip the per-issue verifier when the flag is on

**Files:**
- Modify: `server/internal/service/durable_verification_fork.go` (`Schedule`, around lines 719-795: when the flag is on, `agent_judgment` and `command` criteria are not added to `agentChecks` and no `assignAgentChecks` call is made; they stay open for Phase 5)
- Test: `server/internal/service/durable_verification_fork_test.go` (new test file `durable_batch_checks_fork_test.go`)

- [ ] **Step 1: Failing test** `TestBatchFlagOnEnqueuesNoVerifierAtDone`: outcome with an `agent_judgment` criterion, flag on, `Schedule` called; expect no `agent_task_queue` row with `durable_kind = verification`.
- [ ] **Step 2: Regression test** `TestBatchFlagOffKeepsCurrentVerifier`: same with flag off; expect the verifier task (current behaviour).
- [ ] **Step 3: Implement the guard** and run both tests. Expected: both PASS.
- [ ] **Step 4: Artifact and artifact-free criteria**: `artifact` criteria still check when the flag is on (test `TestBatchFlagKeepsArtifactChecks`).

### Task 1.3: Settle without a verifier

**Files:**
- Modify: `server/internal/service/durable_outcome_store_fork.go` (`Settle`, around line 459-515: when flag on and no check results exist, verdict comes from step verdicts of the issue when present, otherwise `unverified`, which does not move track records, as today)
- Test: `server/internal/service/durable_outcome_settle_fork_test.go`

- [ ] **Step 1: Failing test** `TestSettleWithoutVerifierUsesStepVerdict`: issue with a developer step marked `pass` and no verification rows; expect verdict `pass` with flag on.
- [ ] **Step 2: Test** `TestSettleWithoutVerifierStaysUnverifiedWithoutSteps`: expect `unverified`.
- [ ] **Step 3: Implement** and run `cd server && DATABASE_URL=<test DSN> go test ./internal/service -run 'Settle' -p 1 -count=1`. Expected: PASS.

### Task 1.4: Docs and skill note for the new verdict flow

**Files:**
- Modify: `apps/docs/content/docs/knowledge-base.mdx` only if it mentions verifier behaviour (it does not describe verifier runs; check with `rg -n "verif" apps/docs/content/docs` and update every page that describes the verifier, plus its locale siblings)

- [ ] **Step 1: `rg` for verifier wording** under `apps/docs/content/docs`. Update affected pages and locale siblings in the same change. If none, record that in the PR description.

**Phase 1 gate:** Phase 0 tests and Phase 1 tests pass. Production config change is a separate approval (see Task 1.5).

### Task 1.5: Production config (needs explicit approval)

- [ ] **Step 1: Propose the exact change** to the user in Vietnamese: enable `durable_batch_checks` for TUPK (the flag key and value), and state the rollback (set it back to off). Wait for "đồng ý".
- [ ] **Step 2: After approval**, apply through the existing feature-flag path the user approves, then read back with a read-only query. Record the result.

---

## Phase 2: Structured verdicts from Reviewer and QA

Gate: `delegora step verdict` accepted by the server for a real task; invalid codes rejected; catalog skills updated and `pnpm catalog:check` passes.

### Task 2.1: Reason-code taxonomy and service

**Files:**
- Create: `server/internal/service/durable_step_reasons_fork.go` (constant set of the 8 codes, `NormalizeReasonCode(string) (string, bool)` trims, lower-cases, rejects unknown)
- Modify: `server/internal/service/durable_step_fork.go` (`RecordVerdict(ctx, ws, taskID, verdict string, codes []string, note string) error`)
- Test: `server/internal/service/durable_step_verdict_fork_test.go`

**Interfaces:**
- `RecordVerdict` requires the task to belong to the workspace and to be completed, sets `verdict` and `reason_codes` on its `work_step` row, and rejects `verdict = fail` with zero codes.

- [ ] **Step 1: Failing tests**: `TestNormalizeReasonCode` (table: `Missing_Test ` → `missing_test`, `nope` → reject), `TestRecordVerdictRejectsFailWithoutCode`, `TestRecordVerdictRejectsOtherWorkspace`, `TestRecordVerdictNormalisesCodes` (Review Focus item 4).
- [ ] **Step 2: Implement** and run the tests. Expected: PASS.

### Task 2.2: HTTP endpoint

**Files:**
- Create: `server/internal/handler/durable_step_fork.go` (`POST /api/tasks/{id}/step-verdict`, body `{verdict, reason_codes, note}`)
- Modify: `server/internal/handler/router_fork.go` (route registration, one line)
- Test: `server/internal/handler/durable_step_fork_test.go` (uses `testutil.Call(h, req).Want(status).JSON(&out)`)

**Interfaces:**
- Request: JSON as above. Response: the updated step (`id`, `verdict`, `reason_codes`).
- Errors: 400 for unknown code or fail without codes; 404 for a task outside the workspace.
- UUID rule: the task id is a path param, so use `parseUUIDOrBadRequest` (see AGENTS.md backend UUID rules).

- [ ] **Step 1: Failing handler tests**: 200 happy path, 400 unknown code, 404 other workspace.
- [ ] **Step 2: Implement** and run `cd server && DATABASE_URL=<test DSN> go test ./internal/handler -run StepVerdict -p 1 -count=1`. Expected: PASS.

### Task 2.3: CLI command

**Files:**
- Create: `server/cmd/delegora/cmd_step_fork.go` (`delegora step verdict --result pass|partial|fail --reason <code>` repeatable, `--note`, task id read from `DELEGORA_TASK_ID`; flag `--task` overrides)
- Test: `server/cmd/delegora/cmd_step_fork_test.go` (follows `cmd_outcome_fork_test.go`)

- [ ] **Step 1: Confirm** the daemon exports `DELEGORA_TASK_ID` to agent processes (`server/internal/daemon/daemon.go:197` shows it sets `DELEGORA_TASK_ID`; verify the agent env path with one grep before relying on it).
- [ ] **Step 2: Failing CLI test**: missing env and no `--task` gives a clear error; `--result fail` without `--reason` errors.
- [ ] **Step 3: Implement** and run `cd server && env -u GOFLAGS go test ./cmd/delegora -run Step -count=1`. Expected: PASS.

### Task 2.4: Catalog skills tell Reviewer and QA to report

**Files:**
- Modify: `catalog/skills/builtin/sdlc-code-review/SKILL.md`, `catalog/skills/builtin/sdlc-qa-verification/SKILL.md`, `catalog/skills/builtin/sdlc-delivery-core/SKILL.md` (one short step: "record the verdict with `delegora step verdict`", with the 8 codes listed)
- Test: `pnpm catalog:check` from repo root. Expected: `catalog ok`.

- [ ] **Step 1: Edit the three skills** with the exact command and code list (same list as Task 2.1; a test in Task 2.1 compares the Go list with the skill text).
- [ ] **Step 2: Add the sync test** `TestReasonCodesMatchSkillText` in `server/internal/service`, reading the catalog file via a path relative to the repo root (declare it in `turbo.json` inputs if a package test reads outside its package: AGENTS.md testing rule). Expected: PASS.
- [ ] **Step 3: Run** `pnpm catalog:check`. Expected: `catalog ok`.

### Task 2.5: Production skill update (needs approval)

- [ ] **Step 1: Propose** the update of the three skills on TUPK, with the backup procedure used last time. Wait for "đồng ý".

**Phase 2 gate:** Tasks 2.1-2.4 pass. Production update is a separate approval.

---

## Phase 3: Step verdicts, attribution, lessons

Gate: a squad issue with developer, reviewer and QA tasks produces the expected step verdicts in the test DB; a developer fail writes one lesson to the developer agent; no lesson written on pass.

### Task 3.1: Derive step verdicts (pure function)

**Files:**
- Create: `server/internal/service/durable_step_verdict_fork.go` (`DeriveStepVerdicts(in StepVerdictInput) []StepVerdict`)
- Test: `server/internal/service/durable_step_verdict_fork_test.go` (table-driven)

**Interfaces:**
- `StepVerdictInput{ Steps []StepFact; Transitions []TransitionFact; OutcomeVerdict string }`
- `StepFact{ TaskID, Stage, Verdict string; Codes []string; CompletedAt time.Time }`
- `TransitionFact{ From, To string; At time.Time }`
- Output: `StepVerdict{ TaskID, Verdict string; Codes []string }` per step.
- Rules: decision 5. Transitions are used in time order; a return from a review status to in_progress or blocked after a step's completion marks that step fail with code `criteria_unmet` unless the step already has codes.

- [ ] **Step 1: Failing table tests**, one row per rule, plus Review Focus items 1 (single developer task → `unverified`) and 2 (two reopens → latest state only).
- [ ] **Step 2: Implement** until green: `cd server && go test ./internal/service -run DeriveStepVerdicts -count=1`. Expected: PASS.

### Task 3.2: Apply step verdicts at settlement

**Files:**
- Modify: `server/internal/service/durable_outcome_store_fork.go` (inside the settle transaction, after `lessonFor` section: call derive and update `work_step` verdicts for the issue)
- Test: `server/internal/service/durable_step_settle_fork_test.go` (DB-backed)

- [ ] **Step 1: Failing test** `TestSettleStampsStepVerdicts`: developer, reviewer (fail, `missing_test`), QA (pass); expect developer `fail`, reviewer `pass`/`fail` per decision 5, QA `pass`.
- [ ] **Step 2: Implement**, run `cd server && DATABASE_URL=<test DSN> go test ./internal/service -run StepVerdict -p 1 -count=1`. Expected: PASS.

### Task 3.3: Lesson at the failing step

**Files:**
- Modify: `server/internal/service/durable_lesson_fork.go` (new `recordStepLesson(ctx, q, step)` that builds an `AgentLesson` with the step's agent, reason codes as the criteria text, and calls `recordAgentLesson`)
- Modify: `server/internal/service/durable_step_fork.go` (`RecordVerdict` calls `recordStepLesson` when the new verdict is `fail` with codes)
- Test: `server/internal/service/durable_lesson_step_fork_test.go`

- [ ] **Step 1: Failing test** `TestFailedDeveloperStepWritesOneLessonToDeveloper`: one lesson row, `agent_id` = developer agent, not the QA agent.
- [ ] **Step 2: Test** `TestPassedStepWritesNoLesson`.
- [ ] **Step 3: Test** `TestRepeatedFailureCountsOnce` (same codes, same agent → one pattern, count increments, reuses `LessonIdempotencyKey`).
- [ ] **Step 4: Implement** and run `cd server && DATABASE_URL=<test DSN> go test ./internal/service -run 'StepLesson|FailedDeveloper|PassedStep|RepeatedFailure' -p 1 -count=1`. Expected: PASS.

### Task 3.4: Attribution fix in outcome creation (keep track records unchanged)

**Files:**
- Modify: `server/internal/service/durable_outcome_store_fork.go` lines 347-364 only to add a comment and keep `params.AgentID` as is (decision 7). Do not change track-record inputs in this plan.
- Test: existing `TestSquadAssignedOutcomeKeepsLatestCompletedAgent` must still pass (no change expected).

- [ ] **Step 1: Run** the existing squad test. Expected: PASS, unchanged.

**Phase 3 gate:** Tasks 3.1-3.4 tests pass; `go test ./internal/service -p 1` has no new failures outside the known pre-existing `TestEveryWriterSetsActorSession` (see project memory on known red tests). Record that failure in the final report.

---

## Phase 4: Evolution API and panel

Gate: API returns the new fields for a seeded agent; panel passes Vitest and typecheck; screenshots attached for the review; production check after deploy (read-only).

### Task 4.1: Query and handler

**Files:**
- Modify: `server/pkg/db/queries/durable_evolution.sql` (new queries: `ListAgentStepsByProject(workspace_id, agent_id, since)` returning per project: settled steps, pass count, fail count, loops (count of returns per story), reason-code counts, tokens sum, accepted stories count, first/last settled time; `ListAgentReasonCodes(workspace_id, agent_id, since)` returning code counts by project).
- Modify: `server/internal/handler/durable_evolution_fork.go` (`GetAgentEvolution` adds `steps` object: `status`, `first_pass_rate`, `loops_per_story`, `tokens_per_accepted_story`, `projects` (chronological), `top_codes` (top 3)).
- Test: `server/internal/handler/durable_evolution_fork_test.go` (new case `TestEvolutionStepsByProject`).

**Interfaces:**
- Status rule: `insufficient` when fewer than 5 settled steps; `good` when first-pass rate ≥ 0.7 and loops ≤ 1.0 per story; otherwise `watch`. Thresholds are constants in the handler file, documented in a comment, and the test pins them.

- [ ] **Step 1: Failing handler test** with fixture steps across two projects; expect projects ordered by first settled time and status `watch` for a low pass rate.
- [ ] **Step 2: Implement** queries (`make sqlc`, then `git checkout -- server/go.mod` if changed), then handler.
- [ ] **Step 3: Run** `cd server && DATABASE_URL=<test DSN> go test ./internal/handler -run Evolution -p 1 -count=1`. Expected: PASS.

### Task 4.2: Core schema

**Files:**
- Modify: `packages/core/durable/evolution/schemas.ts` (add `EvolutionStepsSchema`, fields as in Task 4.1, with defaults and fallback for unknown `status`)
- Test: `packages/core/durable/evolution/schemas.test.ts` (malformed-response test, default test)

- [ ] **Step 1: Failing test** for a response missing `steps` (default `insufficient`), and one with unknown status (fallback).
- [ ] **Step 2: Implement** with `parseWithFallback`, then run `pnpm exec vitest run packages/core/durable/evolution` from repo root. Expected: PASS.

### Task 4.3: Panel as one glance

**Files:**
- Modify: `packages/views/durable/outcomes/agent-evolution-panel.tsx` (top: status chip, three KPIs with trend arrows; middle: project strip, oldest to newest, each with pass rate; bottom: top 3 reason codes with counts, and a "show issues" link to the existing works list)
- Modify: `packages/views/durable/outcomes/agent-evolution-panel.test.tsx`
- Modify: `packages/views/locales/*/durable.json` (new keys in all 10 locales, same key names)

**Interfaces:**
- Keys: `steps.status.good|watch|insufficient`, `steps.first_pass_rate`, `steps.loops_per_story`, `steps.tokens_per_accepted_story`, `steps.projects_title`, `steps.top_codes_title`, `steps.codes.<code>` (8 codes).

- [ ] **Step 1: Failing test**: renders status chip text for each status; renders three KPIs; renders top codes; empty state shows "chưa đủ dữ liệu" in the Vietnamese locale.
- [ ] **Step 2: Implement** and run `pnpm exec vitest run packages/views/durable` and `pnpm exec tsc --noEmit -p .` from `packages/views`. Expected: PASS.
- [ ] **Step 3: UI copy rules**: no restated titles in descriptions; help text only for non-obvious constraints (AGENTS.md UI copy).
- [ ] **Step 4: Screenshots** for the PR: capture after deploy (see Task 4.4); do not use a local stack for UX review (project memory).

### Task 4.4: Deploy and production read-only check (needs approval)

- [ ] **Step 1: Ask for approval** to deploy with the exact command `DEPLOY_USER=root make deploy ENV=<target>`, naming the version.
- [ ] **Step 2: After approval**, deploy, then check the panel on production read-only and attach screenshots.

**Phase 4 gate:** Tasks 4.1-4.3 pass; deploy approved and checked.

---

## Phase 5: Batched agent-judgment checks off the work path

Gate: no verifier task is created for any issue with `in_place` mode; batches respect the daily budget; a pending batch never delays a work task in test.

### Task 5.0: Investigation (no code change)

- [ ] **Step 1: Confirm** how a task requests a directory mode. Read `server/internal/daemon/local_directory.go` (modes `in_place`, `worktree`) and the task's `local_directory` / project setting path. Record which field a task carries.
- [ ] **Step 2: Confirm** whether a worktree can be created at a fixed commit for a read-only task. If not, the batch uses the default branch head fetched into a worktree; record the decision.
- [ ] **Step 3: Report** the finding to the user before Task 5.1 (this is a design check, not a code change).

### Task 5.1: Batch builder

**Files:**
- Create: `server/internal/service/durable_check_batch_fork.go` (`BuildCheckBatches(ctx, now) (int, error)`: groups open agent-judgment and command criteria of sampled outcomes by `(workspace_id, project_id)`, at most 10 per task, one verification task per group)
- Modify: `server/internal/scheduler/jobs_durable_outcome_fork.go` (register an hourly job `durable_check_batch`)
- Test: `server/internal/service/durable_check_batch_fork_test.go`

- [ ] **Step 1: Failing tests**: `TestBatchGroupsByProjectAndCapsAtTen` (12 criteria in one project → 2 tasks), `TestBatchSkipsAlreadyCheckedCriteria` (idempotent).
- [ ] **Step 2: Implement** and run `cd server && DATABASE_URL=<test DSN> go test ./internal/service -run CheckBatch -p 1 -count=1`. Expected: PASS.

### Task 5.2: In-place safety

**Files:**
- Modify: `server/internal/service/durable_check_batch_fork.go` (the verification task context sets the worktree mode; never `in_place`)
- Test: `TestBatchNeverRequestsInPlaceDirectory` (fixture: project in in_place mode; the enqueued task's context has no `in_place`).

- [ ] **Step 1: Failing test**, implement, run. Expected: PASS.
- [ ] **Step 2: Work-task regression**: `TestWorkTaskNotDelayedByBatch` (a pending batch task on a project does not change the queue position of a work task on the same project).

### Task 5.3: Daily token budget

**Files:**
- Modify: `server/internal/service/durable_check_batch_fork.go` (before each batch: sum tokens of verification tasks in the last 24 hours from `task_usage`; if at or above the workspace cap, write `unable` results with note `budget` and skip)
- Modify: workspace settings reader (existing settings struct); the cap key is `durable_check_daily_token_cap`, default 0 meaning "no batches" until the user sets it.

- [ ] **Step 1: Failing test** `TestBatchSkipsWhenBudgetReached`.
- [ ] **Step 2: Implement**, run. Expected: PASS.
- [ ] **Step 3: Ask the user** for the cap value (default 0 means no batches, which is safe). This is a production setting; wait for the value.

**Phase 5 gate:** Tasks 5.1-5.3 pass.

---

## Phase 6: Retire the old path

Gate: Phase 1 flag has been on for the agreed period on production with no regression, and the user approves removal.

### Task 6.1: Remove the per-issue verifier

**Files:**
- Modify: `server/internal/service/durable_verification_fork.go` (delete the `assignAgentChecks` path for agent criteria, `PickVerifier` used only by batches)
- Modify: `server/internal/featureflags/keys_fork.go` (remove `DurableBatchChecks`)
- Tests: update the tests from Phase 1 to assert only the batch path.

- [ ] **Step 1: Ask the user** for approval to remove the old path. Wait.
- [ ] **Step 2: Remove and run** `cd server && DATABASE_URL=<test DSN> go test ./internal/service ./internal/handler ./internal/scheduler -p 1 -count=1`. Expected: PASS except the known pre-existing failure.

---

## Rollout and measurement

- Phase 0 writes the baseline; each later phase compares against it: verification tokens per week, verification tasks per week, verification results recorded, median time from done to settle, count of issues waiting on an in_place directory.
- Success for Phase 1: zero verification tasks created at done with the flag on; no new `unverified` caused by the change.
- Success for Phase 3: developer step fail rate is non-zero where reviewers reject work (the current production shows zero fails for every SDLC role).
- Each production change is a separate approval.

## Risks

- **Reason codes drift from the skill text.** Mitigated by the sync test in Task 2.4.
- **Agents do not call `step verdict`.** Mitigation: Phase 0 already gives a row; the derived fallback in Task 3.1 uses transitions, so a missing verdict is `unverified`, not a silent pass. Watch the count after Phase 2.
- **Batch verifier on a quota-limited runtime.** The batch task fails like today. Mitigation: budget and the verifier choice (D3); failed batch writes `unable: runtime` with the error, so it is visible.
- **Rewriting settlement** touches the transaction in `durable_outcome_store_fork.go`. Keep the savepoint pattern from the lesson pipeline and run the existing settle tests each phase.

## Self-Review

1. **Spec coverage:** decisions 1-10 map to: 1 → Tasks 1.2, 1.3; 2 → 0.1-0.3; 3 → 2.1-2.4; 4 → 2.1; 5 → 3.1; 6 → 3.3; 7 → 3.4; 8 → 5.1, 5.2; 9 → 5.3; 10 → 4.1-4.3. Covered.
2. **Step scan:** each task names the file, the test first, and the verify command. Interfaces are signatures, not bodies.
3. **Type consistency:** `StepService` (0.3), `RecordVerdict` (2.1), `DeriveStepVerdicts` (3.1), `recordStepLesson` (3.3), `DurableBatchChecks` flag (1.1), `BuildCheckBatches` (5.1). Names used consistently.
4. **Review Focus:** items 1-5 each have a pinned test in the task named beside them.
5. **Proportion:** this plan is long because it covers six phases with gates; each phase can be stopped at its gate.

## Execution handoff

After the user approves this plan, execute Phase 0 first, inline in this session. Stop at each gate and report in Vietnamese. Production steps (Tasks 1.5, 2.5, 4.4, 5.3 value, 6.1) wait for explicit approval.
