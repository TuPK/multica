# Giám sát dự án không tốn token: đặc tả

Trạng thái: đã duyệt cả hai bước (2026-12-24). Code của hai bước đã xong, hai flag mặc định tắt, chưa đưa lên production. Kế hoạch: [plan.md](plan.md).
Ngày: 2026-12-24, trên HEAD `c1bce859a9`.
Ngôn ngữ: tiếng Việt. Định danh, đường dẫn, lệnh, tên bảng và tên trường giữ nguyên tiếng Anh.
Quy ước: "(mới)" là đề xuất, chưa tồn tại. "Người" là thành viên workspace; "Lead" là agent trưởng squad.

## 1. Mục tiêu

1. **Không tốn token để kiểm tra.** Server tự kiểm tra bằng SQL. Agent chỉ chạy khi có việc kẹt mà cần agent xử lý.
2. **Dự án không treo mà không ai biết.** Với dự án đang được giám sát, mọi issue chưa xong luôn ở một trong ba trạng thái:
   - có lý do sống đã kiểm chứng (đang chạy, hoặc đang chờ một thứ chắc chắn sẽ tới);
   - đang chờ người, và người đó được nhắc;
   - bị coi là kẹt, và đang được xử lý theo thang ở mục 6.

Điểm mấu chốt: hệ thống **không liệt kê các kiểu kẹt**. Nó liệt kê các lý do được phép đứng yên. Issue nào không chứng minh
được lý do thì là kẹt, kể cả kiểu kẹt chưa ai nghĩ tới.

**Ngoài phạm vi**
- Lọc mọi lịch đánh thức do người hoặc agent tự đặt (hướng B): lịch đó có thể dùng để xem log, web hoặc CI, chặn nhầm là mất việc.
- Tóm tắt session trước khi chờ quota, và ngưỡng nén ngữ cảnh. Lượt chạy tiếp vẫn giữ nguyên ngữ cảnh.
- Issue không thuộc dự án nào.
- Đánh giá chất lượng kết quả. Reviewer và QA vẫn làm việc đó.

**Không được để xảy ra**
- Đánh thức agent khi mọi thứ bình thường, hoặc chỉ để hỏi "có gì mới không".
- Báo nhầm nhiều tới mức người dùng bỏ qua thông báo.
- Chạy lại việc mà người vừa chủ động dừng.

## 2. Hiện trạng

Điều kiện `stalled` (`server/internal/service/issue_wakeup_stalled_fork.go`) kiểm tra bằng SQL, không tốn token. Nhưng nó chỉ chạy
khi Lead đăng ký, và còn các lỗ hổng sau.

| # | Lỗ hổng | Bằng chứng |
| --- | --- | --- |
| G1 | Issue từng có blocker bị ẩn mãi: rule `blockers_done` vẫn `enabled` sau khi đã mở khóa | Test tạm: không phát hiện |
| G2 | Lượt chạy bị hoãn nhiều ngày vẫn tính là đang hoạt động | Test tạm, hoãn 135 giờ: không phát hiện |
| G3 | Issue xếp hàng sau một issue chưa từng chạy: cả chuỗi đứng yên | Test tạm: không phát hiện |
| G4 | Issue gốc mang rule bị loại khỏi phép kiểm tra | Test tạm: không phát hiện |
| G5 | Mỗi tập kẹt chỉ báo một lần. Lead xử lý hỏng thì không có lần hai | `TestStalledRuleWakesOncePerStalledSet` |
| G6 | Issue giao cho người bị coi là kẹt, đánh thức Lead vô ích | Test tạm: báo kẹt |
| G7 | Rule hết hạn sau 336 giờ, dừng sau 20 lần, hoặc bị tắt; Lead quên đăng ký thì không có giám sát | Đọc code và skill |
| G8 | Lượt đánh thức xếp hàng trên runtime đã chết không bao giờ hết hạn (`ExpireStaleQueuedTasks` bỏ qua lượt có `wakeup_id`) | Đọc code |
| G9 | Lượt `shadow` và `verification` được tính là đang hoạt động, dù lượt `shadow` có thể nằm hàng đợi mãi | Đọc code |

