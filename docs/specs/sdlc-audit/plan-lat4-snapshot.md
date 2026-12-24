# Lát 4: chế độ snapshot

Đọc [plan.md](plan.md) trước. Không phụ thuộc lát 1–3.

### Task 20: Server hiểu `snapshot`

**Files:**
- Modify: `server/pkg/protocol/messages.go` (hằng `DaemonCapabilityLocalSnapshotV1 = "local-snapshot-v1"`)
- Modify: `server/internal/handler/project_resource.go` (kiểm giá trị; cổng lúc lưu), `server/internal/handler/daemon.go` (hai lời gọi trong `buildClaimedTaskResponse`), `server/internal/handler/agent.go` (trường `snapshot_key`), `server/internal/handler/config.go` (`local_snapshot_supported`)
- Modify: `server/internal/issueworkflow/flowdoc.go`, `flowdoc_validate_rules.go` (`Policy.WorkspaceAccess string`, JSON `workspace_access`); `packages/core/types/flow-draft.ts` và `packages/core/api/schemas.fork.ts` (cùng trường, để trình soạn flow không làm mất nó khi lưu)
- Create: `server/internal/handler/project_snapshot_fork.go`
- Test: `server/internal/handler/project_snapshot_fork_test.go`, `server/internal/issueworkflow/flowdoc_validate_test.go`, `packages/core/api/schemas.test.ts` (tài liệu có `workspace_access` đi qua schema còn nguyên)

**Interfaces:**
- Produces:
  - `localDirectoryModeSnapshot = "snapshot"`
  - `func (h *Handler) applySnapshotMode(ctx context.Context, issue db.Issue, resources []ProjectResourceData) (out []ProjectResourceData, key string)`: khi flow của request khai `workspace_access: "snapshot"`, đổi `execution_mode` của mọi `local_directory` trong **bản trả về** thành `snapshot`, bỏ `auto_merge`; không ghi CSDL. Áp cho cả task của flow (`flowTaskRun`) lẫn chính request do lead chạy (`loadFlowRun`). `key` là id của request; không có flow thì là id của issue.
  - `func snapshotClaimBlockReason(resources []ProjectResourceData, runtime db.AgentRuntime, has bool) string`
  - JSON claim có `snapshot_key`

- [ ] **Step 1: Viết test**

```go
func TestValidateLocalDirectoryRefAcceptsSnapshot(t *testing.T)     // and refuses auto_merge with it
func TestPolicyWorkspaceAccessAcceptsOnlySnapshot(t *testing.T)     // "" and "snapshot" pass, "x" -> error on policy.workspace_access
func TestClaimOfAFlowTaskIsSnapshot(t *testing.T)                   // project resource stored in_place, claim says snapshot, row unchanged
func TestClaimOfTheRequestByTheLeadIsSnapshot(t *testing.T)         // same key as its tasks
func TestClaimOfAnotherSquadKeepsTheProjectMode(t *testing.T)       // A15
func TestClaimOnAnOldDaemonIsCancelledWithAReason(t *testing.T)     // no capability -> cancelled, reason names the update
func TestSavingSnapshotNeedsACapableDaemon(t *testing.T)            // 422 daemon_version_unsupported
```

- [ ] **Step 2: Chạy `go test -p 1 ./internal/issueworkflow ./internal/handler -run 'Snapshot|WorkspaceAccess|Claim'`.** Expected: FAIL.
- [ ] **Step 3: Viết mã.** Gọi `applySnapshotMode` ngay sau khi `resp.ProjectResources` được điền và trước `worktreeClaimBlockReason`.
- [ ] **Step 4: Chạy lại test, cộng `-run 'Worktree|LocalDirectory'`.** Expected: PASS.
- [ ] **Step 5: Commit** `feat(projects): add a read-only snapshot mode for local folders`

### Task 21: Daemon tạo và dùng bản chụp

**Files:**
- Create: `server/internal/daemon/snapshot_fork.go`, `server/internal/daemon/snapshot_gc_fork.go`
- Modify: `server/internal/daemon/local_directory.go` (hằng, `ValidateExecutionMode`, `UsesSnapshot()`, `localDirectoryAssignmentForTask`), `daemon.go` (`acquireLocalDirectoryLockIfNeeded` bỏ khóa; `runTask` chuẩn bị bản chụp), `client.go` (khai năng lực), `types.go` (`SnapshotKey`), `gc.go` (một lời gọi), `diskusage.go` (bỏ qua `.snapshots`)
- Test: `server/internal/daemon/snapshot_fork_test.go`

**Interfaces:**
- Consumes: `snapshot_key`, `DaemonCapabilityLocalSnapshotV1` (Task 20)
- Produces:
  - `func (d *Daemon) ensureSnapshot(ctx context.Context, a *localDirectoryAssignment, workspaceID, key, resourceID string) (Snapshot, error)`; `Snapshot{ Path, ManifestPath, HeadSHA string; Dirty bool; Unreadable []string }`
  - Bản chụp ở `<WorkspacesRoot>/.snapshots/<workspace>/<key>/<resource>/tree`, `manifest.json` nằm cạnh `tree`
  - Agent chạy trong workdir riêng thông thường; `project` trong workdir là symlink tới `tree`; biến `DELEGORA_PROJECT_SNAPSHOT` và `DELEGORA_PROJECT_SNAPSHOT_MANIFEST`

