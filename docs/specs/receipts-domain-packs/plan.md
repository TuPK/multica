# Biên nhận công việc và Gói ngành: kế hoạch triển khai

> **Cho agent thực thi:** BẮT BUỘC dùng superpowers:subagent-driven-development (khuyến nghị) hoặc superpowers:executing-plans để làm từng task. Bước dùng ô `- [ ]` để theo dõi.

**Mục tiêu:** mỗi việc xong có một biên nhận ký được; cổng flow theo ngành thành bằng chứng nghiệm thu; đo được người kiểm tin đến đâu; cá nhân và doanh nghiệp thấy đúng mức chi tiết.

**Kiến trúc:** biên nhận là mô hình đọc trên bảng có sẵn, không bảng mới. Một migration thêm hai cột. Mã mới ở file `*_fork.go`, `packages/core/durable/`, `packages/views/durable/`, sau cờ `durable_receipts`.

**Công nghệ:** Go (Chi, sqlc, pgx v5), PostgreSQL, TypeScript (TanStack Query, zod), React, Vitest, Playwright.

**Spec:** [spec.md](spec.md). Đọc spec trước; plan không nhắc lại lý do. Mã `N`, `H`, `§` là của spec này.

**Kế hoạch và spec cũ:** [durable-platform/plan.md](../durable-platform/plan.md), [durable-platform/spec.md](../durable-platform/spec.md) (mã `F`, `D`, `U`). Plan này **không** thay thế plan cũ. Plan cũ vẫn còn việc phải xong trước khi bật cờ: F1 (kiểm tra rộng, review, e2e) và F2 (bật thử, cần người dùng đồng ý). Task nào của plan cũ được dùng lại thì ghi ở mục "Nối với plan cũ".

## Ràng buộc chung

1. Làm trên checkout chính. Commit chỉ khi người dùng yêu cầu. Không mở PR vào `multica-ai/multica`; PR (nếu có) dùng `--repo TuPK/multica`.
2. Mỗi task một commit conventional nguyên tử, cây xanh với kiểm tra của task.
3. Không khoá ngoại, không cascade. Chỉ mục (nếu có) mỗi cái một file `CREATE INDEX CONCURRENTLY`, đăng ký trong `server/cmd/migrate/main.go`. Số migration: lớn nhất hiện tại + 1, đánh lại ngay trước khi đẩy; chạy `cd server && go test ./cmd/migrate ./internal/migrations`.
4. Sau mọi thay đổi SQL: `make sqlc`.
5. Test Go có DB: **không bao giờ dùng DB `multica`**. Dựng DSN từ `.env` trong chính lệnh, trỏ tới DB test riêng (`multica_engine_test`). Khẳng định trên dòng của fixture, không trên tổng.
6. Trước `vitest`, `tsc`, `go test` chạy ngoài turbo hoặc make: `pnpm catalog:build`.
7. Chuỗi hiển thị mới đủ 9 locale (`en`, `es`, `fr`, `ja`, `ko`, `ru`, `vi`, `zh-Hans`, `zh-Hant`); `packages/views/locales/parity.test.ts` xanh. Hiển thị là **Delegora**.
8. Tính năng sau cờ tắt: không viết vào `apps/docs/content/docs/` hay `README*.md`.
9. Mỗi hook vào file upstream: đúng một dòng gọi sang file fork, thêm vào hợp đồng sync trong cùng commit (`pnpm sync:contract`, `pnpm sync:coverage` xanh).
10. Mọi JSON giao diện dùng đi qua zod + `parseWithFallback`; mỗi endpoint mới có test phản hồi sai dạng.
11. Route mới: đăng ký trong `server/cmd/server/router_fork.go`, cập nhật golden bằng `go test ./cmd/server -run TestRouteTable -update-route-table`.
12. Cờ `durable_receipts` tắt: không đổi hành vi (trừ hai cột ở N10).
13. Không thêm bước nào chờ người (spec N15).
14. Báo đúng cái gì đã chạy và cái gì bỏ qua.

## Trọng tâm rà soát

