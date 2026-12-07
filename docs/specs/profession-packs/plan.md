# Gói nghề: kế hoạch triển khai

> **Cho agent thực thi:** BẮT BUỘC dùng superpowers:subagent-driven-development (khuyến nghị) hoặc superpowers:executing-plans để làm từng task. Bước dùng ô `- [ ]` để theo dõi.

**Mục tiêu:** sổ quy định chuẩn phục vụ theo ngày; workspace biết khi sổ đổi và đánh dấu việc bị ảnh hưởng; việc của squad có `signoff` chỉ hoàn tất bởi người có hồ sơ hành nghề; người dùng thấy việc đã qua những lượt soát nào và có phiếu bàn giao; gói `kv_household_tax` dùng các cơ chế đó.

**Kiến trúc:** loại catalog mới `regulation` nhúng vào máy chủ. Hai bảng mới: `workspace_regulation`, `member_credential`. Kiểm tra chữ ký gắn vào đường ghi issue dùng chung bằng một dòng hook. Phiếu bàn giao là mô hình đọc. Phần dùng lớp durable để giai đoạn cuối.

**Công nghệ:** Node (scripts/catalog), Go (Chi, sqlc, pgx v5), PostgreSQL, TypeScript (TanStack Query, zod), React, Vitest, Playwright.

**Spec:** [spec.md](spec.md) (mã `H`, `P`, `§`, cổng `L1`–`L5`). Thay thế bộ `docs/specs/receipts-domain-packs/` (commit `2f06cfcab6`). Plan durable: [durable-platform/plan.md](../durable-platform/plan.md).

## Ràng buộc chung

1. Làm trên `main` của checkout chính. Commit chỉ khi người dùng yêu cầu.
2. Mỗi task một commit conventional nguyên tử, cây xanh với kiểm tra của task.
3. Không khoá ngoại. Mỗi chỉ mục là một migration `CREATE [UNIQUE] INDEX CONCURRENTLY` riêng, đăng ký trong `server/cmd/migrate/main.go`. Số migration: lớn nhất hiện tại + 1 (lúc viết: 1196), đánh lại ngay trước khi đẩy; chạy `cd server && go test ./cmd/migrate ./internal/migrations`.
4. Sau mọi thay đổi SQL: `make sqlc`.
5. Test Go có DB dùng DB test riêng, DSN dựng từ `.env` trong chính lệnh; không dùng DB chính của stack dev. Khẳng định trên dòng của fixture, không trên tổng.
6. Trước `vitest`, `tsc`, `go test` ngoài turbo hoặc make: `pnpm catalog:build`. Sau mọi thay đổi `catalog/`: `pnpm catalog:check`, `pnpm test:scripts`.
7. Chuỗi và mục catalog mới đủ các locale trong `SUPPORTED_LOCALES`; `packages/views/locales/parity.test.ts` xanh.
8. Mã Go mới ở `*_fork.go`; TypeScript mới ở `*.fork.ts` hoặc thư mục mới của fork. File upstream chỉ nhận hook một dòng; đăng ký `pnpm sync:register`; `pnpm sync:register --check` sạch.
9. JSON giao diện qua zod + `parseWithFallback`; endpoint mới có test phản hồi sai dạng. Route ở `server/cmd/server/router_fork.go`; golden: `go test ./cmd/server -run TestRouteTable -update-route-table`.
10. Không viết tài liệu công khai khi cờ tắt. Commit, comment, fixture theo "Public Repository Writing" của AGENTS.md.
11. **Không có giá trị pháp lý thật trong code hay test** (P11). Test dùng sổ giả mã `TST-xxx`.
12. Không thêm bước chờ người ngoài P7 và merge vào kho mã.
13. Báo đúng cái gì đã chạy và cái gì bỏ qua.

## Trọng tâm rà soát