Hai chỗ đang tốn token để kiểm tra:
- `planning-squad-lead` đăng ký đánh thức mỗi 2 giờ (12 lượt mỗi ngày, kể cả khi không có gì).
- Cả hai skill Lead dặn tự đặt wakeup 2 giờ khi hết quota, trong khi server đã tự chạy tiếp khi quota mở lại
  (`task_window_resume_fork.go`).

Đã có và giữ nguyên: daemon dừng lượt chạy im lặng quá 2 giờ; server dọn lượt kẹt ở `dispatched` sau 5 phút và lượt của runtime
mất kết nối; tự thử lại lỗi tạm thời; chạy tiếp khi quota mở lại.

## 3. Hướng đã cân nhắc

| Hướng | Được | Mất |
| --- | --- | --- |
| A. Vá điều kiện `stalled` | Nhỏ, nhanh | Vẫn phụ thuộc Lead đăng ký; còn G7 |
| B. Lọc mọi wakeup định kỳ | Tiết kiệm thêm chút ít | Có thể chặn lịch kiểm tra thật |
| C. Server tự giám sát mọi dự án | Không phụ thuộc Lead, không hết hạn | Lớn hơn; cần tránh báo nhầm |

**Đã chọn: C + A, hai bước.** Hai bước dùng chung một bộ phân loại, nên không có hai định nghĩa "kẹt" khác nhau.
- **Bước 1 (A):** bộ phân loại mới chạy nền và ghi kết quả. Rule `stalled` đọc kết quả đó, nên hết G1–G6, G8, G9. Bỏ hai chỗ tốn token.
- **Bước 2 (C):** server tự hành động cho mọi dự án, hết G7. Rule `stalled` cũ thôi đánh thức.

## 4. Dự án nào được giám sát

Dự án được giám sát khi có đủ ba điều:
- workspace đang hoạt động, dự án chưa lưu trữ, trạng thái không phải `paused`, `completed` hay `cancelled`;
- công ty không ở trạng thái `paused`;
- còn ít nhất một issue chưa xong đã có việc của agent: từng có lượt chạy, đang xếp hàng, hoặc giao cho agent/squad ở nhóm trạng thái `started`.

Không cần ai đăng ký và không có hạn. Khi dự án hoặc công ty tạm dừng, đồng hồ của mọi phát hiện dừng theo; chạy lại thì tính lại từ đầu.
Trong giờ yên lặng, server vẫn kiểm tra và báo người, nhưng chưa đánh thức Lead.

**Issue để dành** (nhóm `backlog`, chưa từng chạy, không xếp hàng, không ai chờ nó) là cố ý và không bao giờ bị báo.
Dự án chỉ còn issue để dành thì coi như đã xong.

## 5. Bộ phân loại

Một hàm Go thuần (mới, `server/internal/service/project_watch_classify_fork.go`) nhận ảnh chụp dự án và trả về đúng một kết quả cho mỗi
issue chưa xong. Hàm không gọi database nên kiểm thử được mọi tổ hợp. Xét theo thứ tự: **đang chạy → chờ người → chờ việc khác → kẹt**.
Riêng H1, H5 và H6 xét sau "chờ việc khác": việc giao cho người mà còn bị việc khác chặn thì chưa cần nhắc người đó.

Lượt `shadow` và `verification` không được tính là lượt chạy. Rule hệ thống (`child_done`, `blockers_done`, `project_watch`) và rule `stalled`
không bao giờ tự nó là lý do sống.

### 5.1 Lý do sống