| # | Trường hợp | Hành vi đúng | Test ở |
| --- | --- | --- | --- |
| 1 | Yêu cầu flow bị mở lại rồi `done` lần nữa | Tiêu chí cổng không nhân đôi; kết quả mới có lần kiểm của vòng mới nhất | R2.2 `TestGateEvidenceOnRedoneRequestReusesCriteria` |
| 2 | Issue thuộc dự án hạn chế | Người không có quyền không thấy biên nhận, không thấy trong Hôm nay | R1.2, R5.3 |
| 3 | Runtime không báo usage | Hiện "chưa báo cáo", không hiện 0 đồng | R1.1 `TestReceiptCostUnreported` |
| 4 | Workflow bị sửa hoặc xoá sau khi flow đã chạy | Không panic; giữ hành vi cũ (vẫn tạo kết quả) | R2.1 `TestFlowTaskKindMissingDefinition` |
| 5 | Client cũ lưu `settings` không có khoá fork | `ui_profile` và người kiểm không mất | R5.1 `TestUpdateWorkspaceKeepsForkSettings` |

## Nối với plan cũ

| Plan cũ | Dùng ở đây |
| --- | --- |
| A2 (kết quả, `enterDone`, `settleOne`) | R2.1, R2.2, R2.3 |
| A3 (tiêu chí, `PickVerifier`, `outcomeCriteria`) | R2.2, R4.1, R4.2 |
| A8 (giao diện Nghiệm thu) | R1.4, R3.2 |
| B2–B4 (effect, intent) | R1.1 |
| C1 (attention ledger) | R1.1, R5.3 |
| E3 (attestation) | P0.2, R1.3 |
| F1, F2 | Điều kiện bật cờ (spec §11 G3), không nằm trong plan này |

## Giai đoạn P0. Nền

### Task P0.1: Ghi nền

- [ ] Chạy `git log --oneline -1` và `git status --porcelain`. Nếu còn tệp chưa commit của phiên khác (lúc viết plan: 15 tệp thuộc effect, intent, prediction, attention, OCF, governance log, `pkg/redact`): đợi phiên đó commit, không sửa, không stash.
- [ ] Đọc lại bản đã commit của `server/internal/service/durable_effect_log_fork.go`, `durable_intent_fork.go`, `server/internal/connectedapps/effect_log_fork.go`, `server/pkg/db/queries/durable_attention.sql`, `server/pkg/redact/structured.go` (dùng nó cho mọi chuỗi `summary`, `target` trong biên nhận nếu đã commit); ghi mọi chỗ lệch với spec §4.2 vào đầu task R1.1.
- [ ] Chạy và lưu vào scratchpad: `pnpm catalog:build`, `pnpm typecheck`, `pnpm --filter @multica/core exec vitest run durable`, và `cd server && go test ./internal/service -run 'Durable|Outcome|Verification' -count=1` với DB test. Mục đỏ ở HEAD ghi là đỏ sẵn.

### Task P0.2: Cờ `durable_receipts`

**Files:**
- Modify: `server/internal/featureflags/keys_fork.go`, `server/internal/handler/durable_attestation_fork.go` (`attestationOff`), `packages/core/durable/flags.ts`
- Test: `server/internal/featureflags/keys_fork_test.go`, `server/internal/handler/durable_attestation_fork_test.go`, `packages/core/durable/flags.test.ts`

**Interfaces:**
- Produces: `featureflags.DurableReceipts = "durable_receipts"`, `func DurableReceiptsEnabled(ctx, flags *featureflag.Service) bool`; `DURABLE_FLAGS.receipts`.

- [ ] Test đỏ `TestDurableReceiptsDependsOnOutcomesAndEffects` (so `DurableDependencies()[DurableReceipts]`), `TestDurableReceiptsPublishedToFrontend`, `TestAttestationVerifyOpenWithReceiptsOnly` (200 khi chỉ `durable_receipts` bật, 404 khi cả hai tắt, kể cả `/.well-known/multica-attestation-keys.json`).
- [ ] Cài; `attestationOff` mở khi `DurableOpen || DurableReceipts`; chạy; xanh.
- [ ] Commit `feat(receipts): durable_receipts flag`.

### Task P0.3: Chặn nối lại đường Composio trực tiếp

**Files:**
- Test (mới): `server/cmd/server/overlay_wiring_fork_test.go`

