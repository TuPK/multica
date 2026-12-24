# Giám sát dự án không tốn token: kế hoạch triển khai

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Server tự phát hiện và xử lý việc kẹt của mọi dự án, không dùng lượt agent để kiểm tra, và không để dự án treo mà không ai biết.

**Architecture:** Một bộ phân loại thuần Go nhận ảnh chụp dự án và trả đúng một kết quả cho mỗi issue. Job mỗi phút ghi kết quả vào hai bảng mới. Bước 1 cho rule `stalled` đọc kết quả đó; bước 2 thêm bộ lập kế hoạch hành động thuần Go và ba bộ thực thi (tự sửa, gọi Lead, báo người).

**Tech Stack:** Go (Chi, sqlc, pgx), PostgreSQL, TypeScript (zod, React, TanStack Query, i18next), Vitest, Playwright.

**Spec:** [spec.md](spec.md)

## Global Constraints

- Hai flag `project_watch` và `project_watch_act`, mặc định tắt. Tắt flag là về đúng hành vi cũ.
- Dự án khỏe tạo ra 0 lượt agent. Không gọi mô hình ở bất cứ đâu trong phần giám sát.
- Mốc thời gian: ân hạn 20 phút; lượt chờ 30 phút; hoãn 6 giờ; chạy 12 giờ; hẹn xa 72 giờ; nhắc Lead 6 giờ; hai lượt Lead cách nhau 60 phút.
- Giới hạn: 2 lần tự chạy lại mỗi issue/24 giờ; 3 lượt Lead mỗi phát hiện; 6 lượt Lead mỗi squad mỗi dự án/24 giờ.
- Job: nhịp 1 phút, tối đa 200 dự án, dừng sau 10 giây, mỗi dự án tối đa 5 giây.
- Code fork ở file `*_fork.go` hoặc file mới. File upstream chỉ thêm dòng gọi.
- Không khóa ngoại, không cascade. Index dùng `CONCURRENTLY`, mỗi index một file, đăng ký trong `server/cmd/migrate/fork_index_cleanups.go`.
- Khóa `agent` trước, rồi `lock_task_owner_rows`.
- Test có database chỉ chạy trên `delegora_multica_51_test` với `-p 1`.
- Không đưa tên workspace, mã issue hay số liệu production vào code, test, tài liệu, commit.
- Làm trên `main`. Phiên khác có thể đang sửa cùng cây: chỉ `git add` đúng file của task, không `git add -A`. Commit cục bộ, không push khi chưa được yêu cầu.
- Triển khai production, bật flag và tắt wakeup trên production: mỗi lần cần người dùng đồng ý riêng.

**Lệnh test Go có database** (gọi là `GOTEST <package> <mẫu>` ở dưới):

```bash
cd server && DATABASE_URL="$(grep -E '^DATABASE_URL=' ../.env | cut -d= -f2- | tr -d '"' | sed 's#/delegora_multica_51\b#/delegora_multica_51_test#')" go test <package> -p 1 -count=1 -run '<mẫu>'
```

Chạy `pnpm catalog:build` trước nếu báo thiếu code sinh từ catalog.

## Review Focus

1. Server ngừng 3 giờ rồi chạy lại: không gọi Lead hàng loạt trước khi các lượt và wakeup quá giờ kịp chạy. Test ở Task 4.
2. Issue chuyển sang dự án khác hoặc bị xóa khi đang có phát hiện: phát hiện cũ phải đóng, không báo nhầm dự án. Test ở Task 4.
3. Người bấm Tạm dừng dự án đúng lúc server sắp hành động: không có lượt nào được tạo. Test ở Task 13.
4. Dự án riêng tư: người không xem được dự án không nhận thông báo và không thấy tên issue. Test ở Task 12.
5. Nhiều dự án hơn một lượt xử lý nổi: mọi dự án vẫn lần lượt được kiểm tra. Test ở Task 4.

## Cấu trúc file

| File (mới, trừ khi ghi khác) | Trách nhiệm |
| --- | --- |
| `server/internal/service/project_watch_classify_fork.go` | Kiểu dữ liệu, mốc thời gian, phân loại thuần |
| `server/internal/service/project_watch_snapshot_fork.go` | Đọc ảnh chụp dự án từ database |
| `server/internal/service/project_watch_fork.go` | `ProjectWatchService`: chọn dự án, ghi phát hiện, điều phối |
| `server/internal/service/project_watch_plan_fork.go` | Lập kế hoạch hành động, thuần |
| `server/internal/service/project_watch_heal_fork.go` | Chạy lại, phát lại mở khóa, nhả lượt bị hoãn |
| `server/internal/service/project_watch_lead_fork.go` | Chọn Lead, tạo lượt đánh thức |
| `server/internal/service/project_watch_notify_fork.go` | Chọn người nhận, gửi và lưu trữ thông báo |
| `server/internal/scheduler/jobs_project_watch_fork.go` | Job |
| `server/cmd/server/project_watch_wiring_fork.go` | Đăng ký job |
| `server/internal/handler/project_watch_fork.go` | API |
| `server/cmd/delegora/cmd_project_watch_fork.go` | CLI |
| `server/pkg/db/queries/project_watch.sql` | Truy vấn |
| `packages/core/projects/watch.ts` | Schema, kiểu, query |
| `packages/views/projects/components/project-watch-status.tsx` | Dòng trạng thái và danh sách |

## Thứ tự

- Bước 1: Task 1 → 2 → 3 → 4 → 5. Sau Task 4, Task 6 chạy song song được với Task 5. Task 7 độc lập. Task 8 là cổng production thứ nhất.
- Bước 2: Task 9 → {10, 11, 12} (song song được) → 13 → 14 → 15. Task 16 là cổng production thứ hai.
- Bước 2 viết và kiểm thử được trong lúc bước 1 đang chạy chỉ ghi trên production, vì flag thứ hai tắt.

---

# Bước 1: phát hiện đúng, hết lịch kiểm tra tốn token

### Task 1: Flag, bảng và dọn dữ liệu

**Files:**
- Create: `server/internal/featureflags/keys_project_watch_fork.go`, `keys_project_watch_fork_test.go`
- Create: `server/migrations/<N>_project_watch.{up,down}.sql`, `<N+1>_project_watch_finding_open_uidx.*`, `<N+2>_project_watch_finding_project_idx.*` (N = số lớn nhất trên `origin/main` cộng 1; lúc viết là 1213)
- Create: `server/pkg/db/queries/project_watch.sql`
- Modify: `server/cmd/migrate/fork_index_cleanups.go`; `server/pkg/db/queries/issue.sql` (`DeleteIssue`), `workspace_delete.sql` (`DeleteWorkspaceIssueRoots`); `server/internal/handler/project.go` (`DeleteProject`); `server/internal/handler/workspace_delete_manifest_test.go`
- Test: `server/internal/handler/project_watch_cleanup_fork_test.go`

**Interfaces:**
- Produces: `featureflags.ProjectWatchEnabled(ctx, flags) bool`; `featureflags.ProjectWatchActEnabled(ctx, flags) bool` (chỉ đúng khi cả hai flag bật).
- Produces (sqlc): `ListProjectsToWatch`, `UpsertProjectWatch`, `ListOpenWatchFindings`, `InsertWatchFinding`, `ReopenWatchFinding`, `UpdateWatchFindingKind`, `ConfirmWatchFinding`, `ResolveWatchFindings`, `DeleteOpenWatchFindings`, `PurgeWatchFindings`, `DeleteProjectWatch`, `GetProjectWatch`.

