# Baseline trước khi đưa kiểm soát từ prompt vào công cụ

Trạng thái: đo xong, chỉ đọc. Đặc tả: [spec.md](spec.md). Kế hoạch: [plan.md](plan.md), Task 2.
Ngày đo: 2026-12-09. Nguồn: CLI `delegora` (chỉ lệnh đọc: `project list`, `issue list`, `issue get`, `issue runs`,
`issue timeline`, `issue comment list`, `issue usage`) trên production, và `harness-metrics.mjs` của commit
`100a9cb9e5` (`metric_version` 3).

Ba dự án được gọi là P1, P2, P3 (theo thứ tự trong spec). Chỉ số tổng hợp, không có tên người dùng, tên dự án, ID
workspace hay issue, log hay host.

## 1. Bảng số đo (`harness-metrics`)

| Số đo | P1 | P2 | P3 |
| --- | --- | --- | --- |
| Issue đo / đã giao (`done`) | 67 / 36 | 99 / 14 | 235 / 130 |
| M2 tỷ lệ đạt ngay lần đầu | 67% | 50% | 90% (129 issue) |
| M3 run mỗi issue giao (median / p90) | 5 / 11 | 10 / 26 | 2 / 13 (129 issue) |
| M3 run lỗi do agent | 1 | 2 | 3 |
| M3 run lỗi do nền tảng hoặc provider | 0 | 1 | 0 |
| M5 block mỗi issue | 0,19 | 0,25 | 0,26 |
| M5 số lần chuyển sang `blocked` | 14 | 25 | 80 |
| M6 thời gian chu kỳ, giờ (median / p90) | 0,6 / 2,2 | 2,5 / 10,2 | 0 / 5,2 (129 issue) |
| M7 block do harness | 0 | 3 | 4 |
| M10 run im lặng (giới hạn trên, xem mục 3) | 22 | 20 | 26 |
| M11 block có đáp án trước | 0 | 0 | 0 |
| M1 giai đoạn harness: issue / run | 2 / 5 | 1 / 2 | 1 / 2 |
| M9 smoke: đạt / lỗi / chưa rõ | 0 / 0 / 1 | 0 / 0 / 1 | 0 / 0 / 0 |

Phân loại block (M5), số lần:

- P1: environment 2, design 2, review-capacity 2, verification 1, requirement 1, security 1, defect 4.
- P2: requirement 9, design 8, environment 4, capability 3, review-capacity 1.
- P3: irreversible 15, design 14, environment 7, ux 6, requirement 5, tooling 3, security 3, capability 2, verification 2,
  review-capacity 2, rework-loop 1, defect 1.

Cả ba dự án chưa có `Harness:` fingerprint hợp lệ trên comment đầu của Lead, nên `harness-metrics` đưa phần lớn issue
vào nhóm `unknown`. Một issue của P3 có fingerprint không chuẩn, tách thành nhóm riêng. Số trong bảng là số của nhóm
`unknown` (với P3, số đã cộng thêm nhóm 1 issue).

M4 (token) không đo được: lệnh `issue usage` trả `unreported_task_count` bằng số run, nghĩa là runtime không báo số
token. Đã kiểm trên một issue của P1; các run còn lại chưa kiểm.

## 2. Giả thuyết A2: lượt Secretary chạy sau khi QA đã chuyển issue sang Done

Giả thuyết: khi QA (agent khác người làm) đưa issue `qa → done`, platform vẫn giao một verification task cho Secretary,
nên Secretary kiểm lại lần hai và thường không làm gì.

Cách kiểm: không có quyền truy cập cơ sở dữ liệu production, nên không chạy truy vấn SQL của kế hoạch. Thay vào đó:

1. Lấy toàn bộ run của 401 issue của ba dự án (lệnh đọc `issue runs`).
2. Lấy lịch sử đổi trạng thái của từng issue (lệnh đọc `issue timeline --activity-only --action status_changed`).
3. Với mỗi issue có lần `→ done` cuối cùng do một agent thực hiện từ trạng thái `qa`, đếm các run của Secretary bắt
   đầu sau lần chuyển đó (cho phép lệch 2 phút).
4. Với các run đó, đọc comment của issue và tìm comment có `source_task_id` bằng id của run.

