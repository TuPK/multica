# Trải nghiệm đơn giản cho người không làm kỹ thuật

Trạng thái: đã duyệt (2026-12-02), có chỉnh năm điểm khi lập kế hoạch (0.5, 0.6, 6.4, 6.6, 6.7). Giai đoạn 1 đã triển khai (code, unit/component test, analytics và cấu hình e2e CI), nhưng chạy E2E thật, chụp bốn màn hình 375px và đo trên người dùng thật còn chờ. Tiến độ xem checkbox trong từng plan.
Kế hoạch giai đoạn 0 và 1: [plan-phase0.md](plan-phase0.md), [plan-phase1.md](plan-phase1.md). Giai đoạn 2: [spec-phase2.md](spec-phase2.md), [plan-phase2.md](plan-phase2.md). Giai đoạn 3: [spec-phase3.md](spec-phase3.md), [plan-phase3.md](plan-phase3.md).
Ngôn ngữ: tiếng Việt; định danh, đường dẫn, lệnh giữ tiếng Anh. Đường dẫn kèm "(mới)" chưa tồn tại.

## 1. Mục đích

Người không có nền tảng IT (giáo viên, môi giới bất động sản, ...) phải tự đi từ lúc vào ứng dụng đến lúc cầm một kết quả dùng được, mà không cần hiểu agent, runtime, daemon hay terminal.

Hiện trạng gây vướng:

- Agent chỉ chạy khi có một máy đã cài và đăng nhập công cụ AI.
- Câu hỏi nghề nghiệp lúc onboarding không có giáo viên hay môi giới.
- Trình "Bắt đầu nhanh nhóm" chọn sẵn đội phát triển phần mềm; đội theo ngành nằm cuối.
- Sau khi vào ứng dụng, không có màn hình nào nói "bạn làm được việc gì ngay bây giờ".
- Điều hướng và từ ngữ dành cho người làm kỹ thuật.

## 2. Hướng đã chọn

Một lõi, hai giao diện: giao diện đơn giản cho người không làm kỹ thuật và giao diện hiện tại cho người làm kỹ thuật, kèm máy chạy AI do Delegora vận hành.

### Các phương án

| Phương án | Được | Mất | Chọn |
| --- | --- | --- | --- |
| A. Chỉ dọn giao diện hiện tại | Nhanh, ít rủi ro | Vẫn phải cài máy; vẫn đầy khái niệm kỹ thuật | Không; phần việc của A nằm trong giai đoạn 0 |
| B. Một lõi, hai giao diện, máy do Delegora vận hành | Gỡ được cả rào cài đặt lẫn rào khái niệm, một mã nguồn | Cần hạ tầng và cách ly giữa khách | **Có** |
| C. Ứng dụng riêng cho người không làm kỹ thuật | Tự do thiết kế | Hai mã nguồn, hai bộ tính năng | Không |

### Chia việc

B gồm bốn phần. Bản này thiết kế chi tiết giai đoạn 0 và 1; giai đoạn 2 và 3 có bản thiết kế riêng. Số đo của giai đoạn 1 dùng để đặt trần chi phí ở giai đoạn 2; giai đoạn 3 không phụ thuộc giai đoạn 2.

| Giai đoạn | Nội dung |
| --- | --- |
| 0 | Sửa các điểm vướng trong giao diện hiện tại |
| 1 | Giao diện đơn giản, thí điểm hai nghề: giáo viên và môi giới bất động sản |
| 2 | Cấp máy tự động, cách ly từng workspace, người mới tự đăng ký dùng được ngay ([spec](spec-phase2.md), [plan](plan-phase2.md)) |
| 3 | Kênh Zalo: nhận kết quả và trả lời ([spec](spec-phase3.md), [plan](plan-phase3.md)) |

## 3. Mục tiêu, không làm, phản mục tiêu

**Mục tiêu giai đoạn 1**

- G1. Người được mời tự giao một việc và nhận kết quả mà không cần ai cầm tay.
- G2. Từ lúc chấp nhận lời mời đến lúc có kết quả đầu tiên: dưới 10 phút (ngưỡng đề xuất, xác nhận bằng phép đo ở 6.1).
- G3. Dùng được trên trình duyệt điện thoại rộng 375px.
- G4. Người dùng giao diện hiện tại không thấy gì thay đổi.

**Không làm trong giai đoạn 1**

Tự cấp máy; tự đăng ký mà dùng ngay không cần cài; Zalo; ứng dụng `apps/mobile`; nghề y tế và các việc cần hồ sơ học sinh hay hồ sơ người vay có tên; mục "Trợ lý của tôi" và "Tài liệu".

**Phản mục tiêu** (nếu xảy ra thì coi là hỏng)

