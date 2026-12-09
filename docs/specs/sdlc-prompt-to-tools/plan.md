# SDLC squad: đưa kiểm soát từ prompt vào công cụ — kế hoạch triển khai

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Bớt lượt chạy agent không làm ra gì và lỗi môi trường của squad SDLC, bằng công cụ thay cho prompt, mà không thêm gate chặn chuyển trạng thái.

**Architecture:** Hai thay đổi phía server nằm trong file fork: điều kiện wakeup `stalled` và kiểm chứng outcome lấy từ bước QA. Phần còn lại là script Node thuần trong thư mục skill (`preflight`, `check-docs`, `find-ruling`), hai check mức warning trong `check-harness`, và các sửa nhỏ trong skill `sdlc-*`. Mọi thay đổi được đo bằng `harness-metrics.mjs` trước và sau.

**Tech Stack:** Go (Chi, sqlc, pgx), TypeScript (zod, React, i18next), Node ESM không dependency, Vitest.

**Spec:** [spec.md](spec.md)

## Global Constraints

- Không thêm, bớt hay đổi thứ tự bước của workflow `catalog/workflows/sdlc_auto/template.json`.
- Không chặn hay hỏi trước khi push. `install-guard.sh` vẫn là tùy chọn.
- Không có gate mới chặn chuyển trạng thái. Check mới trong `check-harness` có `level: "warning"`.
- Code fork nằm trong `*_fork.go` / `*.fork.ts`. File upstream chỉ nhận hook một dòng.
- Script trong skill: Node ESM thuần, không dependency, có `#!/usr/bin/env node`, exit `2` khi dùng sai cờ.
- `preflight.mjs` và `find-ruling.mjs` luôn exit `0` khi dùng đúng cờ. `check-docs.mjs` exit `1` khi có kết quả.
- Finding của mọi check mới có ba trường `what`, `why`, `fix`.
- Go test chạm DB dùng database `delegora_multica_51_test` với `-p 1`, không bao giờ dùng `multica`.
- Chạy `pnpm catalog:build` trước `vitest`, `tsc`, `go test` khi chạy ngoài turbo/make.
- Copy UI theo `apps/docs/content/docs/developers/conventions.mdx`: có đủ mọi locale trong `packages/views/locales/`.
- Làm trực tiếp trên `main`, mỗi task một commit conventional, kết thúc commit bằng dòng `Co-Authored-By` theo quy định.

## Review Focus

1. Project có issue backlog chưa từng chạy (Chăn Tâm có 45): `stalled` không được tính chúng là kẹt. Task 3 có test.
2. Issue chờ `--after` một issue đang chạy: không tính là kẹt. Task 3 có test.
3. Issue SDLC mà Lead đặt `done` thẳng từ `in_review`: verifier vẫn được giao. Task 8 có test.
4. `preflight --fix` gặp tiến trình nghe cổng nhưng `cwd` ngoài repo: chỉ báo, không kill. Task 10 có test.
5. `rulings.md` cũ không có `Topic`: H21 không cảnh báo gì. Task 15 có test.

## Thứ tự và song song

- Task 1 → Task 2 (baseline) chạy trước mọi task khác.
- Sau Task 2, các nhóm sau độc lập và chạy song song được: {3, 4, 5, 6} (A1), {7, 8} (A2), {9} (A3, D3, E1, E2), {10, 11} (B), {12, 13} (C), {14, 15} (D).
- Task 6 và Task 9 cùng sửa `sdlc-squad-lead/SKILL.md`; Task 9, 14 và 15 cùng sửa `sdlc-delivery-core/SKILL.md`. Các task này chạy tuần tự với nhau.
- Task 16 (rollout và đo lại) chạy cuối.

---

### Task 1: Số đo M10 (silent runs) và M11 (blocks with prior answer)

**Files:**
- Modify: `catalog/skills/builtin/sdlc-harness/scripts/harness-metrics.mjs` (`computeMetrics`, `renderTable`, `METRIC_VERSION`)
- Test: `packages/core/squads/sdlc-harness-metrics.test.ts`

**Interfaces:**
- Produces: `computeMetrics(...)` trả thêm `M10_silentRuns: { total: number, byAgent: Record<string, number> }` và `M11_blocksWithPriorAnswer: number`. `METRIC_VERSION = 3`.

- [ ] **Step 1: Viết test lỗi trước**

```ts
it("counts runs that left no comment, no status move and no new issue as silent (M10)", () => {
  // fixture: 3 runs on one issue; run r1 has a comment with source_task_id r1, run r2 moved the status
  // (timeline entry with task_id r2), run r3 has neither
  const m = computeMetrics([issueWithRuns(["r1", "r2", "r3"], { commentBy: ["r1"], movedBy: ["r2"] })]);
  expect(m.M10_silentRuns).toEqual({ total: 1, byAgent: { "agent-a": 1 } });
});
it("counts blocker reports whose Searched: line lists a hit (M11)", () => {
  const m = computeMetrics([issueWithComments([
    "Blocker-class: requirement\nSearched: docs/sdlc/rulings.md:12: R-9 sprite by age",
    "Blocker-class: design\nSearched: none",
  ])]);
  expect(m.M11_blocksWithPriorAnswer).toBe(1);
});
```