| Mã | Lý do | Chỉ còn đúng khi |
| --- | --- | --- |
| L1 | Có lượt `running` hoặc `dispatched` | Chưa quá 12 giờ. Quá thì thêm cảnh báo P3, không dừng lượt chạy |
| L2 | Có lượt `queued` | Chưa quá 30 phút; hoặc agent/runtime đang bận lượt khác |
| L3 | Có lượt `deferred` | `fire_at` còn ở tương lai, hoặc mới qua chưa tới 30 phút. Hoãn quá 6 giờ: xem 6.1 và P5 |
| L4 | Có lượt `waiting_local_directory` | Có lượt khác đang chạy trên cùng runtime; nếu không thì tối đa 30 phút |
| L5 | Xếp hàng (`run_queued`) hoặc có blocker đang mở | Còn issue nó chờ chưa xong, và các issue đó sống (xét đệ quy); hoặc hàng đợi đang nhường một lượt khác chạy trong cùng phòng |
| L6 | Có issue con chưa xong | Issue con đó sống |
| L7 | Có wakeup hẹn giờ | `next_fire_at` còn ở tương lai, hoặc mới qua chưa tới 5 phút. Hẹn một lần xa hơn 72 giờ: thêm cảnh báo P5. Lịch lặp mà không có tiến triển: P6 |
| L8 | Có wakeup chờ sự kiện hoặc điều kiện | Chờ issue khác: issue đó sống. Loại khác: còn `expires_at` kèm `on_timeout=wake`; nếu không có hạn thì tối đa 24 giờ từ lần đặt hoặc lần kích hoạt gần nhất |
| L9 | Là request, còn việc khác trong dự án | Có việc khác đang sống. Việc khác kẹt hoặc chờ người thì request đứng sau việc đó, không phải một phát hiện riêng |
| L10 | Vừa hết lý do sống | Chưa quá 20 phút |

**Request** là issue đang mở có lượt chạy Lead gần nhất trong dự án, tính riêng cho mỗi squad. Lượt do chính giám sát tạo không tính: nó có thể gắn vào issue kẹt, và issue đó không vì vậy mà thành request. Nhờ L9, Lead không bị gọi chỉ vì quên đặt wakeup trong khi
hàng đợi vẫn chạy tốt.

Xét đệ quy (L5, L6, L8, L9) đi tới **gốc**. Gốc kẹt thì chỉ báo gốc, kèm số issue đứng sau nó; mười issue chờ một issue hỏng là một phát hiện.
Gặp vòng lặp thì vòng đó là kẹt. Gốc nằm ở dự án khác vẫn được xét; nếu dự án kia đang tạm dừng thì báo người.

L10 dùng thời điểm lưu trong database, không dùng `updated_at`. Nhờ vậy một thay đổi nhỏ lặp lại đều đặn không che được việc kẹt.

### 5.2 Chờ người

| Mã | Tình huống |
| --- | --- |
| H1 | Issue giao cho một thành viên |
| H2 | Có đề xuất `pending` chính là issue này hoặc nhắc tới nó (cùng cách tìm với `resumeWaitingIssues`) |
| H3 | Có yêu cầu thao tác ứng dụng đang chờ duyệt |
| H4 | Request ở `plan_ready`, hoặc ở `in_review` khi mọi việc khác trong dự án đã xong |
| H5 | Lượt chạy gần nhất do người hủy |
| H6 | Chưa giao cho ai và chưa từng chạy |

Không bao giờ đánh thức agent cho nhóm này. H1 chỉ được nhắc khi có việc khác chờ nó, hoặc khi nó là việc cuối còn lại; việc riêng của người thì không nhắc.
H6 có thể là việc người dùng để dành ở Todo, nên không gọi Lead để giao; người được nhắc theo nhịp của nhóm H (người dùng chọn ngày 2026-12-25).
H3 đã có thông báo nhắc riêng nên không nhắc thêm. Khi người đã quyết định (đề xuất được duyệt, đổi người nhận…), lý do biến mất và issue được xét lại ngay.

### 5.3 Kẹt