- Hai mã nguồn hoặc hai mô hình dữ liệu.
- Giao diện đơn giản che mất lỗi: việc không chạy mà vẫn trông như đang chạy.
- Thêm bước chờ người mà không thuộc các trường hợp trong mục "Automation First" của [AGENTS.md](../../../AGENTS.md).

## 4. Ràng buộc

- Ranh giới package, state, tương thích API, migration: theo [AGENTS.md](../../../AGENTS.md). Trang dùng chung đặt ở `packages/views/`, nối vào cả web và desktop.
- Mọi chuỗi và mọi mục catalog mới có đủ các ngôn ngữ trong `SUPPORTED_LOCALES` (`packages/core/i18n/types.ts`); tiếng Việt là mặc định.
- Gói Free giới hạn 3 agent (`platform-management/internal/plan/catalogue.json`). Một đội theo ngành cần nhiều hơn: `kv_education` 6, `kv_teaching` 8, `kv_realestate` 9.
- Một lượt chạy có toàn quyền của người dùng hệ điều hành đang chạy daemon. Máy dùng chung cho nhiều khách là không chấp nhận được.
- Các đội thí điểm không gửi, đăng hay ký gì. Người dùng đọc và tự quyết việc đưa kết quả ra ngoài.

## 5. Giai đoạn 0: sửa giao diện hiện tại

| # | Việc | Chỗ sửa | Kiểm tra |
| --- | --- | --- | --- |
| 0.1 | Nhãn thanh bên tiếng Việt bị cắt. Đặt tên ngắn cho `rail.*` (đề xuất: Công ty, Kho, Việc, Quy trình, Nhóm, Chat, Tự chạy); tên đầy đủ ở tooltip. Kiểm cả các ngôn ngữ còn lại | `packages/views/locales/*/layout.json` | `e2e/app-rail-labels-locales.spec.ts` (đã có, duyệt mọi `SUPPORTED_LOCALES`). Nếu test đang không chạy trong CI thì sửa cả chỗ đó |
| 0.2 | Chữ trên đầu trang Công ty đè nhau khi cửa sổ hẹp | `packages/views/company/components/` | Ảnh ở 375px |
| 0.3 | Thêm lựa chọn nghề: giáo viên, môi giới bất động sản, y tế, chủ cửa hàng, kế toán | `packages/core/onboarding/types.ts`, `packages/views/onboarding/steps/step-about-you.tsx` | Test component |
| 0.4 | "Bắt đầu nhanh nhóm": nghề có đội tương ứng thì nhóm đó lên đầu và được chọn sẵn; nghề kỹ thuật hoặc chưa rõ giữ nguyên như nay | `packages/views/modals/squad-quickstart.tsx` | Test component |
| 0.5 | Mô tả đội kế toán bỏ "Bash và Python trên môi trường chạy"; yêu cầu đó chỉ còn trong điều lệ cho agent (ứng dụng chưa biết được máy có công cụ nào) | `catalog/squads/kv_accounting/` (tăng `version`) | `pnpm catalog:check` |
| 0.6 | Trang tài liệu hướng dẫn cài từ kho upstream. Đổi sang lệnh cài mà ứng dụng đang hiển thị, cho các đoạn thuộc luồng cloud. Đoạn tự triển khai để sau vì bộ cài chưa bỏ qua được bước đăng nhập cloud | `apps/docs/content/docs/{cloud-quickstart,cli,providers}*.mdx` | `rg` chỉ còn các đoạn tự triển khai |

## 6. Giai đoạn 1: giao diện đơn giản

### 6.1 Phép đo phải làm trước

Chạy trọn một lượt thật cho "Ra đề kiểm tra" (`kv_education`) và một lượt cho "Viết tin đăng" (`kv_realestate`). Ghi: thời gian đến kết quả, token đã dùng, số lần dừng chờ người và lý do.

- Cả hai dưới 10 phút và không dừng vì thiếu đầu vào mà biểu mẫu có thể hỏi: làm tiếp 6.2 trở đi.
- Vượt ngưỡng: dừng, thiết kế thêm đường "việc nhanh" (một agent dùng kỹ năng của đội, bỏ bớt cổng kiểm) và duyệt lại phần đó. Không tự bỏ cổng kiểm.

Điều kiện cần kiểm trên máy chủ thí điểm: quy trình của đội ngành tự chạy tiếp được (`FF_FLOW_ENGINE`, `FF_FLOW_RUNNER`, mặc định của `FlowRunner` là tắt).

### 6.2 Ai thấy giao diện đơn giản