- [ ] Viết `TestTaskOverlayBuilderIsTheGateway`: phân tích AST `router.go` và mọi file trong `server/cmd/server`; mọi phép gán vào `TaskService.Composio` phải có vế phải là `h.ConnectedApps`; ít nhất một phép gán. Bình luận tiếng Anh nêu lý do: overlay phải đi qua gateway để có effect, intent, log (H1, H2).
- [ ] Chạy: xanh ở HEAD. Tạm đổi vế phải sang `h.Composio` để thấy đỏ, rồi hoàn nguyên.
- [ ] Commit `test(receipts): keep task MCP overlay on the connected apps gateway`.

## Giai đoạn R2. Bằng chứng và chi phí (làm trước biên nhận)

### Task R2.1: Cổng flow không tạo kết quả riêng

**Files:**
- Create: `server/internal/service/flow_gate_fork.go`, `server/internal/service/flow_gate_fork_test.go`
- Modify: `server/internal/service/durable_outcome_store_fork.go` (`enterDone`, một lời gọi đầu hàm)

**Interfaces:**
- Consumes: `issueworkflow.Decode`, `Graph.Step`, `issueworkflow.TaskBaseKey`, `issueworkflow.State` (`workflow_id`).
- Produces:
  - `func FlowTaskKind(ctx context.Context, q *db.Queries, issue db.Issue) (kind string, ok bool, err error)` — `ok=false` khi issue không phải task của flow hoặc không đọc được định nghĩa.
  - `func (s *OutcomeService) skipsOutcome(ctx context.Context, q *db.Queries, r db.ListIssueTransitionsAfterCursorRow) (bool, error)`

- [ ] Test đỏ: `TestGateSubIssueHasNoOutcomeWhenReceiptsOn`, `TestWorkSubIssueKeepsOutcome`, `TestGateSubIssueKeepsOutcomeWhenReceiptsOff`, `TestFlowTaskKindMissingDefinition` (xoá workflow rồi chuyển `done`: có kết quả, không lỗi). Dùng `dbfx` và định nghĩa flow nhỏ có một bước `work` và một bước `gate`.
- [ ] Chạy: đỏ vì chưa có hàm.
- [ ] Cài `FlowTaskKind` (đọc `parent.flow` → `workflow_id` → `GetIssueWorkflow` → `Decode` → task có `Key == TaskBaseKey(issue.flow_task)` ở bước `issue.flow_step`); `skipsOutcome` trả true khi cờ bật và `kind == issueworkflow.KindGate`.
- [ ] Chạy: xanh. Commit `feat(receipts): flow gate sub-issues keep no outcome of their own`.

### Task R2.2: Cổng thành lần kiểm của yêu cầu

**Files:**
- Modify: `server/internal/service/flow_gate_fork.go`, `server/internal/service/durable_outcome_store_fork.go` (`enterDone`, một lời gọi sau `CreateWorkOutcome`)
- Create: `server/pkg/db/queries/durable_receipt.sql` (`SetWorkOutcomeSampled`: `UPDATE ... SET sampled = true WHERE id = ... AND settled_at IS NULL`)
- Test: `flow_gate_fork_test.go`

**Interfaces:**
- Produces:
  - `type GateVerdict struct { Step, TaskKey, Title string; Round int; IssueID, AgentID pgtype.UUID; Result string }` (`Result` là `pass`, `fail`, `unable`)
  - `func LatestGateVerdicts(ctx context.Context, q *db.Queries, request db.Issue) ([]GateVerdict, error)` — bỏ cổng bị huỷ.
  - `func (s *OutcomeService) applyGateEvidence(ctx context.Context, q *db.Queries, o db.WorkOutcome, request db.Issue) (written int, err error)`

- [ ] Test đỏ (spec §5.4): `TestGateEvidencePassesRequestWithoutVerificationTask` (ba cổng `approved`: ba tiêu chí `source=flow`, ba lần kiểm `pass` loại `agent`, `ScheduleChecks` không enqueue task nào, `Settle` ra `pass`); `TestGateEvidenceTakesLatestRound`; `TestRejectedGateSettlesFail` (`severity=medium`, `fail_cause=criteria`); `TestBlockedGateIsUnable`; `TestCancelledGateSkipped`; `TestGateByDoerSkipped`; `TestGateEvidenceOnRedoneRequestReusesCriteria`; `TestGateEvidenceIdempotentOnReplay`; `TestGateEvidenceStopsAtCriterionLimit`; `TestNoGateEvidenceWhenReceiptsOff`.
- [ ] Cài theo spec §5.2: `insertCriterion(..., GovernanceActor{Type: GovernanceActorSystem}, "flow", ...)`, `InsertOutcomeVerification` với `verificationParams` (`verifier_type="agent"`, `task_id` là task đã hoàn tất gần nhất của sub-issue cổng), rồi `SetWorkOutcomeSampled`. `ErrCriterionLimit` thì ghi `slog.Warn("durable_gate_evidence_limit", ...)` và dừng, không trả lỗi (một issue không được làm kẹt con trỏ).
- [ ] `make sqlc`; chạy; xanh. Commit `feat(receipts): flow gate verdicts become outcome checks`.

