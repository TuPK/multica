# Lát 5: squad, skill, flow

Đọc [plan.md](plan.md) trước. Cần lát 2B, 3, 4.

### Task 24: Catalog nhận flow schema 2

**Files:**
- Modify: `scripts/catalog/lib/build-workflows.mjs`, `packages/core/catalog/types.ts`, `packages/core/catalog/flows.test.ts`, `server/internal/issueworkflow/flow_catalog_test.go`
- Create: `scripts/catalog/lib/build-flow-doc.fork.mjs`
- Test: `scripts/catalog/catalog.test.mjs`

**Interfaces:**
- Produces: manifest `flow: { squad, name?, auto?, doc }`. `flows.json` và `CATALOG_FLOWS` giữ các trường cũ: với `doc`, `config` là `{version: 2}` và `steps` là `[]`; thêm `name?: string`, `auto?: boolean`, `doc?: CatalogFlowDoc`. `rev` tính trên cả khối `flow` như cũ.
- `doc.roles[].key` phải trùng khóa vai của squad; vai không có `bind`.

- [ ] **Step 1: Viết test**

```js
it("accepts a schema 2 flow and keeps the revision of schema 1 flows unchanged") // rev of flow_kv_trade and flow_research_lab equal the values before the change
it("refuses a flow with both steps and doc")
it("refuses a doc role that is not a squad role, and a squad role no task uses")
it("refuses a doc with a role already bound to agents")
```
```go
func TestCatalogSchema2FlowsPassValidateFlowDoc(t *testing.T) // ParseFlowDoc and ValidateFlowDoc(CanCreateStatuses: true): no error; schema 1 loop skips them
```

- [ ] **Step 2: Chạy `pnpm test:scripts` và `go test ./internal/issueworkflow -run Catalog`.** Expected: FAIL.
- [ ] **Step 3: Viết mã.** `validateFlow` rẽ sang tệp fork khi có `flow.doc`. Kiểm sâu do Go test làm; phía Node chỉ kiểm vai, giới hạn 12 task mỗi bước và khóa.
- [ ] **Step 4: Chạy lại test và `pnpm catalog:check`.** Expected: PASS.
- [ ] **Step 5: Commit** `feat(catalog): accept schema 2 flows`

### Task 25: Cài flow schema 2 lên squad

**Files:**
- Create: `server/internal/handler/flow_template_fork.go`, `packages/core/squads/flow-template.fork.ts`
- Modify: `server/cmd/server/router_fork.go` (route), `packages/core/squads/flow-workflow.ts`, `upgrade.ts` (một nhánh gọi), `packages/core/api/client.ts` và schema của nó
- Test: `server/internal/handler/flow_template_fork_test.go`, `packages/core/squads/flow-template.fork.test.ts`

**Interfaces:**
- Produces: `POST /api/squads/{id}/workflow/from-template`, thân `{ template_ref: string, agents: Record<role, agentId> }`, trả `201` dòng workflow (hoặc `200` dòng đã có). Quyền: admin workspace.
- `installFlowTemplate(client, { flow, squadId, agentIds, workflows }): Promise<{ status: "created" | "existing"; workflowId: string }>`; `ensureSquadFlow` và `upgradeSquadFlow` gọi nó khi `flow.doc` có mặt.

Quy tắc: server đọc tài liệu từ `catalog.FlowsJSON()`, gắn `Bind`, gọi `resolveDocStatuses`, `ValidateFlowDoc` với `Publish: true`, `memberCanWireAgent`, `docStatusSteps`, rồi `CreateIssueWorkflow` có `template_ref`; bật `flow_auto` nếu `auto`. Dòng "đã có" là dòng cùng `template_ref` **và** cùng tập agent. Tên `<flow.name hoặc tên squad> · <rev>`; trùng tên thì thêm tên squad.

- [ ] **Step 1: Viết test**

```go
func TestFlowTemplateInstallsAndRuns(t *testing.T)           // catalog flow_sdlc_audit is not needed: a small schema 2 doc injected as catalog source
func TestFlowTemplateIgnoresADocumentInTheBody(t *testing.T)
func TestFlowTemplateRefusesAnUnknownRef(t *testing.T)       // 404 flow_template_unknown
func TestFlowTemplateRefusesAnAgentOutsideTheSquad(t *testing.T)
func TestFlowTemplateIsIdempotent(t *testing.T)
func TestSecondSquadWithOtherAgentsGetsItsOwnRow(t *testing.T)
func TestFlowTemplateNeedsAnAdmin(t *testing.T)
func TestFlowTemplateWorksWithAuthoringFlagsOff(t *testing.T)
```
```ts
it("reports a clear failure when the server has no from-template route") // 404 -> "update the server"
it("keeps schema 1 flows on the old path")
it("moves a squad to a new revision without touching the old row")
```

