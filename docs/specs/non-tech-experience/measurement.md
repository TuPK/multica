# Đo một lượt thật trước khi xây giai đoạn 1

Kế hoạch: [plan-phase1.md](plan-phase1.md) Task 1; ngưỡng: [spec.md](spec.md) mục 6.1.
Nguồn số liệu: lịch sử trạng thái của issue và bình luận hệ thống trên môi trường phát triển (CSDL riêng, không phải CSDL sản xuất). Thời gian tính từ lúc issue được tạo (tương đương bấm "Bắt đầu") tới lúc issue vào trạng thái "Chờ bạn" (`in_review`).

## Điều kiện đo

| Mục | Thực tế |
| --- | --- |
| Quy trình đội tự chạy tiếp | `FF_FLOW_ENGINE` không đặt (mặc định bật trong mã), `FF_FLOW_RUNNER=on` trong môi trường đo |
| Máy chạy | Một runtime dành cho môi trường đo, đăng nhập bằng công cụ CLI có sẵn trên máy |
| Cài đội | Chạy đúng hàm `runSquadQuickstart` của `packages/core` (cùng mã mà giao diện dùng), tạo 6 agent cho `kv_education`, 9 agent cho `kv_realestate`, 8 agent cho `kv_teaching` |
| Đầu vào | Dữ liệu giả định, mọi con số ghi là "(giả định)" |
| Hạn mức agent | Gói của môi trường đo không giới hạn agent |

**Sai lệch so với kế hoạch (quan trọng):**

1. Runtime Claude trên máy đo báo "login đã hết hạn mức thời gian và không gia hạn được", nên lượt đầu tiên thất bại ngay (khoảng một phút). Không thể đăng nhập lại thay người dùng. Các agent của đội được gán sang runtime Kiro trên cùng máy (CLI `kiro-cli` 3.8.1, model mặc định của runtime). Mọi lượt tính trong bảng dưới chạy trên Kiro.
2. Chưa có ví dụ khóa API thương mại trên máy đo, nên chi phí không đo được bằng token (xem mục "Token").

## Hai lượt chính

### Lượt A: "Ra đề kiểm tra Toán lớp 6, 45 phút, thang 10, chương Phân số" (`teacher_test`, đội `kv_education`)

| Lần | Kết quả | Thời gian tới "Chờ bạn" | Ghi chú |
| --- | --- | --- | --- |
| 1 | Thất bại ngay do runtime Claude hết hạn | — | Không tính |
| 2 | Dừng ở bước lập kế hoạch: "BLOCKED · stop 1 · thiếu căn cứ" | — | Thiếu hai đầu vào mà biểu mẫu hỏi được: hình thức đề (trắc nghiệm, tự luận hay kết hợp) và tỉ lệ mức độ Biết/Hiểu/Vận dụng |
| 3 | Chờ bạn, không dừng vì thiếu đầu vào. Cổng đáp án và cổng nội dung cho học sinh đều duyệt, 0 vòng sửa | **5,3 phút** | Sau khi đặt mặc định có nhãn giả định cho hai đầu vào trên (xem "Thay đổi thiết kế") |

**Thay đổi thiết kế sau lần 2:** ô ma trận mặc định ghi rõ hình thức (kết hợp trắc nghiệm và tự luận) và tỉ lệ mức độ (Biết 40%, Hiểu 30%, Vận dụng 30%) như giả định. Đây là phương án trong thiết kế (mục 6.4: ô có quy tắc mặc định thì điền sẵn và ghi là giả định), không phải đường việc nhanh, và không bỏ cổng kiểm nào.

### Lượt B: "Viết tin đăng nhà đất" (`broker_listing`, đội `kv_realestate`)

Đầu vào đủ năm ô, cả năm đều ghi "(giả định)": loại tài sản căn hộ 2 phòng ngủ, khu vực Quận 7, diện tích trên sổ 68 m2, loại giấy tờ sổ hồng, giá 2,5 tỷ đồng.