| Mã | Nguyên nhân | Xử lý đầu tiên |
| --- | --- | --- |
| S1 | Lượt cuối hỏng do hạ tầng hoặc quota, đã hết lượt thử lại | Server tự chạy lại |
| S2 | Thứ nó chờ đã xong nhưng không có lượt chạy nào bắt đầu | Server phát lại tín hiệu mở khóa |
| S3 | Lượt cuối hỏng vì lý do khác, hoặc bị hủy không phải do người | Lead |
| S4 | Lượt cuối đã kết thúc, issue chưa xong và không chờ gì | Lead |
| S5 | Issue đầu chuỗi chưa bao giờ được khởi động | Lead |
| S6 | Các issue chờ vòng quanh nhau | Lead |
| S7 | Wakeup duy nhất không thể kích hoạt (tắt, hết hạn, quá giới hạn, quá 24 giờ không có hạn) | Lead |
| S8 | Từng chạy nhưng không còn người nhận, hoặc agent nhận đã lưu trữ/không có runtime | Lead |
| S9 | Không còn việc nào khác đang mở (không tính issue để dành) nhưng request chưa đóng | Lead, để viết báo cáo cuối hoặc khởi động issue còn để dành; nội dung nêu số issue đó |
| S10 | Không khớp dòng nào ở trên | Lead |
| P1 | Lượt chạy bị giữ vì hết ngân sách | Người |
| P2 | Runtime mất kết nối quá 30 phút mà còn việc đang chờ | Người |
| P3 | Một lượt chạy quá 12 giờ | Người |
| P4 | Lượt chờ quá 30 phút, runtime vẫn sống, không rõ vì sao không được nhận | Người |
| P5 | Lượt chạy bị hoãn quá 6 giờ, hoặc wakeup hẹn xa hơn 72 giờ | Người, kèm nút chạy ngay |
| P6 | Chạy vòng: từ 6 lượt trở lên đã kết thúc, kéo dài ít nhất 24 giờ, mà trạng thái issue không đổi và dự án không đóng thêm issue nào | Người |

S10 là lưới an toàn: trường hợp lạ được xử lý như kẹt, không bị bỏ qua.
P3, P5 và P6 là cảnh báo đi kèm: issue vẫn đang chạy hoặc đang chờ hợp lệ.

## 6. Thang xử lý

### 6.1 Server tự sửa, không gọi Lead

- **S1:** chạy lại đúng agent đó qua đường tự thử lại (`CreateRetryTask`), khi runtime đã sống lại. Tối đa 2 lần mỗi issue trong 24 giờ, cách nhau ít nhất 10 phút
  rồi 60 phút. Vẫn hỏng thì chuyển Lead. Lượt này là việc thật, không phải lượt kiểm tra.
  Không dùng `RerunIssue`: đường đó ghi lượt chạy là do người yêu cầu, nên sẽ bỏ qua ngân sách, tạm dừng và giờ yên lặng.
- **S2:** phát lại tín hiệu mở khóa một lần. Sau 5 phút chưa có lượt chạy thì chuyển Lead.
- **P5, quota mở sớm:** nếu sau lúc hoãn có một lượt khác thành công trên cùng runtime và cùng model, quota đã mở. Server chuyển lượt đang hoãn sang chạy
  ngay, một lần cho mỗi lượt hoãn. Nếu đoán sai, lượt đó lại bị hoãn như cũ.
- Việc tự sửa không chạy được (lỗi, hoặc bị từ chối vì hàng đợi của issue đã có một lượt khác, ví dụ lượt `shadow`) thì thử lại mỗi phút. Sau 10 lần không được thì đi tiếp bậc sau: S1 và S2 chuyển Lead, P5 báo người.

### 6.2 Đánh thức Lead

- Gộp mọi phát hiện của cùng squad trong dự án vào **một** lượt chạy.
- Nội dung có sẵn danh sách issue, nguyên nhân, số issue đứng sau và gợi ý xử lý (tối đa 20 dòng và tổng số), nên Lead không phải tự quét dự án.
- Nhắc lại sau 6 giờ nếu vẫn kẹt. Tối đa 3 lượt cho cùng một phát hiện và 6 lượt mỗi squad trong 24 giờ cho mỗi dự án. Hai lượt cách nhau ít nhất 60 phút.
- Issue kẹt lại trong vòng 24 giờ sau khi gỡ thì mở lại phát hiện cũ và giữ bộ đếm. Nhờ vậy vòng "chạy lại, hỏng, gọi Lead" không kéo dài mãi.
- Chạm một trong các giới hạn trên thì báo người ngay.
- Khi lượt trước của Lead còn chạy hoặc còn chờ thì không tạo lượt mới.
- Lead kết thúc bằng một trong ba cách: việc chạy tiếp, việc có lý do chờ thật (mục 5.1), hoặc giao cho người/tạo đề xuất. Chỉ viết bình luận thì issue vẫn là kẹt.