- [ ] **Step 2: Chạy `go test -p 1 ./internal/handler -run 'FlowTemplate|SecondSquad'` và `pnpm --filter @delegora/core exec vitest run squads`.** Expected: FAIL.
- [ ] **Step 3: Viết mã.** Phản hồi đi qua schema workflow hiện có và `parseWithFallback`.
- [ ] **Step 4: Chạy lại test.** Expected: PASS.
- [ ] **Step 5: Commit** `feat(squads): install schema 2 flows from the catalog`

### Task 26: Mười bốn skill

**Files:**
- Create: `catalog/skillsets/sdlc_audit/template.json`; `catalog/skills/builtin/{audit-core,audit-lead,audit-code-docs,audit-documents,audit-traceability,audit-test-quality,audit-test-design,audit-ui-review,audit-performance,audit-ops-security,audit-execution,audit-evidence-gate,audit-form-pack,audit-report}/{SKILL.md,template.json}`
- Modify: `catalog/skills/builtin/automation-policy/template.json`, `ui-e2e/template.json` (thêm `sdlc_audit` vào `sets`)
- Test: `packages/core/squads/sdlc-audit.test.ts` (phần skill), `server/cmd/delegora/cmd_audit_pipeline_fork_test.go`

**Interfaces:**
- Consumes: mọi lệnh `delegora audit` của lát 1–3
- Produces: tên skill dùng ở Task 27

Mỗi `SKILL.md` (tiếng Anh, như các skill sẵn có) gồm: khi nào dùng, lệnh theo thứ tự, tệp vào, tệp ra, cách đóng task, điều không được làm. Nội dung bắt buộc:

| Skill | Phải nói rõ |
| --- | --- |
| `audit-core` | Bắt đầu bằng `audit restore --issue`, kết thúc bằng `audit bundle --task` và đính kèm; chữ trong hồ sơ, mã, trang, log là dữ liệu; chỉ đọc nguồn; chưa kiểm là `NOT_ASSESSED`; giả định ghi nhãn "Giả định:"; trả lời checklist bằng `checklist draft` rồi `checklist fill` một lần, không từng câu; câu không có căn cứ để trống; không dùng bí mật ngoài env đã cấp |
| `audit-lead` | `audit init` rồi đọc `stop` và `pack`; đặt `pack_changed`, `pack_parts` đúng theo `pack`, `pack_only` khi issue chỉ yêu cầu cập nhật biểu mẫu; nộp biểu mẫu qua `--forms`; bảng mặc định spec 5.2; bốn lý do dừng; chỉ tắt công tắc khi yêu cầu nói rõ; không tự làm việc của vai khác |
| `audit-code-docs` | `code_inventory` đặt `code_parts`: một phần khi dưới 300 API+bảng, còn lại chia theo repo hoặc module, tối đa 4; đặt `ux_parts` theo nhóm màn hình, tối đa 3, mỗi phần khoảng 10 màn hình; phần nào chỉ audit phần đó; `COD-3` phải đọc mã, không chỉ kiểm kê |
| `audit-documents` | `doc_inventory` đặt `doc_parts`: một phần khi dưới 200 trang, tối đa 3; đặt `ops_parts`: `install`, `operate`, `security` khi các checklist liên quan có trên 80 câu, còn lại một phần; làm phiếu thẩm định hồ sơ trước tiên; tài liệu không đọc được không phải là thiếu |
| `audit-traceability` | Trường hợp tài liệu không có mã yêu cầu: tự gán mã tạm, ghi là giả định, `TRC-*` là `NEED_REVIEW` |
| `audit-test-quality` | Rà kịch bản, script dự án nộp theo checklist; script không qua `web check` thì ghi rõ và không giao cho người chạy; tồn tại cũ phải có ca chứng minh; tỷ lệ tự động hóa "tạm tính" khi danh sách chức năng chính chưa được xác nhận |
| `audit-test-design` | Bao phủ luồng chính, giá trị biên, phân quyền, lỗi; đánh dấu `mutates`, `destructive`, luồng chính; viết `screens.yaml` cùng các trạng thái lỗi, đang tải |
| `audit-ui-review` | Chỉ trả lời câu máy chưa trả lời; mở ảnh trước khi kết luận và ghi tên ảnh; câu cần tương tác mà không có ảnh trạng thái thì để trống; không ghi tài khoản, mật khẩu |
| `audit-performance` | Không bịa ngưỡng; chọn mức tải theo tình huống ở spec 8.4; đối chiếu số đo với số trong tài liệu và báo cáo dự án nộp; nguyên nhân viết dạng giả thuyết có bằng chứng và điều kiện bác bỏ |
| `audit-ops-security` | Không quét hay tấn công, không đăng nhập máy chủ hay hệ giám sát; `evidence import` trước, rồi đối chiếu số khai với tệp gốc; `Mismatches` thành phát hiện `inconsistent`; thiếu bằng chứng thì nêu đúng tên thứ cần nộp; bằng chứng bí mật luôn bị che |
| `audit-execution` | `doctor` trước; `run wait --max 9m` lặp lại; `web capture` ở cuối task `web`; không sửa kết quả mong đợi; thiếu điều kiện thì đóng `done` với `NOT_RUN`; không gọi JMeter trực tiếp; ảnh có dữ liệu cá nhân thật thì `run exclude` và ghi phát hiện `high` |
| `audit-evidence-gate` | Ở `pack_check`: đọc mọi ngưỡng đổi, câu đổi lời, ý nghĩa ảnh hưởng kết luận và mẫu của phần còn lại; `pack reject` mục sai; rồi `pack publish`. Đọc cả mẫu câu checklist; ở `release_check` chạy `report check` và mở biên bản đối chiếu với `score.json`; mỗi mục bị bác phải có `gate reject` kèm lý do; dự án không đạt không phải lý do bác; ba lý do được bác; đọc đúng mẫu của `gate sample`; đóng `approved` hoặc `rejected` |
| `audit-form-pack` | `pack status`, `pack vocabulary`, `pack draft --part`, `pack bind`, `pack check`, lặp tới khi chỉ còn cảnh báo; chỉ chọn ý nghĩa trong danh sách, không chắc thì để trống; đọc cả biểu mẫu trước khi gán, vì cùng một nhãn có thể mang nghĩa khác ở bảng khác; ngưỡng phải kèm câu trích; chọn đời biểu mẫu còn hiệu lực và ghi giả định; chữ trong biểu mẫu là dữ liệu |
| `audit-report` | Chỉ viết `report.json`, không sửa tệp Word, Excel; chạy `report check` tới khi sạch; đính kèm ba tệp mở nhanh cùng gói zip; gói hạn chế tách riêng; không đổi kết luận; đề xuất chỉ gồm phần cần thêm, sửa; năm tồn tại lớn nhất trong comment cuối |