- Thuộc tính tài khoản `ui_mode`: `simple` hoặc `full`. Cột mới trên bảng `user`, mặc định `full`; trả về ở `/api/me`, sửa được bằng `PATCH /api/me`. Client đọc giá trị lạ hoặc thiếu thành `full`.
- Đặt `simple` khi người dùng chọn nghề `teacher` hoặc `real_estate` (hai slug mới của `Role`) và cờ `simple_mode` đang bật. Cờ tắt thì mọi người thấy `full`.
- Cờ `simple_mode` mặc định tắt (`server/internal/featureflags/keys.go`); chưa viết tài liệu người dùng khi cờ còn tắt.
- Menu tài khoản có công tắc "Giao diện đơn giản" bật tắt hai chiều.
- Đây là cách hiển thị, **không phải quyền**: mọi trang vẫn mở được bằng URL, dữ liệu như nhau.

### 6.3 Đường vào của người thí điểm

Giai đoạn 1 chỉ mời. Người vận hành chuẩn bị trước cho mỗi người tham gia:

1. Workspace riêng, gói đủ số agent (xem mục 4).
2. Một máy hoặc container **chỉ dành cho workspace đó**, daemon đăng nhập bằng khóa API thương mại; không dùng tài khoản cá nhân và không để dữ liệu hay thông tin đăng nhập khác trên máy.
3. Chia sẻ runtime cho mọi thành viên.
4. Mời người tham gia bằng email với vai trò admin (cài đội cần tạo trạng thái cho quy trình).

Người được mời chấp nhận lời mời, thấy một màn hình "Bạn làm nghề gì?" (chỉ với tài khoản chưa onboarding đi đường mời; bỏ qua được và khi đó là `full`), rồi vào Trang chủ.

Người tự đăng ký chọn hai nghề này cũng vào giao diện đơn giản; chưa có máy thì Trang chủ nói rõ và dẫn tới cách kết nối hiện có.

Không dùng managed agents cho thí điểm: chúng tạo từng cái qua route riêng của operator, trong khi một đội gồm nhiều agent do trình cài đặt tạo.

### 6.4 Màn hình

Điều hướng còn hai mục và menu tài khoản: **Trang chủ** (`/{slug}/home`, mới) và **Việc của tôi** (`/{slug}/tasks`, mới). Trên điện thoại là thanh dưới.

**Trang chủ**
- Các thẻ việc của nghề đã chọn.
- Ô "Bạn cần việc khác?": mở trò chuyện hiện có với Mika, dùng lại ô soạn có giọng nói.
- Ba việc gần nhất.

**Biểu mẫu việc**
- 3 đến 6 ô, đính kèm tệp hoặc ảnh, một nút "Bắt đầu".
- Ô nào quy tắc có mặc định thì điền sẵn và ghi mặc định đó vào mô tả như một giả định. Chỉ bắt buộc những gì không nguồn nào suy ra được.

**Việc của tôi**: các issue gán cho đội do tôi tạo (kể cả issue Mika tạo theo yêu cầu của tôi).

| Nhóm trạng thái của issue | Hiển thị |
| --- | --- |
| backlog, todo, in_progress, hoặc trạng thái lạ | Đang làm |
| đang làm nhưng runtime offline | Đang chờ máy |
| in_review, blocked | Chờ bạn |
| done | Xong |
| cancelled | Đã hủy (thu gọn) |

Phân loại theo nhóm trạng thái, không theo tên, vì quy trình của đội tạo thêm trạng thái riêng.

**Chi tiết việc**
- Tên việc, tình trạng bằng lời thường, kết quả (bình luận cuối và tệp giao ra).
- "Yêu cầu sửa" là một bình luận; "Xong" chuyển `done`.
- Khi dừng vì thiếu đầu vào: hiện đúng danh sách còn thiếu và ô để bổ sung.
- Khi lượt chạy hỏng và không còn thử lại: nói chưa làm được, nút "Thử lại" (rerun hiện có).
- Liên kết "Xem đầy đủ" mở trang issue hiện tại.

Từ dùng trong giao diện đơn giản: Trợ lý (agent), Đội trợ lý (squad), Việc (issue). Không hiển thị: runtime, daemon, CLI, backlog, mã issue, token.

### 6.5 Thẻ việc là nội dung catalog

Loại mới `job`: `catalog/jobs/<id>/template.json` và `i18n/` (mới). Mỗi mục khai: nghề, id đội, các ô biểu mẫu, mẫu tiêu đề và mô tả issue, giá trị công tắc quy trình. `pnpm catalog:check` kiểm đội được trỏ tới có tồn tại.