### Task R2.3: Ghi chi phí lúc chốt

**Files:**
- Create: `server/internal/service/receipt_cost_fork.go`, `receipt_cost_fork_test.go`
- Modify: `durable_receipt.sql` (`ListIssueTaskIDs(issue_ids)`, `ListCheckTaskIDs(workspace_id, outcome_id)`, `ListAnyCheckTaskIDs(workspace_id, task_ids)`, `SetWorkOutcomeCost` với `settled_at IS NULL`), `durable_outcome_store_fork.go` (`settleOne`, một lời gọi trước `SettleWorkOutcome`)

**Interfaces:**
- Consumes: `TaskCostMicros(ctx, q, taskID)`.
- Produces: `func outcomeCost(ctx context.Context, q *db.Queries, o db.WorkOutcome) (run, verification int64, err error)`

- [ ] Test đỏ `TestSettleWritesRunAndVerificationCost` (hai task làm, một task kiểm có `task_usage`: hai cột bằng tổng `TaskCostMicros` tương ứng); `TestSettleLeavesCostZeroWhenReceiptsOff`; `TestCostNotRewrittenAfterSettle`.
- [ ] Cài; `make sqlc`; chạy; xanh. Commit `feat(receipts): record outcome run and verification cost`.

## Giai đoạn R1. Biên nhận

### Task R1.1: Dựng biên nhận

**Files:**
- Create: `server/internal/service/receipt_fork.go`, `receipt_fork_test.go`
- Modify: `durable_receipt.sql` (truy vấn đọc theo danh sách issue/task: effect, intent, proposal, attention, task, usage, tên actor)

**Interfaces:**
- Consumes: `outcomeCost`, `LatestGateVerdicts`, `TaskCostMicros`.
- Produces:
  - Kiểu `Receipt` và các kiểu con đúng như spec §4.2.
  - `type ReceiptService struct { Queries *db.Queries; Flags *featureflag.Service; Now func() time.Time }`
  - `func (s *ReceiptService) Build(ctx context.Context, issue db.Issue) (Receipt, error)`; `ErrReceiptNotFound = errors.New("receipt_not_found")`.

- [ ] Test đỏ: `TestReceiptNotFoundWithoutOutcome`; `TestReceiptProvisionalThenFinal`; `TestReceiptFlowRequestIncludesSubIssues` (performer, effect, cost của sub-issue; cost cổng vào `verification_micros`); `TestReceiptWaitingCheckAndOpenJury`; `TestReceiptCostUnreported` (`reported=false`); `TestReceiptDecisionsAndAttention`; `TestReceiptEffectsCappedAt200` (`truncated=true`); `TestReceiptTaskCapAt500` (`truncated=true`); `TestReceiptNeverCarriesCallOrProfile` (cài chuỗi đánh dấu vào `effect_intent.call`, `preview`, trait của principal; JSON không chứa chuỗi nào); `TestReceiptQueryBudget` (≤ 12 SELECT, theo mẫu `TestGateReadBudget`).
- [ ] Cài theo spec §4.1, §4.2; sub-issue chỉ lấy loại `flow_task` cùng `project_id` với yêu cầu.
- [ ] `make sqlc`; chạy; xanh. Commit `feat(receipts): compose work receipts`.

### Task R1.2: API và CLI

**Files:**
- Create: `server/internal/handler/receipt_fork.go`, `receipt_fork_test.go`, `server/cmd/multica/cmd_receipt_fork.go`, `cmd_receipt_fork_test.go`
- Modify: `router_fork.go`, `testdata/route_table.golden`

**Interfaces:**
- Consumes: `ReceiptService.Build`, `h.loadIssueForUser`.
- Produces: `GET /api/issues/{id}/receipt` → `Receipt`; lỗi `{"code":"receipt_not_found"}` 404.

