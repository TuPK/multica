# Giai đoạn 3: kênh Zalo — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Nhận thông báo việc, trả lời và trò chuyện với trợ lý trong Zalo.

**Architecture:** Adapter `zalo` mới trên lớp kênh chat sẵn có (theo khuôn `telegram`), cộng một hàng đợi thông báo việc trung lập theo kênh theo khuôn `brief_delivery`.

**Tech Stack:** Go, sqlc, PostgreSQL, React, Vitest.

**Spec:** [spec-phase3.md](spec-phase3.md). Làm sau [plan-phase1.md](plan-phase1.md); không cần giai đoạn 2.

## Global Constraints

- Đọc [AGENTS.md](../../../AGENTS.md). Không khóa ngoại; index `CONCURRENTLY`, mỗi index một file, đăng ký trong `server/cmd/migrate/main.go`.
- Cờ `zalo_channel` mặc định tắt; không có `DELEGORA_ZALO_SECRET_KEY` thì tính năng tắt.
- Chỉ dùng Zalo Bot Platform chính thức. Mỗi tin tối đa 2000 ký tự. Không dùng nút bấm.
- Token bot mã hóa khi lưu, không bao giờ ghi vào log (token nằm trong đường dẫn URL: che trước khi ghi lỗi).
- Chuỗi mới đủ 9 ngôn ngữ. Màn hình dùng được ở 375px.
- Test không gọi Zalo thật. Code fork trong file fork; `pnpm sync:register` trước khi push.
- Test DB dùng CSDL test riêng.

## Review Focus

1. Lỗi mạng làm Zalo gửi lại cùng sự kiện: chỉ xử lý một lần (Task 2).
2. "xong 3" gõ không dấu, thừa khoảng trắng, hoặc kèm dấu câu: vẫn hiểu đúng; "xong rồi nhé" không số khi có nhiều việc: không đóng việc nào (Task 5).
3. Việc đổi trạng thái qua lại nhanh: không bắn nhiều tin giống nhau (Task 4).
4. Token bot bị đổi bên Zalo: cài đặt chuyển sang lỗi đọc được, không lặp gọi vô hạn (Task 1, 2).
5. Một người Zalo liên kết hai workspace: số việc và quyền không lẫn nhau (Task 5).

---

### Task 1: Bot API client và cài đặt

**Files:**
- Create: `server/internal/integrations/zalo/{api.go,config.go,install.go,binding.go}` và test
- Create: `server/migrations/<N>_issue_origin_zalo.up.sql` (thêm `zalo_chat` vào CHECK của `issue.origin_type`, giữ mọi giá trị hiện có)
- Create: `server/internal/handler/zalo_fork.go` và test; Modify: `server/cmd/server/router_fork.go`, route golden, `server/internal/featureflags/keys.go` (`ZaloChannel = "zalo_channel"`)

**Interfaces — Produces:**

```go
const TypeZalo channel.Type = "zalo"
type botAPI interface {
  GetMe(ctx context.Context) (Bot, error)
  SendMessage(ctx context.Context, chatID, text string) (messageID string, err error)
  GetUpdates(ctx context.Context, timeoutSecs int) (*Update, error)
  SetWebhook(ctx context.Context, url, secret string) error
}
```

HTTP theo mẫu route của Telegram: cài, liệt kê, gỡ, đổi liên kết tài khoản.

- [ ] **Step 1: Test hỏng:** token sai → lỗi người dùng đọc được, không lưu; token đang dùng ở workspace khác → bị từ chối; token lưu dạng mã hóa; lỗi HTTP không chứa token; cờ tắt hoặc thiếu khóa → 404 và tính năng không đăng ký; chỉ owner, admin cài.
- [ ] **Step 2–4:** FAIL, cài, PASS: `(cd server && go test ./internal/integrations/zalo ./internal/handler -run Zalo && go test ./cmd/migrate ./internal/migrations)`.
- [ ] **Step 5: Commit** `feat(zalo): install a workspace bot`

### Task 2: Nhận tin (webhook và polling) và trả lời

**Files:**
- Create: `server/internal/integrations/zalo/{zalo_channel.go,inbound.go,webhook.go,resolvers.go,sender.go,outbound.go,media.go}` và test
- Modify: `server/cmd/server/router.go` (một móc đăng ký, đặt phần thân trong file fork), route công khai webhook

**Interfaces — Produces:** `channel.Channel` và `channel.Notifier` cho `TypeZalo`; `Capabilities() == channel.CapText | channel.CapAttachment`; `POST /api/zalo/webhook/{installationId}`.

- [ ] **Step 1: Test hỏng:** secret sai hoặc thiếu → 403, không xử lý; secret đúng → 200 trước khi xử lý xong; thân yêu cầu quá 64 KiB bị từ chối; cùng `message_id` hai lần → một lần; tin chữ tạo lượt trò chuyện với Mika; ảnh được lưu như media; thoại, sticker, unsupported → trả lời mời gõ chữ; tin dài hơn 2000 ký tự được chia ở ranh giới dòng; người chưa liên kết nhận liên kết một lần; người chặn bot → `PermanentDeliveryError`; token hỏng → cài đặt đánh dấu lỗi, dừng vòng lặp.
- [ ] **Step 2–4:** FAIL, cài theo file tương ứng của `telegram/`, PASS: `go test ./internal/integrations/zalo ./internal/integrations/channel/...`.
- [ ] **Step 5: Commit** `feat(zalo): receive and answer messages`

### Task 3: Liên kết tài khoản và giao diện cài đặt