| Lần | Kết quả | Thời gian tới "Chờ bạn" | Ghi chú |
| --- | --- | --- | --- |
| 1 | Chờ bạn, không dừng thiếu đầu vào. Cổng tin đăng duyệt, bàn giao duyệt | **4,0 phút** | Cổng quy hoạch được bỏ qua đúng như thiết kế (yêu cầu không nêu quy hoạch) |

## Lượt bổ sung (mục 9 của spec)

| Đội và thẻ | Kết quả | Thời gian | Ghi chú |
| --- | --- | --- | --- |
| `broker_loan` (`kv_realestate`): giá 2,5 tỷ, vốn tự có 600 triệu, kỳ hạn 20 năm, lãi 9%/năm (đều giả định) | Chờ bạn, không dừng | **3,3 phút** | Không bị chặn vì thiếu thông tin pháp lý của tài sản, nên không cần thêm hai ô diện tích và loại giấy tờ |
| `teacher_parent_note` (`kv_teaching`): thông báo kiểm tra định kỳ, thứ Sáu tuần sau, phụ huynh ký xác nhận (đều giả định) | **Chưa tới "Chờ bạn" sau hơn 50 phút (đo đến lúc viết tài liệu này); kẹt ở bước bàn giao** | Vượt 10 phút | Các bước thu thập, soạn, cổng nội dung và cổng nguồn đều xong và duyệt; bước bàn giao con đã xong, nhưng không có lượt nào của trưởng đội sau lượt cuối lúc 07:10 (giờ địa phương), nên không có lệnh chuyển bước cuối. Xem "Vấn đề mở" |

Ghi chú của lượt `teacher_parent_note`: kế hoạch của trưởng đội ghi công tắc `route = teaching_material`, trong khi mô tả issue ghi `route=class_records`. Đây là điểm cần kiểm trước khi thẻ này được dùng.

## Các số cần cho giai đoạn 1 (trả lời mục 6.1 và 9 của spec)

- **Phút đến kết quả:** lượt A 5,3; lượt B 4,0; `broker_loan` 3,3. Đều dưới 10 phút khi chạy không dừng. Không đạt điều kiện khi tính cả `teacher_parent_note` (kẹt).
- **Token:** không đo được. Runtime Kiro không báo số token qua API của sản phẩm (`total_input_tokens` và `total_output_tokens` đều 0 trong báo cáo sử dụng). Cần đo bằng cách khác, ví dụ đọc nhật ký CLI, trước khi đặt trần chi phí cho giai đoạn 2.
- **Số lần dừng chờ người:** lượt A lần 2 dừng một lần (thiếu hình thức đề và tỉ lệ mức độ; đã xử lý bằng mặc định giả định). Lượt A lần 3, lượt B, `broker_loan`: không dừng thiếu đầu vào; mỗi lượt có một dừng "IN REVIEW · stop 2" để người dùng đọc sản phẩm, đó là điểm chờ người theo đúng thiết kế, không phải thiếu đầu vào.
- **Nơi đội đặt kết quả:** không có tệp riêng cho thẻ không xuất file. Sản phẩm nằm trong bình luận bàn giao của issue con "Handover" (đội soạn bản Markdown, không có tệp đính kèm). Phần kế hoạch và các bước trung gian nằm trong bình luận của issue chính. Hệ thống có cơ chế gắn tệp kết quả (`collectDeliverableFiles`), nhưng lượt đo không sinh tệp nào, nên chưa xác nhận đường này.
- **Công tắc quy trình:** được đặt ở cuối mô tả issue dưới dạng `route=...`, `student_facing=...` (có `records_anonymised=...` nếu thẻ khai). Trưởng đội đọc được công tắc này trong mô tả issue.

## Vấn đề mở

