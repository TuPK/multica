# Giai đoạn 4: giao diện đơn giản hoàn chỉnh — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Người không làm kỹ thuật chọn giao diện đơn giản ngay ở bước "Về bạn", giao việc cho một đội, xem đội và trợ lý bằng lời thường, và đổi qua lại giữa hai giao diện bất cứ lúc nào.

**Architecture:** Dùng lại `ui_mode`, cờ `simple_mode` và khung `SimpleNav` đã có. Thêm một mục "Đội" và hai trang đơn giản chỉ xem và giao việc. Onboarding có thêm nhóm chọn giao diện. Đường vào nhanh chỉ chạy khi máy do Delegora cấp sẵn sàng. Cờ `simple_mode` đổi mặc định thành bật.

**Tech Stack:** Go (Chi, sqlc), React, TanStack Query, Zustand, Vitest, Playwright.

**Spec:** [spec-phase4.md](spec-phase4.md). Làm sau [plan-phase1.md](plan-phase1.md) (khung và `ui_mode`) và [plan-phase2.md](plan-phase2.md) (`ensureManagedMachine`).

## Global Constraints

- Đọc [AGENTS.md](../../../AGENTS.md): ranh giới package, store chỉ ở `packages/core/`, JSON qua zod và `parseWithFallback`, trang dùng chung nối cả web và desktop.
- Code fork nằm trong file fork (`*_fork.go`, `*.fork.ts`). File upstream chỉ thêm móc một dòng.
- Giao diện đơn giản là cách hiển thị, không phải quyền. Không chặn URL của trang đầy đủ.
- Từ ngữ trong giao diện đơn giản: Trợ lý, Đội trợ lý, Việc. Không hiện runtime, daemon, CLI, backlog, mã issue, token, model, biến môi trường, MCP.
- Mọi chuỗi mới có đủ 10 ngôn ngữ của `SUPPORTED_LOCALES` (en, zh-Hans, zh-Hant, ko, ja, fr, es, ru, vi, pt-BR). Chuỗi máy dịch đánh dấu cần duyệt.
- Dùng được ở rộng 375px.
- Khi cờ đổi mặc định thành bật, tài liệu người dùng được viết trong cùng thay đổi, ở mọi locale đã có (Task 8).
- Cây làm việc đang có thay đổi chưa commit không liên quan (ví dụ `server/cmd/migrate/main.go`, `server/pkg/db/generated/models.go`, các file `durable_step_fork*`). **Không `git add -A`.** Chỉ stage đúng file của task.
- Commit nguyên tử, conventional, trên `main`. Không push.
- Test DB dùng chung CSDL: không chạy chồng. Kiểm rác còn sót từ lần chạy trước trước khi coi lỗi là hồi quy.

## Review Focus

1. Tài khoản đang ở `full` không đổi giao diện sau khi cờ bật mặc định (Task 1, Task 10).
2. Trang Đội và chi tiết đội không có nút sửa, xóa, đổi runtime; không có từ kỹ thuật (Task 3, 4).
3. Onboarding nhóm "Giao diện" bỏ qua được, và không chặn bước "Về bạn" (Task 6).
4. Đường vào nhanh không để người dùng ở trạng thái chờ máy không có (Task 7).
5. Mọi chuỗi mới có đủ 10 ngôn ngữ; test parity pass (Task 8).
6. Đội nhỏ chỉ cài khi có máy chạy; trước đó hiện "Chờ máy", không tạo agent lẻ (Task 13).
7. Trợ lý không thuộc đội nào hiện ở "Trợ lý riêng" và giao việc được (Task 14).
8. Landing không hiện "không cần cài" khi điều kiện máy chưa đúng (Task 11).
9. Tên và tiền tố workspace không bị đổi khi người dùng chưa sửa (Task 12).

---

### Task 1: Cờ `simple_mode` mặc định bật

**Files:**
- Modify: `server/internal/featureflags/keys.go` (hàm `SimpleModeEnabled`, dòng 173-174; comment ở dòng 61-65)
- Modify: `server/internal/featureflags/keys_test.go` (hoặc file test sẵn có của gói)
- Modify (fallback phía client): `packages/core/simple/ui-mode.ts`, `packages/views/layout/account-menu.tsx`, `packages/views/onboarding/onboarding-flow.tsx`, `packages/views/invitations/use-invitation-actions.ts`, `packages/core/realtime/use-realtime-sync.ts`, `apps/web/features/auth/post-auth-redirect.ts`, `apps/web/app/auth/callback/page.tsx`