| # | Trường hợp | Hành vi đúng | Test ở |
| --- | --- | --- | --- |
| 1 | Workspace bỏ lỡ một phiên bản sổ (A → C) | Mọi dòng có `changed_in` > A đều được xét | T4 `TestRegulationJobSkipsAVersion` |
| 2 | Cập nhật hàng loạt chuyển việc sang `done` | Qua cùng kiểm tra chữ ký | T6 `TestBatchDoneRequiresSignoff` |
| 3 | Hồ sơ hết hạn hoặc bị thu hồi sau khi xác nhận | Không ký được | T6 `TestExpiredCredentialRefused` |
| 4 | Mã dòng là tiền tố của mã khác (`TST-012`, `TST-0123`) | Chỉ khớp đúng mã | T2 `TestMatchRowCodeWholeCode`, T4, H1 |
| 5 | Cổng bị từ chối rồi đạt ở vòng sau | Chỉ vòng mới nhất được hiện và được tính | S1, H1, D2 |

## Giai đoạn 0. Nền

### Task P0: Nền, cờ, chặn quay lui overlay

**Files:**
- Create: `server/internal/featureflags/keys_profession_fork.go`, `keys_profession_fork_test.go`, `server/cmd/server/overlay_wiring_fork_test.go`
- Modify: `server/internal/featureflags/keys.go` (một dòng thêm `professionFrontendFlags...` vào danh sách cờ gửi frontend), `packages/core/feature-flags/keys.ts` (`PROFESSION_PACKS_FLAG = "profession_packs"` theo mẫu `SIMPLE_MODE_FLAG`)

**Interfaces:**
- Produces: `featureflags.ProfessionPacks = "profession_packs"`, `func ProfessionPacksEnabled(ctx, flags *featureflag.Service) bool`.

- [ ] Ghi nền: `git status --porcelain`; `pnpm catalog:build && pnpm catalog:check && pnpm test:scripts`; `pnpm typecheck`; lưu vào scratchpad; mục đỏ sẵn ghi là đỏ sẵn.
- [ ] Test đỏ `TestProfessionPacksOffByDefault`, `TestProfessionPacksPublishedToFrontend`.
- [ ] Viết `TestTaskOverlayBuilderIsTheGateway`: phân tích AST các file `server/cmd/server`; mọi phép gán vào `TaskService.Composio` có vế phải `h.ConnectedApps`; có ít nhất một phép gán (H17). Tạm đổi vế phải để thấy đỏ rồi hoàn nguyên.
- [ ] Cài; chạy; xanh. Commit `feat(packs): profession_packs flag and overlay wiring guard`.

## Giai đoạn 1. Thấy được kiểm (chỉ frontend)

### Task S1: Dòng "Đã được soát"

**Files:**
- Create: `packages/core/simple/gate-summary.ts`, `gate-summary.test.ts`, `packages/views/simple/gate-checks.tsx`, `gate-checks.test.tsx`
- Modify: `packages/core/simple/index.ts` (export), `packages/views/simple/task-detail-page.tsx` (một dòng đặt `<GateChecks />` dưới kết quả), locale của `simple`

**Interfaces:**
- Consumes: `issueFlowOptions(wsId, issueId)`, `childIssuesOptions(wsId, id)`, `IssueFlowTask`.
- Produces: `type GateCheckState = "passed" | "reworking" | "missing_info" | "checking" | "finished"`; `interface GateCheck { issueId: string; title: string; state: GateCheckState }`; `function summarizeGates(tasks: IssueFlowTask[], titles: Record<string, string>): { checks: GateCheck[]; passed: number; total: number }`; `<GateChecks wsId issueId />`.

- [ ] Test đỏ `gate-summary.test.ts` (`// @vitest-environment node`): chỉ lấy `kind === "gate"`; vòng mới nhất cho mỗi (`step`, `task`, `instance`); ánh xạ trạng thái đúng spec §8; thiếu tiêu đề dùng `task`; không có cổng → `total = 0`.
- [ ] Test đỏ `gate-checks.test.tsx`: ba cổng đạt → "3/3" và ba dòng; `managed=false` hoặc lỗi → không render; DOM không có "gate", "flow", "agent" hay mã issue. Mock tại `@delegora/core/api`.
- [ ] Đọc mã tạo sub-issue trong `server/internal/handler/flow_engine*.go` để xác nhận tiêu đề sub-issue cổng; ghi kết quả vào commit message.
- [ ] Cài; chuỗi mọi locale; `pnpm --filter @delegora/core exec vitest run simple`, `pnpm --filter @delegora/views exec vitest run simple locales/parity`, `pnpm typecheck`; xanh. Commit `feat(simple): show which checks a task passed`.