- [ ] **Step 1: Viết test flag.** `TestProjectWatchFlagsDefaultOff`; `TestProjectWatchActNeedsWatch`: chỉ bật `project_watch_act` thì `ProjectWatchActEnabled` là `false`.
- [ ] **Step 2: Viết hai flag**, theo mẫu `keys_profession_fork.go`. Không công bố cho frontend.
- [ ] **Step 3: Viết migration.**

```sql
CREATE TABLE IF NOT EXISTS project_watch (
    project_id UUID PRIMARY KEY,
    workspace_id UUID NOT NULL,
    state TEXT NOT NULL DEFAULT 'healthy' CHECK (state IN ('healthy','waiting_person','stalled','held','finished')),
    evaluated_at TIMESTAMPTZ,
    last_error TEXT,
    error_since TIMESTAMPTZ,
    no_live_since TIMESTAMPTZ,
    act_since TIMESTAMPTZ,
    notified_at TIMESTAMPTZ,
    notify_count INT NOT NULL DEFAULT 0
);
CREATE TABLE IF NOT EXISTS project_watch_finding (
    id UUID PRIMARY KEY,
    workspace_id UUID NOT NULL,
    project_id UUID NOT NULL,
    issue_id UUID NOT NULL,
    kind TEXT NOT NULL,
    detail JSONB NOT NULL DEFAULT '{}'::jsonb,
    first_seen_at TIMESTAMPTZ NOT NULL,
    confirmed_at TIMESTAMPTZ,
    resolved_at TIMESTAMPTZ,
    heal_count INT NOT NULL DEFAULT 0,
    last_heal_at TIMESTAMPTZ,
    lead_wakes INT NOT NULL DEFAULT 0,
    last_wake_at TIMESTAMPTZ,
    last_task_id UUID
);
ALTER TABLE issue_wakeup DROP CONSTRAINT IF EXISTS issue_wakeup_system_rule_check;
ALTER TABLE issue_wakeup ADD CONSTRAINT issue_wakeup_system_rule_check
    CHECK (system_rule IN ('child_done','blockers_done','project_watch'));
```

  `kind` không có CHECK để thêm mã mới không cần migration. Index: `project_watch_finding_open_uidx` UNIQUE `(issue_id) WHERE resolved_at IS NULL`; `project_watch_finding_project_idx` `(project_id, resolved_at)`. File down xóa rule `project_watch` trước khi trả constraint cũ.
- [ ] **Step 4: Viết truy vấn rồi chạy `make sqlc`.** `ListProjectsToWatch(page_limit)` lọc đúng mục 4 của spec và xếp `evaluated_at NULLS FIRST`. Truy vấn này trả cả dự án vừa bị tạm dừng còn phát hiện mở, để đóng phát hiện đó.
- [ ] **Step 5: Viết test dọn dữ liệu.** Xóa issue → phát hiện của nó mất. Xóa dự án → `project_watch` và mọi phát hiện của dự án mất. Dự án khác giữ nguyên. Hai bảng có mục `workspaceDelete` trong manifest.
- [ ] **Step 6: Nối ba chỗ xóa**, mỗi chỗ một CTE hoặc một lời gọi trong transaction sẵn có.
- [ ] **Step 7: Kiểm tra.** `GOTEST ./cmd/migrate . `, `GOTEST ./internal/migrations .`, `GOTEST ./internal/featureflags ProjectWatch`, `GOTEST ./internal/handler 'ProjectWatchCleanup|WorkspaceDelete'`. Tất cả PASS. Chạy up, down, up trên database test không lỗi.
- [ ] **Step 8: Commit** `feat(watch): add project watch tables and flags`.

### Task 2: Bộ phân loại

**Files:**
- Create: `server/internal/service/project_watch_classify_fork.go`
- Test: `server/internal/service/project_watch_classify_fork_test.go`

**Interfaces:**
- Produces:

```go
type watchState string // watchLive, watchBehind, watchPerson, watchStalled, watchParked
type watchKind string

type watchRun struct {
	ID, AgentID                                            pgtype.UUID
	Status, FailureReason                                  string
	CreatedAt, StartedAt, CompletedAt, FireAt              time.Time // zero khi không có
	RuntimeOnline, AgentBusy, BudgetHeld, OtherRunOnRuntime bool
	CancelledByPerson, Leader, FromWatch                    bool
}
type watchWakeup struct {
	Kind, Condition      string
	Enabled, Recurring   bool
	NextFireAt, ExpiresAt time.Time
	ArmedAt              time.Time // lần đặt hoặc lần kích hoạt gần nhất
	WakesOnTimeout       bool
	WaitsOn              pgtype.UUID // issue đích của điều kiện other_issue
}
type watchIssue struct {
	ID, SquadID                                       pgtype.UUID
	Identifier, Title, Status, Category               string
	Backlog, RunQueued, RoomBusy, ProjectHeld          bool
	AssigneeType                                       string
	RunnerUsable, ProposalPending, AppActionPending    bool
	BlockedBy, RunAfter, Children                      []pgtype.UUID // chỉ issue chưa xong
	DepsClosedAt, StatusChangedAt, FirstEndedSinceChange time.Time
	EndedSinceChange                                   int
	Active                                             []watchRun
	Last                                               *watchRun // lượt đã kết thúc gần nhất
	Wakeups                                            []watchWakeup // chỉ rule do người/agent đặt, trừ stalled
}
type watchSnapshot struct {
	Issues            map[pgtype.UUID]watchIssue // chưa xong, gồm issue ngoài dự án mà dự án đang chờ
	InProject         map[pgtype.UUID]bool
	Requests          map[pgtype.UUID]bool
	LastIssueClosedAt time.Time
}
type watchResult struct {
	State  watchState
	Kind   watchKind   // rỗng khi sống và không có cảnh báo
	Root   pgtype.UUID // gốc, khi State là watchBehind
	Behind int         // số issue đứng sau
	Since  time.Time   // lúc lý do sống cuối cùng mất, nếu biết
}
func classifyProject(snap watchSnapshot, now time.Time) map[pgtype.UUID]watchResult
```

Giá trị `kind` lưu và trả qua API:

| Spec | Giá trị | Spec | Giá trị |
| --- | --- | --- | --- |
| S1 | `run_failed_infra` | P1 | `budget_hold` |
| S2 | `release_missed` | P2 | `runtime_offline` |
| S3 | `run_failed` | P3 | `run_too_long` |
| S4 | `run_ended_open` | P4 | `queue_not_claimed` |
| S5 | `head_not_started` | P5 | `long_deferral` |
| S6 | `wait_cycle` | P6 | `churn` |
| S7 | `wake_dead` | H1 | `person_assigned` |
| S8 | `no_runner` | H2 | `proposal_pending` |
| S9 | `request_open` | H3 | `app_action_pending` |
| S10 | `unknown` | H4 | `request_review` |
| chờ dự án đang tạm dừng | `waits_on_held_project` (báo người) | H5 | `cancelled_by_person` |