**Chọn Lead**, lấy kết quả dùng được đầu tiên: squad được giao issue; squad chủ quản của agent được giao; squad của request; trưởng dự án nếu là agent. Lượt chạy gắn vào request của squad đó; không có request thì gắn vào issue kẹt.

### 6.3 Báo người

Thông báo vào inbox (loại mới `project_stalled`), không tạo lượt agent. Gửi khi:

| Tình huống | Lúc gửi |
| --- | --- |
| Nhóm P đã qua 20 phút ở L10; hoặc không có Lead; hoặc Lead không chạy được (runtime mất, hết ngân sách, squad ở mức L0) | Ngay khi phát hiện |
| Lượt đánh thức Lead không bắt đầu được, hoặc bị hoãn vì quota | Sau 2 giờ |
| Cả dự án không còn việc nào sống (không tính lượt do chính giám sát tạo ra) | Sau 2 giờ |
| Đã phải nhắc Lead lần hai | Sau 6 giờ |
| Chạm giới hạn số lượt Lead | Ngay |
| Việc nhóm H chưa được trả lời | Sau 24 giờ |

- Mỗi dự án một thông báo gộp: tên việc, nguyên nhân bằng lời thường, việc cần làm.
- Nhắc lại mỗi ngày trong 3 ngày, sau đó mỗi tuần, **cho tới khi hết kẹt**. Nhóm H nhắc mỗi 3 ngày, sau 3 lần thì mỗi tuần. Hoãn thông báo trong inbox vẫn dùng được.
- Việc kẹt chưa từng được báo thì báo ngay, không đợi nhịp nhắc của các việc cũ: mỗi phát hiện ghi lúc nó được báo (`told_at`). Các việc kẹt nối nhau được gộp, cách nhau ít nhất một giờ; việc nhóm H mới thì cách nhau ít nhất một ngày.
- Việc cũ ở mục 11 nhắc mỗi tuần, ngay từ lần đầu.
- Hết kẹt thì thông báo tự lưu trữ.
- Người nhận, lấy người đầu tiên còn trong workspace và xem được dự án: người được giao hoặc người duyệt (nhóm H); người yêu cầu của request; trưởng dự án;
  người tạo dự án; chủ và quản trị workspace.

Theo "Automation First" trong [AGENTS.md](../../../AGENTS.md): không thông báo nào ở đây là một điểm dừng mới. Người được báo khi vốn chỉ người làm được
(tiền, máy mất kết nối, phê duyệt sẵn có), hoặc khi agent đã thử mà không xong; các việc khác trong dự án vẫn chạy.

## 7. Cam kết thời gian

Điều kiện: server và scheduler đang chạy, công ty và dự án không tạm dừng.

| Sự kiện | Chậm nhất |
| --- | --- |
| Issue mất lý do sống (theo hạn ở mục 5.1) → được ghi nhận kẹt | khoảng 21 phút |
| Ghi nhận kẹt → server sửa hoặc Lead được gọi | 1 phút sau đó; trong giờ yên lặng thì khi hết giờ |
| Cả dự án đứng mà chưa gỡ được → người biết | khoảng 2 giờ 21 phút |
| Một phần dự án kẹt mà Lead chưa gỡ được → người biết | khoảng 6 giờ 21 phút |
| Người chưa xử lý → được nhắc lại | mỗi ngày, rồi mỗi tuần |

