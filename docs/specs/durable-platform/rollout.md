# Rollout chương trình Delegora bền vững (F1)

Ngày: 2026-11-28. Nhánh `durable-platform`, HEAD gốc `33a0ce26ea`. File này ghi bằng chứng thật, không ghi kết quả dự kiến. Trạng thái **chưa sẵn sàng bật cờ** cho người dùng: review xhigh cuối và Playwright C6/D7 chưa chạy.

## 0. Cập nhật lần commit này

- Các mục review 1–16 đã được sửa trong code (kiểm từng mục bằng đọc code và test), gồm các lỗi bảo mật chặn bật cờ: route chỉ dành cho người (`RequireHumanActor`) cho effects, intents, principal, envelope; intent không tự chạy lại sau khi đã duyệt; undo và đảo quyết định có trạng thái rõ ràng (409).
- Test DB tuần tự trên `multica_test`: `cmd/server`, `internal/migrations`, `cmd/migrate` xanh; `internal/service` và `internal/handler` còn một số test flaky do timeout DB dưới tải máy (chạy riêng đều PASS): `TestSettlementTriggerDoesNotBlockSharedComments`, `TestRuntimeOfflineRetryWaitsForHealthyRuntime`, `TestClaimTaskConcurrentCapacityRespected`, `TestClaimTasksByRuntime_ResponsePrecedesRecoveryNotifications`, `TestRuntimeMemberSharingAddUnderEachAction`, `TestEnqueueTaskForIssueAutopilotPreservesTriggerOwnerAfterRunCloses` (lỗi email trùng do dữ liệu test còn sót).
- Chưa chạy: Playwright C6/D7, `make check`, `pnpm sync:*`, và review độc lập bằng codex (credit đang hết). Chưa bật cờ trên bất kỳ môi trường nào.
- Các sai lệch spec đã nêu ở mục 4 vẫn cần người viết spec quyết.

## 1. Trạng thái tổng

| Hạng mục | Trạng thái | Bằng chứng |
|---|---|---|
| Build và vet server | Xanh | `go build ./...`, `go vet ./internal/service ./internal/handler ./internal/migrations ./cmd/migrate` |
| Test service (DB `multica_test`) | Xanh | `go test ./internal/service -count=1` → ok (156s) |
| Test migrations và cmd/migrate | Xanh | `go test ./internal/migrations ./cmd/migrate -count=1` → ok |
| Test handler (DB `multica_test`) | Xanh, 1 test flaky | `go test ./internal/handler -count=1` → chỉ `TestInboxReadThreeInstancesBoundSlowSQL` đỏ do timing; chạy riêng PASS |
| Vitest core durable | Xanh | `pnpm --filter @multica/core exec vitest run durable` → 33 file, 207 test |
| Vitest views (badge, Hub) | Xanh | `pnpm --filter @multica/views exec vitest run durable/open/attestation-badge.test.tsx hub/hub-item-page.test.tsx` → 18 test |
| Playwright `e2e/durable` (C6, D7) | **Chưa chạy** | Cần backend và frontend cô lập trên `multica_test`. Backend ở `:8080` đang trả 200 là stack dev dùng DB `multica`, không được dùng để chạy e2e |
| `make check` | **Chưa chạy** | Chưa chạy cả frontend lẫn backend đầy đủ trong phiên này |
| `pnpm sync:contract`, `pnpm sync:coverage`, `pnpm test:scripts` | **Chưa chạy** | |
| Review bảo mật xhigh (codex) | **Chưa chạy** | Codex báo "Your workspace is out of credits" ở mọi lần thử |
| Bật cờ trên dev (F2) | **Không làm** | Cần người dùng đồng ý; không bật cờ trên bất kỳ môi trường nào |

## 2. Lỗi trong review và trạng thái sửa

Mã theo `review-codex-xhigh.md`.