Dùng đúng tên trường mà các fixture có sẵn trong file test này dùng cho run, comment và timeline. Nếu comment trong fixture chưa có `source_task_id`, thêm nó vào helper fixture.

- [ ] **Step 2: Chạy test, phải fail**

Run: `pnpm --filter @multica/core exec vitest run squads/sdlc-harness-metrics.test.ts`
Expected: FAIL (`M10_silentRuns` undefined).

- [ ] **Step 3: Cài đặt trong `computeMetrics`**

Một run là silent khi không có comment nào có `source_task_id` bằng id của run, không có mục timeline nào có `task_id` bằng id đó, và run không bị tính là `isInfrastructureFailure`. `byAgent` dùng tên agent nếu run có, nếu không thì dùng id agent. M11 đếm comment có dòng `Blocker-class:` và dòng `Searched:` mà giá trị khác `none` và khác rỗng. `renderTable` thêm hai dòng M10 và M11.

- [ ] **Step 4: Chạy test, phải pass**

Run: `pnpm --filter @multica/core exec vitest run squads/sdlc-harness-metrics.test.ts`
Expected: PASS.

- [ ] **Step 5: Sửa phần mô tả "Measures" trong `sdlc-harness/SKILL.md`** để nhắc M10 và M11 (một câu).

- [ ] **Step 6: Commit** — `feat(sdlc): measure silent runs and blocks with a prior answer`

---

### Task 2: Baseline và xác nhận nguồn lượt Secretary

Task này không sửa code. Nó cần quyền đọc dữ liệu production. **Hỏi chủ sở hữu trước khi chạy bất kỳ lệnh nào chạm `app.delegora.io.vn` hay database production.**

**Files:**
- Create: `docs/specs/sdlc-prompt-to-tools/baseline.md`

- [ ] **Step 1: Chạy `harness-metrics` cho ba dự án**

Với mỗi project (Thú Mệnh Game, Chăn Tâm Game, Mùa Ngon), lấy danh sách issue (`multica issue list --project <id> --output json`) và chạy:
`node catalog/skills/builtin/sdlc-harness/scripts/harness-metrics.mjs --issues <ids> --output table`
Expected: bảng có M2 đến M11, ghi `n`.

- [ ] **Step 2: Xác nhận giả thuyết A2 bằng một truy vấn chỉ đọc**

```sql
SELECT a.name, (t.context->>'durable_outcome_id') IS NOT NULL AS verification, count(*)
FROM agent_task_queue t JOIN agent a ON a.id = t.agent_id
JOIN issue i ON i.id = t.issue_id
WHERE i.project_id = ANY($1) AND t.created_at > now() - interval '30 days'
GROUP BY 1, 2 ORDER BY 3 DESC;
```

Trước khi chạy, đọc `durableOutcomeOf` trong `server/internal/service/` để dùng đúng khóa đánh dấu task verification thay cho `durable_outcome_id` nếu khác.
Expected: biết được bao nhiêu lượt Secretary là verification task.

- [ ] **Step 3: Ghi `baseline.md`** gồm ba bảng `harness-metrics`, kết quả truy vấn, và một dòng kết luận: A2 có đúng nguồn không. Nếu không đúng, ghi nguồn thật và dừng Task 7–8 để hỏi lại chủ sở hữu.

- [ ] **Step 4: Commit** — `docs(sdlc): record the baseline before the prompt-to-tools change`

---

### Task 3: Điều kiện wakeup `stalled` (server)

**Files:**
- Create: `server/internal/service/issue_wakeup_stalled_fork.go`
- Create: `server/internal/service/issue_wakeup_stalled_fork_test.go`
- Modify: `server/internal/service/issue_wakeup_condition.go` — một dòng `case "stalled":` trong `validateCondition` (khoảng dòng 199–244), một dòng `case "stalled":` trong `evaluateCondition` (khoảng dòng 286), và thêm `stalled` vào chuỗi lỗi `type must be ...`.

**Interfaces:**
- Produces:
  - `func validateStalledCondition(ctx context.Context, tx pgx.Tx, issue db.Issue, c WakeupCondition) (json.RawMessage, []string, error)`. Chuẩn hóa thành `{"type":"stalled","idle_minutes":N}` và trả `events = nil` (chỉ poll).
  - `func (s *IssueWakeupService) evaluateStalled(ctx context.Context, tx pgx.Tx, w db.IssueWakeup, c WakeupCondition) (bool, string, map[string]any, error)`
  - Trường mới trong `WakeupCondition`: `IdleMinutes int32 \`json:"idle_minutes,omitempty"\``.
  - Hằng: `stalledIdleDefault = 20`, `stalledIdleMin = 5`, `stalledIdleMax = 1440`, `stalledObservationMax = 20`.

- [ ] **Step 1: Viết test lỗi trước** (DB-backed, fixture `dbfx`)