Chi phí token: dự án bình thường 0 lượt mỗi ngày. Dự án kẹt tối đa 6 lượt Lead mỗi squad mỗi ngày, và mỗi lượt đều có việc cụ thể.

**Điều không hứa được:** hệ thống bảo đảm phát hiện và báo, không bảo đảm agent luôn giải được bài toán. Khi agent bó tay, việc đến tay người cùng nguyên nhân.
Nếu cả server ngừng thì không có gì bên trong báo được; cần một dịch vụ kiểm tra uptime từ bên ngoài.

## 8. Dữ liệu và luồng chạy

**Job** `project_watch` (mới, `server/internal/scheduler/jobs_project_watch_fork.go`): nhịp 1 phút, dùng lease sẵn có nên nhiều server vẫn chỉ một nơi chạy.
Scheduler chạy các job lần lượt, nên mỗi lượt dừng sau 10 giây và để phần còn lại cho lượt sau.
Mỗi lượt lấy tối đa 200 dự án, lâu chưa kiểm tra nhất trước. Mỗi dự án có transaction và giới hạn 5 giây riêng; một dự án lỗi không chặn dự án khác.

**Bảng** (mới, không khóa ngoại, không cascade):

`project_watch`: một dòng mỗi dự án.

| Cột | Ý nghĩa |
| --- | --- |
| `project_id` (khóa chính), `workspace_id` | |
| `state` | `healthy`, `waiting_person`, `stalled`, `held`, `finished` |
| `evaluated_at`, `last_error`, `error_since` | Sức khỏe của chính việc giám sát |
| `no_live_since` | Lúc cả dự án không còn việc sống |
| `notified_at`, `notify_count` | Nhịp nhắc người |
| `act_since` | Lúc server bắt đầu được tự hành động, để nhận ra việc cũ ở mục 11 |

`project_watch_finding`: một dòng mỗi lần một issue mất lý do sống.

| Cột | Ý nghĩa |
| --- | --- |
| `id`, `workspace_id`, `project_id`, `issue_id` | |
| `kind`, `detail` (jsonb) | Mã ở mục 5 và chi tiết: lượt chạy, issue đứng sau, thời điểm |
| `first_seen_at`, `confirmed_at`, `resolved_at` | Mốc 20 phút tính từ `first_seen_at` |
| `heal_count`, `last_heal_at`, `lead_wakes`, `last_wake_at`, `last_task_id` | Giới hạn ở mục 6 |
| `told_at` | Lúc một thông báo nêu tên nó gần nhất |

Index duy nhất trên `issue_id` với `resolved_at IS NULL`; index trên `project_id`. Mỗi index `CONCURRENTLY` một file migration và đăng ký trong
`fork_index_cleanups.go`. Đổi nguyên nhân trong lúc vẫn kẹt thì cập nhật dòng cũ và giữ bộ đếm, để việc kẹt đổi tên không được tính lại từ đầu.
Dòng đã xong giữ 90 ngày. Xóa issue, dự án hoặc workspace thì xóa dòng tương ứng trong cùng transaction.

**Đánh thức Lead** đi qua wakeup hệ thống sẵn có với `system_rule='project_watch'` (mới), nên vẫn qua kiểm tra quyền dự án, tạm dừng, ngân sách, gộp vào lượt
đang chờ và ghi timeline. Rule này không hiện như rule do người đặt và không sửa được. Request do flow runner điều khiển vẫn nhận lượt đánh thức này.

**Tránh trùng:** trước khi hành động, server phân loại lại issue trong cùng transaction. Bộ đếm chỉ tăng khi giá trị cũ còn khớp, và
tăng trong cùng transaction tạo lượt chạy, nên không cần thêm khóa tín hiệu. Lượt mới vừa bắt đầu thì hành động bị bỏ. Thứ tự khóa giữ như [AGENTS.md](../../../AGENTS.md): `agent` trước, rồi `lock_task_owner_rows`.

## 9. Ai canh người canh

