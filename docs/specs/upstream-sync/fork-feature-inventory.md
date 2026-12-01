# Kiểm kê tính năng riêng của fork (audit 2026-12-01)

Trạng thái: kết quả audit, chưa sửa sản phẩm. Ngày audit: 2026-12-01. Đọc cùng [spec.md](spec.md), [runbook.md](runbook.md) và [ledger.md](ledger.md). Tên tệp, lệnh, mã và tên tính năng giữ tiếng Anh. Mô tả trong bảng lấy từ trường `why` của `scripts/sync/fork-contract.json`.

## 1. Kết quả chính

- **Tính năng hợp đồng:** 69 (29 đã đăng ký trước audit, 40 mới), 240 kiểm tra. Trước audit: 29 tính năng, 97 kiểm tra.
- **Mục inline** (`fork-inline.json`, sinh bằng `sync:coverage`): 187 mục, 315 kiểm tra. Audit đã đổi đường dẫn và mẫu của 12 kiểm tra cũ (mục 5); số mục không đổi.
- **`pnpm sync:contract`:** trước audit "12 of 412 checks failed"; sau khi sửa 12 kiểm tra inline: "1 of 556 checks failed", chỉ còn local-path. Số 556 gồm 1 kiểm tra do `sync:register` tự thêm cho chính nó.
- **Mất tính năng thật:** 1. Web local-path form (`LocalPathForm`, commit `f07fd5b3b9`) không còn được gắn vào giao diện từ sync #1 (`e4f7bf2adb`, 2026-11-22). Sync #7 không khôi phục. Trước audit không có kiểm tra nào bắt được việc này. Chi tiết ở mục 6.1.
- **Kiểm tra inline hỏng:** 12 kiểm tra ở 8 mục. Nguyên nhân là đổi tên `multica` thành `delegora` ở các commit 2f0ccc5d9e, ea68288da1, 452c22659e (2026-11-30). Đã sửa trong audit, đều đạt. Tính năng vẫn có ở đường dẫn mới, cùng ký hiệu và cùng chữ. Kiểm tra chưa được sửa, vì sửa là thay đổi hợp đồng, chờ chủ sở hữu quyết định (mục 5).
- **Kiểm thử đơn vị sync:** 60/61 đạt, gồm 4 test mới của `sync:register`. Test `the real contract is green on this checkout` đỏ vì kiểm tra local-path, đúng như thiết kế.

## 2. Mốc và phạm vi

| Mốc | Giá trị | Ghi chú |
|---|---|---|
| `origin/main` | `3383249bbb` | Trùng HEAD của worktree (0 commit chênh). |
| `upstream/main` | `492bea2ee6` | 45 commit upstream chưa sync. |
| `git merge-base origin/main upstream/main` | `78fb71705e` | Commit upstream của sync #9. |
| Điểm rẽ nhánh gốc | `d7d1831fcf` | Cha của commit fork đầu tiên `f07fd5b3b9` (2026-10-28). |
| Commit chỉ có ở fork | 1514 (1394 không phải merge) | 1366 commit của TuPK, 28 của TUPK. |
| Cây so với `upstream/main` | 8609 file thêm, 5146 sửa, 342 xóa | `git diff --name-status`. |

Worktree dựng trên `origin/main`. `origin/main` và HEAD trùng nhau, nên không có chênh lệch nào cần báo.

## 3. Phương pháp

- **Tính năng = nhóm đường dẫn có chủ đích.** Mỗi tính năng có ít nhất một kiểm tra. File và khai báo kiểm bằng `exists` hoặc `matches`. Thư mục chỉ có ở fork kiểm bằng `nonEmptyDir`. Route kiểm bằng `matches` trên chuỗi route trong file đăng ký route.
- **Đường dẫn phải là của fork.** Mỗi đường dẫn không có trên `upstream/main`, hoặc là chỗ fork sửa trong file upstream (ví dụ `packages/views/layout/dashboard-guard.tsx`). Thư mục upstream chỉ được kiểm qua file riêng của fork.
- **Kiểm tra đặc hiệu.** Với mỗi kiểm tra `matches`, xóa phần khớp trong bản sao của file. Kiểm tra phải đỏ. Kết quả trên 78 kiểm tra `matches`: 77 đạt trên cây và đỏ khi xóa phần khớp, 1 đỏ sẵn (local-path, có chủ đích), 0 kiểm tra vô hiệu.
- **Commit.** Đếm commit không phải merge của `origin/main` không có trên `upstream/main` mà chạm đường dẫn của tính năng. Một commit có thể thuộc nhiều tính năng nên tổng các cột không cộng lại thành 1394.
- **Đối chiếu độ phủ.** Trước audit, 614 trong 1394 commit không chạm đường dẫn nào được đăng ký (kể cả inline). Sau audit còn 450. Phần lớn commit trong nhóm này chỉ chạm test, tài liệu, hoặc file đã bị xóa khỏi `origin/main`. Phần còn lại chạm mã dùng chung (file sinh tự động, locale, service dùng chung), và không được đăng ký riêng (mục 7).
- **Kiểm tra là tĩnh.** Xác nhận bằng file, khai báo và route, không chạy test của tính năng. Mục 7 nêu rõ phạm vi này.

## 4. Bảng tính năng

Cột "Đăng ký trước audit" cho biết tính năng đã có trong `fork-contract.json` trên `origin/main` hay chưa. Cột "Kết quả" lấy từ lần chạy kiểm tra trên cây hiện tại.

### 4.1 Dùng thử, phê duyệt đăng ký và thanh toán

Dùng thử 7 ngày, cổng chặn tài khoản hết hạn, gia hạn, duyệt đăng ký và thanh toán. Billing và entitlement là phần fork giữ theo quyết định đã chốt trong [runbook.md](runbook.md).

| Tính năng | Đăng ký trước audit | Commit (đếm, mới nhất) | Kiểm tra (loại và đường dẫn) | Kết quả |
|---|---|---|---|---|
| `trial-signup-period` | Không (mới) | 1 (mới nhất a46f2faff8 2026-12-01) | `matches` `server/internal/trial/trial.go` | Đạt |
| `trial-expired-gate` | Không (mới) | 100 (mới nhất e7c6012f31 2026-12-01) | `exists` `server/internal/middleware/trial.go`<br>`matches` `server/cmd/server/router.go`<br>`matches` `server/internal/middleware/trial.go`<br>`nonEmptyDir` `packages/views/trial` | Đạt |
| `trial-extension` | Không (mới) | 132 (mới nhất 997ca4cfbf 2026-12-01) | `matches` `server/cmd/server/router.go`<br>`matches` `server/internal/handler/trial_fork.go`<br>`matches` `platform-management/internal/console/handler.go` | Đạt |
| `signup-approval` | Không (mới) | 134 (mới nhất bea075e6d2 2026-12-01) | `exists` `server/internal/middleware/signup_approval.go`<br>`matches` `server/cmd/server/router.go`<br>`matches` `packages/views/layout/dashboard-guard.tsx`<br>`exists` `packages/views/signup/signup-approval-screen.tsx`<br>`matches` `platform-management/internal/console/handler.go`<br>`matches` `platform-management/internal/mailer/signup_approved.go`<br>`nonEmptyDir` `platform-management/internal/signupapproval` | Đạt |
| `billing-server` | Có | 103 (mới nhất a46f2faff8 2026-12-01) | `exists` `server/internal/handler/cloud_billing.go`<br>`matches` `server/cmd/server/router.go`<br>`nonEmptyDir` `server/internal/planlimit`<br>`nonEmptyDir` `server/internal/seatcapacity` | Đạt |
| `billing-ui` | Có | 17 (mới nhất ea68288da1 2026-11-30) | `exists` `packages/views/settings/components/billing-tab.tsx`<br>`matches` `packages/views/settings/components/billing-tab.tsx`<br>`nonEmptyDir` `packages/views/billing`<br>`exists` `packages/core/types/billing.ts`<br>`exists` `packages/views/modals/limit-recovery-dialog.tsx` | Đạt |
| `entitlement` | Có | 7 (mới nhất ea68288da1 2026-11-30) | `nonEmptyDir` `server/internal/entitlement` | Đạt |
| `entitlement-fork-gates` | Có | 6 (mới nhất ea68288da1 2026-11-30) | `matches` `server/internal/entitlement/gates_fork.go`<br>`matches` `server/internal/entitlement/client.go`<br>`matches` `server/internal/entitlement/types.go` | Đạt |

### 4.2 Công ty, Thư ký, CLI và thư mục dự án

Luồng công ty và Thư ký, đăng nhập CLI, thư mục cục bộ, và các phần fork nhỏ trong dự án, agent, đề xuất và mục tiêu.

| Tính năng | Đăng ký trước audit | Commit (đếm, mới nhất) | Kiểm tra (loại và đường dẫn) | Kết quả |
|---|---|---|---|---|
| `company` | Có | 65 (mới nhất cd1ac87e30 2026-12-01) | `exists` `packages/views/company/components/company-board-dialog.tsx`<br>`nonEmptyDir` `packages/views/company`<br>`nonEmptyDir` `packages/core/company`<br>`matches` `server/cmd/server/router_fork.go` | Đạt |
| `company-setup` | Không (mới) | 40 (mới nhất cd1ac87e30 2026-12-01) | `exists` `server/internal/handler/company_setup.go`<br>`matches` `server/cmd/server/router_fork.go`<br>`matches` `server/internal/handler/company_setup.go`<br>`matches` `server/internal/handler/agent.go` | Đạt |
| `secretary-router` | Không (mới) | 8 (mới nhất ea68288da1 2026-11-30) | `exists` `server/internal/service/secretary_router.go`<br>`exists` `server/internal/service/secretary_request_reply.go`<br>`exists` `server/internal/handler/secretary_ask.go` | Đạt |
| `cli-device-login` | Không (mới) | 100 (mới nhất a208323a03 2026-12-01) | `exists` `server/internal/handler/cli_device_login.go`<br>`exists` `server/cmd/delegora/cmd_auth_device.go`<br>`matches` `server/cmd/server/router.go`<br>`matches` `server/cmd/server/router.go` | Đạt |
| `worktree-auto-merge` | Có | 16 (mới nhất ea68288da1 2026-11-30) | `exists` `server/internal/daemon/execenv/local_worktree_merge.go`<br>`matches` `server/internal/daemon/daemon.go`<br>`matches` `packages/views/projects/components/project-resources-section.tsx`<br>`matches` `packages/views/projects/components/project-resources-section.tsx`<br>`matches` `server/cmd/delegora/cmd_project.go` | Đạt |
| `local-path-folder-entry` | Không (mới) | 3 (mới nhất ea68288da1 2026-11-30) | `exists` `packages/views/projects/components/local-path-form.tsx`<br>`matches` `packages/views/projects/components/project-resources-section.tsx` | Thất bại: file missing or pattern not found: LocalPathForm |
| `agent-runtime-fork-options` | Có | 6 (mới nhất ea68288da1 2026-11-30) | `matches` `server/pkg/agent/agent.go`<br>`matches` `server/internal/daemon/local_directory.go` | Đạt |
| `dashboard-hidden-projects` | Có | 2 (mới nhất ea68288da1 2026-11-30) | `matches` `server/internal/handler/dashboard.go`<br>`matches` `server/pkg/db/queries/task_usage.sql` | Đạt |
| `goals` | Không (mới) | 2 (mới nhất ea68288da1 2026-11-30) | `exists` `server/internal/handler/goals.go`<br>`exists` `server/internal/service/goals.go`<br>`exists` `server/internal/service/proposal_kinds/goal.go` | Đạt |
| `proposals-digest-initiatives` | Không (mới) | 50 (mới nhất ea68288da1 2026-11-30) | `exists` `server/internal/handler/proposal.go`<br>`exists` `server/internal/service/proposal.go`<br>`exists` `server/internal/service/digest.go`<br>`exists` `server/internal/service/initiative_build.go` | Đạt |
| `agent-instruction-templates` | Không (mới) | 29 (mới nhất 9d3a9e0810 2026-11-12) | `exists` `packages/core/agents/instruction-templates.ts` | Đạt |