```go
func TestStalledIgnoresBacklogNeverRun(t *testing.T)            // backlog issue, no task ever → met=false
func TestStalledIgnoresIssueWaitingOnOpenBlocker(t *testing.T)  // issue with --after blocker still open → met=false
func TestStalledIgnoresIssueWithActiveTask(t *testing.T)        // queued task → met=false
func TestStalledIgnoresIssueWithEnabledWakeup(t *testing.T)     // enabled wakeup on it → met=false
func TestStalledFindsStartedIssueIdlePastThreshold(t *testing.T) // in_progress, last task completed 30m ago, idle 20 → met=true, fingerprint == issue id
func TestStalledRespectsIdleMinutes(t *testing.T)               // same, last task 10m ago → met=false
func TestStalledFingerprintChangesWhenSetChanges(t *testing.T)  // second stalled issue → fingerprint differs
func TestStalledValidationNeedsProject(t *testing.T)            // issue without project → error "stalled needs an issue in a project"
func TestStalledValidationBounds(t *testing.T)                  // idle 4 and 1441 → error; 0 → normalized to 20
```

Test chỉ assert trên issue của fixture mình (xem AGENTS.md, Testing).

- [ ] **Step 2: Chạy test, phải fail**

Run (từ `server/`): `DATABASE_URL=<dsn của delegora_multica_51_test> go test -p 1 ./internal/service -run 'TestStalled' -count=1`
Expected: FAIL (undefined).

- [ ] **Step 3: Cài đặt** trong `issue_wakeup_stalled_fork.go`

Một truy vấn SQL (trong `tx`) chọn các issue cùng `project_id` với `w.IssueID`, khác `w.IssueID`, `triage_state IS NULL`, category không thuộc `done`/`closed` (dùng `issuestatus.ExpandCategories`, như `inactiveStatusKeys`). Category `unstarted` chỉ được tính khi có ít nhất một `agent_task_queue` của issue. Loại issue có blocker mở (cùng điều kiện với `HasOpenIssueBlockers`), có task ở `queued|dispatched|running|deferred|waiting_local_directory`, hay có `issue_wakeup` với `enabled = true`. Giữ issue có `GREATEST(i.updated_at, max(task.completed_at))` cũ hơn `now() - idle_minutes`. Sắp xếp theo `id`. Fingerprint là các id nối bằng `,`. Observation là `{"stalled": [...tối đa 20 {identifier,status,idle_minutes}], "total": n}`. `met = n > 0`.

- [ ] **Step 4: Chạy test, phải pass** — cùng lệnh, Expected: PASS.

- [ ] **Step 5: Chạy toàn bộ test wakeup**

Run: `DATABASE_URL=... go test -p 1 ./internal/service -run 'Wakeup|Condition' -count=1`
Expected: PASS (thất bại đã có từ trước thì ghi rõ, theo memory "known red tests").

- [ ] **Step 6: Commit** — `feat(wakeup): add the stalled condition for a project's idle work`

---

### Task 4: Cờ CLI `--until-stalled`

**Files:**
- Modify: `server/cmd/multica/cmd_issue_wakeup.go` — hook một dòng trong `wakeupConditionFromFlags` gọi hàm fork; thêm chuỗi `"--until-stalled [--idle-minutes N]"` vào danh sách `conditions` ở dòng 24.
- Create: `server/cmd/multica/cmd_issue_wakeup_stalled_fork.go`
- Test: `server/cmd/multica/cmd_issue_wakeup_stalled_fork_test.go`

**Interfaces:**
- Consumes: JSON condition của Task 3.
- Produces: `func stalledConditionFromFlags(cmd *cobra.Command) (map[string]any, bool, error)`; các cờ `--until-stalled` (bool) và `--idle-minutes` (int32, 0 = mặc định server).

- [ ] **Step 1: Test lỗi trước**

```go
func TestUntilStalledBuildsCondition(t *testing.T)      // --until-stalled --idle-minutes 30 → {"type":"stalled","idle_minutes":30}
func TestIdleMinutesNeedsUntilStalled(t *testing.T)     // --idle-minutes 30 alone → error "--idle-minutes requires --until-stalled"
func TestUntilStalledConflictsWithOtherCondition(t *testing.T) // with --until-children-done → error như các cờ điều kiện khác
```

- [ ] **Step 2: Chạy, fail** — `go test ./cmd/multica -run 'Stalled|IdleMinutes' -count=1`
- [ ] **Step 3: Cài đặt** theo mẫu nhánh `until-children-done` (dòng 284–291).
- [ ] **Step 4: Chạy, pass** — cùng lệnh.
- [ ] **Step 5: Commit** — `feat(cli): add --until-stalled to issue wakeup create`

---

### Task 5: Hiển thị `stalled` trên web/desktop và docs

**Files:**
- Modify: `packages/core/types/issue-wakeup.ts` (union dòng 55–57): thêm `| { type: "stalled"; idle_minutes?: number | null }`
- Modify: `packages/core/api/schemas.fork.ts` (dòng 686): thêm `z.object({ type: z.literal("stalled"), idle_minutes: z.number().int().nullish() })`
- Modify: `packages/views/issues/components/wakeup-presentation.ts` (khoảng dòng 245): `case "stalled": return { key: "stalled" as const, values: { minutes: c.idle_minutes ?? 20 } };`
- Modify: `packages/views/locales/*/issues.json`, khóa `wakeups.cond.stalled`, mọi locale.
- Modify: `apps/docs/content/docs/issue-wakeups*.mdx` và `cli*.mdx`, mọi locale có trang đó.
- Test: test schema có sẵn cạnh `schemas.fork.ts` (malformed-response) và `packages/views/issues/components/` (test presentation có sẵn).

