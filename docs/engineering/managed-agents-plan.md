# Kế hoạch triển khai: Managed Agents

Đặc tả: [managed-agents-spec.md](managed-agents-spec.md). Đây là các bước có thứ tự, kiểm được. Mỗi bước là một commit nguyên tử theo conventional commits.

## 0. Quy ước

- **Thứ tự:** Pha 1 (agent miễn phí quản lý từ console) → cổng G-P1 → Pha 2 (tính phí và báo cáo lợi nhuận).
- **Cổng:**
  - **G-P1:** pilot một workspace; AC-MA1 đến AC-MA4 và AC-MA10 đạt.
  - **G-P2:** pilot tính phí một workspace trong ít nhất một chu kỳ; so chi phí ghi nhận với hóa đơn của provider trước khi chọn giá trị cấu hình cho GA.
  - **G-LEGAL:** phê duyệt nội bộ trước khi mở cho khách bên ngoài. Không chặn viết mã và chạy nội bộ.
- **Test trước:** mỗi bước ghi test phải đỏ trước khi sửa, rồi mới xanh.
- **Cơ sở dữ liệu:** chỉ dùng DSN của cơ sở dữ liệu test được cấp tường minh. Không chạy migration hay test DB trên cơ sở dữ liệu dùng chung hoặc cơ sở dữ liệu của môi trường chạy. Nếu không có DSN test, chạy các test không cần DB và báo cáo phần DB bị bỏ qua.
- **Lệnh chuẩn** (xem `docs/engineering/platform-management-plan.md` mục 0.1):
  - `[GN]` `( cd server && go test -count=1 <gói> -run '<mẫu>' )`
  - `[M]` `DATABASE_URL='<dsn-test>' bash scripts/require-test-database.sh && ( cd server && DATABASE_URL='<dsn-test>' go run ./cmd/migrate up )`
  - `[PD]` `DATABASE_URL='<dsn-test>' bash scripts/require-test-database.sh && ( cd platform-management && DATABASE_URL='<dsn-test>' go test -count=1 -p 1 ./internal/<gói>/... -run '<mẫu>' )`
  - `[PG]` `( cd platform-management && go build ./... && go vet ./... && go test -count=1 ./... -run '<mẫu>' )`
  - `[PQ]` `( cd platform-management && sqlc generate )`
  - `[PW]` `pnpm --filter @multica/platform-console exec vitest run <mẫu>`
  - `[T]` `pnpm typecheck && pnpm lint && pnpm test`
- **Dữ liệu trên môi trường chạy:** chỉ khi có cho phép rõ ràng, và ghi lại mọi object đã tạo.
- **Công khai repo:** không đưa giá trị kinh doanh vào mã, test fixture, comment, PR hay commit message. Giá trị cấu hình trong test dùng số giả, ghi rõ là giả.

## Pha 1: agent miễn phí quản lý từ console

**M1. Bảng `managed_agent` và cờ `managed_agents`.** `[M]` `[GN]`
- File: migration bảng (một file), mỗi index đồng thời một file; `server/cmd/migrate/main.go` (đăng ký dọn index INVALID); `server/internal/featureflags/keys.go` (cờ `managed_agents`, mặc định tắt).
- Test: migration lên và xuống; cờ mặc định tắt.
- Xong khi: `go test ./cmd/migrate ./internal/migrations` xanh.

**M2. Che trường cho thành viên không phải staff.** `[GN]`
- File: `server/internal/handler/agent.go` (`AgentResponse`), `server/internal/handler/runtime.go` (`AgentRuntimeResponse`, các struct usage), `server/internal/handler/dashboard.go`.
- Test trước: bảng golden với hai góc nhìn trên cùng một managed agent (thành viên khách và staff vận hành), kiểm từng trường theo AC-MA2 và AC-MA3. Kèm test agent thường để chắc hành vi không đổi.
- Xong khi: AC-MA2 và AC-MA3 xanh; agent thường trả đúng snapshot JSON cũ.

**M3. Dịch vụ tạo managed agent.** `[GN]` `[D]`
- File mới trong `server/internal/service/` (ví dụ `managed_agent.go`). Gọi lại API tạo agent có sẵn, không sao chép logic.
- Kiểm: runtime cùng workspace; runtime online; quyền dùng runtime (`canUseRuntimeForAgent`); cờ bật.
- Thứ tự khóa: `agent` trước, rồi `lock_task_owner_rows`. Không khóa `agent_runtime` trước `agent` trong đường này.
- Test: tạo thành công; sai workspace bị từ chối; runtime offline bị từ chối; cờ tắt trả 404.

**M4. Giới hạn miễn phí.** `[GN]` `[D]`
- Đọc cơ chế quota hiện có (`planlimit`, các gate trong `server/internal/service`) và thêm một gate `managed_agent_tasks` theo cùng mẫu.
- Test: task vượt giới hạn trong tháng bị từ chối (AC-MA4); reset đầu tháng UTC; hai workspace độc lập.

**M5. Kiểm chứng một daemon phục vụ nhiều workspace.** Vận hành.
- Dùng daemon trên máy nhà vận hành đăng ký vào hai workspace; kiểm task của mỗi workspace đi đúng runtime.
- Nếu không ổn, dừng và báo lại trước khi làm M3.

