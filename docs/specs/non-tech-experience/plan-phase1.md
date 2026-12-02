# Giai đoạn 1: giao diện đơn giản — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Giáo viên và môi giới bất động sản chọn một thẻ việc, điền vài ô và nhận kết quả, không gặp khái niệm kỹ thuật.

**Architecture:** Cùng dữ liệu, thêm một cách hiển thị: thuộc tính tài khoản `ui_mode`, cờ `simple_mode`, hai trang mới (`home`, `tasks`) và một thanh điều hướng thay thế. Thẻ việc là loại catalog mới `job`; "Bắt đầu" tái dùng `runSquadQuickstart` rồi tạo một issue gán cho đội.

**Tech Stack:** Go (Chi, sqlc), React, TanStack Query, Zustand, catalog generator, Vitest, Playwright.

**Spec:** [spec.md](spec.md) mục 6 và 7. Làm sau [plan-phase0.md](plan-phase0.md) (cần các `Role` mới).

## Global Constraints

- Đọc [AGENTS.md](../../../AGENTS.md): ranh giới package, store chỉ ở `packages/core/`, JSON qua zod và `parseWithFallback`, không khóa ngoại, trang dùng chung nối cả web và desktop.
- Code fork nằm trong file fork (`*_fork.go`, `*.fork.ts`, `router_fork.go`); file upstream chỉ thêm móc một dòng.
- Cờ `simple_mode` mặc định tắt. Cờ tắt thì mọi người thấy giao diện hiện tại. Không viết tài liệu người dùng khi cờ còn tắt.
- `ui_mode` là `simple` hoặc `full`, mặc định `full`; client đọc giá trị lạ hoặc thiếu thành `full`.
- Giao diện đơn giản là cách hiển thị, không phải quyền.
- Từ dùng trong giao diện đơn giản: Trợ lý, Đội trợ lý, Việc. Không hiện runtime, daemon, CLI, backlog, mã issue, token.
- Mọi chuỗi mới đủ 9 ngôn ngữ của `SUPPORTED_LOCALES`. Chuỗi giao diện đơn giản nằm trong namespace mới `simple`.
- Dùng được ở rộng 375px. Icon từ `@delegora/ui/icons`.
- Commit nguyên tử, conventional, trên `main`; không push; không `git add -A`.
- Test DB dùng chung CSDL với `.env`: không chạy chồng, kiểm rác trước khi coi lỗi là hồi quy.

## Review Focus

1. Bấm "Bắt đầu" hai lần, hoặc "Thử lại" sau khi cài hỏng một phần: chỉ một issue, không nhân đôi đội (Task 6, 8).
2. Workspace đã có sẵn một phần agent của đội: hạn mức chỉ tính agent phải tạo mới (Task 3, 6).
3. Không có máy dùng được (offline, hoặc của người khác và riêng tư): báo rõ, giữ bản nháp, không tạo gì (Task 6, 8).
4. Trạng thái do quy trình đội tạo ra, hoặc thiếu `status_category`: hiện "Đang làm", `blocked`/`in_review` hiện "Chờ bạn" (Task 6).
5. Đóng trình duyệt điện thoại giữa lúc điền: mở lại còn nguyên bản nháp (Task 6, 8).

---

### Task 1: Đo một lượt thật trước khi xây (cổng của cả giai đoạn)

**Files:**
- Create: `docs/specs/non-tech-experience/measurement.md` (không ghi tên workspace, người dùng hay định danh)

- [ ] **Step 1:** Xin người dùng đồng ý chạy hai lượt thật (tốn hạn mức AI). Chạy trên máy chủ dev, ghi lại mọi đối tượng đã tạo.
- [ ] **Step 2:** Xác nhận `FF_FLOW_ENGINE` bật và `FF_FLOW_RUNNER` bật trên máy chủ đó.
- [ ] **Step 3:** Cài `kv_education`, giao "Ra đề kiểm tra Toán lớp 6, 45 phút, thang 10, chương Phân số" kèm đúng dòng ma trận mặc định ở Task 5. Cài `kv_realestate`, giao "Viết tin đăng nhà đất" với đủ năm ô của `broker_listing` (dữ liệu giả định, ghi rõ là giả định).
- [ ] **Step 4:** Ghi cho mỗi lượt: phút đến kết quả, token, số lần dừng chờ người và lý do, nơi đội đặt tệp kết quả, cách công tắc quy trình được đặt. Thêm một lượt `teacher_parent_note` và một lượt `broker_loan` để trả lời mục 9 của spec.
- [ ] **Step 5: Cổng.** Cả hai lượt đầu dưới 10 phút và không dừng vì thiếu đầu vào mà biểu mẫu hỏi được → làm tiếp Task 2. Ngược lại → dừng, báo người dùng, thiết kế đường "việc nhanh". Không tự bỏ cổng kiểm.

