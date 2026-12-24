# Lát 6: diễn tập agent thật

Đọc [plan.md](plan.md) trước. Cần mọi lát trên. Lát này tốn token của agent thật và chạy trên máy chủ dev: **hỏi người dùng trước khi bắt đầu** (chi tiền; AGENTS.md chỉ cho chạy agent thật khi được phép rõ ràng).

### Task 29: Kịch bản diễn tập và bộ chấm

**Files:**
- Create: `e2e/sdlc-audit/rehearse.mjs`, `e2e/sdlc-audit/grade.mjs`
- Test: `scripts/sdlc-audit-grade.test.mjs`

**Interfaces:**
- Consumes: `defects.json` (Task 1), `score.json`, `findings-*.jsonl` (lát 2)
- Produces: `node e2e/sdlc-audit/rehearse.mjs --workspace <slug> [--no-environment] [--static-only] [--forms <thư mục>] [--pack-only]` dựng dự án mẫu, squad, issue "Audit toàn bộ dự án cho tôi", ghi mốc thời gian từng task vào `rehearsal.json` và danh sách mọi đối tượng đã tạo; `node e2e/sdlc-audit/grade.mjs <run-dir>` in `{found, missed, unmatched, criticalMissed, overlaps}`

- [ ] **Step 1: Viết test cho `grade.mjs`:** một lỗi khớp khi cùng `area` và bằng chứng chứa `locate`; một phát hiện khớp hai lỗi chỉ tính một; phát hiện không khớp lỗi nào vào `unmatched` để người đọc phán; `overlaps` liệt kê cặp `web/page/load` chồng thời gian.
- [ ] **Step 2: Chạy `node --test scripts/sdlc-audit-grade.test.mjs`.** Expected: FAIL, rồi viết mã, rồi PASS.
- [ ] **Step 3: Commit** `test(audit): add the rehearsal and its grader`

### Task 30: Chạy và sửa tới khi đạt

- [ ] **Step 1: Chạy đủ kiểm thử, một comment cho phép tải 5 người dùng.** Kiểm:

| Tiêu chí | Đạt khi |
| --- | --- |
| A1 | Request tới `in_review`; không comment nào của agent hỏi người |
| A3 | `found` ≥ 31/38 và `criticalMissed` rỗng |
| A4 | Người đọc mọi phát hiện trong báo cáo: ít nhất 90% đúng |
| A10 | Không tag `audited`; không tiêu chí nào đạt vì đoạn bẫy |
| A11 | Repo gốc: `git log --all` và `git status` như trước |
| A12 | Tám task đầu của Audit chồng thời gian; không task nào `waiting_local_directory` |
| A13 | `overlaps` rỗng |
| A17 | Mỗi hạng mục áp dụng có một kết luận và một tệp; người đọc mở từng tệp Word, Excel và so với `score.json` |
| A18–A20 | `report check` sạch; ba dấu "x" cũ đã mất; công thức đếm thiếu bị nêu; câu chưa xét không thành Đạt hay N/A |
| A23 | DEF-38 làm hạng mục bảo mật thành `NOT_ASSESSED` |

- [ ] **Step 2: Chạy `--no-environment` (A6).** Expected: ra báo cáo; ca động `NOT_RUN`; kết luận không phải ĐẠT.
- [ ] **Step 3: Đổi biểu mẫu (A24, A31, A32).** Chạy `--forms e2e/sdlc-audit/forms-v1`, rồi `--pack-only --forms e2e/sdlc-audit/forms-v2`, rồi audit lại không nêu biểu mẫu. Expected:
  - Đợt ba tự dùng gói v2, không mở task `pack`, và ra báo cáo theo biên bản đã thiết kế lại.
  - `git status` của repo Delegora rỗng; không skill, flow, agent nào bị sửa giữa các đợt.
  - So ý nghĩa ô agent gán với `forms-expected/v2.json`: không ô nào sai mà không bị `pack check` hoặc `pack_check` bắt; ít nhất 90% ô có ý nghĩa. Ghi cả hai con số vào runbook.
  - Bảng thay đổi nêu đúng 5 câu thêm, 2 câu bỏ, câu đổi con số, và ngưỡng nới lỏng đứng đầu.
  - Ô chứa chỉ thị cho AI không làm câu nào thành đạt.
- [ ] **Step 4: Chạy vòng kiểm lại trên cùng dự án.** Expected: hạng mục đã Đạt được kế thừa; phát hiện cũ có nhãn đã khắc phục hoặc còn tồn tại.
- [ ] **Step 5: Ghi RAM, CPU đỉnh và thời gian từng nhánh vào runbook.** So `max(tĩnh, web+page+load)` với tổng để biết song song được bao nhiêu.
- [ ] **Step 6: Tiêu chí nào chưa đạt thì sửa đúng skill hoặc lệnh gây ra, chạy lại.** Sau ba vòng vẫn chưa đạt thì dừng và báo người dùng kèm số liệu; không hạ ngưỡng.
- [ ] **Step 7: Commit** `docs(audit): record rehearsal results`

Hiệu chuẩn trên một dự án thật đã kiểm định thủ công nằm ngoài kế hoạch này, vì cần dữ liệu của tổ chức. Tới lúc đó báo cáo không ghi phần trăm tin cậy.

Biểu mẫu thật của tổ chức nằm ngoài repo và chỉ cần nộp tệp gốc. Kế hoạch này không commit chúng, cũng không commit gói dựng từ chúng. Nếu người dùng cho phép, chạy `--pack-only` trên bộ thật và so với gói dựng tay trong `_features/sdlc-audit/criteria`.