| Mã | Nội dung | Trạng thái | Ghi chú |
|---|---|---|---|
| C1 | Kiểm `call_sha256` trước khi thực thi | Đã sửa | Lệch hash: không gọi gateway, `failed`, ghi chú "call hash mismatch" |
| C2 | Attestation khớp `template_ref` (Hub và seat offer) | Đã sửa | Ref rỗng là chưa xác minh |
| C3 | Task dự đoán và tự áp | Đã sửa | Task dự đoán qua đường enqueue chuẩn; tự áp chỉ khi đủ điều kiện spec 6.5 |
| C4 | Đảo quyết định có hiệu lực, idempotent | Đã sửa | Idempotent theo `predID`; đếm theo `DISTINCT subject_id` |
| C6 | Kịch bản F5/F6 trong e2e | Đã viết, **chưa chạy** | `e2e/durable/effects.spec.ts` |
| D7 | `e2e/durable/shadow.spec.ts` | Đã viết, **chưa chạy** | |
| B2 | Hai nguồn hệ quả thiếu hook | Một phần | Đã hook Action API (ghi và xoá storage). Không có nguồn webhook gửi ra khớp spec; xem mục 4 |
| B3 | Test khối khai báo trong briefing | Đã sửa | `TestEffectDeclarationBriefingFollowsFlag` |
| Q1 | Trigger transition ghi khi cờ tắt | **Giữ, cần người viết spec quyết** | Xem mục 4 |
| Q2 | Intent kẹt ở `approved` | Đã sửa theo quyết định D1 | Quét sau 10 phút → `failed`, không tự thực thi lại |
| Q3 | Metric Reach và cửa sổ 30 ngày | Đã sửa | Đọc `reach_snapshot`, không chốt sớm |
| Q4 | Phân loại khai báo Reach | Đã sửa | `declared` tách khỏi `EffectsAgent30d` |
| Q5 | Tạo issue lấp khoảng trống nguyên tử | Đã sửa | Một transaction, khoá hàng gap |
| Q6 | Flow kẹt khi intent bị từ chối hoặc hết hạn | Đã sửa | Dừng bước với lý do `rejected`/`expired` |
| Q7 | Test shadow đếm toàn DB | Đã sửa | Lọc theo fixture |
| Q8 | Gate đọc thêm hai SELECT | Đã sửa | Gộp vào một INSERT có điều kiện; ngân sách đọc 0 |
| Q9 | Append-only mở rộng hơn spec | Một phần | Giữ `undoing` để undo chỉ gọi provider một lần; sai lệch so với spec 4.4 |
| Q10 | Job học bỏ quyết định chưa xử lý quá 6 giờ | Đã sửa | |
| Q11 | Import OCF bỏ sót dữ liệu | Đã sửa | Xác minh bằng 10 test OCF |
| Q12 | Gate Hub theo `durable_open` | Đã sửa | Backend và frontend |
| N1 | JSON lỗi OCF không qua zod | Đã sửa | `packages/core/durable/ocf/mutations.ts` |

## 3. Quá trình sửa và lưu ý về công cụ

- Codex (`gpt-6.1-terra`, xhigh) chạy hai vòng và hết credit giữa chừng. Sandbox của codex không kết nối được PostgreSQL, nên mọi test DB được chạy lại bởi người điều phối.
- Agy (`gemini-4-neon-high`, effort high) làm nốt phần còn lại theo brief có quyết định thiết kế. Sau đó agy sửa ba test hồi quy được phát hiện khi chạy lại test DB.
- Tôi kiểm chứng lại từng lượt bằng test DB tuần tự, không chỉ dựa vào báo cáo của agy hay codex.

## 4. Giả định và xung đột spec (cần người viết spec quyết)