## Giai đoạn 2. Sổ quy định chuẩn

### Task T1: Loại catalog `regulation`

**Files:**
- Create: `scripts/catalog/lib/build-regulations.mjs`
- Modify: `scripts/catalog/lib/discover.mjs` (`regulation: "regulations"`), `validate.mjs` (`validateRegulation` trong `kindValidators`; `regulation` vào `KINDS_WITH_UI_TEXT`), `build.mjs` (ghi `regulations.json`), `server/internal/catalog/catalog.go` (`RegulationsJSON()`)
- Test: `scripts/catalog/catalog.test.mjs` (dựng catalog tạm bằng hàm `fixture()` có sẵn)

**Interfaces:**
- Produces: `regulations.json` dạng `{ "<id>": { "version", "as_of", "jurisdiction", "domain", "rows": [Row] } }`; `catalog.RegulationsJSON() []byte`.

- [ ] Test đỏ, mỗi lỗi một ca (spec §4.1–§4.2): thiếu `basis` hoặc `basis` thiếu `doc`/`url`; `effective_to` < `effective_from`; `checked_at` sau ngày build; mã dòng sai mẫu hoặc trùng; dòng biến mất so với `--base`; `rows.json` đổi mà `version` không tăng; dòng đổi so với `--base` mà `changed_in` ≠ `version`; `changed_in` > `version`; hai dòng `active` cùng `topic` và `key` chồng hiệu lực; `maintainers` có trường ngoài `role`, `count`. Ca hợp lệ build đúng `regulations.json`. Cảnh báo khi `checked_at` cũ hơn 180 ngày.
- [ ] Cài; `pnpm catalog:build && pnpm catalog:check && pnpm test:scripts`; xanh. Commit `feat(catalog): regulation registers with legal basis and validity dates`.

### Task T2: Đọc sổ ở máy chủ

**Files:**
- Create: `server/internal/service/regulation_fork.go`, `regulation_fork_test.go`

**Interfaces:**
- Produces:
  - `type RegulationRow struct { ID, Topic, Key, Text string; Value json.RawMessage; Basis []RegulationBasis; EffectiveFrom time.Time; EffectiveTo *time.Time; CheckedAt time.Time; Supersedes []string; ChangedIn, Status string }`
  - `type Regulation struct { ID, Version, Jurisdiction, Domain string; AsOf time.Time; Rows []RegulationRow }`
  - `func LoadRegulations(raw []byte) (map[string]Regulation, error)`; `func Regulations() map[string]Regulation` (đọc một lần qua `sync.Once`, như `catalogSquadCriteria`)
  - `func (r Regulation) RowsAt(day time.Time) []RegulationRow`, `func (r Regulation) Row(id string) (RegulationRow, bool)`, `func (r Regulation) ChangedSince(version string) []RegulationRow`
  - `func CompareSemver(a, b string) int`
  - `func MatchRowCode(text, code string) bool` (khớp cả mã; ranh giới là ký tự không phải chữ, số, gạch nối)
  - `func CitedCodes(text string, reg Regulation) []RowCitation` với `type RowCitation struct { Code, Version string }`

- [ ] Test đỏ (sổ giả `TST-*`): `TestRowsAtBoundaries`, `TestRowsAtSkipsWithdrawn`, `TestChangedSinceSkippedVersion`, `TestLoadRegulationsEmptyWhenNotBuilt`, `TestCompareSemver`, `TestMatchRowCodeWholeCode`, `TestCitedCodesWithAndWithoutVersion`.
- [ ] Cài; chạy; xanh. Commit `feat(packs): read regulation registers on the server`.

### Task T3: API và CLI sổ

**Files:**
- Create: `server/internal/handler/regulation_fork.go`, `_test.go`, `server/cmd/delegora/cmd_regulation_fork.go`, `_test.go`
- Modify: `router_fork.go`, golden, `server/cmd/delegora/main.go` (một dòng `rootCmd.AddCommand(regulationCmd)`, như `attestationCmd` ở dòng 126)

**Interfaces:**
- Produces: `GET /api/regulations/{id}?at=YYYY-MM-DD` → `{ id, version, as_of, at, rows }`; `GET /api/regulations/{id}/rows/{rowId}` → `{ row, superseded }`; `delegora regulation show <id> [--at] [--row] [--output json|table]`.

