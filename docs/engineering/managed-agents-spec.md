# Đặc tả: Managed Agents (agent do nhà vận hành cung cấp)

Kế hoạch triển khai: [managed-agents-plan.md](managed-agents-plan.md).

Đặc tả này mô tả hành vi kỹ thuật. Mọi giá trị kinh doanh (đơn giá, tỷ giá, hệ số, ngưỡng miễn phí, phí cố định) được cấu hình ngoài repo và không có giá trị mặc định trong mã. Nếu thiếu cấu hình, hệ thống không tính phí và không cho phép chuyển sang chế độ tính phí.

## 0. Mục tiêu và phạm vi

Nhà vận hành (operator) tạo agent do chính mình vận hành và cấp cho workspace của khách. Giai đoạn đầu agent miễn phí, sau đó bật tính phí theo từng agent. Nhà vận hành xem được doanh thu, chi phí model và lợi nhuận theo agent.

Trong phạm vi:
- Quản lý managed agent từ platform console.
- Không hiển thị model và thông tin runtime của nhà vận hành cho thành viên workspace.
- Giới hạn số task miễn phí theo workspace theo tháng.
- Tính phí theo task, ghi vào usage invoice có sẵn.
- Báo cáo doanh thu, chi phí và lợi nhuận theo agent theo kỳ.

Ngoài phạm vi: khách tự cung cấp model (BYOK) cho managed agent; marketplace; thay đổi gói `pro`, `business`, `enterprise`; tính phí trực tiếp theo token.

## 1. Khái niệm

- **Managed agent:** một dòng `agent` thuộc workspace khách, có thêm một dòng trong `managed_agent`. Không ghi đè `agent`.
- **Runtime của nhà vận hành:** một `agent_runtime` nằm trong chính workspace khách. Bắt buộc cùng workspace với agent (`server/internal/handler/agent.go`, nơi kiểm tra `runtime.WorkspaceID != in.WorkspaceID`). Một daemon có thể đăng ký runtime vào nhiều workspace (`ListWorkspaces` trong `server/internal/daemon/client.go`).
- **Chế độ tính phí (`billing_mode`):** `free` hoặc `metered`, đặt theo từng agent.

## 2. Yêu cầu chức năng

- **FR1.** Staff có quyền ghi tạo, sửa, tạm dừng, mở lại managed agent từ console. Mọi thao tác ghi đi qua API agent hiện có, dưới một thành viên vận hành. Console không ghi trực tiếp vào bảng `agent`.
- **FR2.** Khi tạo, chọn workspace khách, runtime của nhà vận hành trong workspace đó, model và cấu hình. Từ chối nếu runtime không online hoặc không cùng workspace.
- **FR3.** Ẩn với thành viên không phải staff vận hành: `model`, `custom_args`, `custom_env`, `mcp_config` của managed agent; `owner_id`, `device_info`, `metadata`, `provider` của runtime của nhà vận hành; trường `model` trong mọi endpoint usage (`runtime.go`, `dashboard.go`). Ẩn bằng cách trả giá trị rỗng. Không xóa trường JSON, để giữ tương thích API.
- **FR4.** Thành viên khách thấy agent có cờ `managed: true`. Không thấy thông tin nào khác về nguồn gốc agent.
- **FR5.** Giới hạn miễn phí: số task tối đa mỗi workspace mỗi tháng cho các managed agent ở `free`. Vượt giới hạn thì task bị từ chối với mã lỗi rõ ràng.
- **FR6.** Managed agent tính vào hạn mức agent của workspace khách (`planlimit.CountAgents`). Không có miễn trừ.
- **FR7.** Khi `metered`, mỗi task kết thúc của managed agent tạo đúng một bản ghi phí, idempotent theo `task_id`.
- **FR8.** Phí được cộng vào usage invoice của workspace bằng `internal/usage/invoicing.go`. Không tạo luồng thanh toán mới.
- **FR9.** Chuyển `free` sang `metered` chỉ có hiệu lực sau khi thông báo cho khách trước một số ngày cấu hình. Gửi email khi đặt lịch chuyển.
- **FR10.** Báo cáo theo agent theo kỳ trong console: doanh thu (trước VAT), chi phí model, chi phí hạ tầng (nhập tay), lợi nhuận, biên lợi nhuận. Kỳ đã đóng là snapshot, không tính lại.
- **FR11.** Task thất bại vẫn ghi chi phí model, nhưng phí tính cho khách bằng 0.

## 3. Quy tắc tính phí

Ký hiệu: `c_usd` là chi phí model của task (USD); `fx` là tỷ giá VND/USD có hiệu lực tại thời điểm task kết thúc; `k` là hệ số nhân; `floor` là giá sàn mỗi task (VND); `monthly_fee` là phí cố định mỗi agent mỗi tháng.