- Thêm `project_watch` vào `WatchedJobs`, nên job ngừng sẽ hiện ở báo cáo sức khỏe hệ thống.
- Trang dự án tự tính từ `evaluated_at`: quá 10 phút chưa kiểm tra thì hiện "Giám sát đang ngừng". Phép tính này chạy khi mở trang, không phụ thuộc job. Nếu lần kiểm tra nào cũng lỗi thì tính từ `error_since`, vì `evaluated_at` vẫn nhích theo lần lỗi.
- Khi giám sát ngừng quá 10 phút, luật `stalled` quay về câu truy vấn cũ của nó, nên dự án vẫn có người trông. Riêng 10 phút đầu sau khi máy chủ khởi động, luật giữ nguyên trạng thái và chờ lần kiểm tra mới, để không đánh thức hàng loạt trưởng nhóm vì dữ liệu cũ. Đổi qua lại giữa hai cách chỉ đánh thức agent khi có issue mới đứng yên.
- Server không tự hành động trong 5 phút đầu sau khi khởi động hoặc sau khi giám sát ngừng quá 10 phút: lúc đó các runtime chưa kịp báo lại nên trông như mất kết nối, còn các lượt và wakeup quá giờ chưa kịp chạy. Việc đã xác nhận kẹt vẫn được giữ nguyên.
- Một dự án lỗi kiểm tra liên tục 30 phút thì báo chủ và quản trị workspace. Hành động (chạy lại, gọi Lead, báo người) lỗi liên tục cũng tính là lỗi kiểm tra: nếu không, việc kẹt mà server không xử lý được sẽ không tới ai.
- Metric: số dự án theo trạng thái, số phát hiện theo mã, số lần tự sửa, số lượt Lead, thời gian từ lúc kẹt tới lúc hết kẹt.

## 10. Giao diện, API và skill

- **Trang dự án:** một dòng trạng thái. Khi có phát hiện thì mở được danh sách: issue, nguyên nhân, kẹt từ lúc nào, đang được xử lý thế nào, nút chạy lại sẵn có.
- **API:** `GET /api/projects/{id}/watch` (mới), schema qua `parseWithFallback`; mã lạ hiển thị "Chưa rõ nguyên nhân".
- **CLI:** `delegora project watch <id>` (mới), để Lead xem khi cần.
- **Inbox:** thêm `project_stalled` ở server, web/desktop, mobile và các kênh chat, đủ mọi ngôn ngữ đang hỗ trợ.
- **Skill, bước 1:** `planning-squad-lead` đổi lịch 2 giờ sang `--until-stalled --mode continuous`. Cả hai skill Lead bỏ lời dặn tự đặt wakeup khi hết quota.
- **Skill, bước 2:** sau 14 ngày chạy ổn, bỏ luôn dòng đăng ký `--until-stalled`. Lệnh CLI vẫn được chấp nhận cho skill cũ.
- **Tài liệu:** cập nhật `issue-wakeups` và trang về dự án, mọi ngôn ngữ, khi flag bật mặc định.

## 11. Bật, đo và quay lui

Hai flag, mặc định tắt:

| Flag | Bật | Tắt |
| --- | --- | --- |
| `project_watch` | Chạy job, ghi phát hiện; rule `stalled` đọc các phát hiện nhóm S của dự án, gọi Lead khi tập đó đổi hoặc sau mỗi 6 giờ, tối đa 3 lượt cho một tập | `stalled` dùng cách tính cũ |
| `project_watch_act` | Server tự sửa, gọi Lead, báo người; rule `stalled` thôi đánh thức | Chỉ ghi; rule `stalled` đánh thức lại |

Tắt flag là quay lui đầy đủ, không cần hoàn tác migration.

1. Bật `project_watch`. Chạy ít nhất 3 ngày. Đối chiếu tay mọi phát hiện và mọi dự án đứng yên.
2. Chỉ đi tiếp khi: không bỏ sót việc kẹt nào, báo nhầm dưới 5%, job dưới 10 giây mỗi lượt.
3. Cập nhật skill ở bước 1, tắt các lịch 2 giờ còn bật. Hai việc này là một lần triển khai.
4. Bật `project_watch_act`. Issue đã nằm im hơn 7 ngày tính tới lúc bật không gọi Lead; mỗi dự án chỉ gửi người một thông báo tổng, để tránh loạt lượt chạy từ việc cũ.
5. Theo dõi 14 ngày: số lượt Lead mỗi ngày, tỷ lệ lượt có hành động, thời gian gỡ kẹt. Sau đó làm phần skill của bước 2.