1. **Q1, trigger transition (spec 2.10 mục 7 và 2.2, D26):** trigger `1044` luôn ghi `issue_status_transition` dù cờ `durable_outcomes` tắt. Consumer chỉ xử lý khi cờ bật. Không đổi migration đã merge, không đổi spec. Cần quyết: có coi bảng này là bảng nền độc lập cờ hay không.
2. **Q9, effect log (spec 4.4):** claim trung gian `executed → undoing → executed|undone` để provider undo chỉ được gọi tối đa một lần. Spec chưa liệt kê bước này. Cần bổ sung vào spec 4.4.
3. **D1, intent bị gián đoạn (spec 5.3 và 5.6):** intent `approved` quá 10 phút chưa có kết quả chuyển sang `failed` với ghi chú "không rõ hành động đã chạy hay chưa". Hệ thống không tự thực thi lại vì gateway không có idempotency key. Cần bổ sung hành vi này vào spec 5.3.
4. **B2, nguồn `webhook`:** không có nguồn webhook gửi ra khớp spec (`webhook_delivery_worker.go` chỉ xử lý webhook đi vào). Không tạo nguồn mới. Cần người viết spec xác nhận bỏ hoặc hoãn khỏi phạm vi v1.
5. **Cấu trúc locale (spec 14.2):** khoá durable nằm trong `packages/views/locales/<locale>.ts`, không phải `durable.ts` riêng. Chưa quyết.

## 5. Việc còn lại trước khi bật cờ

1. Review xhigh (codex) trên toàn bộ thay đổi, chỉ đọc, lặp đến khi sạch. Đang bị chặn bởi hết credit.
2. Playwright `e2e/durable` (C6, D7) trên backend và frontend cô lập, dùng DB `multica_test`. Không dùng stack `:8080` của dev.
3. `make check`, `pnpm sync:contract`, `pnpm sync:coverage`, `pnpm test:scripts`.
4. `/security-review` và sửa trong commit riêng.
5. Giải quyết các mục ở mục 4.
6. F2: chỉ khi người dùng đồng ý. Không làm trong lượt này.

## 6. Test flaky ghi nhận

- `TestClaimTaskConcurrentCapacityRespected` (service): lỗi timeout khi xoá DB test isolated. Chạy riêng PASS.
- `TestInboxReadThreeInstancesBoundSlowSQL` (handler): "slow reads did not start". Chạy riêng PASS.
- `TestClaimTasksByRuntime_ResponsePrecedesRecoveryNotifications` (handler): flaky, chạy riêng PASS.

Các test này không thuộc phạm vi durable. Ghi lại để không nhầm với hồi quy.

## 7. Kết quả F1 (2026-12-08, nhánh `durable-platform` tại `37e62b0f40`)

**F1 không đạt.** Không có mã nguồn nào bị sửa trong lượt này: mọi đỏ dưới đây đã có sẵn ở trạng thái đầu, nên không có đỏ mới do lượt này. Máy chạy ở tải rất cao (load average 30–116, nhiều phiên dùng chung), nhiều đỏ là timeout của worker hoặc `go test` mặc định 10 phút; những mục đó đã được ghi rõ bên dưới.

### 7.1 Môi trường cô lập

- Backend: API chạy từ mã nguồn trên một DB test riêng (`*_test`, đã migrate), cổng riêng. Stack dev không bị đụng tới.
- Frontend: bản build production của một bản sao working tree, trỏ vào API cô lập. Không chạy trong checkout chính vì tiến trình dev đang giữ thư mục build.
- Thư mục `test-results/` ở gốc repo thuộc root (từ lần chạy cũ), nên Playwright lỗi `EACCES` khi ghi kết quả. Lượt này ghi kết quả ra thư mục tạm riêng. Không sửa thư mục đó.
- Cờ feature: không bật cờ nào.

### 7.2 Bảng kiểm

| Hạng mục | Kết quả | Ghi chú |
|---|---|---|
| `make check` (nguyên khối) | **Không chạy** | Gồm cả toàn bộ suite Playwright và `go test` toàn repo; chạy trên máy tải này không khả thi. Thay bằng các bước dưới. |
| `pnpm typecheck` | Pass | exit 0, 8m42s |
| `pnpm test` (Vitest, turbo) | **Đỏ** | Xem 7.3 |
| `scripts/test-go.sh` toàn bộ | **Không chạy** | Chỉ chạy các gói durable, xem 7.4 |
| `pnpm exec playwright test e2e/durable` | **Đỏ / chưa chạy** | 16 test: 3 đỏ, 13 không chạy, xem 7.5 |
| `pnpm sync:contract` | Pass | 216 feature, 412 kiểm tra |
| `pnpm sync:coverage` | Exit 0, có cảnh báo | 257 file upstream đã sửa nhưng không có kiểm tra nào trong contract nhắc tới. Advisory, chưa xử lý. |
| `pnpm test:scripts` | Pass | 462 pass, 0 fail (`scripts/` có thay đổi trong phạm vi durable) |
| `/security-review` (phạm vi: durable từ `33a0ce26ea`) | Không có phát hiện ≥ 8 | Xem 7.6 |

