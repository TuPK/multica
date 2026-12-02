# Giai đoạn 0: sửa giao diện hiện tại — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [x]`) syntax for tracking.

**Goal:** Gỡ các điểm vướng người không làm kỹ thuật gặp trong giao diện hiện tại, không đổi luồng.

**Architecture:** Sáu sửa nhỏ độc lập trong locales, views, catalog và docs. Logic gợi ý đội theo nghề là một hàm thuần trong `packages/core/`.

**Tech Stack:** React, TanStack Query, Vitest, Playwright, catalog generator (`pnpm catalog:*`).

**Spec:** [spec.md](spec.md) mục 5.

## Global Constraints

- Đọc [AGENTS.md](../../../AGENTS.md) trước khi sửa. Chuỗi mới có đủ mọi ngôn ngữ trong `SUPPORTED_LOCALES` (`en, zh-Hans, zh-Hant, ko, ja, fr, es, ru, vi`); tiếng Việt là mặc định.
- Commit nguyên tử, conventional, trên `main`. Không push, không mở PR vào `multica-ai/multica`. Không `git add -A`; chỉ thêm file của task.
- Chạy `pnpm catalog:build` trước `vitest`/`tsc` ngoài turbo.
- Người dùng nghề kỹ thuật và người chưa chọn nghề không thấy gì thay đổi ngoài sửa lỗi hiển thị.
- File fork mới đăng ký bằng `pnpm sync:register` (Task 6).
- Tài liệu và commit message viết theo mục "Public Repository Writing".

## Review Focus

1. Ngôn ngữ có từ dài (`ru`, `fr`) ở thanh bên: mọi nhãn vẫn hiện trọn (Task 1, e2e duyệt mọi ngôn ngữ).
2. Tài khoản có `role` lạ, `null` hoặc `other`: bộ chọn đội giữ nguyên như nay (Task 3).
3. Đội được gợi ý không còn trong catalog: bỏ qua, không vỡ (Task 3).
4. Cửa sổ hẹp có nhiều chip cùng lúc: cuộn ngang, không đè (Task 2).
5. Lệnh cài trong tài liệu cho người tự triển khai không được đổi thành lệnh đăng nhập cloud (Task 5).

---

### Task 1: Nhãn thanh bên hiện trọn

**Files:**
- Modify: `packages/views/locales/vi/layout.json` (khóa `rail.*`), và ngôn ngữ khác nếu e2e báo đỏ
- Test: `e2e/app-rail-labels-locales.spec.ts` (đã có)

**Interfaces:** không đổi khóa, chỉ đổi giá trị `rail.*`. Tên đầy đủ nằm ở `nav.*`, giữ nguyên.

- [ ] **Step 1: Chạy test hiện có để ghi nền**

Run: `make up C=api,web && pnpm exec playwright test e2e/app-rail-labels-locales.spec.ts`
Expected: FAIL với nhãn `vi` bị cắt. Nếu PASS thì dừng task, ghi lại vì sao production vẫn cắt (cỡ chữ, bản triển khai cũ) và báo người dùng.
Nếu `make up` không dựng được stack, ghi lỗi và chạy kiểm tra này trong CI (`.github/workflows/ci.yml` đã chạy spec này).

- [x] **Step 2: Rút ngắn nhãn `vi`**

`company: "Công ty"`, `hub: "Kho"`, `work: "Việc"`, `workflow: "Quy trình"`, `team: "Nhóm"`, `chat: "Chat"`, `autopilots: "Tự chạy"`, `docs: "Tài liệu"`. Nhãn nào test vẫn báo cắt thì thay bằng từ ngắn hơn cùng nghĩa.

- [ ] **Step 3: Chạy lại test**

Run: `pnpm exec playwright test e2e/app-rail-labels-locales.spec.ts` và `pnpm --filter @delegora/views exec vitest run locales`
Expected: PASS cả hai (parity và test "mỗi ngôn ngữ một bộ nhãn riêng").

- [x] **Step 4: Commit** `fix(views): fit Vietnamese rail labels inside their tiles`

### Task 2: Đầu trang Công ty không đè chữ khi hẹp

**Files:**
- Modify: `packages/views/company/components/company-pulse-strip.tsx`
- Test: `packages/views/company/components/company-pulse-strip.test.tsx`

**Interfaces:** `CompanyPulseStrip` giữ nguyên props.

- [x] **Step 1: Viết test hỏng**

```tsx
it("scrolls its chips instead of overlapping them in a narrow header", async () => {
  // render as the existing "chips" tests do, with two non-zero readings
  const strip = await screen.findByRole("group");
  expect(strip.className).toContain("overflow-x-auto");
});
```