Thứ tự xét một issue (DFS có nhớ kết quả; gặp lại issue đang xét là vòng):

1. Lượt đang hoạt động. Còn trong hạn L1–L4 → sống, kèm P3 hoặc P5 nếu tới mốc. Quá hạn → `budget_hold`, rồi `runtime_offline`, rồi `queue_not_claimed`. `BudgetHeld` không cần chờ 30 phút.
2. H2, H3.
3. Phụ thuộc còn mở: `BlockedBy`, `RunAfter`, `Children`, `WaitsOn`. Có phụ thuộc kẹt → đứng sau gốc kẹt; nếu không, có phụ thuộc chờ người → đứng sau việc đó; còn lại → sống. Phụ thuộc là issue để dành thì chính nó thành `head_not_started`. Riêng `Children`: bỏ qua con để dành khi còn con khác không để dành.
4. Hàng đợi đang nhường phòng (`RoomBusy`) → sống. Wakeup L7, L8 còn hạn → sống.
5. H1, H5.
6. Request: còn issue khác trong dự án không để dành → theo kết quả của chúng như bước 3, bỏ qua issue đang nằm trên ngăn xếp. Không còn → `request_review` khi trạng thái là `plan_ready` hoặc `in_review`, ngược lại `request_open`.
7. Backlog, chưa từng chạy, không xếp hàng → để dành.
8. `release_missed` (`DepsClosedAt` sau lượt cuối, hoặc chưa có lượt nào); `no_runner`; `run_failed_infra`; `run_failed`; `head_not_started` (chưa từng chạy); `wake_dead`; `run_ended_open`; `unknown`.

P6 được gắn vào kết quả sống cuối cùng: `EndedSinceChange >= 6`, `now - FirstEndedSinceChange >= 24h`, `LastIssueClosedAt` trước `FirstEndedSinceChange`.

Lỗi hạ tầng của S1: `runtime_offline`, `runtime_recovery`, `runtime_reconnect_timeout`, `queued_expired`, `timeout`, `codex_semantic_inactivity`, `skill_bundle_unavailable`, `agent_error.provider_network`, `agent_error.provider_server_error`, `agent_error.provider_capacity_or_rate_limit`, `agent_error.provider_quota_limit`. Dùng hằng số của `taskfailure`.

- [ ] **Step 1: Viết test bảng** `TestClassify`: một dòng cho mỗi mã ở bảng trên và mỗi lý do L1–L9, có cả hai phía của từng mốc (ví dụ lượt chờ 29 và 31 phút, hoãn 5h59 và 6h01, sự kiện không hạn 23h59 và 24h01).
- [ ] **Step 2: Viết test không báo nhầm.**

```go
func TestClassifyLeavesHealthyProjectsAlone(t *testing.T)
// request không có wakeup, việc khác đang chạy          → request sống
// issue của người, còn blocker đang chạy                → sống, không phải person_assigned
// chỉ còn issue để dành và không có request             → mọi issue watchParked
// cha có một con đang chạy, một con để dành             → cha sống, con để dành watchParked
```

- [ ] **Step 3: Viết test gốc.** 10 issue xếp hàng sau một issue hỏng → đúng một `watchStalled`, `Behind == 10`, chín issue còn lại và issue thứ mười đều `watchBehind` với cùng `Root`. Hai issue chặn nhau → `wait_cycle` ở issue có ID nhỏ nhất, issue kia đứng sau.
- [ ] **Step 4: Viết test tính đầy đủ** `TestClassifyRandomGraphs`: 5.000 đồ thị sinh từ seed cố định, in seed khi lỗi. Kiểm:

```go
if len(got) != len(snap.Issues) { t.Fatalf("seed %d: %d results for %d issues", seed, len(got), len(snap.Issues)) }
// watchBehind phải trỏ tới Root có State watchStalled hoặc watchPerson
// watchLive phải có: lượt đang hoạt động, wakeup còn hạn, phòng bận, hoặc một phụ thuộc/issue khác watchLive
// watchStalled và watchPerson luôn có Kind khác rỗng
```

- [ ] **Step 5: Chạy** `go test ./internal/service -run TestClassify`. Expected: FAIL, thiếu `classifyProject`.
- [ ] **Step 6: Viết `classifyProject`** theo thứ tự xét ở trên. Các mốc là hằng số có tên trong cùng file. Hàm không đọc đồng hồ và không chạm database.
- [ ] **Step 7: Chạy lại.** Expected: PASS, dưới 5 giây.
- [ ] **Step 8: Commit** `feat(watch): classify why each open issue may stand still`.

### Task 3: Ảnh chụp dự án

**Files:**
- Create: `server/internal/service/project_watch_snapshot_fork.go`
- Modify: `server/pkg/db/queries/project_watch.sql`
- Test: `server/internal/service/project_watch_snapshot_fork_test.go`

**Interfaces:**
- Consumes: kiểu ở Task 2.
- Produces: `func loadWatchSnapshot(ctx context.Context, tx pgx.Tx, project db.Project, now time.Time) (watchSnapshot, error)`.

Nguồn dữ liệu cần giữ đúng:
- Nhóm trạng thái lấy từ `issuestatus`. Bỏ issue có `triage_state`.
- Blocker lấy từ view `effective_issue_blocker`, để tính cả blocker do `stage` sinh ra.
- Lượt chạy bỏ `durable_kind` là `verification` hoặc `shadow`. `FromWatch` khi `context->>'wakeup_system' = 'project_watch'`.
- `RoomBusy` dùng cùng điều kiện phòng với `ListReleasableQueuedIssues`.
- `BudgetHeld` là dòng `budget_hold` có `released_at IS NULL`.
- `StatusChangedAt` lấy từ dòng `issue_status_transition` mới nhất; chưa có dòng nào thì dùng `issue.created_at`.
- Runtime sống dùng cùng ngưỡng nhịp tim với `PromoteDueDeferredTasksForRuntime`.
- H2 dùng `issueMentionPattern` trên mô tả issue của đề xuất `pending`.
- Request là issue đang mở có lượt `is_leader_task` gần nhất của mỗi squad.
- Issue ngoài dự án được nạp khi một issue trong dự án chờ nó, lặp tới khi không còn issue mới, tối đa 500 issue ngoài. Quá mức đó trả lỗi, không cắt lặng lẽ.
- Số truy vấn cố định, không theo số issue.

- [ ] **Step 1: Viết test hồi quy G1–G4, G6, G8, G9** trên database: dựng tình huống ở mục 2 của spec, gọi `loadWatchSnapshot` rồi `classifyProject`.

```go
func TestWatchFindsIssueWithSpentBlockerRule(t *testing.T)     // G1: rule blockers_done còn enabled, state 'ready' → run_ended_open
func TestWatchReportsLongDeferral(t *testing.T)                // G2: fire_at +135h → sống, Kind long_deferral
func TestWatchFindsChainBehindNeverStartedHead(t *testing.T)   // G3 → head_not_started, Behind 1
func TestWatchIncludesTheRequest(t *testing.T)                 // G4 → request_open
func TestWatchTreatsMemberWorkAsPersonWait(t *testing.T)       // G6 → person_assigned
func TestWatchFindsWakeupRunQueuedOnDeadRuntime(t *testing.T)  // G8 → runtime_offline
func TestWatchIgnoresShadowRuns(t *testing.T)                  // G9: lượt shadow queued → run_ended_open
```