### 7.3 Vitest (`pnpm test`)

- `@multica/core` chạy lại riêng (ít tải hơn): 14 đỏ trong 5 file, không phải timeout: `catalog/marketing-domain` (1), `squads/company-template-data` (1), `squads/kitviet-skills` (1, dữ liệu sinh ra lệch với `generate-kitviet-pack.mjs` ngay cả sau `pnpm catalog:build`), `squads/sdlc-harness-check` (9, kiểm tra chứng nhận qua git), `squads/sdlc-skills` (1). Không có test nào trong các file durable.
- `@multica/docs` 7 đỏ: `runtime-facts-coverage` (1) và `unrendered-bold` (6, nội dung `.mdx` có `**` chưa render).
- `@multica/web` 1 đỏ: `product UI expresses text hierarchy with tokens, not transparency` (timeout 422s).
- `@multica/desktop` 6 đỏ: 5 test CLI/daemon và 1 `electron-builder hook resolver`, phần lớn là timeout 5–50s.
- `@multica/views`: worker bị timeout khi máy tải cao (không có assertion nào lỗi được ghi nhận). Chưa chạy lại riêng.
- `@multica/ui` pass (22 pass, 1 skip). `@multica/collab` pass (34).

### 7.4 Go (test DB, `-p 1`)

- `internal/migrations`, `cmd/migrate`: pass.
- `internal/service`: pass (`-timeout 90m`, 422s). Lần chạy đầu bị timeout 10 phút mặc định.
- `cmd/server`: **3 đỏ** (chạy lần đầu, chưa chạy lại):
  - `TestRouteTableMatchesGolden`: bảng route lệch golden file, báo "added (878)". Golden file lỗi thời so với route hiện tại; cần cập nhật bằng quy trình sinh golden của repo.
  - `TestSweepDispatchedStaleTask`: "expected at least 1 stale dispatched task".
  - `TestLocalAttachmentAPIStillRequiresMembership`: trả 401 thay vì 404.
- `internal/handler`: **20 đỏ** (`-timeout 90m`, 2174s). Nhóm chính:
  - Webhook (12): `TestWebhookDeliveryWorker_*`, `TestWebhookHandler_*`, `TestWebhookGitLabCI_*`, và các test paced/redelivery.
  - Quick-create, restricted project, outcome visibility, squad và stage leader (8), ví dụ `TestQuickCreateIssueRespectsProject` (422 `runtime_offline`), `TestBacklogToTodoByAgentTriggersSquadLeader`.
  - `TestWorkspaceWakeupsInventory`, `TestCompanyDay`, `TestTeamAppAccountsAgentAppUnderEachAction`.
  - `TestWorkspaceDeletionManifestCoversPublicSchema`: 21 bảng public chưa được phân loại, không có bảng durable nào trong danh sách. Vì vậy chưa thấy lỗ hổng xóa dữ liệu durable, nhưng 21 bảng còn lại cần người sở hữu manifest xử lý.
- Các gói durable khác (`cmd/server` trong phần durable-wiring, `scheduler`, `middleware`) chưa chạy riêng.

### 7.5 Playwright `e2e/durable` (16 test, 1 worker)

- `effects.spec.ts` (serial, 14 test): test đầu lỗi `COMPOSIO_BASE_URL is not set`, cần fake Composio và `FF_DURABLE_EFFECTS=true`. 13 test còn lại không chạy do serial. **Đỏ vì cờ tắt.**
- `outcomes.spec.ts` spec 17.2 (1): `PUT /api/squads/.../autonomy/envelope` → 503 `durable outcomes is off`. **Đỏ vì cờ tắt.**
- `shadow.spec.ts` spec 17.2 (3): `POST /api/agents/.../shadow` → 404. **Đỏ vì cờ tắt** (route không mount).
- C6 (`effects.spec.ts`, F5/F6) và D7 (`shadow.spec.ts`) đã chạy ở đây; trước đó chưa chạy. Cả hai vẫn đỏ vì cờ tắt. Chưa có bằng chứng nào cho thấy chúng đúng khi bật cờ.
- Để chạy được cần bật cờ trên stack cô lập (`FF_DURABLE_EFFECTS` và các cờ liên quan), việc này nằm ở F2 và cần người dùng đồng ý.