| Số đo | P1 | P2 | P3 | Tổng |
| --- | --- | --- | --- | --- |
| Issue hoàn tất bằng `qa → done` của agent | 36 | 14 | 32 | 82 |
| Run Secretary trong toàn bộ dữ liệu | 59 | 56 | 208 | 323 |
| Run Secretary bắt đầu sau `qa → done` | 35 | 14 | 31 | 80 |

Trong 80 run đó: 76 có comment của chính run, 4 không có comment nào. Trong 76 comment, 50 nói rằng issue đã xong hoặc
không còn việc (đếm bằng từ khóa, số gần đúng).

**Kết luận: CONFIRMED (suy ra từ dữ liệu run và thời điểm, chưa đối chiếu được trường `durable_kind` của task).**
Có 80 lượt Secretary trên 82 issue đi `qa → done`, gần một lượt mỗi issue, và phần lớn lượt đó chỉ nói issue đã xong.
Điểm yếu của cách đo: CLI không cho thấy marker verification của task, nên liên kết run–verification dựa vào thời điểm
và nguồn giao việc. Nếu có quyền đọc bảng `agent_task_queue`, cần chạy truy vấn của kế hoạch để chốt số này.

## 3. Ghi chú và giới hạn

- **M10 là giới hạn trên.** Timeline của CLI không có trường `task_id`, nên run chỉ đổi trạng thái bị tính là im lặng.
  `harness-metrics` ghi chú điều này trong mục "Approximate". Comment có `source_task_id` nên liên kết được chính xác.
- **M10 theo agent** trong bản CLI hiện tại chỉ có id agent (run không kèm tên), nên không đưa vào tài liệu này.
- **Chưa đo** "lượt Lead không bình luận mỗi request": cần nhóm issue theo request, mà dữ liệu CLI hiện không có.
  Theo tên role (đối chiếu riêng), gần như toàn bộ M10 của P1 và P2 là lượt của SDLC Lead, và 23 trong 26 của P3.
- **Sent-back do môi trường mỗi epic** (mục 4 của spec): chưa đo theo epic. Số block phân loại `environment` là 2, 4 và
  7 cho P1, P2, P3.
- Số mẫu nhỏ (14 issue giao được ở P2). Các số là mô tả, không phải bằng chứng nguyên nhân.

## 4. Bổ sung (2026-12-09): hai số còn thiếu của mục 4 trong spec

Nguồn như trên: chỉ lệnh đọc của CLI (`project list`, `issue list`, `issue runs`, `issue timeline --activity-only`,
`issue comment list`, `agent list`) trên 408 issue của ba dự án (70 / 100 / 238). Phân tích bằng script tạm, không đưa
vào repo. Số liệu dưới đây thay phần "Chưa đo" của mục 3 cho hai chỉ số này.

### 4.1. Lượt Lead không bình luận mỗi request

**Cách đo.** Lấy run đã kết thúc (`completed` hoặc `failed`) của các agent Lead SDLC, gắn vào issue của run (`issue_id`).
Một run là "không bình luận" khi không có comment nào của issue mang `source_task_id` bằng id run. Một run là "im lặng"
khi, ngoài việc đó, Lead không có hoạt động nào thay đổi gì trong khoảng thời gian chạy (từ lúc bắt đầu trừ 2 giây tới
lúc xong cộng 5 giây): không đổi trạng thái, không đổi người nhận, không tạo issue. Các dòng hoạt động do hệ thống
ghi quanh mọi run (`wakeup_checkin`, `task_completed`, `squad_leader_evaluated`, `task_failed`) không tính. Request là
issue mà run chạy trên đó.

| Số đo | P1 | P2 | P3 |
| --- | --- | --- | --- |
| Run Lead đã kết thúc | 106 | 115 | 208 |
| Không bình luận (tổng) | 27 | 24 | 29 |
| Im lặng (tổng) | 27 | 21 | 28 |
| Request có ít nhất một run im lặng | 1 | 1 | 3 |
| Im lặng mỗi request, median (chỉ request có run im lặng) | 27 | 21 | 9 |
| Im lặng mỗi request, lớn nhất | 27 | 21 | 15 |