- [x] **Step 2:** `pnpm --filter @delegora/views exec vitest run company-pulse-strip` → FAIL.
- [x] **Step 3:** Thêm `overflow-x-auto` và ẩn thanh cuộn cho cả hai khối bọc (khối `quiet` và khối `strip`), theo class ẩn thanh cuộn đang dùng trong `packages/ui/styles/`.
- [ ] **Step 4:** chạy lại → PASS. Chụp ảnh trang `/{slug}/company` ở rộng 375px để xác nhận không còn đè; nếu phần đè nằm ở hàng cha, sửa `min-w-0` ở đúng hàng đó trong cùng thư mục.
- [x] **Step 5: Commit** `fix(views): keep company header chips from overlapping`

### Task 3: Thêm nghề và gợi ý đội theo nghề

**Files:**
- Create: `packages/core/onboarding/professions.ts`, `packages/core/onboarding/professions.test.ts`
- Modify: `packages/core/onboarding/types.ts` (`Role`), `packages/core/onboarding/index.ts`
- Modify: `packages/views/onboarding/steps/step-about-you.tsx` và `.test.tsx`
- Modify: `packages/views/modals/squad-quickstart.tsx` và `.test.tsx`
- Modify: `packages/views/locales/*/onboarding.json` (`questions.role.*`), `packages/views/locales/*/modals.json` (`squad_quickstart.recommended_group`)

**Interfaces — Produces:**

```ts
// Role thêm: "teacher" | "real_estate" | "healthcare" | "shop_owner" | "accountant"
export function recommendedSquadTemplates(role: unknown): SquadTemplateId[];
```

- [x] **Step 1: Test hỏng cho hàm**

```ts
expect(recommendedSquadTemplates("teacher")).toEqual(["kv_education", "kv_teaching"]);
expect(recommendedSquadTemplates("real_estate")).toEqual(["kv_realestate"]);
expect(recommendedSquadTemplates("healthcare")).toEqual(["kv_health"]);
expect(recommendedSquadTemplates("shop_owner")).toEqual(["kv_ecom", "kv_fnb"]);
expect(recommendedSquadTemplates("accountant")).toEqual(["kv_accounting"]);
for (const role of ["engineer", "other", null, undefined, 42, "astronaut"])
  expect(recommendedSquadTemplates(role)).toEqual([]);
// mọi id trả về đều có trong SQUAD_TEMPLATES
```

- [x] **Step 2:** `pnpm catalog:build && pnpm --filter @delegora/core exec vitest run professions` → FAIL.
- [x] **Step 3:** Cài hàm: bảng tĩnh role → id, lọc theo `SQUAD_TEMPLATES`. → PASS.
- [x] **Step 4: Test hỏng cho onboarding** — trong `step-about-you.test.tsx`: bấm radio `/teacher/i` gọi `onChange({ role: "teacher", role_other: null, role_skipped: false })`.
- [x] **Step 5:** Thêm 5 lựa chọn trước `student`, icon: teacher `BookOpen`, real_estate `Building2`, healthcare `Heart`, shop_owner `Package`, accountant `ListChecks` (từ `@delegora/ui/icons`). Nhãn `vi`: Giáo viên, Môi giới bất động sản, Nhân viên y tế, Chủ cửa hàng / quán, Kế toán. `en`: Teacher, Real estate agent, Healthcare worker, Shop owner, Accountant. Dịch cho 7 ngôn ngữ còn lại. Đổi `role.other_placeholder` để không còn lấy giáo viên làm ví dụ.
- [x] **Step 6: Test hỏng cho quickstart** — mock `useAuthStore` trả `user.onboarding_questionnaire.role = "teacher"`: nhóm đầu tiên có tiêu đề `Suggested for you`, radio `kv_education` đang `aria-checked`, và đội đó chỉ xuất hiện một lần. Với `role = "engineer"`: không có nhóm gợi ý, mục chọn sẵn là `SQUAD_TEMPLATES[0]`.
- [x] **Step 7:** Trong modal, tách các đội được gợi ý lên một nhóm đầu và loại khỏi nhóm gốc; `templateId` khởi tạo là đội gợi ý đầu tiên nếu có. Khóa `squad_quickstart.recommended_group`: `vi` "Gợi ý cho bạn", `en` "Suggested for you".
- [x] **Step 8:** `pnpm --filter @delegora/views exec vitest run step-about-you squad-quickstart locales && pnpm typecheck` → PASS.
- [x] **Step 9: Commit** `feat(onboarding): add non-technical professions and suggest their squads`

### Task 4: Thẻ đội kế toán bỏ chữ kỹ thuật

**Files:**
- Modify: `catalog/squads/kv_accounting/template.json` (`description`, tăng `version`), `catalog/squads/kv_accounting/i18n/*.json` (`description`)