### 7.6 Security review (phạm vi: durable từ `33a0ce26ea`)

Phạm vi: 173 file không test trong `server/`, `packages/`, `apps/` đã đổi trong khoảng đó. Vì `origin/durable-platform` là tổ tiên của `main`, so với `main` gần như không có diff, nên tôi dùng `33a0ce26ea` làm mốc.

Đã đọc: đăng ký route (`router_fork.go`, `router.go`), route effects/intents/principal/seat offers/attestation/test route, `DeclareEffect`, `ApproveIntent`, `VerifyAttestation`, `taskFromRequestHeader` và việc middleware xoá/gắn lại `X-Task-ID`.

Kết luận: không có lỗ hổng nào đạt confidence ≥ 8.
- Route ghi của durable đều có `RequireHumanActor` (và `RequireWorkspaceRole` cho owner/admin khi cần).
- `X-Task-ID` bị middleware xoá và gắn lại từ token của task, nên agent không tự giả mạo được.
- Route test chỉ mount khi `MULTICA_TEST_ROUTES=1` và không phải production.
- `VerifyAttestation` nhận host từ caller nhưng bị giới hạn bởi `validAttestationHost` và `hub.NewSafeFetcher`.

Chưa đọc hết: `durable_ocf_fork.go`, `durable_necessity_*`, `durable_reach_*`, các hàm xử lý dossier và shadow. Mục E3–E5 còn dở, theo yêu cầu không review sâu.

Lưu ý thiết kế (không phải lỗ hổng): `effect declare` là báo cáo tự khai. Agent chọn `class`, nên cổng chỉ mạnh bằng sự trung thực của agent. Cần người viết spec xác nhận.

### 7.7 Việc còn lại cho F2

1. Chạy lại `e2e/durable` với cờ bật trên stack cô lập (cần đồng ý của người dùng). Mục tiêu: 16/16 pass.
2. Sửa hoặc xác nhận đỏ sẵn của `handler` (webhook, quick-create, squad) và `cmd/server` (golden route, stale dispatch, membership 401/404).
3. Cập nhật golden route table và phân loại 21 bảng trong manifest xoá workspace.
4. Chạy lại `cmd/server` và `handler` riêng để xác nhận đỏ không phải do tải.
5. Chạy `make check` đầy đủ khi máy đủ rảnh.
6. Xử lý cảnh báo `sync:coverage` (257 file).
7. Xử lý `test-results/` root-owned.

## 8. Kết quả F1 lần 2 (2026-12-09, nhánh `durable-platform`)

**F1 chưa đạt.** Đã sửa một lỗi thật của durable (mục 8.2) và cách chạy e2e cô lập (commit `f9effa5666`). Còn đỏ không thuộc durable và một test durable chưa ổn định, nên chưa bật cờ.

### 8.1 Commit trong lượt này

| Commit | Nội dung |
|---|---|
| `13f194993d` | `fix(durable)`: thêm `X-Attention-Opened-At` vào danh sách CORS, kèm test preflight |
| `f9effa5666` | `test(durable)`: `e2e/durable/run-isolated.sh` chạy suite trên API cô lập với cờ test-only; sửa ghi chú setup trong `effects.spec.ts` |
| (commit này) | `docs(durable)`: mục 8 |

Cờ durable chỉ có trong tiến trình của runner. Không sửa file env, không đổi giá trị mặc định, không chạm stack dev. DB là một DB `*_test` riêng.

### 8.2 Lỗi durable đã tìm và sửa