**Interfaces — Produces:** `SimpleModeEnabled` trả `true` khi không đặt `FF_SIMPLE_MODE`; `FF_SIMPLE_MODE=false` vẫn tắt.

- [ ] **Step 1: Test hỏng.** Thêm test: không đặt cờ → `SimpleModeEnabled` trả `true`; đặt `false` → `false`. Chạy và xác nhận FAIL.
- [ ] **Step 2: Đổi mặc định** trong `SimpleModeEnabled` thành `true`; cập nhật comment ở `keys.go:61-65` (bỏ "Off by default").
- [ ] **Step 3: Fallback phía client.** Đổi `useFeatureEnabled(SIMPLE_MODE_FLAG, false)` thành `true` ở các điểm gọi liệt kê ở trên. Trước khi sửa, đọc `useFeatureEnabled` để xác nhận fallback chỉ dùng khi cờ chưa tải. Nếu đổi fallback gây nhấp nháy, giữ `false` và ghi vào mô tả PR.
- [ ] **Step 4: Chạy.** `cd server && go test ./internal/featureflags/...` và `pnpm --filter @delegora/core test -- simple`.
- [ ] **Step 5: Commit** `feat(simple): turn the simple_mode flag on by default`.

**Verify:** tài khoản `full` trong e2e không đổi giao diện (xem Task 10).

---

### Task 2: Mục "Đội" trong thanh điều hướng đơn giản

**Files:**
- Modify: `packages/views/layout/simple-nav.tsx` (hàm `useSimpleNavItems`, dòng 18-22; và `SimpleBottomNav` cùng danh sách)
- Modify: `packages/views/layout/simple-nav.test.tsx`
- Modify: `packages/core/paths/` (thêm đường dẫn `team()` cạnh `home()` và `tasks()`; xem cách các đường dẫn đó được khai báo)
- Create: `apps/web/app/[workspaceSlug]/(dashboard)/team/page.tsx`
- Modify: `apps/desktop/src/renderer/src/routes.tsx`

**Interfaces — Produces:** mục điều hướng "Đội" (`p.team()`), trỏ tới trang của Task 3.

- [ ] **Step 1: Test hỏng.** `simple` → nav có ba mục Trang chủ, Việc của tôi, Đội; `full` → không đổi. Chạy, xác nhận FAIL.
- [ ] **Step 2: Thêm đường dẫn và mục nav.** Dùng cùng icon-map với mục hiện có (`routeIconForPath`). Nếu icon đội chưa có trong `@delegora/ui/icons`, vẽ theo [`.agents/skills/delegora-icons/SKILL.md`](../../../.agents/skills/delegora-icons/SKILL.md), không dùng emoji.
- [ ] **Step 3: Trang rỗng tạm** (render `TeamPage` từ Task 3) và đăng ký trong desktop router cùng cách `home`/`tasks`.
- [ ] **Step 4: Chạy** `pnpm --filter @delegora/views test -- simple-nav` và `pnpm typecheck`.
- [ ] **Step 5: Commit** `feat(simple): add a team entry to the simple navigation`.

---

### Task 3: Trang Đội (danh sách)

**Files:**
- Create: `packages/core/simple/team.ts` và `team.test.ts` (logic thuần: gom việc theo đội, tính trạng thái bằng lời thường)
- Create: `packages/views/simple/team-page.tsx` và `team-page.test.tsx`
- Modify: `packages/views/simple/index.ts` (export)
- Consumes: `squadListOptions(wsId)` (`packages/core/workspace/queries.ts:108`), `simpleTaskState` (`packages/core/simple/task-state.ts`), `useIssues` đã có.

**Interfaces — Produces:**

```ts
// packages/core/simple/team.ts
export type TeamStatus = { kind: "working" | "needs_you" | "idle"; count: number };
export function teamStatus(issues: { status: string; category?: string; assignee_id: string | null }[], squadId: string): TeamStatus;
```