- [ ] Test đỏ handler: 404 khi cờ tắt; 404 `receipt_not_found`; 200 cho thành viên; agent trong workspace đọc được như route outcome; khách của dự án hạn chế nhận đúng mã như `GET /api/issues/{id}`; thành viên workspace khác nhận 404.
- [ ] Test CLI: `multica issue receipt <key> --json` gọi đúng path, in JSON; exit khác 0 khi 4xx.
- [ ] Cài; cập nhật golden; chạy; xanh. Commit `feat(receipts): receipt API and CLI`.

### Task R1.3: Biên nhận đã ký

**Files:**
- Modify: `receipt_fork.go` (service và handler), `durable_attestation_fork.go` (thêm `Format string \`json:"format"\`` vào `VerifyAttestationResponse`), `router_fork.go`, golden, `cmd_receipt_fork.go` (`--signed`)

**Interfaces:**
- Consumes: `service.Sign`, `service.KeyID`, `h.attestationService()` (`Key`, `Host`).
- Produces: `func (s *ReceiptService) Signed(ctx context.Context, issue db.Issue, key ed25519.PrivateKey, host string) ([]byte, error)`; `ErrReceiptNotFinal = errors.New("receipt_not_final")`; `GET /api/issues/{id}/receipt/signed`.

- [ ] Test đỏ: `TestSignedReceiptVerifies` (xác minh bằng `service.Verify`, endpoint trả `valid=true, format="delegora-receipt/1"`); `TestTamperedReceiptFails`; `TestSignedReceiptRequiresFinal` (409); `TestSignedReceiptWithoutKey` (503 `attestation_disabled`); `TestSignedReceiptAgentRefused`, `TestSignedReceiptMemberRoleRefused` (403); phản hồi verify cho attestation có `format` đúng của attestation.
- [ ] Cài (route trong nhóm `RequireHumanActor` + owner/admin, như `/api/attestations/issue`); chạy; xanh. Commit `feat(receipts): signed receipts verify with the attestation keys`.

### Task R1.4: Core và khối giao diện

**Files:**
- Create: `packages/core/durable/receipts/{index,schemas,queries}.ts`, `schemas.test.ts`, `packages/views/durable/receipts/receipt-panel.tsx`, `receipt-panel.test.tsx`, `use-receipts-enabled.ts`
- Modify: `packages/views/issues/components/issue-detail.tsx` (một dòng cạnh `IssueAcceptancePanel`), 9 locale, hợp đồng sync

**Interfaces:**
- Produces: `receiptSchema`, `type Receipt`, `issueReceiptOptions(wsId: string, issueId: string)` (key có `wsId`), `<IssueReceiptPanel wsId issueId />`.

- [ ] Test đỏ schema: phản hồi sai dạng rơi về `null`; enum lạ của `state`, `result`, `diversity` có mặc định.
- [ ] Test đỏ panel: ẩn khi cờ tắt hoặc 404; dòng đầu hiện kết luận, "chưa báo cáo" khi `cost.reported=false`; nút tải bản ký chỉ với owner/admin và `final`; mở ra thấy kiểm, quyết định, hệ quả. Mock tại `@multica/core/api`.
- [ ] Cài; `pnpm --filter @multica/views exec vitest run durable/receipts locales/parity`; `pnpm typecheck`; xanh. Commit `feat(receipts): receipt panel on the issue`.

## Giai đoạn R3. Độ tin cậy người kiểm

### Task R3.1: Ghi model của người kiểm

**Files:**
- Create: `server/migrations/1143_outcome_verification_verifier_model.up.sql` và `.down.sql` (đánh số lại trước khi đẩy)
- Modify: `server/pkg/db/queries/durable_verification.sql` (`InsertOutcomeVerification` điền `verifier_provider`, `verifier_model` bằng subquery `agent` ⟕ `agent_runtime` theo `verifier_id`), `receipt_fork.go` (`diversity` theo spec §6.2)
- Test: `durable_verification_fork_test.go`, `receipt_fork_test.go`

- [ ] Test đỏ `TestVerificationRecordsVerifierModel`; `TestVerifierModelUnchangedAfterModelSwap`; `TestMemberCheckHasEmptyModel`; bảng `TestDiversity` đủ sáu giá trị spec §6.2.
- [ ] Viết migration `ADD COLUMN IF NOT EXISTS` (down `DROP COLUMN IF EXISTS`); `make sqlc`; `go test ./cmd/migrate ./internal/migrations`; chạy; xanh. Commit `feat(receipts): record the verifier model on each check`.