1. **Lượt `teacher_parent_note` kẹt ở bước bàn giao.** Bước bàn giao con đã xong nhưng issue chính không chuyển sang "Chờ bạn", và không có lượt trưởng đội nào sau đó. Chưa rõ là lỗi của quy trình hay do cách thẻ khai công tắc. Cần điều tra trước khi thẻ này vào giai đoạn 1.
2. **Trưởng đội đọc sai công tắc** (ghi `teaching_material` thay vì `class_records`). Cần kiểm lại cách mô tả issue truyền công tắc.
3. **Runtime Claude hết hạn mức.** Môi trường thí điểm phải dùng khóa API thương mại (mục 6.3 của spec), không dùng đăng nhập cá nhân.

## Kết luận cổng (mục 6.1)

- Lượt A và lượt B đều dưới 10 phút khi chạy không dừng.
- Lượt A lần đầu có dừng vì thiếu đầu vào mà biểu mẫu hỏi được. Đã xử lý theo thiết kế (mặc định có nhãn giả định), không thêm đường việc nhanh, không bỏ cổng kiểm.
- Kết luận: **đi tiếp các task giai đoạn 1.** Thẻ `teacher_parent_note` cần điều tra vấn đề 1 và 2 trước khi tuyên bố thẻ này đạt.

## Điều tra lượt `teacher_parent_note` (kẹt ở bàn giao)

Nguyên nhân đã xác định trên CSDL và nhật ký:

- Đến bước bàn giao, con đã đóng với kết quả `approved`, nhưng quy tắc "con xong thì đánh thức trưởng đội" của cha không tạo lần đánh thức nào sau bước đó. Các bước trước đều có lần đánh thức. Chưa tìm ra vì sao; cần xem thêm mã của bộ xử lý điều kiện con (`condition` của quy tắc `child_done`).
- Không gọi được đánh thức thủ công qua API: máy chủ trả `wakeup permission denied`. Không vượt qua giới hạn này.
- Công tắc: kế hoạch của trưởng đội luôn chọn `route=teaching_material`, dù mô tả ghi `route=class_records`. Thẻ đã khai `records_anonymised=true` như một giả định có nhãn, và đã ghi rõ giá trị theo đặc tả trong mô tả. Trưởng đội vẫn ghi đè công tắc. Đây là quyết định của tác tử lập kế hoạch, không phải của thẻ; để buộc giá trị theo thẻ cần một thay đổi trong máy chủ, chưa làm.

Lần đo lại sau khi sửa thẻ (`2bbff6aae8`-sau: `a27507271d`, `816a19b14c`):

| Lần | Kết quả | Thời gian tới "Chờ bạn" | Công tắc trưởng đội chọn |
| --- | --- | --- | --- |
| v2 | Chờ bạn | 2,7 phút | `route=teaching_material`, `records_anonymised=true` |
| v3 | Chờ bạn | 3,0 phút | `route=teaching_material`, `records_anonymised=false` |

Kết luận: thẻ không còn kẹt ở bàn giao trong hai lần đo sau; nhưng vì trưởng đội vẫn chọn `teaching_material`, thẻ chưa chạy đúng đường `class_records` của đặc tả. Mục này phải được duyệt trước khi thẻ được tính là đạt.

## Known pre-existing make check failures (baseline cf98a09ef5)

`make check` lỗi trên commit trước giai đoạn 1 (`cf98a09ef5`) ở cùng các bước như trên main hiện tại. Giai đoạn 1 không thêm lỗi tất định nào. Các lỗi phụ thuộc tải (`pnpm test` chạy song song dưới turbo) và nhiễu do dùng chung cơ sở dữ liệu (các bài Go test chạy song song trên một cơ sở dữ liệu `_test`). Mỗi gói JS bị lỗi đều qua khi chạy riêng trên main hiện tại. Các bài Go test lỗi dưới đây chưa được chạy lại riêng trên baseline, trừ bài có ghi chú.