- [ ] **Step 1: Test hỏng `teamStatus`:** việc `in_progress` → `working` với số đếm; `blocked`/`in_review` → `needs_you`; không có việc mở → `idle`; việc đã xong không tính; việc của đội khác không tính.
- [ ] **Step 2: Test hỏng `TeamPage`:** mỗi đội là một thẻ với tên, một dòng mô tả, trạng thái bằng lời thường ("Đang làm n việc", "Cần bạn xem n việc", "Chưa có việc"), nút "Giao việc"; không có nút sửa, xóa; dưới cùng có "Thêm đội mẫu".
- [ ] **Step 3: Cài.** Viết `teamStatus` và `TeamPage` theo test. Không dùng store mới; dữ liệu đi qua TanStack Query.
- [ ] **Step 4: Chạy** `pnpm --filter @delegora/core test -- simple/team` và `pnpm --filter @delegora/views test -- simple/team-page`.
- [ ] **Step 5: Commit** `feat(simple): list teams with plain status`.

---

### Task 4: Chi tiết đội (trợ lý bằng lời thường)

**Files:**
- Create: `packages/views/simple/team-detail-page.tsx` và `team-detail-page.test.tsx`
- Modify: `packages/views/simple/index.ts`
- Modify: `apps/web/app/[workspaceSlug]/(dashboard)/team/[id]/page.tsx` (mới) và route tương ứng trên desktop
- Consumes: `squadListOptions`, `agentListOptions(wsId)`, `isMikaAgent` (ẩn trợ lý hệ thống khỏi danh sách đội), `TaskDetailPage` đã có để hiện việc gần đây.

**Interfaces — Produces:** `TeamDetailPage({ squadId })`.

- [ ] **Step 1: Test hỏng:**
  - Hiện tên đội, mô tả, danh sách trợ lý (tên, vai trò bằng lời thường).
  - Managed agent có nhãn "Delegora quản lý".
  - Không hiện model, runtime, biến môi trường, MCP, không có nút sửa.
  - Một test quét chuỗi hiển thị để chặn các từ kỹ thuật (`model`, `runtime`, `env`, `MCP`, `daemon`, `token`, `workflow`, `pipeline`) trong namespace `simple`.
- [ ] **Step 2: Cài** theo test. Vai trò lời thường lấy từ tên hiển thị và mô tả có sẵn của agent; không suy từ cấu hình.
- [ ] **Step 3: Chạy** `pnpm --filter @delegora/views test -- simple/team-detail`.
- [ ] **Step 4: Commit** `feat(simple): show a team and its assistants in plain words`.

---

### Task 5: Giao việc và thêm đội mẫu từ trang Đội

**Files:**
- Modify: `packages/views/simple/team-page.tsx`, `packages/views/simple/team-detail-page.tsx`
- Consumes: `JobForm` (`packages/views/simple/job-form.tsx`) và `useStartJob` (`packages/core/simple/mutations.ts`); luồng cài đội mẫu `runSquadQuickstart` (`packages/core/squads/quickstart.ts:739`) và `useSquadQuickstart` nếu đã có hook.

**Interfaces — Consumes:** nút "Giao việc" mở `JobForm` với `squadId` đã chọn; nút "Thêm đội mẫu" mở danh sách mẫu đã có (không tạo luồng mới).

- [ ] **Step 1: Test hỏng:** "Giao việc" trên một đội gửi việc tới đội đó, không tạo đội mới; "Thêm đội mẫu" gọi luồng cài đội mẫu hiện có đúng một lần; bấm hai lần không nhân đôi đội (dùng lại kiểm tra idempotent của quickstart).
- [ ] **Step 2: Cài.** Mutation phải gắn toast và việc theo sau vào promise của request (`mutateAsync().then(onSuccess, onError)`), theo [AGENTS.md](../../../AGENTS.md) mục State Rules.
- [ ] **Step 3: Chạy** `pnpm --filter @delegora/views test -- simple/team` và `pnpm --filter @delegora/core test -- squads/quickstart`.
- [ ] **Step 4: Commit** `feat(simple): start a job or add a sample team from the team page`.

---

### Task 6: Onboarding chọn giao diện

**Files:**
- Modify: `packages/views/onboarding/steps/step-about-you.tsx` (thêm nhóm "Giao diện")
- Create: `packages/core/simple/default-ui-mode.ts` và `default-ui-mode.test.ts` (bảng chọn sẵn theo nghề, thuần)
- Modify: `packages/views/onboarding/onboarding-flow.tsx` (lưu `ui_mode` qua `api.updateMe({ ui_mode })` khi chọn; `isSimplePilot` đổi thành dựa trên lựa chọn, không chỉ nghề)
- Modify: `packages/views/locales/*/onboarding.json` (chuỗi mới, Task 8)