**Files:**
- Create: `apps/web/app/zalo/bind/page.tsx`, `packages/views/zalo/{bind-page.tsx,connect-steps.tsx,index.ts}` và test, `packages/core/zalo/{schema.ts,queries.ts}` và test
- Modify: `packages/core/api/{client.fork.ts}`, `packages/views/settings/components/channels-tab.tsx`, `packages/views/simple/home-page.tsx`, locales, route desktop theo cách Telegram đã làm
- Modify: `server/internal/handler/reserved_slugs.json` (`zalo`), chạy `pnpm generate:reserved-slugs`

- [ ] **Step 1: Test hỏng:** ba bước theo spec 5.2; dán mã sai hiện lỗi tại chỗ; câu thông báo dữ liệu đi qua Zalo hiện trước nút kết nối; cờ tắt thì không có mục nào; trang liên kết xử lý token hết hạn; phản hồi hỏng dạng không làm vỡ trang.
- [ ] **Step 2–4:** FAIL, cài, PASS: `pnpm --filter @delegora/core exec vitest run zalo && pnpm --filter @delegora/views exec vitest run zalo channels simple locales && pnpm typecheck`.
- [ ] **Step 5: Commit** `feat(zalo): connect a bot in three steps`

### Task 4: Hàng đợi thông báo việc

**Files:**
- Create: `server/migrations/<N>_job_notice.up.sql` và file index; `server/pkg/db/queries/job_notice.sql`
- Create: `server/internal/service/job_notice.go` và test
- Modify: nơi đăng ký job định kỳ (theo `brief_push`) và trình nghe `protocol.EventIssueUpdated`; dọn dữ liệu khi xóa workspace, tài khoản, issue

**Interfaces — Produces:**

```go
type JobMilestone string // "needs_you" | "done"
func (s *JobNoticeService) OnIssueStatus(ctx context.Context, issueID pgtype.UUID, status, category string) error
func (s *JobNoticeService) Deliver(ctx context.Context) error
// job_notice_delivery(id, workspace_id, issue_id, user_id, installation_id, milestone, ref_number, state, attempts, last_error, next_attempt_at, expires_at)
// job_notice_preference(workspace_id, user_id, enabled, include_summary)
```

Ánh xạ mốc giống `simpleTaskState` ở giai đoạn 1: `in_review`, `blocked` → `needs_you`; nhóm `done` → `done`.

- [ ] **Step 1: Test hỏng** (kiểm trên dòng của fixture, không trên tổng): chuyển sang `in_review` → một dòng; qua lại trong thời gian ngắn cùng mốc → không thêm; chuyển sang `done` → một dòng khác; người không yêu cầu việc, chưa liên kết, đã tắt, đã rời workspace → không có dòng; giãn cách 1, 2, 4, 8 phút rồi `failed`; giờ yên lặng → `deferred`; nội dung không quá 2000 ký tự, tóm tắt tối đa 3 dòng, bỏ khi người dùng tắt; xóa issue dọn dòng.
- [ ] **Step 2–4:** FAIL, cài, PASS: `go test ./internal/service -run JobNotice ./cmd/migrate ./internal/migrations`.
- [ ] **Step 5: Commit** `feat(channels): notify requesters when a job needs them or is done`

### Task 5: Trả lời XONG và SỬA

**Files:**
- Create: `server/internal/integrations/zalo/reply.go`, `reply_test.go`
- Create: `server/internal/service/job_reply.go` và test

**Interfaces:**
- Consumes: `job_notice_delivery.ref_number`.
- Produces:

```go
type Reply struct { Verb string /* "done" | "revise" */; Ref int /* 0 = không ghi số */; Note string }
func ParseReply(text string) (Reply, bool)
func (s *JobReplyService) Apply(ctx context.Context, binding channel.Binding, r Reply) (answer string, handled bool, err error)
```

- [ ] **Step 1: Test hỏng `ParseReply`:** `"XONG 3"`, `"xong  3."`, `"Xong"` → done; `"SỬA 3 thêm giá"`, `"sua 3 thêm giá"` → revise với note `"thêm giá"`; `"xong rồi nhé bạn"` → done, `Ref:0`; `"sửa"` không nội dung → revise, note rỗng; `"hôm nay thế nào"` → `false`.
- [ ] **Step 2: Test hỏng `Apply`:** mọi dòng bảng spec 5.4; số của người khác hoặc workspace khác → "không tìm thấy"; hết hạn → báo; người chỉ xem → từ chối; revise không nội dung → hỏi nội dung; sai quyền không đổi gì.
- [ ] **Step 3–4:** FAIL, cài, PASS. `handled=false` thì tin đi vào trò chuyện như thường.
- [ ] **Step 5: Commit** `feat(zalo): close or revise a job by replying`

### Task 6: Tùy chọn thông báo, trạng thái kênh, tài liệu, đầu cuối

**Files:**
- Modify: `packages/views/settings/` (bật tắt thông báo việc, bật tắt tóm tắt, lỗi gửi gần nhất), API tương ứng trong `zalo_fork.go`
- Create: `e2e/zalo-connect.spec.ts` (Bot API giả)
- Modify: `apps/docs/content/docs/channels*.mdx` chỉ khi cờ được bật mặc định; trước đó ghi lý do bỏ qua trong mô tả thay đổi

- [ ] **Step 1:** Test hỏng cho API và màn hình tùy chọn. Cài, PASS.
- [ ] **Step 2:** E2E: cài bot giả → liên kết → chuyển issue sang `in_review` → Bot API giả nhận đúng một tin → gửi webhook `XONG 1` → issue `done`.
- [ ] **Step 3:** Chạy thật với token bot thử do người vận hành cung cấp; ghi giới hạn tốc độ, mã lỗi, cửa sổ thời gian quan sát được vào spec mục 9. Không có token thì ghi là chưa chạy.
- [ ] **Step 4:** `make check`, `pnpm sync:register --check` → sạch.
- [ ] **Step 5: Commit** `test(e2e): cover the Zalo path`