**Interfaces:** `charter.boundaries` giữ nguyên câu yêu cầu Bash và Python, vì đó là chỉ dẫn cho agent.

- [x] **Step 1:** Xóa vế yêu cầu Bash/Python khỏi `description` ở mọi file trên. `vi`: "Phụ trách tờ khai, hóa đơn, công nợ và khóa sổ, với số liệu được tính bằng công thức. Không lưu hồ sơ nào."
- [x] **Step 2:** `pnpm catalog:check && pnpm catalog:build && pnpm --filter @delegora/core exec vitest run catalog squads` → PASS. `rg -i "bash" catalog/squads/kv_accounting/i18n` → không kết quả.
- [x] **Step 3: Commit** `fix(catalog): describe the accounting squad in plain words`

### Task 5: Lệnh cài trong tài liệu cloud

**Files:**
- Modify: `apps/docs/content/docs/cloud-quickstart*.mdx`, `cli*.mdx`, `providers*.mdx`
- Không sửa: `self-host-quickstart*.mdx`, `self-hosting-ai*.mdx` (bộ cài hiện tự chạy `delegora setup` cho cloud và chưa có tùy chọn bỏ qua)

**Interfaces:** macOS/Linux `curl -fsSL https://delegora.io.vn/install.sh | sh`; Windows `irm https://delegora.io.vn/install.ps1 | iex`.

- [x] **Step 1:** Trong từng file, đọc đoạn quanh mỗi lệnh upstream; đoạn thuộc luồng cloud thì thay bằng lệnh trên, đoạn nói về tự triển khai thì giữ và ghi vào danh sách còn lại.
- [ ] **Step 2:** `rg "multica-ai/multica/main/scripts" apps/docs/content/docs/cloud-quickstart* apps/docs/content/docs/cli* apps/docs/content/docs/providers*` → chỉ còn các đoạn tự triển khai đã ghi.
- [x] **Step 3:** `pnpm --filter @delegora/docs typecheck && git diff --check` → sạch.
- [x] **Step 4: Commit** `docs: install the client from this deployment in cloud guides`

### Task 6: Kiểm tra cuối

- [x] `pnpm typecheck && pnpm lint && pnpm test` → PASS; lỗi đỏ sẵn trước thay đổi thì ghi riêng.
- [x] `pnpm sync:register`, sửa trường `why` cho đúng tên tính năng, rồi `pnpm sync:register --check` → không còn mục chưa đăng ký.
- [x] **Commit** `chore(sync): register the non-technical onboarding changes`

## Tiến độ (ghi khi thi công)

- Đã làm: Task 2 đến Task 6, và Task 1 trừ bước chạy e2e.
- Chưa làm, để sau:
  - Task 1, Step 1 và Step 3 (e2e `app-rail-labels-locales`): máy thi công không dựng được stack. `make up C=api,web` thử hai lần; API khởi động rồi bị dừng trong khoảng 0,2 giây bởi kiểm tra danh tính của `scripts/dev-env.sh` (`api_identity_matches`), và cổng pprof 6060 đang bị tiến trình khác giữ. Chạy trong CI sau khi push.
  - Task 2, Step 4 (ảnh 375px): chưa chụp vì cùng lý do. Chưa xác nhận bằng ảnh.
  - Task 5, Step 2: mục Installation của `cli*` dùng chung với luồng self-host. Bộ cài Delegora (`install.sh` / `install.ps1`) tự chạy `delegora setup` cho cloud và không có tùy chọn bỏ qua, nên đổi sang bộ cài này sẽ đưa người self-host vào đăng nhập cloud. Giữ lệnh upstream trong `cli*`, và `brew install multica-ai/tap/multica` cũng giữ vì repo không có tap Delegora. Cần quyết định: thêm tùy chọn bỏ qua setup vào bộ cài, hoặc tách mục Installation theo luồng.
  - Cùng vấn đề với bộ cài: `cloud-quickstart*` vẫn có dòng `delegora setup` sau lệnh cài, trong khi bộ cài đã tự chạy setup. Chờ quyết định ở trên.
- Task 2: `packages/ui/styles/` không có class ẩn thanh cuộn, nên dùng utility Tailwind trực tiếp trong `company-pulse-strip.tsx`.
- Task 3: `recommendedSquadTemplates` đọc bảng bằng `Map`, không bằng object, để role như `toString` không lọt vào bảng.
- Kiểm tra: `typecheck`, `lint`, `catalog:check`, `sync:register --check` xanh. Test từng gói xanh khi chạy riêng; chạy song song trên máy tải cao gây timeout ngẫu nhiên.