- [ ] Test đỏ handler: cờ tắt → 404; id lạ → 404 `regulation_not_found`; `at` sai → 400; thành viên và agent → 200; người ngoài workspace → như route workspace khác; mặc định `at` theo múi giờ workspace.
- [ ] Test đỏ CLI: đúng path và query; bảng in mã, giá trị, hiệu lực, căn cứ; exit khác 0 khi 4xx.
- [ ] Cài; golden; chạy; xanh. Commit `feat(packs): regulation API and CLI`.

### Task T4: Theo dõi phiên bản và việc bị ảnh hưởng

**Files:**
- Create: migration `<n>_workspace_regulation`, migration `<n+1>_workspace_regulation_uidx` (`UNIQUE (workspace_id, regulation_id)`, `CONCURRENTLY`, đăng ký cleanup), `server/pkg/db/queries/regulation.sql`, `server/internal/service/regulation_watch_fork.go`, `_test.go`, `server/internal/scheduler/jobs_regulation_fork.go`
- Modify: nơi đăng ký job fork (`server/cmd/server/durable_wiring_fork.go` hoặc file wiring fork tương đương, một dòng)

**Interfaces:**
- Consumes: `Regulations()`, `ChangedSince`, `MatchRowCode`, `GovernanceLog.Record`; tạo issue và comment hệ thống qua service có sẵn.
- Produces: kind governance `regulation_installed`, `regulation_updated`, `regulation_impact` (đăng ký trong `init()` của file fork như `durable_principal_fork.go:47`); `func (s *RegulationWatch) Tick(ctx context.Context, now time.Time) error`; `func (s *RegulationWatch) EnsureInstalled(ctx context.Context, ws pgtype.UUID) error` (workspace có squad phụ thuộc sổ mà chưa có dòng `workspace_regulation` thì thêm, không chạy §6); query `ListCommentsCitingCode(workspace_id, pattern, since, limit)` giới hạn 500.

- [ ] Test đỏ: `TestEnsureInstalledNoImpact`, `TestRegulationJobSkipsAVersion`, `TestOpenIssueGetsSystemComment` (mã, giá trị mới, hiệu lực, mention người được giao, trạng thái không đổi), `TestDoneIssueBeforeEffectiveDateGetsReviewIssue`, `TestDoneIssueAfterEffectiveDateUntouched`, `TestReviewIssueCapFifty`, `TestImpactMatchesWholeCode`, `TestImpactOnlyLast180Days`, `TestGovernanceEventsWritten`, `TestNothingWhenFlagOff`, `TestTickIdempotent`.
- [ ] Cài; `make sqlc`; chạy; xanh. Commit `feat(packs): follow register versions and flag affected work`.

## Giai đoạn 3. Chữ ký người hành nghề

### Task T5: Hồ sơ hành nghề (backend)

**Files:**
- Create: migration `<n>_member_credential`, migration chỉ mục `(workspace_id, user_id)` `CONCURRENTLY`, `server/pkg/db/queries/member_credential.sql`, `server/internal/service/member_credential_fork.go`, `_test.go`, `server/internal/handler/member_credential_fork.go`, `_test.go`
- Modify: `router_fork.go`, golden

**Interfaces:**
- Produces: kind hồ sơ `tax_agent`, `accountant`, `teacher`, `real_estate_broker`, `lawyer`, `other`; `func ValidCredential(ctx context.Context, q *db.Queries, ws, user pgtype.UUID, kind string, now time.Time) (db.MemberCredential, bool, error)`; route `GET /api/workspaces/{id}/credentials`, `POST .../credentials` (tự khai), `POST .../credentials/{cid}/confirm`, `POST .../credentials/{cid}/revoke` (owner, admin, qua `RequireHumanActor`); governance `credential_confirmed`, `credential_revoked`.

- [ ] Test đỏ: tự khai tạo hồ sơ chưa xác nhận; agent không khai được; thành viên không xác nhận được; owner xác nhận ghi governance; thu hồi; `ValidCredential` sai khi chưa xác nhận, đã thu hồi, quá hạn, sai loại; người khác không thấy `number`, `issuer`; `number` > 64 ký tự → 400.
- [ ] Cài; `make sqlc`; migrations; chạy; xanh. Commit `feat(packs): professional credentials of workspace members`.