Copy (en): `"stalled": "When work in this project stalls for {{minutes}} minutes"`. vi: `"Khi có việc trong dự án bị kẹt quá {{minutes}} phút"`. Các locale khác dịch theo `conventions*.mdx`.

- [ ] **Step 1: Test lỗi trước**

```ts
it("parses a stalled condition", () => { /* parseWithFallback on { type: "stalled", idle_minutes: 30 } keeps it */ });
it("describes a stalled condition with its minutes", () => { /* presentation → key "stalled", values.minutes 30; missing → 20 */ });
```

- [ ] **Step 2: Chạy, fail** — `pnpm --filter @multica/core exec vitest run api` và `pnpm --filter @multica/views exec vitest run issues/components`
- [ ] **Step 3: Cài đặt** các thay đổi trên.
- [ ] **Step 4: Chạy, pass**, cộng `pnpm typecheck` và `pnpm --filter @multica/views exec vitest run locales` (parity, copy-hygiene).
- [ ] **Step 5: Docs** — `rg -n "until-children-done" apps/docs/content/docs` và thêm `--until-stalled` cạnh mỗi chỗ, mọi locale.
- [ ] **Step 6: Commit** — `feat(wakeups): show the stalled condition and document it`

---

### Task 6: Skill Lead dùng `stalled`

**Files:**
- Modify: `catalog/skills/builtin/sdlc-squad-lead/SKILL.md` dòng 178 và 253–255
- Test: `packages/core/squads/sdlc-skills.test.ts`

- [ ] **Step 1: Test lỗi trước**

```ts
it("watches for stalled work instead of a timed check", () => {
  const lead = readSkill("sdlc-squad-lead");
  expect(lead).toContain("--until-stalled");
  expect(lead).not.toMatch(/--kind every --every 2h/);
  expect(lead).not.toMatch(/Watchdog: read the unblock issue/);
});
```

- [ ] **Step 2: Chạy, fail** — `pnpm --filter @multica/core exec vitest run squads/sdlc-skills.test.ts`
- [ ] **Step 3: Sửa skill**
  - Dòng 178 thành: `Also register one watch for stalled work: multica issue wakeup create <request> --until-stalled --mode continuous --expires-in 336h --instruction "Some work in the project has no run and no wait. Follow Stalls."`
  - Dòng 253–255: bỏ đoạn watchdog và câu "Delete it with the wakeup when the blocked issue resumes." Giữ wakeup `--until-issue`.
  - Self-check dòng 342 giữ nguyên.
- [ ] **Step 4: Chạy, pass** — cùng lệnh, cộng `pnpm catalog:check`.
- [ ] **Step 5: Commit** — `feat(sdlc): wake the lead on stalled work, not every two hours`

---

### Task 7: Khai báo `outcomeVerification` trong catalog

**Files:**
- Modify: `scripts/catalog/lib/build-squads.mjs` — thêm `export function squadOutcomeVerificationById(entries)` trả `{ [templateId]: "workflow_qa" }`.
- Modify: `scripts/catalog/lib/build.mjs` (dòng 87): ghi `squad-outcome-verification.json` cạnh `squad-outcome-criteria.json`.
- Modify: `scripts/catalog/lib/validate.mjs`: `squad.outcomeVerification` chỉ nhận `"workflow_qa"`.
- Modify: `server/internal/catalog/catalog.go` (dòng 49): `func SquadOutcomeVerificationJSON() []byte { return read("squad-outcome-verification.json") }`
- Modify: `catalog/squads/sdlc_greenfield/template.json`, `catalog/squads/sdlc_maintenance/template.json`: `"outcomeVerification": "workflow_qa"` trong khối `squad`.
- Test: `scripts/catalog/catalog.test.mjs`

**Interfaces:**
- Produces: file sinh `squad-outcome-verification.json` dạng `{"sdlc_greenfield":"workflow_qa","sdlc_maintenance":"workflow_qa"}`; `catalog.SquadOutcomeVerificationJSON()`.

- [ ] **Step 1: Test lỗi trước**

```js
test("squads declare workflow_qa outcome verification", () => {
  assert.deepEqual(squadOutcomeVerificationById(entries), { sdlc_greenfield: "workflow_qa", sdlc_maintenance: "workflow_qa" });
});
test("an unknown outcomeVerification is refused", () => { /* validate returns an error naming the squad */ });
```

- [ ] **Step 2: Chạy, fail** — `pnpm test:scripts` (hoặc `node --test scripts/catalog/catalog.test.mjs`)
- [ ] **Step 3: Cài đặt.**
- [ ] **Step 4: Chạy, pass**, cộng `pnpm catalog:build && pnpm catalog:check`.
- [ ] **Step 5: Commit** — `feat(catalog): let a squad declare that its QA step verifies outcomes`

---

### Task 8: Ghi kiểm chứng từ bước QA