| Id | Thẻ | Đội | Công tắc | Ô bắt buộc |
| --- | --- | --- | --- | --- |
| `teacher_test` | Ra đề kiểm tra kèm ma trận và đáp án | `kv_education` | | môn, lớp, thời gian, thang điểm, phạm vi bài, ma trận (điền sẵn) |
| `teacher_material` | Tìm tư liệu bài giảng có nguồn | `kv_teaching` | `route=teaching_material` | môn, lớp, chủ đề |
| `teacher_parent_note` | Soạn thông báo chung cho phụ huynh | `kv_teaching` | `route=class_records`, `student_facing=true` | nội dung cần báo, thời gian, việc phụ huynh cần làm |
| `broker_listing` | Viết tin đăng nhà đất | `kv_realestate` | `route=listing_pack` | loại tài sản, khu vực, diện tích trên sổ, loại giấy tờ, giá |
| `broker_loan` | Tính phương án vay mua nhà | `kv_realestate` | `route=loan_plan` | giá, vốn tự có, kỳ hạn, lãi suất |

Đội `kv_education` dừng nếu thiếu ma trận, nên biểu mẫu luôn gửi một ma trận: điền sẵn, sửa được, ghi là giả định. Giá trị mặc định lấy từ kỹ năng của đội hoặc văn bản chính thức, không tự đặt.

Không thẻ nào nhận dữ liệu cá nhân của học sinh hoặc người vay; biểu mẫu nói rõ điều đó.

### 6.6 Khi người dùng bấm "Bắt đầu"

1. Chọn máy, không hỏi: máy đội đang dùng; chưa có đội thì một runtime online mà người dùng được dùng.
2. Kiểm trước hạn mức agent của gói qua API mới `GET /api/agent-quota` (hiện client không đọc được hạn mức này). Không đủ thì nói rõ và không tạo gì.
3. Cài đội nếu chưa có bằng `runSquadQuickstart` (`packages/core/squads/quickstart.ts`, chạy lại không nhân đôi), hiện tiến trình.
4. Tạo issue gán cho đội từ mẫu của thẻ, kèm tệp. Issue bắt đầu ngay.
5. Mở Chi tiết việc.

| Tình huống | Xử lý |
| --- | --- |
| Không có máy online | Nói "Chưa có máy làm việc", giữ nội dung đã điền (bản nháp), không tạo issue |
| Cài đội hỏng một phần | Nói phần nào hỏng; "Thử lại" chạy lại trình cài |
| Tạo issue hỏng | Giữ nội dung đã điền, cho gửi lại |

Logic ở bước 1 đến 4, ánh xạ trạng thái và dựng issue từ mẫu nằm trong `packages/core/`; màn hình ở `packages/views/`.

### 6.7 Đo

Sự kiện qua lớp analytics hiện có: chọn nghề, bấm Bắt đầu, cài đội xong hoặc hỏng, việc xong. "Có kết quả đầu tiên" và "Chờ bạn" đo từ lịch sử trạng thái issue, vì người dùng có thể không mở ứng dụng lúc đó.

### 6.8 Kiểm tra

- Core: ánh xạ trạng thái (kể cả giá trị lạ), dựng issue từ thẻ, kiểm hạn mức, đọc `ui_mode` sai dạng.
- Views: Trang chủ, biểu mẫu, ba tình huống lỗi ở 6.6, Chi tiết việc.
- Server: `ui_mode` mặc định, giá trị không hợp lệ bị từ chối.
- E2E một đường thuận từ chọn nghề đến thấy kết quả, runtime giả.
- Ảnh ở 375px cho bốn màn hình.

## 7. Tiêu chí nghiệm thu thí điểm

- 5 giáo viên và 5 môi giới, mỗi người tự hoàn thành ít nhất một việc không cần hỗ trợ: đạt từ 8 trên 10.
- Thời gian trung vị đến kết quả đầu tiên đạt G2.
- Ghi lại mọi chỗ người tham gia hỏi "cái này là gì".

Tuyển người tham gia, cấp máy và chi phí khóa API là việc ngoài mã, người vận hành quyết định.

## 8. Phần để người thi công quyết

Bố cục và thành phần cụ thể của bốn màn hình; tên sự kiện analytics; nơi đội giao tệp kết quả và cách hiển thị; cách truyền giá trị công tắc quy trình (nếu API tạo issue không nhận thì ghi rõ trong mô tả để trưởng đội đặt); số migration (lấy số cao nhất cộng một lúc đẩy).

## 9. Chưa kiểm chứng

- Thời gian và chi phí một lượt của đội ngành (6.1).
- `teacher_parent_note` đi route `class_records` khi không kèm hồ sơ lớp: có bị chặn không.
- `broker_loan` có bị chặn vì thiếu thông tin pháp lý của tài sản không (quy tắc dừng của `kv_realestate` liệt kê cả diện tích và loại giấy tờ). Nếu có thì thêm hai ô đó.
- Đội ngành có cần kho kiến thức hoặc công cụ nào trên máy mà container thí điểm chưa có.