### Task T6: Chữ ký khi hoàn tất

**Files:**
- Modify: `scripts/catalog/lib/validate.mjs` (`squad.signoff.credential` thuộc kind của T5; squad có `signoff` mà flow `flow_<id>` có transition tới trạng thái nhóm `done` → lỗi), `build-squads.mjs`, `build.mjs` (`squad-signoff.json`), `server/internal/catalog/catalog.go` (`SquadSignoffJSON()`), `server/internal/handler/issue.go` (một dòng sau `checkFlowWrite`, dòng ~4663), `server/internal/handler/issue_fork.go` (một dòng sau `checkFlowWrite`, dòng ~308)
- Create: `server/internal/handler/signoff_fork.go`, `signoff_fork_test.go`
- Test: `scripts/catalog/catalog.test.mjs`

**Interfaces:**
- Consumes: `ValidCredential`, `catalog.SquadSignoffJSON()`, `issuestatus.Category`, `flowActor`, `Regulations()`.
- Produces: `func (h *Handler) checkSignoff(r *http.Request, prev db.Issue, params db.UpdateIssueParams, actor flowActor) error` (`*flowRejection{Status: 403, Code: "signoff_required"}`); `func (h *Handler) afterSignoff(ctx context.Context, issue db.Issue, cred db.MemberCredential)` ghi governance `signoff` và comment nhãn §7.2.

- [ ] Test đỏ catalog: `signoff.credential` lạ → lỗi; flow của squad có `signoff` có transition tới `done` → lỗi.
- [ ] Test đỏ Go: `TestDoneRequiresSignoff` (agent → 403; thành viên không hồ sơ → 403; có hồ sơ đúng loại → 200, governance `signoff`, comment nhãn), `TestBatchDoneRequiresSignoff`, `TestExpiredCredentialRefused`, `TestWrongKindRefused`, `TestGuestCannotSignoff`, `TestCancelNeedsNoSignoff`, `TestOtherSquadUnaffected`, `TestNoSignoffWhenFlagOff`, `TestSignerIsTransitionActor`, `TestLabelWithoutRegulation` (squad không phụ thuộc sổ: nhãn không nhắc sổ).
- [ ] Cài; `pnpm sync:register`; chạy; xanh. Commit `feat(packs): sign-off by a credentialed member to complete work`.

### Task T7: Giao diện hồ sơ và chữ ký

**Files:**
- Create: `packages/core/packs/{index,schemas,queries,mutations}.fork.ts` kèm test, `packages/views/packs/credentials-section.tsx` kèm test
- Modify: trang cài đặt workspace (một dòng đặt `<CredentialsSection />`), `packages/views/simple/task-detail-page.tsx` và nơi đổi trạng thái ở giao diện đầy đủ (xử lý `signoff_required`), locale

**Interfaces:**
- Produces: `credentialSchema`, `credentialsOptions(wsId)`, `useDeclareCredential(wsId)`, `useConfirmCredential(wsId)`, `useRevokeCredential(wsId)`, `isSignoffRequired(err): boolean`.

- [ ] Test đỏ schema: phản hồi sai dạng → danh sách rỗng; `kind` lạ giữ dạng chữ.
- [ ] Test đỏ view: tự khai; owner thấy xác nhận và thu hồi, thành viên không; số chứng chỉ của người khác không hiện; "Xong" nhận `signoff_required` hiện câu giải thích; mutation gắn vào promise theo State Rules (đóng dialog trước khi xong vẫn có thông báo).
- [ ] Cài; vitest `packs simple settings locales/parity`; `pnpm typecheck`; xanh. Commit `feat(packs): credentials settings and sign-off messages`.

## Giai đoạn 4. Phiếu bàn giao

### Task H1: Dựng phiếu

**Files:**
- Create: `server/internal/service/handover_fork.go`, `handover_fork_test.go`, `server/pkg/db/queries/handover.sql`