**Files:**
- Create: `server/internal/service/durable_workflow_qa_fork.go`
- Create: `server/internal/service/durable_workflow_qa_fork_test.go`
- Modify: `server/internal/service/durable_verification_fork.go`, hàm `Schedule`: một dòng `if err := s.passByWorkflowQA(ctx, o, open); err != nil { return err }` ngay trước `handled, err := s.handledCriteria(ctx, o)`.
- Modify: `server/pkg/db/queries/durable_outcome.sql`: thêm query, rồi `make sqlc`.

```sql
-- name: GetOutcomeDoneTransition :one
SELECT from_status_key, actor_type, actor_id FROM issue_status_transition
WHERE id = $1 AND workspace_id = $2;
```

**Interfaces:**
- Consumes: `catalog.SquadOutcomeVerificationJSON()` (Task 7).
- Produces:
  - `func (s *VerificationService) passByWorkflowQA(ctx context.Context, o db.WorkOutcome, open []db.AcceptanceCriterion) error`
  - `func catalogSquadOutcomeVerification() map[string]string` (đọc một lần bằng `sync.Once`, như `catalogSquadCriteria`).
  - Hằng `outcomeVerificationWorkflowQA = "workflow_qa"`, `workflowQAStatusKey = "qa"`.

- [ ] **Step 1: Test lỗi trước** (DB-backed)

```go
func TestWorkflowQAPassRecordsSystemChecks(t *testing.T)
// squad template_key sdlc_greenfield, done transition from "qa" by agent QA != doer,
// criteria: 1 agent_judgment, 1 command, 1 manual → 2 system "pass" checks with note
// "Passed by the squad's QA step: transition <id> by agent <id>."; manual untouched; no verification task enqueued.
func TestWorkflowQASkipsWhenLeadSetsDoneFromReview(t *testing.T) // from "in_review" → no system check, verifier task enqueued as today
func TestWorkflowQASkipsSquadWithoutDeclaration(t *testing.T)    // template_key "growth_lab" → unchanged behaviour
func TestWorkflowQASkipsWhenDoerMovedIt(t *testing.T)            // actor_id == o.AgentID → unchanged behaviour
func TestWorkflowQAIsIdempotent(t *testing.T)                     // Schedule twice → still 2 checks
```

- [ ] **Step 2: Chạy, fail** — `DATABASE_URL=... go test -p 1 ./internal/service -run 'TestWorkflowQA' -count=1`
- [ ] **Step 3: Cài đặt**

Thoát sớm (trả `nil`, không làm gì) khi: `!o.SquadID.Valid`; squad không có `template_key` hoặc map không ghi `workflow_qa`; transition không tìm thấy; `from_status_key != "qa"`; `actor_type != "agent"`; `actor_id == o.AgentID`. Ngược lại, với mỗi tiêu chí trong `open` có `CheckKind` là `agent_judgment` hoặc `command` và chưa có check (dùng `ListLatestCriterionVerifications`), gọi `InsertOutcomeVerification` với `verifierTypeSystem`, result `pass`, ghi chú như trên.

- [ ] **Step 4: Chạy, pass** — cùng lệnh, cộng `go test -p 1 ./internal/service -run 'Verification|Outcome|Durable' -count=1`.
- [ ] **Step 5: Commit** — `feat(durable): take an outcome's agent checks from the squad's QA step`

---

### Task 9: Sửa skill: mô tả gọn (A3), phân loại block (D3), AC vào Nghiệm thu (E1), một nguồn quy tắc push (E2)

**Files:**
- Modify: `catalog/skills/builtin/sdlc-squad-lead/SKILL.md` (mục dòng 140–142, Step 7)
- Modify: `catalog/skills/builtin/sdlc-delivery-core/SKILL.md` (mục "When you cannot proceed", dòng 167–205)
- Modify: các `catalog/skills/builtin/sdlc-*/SKILL.md` có câu về push main (rà bằng `rg -n -i "push.*main|main.*push" catalog/skills/builtin/sdlc-*`)
- Test: `packages/core/squads/sdlc-skills.test.ts`

- [ ] **Step 1: Test lỗi trước**

```ts
it("keeps project-wide rules out of issue descriptions", () => {
  expect(readSkill("sdlc-squad-lead")).toMatch(/project-wide rules .* live in `AGENTS\.md`/);
});
it("adds each acceptance criterion to the platform", () => {
  expect(readSkill("sdlc-squad-lead")).toContain("multica criteria add <issue>");
});
it("classes a failing repo check as tooling or defect", () => {
  expect(readSkill("sdlc-delivery-core")).toMatch(/failing check of the repository .* `tooling` .* `defect`/s);
});
it("no sdlc skill forbids pushing to main on its own", () => {
  for (const s of sdlcSkills()) expect(readSkill(s)).not.toMatch(/do not push (to )?main/i);
});
```