### Task 2: Server — `ui_mode` và cờ `simple_mode`

**Files:**
- Create: `server/migrations/<N>_user_ui_mode.up.sql` / `.down.sql` (`<N>` = số cao nhất cộng một)
- Modify: `server/pkg/db/queries/user.sql` (`UpdateUser`), `server/internal/handler/auth.go` (`UpdateMeRequest`, `UserResponse` và hàm dựng nó, `UpdateMe`), `server/internal/featureflags/keys.go`
- Test: `server/internal/handler/auth_ui_mode_fork_test.go`

**Interfaces — Produces:** `GET /api/me` có `"ui_mode": "full"|"simple"`; `PATCH /api/me {"ui_mode": ...}`; cờ `featureflags.SimpleMode = "simple_mode"` nằm trong danh sách cờ gửi cho frontend.

- [ ] **Step 1: Test hỏng** (dùng `dbfx` và `testutil.Call`): người dùng mới trả `ui_mode == "full"`; `PATCH {"ui_mode":"simple"}` → 200 và đọc lại là `simple`; `PATCH {"ui_mode":"x"}` → 400; `PATCH {"name":"A"}` không đổi `ui_mode`.
- [ ] **Step 2:** `(cd server && go test ./internal/handler -run UIMode)` → FAIL.
- [ ] **Step 3:** Migration `ALTER TABLE "user" ADD COLUMN IF NOT EXISTS ui_mode TEXT NOT NULL DEFAULT 'full';`, thêm `ui_mode = COALESCE(sqlc.narg('ui_mode'), ui_mode)` vào `UpdateUser`, `make sqlc`, kiểm giá trị trong handler, thêm cờ mặc định tắt theo mẫu `DocsV1`.
- [ ] **Step 4:** `(cd server && go test ./internal/handler -run UIMode && go test ./cmd/migrate ./internal/migrations)` → PASS.
- [ ] **Step 5: Commit** `feat(account): add the ui_mode preference and simple_mode flag`

### Task 3: Hạn mức agent đọc được trước khi cài

**Files:**
- Create: `server/internal/handler/agent_quota_fork.go`, `agent_quota_fork_test.go`
- Modify: `server/cmd/server/router_fork.go`, bảng route golden của `router_table_test.go`
- Modify: `packages/core/api/client.fork.ts`, `schemas.fork.ts` và test schema

**Interfaces — Produces:**

```ts
getAgentQuota(): Promise<{ limit: number | null; used: number }>   // GET /api/agent-quota
// phản hồi hỏng dạng → { limit: null, used: 0 }  (server vẫn là nơi chặn thật, mã 402)
```

- [ ] **Step 1: Test hỏng server:** gate `enforce` 3 và 2 agent sống → `{"limit":3,"used":2}`; gate tắt hoặc vắng → `"limit":null`; agent đã lưu trữ không được đếm.
- [ ] **Step 2:** `(cd server && go test ./internal/handler -run AgentQuota)` → FAIL.
- [ ] **Step 3:** Handler dùng `h.resolvePlanGate(ctx, wsID, entitlement.GateAgents)` và `planlimit.CountAgents`; đăng ký route trong `registerForkWorkspaceRoutes`; cập nhật golden bằng `go test ./cmd/server -run TestRouteTable -update-route-table`.
- [ ] **Step 4:** Test client: thân hỏng → giá trị dự phòng ở trên.
- [ ] **Step 5:** `go test` hai package trên và `pnpm --filter @delegora/core exec vitest run schemas` → PASS.
- [ ] **Step 6: Commit** `feat(agents): expose the agent quota of a workspace`

### Task 4: Core — `ui_mode` trên client