**Interfaces:**
- Consumes: `Regulations()`, `CitedCodes`, governance `signoff`, `issue_status_transition`, sub-issue của flow (`flow_task IS NOT NULL`).
- Produces: kiểu `Handover` và kiểu con đúng spec §9.1 (`Durable` luôn `null` ở giai đoạn này); `type HandoverService struct { Queries *db.Queries; Flags *featureflag.Service; Now func() time.Time }`; `func (s *HandoverService) Build(ctx context.Context, issue db.Issue) (Handover, error)`; `ErrHandoverNotApplicable`; `func LatestGates(rows []db.Issue, kinds map[string]string) []HandoverCheck` (vòng mới nhất).

- [ ] Test đỏ: `TestHandoverNotApplicable` (không flow, không `signoff`); `TestHandoverChecksLatestRound`; `TestHandoverPerformersFromWorkSubIssues`; `TestHandoverRulesStatus` (`current`, `changed`, `withdrawn`, `unknown`); `TestHandoverSignoff` (null trước khi ký, có tên và loại sau khi ký); `TestHandoverNeverCarriesCommentOrCredentialNumber` (cài chuỗi đánh dấu vào comment và `number`; JSON không chứa); `TestHandoverTruncatedAt300`; `TestHandoverQueryBudget` (≤ 10 SELECT, theo mẫu `TestGateReadBudget`).
- [ ] Cài; `make sqlc`; chạy; xanh. Commit `feat(packs): compose handover sheets`.

### Task H2: API phiếu

**Files:**
- Create: `server/internal/handler/handover_fork.go`, `_test.go`
- Modify: `router_fork.go`, golden

**Interfaces:**
- Produces: `GET /api/issues/{id}/handover` → `Handover`; lỗi 404 `{"code":"handover_not_found"}`.

- [ ] Test đỏ: cờ tắt → 404; không áp dụng → 404; thành viên, agent, khách của dự án → 200; khách không có quyền dự án → đúng mã như `GET /api/issues/{id}`; workspace khác → 404.
- [ ] Cài; golden; chạy; xanh. Commit `feat(packs): handover sheet API`.

### Task H3: Giao diện phiếu

**Files:**
- Create: `packages/core/packs/handover.fork.ts` kèm test, `packages/views/packs/handover-panel.tsx`, `handover-page.tsx` kèm test, route web cho trang in (đặt cạnh route chi tiết issue hiện có trong `apps/web/app/[workspaceSlug]/(dashboard)/`), route desktop (một dòng)
- Modify: `packages/views/issues/components/issue-detail.tsx` (một dòng đặt `<HandoverPanel />`), `packages/views/simple/gate-checks.tsx` (liên kết "Xem phiếu bàn giao"), locale

**Interfaces:**
- Produces: `handoverSchema`, `issueHandoverOptions(wsId, issueId)`, `<HandoverPanel wsId issueId />`, `<HandoverPage issueRef />` (một cột, không điều hướng, in được).

- [ ] Test đỏ schema: sai dạng → `null`; enum lạ có mặc định.
- [ ] Test đỏ view: ẩn khi 404; hiện cổng, mã dòng với trạng thái, người ký; dòng `changed` có cảnh báo bằng lời thường; trang in không có thanh điều hướng; liên kết chỉ hiện khi API trả 200.
- [ ] Cài; vitest; `pnpm typecheck`; xanh. Commit `feat(packs): handover sheet in the issue and the simple view`.

## Giai đoạn 5. Nội dung gói

### Task T8: Skill đọc sổ chuẩn và hồ sơ theo dự án

**Files:**
- Modify: `catalog/_sources/kitviet/skills/kv-delivery-core/SKILL.md` (tra `delegora regulation show <id> --at <ngày cuối kỳ>` trước sổ của squad; trích `<mã>@<phiên bản>`), `catalog/_sources/kitviet/skills/kv-company-profile/SKILL.md` (mục `## Hồ sơ đơn vị` trong mô tả dự án)
- Theo `docs/engineering/kitviet-runbook.md` và `scripts/kitviet-update.mjs`: ghi văn bản cũ vào registry để `upgradeKitvietSquad` nâng cấp được squad đã cài