**Interfaces — Produces:**

```ts
// packages/core/simple/default-ui-mode.ts
export const SIMPLE_DEFAULT_ROLES: ReadonlySet<string>; // teacher, real_estate, healthcare, shop_owner, accountant, writer
export function defaultUiMode(role: string | null | undefined): UiMode; // "simple" | "full"
```

- [ ] **Step 1: Test hỏng `defaultUiMode`:** các nghề trong bảng → `simple`; `engineer`, `designer`, `product`, `research`, `ops` và nghề khác, và `undefined` → `full`.
- [ ] **Step 2: Test hỏng `StepAboutYou`:** nhóm "Giao diện" có hai lựa chọn, lựa chọn sẵn theo nghề; bấm Tiếp tục khi không chọn giao diện vẫn đi tiếp; bỏ qua cả bước → `full`.
- [ ] **Step 3: Cài.** Đường đi nhanh của onboarding chỉ kích hoạt khi `ui_mode` là `simple` (không chỉ khi nghề là giáo viên hoặc môi giới như hiện nay).
- [ ] **Step 4: Chạy** `pnpm --filter @delegora/core test -- simple/default-ui-mode` và `pnpm --filter @delegora/views test -- onboarding`.
- [ ] **Step 5: Commit** `feat(onboarding): let people pick the simple or full interface`.

**Lưu ý thiết kế:** đây là lựa chọn có mặc định và bỏ qua được. Không thêm điểm chờ người duyệt.

---

### Task 7: Đường vào nhanh chỉ khi máy do Delegora sẵn sàng

**Files:**
- Modify: `packages/views/onboarding/onboarding-flow.tsx` (trước khi bỏ bước đặt tên workspace và bước máy, gọi `ensureManagedMachine`)
- Modify: `packages/core/simple/onboarding.ts` (nếu cần thêm điều kiện)
- Test: `packages/core/simple/onboarding.test.ts`, `packages/views/onboarding/onboarding-flow-simple.test.tsx`
- Consumes: `ensureManagedMachine()` (`packages/core/api/client.fork.ts:2565`) và `start-job.ts:105` đã làm cùng kiểu.

**Interfaces — Consumes:** `{ status: "running" | "preparing" | "unavailable" | "failed"; reason: string }`.

- [ ] **Step 1: Test hỏng:**
  - `running` hoặc `preparing` → đi đường nhanh.
  - `unavailable`, `failed`, lỗi mạng, hoặc phản hồi sai dạng → giữ bước kết nối máy có nút bỏ qua.
  - Không có trạng thái chờ "Đang chuẩn bị máy làm việc" ngay trong onboarding.
- [ ] **Step 2: Cài.** Gọi `ensure` đúng một lần, gọi lại an toàn (endpoint đã gọi lại được).
- [ ] **Step 3: Chạy** `pnpm --filter @delegora/core test -- simple/onboarding` và `pnpm --filter @delegora/views test -- onboarding-flow-simple`.
- [ ] **Step 4: Commit** `fix(onboarding): skip the machine step only when a managed machine is ready`.

**Kiểm chứng trước khi làm:** `ensure` trả gì khi `managed_machine` tắt (theo [spec-phase2.md](spec-phase2.md), route trả 404 và client đổi thành `unavailable`). Xác nhận lại trong code trước khi viết test.

---

### Task 8: Chuỗi và bản dịch

**Files:**
- Modify: `packages/views/locales/{en,zh-Hans,zh-Hant,ko,ja,fr,es,ru,vi,pt-BR}/simple.json` và `onboarding.json`
- Test: `packages/views/locales/copy-hygiene.test.ts`, `packages/views/agents/agents-i18n-parity.test.ts` (mẫu tham chiếu cho test parity)

- [ ] **Step 1: Thêm chuỗi tiếng Việt** trước (nguồn). Viết các chuỗi dùng cho Task 2–7.
- [ ] **Step 2: Thêm bản dịch** cho chín ngôn ngữ còn lại. Chuỗi do máy dịch thêm ghi chú `needs-review` trong PR.
- [ ] **Step 3: Chạy** `pnpm --filter @delegora/views test -- locales` và xác nhận parity pass.
- [ ] **Step 4: Commit** `i18n(simple): add team and onboarding copy in all locales`.