**Files:**
- Create: `packages/core/simple/ui-mode.ts`, `ui-mode.test.ts`, `index.ts`
- Modify: `packages/core/types/workspace.ts` (`User`), `packages/core/types/api.ts` (`UpdateMeRequest`), `packages/core/api/schemas.ts` (`UserSchema`, `EMPTY_USER`), `packages/core/feature-flags/keys.ts` và `index.ts`, `packages/core/package.json` (export `./simple`)

**Interfaces — Produces:**

```ts
export const SIMPLE_MODE_FLAG = "simple_mode";
export type UiMode = "simple" | "full";
export type PilotProfession = "teacher" | "real_estate";
export function isPilotProfession(role: unknown): role is PilotProfession;
export function resolveUiMode(flagOn: boolean, stored: unknown): UiMode; // "simple" chỉ khi cả hai
export function useUiMode(): UiMode;
```

- [ ] **Step 1: Test hỏng:** `resolveUiMode(false,"simple") === "full"`; `(true,"simple") === "simple"`; `(true,undefined)`, `(true,"x")` → `full`; `UserSchema` thiếu hoặc sai `ui_mode` → `"full"` và không mất cả user.
- [ ] **Step 2–3:** chạy FAIL, cài (`z.enum(["simple","full"]).catch("full")`), chạy PASS: `pnpm --filter @delegora/core exec vitest run ui-mode schemas`.
- [ ] **Step 4: Commit** `feat(core): read the ui mode preference`

### Task 5: Loại catalog `job` và năm thẻ

**Files:**
- Create: `catalog/jobs/{teacher_test,teacher_material,teacher_parent_note,broker_listing,broker_loan}/template.json` và `i18n/<9 locale>.json`
- Create: `scripts/catalog/lib/build-jobs.mjs`
- Modify: `scripts/catalog/lib/discover.mjs` (`KIND_DIRS.job = "jobs"`), `validate.mjs` (`validateJob`), `build.mjs`, `scripts/catalog/cli.mjs` (`KIND_BY_DIR`), `scripts/catalog/catalog.test.mjs`, `catalog/README.md`

**Interfaces — Produces** (`packages/core/catalog/generated/jobs.ts`):

```ts
export interface CatalogJob {
  id: string; version: string; order: number;
  profession: "teacher" | "real_estate";
  squad: string;                          // id đội trong catalog
  switches: Record<string, string | boolean>;
  fields: { key: string; type: "text" | "textarea"; required: boolean; assumption: boolean }[];
  text: Record<string /* locale */, {
    title: string; description: string; issueTitle: string; issueBody: string;
    fields: Record<string, { label: string; default?: string }>;
  }>;
}
export const CATALOG_JOBS: readonly CatalogJob[];
```

`issueTitle` và `issueBody` dùng chỗ trống `{{key}}` trùng `fields[].key`.

- [ ] **Step 1: Test hỏng** trong `catalog.test.mjs`: job trỏ đội không tồn tại bị từ chối; thiếu một locale bị từ chối; `{{key}}` không có trong `fields` bị từ chối; field `required` mà không có nhãn ở một locale bị từ chối.
- [ ] **Step 2:** `node --test scripts/catalog/*.test.mjs` → FAIL.
- [ ] **Step 3:** Cài validator và generator theo mẫu của `domain`/`squad`.
- [ ] **Step 4:** Viết năm manifest theo bảng ở spec 6.5. Khóa ô: `teacher_test` = `subject, grade, duration, scale, scope, matrix`; `teacher_material` = `subject, grade, topic`; `teacher_parent_note` = `message, when, action`; `broker_listing` = `property_type, area_name, titled_area, title_type, price`; `broker_loan` = `price, own_funds, term, rate` (thêm `titled_area, title_type` nếu Task 1 cho thấy đội chặn). `matrix` là field `assumption: true`, mặc định `vi`: "Chưa có ma trận riêng: lập ma trận theo yêu cầu cần đạt và văn bản hiện hành, ghi rõ là giả định." `issueBody` kết thúc bằng một dòng nói không có dữ liệu cá nhân của học sinh hoặc người vay, và giá trị công tắc quy trình.
- [ ] **Step 5:** `pnpm catalog:check && pnpm catalog:build && node --test scripts/catalog/*.test.mjs && pnpm typecheck` → PASS. Kiểm `.github/ci-paths.json` và `turbo.json` đã phủ `catalog/jobs/**`.
- [ ] **Step 6: Commit** `feat(catalog): add job cards for teachers and brokers`