- **Duyệt intent từ giao diện web không tới được server.** Web gửi `X-Attention-Opened-At` khi duyệt, từ chối và duyệt hàng loạt intent, nhưng header này không nằm trong `corsAllowedHeaders`. Trình duyệt chặn ở preflight: log API chỉ có `OPTIONS` và không có `POST`, nút "Approve edited version" không báo lỗi và không có kết quả. Test `effects.spec.ts` "a person edits the email in the inbox and approves it once" bắt được lỗi này. Sau khi sửa, test pass.

### 8.3 Kết quả kiểm tra

| Hạng mục | Kết quả | Ghi chú |
|---|---|---|
| `pnpm typecheck` | Pass | exit 0 |
| `pnpm sync:contract` | Pass | 216 feature, 412 kiểm tra |
| `pnpm sync:coverage` | Exit 0 | Cảnh báo tư vấn, không chặn |
| `pnpm test:scripts` | Pass | 462 pass, 0 fail |
| Go `cmd/server` (đầy đủ, `-p 1`) | 2 đỏ | Xem 8.4, cả hai không thuộc durable |
| Go `internal/handler`, `internal/service`, `internal/featureflags`, `internal/connectedapps` (lọc theo tên durable, `-p 1`, `-timeout 90m`) | Pass | `handler` 650s, `service` 732s |
| Go `internal/handler` đầy đủ | Không chạy lại | Lượt trước: 9 đỏ, xem 8.4 |
| Vitest `@multica/core` | 5 đỏ / 489 file | Không file nào nhắc tới durable |
| Vitest `@multica/docs` | Pass | 14/14 file, 1471 test |
| Vitest `@multica/web` | Pass | 51/51 file, 445 test |
| Vitest `@multica/desktop` | 4 đỏ / 96 file | Không file nào nhắc tới durable |
| Playwright `e2e/durable` | 15/16 pass trong lần chạy đầy đủ có CORS fix; `shadow` đỏ ở lần chạy sau | Xem 8.5 |
| `make check` | Không chạy | Chạy nguyên khối không khả thi trên máy đang tải |
| `/security-review` lần 2 | Không chạy | Thay đổi durable lần này chỉ thêm một header vào allowlist |

### 8.4 Bảng phân loại đỏ

| Đỏ | Lần này | Phân loại | Lý do |
|---|---|---|---|
| `cmd/server` `TestRouteTableMatchesGolden` | Đỏ, lặp lại | Không thuộc durable | Golden lệch do `RequireApprovedUser` của main (`c5d6e647aa`, vào durable qua `e612a8ac71`) thêm một middleware vào các nhóm route user. Golden trên durable cũ hơn merge đó. Không sửa; cần cập nhật golden bằng `-update-route-table` trong lượt riêng |
| `cmd/server` `TestLocalAttachmentAPIStillRequiresMembership/non-member` | Đỏ, lặp lại | Không thuộc durable | Người ngoài không có dòng trong `users`, nên cổng approval trả 401 thay vì 404. Cùng nguồn với dòng trên |
| `cmd/server` `TestSweepDispatchedStaleTask`, `TestRuntimeReconnectRetryHasBoundedTerminalPath`, `TestAutopilotWebhookTokenIsNotBroadcastToTheWorkspace` | Đỏ ở lần đầu, pass ở lần lặp lại | Không thuộc durable, flaky | Pass khi chạy riêng. Test đếm trên DB dùng chung và chịu tải |
| `handler` `TestWorkspaceDeletionManifestCoversPublicSchema` | Đỏ | Không thuộc durable | 21 bảng chưa phân loại đều của billing, managed agent và platform (`billing_order_payment_account`, `managed_agent*`, `platform_*`, ...). Mọi bảng durable đã có trong manifest |
| `handler` `TestCompanyDay` | Đỏ, lặp lại khi chạy riêng | Không thuộc durable | Digest budget không liệt kê scope sau khi chi vượt hạn mức. Chưa đối chiếu với main |
| `handler` 7 test (`TestPendingQueueHeadMatchesClaimForEqualCreatedAt`, ba test `TestClaimTask_*`/`TestClaimTaskByRuntime_ChatProjectContext`, `TestCreateComment_ThreadReplyDoesNotEscalateToAssignee`, `TestIssueBlockerBacklogPromotionIsConsumedOnce`) | Đỏ trong lượt đầy đủ, pass khi chạy riêng | Không thuộc durable, flaky | Trong lượt đầy đủ không thấy nguồn rõ ràng; có thể là trạng thái DB dùng chung. Chưa xác định |
| `core` `image-sequence.performance` (2 test) | Đỏ | Không thuộc durable | Test hiệu năng, timeout 10–14 s khi máy tải |
| `core` `catalog/marketing-domain`, `squads/sdlc-harness-eval`, `squads/sdlc-skills` | Đỏ | Không thuộc durable | Catalog và squad, không liên quan durable |
| `desktop` `daemon-manager-quit`, `voice/history-store`, `desktop-layout.workspace-gate`, `native-context-menu` | Đỏ | Không thuộc durable | CLI/daemon, voice, chrome desktop, menu |
| `docs` và `web` (lượt 1) | Pass | — | Đỏ lượt 1 do timeout khi máy tải |