- [ ] **Step 2: Viết thêm** `TestWatchSnapshotFollowsExternalBlocker` (blocker ở dự án đang tạm dừng → `waits_on_held_project`) và `TestWatchSnapshotQueryCount` (10 và 200 issue dùng cùng số truy vấn).
- [ ] **Step 3: Chạy** `GOTEST ./internal/service 'TestWatch(Finds|Reports|Includes|Treats|Ignores|Snapshot)'`. Expected: FAIL.
- [ ] **Step 4: Viết `loadWatchSnapshot`.**
- [ ] **Step 5: Chạy lại.** Expected: PASS.
- [ ] **Step 6: Commit** `feat(watch): load a project snapshot in a fixed number of queries`.

### Task 4: Ghi phát hiện và chạy job

**Files:**
- Create: `server/internal/service/project_watch_fork.go`, `server/internal/scheduler/jobs_project_watch_fork.go`, `server/cmd/server/project_watch_wiring_fork.go`
- Modify: `server/cmd/server/main.go` (một dòng gọi cạnh `registerDurableWiring`), `server/internal/service/job_status.go` (một dòng trong `WatchedJobs`), `server/internal/metrics/business.go` (một lời đăng ký metric)
- Test: `server/internal/service/project_watch_fork_test.go`, `server/internal/scheduler/jobs_project_watch_fork_test.go`

**Interfaces:**
- Produces:

```go
type ProjectWatchService struct {
	Tasks *TaskService
	Now   func() time.Time // nil: time.Now
}
func (s *ProjectWatchService) Tick(ctx context.Context) (int, error)
func (s *ProjectWatchService) EvaluateProject(ctx context.Context, projectID pgtype.UUID) error
func scheduler.ProjectWatchJob(w interface{ Tick(context.Context) (int, error) }) JobSpec
```

Quy tắc ghi:
- Kết quả có `Kind` tạo hoặc cập nhật phát hiện. Đổi `Kind` giữ nguyên bộ đếm. `detail` chứa `state`, `behind`, `last_run_id`, `failure_reason`.
- `confirmed_at` được đặt khi `now - first_seen_at >= 20 phút`. Áp dụng cho mọi nhóm, kể cả P, để lúc server vừa chạy lại không báo loạt lượt chờ quá 30 phút.
- Hết `Kind` thì đặt `resolved_at`. Kẹt lại trong 24 giờ thì mở lại dòng đó: giữ bộ đếm, `first_seen_at = now`, `confirmed_at = NULL`.
- Dự án bị tạm dừng: xóa phát hiện đang mở, `state = 'held'`.
- Lần kiểm tra trước cách đây hơn 10 phút: đặt lại `first_seen_at = now` cho dòng chưa xác nhận.
- `no_live_since` bỏ qua lượt có `FromWatch`.
- `state`: có phát hiện nhóm S hoặc P1, P2, P4 đã xác nhận → `stalled`; nếu không, có việc chờ người mà không còn việc sống → `waiting_person`; chỉ còn issue để dành → `finished`; còn lại `healthy`.
- Lỗi một dự án: ghi `last_error`, `error_since`, đi tiếp. Thành công thì xóa cả hai.

- [ ] **Step 1: Viết test** với đồng hồ giả:

```go
func TestWatchConfirmsAfterGrace(t *testing.T)            // 19 phút: confirmed_at NULL; 20 phút: có giá trị
func TestWatchKeepsCountersWhenKindChanges(t *testing.T)
func TestWatchReopensWithinADay(t *testing.T)             // 23h: cùng id, lead_wakes giữ nguyên; 25h: dòng mới
func TestWatchClearsFindingsWhenProjectPauses(t *testing.T)
func TestWatchRestartsGraceAfterDowntime(t *testing.T)    // Review Focus 1: có cả một lượt queued 3 giờ; chưa xác nhận ở lượt kiểm tra đầu và thứ hai
func TestWatchResolvesWhenIssueLeavesProject(t *testing.T) // Review Focus 2
func TestWatchVisitsEveryProjectAcrossTicks(t *testing.T) // Review Focus 5: ngân sách bằng 1 dự án mỗi lượt, 3 dự án, 3 lượt
func TestWatchContinuesPastAFailingProject(t *testing.T)
func TestWatchDoesNothingWhenFlagOff(t *testing.T)
```

  Khẳng định trên dòng của fixture, không trên tổng số của lượt.
- [ ] **Step 2: Viết test job**: tên `project_watch`, nhịp 1 phút, `CatchUpLatestOnly`, `RunTimeout` 45 giây; và `WatchedJobs` có đúng tên đó.
- [ ] **Step 3: Chạy để thấy FAIL**, viết code, chạy `GOTEST ./internal/service 'TestWatch'` và `GOTEST ./internal/scheduler ProjectWatch`. Expected: PASS.
- [ ] **Step 4: Thêm metric**: số dự án theo `state`; phát hiện xác nhận theo `kind`; thời gian từ xác nhận tới hết kẹt; thời gian mỗi lượt job. Nhãn chỉ gồm `state` và `kind`. Mã lạ ghi thành `other`.
- [ ] **Step 5: Dọn dòng cũ**: mỗi lượt xóa tối đa 500 dòng có `resolved_at` quá 90 ngày. Thêm khẳng định vào test hiện có.
- [ ] **Step 6: Commit** `feat(watch): record findings every minute`.

### Task 5: Rule `stalled` dùng kết quả mới

**Files:**
- Modify: `server/internal/service/issue_wakeup_stalled_fork.go`
- Test: `server/internal/service/issue_wakeup_stalled_watch_fork_test.go`

**Interfaces:**
- Consumes: `ListOpenWatchFindings`, `GetProjectWatch`, hai flag.
- Produces: `func (s *IssueWakeupService) stalledFromWatch(ctx context.Context, tx pgx.Tx, w db.IssueWakeup, c WakeupCondition) (met bool, fingerprint string, observed map[string]any, handled bool, err error)`, gọi ở đầu `evaluateStalled`.

Quy tắc:
- `handled=false`, tức là dùng cách tính cũ, khi flag `project_watch` tắt hoặc `evaluated_at` cũ hơn 10 phút.
- Khi `project_watch_act` bật: `handled=true`, `met=false`.
- Lấy phát hiện nhóm S đã xác nhận và đã quá `idle_minutes`. Dấu vân tay là danh sách ID đã sắp xếp cộng `#n`, với `n = min(2, floor((now - confirmed_at sớm nhất) / 6 giờ))`. Nhờ vậy một tập không đổi gọi Lead đúng 3 lần.
- `observed` giữ khóa `stalled` và `total`, thêm `reason` và `behind` cho mỗi dòng, tối đa 20 dòng.