### Task 6: Core — bắt đầu một việc

**Files:**
- Create: `packages/core/simple/{jobs.ts,task-state.ts,start-job.ts,draft-store.ts,mutations.ts}` và test cạnh mỗi file
- Modify: `packages/core/squads/quickstart.ts` (chuyển `hasProblems` từ `packages/views/modals/squad-quickstart.tsx` sang, export `quickstartHasProblems`)

**Interfaces:**
- Consumes: `CATALOG_JOBS`, `getAgentQuota`, `planQuickstartAgents`, `runSquadQuickstart`, `isRuntimeUsableForUser`.
- Produces:

```ts
export function jobsFor(profession: PilotProfession): CatalogJob[];               // theo order
export function buildJobIssue(job: CatalogJob, locale: string, values: Record<string,string>):
  { title: string; description: string };   // field assumption được liệt kê dưới mục "Giả định"
export type SimpleTaskState = "working" | "waiting_machine" | "needs_you" | "done" | "cancelled";
export function simpleTaskState(i: { status: string; category?: string; machineOffline: boolean }): SimpleTaskState;
export function pickRuntime(a: { runtimes: AgentRuntime[]; squadRuntimeId: string | null; userId: string }): string | null;
export type StartJobResult =
  | { kind: "started"; issue: Issue }
  | { kind: "no_machine" }
  | { kind: "quota"; limit: number; used: number; needed: number }
  | { kind: "install_failed"; outcome: QuickstartOutcome }
  | { kind: "create_failed"; message: string };
export type StartJobClient = SquadQuickstartClient & {
  getAgentQuota(): Promise<{ limit: number | null; used: number }>;
  createIssue(data: CreateIssueRequest): Promise<Issue>;
};
export interface StartJobArgs {
  job: CatalogJob; locale: string; values: Record<string, string>; attachmentIds: string[];
  userId: string; runtimes: AgentRuntime[]; agents: Agent[]; squads: Squad[];
} // squadRuntimeId = runtime_id của trưởng đội, khi squads đã có đội cùng template.name
export function startJob(client: StartJobClient, a: StartJobArgs): Promise<StartJobResult>;
export function useStartJob(wsId: string): UseMutationResult<StartJobResult, Error, StartJobArgs>;
export const useJobDraftStore; // { drafts[jobId] = {values, attachmentIds}, setDraft, clearDraft }, persist qua StorageAdapter, theo workspace
```

- [ ] **Step 1: Test hỏng `task-state`:** `backlog|todo|in_progress` → `working`; cùng ba trạng thái đó và `machineOffline` → `waiting_machine`; `in_review|blocked` → `needs_you`; `category:"done"` → `done`; `category:"closed"` → `cancelled`; `{status:"gate_check"}` không có category → `working`.
- [ ] **Step 2: Test hỏng `jobs`:** `buildJobIssue` thay đủ `{{key}}`; field `assumption` để mặc định xuất hiện dưới "Giả định"; không còn chuỗi `{{` trong kết quả.
- [ ] **Step 3: Test hỏng `start-job`** (client giả):
  - không runtime dùng được → `no_machine`, không gọi `createAgent`/`createIssue`;
  - `limit 8, used 3`, đội 6 vai trong đó 2 agent đã có (cần 4) → được; `limit 6` → `quota` với `needed: 4`, không tạo gì;
  - đội đã có đủ → không đòi runtime để tạo, vẫn tạo issue;
  - cài có vai hỏng → `install_failed`, không tạo issue; chạy lại → dùng lại phần đã tạo;
  - thành công → `createIssue` đúng một lần với `{assignee_type:"squad", assignee_id, status:"todo", attachment_ids}`.
- [ ] **Step 4:** `pnpm --filter @delegora/core exec vitest run simple` → FAIL.
- [ ] **Step 5:** Cài. Thứ tự: máy → hạn mức → cài (`createWorkflow:false`) → tạo issue. `limit === null` thì bỏ kiểm hạn mức. Mutation invalidate agents, squads, issue workflows, issues.
- [ ] **Step 6:** chạy lại và test quickstart sẵn có → PASS.
- [ ] **Step 7: Commit** `feat(core): start a job from its card`

### Task 7: Đường dẫn và đăng ký trang

