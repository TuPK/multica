# Gói nghề: ghi nhận nghiệm thu V1 (rollout)

Ngày: 2026-12-08. Phạm vi: Giai đoạn 6, Task V1 trong [plan.md](plan.md). Làm trực tiếp trên `main`. Cổng còn mở: xem mục cuối.

## 1. Đã chạy và kết quả

| Kiểm tra | Lệnh | Kết quả |
| --- | --- | --- |
| E2E gói nghề trên stack cô lập | `bash e2e/profession-packs-stack.sh test e2e/profession-packs.spec.ts` | 2/2 xanh: chữ ký (33 s), sổ (1,6 phút, gồm kiểm trang phiếu bàn giao trên trình duyệt) |
| Handler: chữ ký, chứng chỉ, phiếu bàn giao, sổ, batch | `go test ./internal/handler -run 'Signoff\|Credential\|Handover\|Regulation\|Batch'` | ok (310 s), chạy trước khi thêm cổng flow |
| Cổng flow → done | `go test ./internal/handler -run TestFlowMoveIntoDoneNeedsSignoff` | PASS. Đã kiểm đỏ: tắt cổng thì test báo `the squad's agent: err = <nil>, want signoff_required`, rồi hoàn nguyên |
| Route thử và route bảng | `go test ./cmd/server -run 'TestTestRegulations\|TestRouteTable'` | ok |
| Bộ test flow (`-run 'Flow\|flow'`, `-timeout 60m`) | `go test ./internal/handler -p 1 -count=1 -timeout 60m -run 'Flow\|flow'` | ok (137,7 s), exit 0, gồm cổng flow và `TestFlowManifests_*` |
| Typecheck | `pnpm typecheck` | 15/15 task xanh |
| Kiểm catalog | `pnpm catalog:check` | ok, 313 template |
| Test script | `pnpm test:scripts` | 503 pass, 0 fail |
| Đăng ký fork | `pnpm sync:register --check` | ok |
| Rà soát bảo mật | `/security-review` trên thay đổi | không có phát hiện từ mức tin cậy 8 trở lên |

Cổng `make check` không chạy. Script này dùng `.env`, tức cơ sở dữ liệu dev `delegora_multica_51` và máy chủ dev cổng 18131, và chạy toàn bộ Playwright trên đó. Chạy nó là vi phạm quy tắc "không dùng DB dev, không E2E trên stack dev". Thay bằng các lệnh trên.

## 2. Mục đỏ

Đỏ có sẵn trên `main`, không do gói nghề. Các thay đổi của V1 không chạm các file này.

- TypeScript: `packages/views/locales/parity.test.ts` (9 trường hợp, namespace `projects`: zh-Hans, zh-Hant, ko, ja, ru, fr, es, pt-BR), `packages/views/locales/copy-hygiene.test.ts` (cùng namespace `projects`), `packages/core/squads/sdlc-skills.test.ts` (2 trường hợp: "keeps the autonomy rules…", "lets the lead unblock…"). Chạy trên cây làm việc: 11 đỏ, 681 xanh.
- Go: không có đỏ mới. `TestFlowManifests_RulesHoldForEverySquad` đỏ ở lần chạy đầu do số đếm cứng 21; đã sửa thành 22 (xem mục 3).

Các mục sau có trong danh sách đỏ có sẵn của plan nhưng chưa chạy lại trong lượt này: `TestEveryRouteByProjectObjectIDHidesPrivateProjects`, `TestCompanyDay` (cần WeKnora), `TestReportTaskEnvironments_TaskWithoutIssueIsIgnored`, `TestWorkspaceDeletionManifestCoversPublicSchema`. Các file của chúng đều không nằm trong diff của V1. Chưa xác nhận lại trên `origin/main` bằng cách chạy.

## 3. Bộ test flow

Lần chạy 10 phút đầu bị hết giờ mặc định của Go trước khi xong. Thông báo đầu tiên trong log:

- `TestFlowManifests_RulesHoldForEverySquad`: `kitVietFlowIDs lists 22 flows, want the 21 squads`. Danh sách có 22 flow `flow_kv_*` và catalog có 22 squad `kv_*` (khớp khi bỏ tiền tố). Số 21 là hằng cứng cũ, không khớp catalog. Đã sửa số đếm thành 22 trong `flow_manifest_rules_test.go`; nội dung squad không đổi.
- `TestFlowManifests_EveryManifestCompiles` chạy hết trong bộ 60 phút, không đỏ. Lần chạy đầu với giới hạn mặc định 10 phút bị hết giờ khi test này đang chạy; đó là giới hạn thời gian, không phải lỗi test.