- [ ] **Step 1: Viết test**: `TestStalledRuleRemindsAfterSixHours` (lượt 1 lúc 0h, không thêm ở 5h59, lượt 2 ở 6h, lượt 3 ở 12h, không thêm ở 48h) — đây là test G5; `TestStalledRuleIgnoresPersonWaits`; `TestStalledRuleFallsBackWhenWatchIsStale`; `TestStalledRuleSilentWhenPlatformActs`.
- [ ] **Step 2: Chạy để thấy FAIL**, viết hàm, chạy `GOTEST ./internal/service 'Stalled'`. Expected: PASS, gồm mọi test `stalled` cũ khi flag tắt.
- [ ] **Step 3: Commit** `feat(watch): drive the stalled wakeup from recorded findings`.

### Task 6: API, CLI và trang dự án

Cần có trước giai đoạn chỉ ghi, vì đây là chỗ đối chiếu kết quả.

**Files:**
- Create: `server/internal/handler/project_watch_fork.go`, `project_watch_fork_test.go`; `server/cmd/delegora/cmd_project_watch_fork.go`, `cmd_project_watch_fork_test.go`; `packages/core/projects/watch.ts`, `watch.test.ts`; `packages/views/projects/components/project-watch-status.tsx`, `project-watch-status.test.tsx`
- Modify: `server/cmd/server/router.go` (một dòng cạnh `/progress`), `server/cmd/delegora/cmd_project.go` (một dòng `AddCommand`), `packages/core/api/client.fork.ts`, `packages/core/projects/queries.ts` (khóa `watch` dưới `detail`), `packages/views/projects/components/project-overview.tsx` (một dòng), `packages/views/locales/*/projects.json` (mọi locale)

**Interfaces:**
- Produces: `GET /api/projects/{id}/watch`

```json
{"enabled": true, "acting": false, "state": "stalled", "evaluated_at": "…", "monitoring_stopped": false,
 "findings": [{"id": "…", "issue_id": "…", "identifier": "ABC-1", "title": "…", "kind": "run_ended_open", "group": "stalled",
   "since": "…", "behind": 3, "heal_count": 0, "lead_wakes": 1, "next_step": "lead"}]}
```

  `group`: `stalled`, `person` hoặc `warning`. `next_step`: `platform`, `lead` hoặc `person`; ở bước 1 là `lead` cho nhóm `stalled` và `person` cho hai nhóm còn lại. `monitoring_stopped` khi `evaluated_at` cũ hơn 10 phút. Flag tắt trả `{"enabled": false, "findings": []}`. Chỉ trả phát hiện đã xác nhận.
- Produces: `ProjectWatch`, `ProjectWatchSchema`, `projectWatchOptions(wsId, id)`, `ProjectWatchStatus({ projectId })`; `delegora project watch <id> [--output json]`.

- [ ] **Step 1: Viết test server**: đúng dạng trên; người không xem được dự án nhận 404; tên issue ngoài phạm vi xem của người gọi không xuất hiện; `monitoring_stopped` ở 9 và 11 phút.
- [ ] **Step 2: Viết test schema**: thiếu `findings` → mảng rỗng; `kind` lạ được giữ và hiển thị "Chưa rõ nguyên nhân"; `state` lạ → `healthy` nhưng vẫn hiện danh sách; phản hồi hỏng → `enabled: false`.
- [ ] **Step 3: Viết test giao diện**: `enabled: false` không hiện gì; `healthy` hiện một dòng; `stalled` hiện số việc và mở được danh sách; dòng `run_failed*` có nút chạy lại và dòng `long_deferral` có nút "Chạy ngay", cả hai dùng `api.rerunIssue`; `monitoring_stopped` hiện "Giám sát đang ngừng". Liên kết issue dùng `issueRouteRef`.
- [ ] **Step 4: Viết test CLI**: bảng có cột Issue, Nguyên nhân, Từ lúc, Bước tiếp; `--output json` in nguyên phản hồi.
- [ ] **Step 5: Viết code** cho bốn phần. Query làm mới mỗi 60 giây khi trang đang mở. Lời văn theo `conventions.mdx`, đủ mọi locale, không thêm mô tả thừa.
- [ ] **Step 6: Kiểm tra**: `GOTEST ./internal/handler ProjectWatch`; `go test ./cmd/delegora -run ProjectWatch`; `pnpm --filter @delegora/core --filter @delegora/views exec vitest run watch project-watch locales`; `pnpm typecheck`; `pnpm lint`. Mở trang dự án thật ở máy dev, chụp ảnh ba trạng thái ở khổ 1440 và 390.
- [ ] **Step 7: Commit** `feat(watch): show why a project is waiting`.

### Task 7: Bỏ hai chỗ tốn token trong skill

**Files:**
- Modify: `catalog/skills/builtin/planning-squad-lead/SKILL.md:96-106`, `catalog/skills/builtin/sdlc-squad-lead/SKILL.md:304-314`
- Test: `packages/core/squads/planning-skills.test.ts`, `packages/core/squads/sdlc-skills.test.ts`

- [ ] **Step 1: Viết test.** Skill planning chứa `--until-stalled --mode continuous`, không khớp `/--kind every --every 2h/`. Cả hai skill không khớp `/Retry the runs that failed on the provider limit/` và `/wakeup on the request for two hours later/`; cả hai chứa `The platform resumes it when the limit reopens`.
- [ ] **Step 2: Sửa skill.** Dòng đăng ký của planning thành:

```text
delegora issue wakeup create <request> --until-stalled --mode continuous --expires-in 336h --instruction "Some work in the project has no run and no wait. The evidence names each issue and its cause. Act on those issues only."
```

  Đoạn quota của cả hai skill thành:

```text
**Provider limits.** A run that failed on a provider quota or rate limit is not a blocker and says nothing about the work. The platform resumes it when the limit reopens. Register no wakeup for it, do not set the issue to blocked, and end your run. Rerun such a run only when a wakeup names its issue as stalled.
```

  Mục "Stalls" của skill SDLC đổi câu đầu: đọc `delegora project watch <project>` thay vì tự liệt kê mọi issue; phần cách xử lý từng loại giữ nguyên.
- [ ] **Step 3: Chạy** `pnpm catalog:build && pnpm catalog:check` và hai file test. Expected: PASS.
- [ ] **Step 4: Commit** `feat(catalog): let the platform find stalled work for squad leads`.

### Task 8: Đưa bước 1 lên production (cần đồng ý riêng)

- [ ] **Step 1:** Chạy đủ kiểm tra: `make test`, `pnpm typecheck`, `pnpm lint`, `pnpm test`, `pnpm test:scripts`, `pnpm sync:register`, `node scripts/check-migration-numbers.mjs --head HEAD`. Báo riêng test đỏ có từ trước.
- [ ] **Step 2:** Xin đồng ý, rồi triển khai server với hai flag tắt. Kiểm migration đã chạy và các wakeup hiện có vẫn hoạt động.
- [ ] **Step 3:** Bật `project_watch`. Từ lúc này rule `stalled` dùng kết quả mới.
- [ ] **Step 4:** Sau ít nhất 3 ngày, đối chiếu tay **mọi** phát hiện và **mọi** dự án không có lượt chạy trong 2 giờ. Ghi bảng ngoài repo: đúng, báo nhầm, bỏ sót. Đi tiếp khi bỏ sót bằng 0, báo nhầm dưới 5%, mỗi lượt job dưới 10 giây. Báo nhầm hoặc bỏ sót thì thêm test vào Task 2 hoặc 3, sửa, rồi đếm lại 3 ngày.
- [ ] **Step 5:** Phát hành CLI có `project watch`, sau đó mới nâng skill trên các squad (`scripts/upgrade-sdlc-squad.mjs`, chạy thử trước khi `--apply`). Trong cùng lần đó, liệt kê wakeup `every` 2 giờ còn bật của Lead, ở mọi trạng thái issue, và xin đồng ý tắt.