Đỏ không thuộc durable không được sửa trong lượt này, theo yêu cầu.

### 8.5 Playwright `e2e/durable`

- Môi trường: API cô lập với `FF_DURABLE_OUTCOMES/EFFECTS/PRINCIPAL/SEATS/OPEN=true`, `MULTICA_TEST_ROUTES=1`, `MULTICA_DEV_VERIFICATION_CODE`, fake Composio cục bộ. Frontend là bản production build, trỏ vào API này. `next dev` mất 6–10 phút cho mỗi trang khi máy tải.
- Lần chạy đầy đủ có CORS fix: 15 pass (14 test `effects`, 1 test `outcomes`), 1 đỏ (`shadow`).
- `shadow` đã đỏ hoặc pass theo tải: pass một lần khi chạy riêng lúc tải thấp, đỏ ở ba lần khác. Log API có `durable shadow: sampling a claimed task failed ... timeout` và `batch claim: finalize task claim failed ... timeout` (3–8 s). Đây là DB chậm, và chưa biết có phải tranh chấp khóa với job `durable_shadow_reconcile` hay không. Chưa kết luận; cần chạy lại khi máy rảnh và xem khóa trên DB.

### 8.6 Việc còn lại để F1 đạt

1. Ổn định `shadow`: xác định nguyên nhân timeout trong claim và sampling (tranh chấp khóa hay chỉ DB chậm). Nếu có tranh chấp khóa, sửa theo thứ tự khóa trong AGENTS.md.
2. Cập nhật golden route và xử lý `non-member` của `TestLocalAttachmentAPIStillRequiresMembership` (đều không thuộc durable, nhưng chặn `cmd/server` xanh).
3. Phân loại 21 bảng trong manifest xóa workspace (không thuộc durable).
4. Chạy lại `internal/handler` đầy đủ khi máy rảnh, và `make check` nguyên khối.
5. Chạy `/security-review` lại trên phạm vi durable sau khi các sửa trên xong.

## 9. Kết quả F1 lần 3 (2026-12-09, nhánh `durable-platform`)

**F1 chưa đạt.** Hai đỏ không thuộc durable trong mục 8 đã được sửa. Đỏ durable `shadow` vẫn còn, với nguyên nhân đã xác định (mục 9.3) nhưng chưa sửa vì cách sửa đổi thời điểm phản hồi của claim.

### 9.1 Commit trong lượt này

| Commit | Nội dung |
|---|---|
| `f871a1fcbe` | `test(router)`: làm mới golden bảng route cho cổng duyệt đăng ký (`RequireApprovedUser`). Chỉ số middleware của route người dùng tăng 1; không route nào thêm hoặc bớt |
| `b9f043b049` | `test(attachments)`: tạo người ngoài thành một dòng user đã duyệt, để test kiểm tra đúng 404 thay vì 401 |

Golden được sinh lại với cờ mặc định của sản phẩm. Lần sinh đầu lẫn các cờ `FF_DURABLE_*` và `MULTICA_TEST_ROUTES` nên có thêm hai route test; đã loại bỏ trước khi commit.

### 9.2 Kiểm tra lại