### Task R3.2: Chỉ số người kiểm

**Files:**
- Create: `server/internal/service/verifier_quality_fork.go`, `_test.go`, `packages/core/durable/receipts/verifier-quality.ts`, `packages/views/durable/outcomes/verifier-quality-section.tsx`, `.test.tsx`
- Modify: `durable_receipt.sql` (`ListVerifierQuality(workspace_id, since)`), `handler/receipt_fork.go`, `router_fork.go`, golden, `governance-outcomes-tab.tsx` (thêm section khi cờ bật), 9 locale

**Interfaces:**
- Consumes: `WilsonLower(pass, partial, fail int)`.
- Produces: `type VerifierQuality struct { AgentID, Name string; Checked, Overturned int; Rate, Lower, Upper float64; Enough bool }`; `func VerifierQualityFor(ctx, q, ws pgtype.UUID, since time.Time) ([]VerifierQuality, error)`; `GET /api/outcomes/verifier-quality?window_days=90` (1–365, mặc định 90).

- [ ] Test đỏ (spec §6.4): 25 kết quả, 2 lật → `checked=25, overturned=2, enough=true`; người cho `fail` không tính; kết quả bị thay vẫn tính; override của người thành `fail` tính là lật; 5 kết quả → `enough=false`; `Upper = 1 - WilsonLower(overturned, 0, checked-overturned)`; `window_days` ngoài khoảng → 400.
- [ ] Test đỏ view: không đủ mẫu hiện "chưa đủ dữ liệu", không hiện phần trăm; luôn có câu "đây là mức tối thiểu".
- [ ] Cài; chạy; xanh. Commit `feat(receipts): observed verifier false-pass rate`.

### Task R3.3: Bộ đánh giá tổng hợp

**Files:**
- Create: `server/internal/service/verifier_eval_fork.go`, `_test.go`, `server/internal/service/testdata/verifier_eval/*.json` (≥ 20 ca), `server/internal/service/verifier_eval_integration_fork_test.go` (`//go:build agentintegration`)

**Interfaces:**
- Produces: `type VerifierEvalCase struct { ID, Criterion, Rubric, Deliverable, Expected, Defect string }`; `type VerifierEvalScore struct { N int; Accuracy, PassPrecision, DefectRecall, UnableRate float64 }`; `func ScoreVerifierEval(cases []VerifierEvalCase, got map[string]string) VerifierEvalScore`.

- [ ] Test đỏ `TestScoreVerifierEvalKnownResults`; `TestEvalFixturesValid` (≥ 20 ca, đủ `none`, `obvious`, `subtle`, `missing`, `expected` hợp lệ).
- [ ] Cài hàm chấm và fixture.
- [ ] Viết bài chạy thật theo mẫu `server/pkg/agent/hermes_integration_test.go`: bỏ qua trừ khi `MULTICA_RUN_REAL_AGENT_SMOKE=1`, kiểm trước khi tìm executable. **Không chạy** khi chưa được người dùng cho phép (spec G4).
- [ ] `go test ./internal/service -run VerifierEval -count=1`; xanh. Commit `test(receipts): verifier evaluation fixtures and scorer`.

## Giai đoạn R4. Gói ngành

### Task R4.1: Trường `apps` và ba gói đầu

**Files:**
- Modify: `scripts/catalog/lib/validate.mjs`, `build.mjs`, `build-squads.mjs` (`squadAppsById(entries)`), `server/internal/catalog/catalog.go` (`SquadAppsJSON()`), `catalog/squads/{kv_accounting,kv_marketing,research_lab,sdlc_maintenance,sdlc_greenfield}/template.json` (tăng `version`), tệp lock catalog nếu `pnpm catalog:check` yêu cầu
- Test: `scripts/catalog/catalog.test.mjs`, `server/internal/service/durable_squad_criteria_fork_test.go`