---

# Bước 2: server tự hành động

### Task 9: Bộ lập kế hoạch hành động

**Files:**
- Create: `server/internal/service/project_watch_plan_fork.go`
- Test: `server/internal/service/project_watch_plan_fork_test.go`

**Interfaces:**
- Produces:

```go
type watchActionKind string // actRetry, actRearm, actPromote, actWakeLead, actNotify

type watchFinding struct {
	ID, IssueID, SquadID                              pgtype.UUID
	Kind                                              watchKind
	Behind, HealCount, LeadWakes                      int
	FirstSeen, Confirmed, LastHeal, LastWake          time.Time
	LastActivity                                      time.Time
	RuntimeOnline, QuotaReopened, Rearmable, Reminded bool // Reminded: việc khác chờ nó, hoặc nó là việc cuối
}
type watchLead struct {
	AgentID, SquadID, AnchorIssueID pgtype.UUID // AgentID rỗng: không có Lead
	Runnable                        bool        // runtime sống, không hết ngân sách, squad trên L0, gắn được vào issue
	Pending                         bool        // lượt do giám sát tạo còn chờ hoặc còn chạy
	PendingSince                    time.Time   // rỗng khi lượt đó đã bắt đầu chạy
	WakesLastDay                    int
	LastWake                        time.Time
}
type watchPlanInput struct {
	Findings                          []watchFinding // đã xác nhận
	Leads                             map[pgtype.UUID]watchLead // theo SquadID; UUID rỗng: không có squad
	NoLiveSince, ActSince, NotifiedAt time.Time
	NotifyCount                       int
	QuietHours                        bool
}
type watchAction struct {
	Kind     watchActionKind
	Findings []pgtype.UUID
	Lead     watchLead
	Reason   string // actNotify: person_needed, no_lead, lead_blocked, project_idle, lead_reminded, lead_limit, person_wait, dormant
}
func planWatchActions(in watchPlanInput, now time.Time) []watchAction
```

- [ ] **Step 1: Viết test bảng** `TestPlanWatchActions`, mỗi dòng một quy tắc ở mục 6:

| Tình huống | Kết quả |
| --- | --- |
| `run_failed_infra`, runtime sống, chưa sửa lần nào | `actRetry` |
| như trên, lần hai sau 59 và 61 phút | không có gì; `actRetry` |
| như trên, đã 2 lần trong 24 giờ | `actWakeLead` |
| `run_failed_infra`, runtime mất | `actNotify person_needed`, không `actRetry` |
| `release_missed`, `Rearmable`, lần đầu | `actRearm`; sau 5 phút chưa có lượt → `actWakeLead` |
| `release_missed`, không `Rearmable` | chờ 5 phút từ lúc xác nhận → `actWakeLead` |
| `long_deferral`, `QuotaReopened`, chưa nhả | `actPromote`, không báo người |
| `long_deferral` không `QuotaReopened`; `budget_hold`, `runtime_offline`, `queue_not_claimed`, `run_too_long`, `churn`, `waits_on_held_project` | `actNotify person_needed`, ngay, không gọi Lead |
| 3 phát hiện cùng squad | một `actWakeLead` chứa cả 3 |
| Lead đang `Pending` | không có `actWakeLead` |
| lượt gọi Lead gần nhất cách 59 phút | không có `actWakeLead` |
| phát hiện đã gọi 3 lần, hoặc squad đã 6 lượt/ngày | `actNotify lead_limit` |
| Lead không `Runnable` / không có Lead | `actNotify lead_blocked` / `no_lead`, ngay |
| `PendingSince` quá 2 giờ | `actNotify lead_blocked` |
| `NoLiveSince` 1h59 và 2h01 | không có gì; `actNotify project_idle` |
| gọi Lead lần hai (6 giờ) | `actWakeLead` và `actNotify lead_reminded` |
| giờ yên lặng | không `actWakeLead`, vẫn `actNotify` |
| nhóm H, 23h và 25h | không có gì; `actNotify person_wait` |
| `person_assigned`, không `Reminded`; `app_action_pending` | không bao giờ báo |
| `LastActivity` trước `ActSince` hơn 7 ngày | chỉ một `actNotify dormant` |

- [ ] **Step 2: Viết test nhịp nhắc**: báo ở ngày 0, 1, 2, 3 rồi mỗi 7 ngày; nhóm H mỗi 3 ngày, sau 3 lần thì mỗi 7 ngày. Mỗi lần gọi trả tối đa một `actNotify` cho dự án.
- [ ] **Step 3: Chạy để thấy FAIL**, viết `planWatchActions` (không đọc đồng hồ, không chạm database), chạy lại. Expected: PASS.
- [ ] **Step 4: Commit** `feat(watch): plan the cheapest next step for stalled work`.

### Task 10: Server tự sửa

**Files:**
- Create: `server/internal/service/project_watch_heal_fork.go`
- Modify: `server/pkg/db/queries/project_watch.sql`
- Test: `server/internal/service/project_watch_heal_fork_test.go`

**Interfaces:**
- Consumes: `watchAction`, `loadWatchSnapshot`, `classifyProject`.
- Produces: `func (s *ProjectWatchService) retryRun(ctx, finding db.ProjectWatchFinding) (bool, error)`; `rearmRelease(ctx, finding) (bool, error)`; `promoteDeferred(ctx, finding) (bool, error)`. `true` khi đã làm. `false` khi tình hình đã đổi.

Quy tắc chung, dùng cho cả Task 11: trong một transaction, khóa `agent` rồi `lock_task_owner_rows`; phân loại lại issue; khác `Kind` hoặc dự án/công ty đã tạm dừng thì bỏ; tăng bộ đếm bằng `UPDATE … WHERE heal_count = <giá trị đã đọc>`; tạo lượt trong cùng transaction.

- `retryRun` dùng `CreateRetryTask` như `MaybeRetryFailedTask`, gồm overlay MCP, chuyển source context và sao chép kênh trả lời. Nâng `max_attempts` thành `attempt + 1`. Không dùng `RerunIssue`.
- Issue đang `blocked` do chính lượt hỏng đó đưa vào (dòng `issue_status_transition` gần nhất có `task_id` là lượt hỏng và `created_at` không trước `completed_at` của lượt đó) thì trả về `in_progress` trong cùng transaction. `blocked` do người hoặc agent đặt thì giữ.
- `rearmRelease` đặt `condition_state=''`, `next_fire_at=now()` cho rule `blockers_done`. `Rearmable` chỉ đúng khi issue có rule đó và không còn blocker mở.
- `QuotaReopened`: sau lúc lượt bị hoãn, có lượt `completed` khác trên cùng `runtime_id` của agent cùng `model`. `promoteDeferred` đặt `fire_at = now()` và để đường nhả lượt sẵn có làm phần còn lại. `heal_count` chặn lần thứ hai cho cùng lượt.