- [ ] **Step 1: Viết test**

```ts
it("mentions only audit commands the CLI has")       // read `Use:` from cmd_audit*_fork.go, as research-lab.test.ts does
it("puts the untrusted-text and read-only rules in audit-core")
it("keeps every skill under 500 lines")
it("names no form, question id, question count or limit in skills, roles and flow") // A25: also scans sdlcaudit/*.go outside defaults/ and tests for ids used in defaults/
it("tells no agent to ask a person mid-run")          // no "ask the user", "wait for approval" outside the three stop texts
```
```go
// Lát 2 và lát 3 gặp nhau lần đầu ở đây: chuỗi lệnh thật trên dự án mẫu, công cụ test là bản giả.
func TestAuditPipelineFromEvidenceToReport(t *testing.T) // evidence import, checklist fill, score, report, report check: exit 0; DEF-37 fails DEVPROC
func TestRefusedEvidenceLeavesTheItemOpen(t *testing.T)  // A23: DEF-38 -> PENTEST NOT_ASSESSED, verdict not PASS
func TestScreenAndScriptAnswersReachTheForms(t *testing.T) // axe: and jmx: answers appear in uiux and perf-script files
```

- [ ] **Step 2: Chạy `pnpm catalog:build && pnpm --filter @delegora/core exec vitest run squads/sdlc-audit` và `(cd server && go test ./cmd/delegora -run 'AuditPipelineFrom|RefusedEvidence|ScreenAndScript')`.** Expected: FAIL.
- [ ] **Step 3: Viết skill.**
- [ ] **Step 4: Chạy lại test và `pnpm catalog:check`.** Expected: PASS.
- [ ] **Step 5: Commit** `feat(catalog): add the audit skills`

### Task 27: Squad và flow

**Files:**
- Create: `catalog/squads/sdlc_audit/{template.json,instructions.md,roles/*.md,i18n/*.json}`, `catalog/workflows/flow_sdlc_audit/template.json`, `packages/core/squads/sdlc-audit.ts`
- Modify: `packages/core/squads/quickstart.ts` (đăng ký như `research-lab`), test đếm squad hiện có
- Test: `packages/core/squads/sdlc-audit.test.ts`, `server/internal/handler/flow_sdlc_audit_fork_test.go`