Mọi run im lặng nằm trên request mà Lead tự đánh thức định kỳ (đúng với giả thuyết A1). Các issue còn lại có 0.
Nếu lấy mẫu số là mọi issue có từ 5 run Lead trở lên (2 / 8 / 13 issue), median là 13,5 / 0 / 0, nên con số "mỗi
request" phụ thuộc cách chọn mẫu số. Khi đo lại, dùng cùng cách chọn như bảng trên (request có ít nhất một run im lặng)
và đối chiếu thêm tổng.

Giới hạn:

- Khoảng thời gian là phép gần đúng. Hai run của cùng một Lead chạy chồng nhau sẽ che nhau, và timeline của CLI không có
  `task_id`.
- 2 run Lead chưa kết thúc bị bỏ qua. 1 run `failed` của P3 được tính vào số im lặng.
- Chỉ đo agent tên "SDLC Lead…". Squad khác không nằm trong số này.
- "Request" ở đây là issue có run, không phải request gốc theo cây issue: phần lớn story không có `parent_issue_id`,
  nên không nhóm theo cây được.

### 4.2. Sent-back do môi trường mỗi epic

**Cách đo.** Epic được suy ra từ tiền tố tiêu đề (`[E14/…]`, `[E26.5]`, `[<mã issue>] …`, `[Unblock <mã>]`), nếu không
có thì từ issue cha. Số nhóm epic: 24 / 45 / 24. Một số issue không gán được vào epic nào (P3 có 1 blocker
`environment` và 9 lần sent-back nằm ngoài epic). Hai số đo:

1. Blocker class `environment`: số comment có dòng `Blocker-class: environment`.
2. Sent-back do môi trường: lần chuyển `qa → in_progress` hoặc `in_review → in_progress` mà comment kèm theo (cùng tác giả,
   trong khoảng 2 phút trước đến 30 phút sau lần chuyển) nêu nguyên nhân môi trường (tải máy, chạy song song, server hoặc
   build cũ, cổng bận, flag tắt). Bộ lọc từ khóa cho ứng viên, sau đó đọc tay toàn bộ 42 lần sent-back để loại nhầm.

| Số đo | P1 | P2 | P3 |
| --- | --- | --- | --- |
| Số nhóm epic | 24 | 45 | 24 |
| Blocker `environment` (tổng, không kể issue ngoài epic) | 3 | 5 | 7 (8 kể cả ngoài epic) |
| Epic có ít nhất một blocker `environment` | 2 | 3 | 2 |
| Sent-back `qa` hoặc `in_review` về `in_progress` (tổng) | 16 | 7 | 19 |
| Trong đó do môi trường (đọc tay) | 3 | 2 | 1 |
| Epic có sent-back do môi trường | 1 | 2 | 1 |
| Median mỗi epic (cả hai số đo) | 0 | 0 | 0 |

Phần lớn sent-back (36 trên 42) là lỗi mã hoặc thiếu bằng chứng do Developer sửa; không phải môi trường. Với P1, ba lần
sent-back do môi trường là ba vòng review của cùng một story có test không ổn định khi máy bận. Số P2 gồm một epic có
e2e hết giờ khi tải máy 20–26 trên 12 nhân và một epic có e2e đỏ khi chạy song song theo cấu hình mặc định.

Giới hạn:

- Mẫu rất nhỏ: tổng cộng 16 blocker `environment` (15 trong epic) và 6 sent-back do môi trường trên ba dự án. Một epic đổi 1 đơn vị đã
  đổi median hay tỷ lệ. Mục tiêu "giảm ≥ 50%" nên so tổng trên cùng số epic, không so median.
- Phân loại sent-back đọc tay, một người, không có người thứ hai kiểm. Comment của reviewer và QA thường nêu nguyên nhân
  ở nhiều chỗ; bộ lọc có thể bỏ sót chỗ không dùng từ khóa.
- Hai số đo có thể trùng nhau (một lần sent-back do môi trường có thể sinh ra một blocker); không cộng gộp.
- Nhóm epic suy ra từ tiêu đề nên P3 (nhóm theo mã request) khác nghĩa với P1 và P2 (nhóm theo mã epic).
- Dòng thời gian của một số issue có thể bị cắt; thiếu sent-back thì số đo thấp hơn thực tế.