- [ ] **Step 1: Viết test:**

```go
func TestRetryKeepsTheOriginalAttribution(t *testing.T) // originator, accountable, originator_source bằng lượt cha; RunClassOfTask bằng lượt cha
func TestRetryIsHeldByBudgetLikeItsParent(t *testing.T) // claimRefusalFor trả lý do ngân sách
func TestRetryRestoresOnlyThePlatformsBlockedStatus(t *testing.T)
func TestRetrySkipsWhenARunStartedMeanwhile(t *testing.T)
func TestRearmReleasesAnUnblockedIssueOnce(t *testing.T) // sau một wakeTick có đúng 1 lượt chạy
func TestPromoteNeedsSuccessOnSameRuntimeAndModel(t *testing.T)
```

- [ ] **Step 2: Chạy để thấy FAIL**, viết code, chạy `GOTEST ./internal/service 'TestRetry(Keeps|IsHeld|Restores|Skips)|TestRearm|TestPromoteNeeds'`. Expected: PASS.
- [ ] **Step 3: Commit** `feat(watch): recover infrastructure failures without waking a lead`.

### Task 11: Gọi Lead

**Files:**
- Create: `server/internal/service/project_watch_lead_fork.go`
- Modify: `server/internal/daemon/prompt.go:409` (câu riêng cho rule `project_watch`), `server/internal/service/issue_blocker.go` (`systemTriggerSummary`), `packages/views/issues/components/wakeup-activity.tsx` và locale của nó
- Test: `server/internal/service/project_watch_lead_fork_test.go`, `server/internal/daemon/prompt_project_watch_fork_test.go`, `packages/views/issues/components/wakeup-activity.test.tsx`

**Interfaces:**
- Produces: `const SystemRuleProjectWatch = "project_watch"`; `func (s *ProjectWatchService) resolveLeads(ctx, tx, snap watchSnapshot, findings []watchFinding) (map[pgtype.UUID]watchLead, error)`; `func (s *ProjectWatchService) wakeLead(ctx, action watchAction) (bool, error)`; `func watchEvidence(findings []watchFinding, issues map[pgtype.UUID]watchIssue) string`.

Quy tắc:
- Dòng `issue_wakeup` có `system_rule='project_watch'` được tạo khi cần bằng `CreateSystemWakeup`, `next_fire_at` rỗng và `event_types` rỗng, nên `IssueWakeupService` không bao giờ tự kích hoạt nó. `wakeLead` tự tạo lượt bằng `CreateWakeupTask`; không đi qua `dispatchSystem`, vì hàm đó từ chối issue ở backlog và chọn người nhận theo issue.
- Vẫn kiểm: `guardRunProjectAccess`, `CompanyVerdict`, `projectPauseHolds`, mức tự chủ của squad, `guardIssueNotInTriage`. Bị từ chối thì trả `false`, Lead được đánh dấu không `Runnable`, và lượt lập kế hoạch sau báo người.
- Nguồn gốc lượt chạy lấy từ `childDoneRunAs`. `is_leader_task` và `squad_id` theo Lead đã chọn. Giữ phiên cũ như mọi lượt khác.
- Chọn Lead và issue gắn theo đúng thứ tự ở mục 6.2 của spec. Issue kẹt mà đang ở backlog hoặc còn blocker thì không gắn được: không `Runnable`.
- Nội dung, tiếng Anh, tối đa 20 dòng, không quá 4.000 ký tự:

```text
The platform found work in this project that has no run and nothing it is waiting for. It already checked the whole project; do not scan it again.

- ABC-12 (in_progress): the last run ended and the issue is still open. 3 issues wait behind it.
…and 4 more: `delegora project watch <project id>`.

For each issue, end with one of these: start or queue its next run; record what it waits for (a blocker, a queue position or a wakeup with a deadline); or assign it to a person or file a proposal when only a person can decide. A comment alone leaves it stalled.
```

- [ ] **Step 1: Viết test:** `TestResolveLeadOrder` (bốn mức và trường hợp không có ai); `TestWakeLeadCoversAllFindingsInOneRun` (1 lượt, `lead_wakes` của cả 3 dòng tăng 1, cùng `last_task_id`); `TestWakeLeadRespectsPauseQuietBudgetAndAutonomy`; `TestWakeLeadWorksForFlowRequests`; `TestWatchRuleNeverFiresByItself` (một `wakeTick` không tạo lượt); `TestWakeLeadRunIsClaimable` (đi qua truy vấn nhận lượt thật); `TestWatchEvidenceIsBounded`.
- [ ] **Step 2: Viết test prompt**: lượt có `WakeupSystemRule: "project_watch"` không chứa "sub-issue rule"; hai rule cũ giữ nguyên câu. Daemon cũ vẫn chạy được vì hướng dẫn nằm trong nội dung.
- [ ] **Step 3: Viết code**, chạy `GOTEST ./internal/service 'ResolveLead|WakeLead|WatchRule|WatchEvidence'`, `go test ./internal/daemon -run Prompt`, test giao diện. Expected: PASS.
- [ ] **Step 4: Commit** `feat(watch): wake the responsible lead with the causes it needs`.

### Task 12: Báo người

**Files:**
- Create: `server/internal/service/project_watch_notify_fork.go`
- Modify: `server/internal/inbox/registry.go` (nhóm rỗng, luôn gửi), `server/internal/inbox/snooze.go` (không thêm vào `wakingTypes`), `server/internal/integrations/wecom/strings.go`, `packages/core/types/inbox.ts`, `packages/core/inbox/filters.ts`, `packages/views/inbox/components/inbox-detail-label.tsx`, `packages/views/locales/*/inbox.json`, `apps/mobile/components/inbox/detail-label.tsx`, `apps/mobile/locales/*/inbox.json`
- Test: `server/internal/service/project_watch_notify_fork_test.go`; test registry và nhãn sẵn có

**Interfaces:**
- Consumes: `watchAction` loại `actNotify`, `inbox.Deliver`, `inbox.NewIssueAudience`.
- Produces: `func (s *ProjectWatchService) notify(ctx, project db.Project, action watchAction) (bool, error)`; `func (s *ProjectWatchService) clearNotice(ctx, project db.Project) error`.

Quy tắc:
- Đọc [apps/mobile/AGENTS.md](../../../apps/mobile/AGENTS.md) trước khi sửa mobile.
- Thông báo gắn vào request; không có request thì gắn vào issue kẹt lâu nhất. `details` chứa `reason`, `project_id`, số việc và tối đa 5 dòng `{identifier, kind}`; client dịch, không lưu câu chữ. `reason` là `dormant` hoặc `project_idle` thì có gợi ý Tạm dừng dự án.
- Người nhận theo thứ tự ở mục 6.3 của spec, người đầu tiên mà `Sees` đúng. Nếu mức cuối (chủ và quản trị) cũng không ai xem được, gửi cho chủ workspace một dòng không nêu tên issue hay dự án.
- `notified_at` và `notify_count` cập nhật trong cùng transaction với dòng inbox, chỉ khi `inserted`.
- Hết phát hiện thì `ArchiveInboxByIssueAndType` và đặt lại `notify_count`.
- Dự án có `error_since` quá 30 phút: báo chủ và quản trị một lần mỗi ngày.