- [ ] **Step 2: Chạy, fail** — `pnpm --filter @multica/core exec vitest run squads/sdlc-skills.test.ts`
- [ ] **Step 3: Sửa skill**
  - Lead, sau dòng 142: "Project-wide rules (folders, branch and push policy, documents to read, UI rules) live in `AGENTS.md` under Rules or Read when. Do not copy them into a description. A new owner rule goes into `AGENTS.md` through a Harness refresh issue."
  - Lead, cùng mục: "For each acceptance criterion of a build issue, run `multica criteria add <issue> \"<criterion>\"`, at most 8; name the spec file for the rest. A limit error is noted in your comment, not a stop."
  - Delivery-core, sau bảng class: "A blocker whose evidence is a failing check of the repository (typecheck, lint, test, build, with its exit code) is `tooling` when the check is wrong and `defect` when the code is wrong, never `design`."
  - Lead Step 7: "Reclassify a blocker before you count it against the two-per-class limit."
  - Bỏ mọi câu cấm push main tự đặt trong skill; thay bằng "Follow the push and branch rules in the repository's `AGENTS.md`."
- [ ] **Step 4: Chạy, pass** — cùng lệnh, cộng `pnpm catalog:check`.
- [ ] **Step 5: Commit** — `docs(sdlc): keep shared rules in AGENTS.md and record acceptance criteria on the issue`

---

### Task 10: `preflight.mjs`

**Files:**
- Create: `catalog/skills/builtin/sdlc-devops-release/scripts/preflight.mjs`
- Create: `packages/core/squads/sdlc-preflight.test.ts`
- Modify: `catalog/skills/builtin/sdlc-devops-release/SKILL.md` (Environment mode, khoảng dòng 37–44)
- Modify: `catalog/skills/builtin/sdlc-qa-verification/SKILL.md` (bước chạy e2e)

**Interfaces:**
- Produces: CLI `node preflight.mjs [--repo <dir>] [--fix] [--ports-cmd <path>]`. `--ports-cmd` chỉ dùng cho test: một file thực thi in ra danh sách `port pid cwd startEpoch`, thay cho `ss`/`lsof`.
- Export cho test: `export function parseEnvironmentMd(text): { ports: number[], flags: string[] }`, `export function recommendWorkers(cores: number, load1: number): number`, `export function classifyListener(l: {cwd: string, start: number}, repo: string, buildMtime: number | null): "stale" | "current" | "foreign"`.
- Đầu ra JSON: `{ ports: [{port, pid, cwd, state}], flags: {NAME: value|"unset"}, load: {cores, load1}, workers, actions: [{pid, signal: "SIGTERM"}] }`.

- [ ] **Step 1: Test lỗi trước**

```ts
it("reads Ports and Flags lines and ignores their absence", () => {
  expect(parseEnvironmentMd("Ports: 3100, 54321\nFlags: A_FLAG, B_FLAG")).toEqual({ ports: [3100, 54321], flags: ["A_FLAG", "B_FLAG"] });
  expect(parseEnvironmentMd("Ensure command: make up")).toEqual({ ports: [], flags: [] });
});
it("recommends workers from free cores", () => {
  expect(recommendWorkers(12, 2)).toBe(5);
  expect(recommendWorkers(12, 30)).toBe(1);
  expect(recommendWorkers(4, 0)).toBe(2);
});
it("never marks a process outside the repo as stale", () => {
  expect(classifyListener({ cwd: "/other", start: 1 }, "/repo", 100)).toBe("foreign");
  expect(classifyListener({ cwd: "/repo/apps/web", start: 50 }, "/repo", 100)).toBe("stale");
  expect(classifyListener({ cwd: "/repo", start: 150 }, "/repo", 100)).toBe("current");
});
it("prints flag values from .env.local before .env and exits 0", () => { /* temp repo, spawnSync, JSON flags A_FLAG=true, B_FLAG=unset, status 0 */ });
it("with --fix lists a SIGTERM action only for stale listeners", () => { /* --ports-cmd fake prints one stale and one foreign line; actions has the stale pid only */ });
it("exits 2 on an unknown flag", () => { /* spawnSync with --nope → status 2 */ });
```

- [ ] **Step 2: Chạy, fail** — `pnpm --filter @multica/core exec vitest run squads/sdlc-preflight.test.ts`
- [ ] **Step 3: Cài đặt** theo spec B1. `buildMtime` là mtime lớn nhất của thư mục `.next`, `dist`, `build` có tồn tại, hoặc `null`; `null` nghĩa là không tiến trình nào `stale`. Trên `win32`: in `{"unsupported":"win32"}` và exit 0. Gửi `SIGTERM` bằng `process.kill` chỉ khi có `--fix`; trong test với `--ports-cmd` thì chỉ ghi action, không kill.
- [ ] **Step 4: Chạy, pass** — cùng lệnh.
- [ ] **Step 5: Sửa skill**
  - DevOps, Environment mode: "Copy `scripts/preflight.mjs` from this skill to `scripts/sdlc/preflight.mjs` in the repository and call it with `--fix` first in the Ensure command. Write `Ports:` and `Flags:` lines in `docs/sdlc/environment.md`. Make the e2e runner read `E2E_WORKERS`."
  - QA: "When an e2e test fails and preflight reported `load1` above `cores`, re-run that test once with one worker before you record a defect, and record both results."
- [ ] **Step 6: Commit** — `feat(sdlc): add an environment preflight for ports, flags and e2e workers`

---

### Task 11: H20 trong `check-harness` (warning)