- [ ] Test đỏ node: `apps` sai slug, trùng, rỗng, quá 20 → lỗi; hợp lệ → `squad-apps.json` đúng.
- [ ] Test đỏ Go `TestSdlcSquadsDeclareTestCriterion` (đọc `catalog.SquadOutcomeCriteriaJSON()`; `sdlc_maintenance` và `sdlc_greenfield` có một `agent_judgment` vai `qa` với rubric spec §7.2).
- [ ] Sửa catalog đúng bảng spec §7.2; `pnpm catalog:build && pnpm catalog:check && pnpm test:scripts`; chạy test Go; xanh. Commit `feat(catalog): connected apps and test criteria for the first domain packs`.

### Task R4.2: Readiness

**Files:**
- Create: `server/internal/service/squad_readiness_fork.go`, `_test.go`, `server/internal/handler/squad_readiness_fork.go`, `_test.go`, `packages/core/durable/packs/{schemas,queries}.ts`, `packages/views/durable/packs/readiness-card.tsx`, `.test.tsx`
- Modify: `router_fork.go`, golden, `packages/views/squads/components/squad-detail-page.tsx` (một dòng), 9 locale, hợp đồng sync

**Interfaces:**
- Consumes: `catalog.SquadAppsJSON()`, `VerificationService.PickVerifier`, kết nối ứng dụng đã có của `connectedapps`.
- Produces: `GET /api/squads/{id}/readiness` đúng JSON spec §7.3.

- [ ] Test đỏ (spec §7.4): app chưa kết nối → `not_connected`; slug ngoài danh mục → `unavailable`; runtime offline → `runtime_online=false`; workspace một agent → `checker.available=false`; `has_gates=true` với squad có workflow đang dùng chứa task cổng, `false` khi squad không có workflow; squad không template → 404 `readiness_unavailable`; squad của workspace khác → 404.
- [ ] Test đỏ card: mỗi mục thiếu có liên kết đúng màn; phản hồi sai dạng không làm vỡ trang squad.
- [ ] Cài; chạy; xanh. Commit `feat(receipts): squad readiness for domain packs`.

## Giai đoạn R5. Hiển thị theo nhóm khách

### Task R5.1: `ui_profile`

**Files:**
- Create: `server/internal/handler/ui_profile_fork.go`, `_test.go`
- Modify: `durable_receipt.sql` (`SetWorkspaceForkSettings` dùng `jsonb_set`, chỉ khoá được gửi), `router_fork.go`, golden, `server/internal/handler/workspace.go` (một dòng trong `UpdateWorkspace`: `h.preserveForkSettings(r.Context(), idUUID, incoming)`), hợp đồng sync

**Interfaces:**
- Produces: `GET|PUT /api/workspaces/{id}/ui-profile`; `func (h *Handler) preserveForkSettings(ctx context.Context, ws pgtype.UUID, incoming map[string]any)`; khoá `ui_profile`, `outcome_verifier_agent_id`.

- [ ] Test đỏ: `TestPutUIProfileKeepsOtherSettings` (`settle_days` còn); `TestPutUIProfileRejectsUnknownValue` (400); `TestPutVerifierAgentOtherWorkspaceRejected`; `TestPutUIProfileMemberForbidden`; `TestUpdateWorkspaceKeepsForkSettings`; `TestUpdateWorkspaceUnchangedWhenReceiptsOff` (không giữ khoá khi cờ tắt); cờ tắt → endpoint 404.
- [ ] Cài; `make sqlc`; chạy; xanh. Commit `feat(receipts): workspace ui profile`.

### Task R5.2: Rail, tab Governance, chọn hồ sơ

**Files:**
- Create: `packages/core/durable/profile/{schemas,queries,mutations}.ts`, `packages/views/durable/profile/{use-profile-rail.ts,ui-profile-section.tsx,ui-profile-card.tsx}` kèm test
- Modify: `packages/views/layout/app-rail.tsx` (một dòng lọc thứ tự đã tính), `packages/views/durable/reach/governance-reach-tab.tsx` (`useReachGovernanceTab`), `packages/views/settings/components/workspace-tab.tsx` (một dòng), `packages/views/onboarding/steps/step-workspace.tsx` (một dòng), 9 locale, hợp đồng sync

**Interfaces:**
- Produces: `useProfileRailOrder(order: RailSpaceId[]): RailSpaceId[]`; `uiProfileOptions(wsId)`; `<UiProfileSection />`; `<UiProfileCard />`.