**Files:**
- Modify: `packages/core/paths/{paths.ts,spaces.ts,route-icons.ts,tab-presentation.ts,tab-subject.ts,resolve.ts}` và test
- Modify: `packages/views/locales/*/layout.json`

**Interfaces — Produces:** `paths.workspace(slug).home()` → `/{slug}/home`; `.tasks()` → `/{slug}/tasks`; `.taskDetail(ref)` → `/{slug}/tasks/{ref}`; `resolvePostAuthDestination(workspaces, hasOnboarded, uiMode = "full")` trả `home()` khi `simple`.

- [ ] **Step 1: Test hỏng** trong `paths.test.ts` và `resolve.test.ts` cho các giá trị trên; `full` vẫn trả `company()`.
- [ ] **Step 2–3:** chạy FAIL; cài và đăng ký theo mẫu của `my-issues`, đến khi `consistency.test.ts` và `route-icons.test.ts` xanh. Truyền `useUiMode()` ở mọi nơi gọi `resolvePostAuthDestination`.
- [ ] **Step 4:** `pnpm --filter @delegora/core exec vitest run paths && pnpm typecheck` → PASS.
- [ ] **Step 5: Commit** `feat(paths): add the home and tasks pages`

### Task 8: Trang chủ và biểu mẫu việc

**Files:**
- Create: `packages/views/simple/{home-page.tsx,profession-picker.tsx,job-form.tsx,recent-tasks.tsx,index.ts}` và test
- Create: `packages/views/locales/*/simple.json`; Modify: `packages/views/package.json` (export `./simple`), chỗ đăng ký namespace i18n

**Interfaces:**
- Consumes: Task 4, 6, 7; `saveQuestionnaire`, `api.updateMe`, `api.uploadFile`, hộp trò chuyện Mika hiện có.
- Produces: `<HomePage />`.

- [ ] **Step 1: Test hỏng** (mock `@delegora/core/api`):
  - chưa có `role` và chưa bỏ qua → hiện `ProfessionPicker`; chọn "Giáo viên" lưu `role:"teacher"` và `ui_mode:"simple"`; "Bỏ qua" lưu `role_skipped` và đi `company()`;
  - nghề `teacher` → đúng ba thẻ; `real_estate` → hai thẻ;
  - biểu mẫu: thiếu ô bắt buộc thì nút "Bắt đầu" tắt; đang gửi thì tắt;
  - `no_machine` → "Chưa có máy làm việc", dẫn tới trang kết nối máy, ô vẫn giữ giá trị;
  - `quota` → nêu cần thêm bao nhiêu trợ lý; `install_failed` → nút "Thử lại";
  - gỡ rồi dựng lại biểu mẫu → giá trị còn nguyên;
  - thành công → xóa bản nháp, đi `taskDetail`.
- [ ] **Step 2:** `pnpm --filter @delegora/views exec vitest run simple` → FAIL.
- [ ] **Step 3:** Cài. Dùng thành phần `@delegora/ui` sẵn có; một cột; "Bạn cần việc khác?" mở chat với Mika. Mỗi thẻ có dòng "Không nhập thông tin cá nhân của học sinh hoặc người vay".
- [ ] **Step 4:** chạy lại và `vitest run locales` → PASS.
- [ ] **Step 5: Commit** `feat(views): add the simple home page and job form`

### Task 9: Việc của tôi và chi tiết việc

**Files:**
- Create: `packages/views/simple/{tasks-page.tsx,task-detail-page.tsx,use-simple-tasks.ts}` và test

**Interfaces:**
- Consumes: `simpleTaskState`, `listIssues({ created_by_user_id, assignee_types: ["squad"] })`, `useIssueStatuses(wsId).categoryOf`, truy vấn issue/bình luận/tệp sẵn có, `useCreateComment`, `useUpdateIssue`, `api.rerunIssue`.
- Produces: `<TasksPage />`, `<TaskDetailPage issueRef />`.