### 4.3 Nền tảng quản trị (platform-management)

Bảng điều khiển nền tảng, chỉ có ở fork. Kiểm tra route bằng tên route trong `platform-management/internal/console/handler.go`.

| Tính năng | Đăng ký trước audit | Commit (đếm, mới nhất) | Kiểm tra (loại và đường dẫn) | Kết quả |
|---|---|---|---|---|
| `platform-management` | Có | 231 (mới nhất ddac000457 2026-12-01) | `nonEmptyDir` `platform-management/cmd`<br>`nonEmptyDir` `platform-management/internal`<br>`nonEmptyDir` `platform-management/console` | Đạt |
| `platform-staff-console` | Không (mới) | 89 (mới nhất ddac000457 2026-12-01) | `nonEmptyDir` `platform-management/console/src`<br>`exists` `platform-management/internal/staff/access.go`<br>`matches` `platform-management/internal/console/handler.go` | Đạt |
| `platform-tenants-users-workspaces` | Không (mới) | 34 (mới nhất 997ca4cfbf 2026-12-01) | `matches` `platform-management/internal/console/handler.go`<br>`matches` `platform-management/internal/console/handler.go`<br>`matches` `platform-management/internal/console/handler.go` | Đạt |
| `platform-billing-orders` | Không (mới) | 53 (mới nhất 997ca4cfbf 2026-12-01) | `nonEmptyDir` `platform-management/internal/billing`<br>`nonEmptyDir` `platform-management/internal/einvoice`<br>`matches` `platform-management/internal/console/handler.go`<br>`matches` `platform-management/internal/console/handler.go`<br>`matches` `platform-management/internal/console/handler.go` | Đạt |
| `platform-plans-pricing` | Không (mới) | 25 (mới nhất ea68288da1 2026-11-30) | `nonEmptyDir` `platform-management/internal/plan`<br>`nonEmptyDir` `platform-management/internal/pricechange`<br>`nonEmptyDir` `platform-management/pricing` | Đạt |
| `platform-accounts-approvals` | Không (mới) | 51 (mới nhất 997ca4cfbf 2026-12-01) | `nonEmptyDir` `platform-management/internal/accountrequest`<br>`nonEmptyDir` `platform-management/accountdeletion`<br>`matches` `platform-management/internal/console/handler.go`<br>`matches` `platform-management/internal/console/handler.go`<br>`matches` `platform-management/internal/console/handler.go` | Đạt |
| `platform-deletion-legal-hold` | Không (mới) | 47 (mới nhất 997ca4cfbf 2026-12-01) | `nonEmptyDir` `platform-management/internal/deletionrequest`<br>`nonEmptyDir` `platform-management/internal/legalhold`<br>`matches` `platform-management/internal/console/handler.go`<br>`matches` `platform-management/internal/console/handler.go`<br>`nonEmptyDir` `server/internal/staffdeletion` | Đạt |
| `platform-audit-export` | Không (mới) | 58 (mới nhất 997ca4cfbf 2026-12-01) | `nonEmptyDir` `platform-management/audit`<br>`matches` `platform-management/internal/console/handler.go` | Đạt |
| `platform-usage-ai-cost` | Không (mới) | 44 (mới nhất 997ca4cfbf 2026-12-01) | `nonEmptyDir` `platform-management/internal/aicost`<br>`nonEmptyDir` `platform-management/internal/usage`<br>`nonEmptyDir` `platform-management/internal/quota`<br>`matches` `platform-management/internal/console/handler.go` | Đạt |
| `platform-auth-mfa` | Không (mới) | 10 (mới nhất ea68288da1 2026-11-30) | `nonEmptyDir` `platform-management/internal/platformauth`<br>`nonEmptyDir` `platform-management/internal/mfa`<br>`nonEmptyDir` `platform-management/internal/session` | Đạt |

### 4.4 Durable, quản trị, flow và squad

Durable (kết quả, ý định, chú ý, hồ sơ hiệu suất), quản trị, flow và phần fork của squad. Squad là tính năng upstream, nên chỉ nêu các file `*_fork.go`.

| Tính năng | Đăng ký trước audit | Commit (đếm, mới nhất) | Kiểm tra (loại và đường dẫn) | Kết quả |
|---|---|---|---|---|
| `durable-effect-log-sources` | Có | 106 (mới nhất a46f2faff8 2026-12-01) | `hookCall` `server/internal/handler/plugin_action.go`<br>`matches` `server/cmd/server/router.go`<br>`hookCall` `server/internal/handler/webhook_delivery_worker.go`<br>`hookCall` `server/internal/connectedapps/gateway.go`<br>`hookCall` `server/internal/publish/publisher.go`<br>`hookCall` `server/internal/integrations/channel/engine/router.go`<br>`matches` `server/internal/handler/effect_sources_fork.go`<br>`matches` `server/internal/connectedapps/effect_blocked_fork.go` | Đạt |
| `durable-realtime-notices` | Có | 37 (mới nhất ea68288da1 2026-11-30) | `exists` `server/internal/service/durable_realtime_fork.go`<br>`matches` `server/cmd/server/durable_wiring_fork.go`<br>`matches` `server/internal/service/durable_outcome_store_fork.go`<br>`matches` `server/internal/service/durable_intent_fork.go`<br>`matches` `server/internal/service/durable_attention_fork.go`<br>`matches` `server/internal/service/durable_track_record_fork.go`<br>`matches` `server/pkg/protocol/events_fork.go`<br>`exists` `packages/core/durable/realtime.ts`<br>`matches` `packages/core/realtime/use-realtime-sync.ts` | Đạt |
| `durable-state` | Không (mới) | 68 (mới nhất ea68288da1 2026-11-30) | `nonEmptyDir` `packages/core/durable`<br>`nonEmptyDir` `packages/views/durable`<br>`exists` `server/internal/handler/durable_outcome_fork.go`<br>`exists` `server/internal/service/durable_outcome_store_fork.go`<br>`exists` `server/internal/service/durable_shadow_fork.go`<br>`exists` `server/internal/service/durable_jury_fork.go`<br>`exists` `server/internal/service/durable_ocf_fork.go`<br>`exists` `server/internal/handler/durable_jury_panels_fork.go` | Đạt |
| `durable-ocf-adapter` | Không (mới) | 1 (mới nhất ea68288da1 2026-11-30) | `nonEmptyDir` `server/cmd/delegora-ocf-adapter` | Đạt |
| `governance-and-budget` | Không (mới) | 27 (mới nhất ea68288da1 2026-11-30) | `nonEmptyDir` `packages/core/governance`<br>`nonEmptyDir` `packages/views/governance`<br>`exists` `server/internal/handler/governance_actors_fork.go`<br>`exists` `server/internal/handler/budget.go`<br>`exists` `server/internal/service/budget_gate.go` | Đạt |
| `autonomy-envelope-hooks` | Có | 4 (mới nhất ea68288da1 2026-11-30) | `matches` `server/internal/service/autonomy.go`<br>`matches` `server/internal/handler/governance.go` | Đạt |
| `notification-fork-listeners` | Có | 5 (mới nhất ea68288da1 2026-11-30) | `matches` `server/cmd/server/notification_listeners.go`<br>`matches` `server/cmd/server/notification_listeners.go`<br>`matches` `server/cmd/server/notification_listeners_fork.go` | Đạt |
| `room-workflows` | Có | 54 (mới nhất ea68288da1 2026-11-30) | `nonEmptyDir` `server/internal/issueworkflow`<br>`exists` `server/internal/handler/issue_workflow.go`<br>`exists` `server/internal/handler/issue_workflow_entry.go`<br>`lacks` `server/internal/handler/issue_workflow.go`<br>`matches` `server/internal/issueworkflow/issueworkflow.go`<br>`nonEmptyDir` `packages/core/issue-workflows` | Đạt |
| `flow-engine` | Không (mới) | 20 (mới nhất ea68288da1 2026-11-30) | `exists` `server/internal/handler/flow_engine.go`<br>`exists` `server/internal/service/flow_start.go`<br>`nonEmptyDir` `packages/core/flow-drafts`<br>`exists` `apps/desktop/src/renderer/src/pages/flow-draft-editor-page.tsx`<br>`exists` `catalog/skills/builtin/flow-authoring/SKILL.md` | Đạt |
| `squad-handoff-fork` | Không (mới) | 1 (mới nhất ea68288da1 2026-11-30) | `exists` `server/internal/handler/squad_handoff_fork.go`<br>`exists` `server/internal/service/squad_handoff_fork.go` | Đạt |

### 4.5 Tri thức, nghiên cứu, xuất bản và nội dung

Knowledge, hub, nghiên cứu, gói agent, xuất bản và nội dung catalog do fork sở hữu.

| Tính năng | Đăng ký trước audit | Commit (đếm, mới nhất) | Kiểm tra (loại và đường dẫn) | Kết quả |
|---|---|---|---|---|
| `hub-knowledge-pipeline-governance` | Có | 47 (mới nhất ea68288da1 2026-11-30) | `nonEmptyDir` `server/internal/hub`<br>`nonEmptyDir` `server/internal/knowledge`<br>`nonEmptyDir` `packages/views/hub`<br>`nonEmptyDir` `packages/views/knowledge`<br>`nonEmptyDir` `packages/views/pipeline`<br>`nonEmptyDir` `packages/views/governance` | Đạt |
| `knowledge-weknora` | Không (mới) | 27 (mới nhất ea68288da1 2026-11-30) | `nonEmptyDir` `server/internal/knowledge`<br>`nonEmptyDir` `packages/core/knowledge`<br>`nonEmptyDir` `packages/views/knowledge`<br>`exists` `server/internal/handler/knowledge.go`<br>`exists` `server/internal/service/knowledge.go`<br>`nonEmptyDir` `docker/knowledge/weknora` | Đạt |
| `research-litscout-salescollect` | Không (mới) | 7 (mới nhất ea68288da1 2026-11-30) | `nonEmptyDir` `server/internal/litscout`<br>`nonEmptyDir` `server/internal/salescollect`<br>`nonEmptyDir` `packages/core/research` | Đạt |
| `agent-packs` | Không (mới) | 6 (mới nhất ea68288da1 2026-11-30) | `nonEmptyDir` `server/internal/pack`<br>`nonEmptyDir` `packages/core/packs` | Đạt |
| `publish-channels` | Không (mới) | 3 (mới nhất ea68288da1 2026-11-30) | `nonEmptyDir` `server/internal/publish`<br>`nonEmptyDir` `packages/core/publish-channels` | Đạt |
| `catalog` | Có | 25 (mới nhất ea68288da1 2026-11-30) | `nonEmptyDir` `catalog/squads`<br>`nonEmptyDir` `catalog/skills`<br>`nonEmptyDir` `catalog/workflows`<br>`nonEmptyDir` `catalog/agents`<br>`nonEmptyDir` `catalog/collections` | Đạt |
| `catalog-kitviet-packs` | Không (mới) | 12 (mới nhất ea68288da1 2026-11-30) | `nonEmptyDir` `catalog/_sources/kitviet`<br>`nonEmptyDir` `catalog/domains`<br>`nonEmptyDir` `catalog/skillsets`<br>`nonEmptyDir` `catalog/packs`<br>`nonEmptyDir` `scripts/catalog` | Đạt |
| `squad-kitviet-content` | Không (mới) | 47 (mới nhất 8c71097654 2026-11-30) | `exists` `packages/core/squads/kitviet-packs.ts`<br>`exists` `packages/core/squads/templates.ts`<br>`exists` `packages/core/squads/quickstart.ts`<br>`exists` `scripts/generate-kitviet-pack.mjs`<br>`exists` `packages/views/modals/squad-quickstart.tsx` | Đạt |

### 4.6 Hạ tầng server, API và công cụ sync

Gói server riêng của fork, các seam (đường nối) đã tách khỏi file upstream, và công cụ sync.