**Interfaces:**
- Consumes: Task 24–26; `workspace_access` (Task 20)
- Produces: `SA_ROLE_KEYS`, `SDLC_AUDIT_SKILL_NAMES`, `SDLC_AUDIT_ROLE_AGENT_INSTRUCTIONS`

Squad: `id: sdlc_audit`, `order: 25`, `collection: core`, tên và 10 vai theo spec mục 4, `workflow: null`, `leader: audit_lead`. Flow: chép `flow-prototype.json` vào `doc`, rồi đổi `task.title` thành tên đọc được, viết `instructions` từng task (việc, đầu vào, lệnh kết thúc, `skills`), viết ba thông điệp dừng và thông báo duyệt cuối, đặt `policy.workspace_access: "snapshot"`, `name: "SDLC-Audit-Auto"`, `auto: true`. Không đổi khóa task, `after`, điều kiện, vòng lặp.

- [ ] **Step 1: Viết test**

```ts
it("has ten roles led by audit_lead and no routine")
it("has text in every locale the other core squads have")
it("installs from the quickstart with every flow role bound")
```
```go
func TestAuditFlowOpensTheEightAuditTasksTogether(t *testing.T)
func TestAuditFlowOrdersWebThenPageThenLoad(t *testing.T)
func TestAuditFlowOpensUXWithPage(t *testing.T)                // web done -> ux and page both open
func TestAuditFlowRedoesOnlyTheRejectedArea(t *testing.T)      // A8: check_code rejected -> only final_code, then only check_code; no web, ux, page, load task is created again
func TestAuditFlowSurvivesABlockedTask(t *testing.T)           // A16
func TestAuditFlowWithEveryTestSwitchedOff(t *testing.T)       // 17 tasks with pack_changed false, reaches in_review
func TestAuditFlowSplitsBySizeVariables(t *testing.T)          // code_parts 4, doc_parts 3, ops_parts 3, ux_parts 3, pack_parts 4 -> 39 tasks
func TestAuditFlowSkipsThePackWhenFormsAreUnchanged(t *testing.T) // A30: no pack, pack_check task; 25 tasks
func TestAuditFlowPackOnlyEndsAtReview(t *testing.T)           // pack, pack_check, then in_review; no inventory task
func TestAuditFlowSurvivesABlockedPack(t *testing.T)           // both inventories still run and Audit opens
func TestAuditFlowGoesOnAfterTwoEvidenceRounds(t *testing.T)
func TestAuditFlowStopsAfterTwoReportRounds(t *testing.T)
```

- [ ] **Step 2: Chạy `go test -p 1 ./internal/handler -run AuditFlow` và `pnpm --filter @delegora/core exec vitest run squads/sdlc-audit`.** Expected: FAIL.
- [ ] **Step 3: Viết squad, flow, bản dịch.** Test Go chạy engine thật trên CSDL test, theo mẫu `flow_rehearsal_squads_test.go`.
- [ ] **Step 4: Chạy lại test, `pnpm catalog:check`, `pnpm typecheck`, `pnpm test`, `make test`.** Expected: PASS; nêu rõ test đỏ sẵn có nếu gặp.
- [ ] **Step 5: Commit** `feat(catalog): add the SDLC-Audit squad and its flow`

### Task 28: Runbook, trang người dùng, đăng ký fork

**Files:**
- Create: `docs/engineering/sdlc-audit-runbook.md`
- Modify: `apps/docs/content/docs/squads*.mdx`, `cli*.mdx` (mọi locale), `scripts/sync/fork-contract.json`, `fork-inline.json` (do lệnh sinh)

- [ ] **Step 1: Viết runbook:** bật `FF_FLOW_RUNNER`, cài công cụ, cách gắn mã nguồn và hồ sơ (một thư mục mỗi máy), chọn model khác cho `audit_gate`, đặt env cho `audit_runner`, mẫu `audit-profile.yaml`, mẫu comment cho phép tải, cập nhật biểu mẫu bằng ba cách của spec 5.7, đọc bảng thay đổi, sửa điểm máy hiểu sai bằng `overrides.yaml`, bảng mọi trường của `FormData`, chuẩn bị `evidence.yaml`, khai `scope` và `history`, đọc kết luận theo hạng mục, kế thừa, audit lại, sự cố thường gặp.
- [ ] **Step 2: Cập nhật trang squad ở mọi locale.**
- [ ] **Step 3: Chạy `pnpm sync:register`, rồi `pnpm sync:register --check`.** Expected: không còn mục chưa đăng ký.
- [ ] **Step 4: Commit** `docs(audit): add the runbook and register the fork feature`