**Files:**
- Modify: `catalog/skills/builtin/sdlc-harness/scripts/check-harness.mjs`
- Modify: `catalog/skills/builtin/sdlc-harness/SKILL.md` (bảng check)
- Test: `packages/core/squads/sdlc-harness-check.test.ts`

- [ ] **Step 1: Test lỗi trước**

```ts
it("H20 warns when environment.md has an Ensure command but no Ports line", () => { /* level warning, status fail, finding has what/why/fix */ });
it("H20 warns when the Ensure command does not call preflight", () => { /* ... */ });
it("H20 passes when Ports is present and Ensure calls preflight.mjs", () => { /* ... */ });
it("H20 never blocks", () => { /* report.blocking does not contain H20; exit 0 in --cert */ });
```

Lệnh Ensure được đọc từ dòng `Ensure command:`. Nếu đó là target `make`, đọc phần thân target trong `Makefile`; nếu là script `npm`/`pnpm`, đọc `package.json`.

- [ ] **Step 2: Chạy, fail** — `pnpm --filter @multica/core exec vitest run squads/sdlc-harness-check.test.ts`
- [ ] **Step 3: Cài đặt**, theo mẫu các check `warning` có sẵn (ví dụ H18).
- [ ] **Step 4: Chạy, pass.**
- [ ] **Step 5: Commit** — `feat(sdlc): warn when the environment has no preflight`

---

### Task 12: Bộ rule lint tham chiếu

**Files:**
- Create: `catalog/skills/builtin/sdlc-harness/references/lint-pack-web.md`
- Modify: `catalog/skills/builtin/sdlc-harness/references/profile-web.md` (một dòng trỏ tới file mới)
- Modify: `catalog/skills/builtin/sdlc-harness/SKILL.md` (Mode 1 bước 6, Mode 3 bước 4)
- Test: `packages/core/squads/sdlc-skills.test.ts`

Nội dung `lint-pack-web.md`: bảng bốn rule của spec C1. Với mỗi rule có đoạn cấu hình ESLint flat config, và một câu "what / why / fix". Có code của helper Playwright:

```ts
export async function expectNoHorizontalOverflow(page: Page) {
  const overflow = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
  expect(overflow, "page is wider than the viewport; find the element with a fixed width or unbroken text").toBeLessThanOrEqual(0);
}
```

- [ ] **Step 1: Test lỗi trước** — `profile-web.md` nhắc `lint-pack-web.md`, và SKILL Mode 1 bước 6 nhắc nó.
- [ ] **Step 2: Chạy, fail.**
- [ ] **Step 3: Viết file và sửa skill.** Mode 1 bước 6 thêm: "For a web profile, enable the rules in `references/lint-pack-web.md` that fit the stack, in the lint that Quick and Done run." Mode 3 bước 4 thêm: "Prefer a rule from `references/lint-pack-web.md` when one fits."
- [ ] **Step 4: Chạy, pass**, cộng `pnpm catalog:check` (H3 của chính catalog không áp dụng; chỉ cần build qua).
- [ ] **Step 5: Commit** — `docs(sdlc): add a reference lint pack for web test mistakes`

---

### Task 13: `check-docs.mjs`

**Files:**
- Create: `catalog/skills/builtin/sdlc-harness/scripts/check-docs.mjs`
- Create: `packages/core/squads/sdlc-check-docs.test.ts`
- Modify: `catalog/skills/builtin/sdlc-architecture/SKILL.md` (mục ADR)
- Modify: `catalog/skills/builtin/sdlc-harness/SKILL.md` (Mode 1 bước 4: Quick gọi `check-docs` khi repo có `docs/sdlc/retired-terms.md`)

**Interfaces:**
- Produces: CLI `node check-docs.mjs [--repo <dir>]`. Export `parseRetiredTerms(text): {term: string, by: string}[]`. Đầu ra JSON `{ hits: [{file, line, term, by}] }`. Exit 1 khi `hits.length > 0`, 0 khi không có hit hoặc không có file, 2 khi dùng sai cờ.

- [ ] **Step 1: Test lỗi trước**

```ts
it("parses retired terms", () => {
  expect(parseRetiredTerms("- `Realtime Presence` — retired by ADR-0008")).toEqual([{ term: "Realtime Presence", by: "ADR-0008" }]);
});
it("reports a retired term in docs and source with file and line, exit 1", () => { /* temp repo */ });
it("skips the retired-terms file itself, ADR folders, .git and node_modules", () => { /* exit 0 */ });
it("exits 0 when there is no retired-terms file", () => { /* ... */ });
```

- [ ] **Step 2: Chạy, fail** — `pnpm --filter @multica/core exec vitest run squads/sdlc-check-docs.test.ts`
- [ ] **Step 3: Cài đặt.** So khớp không phân biệt hoa thường; chỉ đọc file văn bản (`.md`, `.mdx`, `.ts`, `.tsx`, `.js`, `.jsx`, `.go`, `.css`, `.json`, `.html`); bỏ qua file lớn hơn 1 MB.
- [ ] **Step 4: Chạy, pass.**
- [ ] **Step 5: Sửa skill Architect:** "An ADR that retires a term, concept or technology adds one line to `docs/sdlc/retired-terms.md`: `` - `<term>` — retired by ADR-<n> ``."
- [ ] **Step 6: Commit** — `feat(sdlc): check documents for terms an ADR retired`