---

### Task 9: Chặn từ kỹ thuật trong giao diện đơn giản

**Files:**
- Create: `packages/views/simple/copy-plain-words.test.ts`

- [ ] **Step 1: Test:** quét các chuỗi trong namespace `simple` và các chuỗi mới của onboarding ở ngôn ngữ `vi` và `en`, không chứa các từ cấm (`runtime`, `daemon`, `CLI`, `backlog`, `token`, `model`, `MCP`, `pipeline`, `workflow`, `env`). Không quét toàn bộ file (để tránh chặn từ trong ngữ cảnh hợp lệ), chỉ quét danh sách khóa đã khai báo.
- [ ] **Step 2: Chạy** và sửa chuỗi nếu có vi phạm.
- [ ] **Step 3: Commit** `test(simple): keep technical words out of simple-mode copy`.

---

### Task 10: Tài liệu người dùng và e2e

**Files:**
- Create: `apps/docs/content/docs/simple-mode.mdx` và các bản theo locale đang có (`.zh.mdx`, `.zh-Hant.mdx`, `.fr.mdx`, `.ja.mdx`, `.ko.mdx`, `.pt-BR.mdx`). Trước khi tạo, kiểm tra danh sách locale thực tế của trang docs có sẵn (ví dụ `agents*.mdx`) và khớp đúng bộ đó.
- Modify: `e2e/simple-mode.spec.ts` (thêm các kịch bản dưới)
- Modify: `apps/docs/lib/` nếu có danh sách trang điều hướng (kiểm bằng `rg` trước khi sửa)

**Kịch bản e2e:**

1. Người mới chọn nghề giáo viên, chọn giao diện đơn giản ở "Về bạn", vào Trang chủ, giao một việc, thấy đội đang làm, không thấy từ kỹ thuật trên màn hình.
2. Tài khoản đã có bật rồi tắt công tắc trong menu, dữ liệu không đổi, URL của trang đầy đủ `squads` vẫn mở được.
3. Người dùng `full` sau khi cờ bật mặc định không đổi giao diện.
4. Máy do Delegora không sẵn sàng: onboarding hiện bước kết nối máy, không kẹt ở "Đang chuẩn bị".

Dùng `TestApiClient` cho setup và teardown. Ghi lại mọi đối tượng e2e tạo ra để dọn sau khi chạy.

- [ ] **Step 1: Viết tài liệu** cho người dùng (không nhắc đến cờ hay tên biến môi trường).
- [ ] **Step 2: Viết e2e** theo bốn kịch bản. Chạy `pnpm exec playwright test e2e/simple-mode.spec.ts`.
- [ ] **Step 3: Commit** `docs(simple): describe the simple interface for people who do not code`.

**Lưu ý:** theo [AGENTS.md](../../../AGENTS.md), trang tài liệu chỉ được thêm khi cờ đã bật mặc định (Task 1 hoàn tất trước).

---

### Task 11: Landing: CTA và mục cài đặt

**Files:**
- Modify: `apps/landing/src/components/Hero.astro`, `apps/landing/src/components/GetStarted.astro`
- Modify: `apps/landing/src/i18n/vi.ts`, `apps/landing/src/i18n/en.ts`
- Test: `apps/landing/src/config/install.test.mjs` (đã có), thêm kiểm tra cho cấu hình CTA
- Consumes: `installCommands` (`apps/landing/src/config/install.ts`)

**Lưu ý kỹ thuật:** landing là site tĩnh. Cờ `managed_machine` không đọc được lúc chạy. Task này chỉ làm phần **cố định**: đổi thứ tự CTA, đưa "Tải client" xuống dưới với nhãn cho người dùng kỹ thuật, thêm ba bước và nút sao chép theo hệ điều hành. Câu "không cần cài" (D8) được thêm sau, khi có quyết định build theo môi trường (spec §11).