| Tính năng | Đăng ký trước audit | Commit (đếm, mới nhất) | Kiểm tra (loại và đường dẫn) | Kết quả |
|---|---|---|---|---|
| `workspace-lifecycle` | Không (mới) | 18 (mới nhất ea68288da1 2026-11-30) | `nonEmptyDir` `server/internal/workspaceexport`<br>`nonEmptyDir` `server/internal/workspacedeletion`<br>`nonEmptyDir` `server/internal/workspaceguard`<br>`nonEmptyDir` `server/internal/workspaceprovision`<br>`nonEmptyDir` `server/internal/workspacepolicy` | Đạt |
| `identity-sso-mfa-tenancy` | Không (mới) | 9 (mới nhất ea68288da1 2026-11-30) | `nonEmptyDir` `server/internal/sso`<br>`nonEmptyDir` `server/internal/mfa`<br>`nonEmptyDir` `server/internal/tenant`<br>`nonEmptyDir` `server/internal/membergroup` | Đạt |
| `audit-store` | Không (mới) | 10 (mới nhất ea68288da1 2026-11-30) | `nonEmptyDir` `server/internal/auditstore`<br>`nonEmptyDir` `server/internal/auditaction`<br>`nonEmptyDir` `packages/core/audit` | Đạt |
| `usage-snapshot` | Không (mới) | 5 (mới nhất ea68288da1 2026-11-30) | `nonEmptyDir` `server/internal/usagesnapshot` | Đạt |
| `fork-index-cleanups` | Có | 3 (mới nhất c5d6e647aa 2026-11-29) | `exists` `server/cmd/migrate/fork_index_cleanups.go`<br>`matches` `server/cmd/migrate/fork_index_cleanups.go` | Đạt |
| `fork-routes` | Có | 114 (mới nhất a46f2faff8 2026-12-01) | `matches` `server/cmd/server/router_fork.go`<br>`matches` `server/cmd/server/router.go`<br>`exists` `server/cmd/server/testdata/route_table.golden` | Đạt |
| `fork-api-client` | Có | 63 (mới nhất cd1ac87e30 2026-12-01) | `matches` `packages/core/api/client.ts`<br>`matches` `packages/core/api/client.fork.ts` | Đạt |
| `fork-api-schemas` | Có | 52 (mới nhất e7c6012f31 2026-12-01) | `exists` `packages/core/api/schemas.fork.ts`<br>`matches` `packages/core/api/schemas.ts` | Đạt |
| `fork-issue-handlers` | Có | 30 (mới nhất ea68288da1 2026-11-30) | `matches` `server/internal/handler/issue_fork.go`<br>`matches` `server/internal/handler/issue.go`<br>`matches` `server/internal/handler/issue.go` | Đạt |
| `sync-tooling` | Có | 3 (mới nhất 2f0ccc5d9e 2026-11-30) | `exists` `scripts/sync/merge-brand.mjs`<br>`exists` `scripts/sync/merge-json.mjs`<br>`matches` `.gitattributes` | Đạt |
| `telemetry-removal` | Không (mới) | 3 (mới nhất ea68288da1 2026-11-30) | `exists` `server/internal/service/telemetry_fork.go`<br>`exists` `docs/fork-license-telemetry.md` | Đạt |

### 4.7 Thương hiệu, giao diện, triển khai và kiểm thử

Thương hiệu Delegora, giao diện mặc định, locale `vi`, triển khai, loại bỏ `ee`, và các bộ kiểm thử riêng.

| Tính năng | Đăng ký trước audit | Commit (đếm, mới nhất) | Kiểm tra (loại và đường dẫn) | Kết quả |
|---|---|---|---|---|
| `delegora-display-name` | Có | 10 (mới nhất 452c22659e 2026-11-30) | `exists` `docs/fork-branding.md`<br>`jsonEquals` `apps/desktop/package.json`<br>`matches` `apps/desktop/electron-builder.yml`<br>`exists` `scripts/sync/brand-rules.mjs` | Đạt |
| `blue-white-default-theme` | Có | 6 (mới nhất ea68288da1 2026-11-30) | `matches` `packages/core/appearance/built-in-themes.ts`<br>`matches` `packages/core/appearance/index.ts`<br>`matches` `packages/core/appearance/index.ts` | Đạt |
| `vi-locale` | Có | 29 (mới nhất bea075e6d2 2026-12-01) | `exists` `packages/views/locales/vi.ts`<br>`nonEmptyDir` `packages/views/locales/vi`<br>`matches` `packages/views/locales/index.ts` | Đạt |
| `settings-tabs` | Có | 2 (mới nhất ea68288da1 2026-11-30) | `matches` `packages/views/settings/components/settings-layout.tsx` | Đạt |
| `dev-full-build-mode` | Có | 33 (mới nhất 452c22659e 2026-11-30) | `matches` `Makefile`<br>`matches` `scripts/dev-full.sh` | Đạt |
| `excluded-ee-code` | Có | 0 (kiểm tra vắng mặt) | `absent` `server/ee`<br>`absent` `packages/ee` | Đạt |
| `pixtuoid-and-landing` | Có | 20 (mới nhất 94adde1ebc 2026-11-30) | `nonEmptyDir` `pixtuoid/crates`<br>`nonEmptyDir` `apps/landing` | Đạt |
| `office-renderer-integrations` | Không (mới) | 3 (mới nhất 45f4dd60f2 2026-11-06) | `nonEmptyDir` `pixtuoid/integrations`<br>`nonEmptyDir` `pixtuoid/site`<br>`exists` `packages/views/company/lib/pixtuoid/office.worker.ts` | Đạt |
| `landing-deploy` | Không (mới) | 10 (mới nhất 2dde531579 2026-11-30) | `nonEmptyDir` `deploy/nginx`<br>`exists` `docker-compose.landing.yml`<br>`exists` `Dockerfile.landing` | Đạt |
| `marketing-workspace` | Không (mới) | 1 (mới nhất 4dd9952582 2026-12-01) | `nonEmptyDir` `marketing` | Đạt |
| `eval-and-e2e-suites` | Không (mới) | 31 (mới nhất ea68288da1 2026-11-30) | `nonEmptyDir` `scripts/eval`<br>`nonEmptyDir` `scripts/sdlc-review-eval`<br>`nonEmptyDir` `e2e/platform`<br>`nonEmptyDir` `e2e/durable`<br>`nonEmptyDir` `e2e/secretary-eval` | Đạt |

## 5. Mục inline (`fork-inline.json`)

Mục inline phủ phần sửa xen của fork trong file upstream. Có 187 mục và 315 kiểm tra. Đầu audit, 8 mục có 12 kiểm tra hỏng; đã sửa (xem cột "Vị trí hiện nay").

| Mục | Kiểm tra hỏng | Đường dẫn trong hợp đồng | Vị trí hiện nay | Kết quả khi áp đổi tên |
|---|---|---|---|---|
| `inline:server/cmd/multica/cmd_issue.go` | 2 (`issueQueueCmd`, `runIssueQueue`) | `server/cmd/multica/cmd_issue.go` | `server/cmd/delegora/cmd_issue.go` | Đạt |
| `inline:server/cmd/multica/cmd_chat.go` | 2 (`chatReplyCmd`, `runChatReply`) | `server/cmd/multica/cmd_chat.go` | `server/cmd/delegora/cmd_chat.go` | Đạt |
| `inline:server/cmd/multica/cmd_daemon_shutdown_result.go` | 3 (`notifyShutdownContextWithCause`, `daemonExitReason`, `unrecordedExitNotice`) | `server/cmd/multica/cmd_daemon_shutdown_result.go` | `server/cmd/delegora/cmd_daemon_shutdown_result.go` | Đạt |
| `inline:server/cmd/multica/cmd_project.go` | 1 (cờ `auto-merge`, đường shortcut của worktree-auto-merge) | `server/cmd/multica/cmd_project.go` | `server/cmd/delegora/cmd_project.go` | Đạt |
| `inline:server/cmd/multica/cmd_agent_copy.go` | 1 (cờ `custom-env` của lệnh copy) | `server/cmd/multica/cmd_agent_copy.go` | `server/cmd/delegora/cmd_agent_copy.go` | Đạt |
| `inline:server/cmd/multica/main.go` | 1 (cờ `server-url`, chuỗi `MULTICA_SERVER_URL`) | `server/cmd/multica/main.go` | `server/cmd/delegora/main.go` (`DELEGORA_SERVER_URL`) | Đạt |
| `inline:scripts/dev.sh` | 1 (`WEB_CMD`, `@multica/web`) | `scripts/dev.sh` | `@delegora/web` | Đạt |
| `inline:scripts/dev-env.sh` | 1 (dòng sinh catalog, chữ "the multica CLI") | `scripts/dev-env.sh` | chữ "the delegora CLI" | Đạt (mẫu bị cắt ở 120 ký tự, kết thúc bằng `the\s+m`) |

Các bước đã kiểm:

- Mỗi kiểm tra trên đã được đổi đường dẫn và mẫu từ `multica` sang `delegora` trong `fork-inline.json`, rồi chạy lại `pnpm sync:contract`. Cả 12 kiểm tra đều đạt.
- Cờ `auto-merge` và cờ `custom-env` nằm đúng ở đường dẫn mới, nên shortcut của worktree-auto-merge vẫn có.

Đã làm: đổi 8 mục trên sang đường dẫn và mẫu mới, rồi chạy lại `pnpm sync:contract`. Không chạy lại `sync:coverage --write`, vì lệnh đó sinh lại toàn bộ 187 mục và có thể đổi các kiểm tra không liên quan.

Độ phủ inline: `pnpm sync:coverage` báo 325 file upstream có từ 15 dòng fork trở lên mà không kiểm tra nào gọi tên (trước audit: 326). Đây là chỗ mà một lần "lấy bản upstream" có thể làm mất tính năng mà `sync:contract` không thấy.

## 6. Phát hiện

### 6.1 Mất tính năng

**Web local-path form (`local-path-folder-entry`).** Commit `f07fd5b3b9` (2026-10-28) thêm `LocalPathForm`, một form để gắn thư mục cục bộ bằng đường dẫn tuyệt đối trên web. Diễn biến:

- Trước sync #1, `project-resources-section.tsx` có 2 tham chiếu tới `LocalPathForm`.
- Merge `e4f7bf2adb` (sync #1, 2026-11-22) không còn tham chiếu nào. Kết quả merge khác bản upstream của file 73 dòng thêm và 1 dòng bớt, và không có form. Bản upstream của file không có form này.
- Sync #7 (`e85359b035`) đưa vào `a2a7d8c7a6`, viết lại màn hình Resources, nhưng không gắn lại form.
- Trước audit không có kiểm tra nào bắt được việc mất này. Ledger ghi sync #7 là không mất tính năng, và dòng sync #1 để trống.

Phạm vi: desktop vẫn có bộ chọn thư mục gốc (`desktopMode`). Chỉ mất lối nhập đường dẫn trên web.

Trạng thái: kiểm tra `matches` trên `LocalPathForm` đỏ có chủ đích. Khôi phục bằng cách render `LocalPathForm` trong `project-resources-section.tsx`. Đó là thay đổi sản phẩm, nằm ngoài phạm vi audit.

68 tính năng hợp đồng còn lại đều đạt. Tám mục inline hỏng vì đổi tên (mục 5) đã được sửa; đó không phải mất tính năng.

### 6.2 Tên cũ trong hợp đồng

- Mười hai kiểm tra inline (mục 5) dùng `multica` ở đường dẫn hoặc chữ đã đổi.
- Trường `why` của `delegora-display-name` ghi "identifiers keep multica". Đã sửa theo [fork-branding.md](../../fork-branding.md): CLI, biến môi trường và npm scope là `delegora`. Repository, module owner và giá trị lưu trữ vẫn là `multica`.

### 6.3 Kiểm tra yếu đã siết

Các kiểm tra sau đã được siết hoặc bổ sung trong audit. Không kiểm tra nào bị bỏ đi, và không kiểm tra nào bị làm dễ hơn để qua.

- `company`: `matches` trên `server/cmd/server/router.go` với mẫu `company` (khớp bất kỳ chữ nào trong file). Đổi thành `matches` trên `router_fork.go` với mẫu `/api/company/setup`.
- `vi-locale`: mẫu `\bvi\b` khớp cả dòng import. Đổi thành `\n\s*vi,\n`, khớp dòng đăng ký trong object locale.
- `blue-white-default-theme`: mẫu `version: 1` khớp mọi chỗ có chữ đó. Đổi thành khối migrate của store giao diện.
- Bổ sung: cờ CLI `auto-merge` vào `worktree-auto-merge` (đường dẫn `server/cmd/delegora/`); bốn file fork vào `durable-state`; `docker/knowledge/weknora` vào `knowledge-weknora`; `server/internal/staffdeletion` vào `platform-deletion-legal-hold`.
- `delegora-display-name`: sửa trường `why` (mục 6.2).

### 6.4 Tài liệu lệch với đoạn mã

- [runbook.md](runbook.md), mục "Quy tắc đã chốt", ghi "binary, biến môi trường giữ `multica`". [spec.md](spec.md), mục 1, có câu tương tự. Mã và [fork-branding.md](../../fork-branding.md) hiện nay ghi `delegora` cho binary và biến môi trường (commit `2f0ccc5d9e`). Chưa sửa hai tài liệu này. Cần quyết định trước khi viết lại quy tắc.

## 7. Chưa xác minh và phạm vi chưa phủ

- **Hành vi chưa chạy.** Kiểm tra là tĩnh. Ví dụ "trial 7 ngày" được xác nhận bằng hằng số `SignupDays = 7`. Test Go và TypeScript của các tính năng không được chạy trong audit này.
- **Ứng dụng di động.** `apps/mobile/lib` là thư mục upstream, fork thêm một số file. Chưa đăng ký.
- **Tính năng upstream mà fork sửa.** Squad, project access, billing gốc, tích hợp channel, scheduler và connectedapps là code upstream. Fork chỉ sửa một phần. Phần sửa được bao phủ bởi mục inline (mục 5), không bởi tính năng riêng.
- **Commit chưa gán.** 450 trong 1394 commit không chạm đường dẫn đăng ký. Đa số là test và tài liệu. Phần còn lại chạm mã dùng chung và không được đọc từng commit.
- **Thư mục nhỏ chưa đăng ký.** `examples/`, `.delegora/`, `.agents/` và các thay đổi i18n chung.
- **Gắn commit theo đường dẫn.** Số commit của mỗi tính năng là commit chạm đường dẫn, không phải commit theo chủ đề. Số này chỉ dùng để so sánh mức độ hoạt động.

## 8. Giả định

- ASSUMPTION: "điểm rẽ nhánh" là cha của commit fork đầu tiên (`d7d1831fcf`). Merge-base (`78fb71705e`) cũng được nêu ở mục 2.
- ASSUMPTION: "chỉ có ở fork" nghĩa là đường dẫn không có trên `upstream/main` ở HEAD. Các file `server/cmd/delegora/*` là đổi tên từ `server/cmd/multica/*`, nên được tính là chỉ có ở fork.
- ASSUMPTION: 12 kiểm tra inline hỏng là do đổi tên. Đã xác nhận: sau khi đổi, `pnpm sync:contract` đạt cho cả 12.
- ASSUMPTION: "sync gây mất" của local-path form là sync #1. Kết luận dựa trên lịch sử file trên nhánh chính, không dựa trên bản ghi của người giải conflict.
- ASSUMPTION: tài liệu viết tiếng Việt, theo quy ước của thư mục.

## 9. Lệnh đã chạy và kết quả

| Lệnh | Kết quả |
|---|---|
| `git fetch origin main`, `git fetch upstream main` | Thành công. `origin/main` và HEAD đều là `3383249bbb`. `upstream/main` là `492bea2ee6`. |
| `pnpm sync:contract`, trước audit | `12 of 412 checks failed`. Cả 12 là kiểm tra inline. |
| `pnpm sync:contract`, sau audit | `13 of 555 checks failed`: 1 local-path, 12 inline đổi tên. |
| `node --test scripts/sync/*.test.mjs`, trước audit | Bản trước ghi "57 đạt, 0 hỏng" là sai. Test `the real contract is green` đã đỏ trên HEAD vì 12 kiểm tra inline (cùng `fork-inline.json`). |
| `node --test scripts/sync/*.test.mjs`, sau audit | 56 đạt, 1 hỏng: `the real contract is green on this checkout`, do kiểm tra local-path. |
| `node --test scripts/sync/*.test.mjs`, sau sửa inline và `sync:register` | 60 đạt, 1 hỏng (cùng test, do local-path), trên 61 test. |
| `pnpm sync:contract`, sau sửa inline và `sync:register` | `1 of 556 checks failed`: local-path. |
| `pnpm sync:coverage`, trước và sau | 326 và 325 file upstream chưa được kiểm tra nào gọi tên. |
| Kiểm tra đột biến cho 78 kiểm tra `matches` | 77 đạt trên cây và đỏ khi xóa phần khớp. 1 đỏ sẵn (local-path). 0 vô hiệu. |
| `git diff --check -- scripts docs` | Sạch. |

Các lệnh trên đều chạy trong worktree này. Tệp tạm dùng để đo nằm ngoài worktree và đã xóa.

## 10. Việc chưa làm

Các việc dưới đây nằm ngoài phạm vi audit. Mỗi việc cần quyết định của chủ sở hữu.

1. Khôi phục web local-path form: render `LocalPathForm` trong `project-resources-section.tsx`. Sau đó `local-path-folder-entry` đạt.
2. Đã làm: đổi 8 mục inline hỏng sang đường dẫn và mẫu mới (mục 5).
5. Nối `pnpm sync:register --check` vào CI. Cần quyết định vì sẽ chặn PR chưa đăng ký.
3. Sửa quy tắc tên trong [runbook.md](runbook.md) và [spec.md](spec.md) cho khớp [fork-branding.md](../../fork-branding.md) (mục 6.4).
4. Chạy test hành vi của các tính năng mới đăng ký. Audit này chỉ kiểm tra tĩnh (mục 7).

## 11. Đăng ký tự động cho tính năng mới

`pnpm sync:register` (`scripts/sync/register.mjs`) so cây làm việc với `origin/main` và ghi kiểm tra còn thiếu:

- File mới không phải test, locale hay tài liệu, và chưa được kiểm tra nào gọi tên: thêm mục `file:<đường dẫn>` với kiểm tra `exists` vào `fork-contract.json`.
- File có sẵn mà có từ 15 dòng sửa trở lên không được kiểm tra nào gọi tên: thêm mục `inline:<đường dẫn>` vào `fork-inline.json`, theo cùng cách `sync:coverage` sinh kiểm tra. Lệnh chỉ nối thêm, không sinh lại file.
- `pnpm sync:register --check` không ghi gì và thoát 1 khi còn thiếu.

Giới hạn: trường `why` của mục tự động là văn bản chung, nên người thêm tính năng cần sửa thành lý do cụ thể. Kiểm tra tự sinh cho file sửa dựa trên dòng khai báo hoặc dòng dài nhất, nên phải rà lại trước khi commit. Lệnh chưa chạy trong CI.

## Rà soát độc lập lần 2 (2026-12-01)

Rà soát này dựng lại danh sách tính năng từ commit và mã. Kết quả audit ở các mục trên chỉ dùng làm đầu mối để kiểm tra lại. Tính năng được rút ra từ đường dẫn file và nội dung commit. Kiểm tra vẫn là tĩnh: không chạy test hành vi của từng tính năng (xem mục "Phát hiện mở").

### Mốc và phạm vi

| Mốc | Giá trị | Ghi chú |
|---|---|---|
| `origin/main` và HEAD | `3383249bbb` | Trùng nhau, không có commit chênh. |
| `upstream/main` | `1d46981130` | Đã `git fetch upstream main` trong lần này. Có 46 commit upstream chưa có trong `origin/main`. Mốc `492bea2ee6` của audit trên đã cũ. |
| Điểm rẽ nhánh dùng | `d7d1831fcf` | Cha của commit fork đầu tiên `f07fd5b3b9` (2026-10-28). `d7d1831fcf` là tổ tiên của `upstream/main`, nên là commit upstream. Mọi commit fork-only đều là hậu duệ của nó. |
| Merge base với upstream | `78fb71705e` | Commit upstream của sync #9. Commit upstream từ `d7d1831fcf` đến đây (1190 commit) có trong cả hai nhánh. |
| Tập fork-only | `upstream/main..origin/main` | Trùng tập `78fb71705e..origin/main`: hai tập có cùng 1514 commit, đã đối chiếu từng hash. |

Lý do chọn: tập fork-only là đúng phần fork sở hữu. Các commit upstream nằm giữa `d7d1831fcf` và `78fb71705e` không được tính là công việc của fork, dù chúng là tổ tiên chung. Merge commit (120) không được tính là commit công việc. Công việc của chúng nằm trong các commit không phải merge mà chúng gộp vào.

### Số liệu

- Commit fork-only: 1514 (1394 commit không phải merge, 120 merge).
- Tác giả của commit fork-only: TuPK 1366 và TUPK 28 trong 1394 commit không phải merge. Không có tác giả nào là tác giả upstream.
- File chỉ có ở fork (đường dẫn không có trên `upstream/main`): 8609. Trong đó 8400 file mới và 209 file đổi tên từ đường dẫn upstream (148 từ `server/cmd/multica` sang `server/cmd/delegora`, 10 từ `deploy/helm/multica`, 10 từ `packages/views/workflows`, phần còn lại là file khác).
- File upstream fork đã sửa (so với merge base `78fb71705e`): 5121 file sửa, 289 file xóa. Trong các file sửa có 96456 dòng thêm và 46819 dòng xóa. Đếm dòng bằng `git diff --numstat`.
- Commit không phải merge đã gán vào ít nhất một tính năng: 1051. Commit không phải tính năng: 343. Commit chưa xếp: 0.
- Tính năng: 119 (mỗi tính năng có ít nhất một kiểm tra cụ thể sau lần này).
- Hợp đồng: 70 tính năng và 241 kiểm tra trước lần này; 113 tính năng và 376 kiểm tra sau lần này. Mục inline không đổi: 187 mục, 315 kiểm tra.

### Phương pháp

- Mỗi commit không phải merge được đọc bằng `git log --no-merges --name-only`. Kết quả nằm trong bảng TSV ngoài repo (`fork-only-commits.tsv`, `commit-features.tsv`).
- Tính năng là một nhóm quy tắc đường dẫn: thư mục, file, hoặc regex với đường dẫn. Commit thuộc tính năng nào thì có file khớp quy tắc của tính năng đó. Một commit có thể thuộc nhiều tính năng, nên tổng số theo tính năng lớn hơn 1051.
- Commit chỉ chạm test, tài liệu, bản dịch, file sinh tự động, hoặc cấu hình CI được xếp vào danh sách không phải tính năng. Các commit còn lại không khớp quy tắc nào được xếp tay; 77 commit như vậy có lý do ghi trong `manual.json` (ngoài repo) và tóm tắt ở mục "Commit không phải tính năng".
- Commit đổi tên `server/cmd/multica/*` và `packages/views/workflows/*` được đối chiếu theo đường dẫn mới trước khi khớp quy tắc.
- Mức cụ thể của kiểm tra: `exists` và `nonEmptyDir` là cụ thể nếu đường dẫn không có trên `upstream/main`. `matches` và `lacks` là cụ thể nếu mẫu có định danh từ 4 ký tự trở lên. Kiểm tra còn lại được ghi là yếu.
- Trạng thái "trước" là cây làm việc trước khi sửa trong lần này (đã gồm các mục do audit trên thêm). Cột "đăng ký gốc" là `origin/main` (contract và inline).

### Bảng tính năng

Cột "Commit" là số commit không phải merge chạm đường dẫn của tính năng. Cột "Tệp" là số file fork-only và số file upstream khớp quy tắc. Cột "Kiểm tra" là số kiểm tra cụ thể và số kiểm tra yếu, lấy từ cả contract và inline. Cột "Kết quả" là kết quả trên cây làm việc sau lần này.

| Tính năng | Mô tả (từ mã, tiếng Anh) | Commit | Tệp fork-only / tệp upstream khớp | Kiểm tra cụ thể / yếu | Trước → sau (lần này) | Đăng ký gốc (origin/main) | Kết quả |
|---|---|---|---|---|---|---|---|
| `billing-server` | Stripe billing handlers, order API, plan and seat limits in the server. | 24 | 48 / 6 | 3 / 2 | cụ thể → cụ thể | có | đạt |
| `billing-ui` | Billing tab, return pages, billing and money helpers, limit-recovery dialog in the web and desktop UI. | 18 | 30 / 28 | 8 / 4 | cụ thể → cụ thể | có | đạt |
| `entitlement` | Entitlement rules: the union of upstream's and the fork's plan rules. | 6 | 4 / 12 | 1 / 1 | yếu → cụ thể | có | đạt |
| `entitlement-fork-gates` | Fork plan gates and their normalisation. | 1 | 1 / 0 | 4 / 0 | cụ thể → cụ thể | có | đạt |
| `trial-signup-period` | Trial length assigned at public signup. | 1 | 2 / 0 | 1 / 0 | cụ thể → cụ thể | không | đạt |
| `trial-expired-gate` | Blocks an expired-trial account except for profile, billing and workspace list. | 2 | 8 / 0 | 4 / 0 | cụ thể → cụ thể | không | đạt |
| `trial-extension` | Human-only endpoint that extends user trials, in the workspace API and platform console. | 2 | 3 / 0 | 3 / 0 | cụ thể → cụ thể | không | đạt |
| `signup-approval` | Public signups wait for operator approval; the approval gate guards user routes. | 7 | 7 / 0 | 7 / 0 | cụ thể → cụ thể | không | đạt |
| `platform-management` | Platform console server, its command, config, DB layer, schema checks, backfills and the contract test data. | 132 | 257 / 0 | 3 / 0 | cụ thể → cụ thể | có | đạt |
| `platform-staff-console` | Staff console SPA, staff access rules and staff routes. | 83 | 126 / 0 | 3 / 0 | cụ thể → cụ thể | không | đạt |
| `platform-tenants-users-workspaces` | Operator actions on tenants, users and workspaces (deactivate, remove member, MFA reset). | 12 | 24 / 0 | 3 / 0 | cụ thể → cụ thể | không | đạt |
| `platform-billing-orders` | Orders, invoices, e-invoices and payment notices managed by the platform. | 38 | 110 / 0 | 5 / 0 | cụ thể → cụ thể | không | đạt |
| `platform-plans-pricing` | Plans, pricing table and scheduled price changes managed on the platform. | 22 | 40 / 0 | 3 / 0 | cụ thể → cụ thể | không | đạt |
| `platform-subscriptions-seats` | Workspace subscriptions, entitlements and seat operations on the platform. | 38 | 67 / 0 | 3 / 0 | không có → cụ thể (mới) | không | đạt |
| `platform-usage-ai-cost` | AI cost and usage per workspace, daily usage and quota. | 13 | 26 / 0 | 4 / 0 | cụ thể → cụ thể | không | đạt |
| `platform-accounts-approvals` | Account requests, member requests and quota requests with approve and cancel paths. | 14 | 45 / 0 | 5 / 0 | cụ thể → cụ thể | không | đạt |
| `platform-deletion-legal-hold` | Deletion requests with retry, and legal holds that stop deletions until released. | 27 | 47 / 0 | 5 / 0 | cụ thể → cụ thể | không | đạt |
| `platform-audit-export` | Platform audit events and their export. | 44 | 15 / 0 | 2 / 0 | cụ thể → cụ thể | không | đạt |
| `platform-auth-mfa` | Platform staff authentication, sessions and MFA. | 31 | 25 / 0 | 3 / 0 | cụ thể → cụ thể | không | đạt |
| `platform-accounts-workspace-state` | Account and workspace state checks, account export, consent and account guard on the platform. | 10 | 13 / 0 | 5 / 0 | không có → cụ thể (mới) | không | đạt |
| `company` | Company floor plan, board dialog, company state, templates, export and scale handlers. | 132 | 197 / 2 | 5 / 0 | cụ thể → cụ thể | có | đạt |
| `company-setup` | Company setup creates the Secretary without a runtime, and resumes paused autopilots once a Secretary runtime binds. | 11 | 2 / 0 | 4 / 0 | cụ thể → cụ thể | không | đạt |
| `company-office-floors` | Office floors, squad seats, floor chief and the agent home squad. | 9 | 33 / 0 | 3 / 0 | không có → cụ thể (mới) | không | đạt |
| `secretary-router` | Routes each Secretary chat turn to a kind of request and runs the reply. | 9 | 3 / 0 | 3 / 0 | cụ thể → cụ thể | không | đạt |
| `secretary-guardrails` | Request caps, reply gate, read scope, directive authority and the org map that the Secretary follows. | 14 | 13 / 0 | 3 / 0 | không có → cụ thể (mới) | không | đạt |
| `briefs-and-digest` | Daily briefs (inquiry, feedback, push, catch-up) and the workspace digest with its budget. | 38 | 77 / 0 | 4 / 0 | không có → cụ thể (mới) | không | đạt |
| `channel-actions-and-notifiers` | Slack, Lark, Telegram, DingTalk and WeCom notifiers, button actions and commands, brief push over the channel. | 23 | 35 / 478 | 21 / 0 | cụ thể → cụ thể | có | đạt |
| `notification-fork-listeners` | Brief-ready notifications and the mention visibility filter. | 6 | 2 / 1 | 3 / 0 | cụ thể → cụ thể | có | đạt |
| `squad-kitviet-content` | Kit Viet squad packs, templates, quickstart, floors, extensions and update flow in core and the squad quickstart modal. | 86 | 52 / 0 | 5 / 0 | cụ thể → cụ thể | không | đạt |
| `squad-management-ui` | Squad detail controls: sources, workflows, capabilities, model, runtime and thinking selects, pick dialog, trial run. | 20 | 23 / 8 | 5 / 0 | cụ thể → cụ thể | có | đạt |
| `squad-handoff-fork` | Squad handoff rules and the handoff section on issues. | 9 | 17 / 3 | 2 / 0 | cụ thể → cụ thể | không | đạt |
| `squad-charter-and-routines` | Squad charter, routines, attention, planning workflow and autopilot holds for squads. | 16 | 37 / 0 | 4 / 0 | không có → cụ thể (mới) | không | đạt |
| `squad-skills-and-packs` | Squad skills, plugin catalog, pack install, squad sources and directory. | 39 | 68 / 4 | 3 / 0 | cụ thể → cụ thể | có | đạt |
| `autonomy-envelope-hooks` | Squad autonomy envelope, widened when the boss sets a level outside it. | 5 | 5 / 0 | 2 / 0 | cụ thể → cụ thể | có | đạt |
| `flow-engine` | Flow engine and flow draft authoring: graph engine, draft and publish, runs, trial runs, insights, packs, and the desktop and web designer. | 48 | 169 / 18 | 5 / 0 | cụ thể → cụ thể | không | đạt |
| `room-workflows` | Room-based issue workflows: steps, transitions, handler steps, squad active workflows, workflow designer and manage UI. | 58 | 163 / 15 | 13 / 4 | cụ thể → cụ thể | có | đạt |
| `issue-run-queue` | Queue order for backlog issues: runs start in queue order and an issue can run after another. | 15 | 15 / 0 | 4 / 0 | không có → cụ thể (mới) | không | đạt |
| `issue-lifecycle-guards` | Sub-issue close guard, unmoved-run detection and issue limits. | 12 | 5 / 0 | 3 / 0 | không có → cụ thể (mới) | không | đạt |
| `issue-run-transcript-and-wakeup` | Agent run transcript button and panel, wakeup instruction, run outcome and wakeup CLI. | 5 | 10 / 0 | 3 / 0 | không có → cụ thể (mới) | không | đạt |
| `project-assignee-access` | Assignee-based access for restricted projects, and their visibility rules. | 12 | 17 / 6 | 3 / 0 | không có → cụ thể (mới) | không | đạt |
| `dashboard-hidden-projects` | Usage queries exclude hidden (private) projects on top of upstream's squad scope. | 2 | 0 / 2 | 2 / 0 | cụ thể → cụ thể | có | đạt |
| `local-path-folder-entry` | Web entry that attaches a local directory by typing an absolute path. | 3 | 1 / 1 | 2 / 0 | cụ thể → cụ thể | không | đỏ (có chủ đích, local-path) |
| `worktree-auto-merge` | Opt-in merge of finished worktree runs into the checked-out branch. | 16 | 2 / 2 | 6 / 0 | cụ thể → cụ thể | có | đạt |
| `agent-runtime-fork-options` | DenyBuildSkills and the lane-aware local path locker in the daemon. | 7 | 1 / 2 | 2 / 0 | cụ thể → cụ thể | có | đạt |
| `project-docs-context` | Ingests project docs through the daemon and makes them knowledge context for runs. | 3 | 9 / 0 | 3 / 0 | không có → cụ thể (mới) | không | đạt |
| `agent-instruction-revisions` | Revision history of agent instructions with restore. | 5 | 14 / 0 | 3 / 0 | không có → cụ thể (mới) | không | đạt |
| `agent-instruction-templates` | Agent instruction templates and the template picker. | 33 | 5 / 0 | 1 / 0 | cụ thể → cụ thể | không | đạt |
| `agent-packs` | Pack service (detection, attestations), core packs package and pack install. | 9 | 95 / 0 | 2 / 0 | cụ thể → cụ thể | không | đạt |
| `publish-channels` | Publish channels (Ayrshare client), attempts and the publish settings tab. | 6 | 31 / 4 | 2 / 0 | cụ thể → cụ thể | không | đạt |
| `goals` | Goals, key results, goal math and planning cycles. | 5 | 29 / 0 | 3 / 0 | cụ thể → cụ thể | không | đạt |
| `governance-and-budget` | Governance pages, governance health and actors, budget handler and budget gate. | 34 | 119 / 0 | 5 / 0 | cụ thể → cụ thể | không | đạt |
| `approval-policies` | Approval policy records, policy review and proposal policy decisions. | 6 | 14 / 0 | 3 / 0 | không có → cụ thể (mới) | không | đạt |
| `org-change-and-probation` | Org change applications, org map, probation and their scheduled job. | 14 | 23 / 0 | 4 / 0 | không có → cụ thể (mới) | không | đạt |
| `metrics-and-reviews` | Metrics and metric webhooks, scorecards, reviews, retros and the operating review. | 19 | 77 / 31 | 1 / 0 | cụ thể → cụ thể | có | đạt |
| `proposals-digest-initiatives` | Proposals (handlers, services, kinds), the digest and initiative builds. | 62 | 66 / 0 | 4 / 0 | cụ thể → cụ thể | không | đạt |
| `initiative-lifecycle` | Initiative records, stage events, gates, operate and sweep job. | 22 | 36 / 0 | 4 / 0 | không có → cụ thể (mới) | không | đạt |
| `knowledge-weknora` | Knowledge base backed by WeKnora: provisioning, reads, drafts, wiki, upload and eval. | 41 | 251 / 0 | 6 / 0 | cụ thể → cụ thể | không | đạt |
| `hub-knowledge-pipeline-governance` | Hub sources and items, hub sync, pipeline and governance modules. | 32 | 219 / 18 | 6 / 0 | cụ thể → cụ thể | có | đạt |
| `research-litscout-salescollect` | Research settings and the litscout and salescollect services. | 7 | 73 / 0 | 3 / 0 | cụ thể → cụ thể | không | đạt |
| `catalog` | Squads, skills (builtin, marketing, kwp, starter), workflows, agents, collections, companies and bundles. | 21 | 2078 / 0 | 5 / 0 | cụ thể → cụ thể | có | đạt |
| `catalog-kitviet-packs` | Kit Viet sources, domains, skillsets and packs in the catalog and the catalog build scripts. | 11 | 928 / 0 | 5 / 0 | cụ thể → cụ thể | không | đạt |
| `marketing-workspace` | Marketing content plan, assets and posting CLI. | 1 | 10 / 0 | 1 / 0 | cụ thể → cụ thể | không | đạt |
| `eval-and-e2e-suites` | Eval tasks and the fork's platform, durable and secretary end-to-end suites. | 6 | 48 / 0 | 5 / 0 | cụ thể → cụ thể | không | đạt |
| `durable-state` | Durable outcomes, intents, attention, track record and actor wiring: core and view packages and server services. | 99 | 289 / 0 | 8 / 0 | cụ thể → cụ thể | không | đạt |
| `durable-effect-log-sources` | Each source of a consequence writes one effect event, and blocked effects return a policy error. | 27 | 41 / 15 | 10 / 0 | cụ thể → cụ thể | có | đạt |
| `durable-effect-policy` | Effect policy overrides, store and the CLI effect command. | 9 | 9 / 0 | 3 / 0 | không có → cụ thể (mới) | không | đạt |
| `durable-realtime-notices` | Durable state changes publish outcome, effect intent, attention and track record events. | 20 | 4 / 1 | 10 / 0 | cụ thể → cụ thể | có | đạt |
| `durable-ocf-adapter` | Reference adapter of the OCF worker protocol and the company OCF handlers. | 10 | 9 / 0 | 1 / 0 | cụ thể → cụ thể | không | đạt |
| `durable-shadow-evaluation` | Shadow agents and shadow pairs run in parallel with their primary, with judgements and shadow jobs. | 22 | 35 / 0 | 3 / 0 | không có → cụ thể (mới) | không | đạt |
| `durable-jury-panels` | Jury panels that verify an outcome criterion, with asker and reads services and their scheduler job. | 7 | 12 / 0 | 4 / 0 | không có → cụ thể (mới) | không | đạt |
| `durable-principal-model` | Principal profiles, traits, delegation, decision predictions and their learning job. | 16 | 31 / 0 | 3 / 0 | không có → cụ thể (mới) | không | đạt |
| `durable-seats-and-reach` | Seat offers, seat dossiers, reach snapshots and their scheduler jobs. | 16 | 27 / 0 | 3 / 0 | không có → cụ thể (mới) | không | đạt |
| `durable-necessity-test` | Necessity tests for a seat or squad, with routes and their scheduler job. | 6 | 8 / 0 | 3 / 0 | không có → cụ thể (mới) | không | đạt |
| `durable-attestation` | Attestation of outcomes and issues, with the attestation CLI. | 6 | 6 / 0 | 3 / 0 | không có → cụ thể (mới) | không | đạt |
| `telemetry-removal` | Upstream telemetry calls are replaced by a no-op shim. | 2 | 2 / 0 | 2 / 0 | cụ thể → cụ thể | không | đạt |
| `fork-feature-flags` | Fork feature-flag keys and their tests. | 5 | 3 / 0 | 2 / 0 | không có → cụ thể (mới) | không | đạt |
| `identity-sso-mfa-tenancy` | SSO, MFA, tenant and member-group server packages and their handlers. | 41 | 74 / 13 | 5 / 0 | cụ thể → cụ thể | không | đạt |
| `account-privacy-self-service` | Self-service consent, data export, deletion requests and sessions for the signed-in account. | 17 | 30 / 0 | 5 / 0 | không có → cụ thể (mới) | không | đạt |
| `workspace-access-guards` | Account guard, PAT restrictions, viewer role, guest role, rate limit and MFA-pending guard. | 12 | 14 / 0 | 4 / 0 | không có → cụ thể (mới) | không | đạt |
| `workspace-lifecycle` | Workspace export, deletion, guard, provisioning and policy server packages. | 29 | 56 / 0 | 5 / 0 | cụ thể → cụ thể | không | đạt |
| `workspace-legal-hold` | Legal hold on the server: stops workspace deletion while a hold is active. | 4 | 4 / 0 | 2 / 0 | không có → cụ thể (mới) | không | đạt |
| `member-and-account-provisioning` | Member provisioning and staff-change jobs, and account provisioning. | 6 | 8 / 0 | 2 / 0 | không có → cụ thể (mới) | không | đạt |
| `audit-store` | Audit storage, actions, audit events and the audit log tab. | 14 | 36 / 0 | 3 / 0 | cụ thể → cụ thể | không | đạt |
| `usage-snapshot` | Usage snapshots and their nightly scheduler job. | 5 | 7 / 0 | 1 / 0 | cụ thể → cụ thể | không | đạt |
| `cli-device-login` | delegora login uses a device code; the token is issued only after a person approves it. | 2 | 11 / 0 | 4 / 0 | cụ thể → cụ thể | không | đạt |
| `runtime-quickstart` | Runtime quickstart requests: bundle and install of the quickstart for a runtime. | 7 | 13 / 0 | 4 / 0 | không có → cụ thể (mới) | không | đạt |
| `web-engine-runtime` | Web engine runtime: daemon web engine, runtime web engine handler and the squad web engine card. | 3 | 4 / 0 | 3 / 0 | không có → cụ thể (mới) | không | đạt |
| `runtime-guard` | Runtime guard package that checks runtime state before it runs work. | 4 | 2 / 0 | 1 / 0 | không có → cụ thể (mới) | không | đạt |
| `issue-realtime-and-status` | Issue status transition records and clock defaults. | 6 | 16 / 4 | 2 / 0 | không có → cụ thể (mới) | không | đạt |
| `log-redaction` | Structured log redaction helper. | 2 | 2 / 3 | 1 / 0 | không có → cụ thể (mới) | không | đạt |
| `storage-object-store` | Local and S3 object storage for the hub, and storage integration tests. | 1 | 5 / 8 | 6 / 0 | cụ thể → cụ thể | có | đạt |
| `inbox-audience` | Audience filter for inbox items. | 2 | 1 / 0 | 1 / 0 | không có → cụ thể (mới) | không | đạt |
| `squad-leader-wake` | Squad leader wakes itself when its work is ready. | 1 | 1 / 0 | 1 / 0 | không có → cụ thể (mới) | không | đạt |
| `settings-tabs` | Settings uses the fork's Tabs-based SettingsViewTabs and the fork's tabs. | 9 | 7 / 1 | 1 / 0 | cụ thể → cụ thể | có | đạt |
| `blue-white-default-theme` | Blue White is the default appearance, also in dark mode, with a persisted-state migration. | 12 | 0 / 30 | 4 / 0 | cụ thể → cụ thể | có | đạt |
| `vi-locale` | Vietnamese locale, fork-only, covering every English key. | 29 | 39 / 31 | 2 / 1 | cụ thể → cụ thể | có | đạt |
| `delegora-display-name` | Display text, CLI binary, env vars and npm scope are Delegora; Delegora brand components. | 21 | 78 / 2 | 4 / 0 | cụ thể → cụ thể | có | đạt |
| `excluded-ee-code` | server/ee and packages/ee are excluded for licence reasons. | 0 | 0 / 0 | 2 / 0 | cụ thể → cụ thể | có | đạt |
| `dev-full-build-mode` | make dev-full serves the built web app by default and starts fork services. | 54 | 1 / 5 | 6 / 0 | cụ thể → cụ thể | có | đạt |
| `landing-deploy` | Landing deployment: nginx config, compose file and Dockerfile. | 18 | 93 / 0 | 3 / 0 | cụ thể → cụ thể | không | đạt |
| `pixtuoid-and-landing` | Office renderer crates, site and tooling for the pixtuoid office. | 5 | 1462 / 0 | 2 / 0 | cụ thể → cụ thể | có | đạt |
| `office-renderer-integrations` | Raycast extension and pixtuoid site, plus the company office worker. | 3 | 141 / 0 | 3 / 0 | cụ thể → cụ thể | không | đạt |
| `web-dashboard-routes` | Web routes for company, governance, hub, knowledge, pipeline and workflow pages. | 9 | 8 / 17 | 4 / 0 | không có → cụ thể (mới) | không | đạt |
| `editor-attachments` | Attachable textarea, local editor uploads, diff view and chat conversation component. | 12 | 7 / 220 | 3 / 0 | không có → cụ thể (mới) | không | đạt |
| `mobile-sso-and-mfa` | Mobile SSO handoff, SSO errors and completion screen, MFA screen. | 3 | 8 / 0 | 3 / 0 | không có → cụ thể (mới) | không | đạt |
| `mobile-trial-and-workspace-access` | Mobile trial state, trial popup, workspace access store and write-access notice, plan-limit copy. | 3 | 14 / 0 | 3 / 0 | không có → cụ thể (mới) | không | đạt |
| `mobile-error-handling` | Mobile API error, auth error and query retry helpers. | 1 | 4 / 0 | 2 / 0 | không có → cụ thể (mới) | không | đạt |
| `cli-company-and-secretary` | delegora company, company map, company usage and secretary subcommands. | 8 | 5 / 0 | 3 / 0 | không có → cụ thể (mới) | không | đạt |
| `cli-knowledge-and-sales` | delegora knowledge, research and sales subcommands. | 8 | 8 / 0 | 3 / 0 | không có → cụ thể (mới) | không | đạt |
| `cli-squad` | delegora squad subcommands, squad directory and squad handoff. | 5 | 4 / 0 | 3 / 0 | không có → cụ thể (mới) | không | đạt |
| `cli-project-local-path` | delegora project subcommand with the auto-merge flag and local path handling. | 3 | 4 / 0 | 1 / 0 | cụ thể → cụ thể | không | đạt |
| `cli-fork-config-and-issue` | Fork additions inside upstream CLI commands (issue queue, chat reply, daemon shutdown result, agent copy, main). | 25 | 5 / 0 | 9 / 0 | cụ thể → cụ thể | không | đạt |
| `sync-tooling` | Upstream-sync tooling: brand and JSON merge drivers, contract, coverage, register and the sync scripts. | 34 | 31 / 2 | 4 / 0 | cụ thể → cụ thể | có | đạt |
| `fork-routes` | Fork routes registered in router_fork.go and the route table. | 112 | 2 / 1 | 5 / 0 | cụ thể → cụ thể | có | đạt |
| `fork-api-client` | Fork API methods in client.fork.ts (seam S4). | 63 | 1 / 1 | 2 / 0 | cụ thể → cụ thể | có | đạt |
| `fork-api-schemas` | Fork response schemas in schemas.fork.ts. | 52 | 1 / 1 | 2 / 0 | cụ thể → cụ thể | có | đạt |
| `fork-issue-handlers` | Workflow choice and batch rules for issues in issue_fork.go (seam S2). | 31 | 2 / 1 | 3 / 0 | cụ thể → cụ thể | có | đạt |
| `fork-index-cleanups` | Fork concurrent-index cleanup entries. | 7 | 1 / 0 | 2 / 0 | cụ thể → cụ thể | có | đạt |
| `ops-scripts` | Deploy preflight and deploy script, stack stop, worktree database helper and the test-database guard. | 16 | 5 / 6 | 4 / 0 | không có → cụ thể (mới) | không | đạt |

### Tính năng thêm và tăng cường trong lần này

43 tính năng mới, trước đó không có kiểm tra nào trên file của chúng. Mỗi tính năng có kiểm tra cụ thể trên file hoặc thư mục chỉ có ở fork, hoặc kiểm tra mẫu trên một ký hiệu:

- `platform-subscriptions-seats`: `nonEmptyDir platform-management/internal/subscription`, `nonEmptyDir platform-management/internal/seat`, `nonEmptyDir platform-management/internal/entitlement`
- `platform-accounts-workspace-state`: `nonEmptyDir platform-management/workspacestate`, `nonEmptyDir platform-management/accountguard`, `nonEmptyDir platform-management/consent`, `nonEmptyDir platform-management/accountexport`, `nonEmptyDir platform-management/internal/workspacestatus`
- `company-office-floors`: `exists server/internal/service/floor_chief.go`, `exists server/migrations/600_agent_office_room.up.sql`, `exists server/migrations/601_office_floor.up.sql`
- `secretary-guardrails`: `matches server/internal/service/directive_authority.go`, `matches server/internal/service/secretary_request_caps.go`, `matches server/internal/handler/secretary_read_scope.go`
- `briefs-and-digest`: `exists server/internal/handler/brief_feedback.go`, `exists server/internal/handler/brief_inquiry.go`, `exists server/cmd/server/brief_push_listeners.go`, `exists server/cmd/delegora/cmd_brief.go`
- `squad-charter-and-routines`: `exists server/internal/handler/squad_charter.go`, `exists server/internal/handler/squad_routine.go`, `exists server/internal/dispatch/squad_leader_self_wake.go`, `exists server/internal/scheduler/jobs_squad_attention.go`
- `issue-run-queue`: `exists server/internal/handler/issue_queue.go`, `exists server/internal/scheduler/jobs_issue_queue.go`, `exists packages/views/issues/components/run-queue-control.tsx`, `exists server/migrations/595_issue_queue_order.up.sql`
- `issue-lifecycle-guards`: `exists server/internal/handler/issue_subissue_close.go`, `exists server/internal/handler/issue_unmoved_run.go`, `exists server/internal/handler/issue_limit.go`
- `issue-run-transcript-and-wakeup`: `exists packages/views/issues/components/agent-run-transcript-button.tsx`, `exists packages/views/issues/components/wakeup-instruction-text.tsx`, `exists server/cmd/delegora/cmd_issue_comment_steer.go`
- `project-assignee-access`: `exists server/internal/handler/project_assignee_access.go`, `exists server/migrations/1002_project_access.up.sql`, `exists server/migrations/1003_guest_flag.up.sql`
- `project-docs-context`: `exists server/internal/daemon/project_docs.go`, `exists server/internal/handler/knowledge_project_docs.go`, `exists server/internal/service/knowledge_project_docs.go`
- `agent-instruction-revisions`: `exists server/internal/handler/instruction_revision.go`, `exists packages/core/agents/instruction-revisions.ts`, `exists packages/views/agents/components/agent-instruction-revisions.tsx`
- `approval-policies`: `exists server/internal/handler/approval_policy.go`, `exists server/internal/service/approval_policy.go`, `exists server/internal/scheduler/jobs_policy_review.go`
- `org-change-and-probation`: `exists server/internal/handler/org_change.go`, `exists server/internal/service/org_change.go`, `exists server/internal/service/probation.go`, `exists server/internal/scheduler/jobs_org_change.go`
- `initiative-lifecycle`: `exists server/internal/handler/initiative.go`, `exists server/internal/service/initiative_gate.go`, `exists server/internal/scheduler/jobs_initiative_sweep.go`, `exists server/cmd/delegora/cmd_initiative.go`
- `durable-effect-policy`: `exists server/internal/handler/durable_effect_policy_fork.go`, `exists server/internal/service/effect_policy_fork.go`, `exists server/migrations/1070_effect_policy_override.up.sql`
- `durable-shadow-evaluation`: `exists server/internal/handler/durable_shadow_fork.go`, `exists server/internal/service/durable_shadow_fork.go`, `exists server/internal/scheduler/jobs_durable_shadow_fork.go`
- `durable-jury-panels`: `exists server/internal/handler/durable_jury_panels_fork.go`, `exists server/internal/service/durable_jury_fork.go`, `exists server/internal/scheduler/jobs_durable_jury_fork.go`, `exists server/migrations/1090_jury_panel.up.sql`
- `durable-principal-model`: `exists server/internal/handler/durable_principal_fork.go`, `exists server/internal/scheduler/jobs_principal_learning_fork.go`, `exists server/cmd/delegora/cmd_principal_fork.go`
- `durable-seats-and-reach`: `exists server/internal/handler/durable_seat_fork.go`, `exists server/internal/handler/durable_reach_fork.go`, `exists server/internal/scheduler/jobs_durable_seat_fork.go`
- `durable-necessity-test`: `exists server/internal/handler/durable_necessity_routes_fork.go`, `exists server/internal/service/durable_necessity_fork.go`, `exists server/internal/scheduler/jobs_durable_necessity_fork.go`
- `durable-attestation`: `exists server/internal/handler/durable_attestation_fork.go`, `exists server/internal/service/durable_attestation_fork.go`, `exists server/cmd/delegora/cmd_attestation_fork.go`
- `fork-feature-flags`: `matches server/internal/featureflags/keys_fork.go`, `exists server/internal/featureflags/keys_fork_test.go`
- `account-privacy-self-service`: `exists server/internal/handler/me_consent.go`, `exists server/internal/handler/me_deletion.go`, `exists packages/core/account/deletion.ts`, `exists packages/views/legal/consent-gate.tsx`, `exists packages/views/account/deletion-gate.tsx`
- `workspace-access-guards`: `exists server/internal/middleware/pat_restriction.go`, `exists server/internal/middleware/workspace_rate_limit.go`, `exists server/internal/auth/account_guard.go`, `exists server/migrations/698_personal_access_token_restrictions.up.sql`
- `workspace-legal-hold`: `exists server/internal/legalhold/legalhold.go`, `exists server/internal/handler/legal_hold.go`
- `member-and-account-provisioning`: `nonEmptyDir server/internal/memberprovision`, `nonEmptyDir server/internal/accountprovision`
- `runtime-quickstart`: `exists server/internal/handler/runtime_quickstart.go`, `nonEmptyDir server/internal/quickstart`, `exists packages/views/runtimes/components/quickstart-section.tsx`, `exists server/cmd/delegora/cmd_quickstart.go`
- `web-engine-runtime`: `exists server/internal/daemon/web_engine.go`, `exists server/internal/handler/runtime_web_engine.go`, `exists packages/views/squads/components/web-engine-card.tsx`
- `runtime-guard`: `nonEmptyDir server/internal/runtimeguard`
- `issue-realtime-and-status`: `exists server/migrations/1041_issue_status_transition.up.sql`, `exists server/migrations/1043_issue_status_transition_to_status_idx.up.sql`
- `log-redaction`: `exists server/pkg/redact/structured.go`
- `inbox-audience`: `exists server/internal/inbox/audience.go`
- `squad-leader-wake`: `exists server/internal/dispatch/squad_leader_self_wake.go`
- `web-dashboard-routes`: `exists apps/web/app/[workspaceSlug]/(dashboard)/company/page.tsx`, `exists apps/web/app/[workspaceSlug]/(dashboard)/hub/page.tsx`, `exists apps/web/app/[workspaceSlug]/(dashboard)/knowledge/page.tsx`, `exists apps/web/features/auth/post-auth-redirect.ts`
- `editor-attachments`: `exists packages/views/editor/attachable-textarea.tsx`, `exists packages/views/editor/use-local-editor-uploads.ts`, `exists packages/views/common/diff-view.tsx`
- `mobile-sso-and-mfa`: `exists apps/mobile/app/(auth)/sso-complete.tsx`, `exists apps/mobile/app/(auth)/mfa.tsx`, `exists apps/mobile/lib/sso-handoff.ts`
- `mobile-trial-and-workspace-access`: `exists apps/mobile/lib/trial.ts`, `exists apps/mobile/lib/use-workspace-access.ts`, `exists apps/mobile/components/workspace/write-access-notice.tsx`
- `mobile-error-handling`: `exists apps/mobile/lib/api-error.ts`, `exists apps/mobile/lib/query-retry.ts`
- `cli-company-and-secretary`: `exists server/cmd/delegora/cmd_company.go`, `exists server/cmd/delegora/cmd_company_map.go`, `exists server/cmd/delegora/cmd_secretary.go`
- `cli-knowledge-and-sales`: `exists server/cmd/delegora/cmd_knowledge.go`, `exists server/cmd/delegora/cmd_research.go`, `exists server/cmd/delegora/cmd_sales.go`
- `cli-squad`: `exists server/cmd/delegora/cmd_squad.go`, `exists server/cmd/delegora/cmd_squad_directory.go`, `exists server/cmd/delegora/cmd_squad_handoff.go`
- `ops-scripts`: `exists scripts/deploy.sh`, `exists scripts/deploy-preflight.sh`, `exists scripts/stop-stack.sh`, `exists scripts/require-test-database.sh`

Thêm kiểm tra vào 5 tính năng đã có. `entitlement`, `billing-server`, `billing-ui` và `room-workflows` chỉ có kiểm tra yếu cho phần được thêm, nên thêm một kiểm tra cụ thể trên file fork-only. `entitlement-fork-gates` đã có kiểm tra cụ thể, nhưng khớp tiền tố, nên thêm một kiểm tra neo:

- `entitlement`: thêm `exists server/internal/entitlement/gates_fork.go`. Kiểm tra cũ (`nonEmptyDir server/internal/entitlement`) trỏ tới thư mục upstream.
- `billing-server`: thêm `exists server/internal/handler/billing_orders.go`.
- `billing-ui`: thêm `exists packages/core/billing/workspace-orders-queries.ts`.
- `room-workflows`: thêm `exists server/internal/handler/room_workflow.go`.
- `entitlement-fork-gates`: thêm `matches server/internal/entitlement/gates_fork.go "func normalizeForkGates\\("`. Kiểm tra cũ `func normalizeForkGates` khớp cả tên dài hơn, nên đổi tên hàm thành `normalizeForkGatesX` vẫn qua. Mẫu chẩn đoán trong mục "Kiểm thử đột biến" cho thấy điều này.

Không xóa hay sửa kiểm tra cũ nào. Đã kiểm: mọi kiểm tra gốc của 70 tính năng trước lần này giữ nguyên nội dung, chỉ thêm dấu phẩy ở dòng cuối khi chèn kiểm tra mới.

### Commit không phải tính năng, theo lý do

Commit nào trong bảng dưới đây không thuộc tính năng nào. Các nhóm "tự động" có danh sách đầy đủ trong file TSV ngoài repo. Nhóm còn lại liệt kê hash ngắn.

| Lý do | Số commit | Commit (hash ngắn, chỉ khi không tự động) |
|---|---|---|
| chỉ tài liệu (doc-only) | 141 | (tự động, xem file TSV) |
| chỉ test (tests-only) | 140 | (tự động, xem file TSV) |
| test và tài liệu | 28 | (tự động, xem file TSV) |
| chỉ bản dịch (locale-only) | 6 | (tự động, xem file TSV) |
| chỉ CI/cấu hình (ci-only) | 6 | (tự động, xem file TSV) |
| chỉ file sinh tự động (generated-only) | 3 | (tự động, xem file TSV) |
| fix in upstream daemon execenv (no fork feature owns it) | 2 | 165c629fc4, c9eb2fc6ee |
| fix in upstream runtime skill import (no fork feature owns it) | 1 | 06ebda40e9 |
| fix in upstream daemon autostart code (no fork feature owns it) | 1 | 58331b7a1b |
| fork-only change to upstream issue detail behaviour (no fork feature owns it) | 1 | 88117c8f3d |
| generated refresh of company template data | 1 | 4cc9bc6418 |
| refactor of scripts (shared skill bundle helpers) | 1 | 5e95477033 |
| chore: lint ignore for vendored skill scripts | 1 | 600536b214 |
| fix in upstream task failure classification (no fork feature owns it) | 1 | 12f8722f25 |
| fix in upstream enqueue path (no fork feature owns it) | 1 | 323c4e0619 |
| mixed: doc+ci | 1 | a096396f9a |
| build config chore (tsconfig declaration emit) | 1 | 47f9e0624c |
| chore: generated next-env.d.ts refresh | 1 | e2a8bf7684 |
| mixed: test+locale | 1 | 814e7b71b9 |
| test: shard timings for designer tests | 1 | 74990c8d85 |
| docs: user-facing docs renamed to Delegora | 1 | b0e4619f5a |
| test infrastructure: fixture names and isolated DB drops | 1 | a0609d67fc |
| test config: vitest budgets for heavy suites | 1 | a64f96369b |
| tests only: database guard and worktree DB tests | 1 | 9414e4d950 |

Các commit "fix in upstream ..." sửa code upstream mà không có tính năng fork nào sở hữu. Chúng không được gán vào tính năng nào để tránh tạo tính năng giả. Hai trong số đó không có kiểm tra inline nào trên file đã sửa: `12f8722f25` (`server/pkg/taskfailure/classify.go`) và `58331b7a1b` (`server/cmd/delegora/cmd_daemon_autostart_linux.go`, đường dẫn cũ `server/cmd/multica/...`). Xem "Phát hiện mở".

### File chưa xếp vào tính năng

Trong 8609 file fork-only, 7435 file khớp ít nhất một quy tắc tính năng. Số còn lại (1174 file) được phân loại như sau. Danh sách đầy đủ nằm trong file TSV ngoài repo.

| Nhóm | Số file |
|---|---|
| test, testdata, e2e spec | 612 |
| tài liệu (docs, apps/docs) | 220 |
| file sinh tự động sqlc (server/pkg/db/generated) | 105 |
| bản dịch (locales) | 64 |
| file đổi tên từ upstream (CLI, helm, workflow) | 67 |
| migration không khớp quy tắc | 70 |
| file khác (mã và cấu hình) | 36 |
| Tổng | 1174 |

### Kiểm thử đột biến

Phương pháp: tạo bản sao của đường dẫn mà hợp đồng tham chiếu, lấy từ `origin/main` bằng `git archive` (cây làm việc có cùng mã sản phẩm với `origin/main`, đã kiểm bằng `git diff --quiet origin/main` trên các thư mục sản phẩm). Trong bản sao, mỗi mẫu làm hỏng một tính năng (xóa file, xóa thư mục, hoặc đổi chuỗi khớp). Chạy toàn bộ `runContract` trên bản sao, kiểm tra kiểm tra của tính năng đó phải đỏ. Sau đó khôi phục và kiểm tra số kiểm tra đỏ quay về mức gốc.

| # | Tính năng | Thay đổi trong bản sao | Kiểm tra đỏ đầu tiên | Kết quả |
|---|---|---|---|---|
| 1 | `trial-expired-gate` | delete-file server/internal/middleware/trial.go | `exists server/internal/middleware/trial.go` | đỏ |
| 2 | `signup-approval` | replaceAll server/cmd/server/router.go | `matches server/cmd/server/router.go` | đỏ |
| 3 | `platform-audit-export` | replace platform-management/internal/console/handler.go | `matches platform-management/internal/console/handler.go` | đỏ |
| 4 | `secretary-guardrails` | replace server/internal/service/directive_authority.go | `matches server/internal/service/directive_authority.go` | đỏ |
| 5 | `issue-run-queue` | delete-file server/internal/handler/issue_queue.go | `exists server/internal/handler/issue_queue.go` | đỏ |
| 6 | `durable-jury-panels` | delete-file server/migrations/1090_jury_panel.up.sql | `exists server/migrations/1090_jury_panel.up.sql` | đỏ |
| 7 | `squad-charter-and-routines` | delete-file server/internal/handler/squad_charter.go | `exists server/internal/handler/squad_charter.go` | đỏ |
| 8 | `cli-squad` | delete-file server/cmd/delegora/cmd_squad_handoff.go | `exists server/cmd/delegora/cmd_squad_handoff.go` | đỏ |
| 9 | `fork-feature-flags` | replace server/internal/featureflags/keys_fork.go | `matches server/internal/featureflags/keys_fork.go` | đỏ |
| 10 | `company` | replaceAll server/cmd/server/router_fork.go | `matches server/cmd/server/router_fork.go` | đỏ |
| 11 | `entitlement-fork-gates` | delete-file server/internal/entitlement/gates_fork.go | `matches server/internal/entitlement/gates_fork.go` | đỏ |
| 12 | `ops-scripts` | delete-file scripts/deploy.sh | `exists scripts/deploy.sh` | đỏ |
| 13 | `platform-management` | delete-dir platform-management/cmd | `nonEmptyDir platform-management/cmd` | đỏ |
| 14 | `vi-locale` | delete-dir packages/views/locales/vi | `nonEmptyDir packages/views/locales/vi` | đỏ |
| 15 | `durable-state` | delete-file server/internal/handler/durable_outcome_fork.go | `exists server/internal/handler/durable_outcome_fork.go` | đỏ |
| 16 | `billing-server` | replace server/cmd/server/router.go | `matches server/cmd/server/router.go` | đỏ |
| 17 | `delegora-display-name` | replace apps/desktop/electron-builder.yml | `matches apps/desktop/electron-builder.yml` | đỏ |
| 18 | `durable-realtime-notices` | delete-file packages/core/durable/realtime.ts | `exists packages/core/durable/realtime.ts` | đỏ |
| 19 | `web-dashboard-routes` | delete-file apps/web/features/auth/post-auth-redirect.ts | `exists apps/web/features/auth/post-auth-redirect.ts` | đỏ |
| 20 | `entitlement-fork-gates` | replace server/internal/entitlement/gates_fork.go | `matches server/internal/entitlement/gates_fork.go` | đỏ (chẩn đoán) |

Kết quả: 20 của 20 mẫu đỏ đúng kiểm tra của tính năng. Sau mỗi mẫu, bản sao được khôi phục và tập kiểm tra đỏ trở về đúng nền (một kiểm tra local-path). Mẫu 20 là chẩn đoán: đổi tên hàm `normalizeForkGates` thành `normalizeForkGatesX`. Ở lần chạy đầu, kiểm tra cũ của `entitlement-fork-gates` không đỏ. Sau khi thêm kiểm tra neo, mẫu đỏ.

Kiểm thử này chứng minh kiểm tra phát hiện được việc xóa hoặc đổi tên. Nó không chứng minh tính năng chạy đúng.

### Lệnh đã chạy và kết quả

| Lệnh | Trước lần này | Sau lần này |
|---|---|---|
| `git fetch upstream main` | `upstream/main` = `1d46981130` | (giữ nguyên) |
| `pnpm sync:contract` | `1 of 556 checks failed` (kiểm tra local-path) | `1 of 691 checks failed` (kiểm tra local-path) |
| `node scripts/sync/register.mjs --check` | exit 0, "every fork edit against origin/main is named by a check" | exit 0, cùng thông điệp |
| `node --test scripts/sync/*.test.mjs` | 61 test: 60 đạt, 1 hỏng (`the real contract is green on this checkout`, do local-path) | 61 test: 60 đạt, 1 hỏng (cùng tên, cùng nguyên nhân) |
| Kiểm tra đột biến | không chạy | 20 của 20 mẫu đỏ, khôi phục đủ |
| `git diff --check` trên các file đã sửa | — | sạch (không có lỗi khoảng trắng) |

Số kiểm tra theo file: `fork-contract.json` từ 241 lên 376; `fork-inline.json` không đổi (315). Tổng 556 lên 691. Trạng thái tính năng: trước lần này 75 cụ thể, 1 yếu (`entitlement`), 43 không có kiểm tra; sau lần này 119 cụ thể.

Lệnh `register --check` chỉ so cây làm việc với `origin/main`. Nó xác nhận mọi file mới và mọi chỉnh sửa lớn trong file upstream đã có kiểm tra gọi tên, không xác nhận tính năng nào được bảo vệ đầy đủ.

### Phát hiện mở

1. `local-path-folder-entry` đỏ. Đây là kết quả đúng thiết kế; phiên khôi phục `LocalPathForm` sẽ xử lý. Test `the real contract is green on this checkout` đỏ theo.
2. Kiểm tra yếu còn lại. Giữ nguyên, vì quy tắc của lần này là không xóa hay làm yếu kiểm tra cũ:
   - `billing-server`: `exists server/internal/handler/cloud_billing.go` và `nonEmptyDir server/internal/seatcapacity` đều là file/thư mục upstream.
   - `billing-ui`: 4 kiểm tra trên file hoặc thư mục upstream.
   - `entitlement`: `nonEmptyDir server/internal/entitlement` là thư mục upstream.
   - `room-workflows`: 4 kiểm tra trên file hoặc thư mục có sẵn trong `upstream/main` (`issue_workflow*.go`, `issueworkflow/`, `core/issue-workflows/`).
   - `vi-locale`: `matches packages/views/locales/index.ts "\n\s*vi,\n"` khớp mọi dòng `vi,`.
   Các tính năng này đã có kiểm tra cụ thể khác, nên trạng thái là cụ thể.
3. 284 trong 396 kiểm tra `matches`/`lacks` có mẫu kết thúc bằng định danh, nên khớp tiền tố. Đổi tên với hậu tố vẫn đạt. Mẫu 20 cho thấy điều này. Lần này chưa sửa các kiểm tra cũ đó, vì nằm ngoài phạm vi. Nên rà từng tính năng khi sửa.
4. Hai sửa đổi của fork vào code upstream không có kiểm tra inline nào: `server/pkg/taskfailure/classify.go` (commit `12f8722f25`) và `server/cmd/delegora/cmd_daemon_autostart_linux.go` (commit `58331b7a1b` theo đường dẫn cũ `server/cmd/multica/...`). Năm sửa đổi khác có inline, nhưng chưa kiểm tra từng sửa đổi có được bảo vệ hay không.
5. Đổi tên CLI: 148 file `server/cmd/multica/*` đã thành `server/cmd/delegora/*`, và 10 file helm đã đổi tên. Commit upstream sửa đường dẫn cũ sẽ gặp rename trong merge. Không kiểm tra nào trong hợp đồng cảnh báo rủi ro này. Người sync nên kiểm tra khi merge.
6. Giao diện office đã đổi tên thành company (commit `6c3a92e2e1`, 2026-11-04). Không còn `packages/views/office` trên `origin/main`. 48 commit cũ chạm các đường dẫn này được gán vào `company` qua quy tắc `hist:`. Hợp đồng không có mục riêng cho office.
7. Kiểm tra vẫn tĩnh. Tên tính năng đúng không chứng minh hành vi đúng.
8. Upstream đã tiến từ `492bea2ee6` lên `1d46981130`. Số 45 commit chưa sync trong audit trên đã cũ; nay là 46.
9. Lệnh `register --check` chưa nằm trong CI (đã nêu ở mục trên).
10. 1174 file fork-only không khớp quy tắc tính năng nào. 612 trong số đó là test. Phần còn lại là tài liệu, file sinh tự động sqlc, bản dịch, file đổi tên từ upstream, migration và một số mã chưa gán.

### Giả định

- ASSUMPTION: "tác giả khác upstream" nghĩa là mọi tác giả không có trong `upstream/main`. Kết quả: 2 tác giả, TuPK và TUPK.
- ASSUMPTION: commit đổi tên `6c3a92e2e1` (office sang company) là cùng một tính năng. Vì vậy các commit cũ chạm đường dẫn office được tính vào `company`.
- ASSUMPTION: một commit chỉ chạm test, tài liệu, bản dịch, file sinh tự động hoặc CI thì không phải tính năng. Commit chỉ chạm bản dịch của một tính năng (ví dụ `feat(i18n)`) cũng xếp vào danh sách không phải tính năng theo lý do "chỉ bản dịch".
- ASSUMPTION: 77 commit xếp tay có lý do đọc từ tiêu đề và đường dẫn. Ví dụ `fix(queue)` vào `issue-run-queue`. Các commit "fix in upstream ..." không gán cho tính năng nào.
- ASSUMPTION: mẫu `matches` có định danh từ 4 ký tự trở lên là cụ thể. Ngưỡng này là quy ước của audit, không phải đặc tính của kiểm tra.
- ASSUMPTION: cây làm việc và `origin/main` có cùng mã sản phẩm. Đã kiểm bằng `git diff --quiet origin/main` trên các thư mục sản phẩm. Bản sao kiểm thử đột biến lấy từ `origin/main`.
- ASSUMPTION: "khớp" của file upstream trong bảng tính năng là số file trên `upstream/main` khớp quy tắc (không gồm file fork-only). Đây là số thô, không phải số dòng do fork sửa.
- ASSUMPTION: kiểm tra cụ thể thêm vào `entitlement` đủ để tính năng này không còn chỉ có kiểm tra yếu. Các kiểm tra thêm vào `billing-server`, `billing-ui`, `room-workflows` và `entitlement-fork-gates` không đánh giá toàn bộ phạm vi của từng tính năng đó.
- ASSUMPTION: trường `why` của mục mới viết bằng tiếng Anh, theo quy ước của `fork-contract.json`, và mô tả việc mã làm, không mô tả lý do.
- ASSUMPTION: thư mục chạy các bảng TSV, JSON và bản sao kiểm thử nằm ngoài repo và không được commit. Tài liệu này chỉ tham chiếu đến chúng bằng tên file.