- [ ] **Step 1:** Bộ lọc `created_by_user_id` đã gồm issue do người dùng tạo hoặc yêu cầu (`requester_user_id`, `server/pkg/db/queries/issue.sql`), nên không đổi server. Xác nhận `listIssues` trong `packages/core/api/client.ts` có gửi tham số này; nếu không, thêm một dòng và test.
- [ ] **Step 2: Test hỏng views:** bốn nhóm hiện đúng tiêu đề, "Đã hủy" thu gọn; chi tiết hiện bình luận cuối của trợ lý và tệp ở nơi Task 1 ghi nhận; gửi "Yêu cầu sửa" tạo bình luận; "Xong" đổi `status:"done"`; lượt cuối hỏng và issue `blocked` → "Chưa làm được" + "Thử lại" gọi `rerunIssue`; khi dừng thiếu đầu vào hiện nguyên danh sách "Thiếu" của bình luận dừng; có liên kết "Xem đầy đủ" tới `issueDetail`; không có chuỗi mã issue trên màn hình.
- [ ] **Step 3–4:** FAIL, cài, PASS: `pnpm --filter @delegora/views exec vitest run simple`.
- [ ] **Step 5: Commit** `feat(views): add the simple task list and task page`

### Task 10: Khung đơn giản, công tắc, đường vào

**Files:**
- Create: `packages/views/layout/simple-nav.tsx` và test
- Modify: `packages/views/layout/dashboard-layout.tsx`, `account-menu.tsx`
- Modify: `apps/web/app/[workspaceSlug]/(dashboard)/{home,tasks,tasks/[ref]}/page.tsx` (mới)
- Modify: `apps/desktop/src/renderer/src/routes.tsx`, `components/desktop-layout.tsx`
- Modify: `packages/views/onboarding/onboarding-flow.tsx` (chọn nghề thí điểm khi cờ bật → `ui_mode:"simple"`; `OnboardingDestination` thêm `{ kind: "home" }`) và các nơi xử lý `onComplete`
- Modify: `packages/views/invitations/use-invitation-actions.ts` (cờ bật và tài khoản chưa onboarding → đi `home()`)

**Interfaces — Consumes:** `useUiMode`, các trang của Task 8, 9.

- [ ] **Step 1: Test hỏng:** `simple` → thanh điều hướng chỉ có "Trang chủ", "Việc của tôi" và menu tài khoản; `full` → `AppRail` như cũ; công tắc trong menu tài khoản gọi `updateMe({ui_mode})` hai chiều và chỉ hiện khi cờ bật; onboarding nghề `teacher` với cờ bật kết thúc ở `home`; nhận lời mời lần đầu với cờ bật đi `home()`, cờ tắt đi như cũ.
- [ ] **Step 2–3:** FAIL rồi cài. Dưới `md`, hai mục nằm ở thanh dưới. Khung đơn giản giữ nguyên các cổng (`DashboardGuard`, `ConsentGate`, `DeletionGate`, `TrialExpiredGate`) và `ModalRegistry`.
- [ ] **Step 4:** `pnpm typecheck && pnpm lint && pnpm test` → PASS.
- [ ] **Step 5: Commit** `feat(app): switch the shell for the simple experience`

### Task 11: Đo, e2e, nghiệm thu kỹ thuật

**Files:**
- Create: `packages/core/simple/analytics.ts` và test; `e2e/simple-mode.spec.ts`
- Modify: `.github/workflows/ci.yml` (thêm spec vào job e2e, đặt `FF_SIMPLE_MODE: "true"` cạnh `FF_DOCS_V1`), `docs/specs/non-tech-experience/spec.md` (trạng thái)

**Interfaces:** sự kiện `captureEvent`: `simple_profession_selected {profession}`, `simple_job_started {job_id}`, `simple_team_install_finished {job_id, ok}`, `simple_task_marked_done`. Không gửi nội dung biểu mẫu. "Có kết quả đầu tiên" và "Chờ bạn" đo từ lịch sử trạng thái issue.

- [ ] **Step 1:** Test hỏng: mỗi hành động gọi `captureEvent` đúng tên và không kèm giá trị ô nhập. Cài, PASS.
- [ ] **Step 2:** E2E ở viewport 375x812: chọn "Giáo viên" → điền "Ra đề kiểm tra" → runtime giả → thấy việc ở "Đang làm" → chuyển issue sang `in_review` bằng `TestApiClient` → thấy "Chờ bạn". `pnpm exec playwright test e2e/simple-mode.spec.ts` → PASS.
- [ ] **Step 3:** Chụp bốn màn hình ở 375px, đính vào mô tả thay đổi.
- [ ] **Step 4:** `make check` → PASS; `pnpm sync:register` rồi `pnpm sync:register --check` sạch.
- [ ] **Step 5: Commit** `test(e2e): cover the simple experience end to end`