- [ ] **Step 1: Test hỏng.** Kiểm tra cấu hình: CTA chính là "Dùng thử"; mục cài có ba bước; lệnh cho mỗi hệ điều hành lấy từ `installCommands`, không có chuỗi lệnh gõ tay.
- [ ] **Step 2: Sửa** `Hero.astro` và `GetStarted.astro` theo test, và cập nhật chuỗi `vi`/`en`.
- [ ] **Step 3: Chạy** `cd apps/landing && pnpm test`.
- [ ] **Step 4: Commit** `feat(landing): lead with sign-up and move the client install below`.

---

### Task 12: Tên workspace và tiền tố gợi ý

**Files:**
- Modify: `packages/views/onboarding/steps/step-workspace.tsx`
- Modify: `packages/core/simple/onboarding.ts` (dùng lại hàm gợi ý `simpleWorkspaceDraft` nếu phù hợp)
- Test: `packages/views/onboarding/steps/step-workspace.test.tsx`
- Đọc trước khi làm: `server/internal/handler/workspace.go` (đường `PATCH /api/workspaces/{id}` và `issue_prefix`)

- [ ] **Step 1: Đọc handler** và ghi lại kết quả vào mô tả PR: đổi tiền tố sau khi tạo được phép không, ai được đổi. Nếu không được phép, dừng task và báo lại, không tự thêm quyền.
- [ ] **Step 2: Test hỏng.** Tên có dấu tiếng Việt (dữ liệu giả, ví dụ "Trường Mẫu Giáo Hoa Sen") gợi ý tiền tố bằng chữ không dấu, không có ký tự lạ; người dùng sửa được; nếu đã sửa thì không ghi đè khi gợi ý lại.
- [ ] **Step 3: Cài** và chạy `pnpm --filter @delegora/views test -- step-workspace`.
- [ ] **Step 4: Commit** `feat(onboarding): suggest workspace name and issue prefix`.

---

### Task 13: Đội nhỏ ở bước "Về bạn"

**Files:**
- Create: `catalog/squads/<tên mẫu nhỏ>/template.json` cho nghề giáo viên (nền: `kv_teaching`) và nghề môi giới bất động sản (nền: `kv_realestate`). Giữ trưởng nhóm và tối đa hai vai trò, dùng lại khóa vai trò có sẵn.
- Run: `pnpm catalog:build` rồi `pnpm catalog:check`
- Modify: `packages/core/simple/default-ui-mode.ts` (thêm `starterTeamFor(role)`), và test
- Modify: `packages/views/onboarding/steps/step-about-you.tsx` (nhóm chọn đội mẫu)
- Modify: `packages/views/simple/home-page.tsx` (cài đội đã chọn khi có máy, trạng thái "Chờ máy" khi chưa có)
- Consumes: `runSquadQuickstart` (`packages/core/squads/quickstart.ts:739`) với `runtimeId` của máy

**Interfaces — Produces:**

```ts
export function starterTeamFor(role: string | null | undefined): string | null; // slug mẫu nhỏ, hoặc null
```

- [ ] **Step 1: Test hỏng.** `starterTeamFor("teacher")` và `"real_estate"` trả mẫu nhỏ; nghề khác trả `null`. Mẫu nhỏ có trưởng nhóm và không quá hai vai trò. Mọi vai trò nằm trong `SQUAD_ROLES`.
- [ ] **Step 2: Tạo mẫu nhỏ** trong catalog. Nội dung vai trò được người nghiệp vụ duyệt trước khi merge (không phải bước tự động).
- [ ] **Step 3: Test hỏng Home.** Không có máy → "Chờ máy", không tạo agent. Có máy → cài đúng một lần; bấm lại không nhân đôi đội.
- [ ] **Step 4: Cài** và chạy `pnpm catalog:build && pnpm --filter @delegora/core test -- simple/default-ui-mode squads/quickstart`.
- [ ] **Step 5: Commit** `feat(simple): offer a small starter team at sign-up`.

---

### Task 14: Trang Đội: trạng thái rỗng và "Trợ lý riêng"

**Files:**
- Modify: `packages/views/simple/team-page.tsx`, `team-page.test.tsx` (từ Task 3)
- Consumes: `agentListOptions(wsId)` (lọc agent không thuộc đội nào; dùng `squad_member` và `home_squad_id`, không tạo truy vấn mới nếu đã có)

