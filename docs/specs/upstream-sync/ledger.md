# Sổ các lần sync upstream

Mỗi lần sync thêm một dòng. "Conflict gốc" là số file git báo chưa merge khi không có driver; "còn lại" là số file người phải giải sau khi dùng driver (`pnpm sync:simulate`, hoặc số thật nếu đã sync bằng quy trình mới). Chỉ ghi số đo được; để trống khi chưa biết.

| Ngày | Merge | Commit upstream | Conflict gốc | Còn lại | Giờ người | Mất tính năng sau sync | Ghi chú |
|---|---|---|---|---|---|---|---|
| 2026-11-22 | `e4f7bf2ad` | 588 | 301 | | | | sync #1, chưa mô phỏng với driver |
| 2026-11-22 | `7b6a1ab8f` | 53 | 97 | 29 (mô phỏng) | | 14 khóa `composio_mcp` ở locale bị bỏ, phát hiện và khôi phục sau | merge thật bỏ khóa này ở cả `en`; driver giữ |
| 2026-11-23 | `ce85c3b61` | 27 | 75 | 37 (mô phỏng) | | | |
| 2026-11-24 | `0ecf290b7` | 114 | 85 | 30 (mô phỏng) | | | sync #4 |
| 2026-11-24 | `25b62a720` | 36 | 27 (thật, sau driver) | 27 | | không | sync #5, lần đầu theo runbook; `squad_handoff.go` trùng đường dẫn nên bản fork đổi sang `*_fork.go`; fork đã gỡ telemetry nên bỏ `RecordHumanDelegation` khỏi `doc_task.go` |
| 2026-11-24 | sync #6 | 10 | 3 | 3 | | không | `task.go`: giữ `agentInSquad`, bỏ `RecordHumanDelegation` (telemetry đã gỡ); `vi` xóa khóa upstream đã bỏ |
| 2026-11-24 | sync #7 | 7 | 3 | 3 | | không (auto-merge của fork đưa sang hộp thoại Add mới của upstream) | upstream thiết kế lại màn hình Resources; thêm mục `worktree-auto-merge` vào hợp đồng |
| 2026-11-30 | sync #8 (`7fa880df5d`, sửa test `f36a426716`) | 111 | 67 | 67 (giải tay, không có driver) | | không ở kiểm tra hợp đồng (412 đạt); toàn bộ test Go và kiểm tra frontend đã xanh (trừ platform-console đỏ từ trước) | giải tay toàn bộ: `agent.go` và `pat_cache.go` ghép 3 chiều rồi sửa; 2 test/route của upstream bị đổi theo fork (xem ghi chú).  Đã xử lý hai test đỏ: thêm 11 dòng `usd` vào bảng tiền tệ (todo) và đối chiếu người được giao thay vì người được thiết lập sẵn trong `TestBacklogPromotionEnforcesInvokePermission`. Mất tính năng: không ghi nhận. Đã bỏ test upstream `issue_workflow_stale_handler_test.go` vì cần endpoint project-workflow của upstream mà fork chưa có. |
| 2026-11-30 | sync #9 (`437fb61edc`) | 1 | 0 | 0 | | không | sync của một commit (`78fb71705e`, bỏ 291 khóa locale không còn được đọc); khóa `vi` tương ứng bị bỏ theo vì kiểm tra parity cấm `vi` có khóa `en` không có; không có mã fork nào đọc khóa đã bỏ (quét token toàn cây fork) |

Số "còn lại" của ba dòng cuối là mô phỏng bằng driver trong repo (`pnpm sync:simulate --merge <commit>`), không phải số lúc đó người giải.