- [ ] **Step 1: Viết test:** `TestNotifyPicksFirstPersonWhoSeesTheProject`; `TestNotifyHidesPrivateProjectNames` (Review Focus 4); `TestNotifyOncePerProject` (3 phát hiện, 1 dòng); `TestNotifyJoinsASnooze`; `TestClearNoticeArchivesIt`; `TestNotifyReportsAFailingWatch`.
- [ ] **Step 2: Viết code và nhãn ở mọi client, mọi locale.** Nhãn tiếng Việt: "Dự án cần bạn xem".
- [ ] **Step 3: Chạy** `GOTEST ./internal/service 'TestNotify|TestClearNotice'`, `go test ./internal/inbox ./internal/integrations/wecom`, `pnpm --filter @delegora/core --filter @delegora/views exec vitest run inbox locales`, và các lệnh kiểm tra của mobile. Expected: PASS.
- [ ] **Step 4: Commit** `feat(watch): tell a person when agents cannot move a project`.

### Task 13: Nối bước 2 và mô phỏng thời gian

**Files:**
- Modify: `server/internal/service/project_watch_fork.go`, `server/internal/handler/project_watch_fork.go` (`acting`, `next_step`)
- Test: `server/internal/service/project_watch_simulation_fork_test.go`

**Interfaces:**
- Produces: `EvaluateProject` gọi `planWatchActions` rồi thực thi khi `project_watch_act` bật; đặt `act_since` lần đầu và giữ nguyên khi flag tắt rồi bật lại. Lỗi một hành động không chặn hành động khác.

- [ ] **Step 1: Viết mô phỏng** với đồng hồ giả bước 1 phút, chỉ đánh giá dự án của fixture:

```go
func TestProjectWithoutAnyRuleIsWatched(t *testing.T) // G7: không có wakeup nào; việc kẹt vẫn tới Lead
func TestHealthyProjectCostsNoRuns(t *testing.T)      // 48 giờ, có lượt chạy và hàng đợi luân phiên: 0 lượt từ giám sát, 0 thông báo
func TestStalledProjectEscalates(t *testing.T)        // phút 21: 1 lượt Lead; 2h21: báo người; 6h21: lượt 2; 12h21: lượt 3; tới ngày 30: không thêm lượt, vẫn nhắc
func TestLeadThatNeverFixesIsBounded(t *testing.T)    // Lead chạy lại việc, việc hỏng tiếp: tối đa 6 lượt/ngày, có báo người
func TestLeadFailingOnQuotaReachesAPerson(t *testing.T)
func TestTurningActionsOnDoesNotWakeOldWork(t *testing.T) // 20 issue im 8 ngày: 0 lượt, 1 thông báo
func TestPauseBeforeActionCreatesNothing(t *testing.T)    // Review Focus 3
func TestTwoServersActOnce(t *testing.T)                  // hai transaction đồng thời: 1 lượt
func TestActionRacingANewRun(t *testing.T)
func TestActionRacingIssueDeletion(t *testing.T)
func TestActFlagOffOnlyRecords(t *testing.T)
```

- [ ] **Step 2: Viết test khóa** theo mẫu `server/internal/handler/chat_send_claim_deadlock_test.go`: `wakeLead` xen kẽ với một lần enqueue thường trên cùng agent và issue, không deadlock.
- [ ] **Step 3: Chạy để thấy FAIL**, nối code, chạy `GOTEST ./internal/service 'Project|Watch|Lead|Action|Act|Stalled'`. Expected: PASS.
- [ ] **Step 4: Thêm metric** số lần tự sửa theo loại, số lượt Lead, số thông báo theo `reason`. `next_step` của API lấy từ `planWatchActions`.
- [ ] **Step 5: Commit** `feat(watch): act on stalled projects behind project_watch_act`.

### Task 14: Kiểm thử đầu cuối

**Files:**
- Create: `e2e/project-watch.spec.ts`, `e2e/project-watch-helpers.ts`

- [ ] **Step 1: Viết daemon giả** theo mẫu `e2e/durable/shadow.spec.ts`: nhận, bắt đầu, hoàn tất hoặc báo hỏng lượt qua route thật. Không chạy CLI agent nào. Dịch thời gian bằng cách lùi mốc trong database của stack e2e, không thêm API chỉnh giờ vào sản phẩm.
- [ ] **Step 2: Viết hai kịch bản.**
  - Dự án đi tới đích: request có 4 issue; lần lượt gặp hỏng vì quota, runtime mất, blocker xong mà tín hiệu mở khóa bị mất, Lead hỏng một lần. Cuối cùng mọi issue và request đóng, không còn phát hiện mở, số lượt Lead do giám sát tạo không quá 2.
  - Agent bó tay: Lead luôn kết thúc mà không sửa. Người dùng thấy thông báo trong inbox và danh sách nguyên nhân trên trang dự án; trang dự án ở khổ 390 không tràn ngang.
- [ ] **Step 3: Chạy** `pnpm exec playwright test e2e/project-watch.spec.ts` trên stack riêng có database `_test` và cả hai flag bật. Expected: PASS hai lần liên tiếp.
- [ ] **Step 4: Commit** `test(watch): drive a project through every stall to the end`.

### Task 15: Đăng ký và kiểm tra toàn bộ

- [ ] **Step 1:** Chạy `pnpm sync:register`, sửa `why` của mục mới thành mô tả tính năng, rồi `pnpm sync:register --check` và `pnpm sync:contract`. Expected: PASS.
- [ ] **Step 2:** Chạy `make test`, `pnpm typecheck`, `pnpm lint`, `pnpm test`, `pnpm test:scripts`, `git diff --check`. Test đỏ từ trước phải được chứng minh bằng cách chạy trên commit trước Task 1.
- [ ] **Step 3:** Đọc lại spec mục 5–10 và đối chiếu từng dòng với test. Thiếu thì thêm test trước.
- [ ] **Step 4:** Commit `chore(watch): register the project watch with upstream sync`.

### Task 16: Đưa bước 2 lên production (cần đồng ý riêng)

- [ ] **Step 1:** Chỉ bắt đầu khi Task 8 đạt tiêu chí. Triển khai với `project_watch_act` tắt và so kết quả vài giờ.
- [ ] **Step 2:** Xin đồng ý, bật `project_watch_act`. Theo dõi 24 giờ đầu: số lượt Lead, số thông báo, lượt tự chạy lại. Tắt flag ngay nếu có lượt được tạo cho dự án tạm dừng, có hơn 6 lượt/ngày cho một squad, hoặc báo nhầm hàng loạt.
- [ ] **Step 3:** Theo dõi 14 ngày. Báo cáo: số lượt Lead mỗi ngày trước và sau, tỷ lệ lượt có hành động, thời gian gỡ kẹt, việc kẹt nào không được báo.
- [ ] **Step 4:** Khi đạt, làm một thay đổi: bật mặc định hai flag; bỏ dòng đăng ký `--until-stalled` khỏi hai skill Lead và sửa test skill; cập nhật `apps/docs/content/docs/issue-wakeups*.mdx`, `projects*.mdx` và trang CLI ở mọi locale. Trước đó không viết tài liệu, vì tính năng còn sau flag tắt mặc định.