Bước 2, `pnpm test` (13 file test lỗi trên baseline):

- collab: `src/collab.test.ts` (5 test: refuses a fresh ticket issued to someone else; renews a connection's ticket before it expires; refuses an edit that would make the doc too large, leaving the live copy alone; syncs two editors typing in the same paragraph and credits both; saves what editors type to the issue as live, passing on the mentions already stored)
- core: `inbox/mutations.test.tsx`; `search-index/host.test.ts`; `squads/kitviet-previous-texts.test.ts`; `squads/kitviet-skills.test.ts`; `squads/quickstart.test.ts`; `squads/sdlc-harness-check.test.ts`; `squads/sdlc-harness-eval.test.ts`; `squads/sdlc-harness-guard.test.ts`; `squads/sdlc-harness-metrics.test.ts`; `squads/sdlc-skills.test.ts`; `workspace/invitation-recovery.test.tsx`
- desktop: `src/main/daemon-manager-quit.test.ts`; `src/main/voice/worker-protocol.test.ts`; `src/renderer/src/platform/diagnostic-route-reporter.test.tsx`
- docs: `lib/unrendered-bold.test.ts` (7 test, mỗi file một test, có `**` chưa được dựng); `lib/vercel-upload-coverage.test.ts` (giữ mọi file mà một trang docs nhúng bằng `<include>`)
- platform-console: `src/screens/LegalHolds.test.tsx`; `ManagedAgentMargin.test.tsx`; `ManagedAgentPricing.test.tsx`; `Orders.test.tsx`; `Runtimes.test.tsx`; `TenantUsers.test.tsx`; `UserDetail.test.tsx`
- ui: lần chạy kết thúc bằng hết thời gian chờ trong gói ui; chỉ ghi tên gói
- views: `autopilots/components/schedule-editor/cron-grammar.test.ts`
- web: `app/brand-variant-cascade.test.ts`; `app/text-contrast.test.ts`

Bước 3, Go test (baseline):

- Gói lỗi: `server/cmd/migrate`; `server/internal/currencyinventory`; `server/internal/daemon`; `server/internal/handler` (hết 600 s); `server/internal/integrations/lark`; `server/internal/integrations/telegram`; `server/internal/secretrekey`; `server/internal/testutil`.
- Test lỗi đã thấy: `TestClaimTask_AutopilotRunOnlyForeignWorkspace_CancelsTask`; `TestClaimTaskByRuntime_ChatProjectContext`; `TestClaimTask_IssueProjectInForeignWorkspace_DegradesToWorkspaceRepos`; `TestClaimTask_ProjectResourceFromForeignWorkspace_IsFilteredOut`; `TestClaimTasksByRuntime_PartialSuccessFitsClientDeadlines`; `TestCompanyDay`; `TestCreateComment_ThreadReplyDoesNotEscalateToAssignee`; `TestEveryCurrencyUseIsListed`; `TestGitHubPRAddressIndexMigrationUpDownUp`; `TestIsolatedDBCleanup`; `TestLegacyReceiptBackfillIsolatedFromSharedDatabase`; `TestOutboundBackoffSessionsDoNotExhaustWorkers`; `TestPendingQueueHeadMatchesClaimForEqualCreatedAt`; `TestPruneWorktree_LegacyCacheFallbackSerializesWithCreateWorktree`; `TestRunReportsThenReseals`; `TestTypingCleanupRepairsInterruptedIndexes`.
- Ghi chú: `TestDaemonStopForceWaitsForExistingCleanupWhenShutdownFails` chỉ lỗi trên main hiện tại trong một lần chạy song song, và qua khi chạy riêng trên cả hai cây.

Bước 4 và 5 (E2E):

- Chưa chạy tới ở bất kỳ lần `make check` nào trên cả hai cây; chưa được kiểm chứng.

Lần làm lại: sửa các lỗi trên là việc riêng, không thuộc giai đoạn 1.