- `c_usd`: nếu provider báo `CostUSDTicks` thì dùng giá trị đó chia `10_000_000_000`. Nếu không thì tính từ bảng giá trong `platform-management/pricing/pricing.go` (`EstimateCostUSD`).
- `c_vnd = c_usd × fx`, được lưu tại thời điểm task kết thúc, không quy đổi lại khi báo cáo.
- Task thành công: `rated_vnd = max(floor, round_half_up(k × c_vnd))`.
- Task thất bại: `rated_vnd = 0`.
- Tổng phí kỳ = tổng `rated_vnd` + `monthly_fee` (nếu agent ở `metered` trong kỳ).
- Số tiền là trước VAT. VAT được cộng khi lập hóa đơn bằng `billing.WithVAT` (`platform-management/internal/billing/vat.go`).
- Lợi nhuận kỳ = tổng `rated_vnd` + `monthly_fee` − tổng `c_vnd` − chi phí hạ tầng.
- Biên lợi nhuận = lợi nhuận kỳ / (tổng `rated_vnd` + `monthly_fee`), khi mẫu số khác 0.

Giá trị thay đổi theo thời gian chỉ qua dòng mới có ngày hiệu lực, theo mẫu `plan_price_change` (`server/migrations/964_plan_price_change.up.sql`). Không sửa dòng cũ.

## 4. Mô hình dữ liệu

Không khóa ngoại, không cascade. Mọi index dùng `CREATE INDEX CONCURRENTLY`, mỗi index một file migration, đăng ký trong `server/cmd/migrate/main.go`. Số migration là số cao nhất hiện có cộng một, tại thời điểm rebase.

- `managed_agent`: `id`, `workspace_id`, `agent_id`, `runtime_id`, `billing_mode` (`free|metered`), `status` (`active|paused`), `free_task_cap`, `monthly_fee`, `metered_from` (null khi còn free), `created_by`, `created_at`, `updated_at`.
- `managed_agent_pricing`: `effective_from`, `fx_vnd_per_usd`, `k`, `floor_vnd`, `monthly_fee_vnd`, `notice_days`, `state` (`scheduled|active|superseded`).
- `managed_agent_task_charge`: `task_id` (khóa duy nhất), `workspace_id`, `agent_id`, `period` (`YYYY-MM`), `c_usd_ticks`, `c_vnd`, `rated_vnd`, `outcome` (`succeeded|failed`), `created_at`.
- `managed_agent_period`: `agent_id`, `period`, `revenue_vnd`, `model_cost_vnd`, `infra_cost_vnd`, `profit_vnd`, `status` (`open|closed`), `closed_at`. Khóa duy nhất `(agent_id, period)`.

Nguồn chi phí theo task là `task_usage` và rollup `task_usage_hourly`, đã có `agent_id` và `model`. Rollup có độ trễ, nên phí chỉ được chốt khi kỳ đóng.

## 5. Cờ tính năng

- `managed_agents`: bật đường tạo và gán managed agent. Mặc định tắt.
- `managed_agents_metering`: bật ghi phí theo task và phí cố định. Tách riêng để chạy giai đoạn miễn phí mà không ghi phí. Mặc định tắt.

Khi cờ tắt, không có dòng nào được ghi vào bảng mới và API hiện có trả đúng như trước.

## 6. Ràng buộc

- Runtime phải được đăng ký vào từng workspace khách. Kiểm tra giới hạn số runtime của gói.
- Thành viên vận hành là thành viên của workspace khách. Dùng một tài khoản vận hành chung, không gắn với cá nhân.
- Mọi endpoint đổi hành vi có schema zod và test response bị lỗi định dạng (`AGENTS.md`, API Compatibility).
- Luồng ghi mới khóa `agent` trước, sau đó các dòng liên quan theo quy tắc thứ tự khóa trong `AGENTS.md`. Không khóa `agent_runtime` trước `agent` mà không có test deadlock.
- Mở cho khách bên ngoài cần phê duyệt nội bộ trước. Quy trình phê duyệt nằm ngoài repo.
- Khi bật cho khách, cập nhật `apps/docs` ở mọi ngôn ngữ trong cùng PR. Không viết tài liệu công khai cho tính năng đang tắt (`AGENTS.md`).

## 7. Tiêu chí chấp nhận

- **AC-MA1.** Staff tạo managed agent từ console; agent xuất hiện trong workspace khách với `managed: true`.
- **AC-MA2.** Thành viên khách đọc agent và runtime: không thấy `model`, `custom_args`, `custom_env`, `owner_id`, `device_info`, `provider`; không thấy trường `model` trong endpoint usage.
- **AC-MA3.** Staff vận hành thấy đầy đủ các trường trên.
- **AC-MA4.** Task vượt giới hạn miễn phí trong tháng bị từ chối với mã lỗi rõ ràng.
- **AC-MA5.** Với `metered`, một task thành công tạo đúng một `managed_agent_task_charge`. Lặp lại không tạo thêm.
- **AC-MA6.** `rated_vnd` khớp công thức, với bảng test gồm biên, làm tròn .5, giá sàn và giá trị lớn không tràn int64.
- **AC-MA7.** Task thất bại có `rated_vnd = 0` và `c_vnd > 0`.
- **AC-MA8.** Đóng kỳ hai lần cho cùng kỳ không đổi số liệu. Đổi tỷ giá sau khi đóng kỳ không đổi snapshot.
- **AC-MA9.** Chuyển sang `metered` không có hiệu lực trước số ngày thông báo, và email thông báo được gửi đúng một lần.
- **AC-MA10.** Khi cờ tắt, không có dòng mới nào được ghi và API hiện có không đổi.

## 8. Ngoài phạm vi phiên bản này

BYOK của khách, agent nhiều model, chia sẻ doanh thu, giảm giá theo khối lượng, nhiều tiền tệ.