---

### Task 14: `find-ruling.mjs`

**Files:**
- Create: `catalog/skills/builtin/sdlc-delivery-core/scripts/find-ruling.mjs`
- Create: `packages/core/squads/sdlc-find-ruling.test.ts`
- Modify: `catalog/skills/builtin/sdlc-delivery-core/SKILL.md` ("When you cannot proceed" và khối blocker report)
- Modify: `catalog/skills/builtin/sdlc-squad-lead/SKILL.md` (Step 7)

**Interfaces:**
- Produces: CLI `node find-ruling.mjs [--repo <dir>] <term> [<term>...]`. Export `rankHits(lines: {file, line, text}[], terms: string[]): {file, line, text, score}[]`. In tối đa 20 dòng `file:line: text`; không có kết quả thì in `none`. Luôn exit 0; exit 2 khi thiếu term.

- [ ] **Step 1: Test lỗi trước**

```ts
it("ranks lines that match more terms first", () => { /* rankHits */ });
it("searches rulings, assumptions, ADR files and architecture docs only", () => { /* temp repo with a matching src/ file that must not appear */ });
it("prints none and exits 0 when nothing matches", () => { /* ... */ });
it("exits 2 without terms", () => { /* ... */ });
```

- [ ] **Step 2: Chạy, fail.**
- [ ] **Step 3: Cài đặt** theo spec D1.
- [ ] **Step 4: Chạy, pass.**
- [ ] **Step 5: Sửa skill**
  - Delivery-core: "Before you block with class `requirement`, `design`, `ux` or `security`, run `node <this skill's folder>/scripts/find-ruling.mjs <2 to 4 key terms>`. Put its output under a `Searched:` line in the blocker report. If a hit answers the question, follow it and do not block."
  - Thêm dòng `Searched: <find-ruling output, or none>` vào mẫu blocker report.
  - Lead Step 7: "Read the `Searched:` line first. If a listed ruling or ADR answers the blocker, comment it on the blocked issue and resume it without an unblock issue."
- [ ] **Step 6: Commit** — `feat(sdlc): look up rulings and ADRs before blocking`

---

### Task 15: Ruling có Topic/Date/Supersedes và H21 (warning)

**Files:**
- Modify: `catalog/skills/builtin/sdlc-delivery-core/SKILL.md` (khối Ruling, dòng 277–289)
- Modify: `catalog/skills/builtin/sdlc-harness/scripts/check-harness.mjs`, `catalog/skills/builtin/sdlc-harness/SKILL.md` (bảng)
- Test: `packages/core/squads/sdlc-harness-check.test.ts`, `packages/core/squads/sdlc-skills.test.ts`

- [ ] **Step 1: Test lỗi trước**

```ts
it("H21 warns when two active rulings share a Topic and neither supersedes the other", () => { /* ... */ });
it("H21 warns when Supersedes names a missing id", () => { /* ... */ });
it("H21 passes when the later ruling supersedes the earlier", () => { /* ... */ });
it("H21 ignores rulings without a Topic", () => { /* old rulings.md → pass, no warning */ });
it("the Ruling block carries Topic and Supersedes", () => { /* sdlc-skills */ });
```

Một ruling "còn hiệu lực" khi không ruling nào khác có `Supersedes` trỏ tới nó.

- [ ] **Step 2: Chạy, fail.**
- [ ] **Step 3: Cài đặt** H21 theo mẫu warning có sẵn. Thêm `Topic: <slug>` và `Supersedes: <R-n, or none>` vào khối Ruling, và thêm `topic`, `date`, `supersedes` vào câu mô tả dòng của `rulings.md` (dòng 277–278).
- [ ] **Step 4: Chạy, pass.**
- [ ] **Step 5: Commit** — `feat(sdlc): give rulings a topic and warn on conflicting ones`

---

### Task 16: Kiểm tra tổng, phát hành và đo lại

- [ ] **Step 1: Kiểm tra toàn bộ**

Run: `pnpm catalog:build && pnpm typecheck && pnpm lint && pnpm test && pnpm test:scripts`, và `make test` với DB test.
Expected: PASS; thất bại đã có từ trước thì ghi rõ tên test.

- [ ] **Step 2: Kiểm tra migration** — plan này không thêm migration. `git diff --stat` không có file trong `server/migrations/`.

- [ ] **Step 3: Push lên `origin main`** theo quy trình hiện tại của repo (dùng `--repo TuPK/multica` cho mọi lệnh `gh`).

- [ ] **Step 4: Cập nhật skill cho squad đã cài.** Đọc `packages/core/squads/upgrade.test.ts` để biết đường nâng cấp skill của squad đã có trong workspace. Báo chủ sở hữu bước nâng cấp cho ba dự án. Việc thay đổi production chờ chủ sở hữu đồng ý.

- [ ] **Step 5: Đo lại sau hai epic mỗi dự án.** Chạy lại Task 2 Step 1, ghi `docs/specs/sdlc-prompt-to-tools/result.md` với bảng trước/sau theo mục 4 của spec.