**M6. Endpoint nền tảng.** `[PD]` `[PQ]`
- File: `platform-management/queries/managed_agent.sql`; route mới trong `platform-management/internal/console/handler.go`; handler trong `platform-management/internal/console/managed_agents.go`; action staff trong `platform-management/internal/staff/`.
- Route: `GET/POST /api/platform/managed-agents`; `GET/PATCH /api/platform/managed-agents/{id}`; `POST .../{id}/pause`; `POST .../{id}/resume`.
- Ghi audit cho mọi thao tác ghi (`platform-management/audit/audit.go`).
- Test: quyền theo vai trò; mọi thao tác ghi có audit; method sai trả 404 như các route khác.

**M7. Màn hình console.** `[PW]` `[PG]`
- File: `platform-management/console/src/screens/ManagedAgents.tsx`, `ManagedAgents.test.tsx`; đăng ký trong `App.tsx`.
- Gồm: danh sách, form tạo (workspace, runtime, model, cấu hình), tạm dừng và mở lại.
- Test: render; tạo; tạm dừng. Vai trò chỉ đọc không thấy thông tin model.
- Nếu thêm mục điều hướng: test bắt đầu từ nút điều hướng, bấm, và kiểm một phần tử đặc trưng của màn hình đích.

**M8. Kiểm thử end-to-end.** `[T]` và `e2e/platform/` (dùng `TestApiClient`). Chỉ chạy trên môi trường có cho phép.
- Kịch bản: tạo managed agent → thành viên khách thấy trường đã che → giao task → vượt giới hạn → tạm dừng.

## Pha 2: tính phí và báo cáo lợi nhuận

**B1. Bảng phí, bảng giá và bảng kỳ.** `[M]` `[PD]` `[PQ]`
- File: migration `managed_agent_task_charge`, `managed_agent_pricing`, `managed_agent_period`; index đồng thời mỗi file một migration; đăng ký trong `cmd/migrate/main.go`; truy vấn trong `platform-management/queries/`.
- Test: khóa duy nhất `task_id`; khóa duy nhất `(agent_id, period)`; không có khóa ngoại.

**B2. Hàm định giá thuần.** `[PG]`
- Hàm tính `rated_vnd` và phí cố định từ `c_usd_ticks`, `fx`, `k`, `floor`. Không đọc DB. Làm tròn theo `round_half_up` như `platform-management/internal/usage/rating.go`.
- Test: bảng biên theo AC-MA6, gồm làm tròn .5, giá sàn và giá trị lớn.
- Thiếu bất kỳ giá trị cấu hình nào thì trả lỗi, không trả 0.

**B3. Ghi phí theo task.** `[GN]` `[D]`
- Hook khi task kết thúc, sau khi daemon ghi `task_usage` (`server/internal/handler/daemon.go`, nơi gọi `CaptureTaskUsage`). Ghi một `managed_agent_task_charge` theo `task_id`.
- Task thất bại: `rated_vnd = 0`, vẫn ghi `c_vnd` (AC-MA7).
- Chỉ chạy khi cờ `managed_agents_metering` bật (AC-MA10).
- Test: lặp lại không tạo thêm dòng (AC-MA5); cờ tắt không ghi gì.

**B4. Đóng kỳ và phát hành dòng usage.** `[PD]`
- Việc nền đăng ký theo cách của `platform-management/internal/jobs`. Đóng kỳ: tổng hợp, ghi `managed_agent_period`, thêm dòng usage cho workspace qua `internal/usage/invoicing.go`.
- Tỷ giá và hệ số lấy theo `effective_from` của kỳ, không theo thời điểm chạy.
- Test: lũy đẳng khi chạy hai lần (AC-MA8); gọi thẳng handler hai lần.

**B5. Chuyển `free` sang `metered`.** `[PD]` `[GN]`
- Đặt `metered_from` = hôm nay + số ngày thông báo; gửi email qua `internal/mailer` (AC-MA9). Việc nền kích hoạt khi đến ngày, không cần người duyệt.
- Test: không có hiệu lực trước số ngày thông báo; email gửi đúng một lần.

**B6. Báo cáo lợi nhuận.** `[PD]` `[PW]`
- API: `GET /api/platform/managed-agents/{id}/margin?period=` và `GET /api/platform/managed-agents/margin?period=`.
- Console: bảng theo agent (doanh thu trước VAT, chi phí model, chi phí hạ tầng, lợi nhuận, biên).
- Test: kỳ đã đóng là snapshot; kỳ đang mở được đánh dấu là chưa chốt.

**B7. Pilot tính phí.** Vận hành.
- Chạy một workspace ít nhất một chu kỳ; so chi phí ghi nhận với hóa đơn của provider. Ghi lại sai lệch. Chọn giá trị cấu hình theo số đo (G-P2).

**B8. Tài liệu khi bật cho khách.** `[T]`
- Cập nhật `apps/docs` ở mọi ngôn ngữ trong cùng PR. Nếu có biến môi trường mới, kiểm `apps/docs/lib/env-var-coverage.test.ts`.

## Rủi ro tiến độ

- Chặn lớn nhất không phải kỹ thuật mà là G-LEGAL.
- M5 kiểm chứng sớm nhất. Nếu một daemon không chạy ổn với nhiều workspace, dừng và quay lại thiết kế.

## Chưa kiểm chứng

- Số migration tiếp theo và số dòng code tham chiếu (có thể đã lệch).
- Hành vi thật của daemon với nhiều workspace (M5).
- Cách hóa đơn điện tử hiển thị dòng phí mới.