| Hạng mục | Kết quả |
|---|---|
| `cmd/server`: `TestRouteTableMatchesGolden`, `TestLocalAttachmentAPIStillRequiresMembership`, `TestRouterCORSContract` | Pass |
| `handler`: các test đỏ của mục 8.4 chạy riêng (`-p 1`) | `TestRequeueUndeliveredBatchClaims_*` pass; `TestPendingQueueHeadMatches…`, `TestClaimTask_*`, `TestCreateComment_ThreadReplyDoesNotEscalateToAssignee` pass; còn đỏ: `TestCompanyDay/5`, `TestClaimTasksByRuntime_PartialSuccessFitsClientDeadlines/ws/recovery_0s`, `TestClaimTasksByRuntime_ResponsePrecedesRecoveryNotifications` (http, ws) |
| `e2e/durable/shadow.spec.ts` (spec 17.2 (3)), 2 lần, tải máy 36–51 | Đỏ cả 2 lần |

### 9.3 Đỏ durable: `shadow`

- Lần 1: claim của seat trả về không có task (`primary` undefined). Log API có `batch claim: undelivered claim recovery failed … timeout: context deadline exceeded` và `webhook worker … failed to receive message: timeout`. Đây là DB không phản hồi kịp trong lúc máy quá tải.
- Lần 2: claim thành công, nhưng `shadow_pair` không được tạo. Log API có: `durable shadow: sampling a claimed task failed … error="commit: timeout: context deadline exceeded"`.
- Nguyên nhân (đã đọc mã, chưa đo được trên máy rảnh): `ShadowPrimaryClaimed` chạy **đồng bộ** trong request claim (`daemon.go`, hai nơi gọi), dùng `r.Context()` của request đó. Transaction lấy mẫu chạy trước khi claim trả về, nên nếu commit vượt hạn của request thì mẫu mất hẳn: lỗi chỉ được ghi log, không có thử lại, và pair không bao giờ được tạo. Test giả định pair có ngay sau claim nên đỏ.
- Vì sao chưa sửa: có hai hướng. (a) Chạy lấy mẫu sau khi trả response, bằng context tách khỏi request và có hạn riêng. Hướng này đổi thứ tự với hoàn tất task (`OnTaskSettled`) và cần quyết định về thiết kế. (b) Giữ đồng bộ nhưng nới hạn. Hướng này làm claim chậm hơn trong lúc tải cao. Cả hai đều đổi hành vi durable (spec 9.4), nên chờ quyết định của người phụ trách spec.
- Ngoài ra, `pair` mất vĩnh viễn khi commit lỗi. Đây là một lỗ hổng thật của thiết kế "ghi log rồi bỏ" đối với mẫu shadow, độc lập với tải.

### 9.4 Đỏ không thuộc durable (không sửa)

- `TestCompanyDay/5`: đỏ cả khi chạy riêng và lúc tải thấp. Đoạn `internal/service/digest_budget.go` và test giống hệt `origin/main`, nên không phải do durable. Giả thuyết chưa kiểm chứng: cửa sổ kỳ của budget được tính từ `created_at` thật của task, còn digest dùng đồng hồ giả của test, nên chi tiêu không rơi vào kỳ được đọc.
- Hai test `TestClaimTasksByRuntime_*` (batch claim) đỏ do DB timeout dưới tải (`requeue … context deadline exceeded`). Chúng pass ở lần chạy khác. Đường claim batch dùng chung với nhiều tính năng; chưa xác định có phải durable hay không.

### 9.5 Việc còn lại để F1 đạt

1. Quyết định cách sửa mẫu shadow (mục 9.3). Sau quyết định, sửa và chạy lại `shadow.spec.ts` khi máy rảnh.
2. Chạy lại `e2e/durable` đầy đủ (16 test) trên stack cô lập, cần khi máy rảnh.
3. Phân loại 21 bảng trong manifest xoá workspace (không thuộc durable, cần người sở hữu manifest quyết định).
4. `TestCompanyDay/5`: kiểm chứng giả thuyết mục 9.4 và sửa test, nếu xác nhận.
5. Chạy `make check` nguyên khối khi máy rảnh. Lượt này không chạy được.