- [ ] Test đỏ: `personal` ẩn `company`, `workflow`, `hub`, `autopilots` và giữ thứ tự đã lưu của phần còn lại; `""`, `enterprise`, cờ tắt trả nguyên mảng; `team` và `personal` ẩn tab `reach`; `personal` vẫn giữ `effects`, `outcomes`, `principal`; `""` và `enterprise` giữ `reach` khi cờ `durable_open` bật; thẻ onboarding bỏ qua được và không chặn tạo workspace; đổi hồ sơ không đổi `RailSpace` đã lưu của người dùng.
- [ ] Cài; chạy vitest `layout durable/profile onboarding settings` và `locales/parity`; xanh. Commit `feat(receipts): profile based default navigation`.

### Task R5.3: API Hôm nay

**Files:**
- Create: `server/internal/service/today_fork.go`, `_test.go`, `server/internal/handler/today_fork.go`, `_test.go`
- Modify: `durable_receipt.sql`, `router_fork.go`, golden

**Interfaces:**
- Consumes: `PickVerifier`, attention budget của C1, lọc quyền dự án đã có cho danh sách issue.
- Produces: `GET /api/today` đúng JSON spec §8.3; `func BuildToday(ctx, ...) (Today, error)`.

- [ ] Test đỏ: đếm `proposals_pending`, `intents_pending`, `manual_checks_waiting`; `receipts` chỉ 24 giờ qua, ≤ 20, `state` đúng; issue dự án hạn chế không xuất hiện với người không quyền; `checker_missing=true` khi workspace một agent; không gọi LLM (service không nhận client LLM); ≤ 6 SELECT; cờ tắt → 404.
- [ ] Cài; chạy; xanh. Commit `feat(receipts): today digest API`.

### Task R5.4: Màn Hôm nay

**Files:**
- Create: `packages/core/durable/today/{schemas,queries}.ts`, `packages/views/durable/today/{today-page.tsx,today-rail-link.tsx}` kèm test, `apps/web/app/[workspaceSlug]/(dashboard)/today/page.tsx`
- Modify: `apps/desktop/src/renderer/src/routes.tsx` (một dòng), `packages/core/paths/paths.ts` (một dòng `today`), `packages/views/layout/app-rail.tsx` (một dòng `TodayRailLink`), 9 locale, hợp đồng sync

- [ ] Test đỏ: mỗi số dẫn tới màn quyết định sẵn có; danh sách biên nhận mở issue; `checker_missing` hiện nút mở form tạo agent với tên `Checker`, tạo xong PUT `outcome_verifier_agent_id`; người đóng form giữa chừng không PUT; liên kết rail chỉ hiện khi `personal`; phản hồi sai dạng hiện trạng thái rỗng.
- [ ] Cài; `pnpm typecheck`; vitest; xanh. Commit `feat(receipts): today page`.

## Giai đoạn V. Nghiệm thu

### Task V1: E2E và kiểm tra rộng

**Files:**
- Create: `e2e/durable/receipts.spec.ts`, `docs/specs/receipts-domain-packs/rollout.md`

- [ ] Viết kịch bản spec §13 bằng `TestApiClient` và route test sẵn có (`MULTICA_TEST_ROUTES=1`), runtime giả; dữ liệu giả ghi nhãn giả định trong test.
- [ ] Chạy trên backend và frontend cô lập dùng DB test, không dùng stack dev (DB `multica`).
- [ ] Chạy `make check`, `pnpm sync:contract`, `pnpm sync:coverage`, `pnpm test:scripts`.
- [ ] `/security-review` cho diff của plan này (route mới, chữ ký, quyền dự án); sửa trong commit riêng.
- [ ] Ghi `rollout.md`: cái gì chạy, kết quả, cái gì chưa. Không bật cờ trên máy chủ nào (spec G3).
- [ ] Commit `test(receipts): end to end receipt scenario`.

## Thứ tự và chia việc

```
P0.1 → P0.2 → P0.3
            ├─ R2.1 → R2.2 → R2.3 → R1.1 → R1.2 → R1.3 → R1.4
            │                         └─ R3.1 → R3.2        R3.3 (độc lập)
            ├─ R4.1 → R4.2
            └─ R5.1 → R5.2 → R5.3 → R5.4
V1 sau cùng
```

Song song được (không chạm cùng file): nhánh R2/R1, nhánh R4, và R3.3. R5 chạm `router_fork.go`, golden, locale cùng R1/R4: làm tuần tự các commit chạm ba chỗ đó, hoặc một người giữ chúng.