Mỗi lần triển khai lên production cần người dùng đồng ý riêng.

## 12. Kiểm thử

- **Bộ phân loại:** test bảng cho từng mã L, H, S, P, gồm cả hai phía của mọi ngưỡng thời gian.
- **Không báo nhầm:** dự án khỏe nhưng Lead không đặt wakeup; việc riêng của người; dự án đang tạm dừng; dự án chỉ còn issue để dành.
- **Tính đầy đủ:** sinh ngẫu nhiên đồ thị issue, lượt chạy và wakeup. Luôn đúng: mỗi issue chưa xong có đúng một kết quả; không issue nào "sống" khi mọi đường chờ
  của nó đều dẫn tới gốc kẹt; đồ thị có vòng vẫn kết thúc.
- **Hồi quy:** G1–G9, mỗi mục một test đỏ trước khi sửa.
- **Không tốn token:** dự án khỏe chạy 48 giờ giả lập, số lượt agent do giám sát tạo ra bằng 0.
- **Thang xử lý:** đồng hồ giả đi qua 20 phút, 2 giờ, 6 giờ, 24 giờ, 7 ngày; kiểm số lượt Lead và số thông báo; Lead hỏng ở từng lần.
- **Tranh chấp:** lượt mới bắt đầu ngay trước khi server hành động; hai server cùng chạy; xóa issue hoặc dự án giữa chừng.
- **Đầu cuối, lưu trong khu e2e của repo:** một dự án mẫu lần lượt gặp quota, runtime mất, blocker xong mà không mở khóa, Lead hỏng. Dự án phải tới lúc đóng request, hoặc tới thông báo cho người.

Test Go có database chỉ chạy trên database `_test`.

## 13. Rủi ro

| Rủi ro | Cách giảm |
| --- | --- |
| Báo nhầm khi mới bật | Giai đoạn chỉ ghi, có tiêu chí đi tiếp |
| Dự án người dùng bỏ dở nhưng không tạm dừng | Thông báo có gợi ý Tạm dừng dự án; nhịp nhắc giãn dần |
| Lead chạy mà không gỡ được | Tối đa 3 lượt, rồi tới người |
| Tự chạy lại một việc hỏng thật | Chỉ với lỗi hạ tầng/quota, tối đa 2 lần mỗi ngày |
| Truy vấn nặng | Lấy ảnh chụp một lần mỗi dự án, giới hạn 5 giây, đo ở giai đoạn chỉ ghi |
| Xung đột khi đồng bộ upstream | Code ở file `*_fork.go`; file upstream chỉ thêm một dòng gọi; đăng ký bằng `pnpm sync:register` |

## 14. Các lựa chọn do người viết đặt ra

Người dùng đã chọn C + A, mốc nhắc 6 giờ, không gọi agent cho việc đang chờ duyệt, và báo người khi không có Lead. Các điểm sau là đề xuất, có thể đổi khi duyệt:

1. Server tự chạy lại lỗi hạ tầng/quota tối đa 2 lần trước khi gọi Lead.
2. Cả dự án đứng thì báo người sau 2 giờ, không đợi 6 giờ.
3. Việc chờ người được nhắc sau 24 giờ.
4. Cảnh báo lượt chạy quá 12 giờ, và lượt bị hoãn quá 6 giờ.
5. Giới hạn 3 lượt Lead cho một phát hiện, 6 lượt mỗi ngày.
6. Một dòng trạng thái trên trang dự án.

Để người triển khai quyết định: câu SQL lấy ảnh chụp, cách chia file, bố cục cụ thể của dòng trạng thái theo thành phần sẵn có.