- [ ] Test đỏ ở `scripts/generate-kitviet-pack.test.mjs`: pack sinh ra chứa hai quy tắc mới.
- [ ] Test `upgradeKitvietSquad`: văn bản cũ chưa sửa → `upgraded`; đã sửa → `kept`.
- [ ] `pnpm generate:kitviet --check`, `pnpm catalog:build && pnpm catalog:check && pnpm test:scripts`; xanh. Commit `feat(kitviet): read the standard register and per-project unit profiles`.

### Task T9: Squad `pack_maintenance`

**Files:**
- Create: `catalog/squads/pack_maintenance/` (`template.json`, `instructions.md`, `roles/*.md`, `i18n/`), `catalog/workflows/flow_pack_maintenance/template.json`

Theo spec §5: `watcher` (routine hằng tuần, tạo dừng), `analyst`, `drafter`, `legal_gate` là agent; `signoff` với loại hồ sơ người duyệt sổ; flow dừng ở `in_review`. Charter: không merge, không phát hành; đầu ra là pull request.

- [ ] `pnpm catalog:check` xanh (gồm luật flow không tới `done`); test quickstart cài được squad.
- [ ] Commit `feat(catalog): pack maintenance squad`.

### Task T10: Khung gói `kv_household_tax`

**Files:**
- Create: `catalog/_sources/kitviet/squads/household_tax.json` (trade `ke-toan`, vai theo spec §10.2), `catalog/workflows/flow_kv_household_tax/template.json` (khuôn của `flow_kv_accounting`: collect → draft → gate → handover → `in_review`), `catalog/jobs/hkd_period_return/` (`template.json`, `i18n/`), `catalog/regulations/vn_household_tax/template.json` (`status: "hidden"`) và `rows.json` rỗng
- Modify: template squad sinh ra có `requires` sổ, `signoff`, routine "Lịch kỳ kê khai" (tạo dừng); bộ lọc catalog phía core ẩn squad và thẻ việc khi cờ `profession_packs` tắt (một dòng)

- [ ] Test đỏ core: squad và thẻ việc ẩn khi cờ tắt, hiện khi bật.
- [ ] `pnpm generate:kitviet --check`, `pnpm catalog:build && pnpm catalog:check && pnpm test:scripts`; test quickstart Kit Việt cài được squad; xanh. Commit `feat(catalog): household tax pack skeleton`.

Sổ `vn_household_tax` **không có dòng nào** ở task này. Dòng thật chỉ thêm qua dây chuyền §5 sau cổng L1, L2; không phải việc agent làm một mình.

## Giai đoạn 6. Nghiệm thu phần chính

### Task V1: E2E và kiểm tra rộng

**Files:**
- Create: `e2e/profession-packs.spec.ts`, thêm kịch bản vào `e2e/simple-mode.spec.ts`, `docs/specs/profession-packs/rollout.md`

- [ ] E2E giao diện đơn giản: việc có flow với cổng; đóng cổng qua API test; chi tiết việc hiện "Đã được soát" đúng số; mở phiếu bàn giao.
- [ ] E2E chữ ký (stack cô lập, DB test, `DELEGORA_TEST_ROUTES=1`, cờ bật): squad thử có `signoff`; thành viên khai hồ sơ, owner xác nhận; yêu cầu tới `in_review`; agent hoặc thành viên không hồ sơ bị từ chối; người có hồ sơ chuyển `done`; comment nhãn; phiếu có người ký.
- [ ] E2E sổ: sổ giả 1.0.0 rồi 1.1.0 (qua route test); issue đang mở có trích `TST-001` nhận comment; issue xong trước ngày hiệu lực có issue soát lại; phiếu bàn giao báo dòng `changed`.
- [ ] `make check`, `pnpm sync:register --check`, `pnpm test:scripts`; `/security-review` (quyền xem số chứng chỉ, cập nhật hàng loạt, quyền khách với phiếu), sửa trong commit riêng.
- [ ] Ghi `rollout.md`: cái gì chạy, kết quả, cái gì chưa; cổng L1–L5 còn mở. Không bật cờ trên máy chủ nào.
- [ ] Commit `test(packs): checks, sign-off, registers and handover end to end`.

## Giai đoạn 7. Phần dùng lớp durable (chờ cổng L5)

Chỉ bắt đầu khi plan durable xong F1, F2 và người dùng đồng ý bật `durable_outcomes`.