Quy tắc: tạo trong thư mục tạm cạnh đích rồi `rename`, dưới khóa tệp theo khóa bản chụp; lượt đến sau chờ và dùng lại. Git: `git clone --local`, checkout detached tại HEAD, gỡ remote. Không phải git: giữ `localPathLocks` không làn trong lúc sao chép; mặc định tối đa 2 GiB (`DELEGORA_SNAPSHOT_MAX_BYTES`); symlink trỏ ra ngoài thư mục không được chép và ghi vào `Unreadable`. Đặt quyền chỉ đọc sau cùng.

- [ ] **Step 1: Viết test**

```go
func TestEightRunsOfOneSquadShareASnapshot(t *testing.T)       // A12: resource in_place + snapshot claim, 8 concurrent, none waits, one clone
func TestLeaderReadsTheSnapshotButNeverAnInPlaceFolder(t *testing.T)
func TestSnapshotOfASubfolderOfARepo(t *testing.T)
func TestSnapshotIgnoresLaterEdits(t *testing.T)               // A14: edit and commit in the source, tree unchanged
func TestSnapshotLeavesNoBranchOrWorktreeInTheSource(t *testing.T)
func TestSnapshotReportsUncommittedChanges(t *testing.T)       // Dirty true, change not in tree
func TestSnapshotListsSubmodulesAndLFSPointers(t *testing.T)   // both in Unreadable
func TestSnapshotOfAPlainFolderWaitsForAnInPlaceRun(t *testing.T) // waits only for the copy
func TestSnapshotOverTheLimitNamesTheFolder(t *testing.T)
func TestSnapshotSkipsSymlinksOutOfTheFolder(t *testing.T)
func TestInterruptedSnapshotIsRebuilt(t *testing.T)
func TestSnapshotRefreshesForANewRequest(t *testing.T)
func TestInPlaceRunsOfAnotherSquadStillTakeTheirLane(t *testing.T) // A15
func TestSnapshotGC(t *testing.T)                              // request done -> removed; open -> kept; orphan older than 14 days -> removed; read-only files are removed
```

- [ ] **Step 2: Chạy `go test ./internal/daemon -run 'Snapshot|InPlace'`.** Expected: FAIL.
- [ ] **Step 3: Viết mã.** Trong `runTask`, khi `localAssignment.UsesSnapshot()` thì tạo bản chụp rồi đặt `localAssignment = nil` cho phần còn lại, để lượt chạy đi đúng đường workdir do daemon quản lý. GC dùng `GetIssueGCCheck` với khóa bản chụp. `localDirectoryAssignmentForTask` trả bản gán cho lead khi chế độ là `snapshot`; với `in_place` và `worktree` lead vẫn không gắn thư mục. Tài nguyên trỏ vào thư mục con của một repo git thì clone cả repo và `Path` là thư mục con tương ứng.
- [ ] **Step 4: Chạy lại test, cộng `-run 'LocalPath|LocalDirectory|GC'` và `-race`.** Expected: PASS.
- [ ] **Step 5: Commit** `feat(daemon): share one read-only snapshot across an audit's runs`

### Task 22: Lựa chọn trong cài đặt dự án

**Files:**
- Modify: `packages/core/types/project.ts` (`LocalDirectoryExecutionMode` thêm `"snapshot"`), `packages/core/api/schemas.ts`, `packages/core/config/index.ts`, `packages/core/platform/auth-initializer.tsx` (`localSnapshotSupported`)
- Modify: `packages/views/projects/components/local-directory-mode-options.tsx`, `project-resources-section.tsx`, `local-directory-hint.tsx`, `packages/views/modals/create-project.tsx`, `packages/views/locales/*/projects.json`
- Test: `local-directory-mode-options.test.tsx`, `project-resources-local-directory.test.tsx`, `packages/core/api/schemas.test.ts`

**Interfaces:**
- Consumes: `local_snapshot_supported` (Task 20)
- Produces: khóa dịch `resources.mode_snapshot_title` ("Kiểm định (chỉ đọc, song song)" / "Audit (read-only, parallel)"), `mode_snapshot_description` ("Mọi squad chỉ đọc một bản chụp của thư mục này. Không có thay đổi nào được ghi lại." / "Every squad reads a snapshot of this folder. No run can change it."), `mode_badge_snapshot`

- [ ] **Step 1: Viết test**

```ts
it("offers snapshot for a folder that is not a git repository")
it("hides snapshot when the server does not declare support")
it("shows an unknown mode from a newer server without changing it on save")
it("shows the audit badge for a snapshot folder")
```

- [ ] **Step 2: Chạy `pnpm --filter @delegora/views exec vitest run projects/components`.** Expected: FAIL.
- [ ] **Step 3: Viết mã**, bản dịch cho mọi locale có `projects.json`. Bật snapshot không cho chọn tự hợp nhất.
- [ ] **Step 4: Chạy lại test, `pnpm typecheck`, `pnpm lint`; chụp màn hình hộp chọn ở giao diện sáng và tối.** Expected: PASS.
- [ ] **Step 5: Commit** `feat(views): let a project folder be audit-only`

### Task 23: Tài liệu người dùng cho chế độ mới

**Files:**
- Modify: `apps/docs/content/docs/project-resources*.mdx`, `cli*.mdx`, `daemon-runtimes.mdx`, `environment-variables*.mdx` (mọi locale đang có)

- [ ] **Step 1: `rg -l "in_place|execution_mode|worktree" apps/docs/content/docs`** và sửa mọi trang nói dự án chỉ có hai chế độ.
- [ ] **Step 2: Thêm `DELEGORA_SNAPSHOT_MAX_BYTES`** vào các trang biến môi trường.
- [ ] **Step 3: Chạy `pnpm --filter @delegora/docs test` và `git diff --check`.** Expected: PASS.
- [ ] **Step 4: Commit** `docs: describe the snapshot mode`