## 4. Mục bỏ qua và lý do

- E2E giao diện đơn giản (việc có flow với cổng, đóng cổng qua API, "Đã được soát" đúng số): **chưa làm**. Cần một flow đã xuất bản với cổng chạy được trên stack. Chưa dựng được trong lượt này. Thành phần `GateChecks` chỉ hiện khi flow được quản lý, nên không có flow thì E2E không có gì để kiểm.
- Kịch bản thêm vào `e2e/simple-mode.spec.ts`: **chưa làm**, phụ thuộc mục trên.
- E2E chạy trên stack dev hoặc production: **không** làm. Không bật cờ trên máy chủ nào.
- `make check`: xem mục 1.
- Toàn bộ `go test ./...` và `pnpm test`: chỉ chạy các gói liên quan.

## 5. Bảo mật

Phát hiện và sửa trong commit riêng:

- **Flow đưa yêu cầu đã ký vào `done` mà không cần hồ sơ.** Đường ghi qua flow (`routeFlowRequest` và bước tiếp tục trong `flow_engine_ops.go`) không đi qua kiểm tra chữ ký của cập nhật trực tiếp. Người quản lý squad không có hồ sơ có thể hoàn tất việc của squad có `signoff`. Sửa: `flowSignoffGate` (`flow_signoff_fork.go`) gọi tại hai điểm trước khi ghi. Agent, khách và ghi không có actor đều bị từ chối. Test đỏ khi tắt cổng.

Đã kiểm, không có lỗ hổng cần sửa:

- Số chứng chỉ: chỉ người nắm giữ, chủ sở hữu và quản trị viên thấy. E2E kiểm: thành viên khác không thấy số, khách bị 403 khi liệt kê.
- Cập nhật hàng loạt: kiểm chữ ký trước khi ghi, một điểm từ chối làm cả lô bị từ chối. E2E kiểm.
- Khách với phiếu bàn giao: `loadIssueForUser` từ chối. E2E kiểm (mã ≥ 400).
- Route thử (`POST /api/test/regulations/publish`): chỉ có khi `DELEGORA_TEST_ROUTES=1` và `APP_ENV` là môi trường dev. Chỉ chủ sở hữu hoặc quản trị viên gọi được. Ghi chú: việc ghi đè sổ là toàn cục của tiến trình, chỉ tồn tại trên stack thử.

Rủi ro còn lại, không sửa: chủ sở hữu có thể khai và tự xác nhận chứng chỉ của chính mình. Đây là quyết định thiết kế về người được chứng nhận hồ sơ, không phải lỗi mã.

## 6. Giả định đã chọn

- "Việc xong sau ngày hiệu lực" được hiểu theo mã (`reviewRows`): việc xong **sau** ngày dòng có hiệu lực thì bị soát lại. Plan viết "xong trước ngày hiệu lực có issue soát lại", câu này mâu thuẫn với mã. E2E theo mã.
- Khách liệt kê hồ sơ: trả 403, không trả danh sách không có số. Chọn để không lộ cả trạng thái.
- Flow không thể hoàn tất việc đã ký bằng agent. Việc dừng ở bước cuối cho đến khi thành viên có hồ sơ bấm. Đây là hành vi đúng đặc tả §7.2.
- Playwright cần `chromium_headless_shell-1208`, môi trường chỉ có bản 1255. Đã chạy `pnpm exec playwright install chromium` để cài bản khớp.
- Next dev không cho hai server cùng thư mục build. Thêm biến `DELEGORA_WEB_DIST_DIR` vào `apps/web/next.config.ts`, mặc định không đổi hành vi. Khởi động stack vẫn ghi `apps/web/tsconfig.json` và script khôi phục file đó.

## 7. Cổng còn mở

| Cổng | Trạng thái | Chặn |
| --- | --- | --- |
| L1 Pháp lý | Mở | Phát hành `kv_household_tax` |
| L2 Người duyệt sổ | Mở | Phát hành bất kỳ phiên bản sổ nào |
| L3 Điều khoản | Mở | Mở gói cho khách bên ngoài |
| L4 Giấy phép phần mềm | Mở | Vận hành dịch vụ cho khách bên ngoài |
| L5 Bật durable | Mở | Giai đoạn 7 |

Không bật `profession_packs` trên máy chủ nào. Cờ chỉ bật trong stack thử.

## 8. Trạng thái

Task V1 còn dở ở: E2E giao diện đơn giản (mục 4) và chạy lại bộ flow đầy đủ (mục 2, 3).