### Task D1: Cổng flow không tạo kết quả riêng

**Files:**
- Create: `server/internal/service/flow_gate_fork.go`, `_test.go`
- Modify: `server/internal/service/durable_outcome_store_fork.go` (`enterDone`, một lời gọi đầu hàm)

**Interfaces:**
- Produces: `func FlowTaskKind(ctx context.Context, q *db.Queries, issue db.Issue) (kind string, ok bool, err error)`.

- [ ] Test đỏ `TestGateSubIssueHasNoOutcome`, `TestWorkSubIssueKeepsOutcome`, `TestFlowTaskKindMissingDefinition` (workflow bị xoá: vẫn tạo kết quả, không lỗi), `TestGateSubIssueKeepsOutcomeWhenPacksOff`.
- [ ] Cài (áp khi `profession_packs` và `durable_outcomes` cùng bật); chạy; xanh. Commit `feat(packs): flow gate sub-issues keep no outcome of their own`.

### Task D2: Cổng thành lần kiểm của yêu cầu

**Files:**
- Modify: `flow_gate_fork.go`, `durable_outcome_store_fork.go` (`enterDone`, một lời gọi sau `CreateWorkOutcome`), `server/pkg/db/queries/handover.sql` (`SetWorkOutcomeSampled` khi `settled_at IS NULL`)

**Interfaces:**
- Consumes: `LatestGates` (H1).
- Produces: `func (s *OutcomeService) applyGateEvidence(ctx context.Context, q *db.Queries, o db.WorkOutcome, request db.Issue) (int, error)`.

- [ ] Test đỏ (spec §11.1): `TestGateEvidencePassesRequestWithoutVerificationTask`, `TestGateEvidenceTakesLatestRound`, `TestRejectedGateSettlesFail`, `TestBlockedGateIsUnable`, `TestCancelledGateSkipped`, `TestGateByDoerSkipped`, `TestGateEvidenceOnRedoneRequestReusesCriteria`, `TestGateEvidenceIdempotentOnReplay`, `TestGateEvidenceStopsAtCriterionLimit`.
- [ ] Cài; `make sqlc`; chạy; xanh. Commit `feat(packs): flow gate verdicts become outcome checks`.

### Task D3: Chi phí và phần durable của phiếu

**Files:**
- Create: `server/internal/service/outcome_cost_fork.go`, `_test.go`
- Modify: `handover.sql` (`SetWorkOutcomeCost` khi `settled_at IS NULL`; đọc effect, attention theo task và issue), `durable_outcome_store_fork.go` (`settleOne`, một lời gọi trước `SettleWorkOutcome`), `handover_fork.go` (điền `Durable`), `packages/core/packs/handover.fork.ts` và `handover-panel.tsx` (hiện phần durable)

**Interfaces:**
- Consumes: `TaskCostMicros(ctx, q, taskID)`.
- Produces: `func outcomeCost(ctx context.Context, q *db.Queries, o db.WorkOutcome) (run, verification int64, err error)`; `HandoverDurable` theo spec §11.3.

- [ ] Test đỏ: `TestSettleWritesRunAndVerificationCost`, `TestCostNotRewrittenAfterSettle`, `TestHandoverDurableNullWhenFlagOff`, `TestHandoverCostUnreported`, `TestHandoverEffectsCappedAt200`, `TestHandoverNeverCarriesCallOrProfile`; view: "chưa báo cáo" khi `cost.reported=false`.
- [ ] Cài; `make sqlc`; chạy; xanh. Commit `feat(packs): outcome cost and durable facts on the handover sheet`.

## Thứ tự

```
P0 ─┬─ S1
    ├─ T1 → T2 → T3 → T4
    ├─ T5 → T6 → T7
    └─ T8
H1 sau T2 và T6 → H2 → H3 (sau S1)
T9, T10 sau T1 và T6
V1 sau H3, T7, T4, T10
D1 → D2 → D3: chỉ khi qua cổng L5
```

Song song được: S1, nhánh sổ (T1–T4), nhánh chữ ký (T5–T7), T8. Các commit chạm `router_fork.go`, golden và locale làm lần lượt. T1 và T6 cùng sửa `validate.mjs`, `build.mjs`: T6 làm sau T1.