- [ ] **Step 1: Test hỏng:** workspace không có đội → hiện thẻ đội mẫu đã chọn (Task 13) và nút "Thêm đội mẫu"; có agent không thuộc đội → mục "Trợ lý riêng" liệt kê, có nút "Giao việc", không có nút sửa.
- [ ] **Step 2: Cài.**
- [ ] **Step 3: Chạy** `pnpm --filter @delegora/views test -- simple/team-page`.
- [ ] **Step 4: Commit** `feat(simple): show assistants outside teams and an empty state`.

---

### Task 15: Banner kết nối máy trên Trang chủ đơn giản

**Files:**
- Modify: `packages/views/simple/home-page.tsx`
- Test: `packages/views/simple/home-page.test.tsx`
- Consumes: `runtimeListOptions` đã dùng ở trang chủ

- [ ] **Step 1: Test hỏng:** không có máy đang chạy → banner hiện, bấm mở hướng dẫn kết nối; có máy → không hiện; bỏ qua được (ghi nhớ trong phiên, không chặn).
- [ ] **Step 2: Cài.**
- [ ] **Step 3: Chạy** `pnpm --filter @delegora/views test -- simple/home-page`.
- [ ] **Step 4: Commit** `feat(simple): remind people to connect a machine without blocking`.

---

### Task 16: Checklist "Thiết lập công ty" không chặn (giao diện đầy đủ)

**Files:**
- Đọc trước: `packages/views/company/` (checklist 3/6) để xác định nó có chặn thao tác nào không.
- Modify (nếu xác nhận có chặn): các điểm chặn đó, và nút ẩn checklist.

- [ ] **Step 1: Kiểm tra** và ghi kết quả vào mô tả PR. Nếu checklist không chặn, không làm gì thêm trong task này.
- [ ] **Step 2: Nếu có chặn:** test hỏng cho việc đi tiếp khi chưa hoàn tất, rồi cài.
- [ ] **Step 3: Commit** (nếu có thay đổi) `feat(company): keep the setup checklist optional`.

---

### Task 17: Workspace mẫu chỉ đọc cho landing (làm sau cùng, tùy chọn)

**Files:** để người thi công quyết khi tới bước này (spec §10). Dữ liệu là dữ liệu tổng hợp, không dùng dữ liệu của khách. Mọi tên và ví dụ trong mã phải là dữ liệu giả.

- [ ] **Step 1: Chốt phạm vi** với chủ dự án trước khi viết mã (chi phí vận hành, nơi đặt, chính sách công khai dữ liệu).
- [ ] **Step 2: Thi công** theo kết quả Step 1, nếu được duyệt.

---

### Task 18: Vận hành: bật `managed_machine` (không phải thi công)

Đây là việc của người vận hành, không phải mã. Điều kiện nằm ở [fleet-runbook.md](fleet-runbook.md) §0 và §7 và [spec-phase2.md](spec-phase2.md) §7. Trước khi bật cho khách:

- [ ] Rà các mục mở ở runbook §0 (một số mục đã cũ, ví dụ driver Docker đã có từ `c858f832a2`). Ghi lại mục nào còn mở.
- [ ] Có số đo giai đoạn 1 để đặt trần.
- [ ] Máy chủ riêng, khóa API, tường lửa và trần đã kiểm.
- [ ] Rà soát pháp lý việc gửi dữ liệu cá nhân tới nhà cung cấp model.

Task 11 và 12 không phụ thuộc Task 18. Task 13 đến 15 dùng được khi có máy, và trong lúc chờ máy thì giữ trạng thái "Chờ máy" (D11, D13).

---

### Task 19: Kiểm tra cuối

- [ ] **Step 1:** `pnpm typecheck`, `pnpm lint`, `pnpm test` (chạy từ gốc repo).
- [ ] **Step 2:** `cd server && go test ./internal/featureflags/... ./internal/handler/...` (chạy riêng, không song song với test khác dùng chung CSDL).
- [ ] **Step 3:** `pnpm exec playwright test e2e/simple-mode.spec.ts`.
- [ ] **Step 4:** `git diff --check` và `git status` để xác nhận không có file ngoài phạm vi bị stage.
- [ ] **Step 5:** Báo cáo: lệnh nào đã chạy, kết quả; test nào đã đỏ từ trước (so với danh sách test đỏ đã biết); chưa kiểm được gì.

**Ghi chú:** plan này không tự push. Mỗi task commit riêng trên `main` theo quyết định của người dùng.
