# Giai đoạn 2: máy do Delegora vận hành — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Người tự đăng ký dùng được thẻ việc mà không cài gì, trên một máy cách ly do Delegora cấp.

**Architecture:** `platform-management` cài hợp đồng Fleet mà server đã gọi (`/api/v1/nodes`, `/api/v1/pat/verify`) và một cổng mô hình; mỗi workspace một container chạy daemon hiện có. Server thu hẹp token `mcn_` về một workspace và các route daemon.

**Tech Stack:** Go (platform-management, server), PostgreSQL, sqlc, Docker Engine API, React.

**Spec:** [spec-phase2.md](spec-phase2.md). Làm sau [plan-phase1.md](plan-phase1.md).

## Global Constraints

- Đọc [AGENTS.md](../../../AGENTS.md). Không khóa ngoại; index tạo `CONCURRENTLY`, mỗi index một file, đăng ký trong `server/cmd/migrate/main.go`.
- Code fork nằm trong file fork; chạy `pnpm sync:register` trước khi push.
- Cờ `managed_machine` mặc định tắt.
- Khóa nhà cung cấp mô hình không bao giờ có trên máy khách, trong log hay phản hồi.
- Token máy gắn một workspace; chỉ dùng trên route daemon cần.
- Chưa cấu hình trần thì cổng mô hình từ chối mọi yêu cầu.
- Mỗi workspace nhiều nhất một máy; không hoạt động 30 phút thì dừng; tạo hỏng thử lại tối đa 3 lần.
- Test DB dùng CSDL test riêng; không chạy trên CSDL đang phục vụ. Không triển khai hay khởi động lại dịch vụ đang chạy.
- Tài liệu, commit, test fixture viết theo "Public Repository Writing": không địa chỉ máy chủ thật, không số liệu giá.

## Review Focus

1. Token máy của workspace A gửi `workspace_id` của B trong thân yêu cầu daemon: bị 403 (Task 2).
2. Hai việc đến cùng lúc cho workspace chưa có máy: chỉ tạo một máy (Task 4).
3. Máy bị dừng vì rảnh đúng lúc có việc mới: việc không kẹt, máy khởi động lại (Task 4).
4. Chạm trần giữa một lượt đang chạy: lượt kết thúc với lý do đọc được, không thử lại vô hạn (Task 5, 7).
5. Gỡ máy khi còn lượt chạy: lượt bị hủy rõ ràng, token bị từ chối ngay sau hạn cache (Task 4).

---

### Task 1: Thử nghiệm daemon chạy bằng token máy

**Files:**
- Create: `docs/specs/non-tech-experience/fleet-spike.md`

- [x] **Step 1:** Trên máy phát triển, dựng server với `DELEGORA_CLOUD_URL` trỏ tới một server giả trả `/api/v1/pat/verify` hợp lệ; chạy `delegora login --token mcn_...` rồi `delegora daemon start` trong một container.
- [x] **Step 2:** Ghi đầy đủ danh sách route daemon đã gọi (từ log server) khi khởi động, đăng ký, chạy một việc và tắt.
- [x] **Step 3:** Ghi rõ lời gọi nào nằm ngoài nhóm route daemon (ví dụ `GET /api/me`). Danh sách này là danh sách cho phép của Task 2.
- [x] **Step 4:** Chạy một lượt agent qua một proxy chuyển tiếp đơn giản đặt ở `ANTHROPIC_BASE_URL`, xác nhận streaming và ghi dạng thông tin usage.
- [x] **Step 5: Cổng.** Daemon không chạy được bằng `mcn_` mà không cần route người dùng ghi dữ liệu: dừng, chỉnh spec 4.3 theo kết quả, rồi mới tiếp.

### Task 2: Server — thu hẹp token máy

**Files:**
- Modify: `server/internal/auth/cloud_pat.go` (`fleetVerifyResponse`, `CloudPATIdentity` thêm `WorkspaceID`)
- Modify: `server/internal/middleware/daemon_auth.go`, `server/internal/middleware/auth.go`
- Create: `server/internal/middleware/cloud_pat_scope_fork.go` và test

**Interfaces — Produces:** verify trả `{"valid":true,"owner_id","workspace_id","instance_id","instance_record_id"}`; thiếu `workspace_id` coi như không hợp lệ (`reason="workspace_missing"`). `func cloudPATRouteAllowed(method, pattern string) bool`.

- [x] **Step 1: Test hỏng:** token hợp lệ trên route daemon đúng workspace → qua; workspace khác trong đường dẫn hoặc thân → 403; route người dùng (ví dụ `POST /api/agents`) → 403; mỗi route trong danh sách của Task 1 → qua; verify thiếu `workspace_id` → 401.
- [x] **Step 2:** `(cd server && go test ./internal/auth ./internal/middleware)` → FAIL.
- [x] **Step 3:** Cài; ràng workspace vào context cùng khóa mà nhánh `mdt_` dùng, để `requireDaemonWorkspaceAccess` áp dụng sẵn.
- [x] **Step 4:** chạy lại và `go test ./internal/handler -run Daemon` → PASS.
- [ ] **Step 5: Commit** `fix(auth): bind node tokens to one workspace and the daemon routes`

**Ghi chú Task 2:**

- Quy tắc: toàn bộ nhóm `/api/daemon` được qua, với mọi phương thức, và chỉ khi workspace trong đường dẫn, query, header `X-Workspace-ID` và trường `workspace_id` ở thân (khóa không phân biệt hoa thường, như bộ giải mã của handler) đều bằng workspace của token. Slug không so được nên bị 403. Mọi route khác bị 403, gồm `POST /api/tokens/current/renew`.
- Token không có `workspace_id` hợp lệ trong phản hồi verify bị coi là không hợp lệ (`workspace_missing`, 401). Cache Redis giữ thêm `WorkspaceID`; mục cache thiếu trường này bị bỏ qua.
- Ràng buộc đi qua cùng khóa context `ctxKeyDaemonWorkspaceID` và chủ sở hữu token như nhánh `mdt_`. Hai chỗ trong handler phải đổi một dòng vì token `mcn_` không mang `daemon_id` và vẫn có `X-User-ID`: `daemonRuntimeBindingAllowed` (runtime phải thuộc chủ token, như người dùng) và `ListDaemonWorkspaces` (chỉ trả workspace của token, không trả mọi workspace của chủ token).
- Các test cũ dùng `mcn_` trên route người dùng được cập nhật: fixture Fleet thêm `workspace_id`, và hai chỗ từng mong 200 khi `mcn_` đọc route người dùng (`/api/agents`, `/api/workspaces/{id}/plugins`) nay mong 403.
- **A1:** `/api/me` và `/api/workspaces` bị từ chối với `mcn_`, vì lần đo chỉ thấy bước `login` của CLI gọi chúng. Entrypoint của máy (Task 4) phải ghi cấu hình daemon mà không chạy `login`.
- **A2:** Gia hạn token không phải route được phép. Việc gia hạn token ngắn hạn thuộc về Fleet (Task 3). Mục mở cho Task 3: server không gia hạn `mcn_`; Fleet phải cấp token còn hạn đủ lâu hoặc đổi token trong máy, vì daemon bỏ qua 403 của `POST /api/tokens/current/renew`.
- Bước 2 (chạy test thấy FAIL) không được quan sát: cài đặt được viết trước lần chạy test đầu tiên; các test mới chỉ chạy khi đã có mã.
- Chưa kiểm chứng: bước nối `delegora daemon start` thật với server đã đổi (chỉ có test middleware và handler); `GET /api/daemon/ws` chưa chạy qua kết nối WebSocket thật.

### Task 3: Fleet — dữ liệu, token, API node

**Files:**
- Create: `server/migrations/<N>_platform_node.up.sql` và các file index
- Create: `platform-management/internal/fleet/{store.go,token.go,api.go,driver.go}` và test; `platform-management/queries/fleet.sql`
- Modify: `platform-management/cmd/platform-server/main.go` (đăng ký `server.Route`), `platform-management/internal/schemacheck/schemacheck.go`, `platform-management/internal/config/`

**Interfaces — Produces:**

```go
type Node struct { ID, WorkspaceID, OwnerID, InstanceID, Name, Status string; LastActiveAt, CreatedAt time.Time }
// Status: "pending" | "launching" | "running" | "stopping" | "stopped" | "failed" | "terminating"
type NodeSpec struct { InstanceID, WorkspaceID, Token, APIURL, GatewayURL string }
type Driver interface {
  Create(ctx context.Context, spec NodeSpec) error
  Start(ctx context.Context, instanceID string) error
  Stop(ctx context.Context, instanceID string) error
  Remove(ctx context.Context, instanceID string, keepData bool) error
  Status(ctx context.Context, instanceID string) (string, error)
}
```

HTTP: đúng đường dẫn và dạng JSON mà `packages/core/runtimes/cloud-runtime.ts` (`CloudRuntimeNode`) và `cloud_runtime.go` đang dùng; `/api/v1/pat/verify` theo Task 2. Giá trị trạng thái trùng `PENDING_NODE_STATUSES` của client.

- [x] **Step 1: Test hỏng:** tạo node thứ hai cho cùng workspace → trả node đang có; người không phải owner hoặc admin của workspace → 403; verify token đã thu hồi → `valid:false`; token chỉ lưu dạng hash; `/api/v1/pat/verify` chỉ nghe từ mạng nội bộ như các route `/api/v1/internal/`.
- [x] **Step 2–3:** FAIL rồi cài (driver giả trong test).
- [x] **Step 4:** `(cd platform-management && go test ./internal/fleet ./internal/schemacheck ./internal/server)` và `(cd server && go test ./cmd/migrate ./internal/migrations)` → PASS.
- [ ] **Step 5: Commit** `feat(platform): add the node fleet API`

**Ghi chú Task 3:**

- Migration `1177` (cao nhất trên `origin/main` sau `git fetch origin main` là `1176_user_ui_mode`, cây cục bộ trùng): `1177_platform_node` tạo cả hai bảng; mỗi index một file `1178` (`platform_node` duy nhất theo `workspace_id`), `1179` (`id`), `1180` (`instance_id`), `1181` (`platform_node_token` duy nhất theo `token_hash`), `1182` (`node_id`), đăng ký trong `concurrentIndexCleanups`. `1177` còn kéo theo một dòng `keep` cho `platform_node.owner_id` trong `platform-management/accountdeletion/registry.go` (test registry của server đòi).
- **D1:** chỉ cài list, create, delete, start, stop, status trên `/api/v1/nodes` và `POST /api/v1/pat/verify`. `reboot` và `exec` không được đăng ký, trả 404 (có test).
- **D2:** số migration = cao nhất trên `origin/main` cộng một.
- **D3:** bảng tạo bằng migration trong `server/migrations/`; dịch vụ platform đọc và ghi qua `internal/fleet` (sqlc `queries/fleet.sql`).
- **D4:** `/api/v1/pat/verify` đi cùng cơ chế với `/api/v1/internal/`: route nằm trên listener API (nội bộ, không công bố cổng), listener console trả 404 cho mọi đường dẫn `/api/` ngoài `/api/platform/` (test mới `fleet_exposure_test.go`). Route này không tự kiểm tra IP người gọi, đúng như route `internal` hiện có; yêu cầu triển khai "listener API không ra ngoài" giữ nguyên. Các route `/api/v1/nodes` chạy sau `peers.RequireUser` (X-User-ID chỉ tin từ mạng tin cậy).
- **D5:** verify là một câu SQL: tra theo `token_hash` (index duy nhất) nối `platform_node` theo `id` (index duy nhất). Không có cache. Token không có tiền tố `mcn_` trả `valid:false` mà không chạm CSDL.
- Giả định: server chưa gửi `workspace_id` khi tạo node (thân yêu cầu của client không có trường này); API đòi `workspace_id` trong thân `POST /api/v1/nodes` (thiếu hoặc sai dạng → 400) và Task 6/7 phải gửi. Danh sách nhận `workspace_id` tùy chọn trong query và chỉ trả node của workspace mà người gọi là owner hoặc admin. `start`/`stop`/`status`/`delete` nhận `{"instance_id"}` như client đang gửi. Người không phải owner/admin: 403.
- Giả định: token plaintext chỉ có ở `NodeSpec.Token` đưa cho driver lúc tạo; phản hồi API không chứa nó (`CloudRuntimeNode` không có trường token). Tạo node: 201 khi mới, 200 khi trả node có sẵn; driver `Create` hỏng thì node thành `failed`, token bị thu hồi, trả 502 không kèm nguyên nhân. Gỡ node: thu hồi token trước, rồi `Remove(keepData=true)`, rồi xóa hàng (xóa cả hàng token).
- Chưa làm (thuộc Task 4): driver Docker thật (`main.go` dùng `UnavailableDriver`, nên khi bật `PLATFORM_FLEET_API_URL` mà chưa có driver thì tạo máy trả 502), chuyển `launching` thành `running` khi daemon online, gia hạn token. **Mục mở A2 cho Task 4:** `PLATFORM_FLEET_TOKEN_TTL` mặc định 720h và chưa có gia hạn; verify chấp nhận mọi token còn hạn của node, nên Task 4 chỉ cần cấp token mới (`Store.IssueToken`) và thu hồi cái cũ trước khi hết hạn.
- Cấu hình mới (mặc định tắt): `PLATFORM_FLEET_API_URL` (bật Fleet khi có), `PLATFORM_FLEET_GATEWAY_URL`, `PLATFORM_FLEET_TOKEN_TTL`. Chưa ghi vào tài liệu người dùng vì tính năng nằm sau cờ tắt.
- Đã đăng ký 5 file fork bằng `pnpm sync:register` (`scripts/sync/fork-contract.json`); `make sqlc` thêm hai model vào `server/pkg/db/generated/models.go`.
- Bước 2: **đã quan sát** lần chạy FAIL. Khung (kiểu, driver, store và API trả "chưa cài") có trước, test chạy trên CSDL test riêng và hỏng ở 13 test của `internal/fleet` (404 hoặc "not implemented") và 1 test của `internal/server`; sau đó mới cài và cả hai gói PASS.
- Chưa kiểm chứng: chạy `platform-server` thật với Fleet bật và server gọi qua `DELEGORA_CLOUD_URL` (chỉ có test handler và test listener); test đọc `packages/core/runtimes/cloud-runtime.ts` bằng đường dẫn tương đối nên chưa nằm trong đầu vào cache của CI.
- Bước 5 (commit) chưa làm.

### Task 4: Fleet — driver Docker, ảnh máy, vòng đời

**Files:**
- Create: `Dockerfile.node`, `docker/node-entrypoint.sh`
- Create: `platform-management/internal/fleet/{docker.go,lifecycle.go}` và test
- Modify: `scripts/build-images.sh`

**Interfaces — Produces:** `func (s *Service) Ensure(ctx, workspaceID string) (Node, error)` (idempotent, khóa theo workspace); `func (s *Service) Sweep(ctx)` chạy định kỳ, đọc (không ghi) hàng đợi lượt chạy để khởi động máy có việc chờ và dừng máy rảnh.

- [x] **Step 1: Test hỏng** (driver giả, đồng hồ giả): hai `Ensure` đồng thời → một `Create`; rảnh 30 phút → `Stop`; việc mới khi `stopped` hoặc `stopping` → `Start` sau cùng; `Create` hỏng → 3 lần có giãn cách rồi `failed` và báo vận hành; gói hết hiệu lực → `Stop`, giữ dữ liệu; xóa workspace → `Remove(keepData=false)` và thu hồi token; vượt số máy tối đa → không tạo, báo.
- [x] **Step 2–3:** FAIL rồi cài. Container: không root, không privileged, không mount Docker socket, giới hạn CPU, RAM, PID; mạng riêng với liên lạc giữa container bị tắt.
- [x] **Step 4:** Test tích hợp (build tag `dockerintegration`): tạo máy thật, từ bên trong gọi tới máy khác, `169.254.169.254`, dải RFC1918 và `/api/v1/internal/` đều thất bại; gọi API công khai thành công.
- [x] **Step 5:** `go test ./internal/fleet` và `go test -tags=dockerintegration ./internal/fleet` → PASS.
- [ ] **Step 6: Commit** `feat(platform): run workspace nodes in isolated containers`

Quy tắc tường lửa của máy chủ được ghi thành script `scripts/node-host-firewall.sh` kèm test `.test.sh`.

**Ghi chú Task 4:**

- **D1:** `docker/node-entrypoint.sh` ghi `~/.delegora/config.json` (`server_url`, `token`, tắt tự cập nhật và tự nạp lại) từ biến môi trường và file token, không chạy `delegora login`. Nó từ chối token hoặc URL có ký tự lạ (thoát 64) rồi `exec` lệnh; mặc định là `delegora daemon start --foreground`. Test: `scripts/node-entrypoint.test.sh`.
- **D2:** container có `ANTHROPIC_BASE_URL` = địa chỉ cổng; entrypoint đặt `ANTHROPIC_API_KEY` = chính token `mcn_` của máy trong môi trường của tiến trình. Token được đưa vào bằng file `/etc/delegora-node/token` (mode 0400, chủ là UID 10001, nằm ở lớp ghi của container, ngoài ổ dữ liệu), nên `docker inspect` không thấy token; test đơn vị khẳng định tạo container không có token hay `ANTHROPIC_API_KEY` trong môi trường. Không có khóa nhà cung cấp nào trên máy.
- **D3 (câu trả lời cho "gia hạn khi máy còn sống"):** đây là xoay vòng bằng dừng rồi khởi động, không phải gia hạn tại chỗ. Token sống 720h. `Start` luôn thu hồi token cũ, cấp token mới (`Store.IssueToken`) và ghi vào máy trước khi chạy container. `Sweep` dừng máy đang chạy có token hết hạn trong 24h khi không còn lượt nào đang chạy; nếu còn việc chờ thì khởi động lại ngay trên token mới. Máy không có token còn hiệu lực cũng được xoay. Hệ quả: `Driver` có thêm `SetToken(ctx, instanceID, token)` (Task 3 chưa có); `Create` ghi token đầu từ `NodeSpec.Token`.
- **D4 (lệch có chủ ý so với chữ của quyết định):** `QueueReader` chỉ đọc, bản thật `PGQueue` chạy một câu SELECT trên DSN `PLATFORM_FLEET_QUEUE_DSN`, kết nối đặt `default_transaction_read_only=on` (test xác nhận ghi bị từ chối). Khi chưa đặt DSN, `NoQueue` báo không có việc, và `Available()` trả false. Nếu Sweep coi "không có việc" là hàng đợi rảnh thì sẽ dừng máy đang chạy việc sau 30 phút, nên khi `Available()` là false (hoặc đọc lỗi) Sweep ghi log, báo vận hành một lần mỗi giờ (`queue_unavailable`) và không quyết định dừng vì rảnh, xoay token hay khởi động vì có việc; dừng do hết hiệu lực gói và đối chiếu trạng thái vẫn chạy. Giới hạn: truy vấn đếm việc theo workspace của agent, chưa lọc theo runtime của máy (`metadata.managed_node` có ở Task 6), nên việc chờ của runtime tự cài của người dùng cũng đánh thức máy; Task 6 phải thu hẹp.
- **D5:** `Ensure` kiểm tra `Entitlement.Entitled(workspaceID)` và trần `PLATFORM_FLEET_MAX_NODES` (mặc định 0: chưa tạo máy nào). Số máy tính theo trạng thái `pending`, `launching`, `running`, `stopping`; kiểm đếm và giữ chỗ chạy dưới một khóa chung để hai workspace không cùng chiếm chỗ cuối. Chạm trần: không tạo, không để lại bản ghi, báo `cap_reached` (một lần mỗi giờ cho mỗi workspace). **Chưa nối:** nối `Entitlement` với `plan/catalogue.json` là việc của Task 6; ở đây chỉ có giao diện và bản giả.
- **D6:** `scripts/node-host-firewall.sh` (`--print` ghi quy tắc, `--apply` nạp bằng `iptables-restore`, cần root). Hai chuỗi riêng: `DELEGORA-NODE` (nhảy từ `DOCKER-USER`) chặn máy-sang-máy, cho địa chỉ API công khai, cổng mô hình và DNS được cấp, chặn RFC1918, 100.64/10, loopback, link-local, `169.254.169.254` và dải dành riêng, rồi mới cho internet công khai; `DELEGORA-NODE-HOST` (nhảy từ `INPUT`) chặn máy gọi vào chính máy chủ trừ các địa chỉ trên. Mỗi máy có cầu `dn-<12 hex>` nên một mẫu `dn-+` bao hết. Test `scripts/node-host-firewall.test.sh` chỉ chạy `--print` và khẳng định không gọi công cụ tường lửa. **Không áp quy tắc nào trên máy này.**
- **Container:** người dùng 10001 cố định, không privileged, `CapDrop ALL`, `no-new-privileges`, không swap, giới hạn 1 CPU, 2 GiB và 512 PID (đặt được trong `DockerConfig`), chỉ gắn một ổ dữ liệu `/home/node`, không socket Docker, không bind host, mạng cầu riêng cho từng máy với `enable_icc=false`. Driver nói với Docker Engine qua socket unix (không thêm phụ thuộc). Kiểm đầu vào của `Create` chặn instance id, token và URL lạ.
- **Thử lại:** tạo hoặc khởi động hỏng thì thử tối đa 3 lần, nghỉ 5s rồi 20s (đồng hồ giả trong test); hết lượt thì thu hồi token, đặt `failed` và báo vận hành (`create_failed`, `start_failed`). `Create` của driver tự dọn các thứ nó vừa tạo khi hỏng. Máy `failed` chỉ được `Ensure` trả lại nguyên trạng, không tự thử lại; người vận hành dùng route start.
- **Gỡ:** `RemoveForWorkspace` đặt `terminating`, thu hồi token, `Remove(keepData=false)`, rồi xóa bản ghi. `Remove(keepData=true)` giữ ổ (test thật xác nhận cả hai).
- Ảnh `delegora-node` (`Dockerfile.node`, `scripts/build-images.sh ... node`): CLI `delegora` dựng từ cây này, Claude Code 2.1.332 (phiên bản đã đo ở fleet-spike), Python 3 với pandas, openpyxl, python-docx, pypdf, requests, cùng git, curl, jq, ripgrep, poppler-utils, zip. `scripts/deploy.sh` không đổi (không có tên dịch vụ thì mọi ảnh, gồm `node`, được dựng và đẩy).
- Bước 2: **đã quan sát** lần chạy FAIL: khung (kiểu, `Service` trả "not implemented") có trước; 15 test của `lifecycle_test.go` hỏng trên khẳng định (ví dụ `driver Create calls = 0, want 1`, `Stop calls after 30 minutes idle = 0, want 1`, `calls = [], want Start last`, `Run never swept`), rồi mới cài và cả gói PASS.
- Test tích hợp (`-tags=dockerintegration`) tạo hai máy thật với tiền tố `delegora-fleet-test-<ngẫu nhiên>-` và nhãn, dọn sạch bằng nhãn. Đã kiểm trên Docker thật: cấu hình cứng hóa, entrypoint ghi config và khóa, gọi API công khai giả thành công, đường dẫn `/api/v1/internal/` và `/api/v1/pat/verify` bị từ chối ở bản giả (chỉ chứng minh đường truyền tới bản giả, không chứng minh listener thật; phần đó thuộc `fleet_exposure_test.go`), máy A không tới được máy B (có đối chứng B tự trả lời), dừng rồi `SetToken` rồi khởi động đổi token và giữ dữ liệu, `Remove` giữ hoặc xóa ổ. **Chưa kiểm chứng:** việc chặn `169.254.169.254`, dải RFC1918 và máy chủ chính nó cần quy tắc tường lửa của máy chủ, không được áp ở đây; nhóm kiểm tra đó bị bỏ qua có chủ ý với lý do ghi rõ (bật bằng `DELEGORA_FLEET_TEST_HOST_FIREWALL=applied` sau khi người vận hành nạp quy tắc, kèm đối chứng từ máy chủ để một lần thất bại không vô nghĩa). Test cô lập máy-sang-máy chạy được vì Docker tự cô lập các mạng cầu khác nhau.
- **Chưa làm (ngoài phạm vi Task 4):** `main.go` vẫn dùng `UnavailableDriver` và chưa chạy `Service.Run`; route `start` của API (Task 3) vẫn gọi thẳng `Driver.Start` mà không cấp token mới; chưa có nơi gọi `RemoveForWorkspace` khi xóa workspace và `Ensure` khi có việc (Task 6); `launching` thành `running` theo trạng thái container (daemon online chưa được kiểm).
- Kiểm chứng DB: câu SQL mới và `PGQueue` được chạy trên CSDL thử tạm có migration đầy đủ (đã xóa sau khi chạy); các test này bị bỏ qua khi không có `PLATFORM_TEST_DATABASE_URL`.
- Bước 6 (commit) chưa làm.

### Task 5: Cổng mô hình và trần

**Files:**
- Create: `platform-management/internal/modelgateway/{gateway.go,caps.go,usage.go}` và test; `server/migrations/<N>_platform_model_usage.up.sql`
- Modify: `platform-management/cmd/platform-server/main.go`

**Interfaces — Produces:** `ANY /gateway/anthropic/*` xác thực bằng token máy; lỗi chạm trần `402 {"error":{"type":"billing_error","message":"model_cap_reached"}}`; `Caps{WorkspaceMonthlyUSD, GlobalDailyUSD float64}`.

- [x] **Step 1: Test hỏng** (upstream giả): khóa thật được gắn ở yêu cầu ra, không có trong phản hồi hay log; token máy bị gỡ khỏi yêu cầu ra; streaming chuyển tiếp từng khúc; usage cộng đúng; chạm trần workspace hoặc toàn hệ thống → 402; trần chưa đặt → 402; nội dung yêu cầu không được lưu.
- [x] **Step 2–4:** FAIL, cài, PASS: `go test ./internal/modelgateway`.

**Ghi chú Task 5 (quyết định và giả định):**

- Migration: bảng `1183_platform_model_usage`, index duy nhất `1184_platform_model_usage_uidx` (workspace, ngày, máy), index `1185_platform_model_usage_day_idx` (ngày, cho trần toàn hệ thống). Số kiểm với `origin/main` sau `git fetch origin main`: cao nhất ở origin là 1182. Hai index tạo `CONCURRENTLY`, mỗi index một file, đăng ký trong `concurrentIndexCleanups`; down của chúng chỉ `DROP INDEX`, không cần mục `concurrentDownIndexCleanups`.
- D1 (đóng khi lỗi; **đã đổi ở Task 8 D2**: trần nay đọc từ bảng `platform_model_cap`, hai biến môi trường dưới đây không còn được đọc): trần là `PLATFORM_MODEL_CAP_WORKSPACE_MONTHLY_USD` và `PLATFORM_MODEL_CAP_GLOBAL_DAILY_USD`; không đặt, bằng 0, âm hoặc không hữu hạn thì coi như chưa cấu hình và mọi yêu cầu (đã xác thực) nhận 402 `model_cap_reached`. Thiếu khóa nhà cung cấp thì 503 `gateway_unavailable`.
- D2: cổng xác thực bằng `fleet.Store.VerifyToken` (cùng kho với route verify); token đọc từ `x-api-key` hoặc `Authorization: Bearer`. Token sai, thu hồi, hết hạn → 401. Mọi header nhận dạng khách (`Authorization`, `x-api-key`, `Cookie`, `X-Forwarded-*`, `X-User-Id`) bị bỏ ở yêu cầu ra.
- D3: khóa là `PLATFORM_MODEL_UPSTREAM_KEY`, chỉ đặt ở yêu cầu ra. Thân và header lỗi của upstream được cắt khóa trước khi trả về; log và lỗi đi qua `redact`; `config.ModelGateway` có `String` che khóa. Có test.
- D4: đọc từng khúc, ghi và flush sau mỗi lần đọc. Thân yêu cầu được đọc vào bộ nhớ (tối đa 32 MiB) chỉ để tìm `model`, rồi chuyển nguyên vẹn; không lưu.
- D5: giá là `PLATFORM_MODEL_PRICE_JSON` (`{"<model>":{"input":n,"output":n,"cache_read":n,"cache_write":n}}`, USD cho mỗi triệu token; `cache_*` bỏ trống thì lấy giá `input`, không bao giờ thấp hơn). Không có giá nào trong mã hay tài liệu. Model không có giá: 403 `model_unavailable`, log `reason=price_unconfigured`, không trả như trần.
- D6: `message_start.message.usage` cho input và cache; output là `output_tokens` của `message_delta` cuối cùng (không cộng); nếu không có `message_delta` thì dùng output của `message_start`.
- D7: bảng `platform_model_usage` theo workspace, máy, ngày UTC; số nguyên micro-USD cùng số token; test kiểm cột không có trường nội dung.
- D8 (giả định): kiểm trần và ghi usage không cùng một giao dịch. Hai yêu cầu cùng bay có thể vượt trần, mức vượt tối đa bằng chi phí của các yêu cầu đang bay lúc kiểm (một yêu cầu cho mỗi yêu cầu đồng thời), không phải vô hạn. Chấp nhận.
- D9 (giả định): lượt chạm trần giữa dòng chạy hết dòng đã có; yêu cầu kế tiếp nhận 402 `model_cap_reached`. Lý do đọc được cho người dùng (`model_cap_reached` của daemon) thuộc Task 6. Client Anthropic không tự thử lại mã 402.
- D10: cổng không thử lại: thân gửi đi không có `GetBody` nên transport không phát lại; test với upstream trả 500 và với kết nối bị ngắt đều chỉ có một lần gọi.
- Ngoài danh sách: chỉ `POST v1/messages` (đo) và `POST v1/messages/count_tokens` (kiểm trần, không đo) được chuyển tiếp; mọi đường khác 404, nên không có đường tiêu tiền ngoài số đo. Cổng gắn vào listener API cùng route verify khi bật Fleet.
- Bước 2: **đã quan sát** lần chạy FAIL, nhưng mã cài đặt đã được viết trước khi chạy test; để có lần FAIL thật, `ServeHTTP` được thay tạm bằng bản trả 501 rồi khôi phục. 16 test hỏng, ví dụ `outbound x-api-key = "", want the provider key`, `status 501, want 402`, `token "": status 501, want 401`, `the reason is not logged`, `rows = [], want input 7, output 9, cost 52`; sau khi khôi phục cả gói PASS.
- Kiểm chứng DB: test PG (`usage_db_test.go`) chạy trên CSDL thử tạm có migration đầy đủ (đã xóa); bị bỏ qua khi không có `PLATFORM_TEST_DATABASE_URL`.
- **Chưa làm:** `Service.Run` và driver thật vẫn chưa nối (Task 4/6); node chưa nhận `ANTHROPIC_BASE_URL` trỏ tới cổng (Task 6); chưa kiểm với nhà cung cấp thật.
- [ ] **Step 5: Commit** `feat(platform): meter and cap model calls from managed nodes`

### Task 6: Quyền theo gói, cờ, nối vào server

**Files:**
- Modify: `platform-management/internal/plan/catalogue.json` và entitlement (`managed_machine`), `server/internal/entitlement/`, `server/internal/featureflags/keys.go` (`ManagedMachine = "managed_machine"`)
- Create: `server/internal/handler/managed_machine_fork.go` và test; Modify: `server/cmd/server/router_fork.go` và route golden

**Interfaces — Produces:** `POST /api/managed-machine/ensure` → `{"status":"running"|"preparing"|"unavailable"|"failed","reason":string}` (`reason:"cap_reached"` khi đã chạm trần); gọi lại được; lượt chạy hỏng vì `model_cap_reached` được xếp lý do riêng `model_cap_reached`, không tự thử lại; runtime do máy này đăng ký có `metadata.managed_node = true`, không sửa, chia sẻ hay xóa được bởi người dùng.

- [x] **Step 1: Test hỏng:** cờ tắt → 404; gói không có quyền → `unavailable`; đủ quyền → gọi Fleet một lần; người thường không đổi được runtime được quản lý; lỗi `model_cap_reached` từ daemon được xếp đúng lý do và không tạo lượt thử lại; daemon của máy đăng ký runtime thì runtime được chia sẻ cho mọi thành viên.
- [x] **Step 2–4:** FAIL, cài, PASS: `go test ./internal/handler -run ManagedMachine ./internal/entitlement` và `go test ./cmd/server -run TestRouteTable`.
- [ ] **Step 5: Commit** `feat(runtimes): request a managed machine for a workspace`

**Ghi chú Task 6 (quyết định và giả định):**

- **D1 (cờ):** `featureflags.ManagedMachine = "managed_machine"`, mặc định tắt (`ManagedMachineEnabled` nằm ở `keys_fork.go`). Tắt thì `POST /api/managed-machine/ensure` trả 404 và server không hỏi Fleet. Không xóa node nào. "Runtime đã đăng ký không được khởi động nữa" hiểu theo phía server: server là bên duy nhất gọi Fleet khi cần máy, nên không còn lời gọi nào đánh thức; còn việc Fleet tự khởi động khi có việc chờ (`Sweep`) và dừng máy khi cờ tắt thuộc dịch vụ Fleet (D7).
- **D2 (quyền theo gói):** `managed_machine` là khóa mới trong `features` của mọi plan ở `catalogue.json` và trong `plan.FeatureKeys`; giá trị `false` ở cả sáu plan. Platform gửi nó thành gate `managed_machine` như `sso` (có trong gói là `off`, không có là `enforce` giới hạn 0). Phía server: `GateManagedMachine` trong `gates_fork.go` và `entitlement.ManagedMachineEntitled`. Khác các gate còn lại (mất nguồn thì mở): hàm này **đóng khi lỗi** vì máy tốn tiền. Chỉ một policy còn mới (`cache_fresh` hoặc `refreshed`) nói gate là `off` mới tính là có quyền; không có provider, client tắt (bản tự cài không nối Cloud), policy cũ quá hạn (`stale`), platform hỏng, policy sai dạng, và platform cũ không gửi gate đều là không có quyền (gate vắng được chuẩn hóa thành `enforce 0`, không phải `off`). Golden `policy_golden.json` và ba fixture `contract/testdata/policy_*.json` đổi đúng một khóa `managed_machine` (chạy `go test ./contract -update`); `catalogue_test.go` thêm `managed_machine=false` vào hai chỗ so sánh với bảng spec 5.5 và 7b.3 vì bảng đó không có hàng này.
- **D3 (route ensure):** `POST /api/managed-machine/ensure`, trong nhóm workspace của `router_fork.go`, sau `RequireHumanActor` (agent không gọi được), phiên người dùng. Mỗi lời gọi gửi đúng một `POST /api/v1/nodes` tới Fleet với `{"workspace_id"}` (Task 3 đòi) và `X-User-ID` của người gọi. Server không có khóa hay bảng riêng: tính duy nhất theo workspace là của Fleet (lời gọi thứ hai trả node có sẵn). Test: 8 lời gọi đồng thời tới Fleet giả có tính duy nhất, đúng 1 node (8 yêu cầu, mỗi cái một lần). Hiểu "gọi Fleet một lần cho mỗi workspace" là một lần cho mỗi yêu cầu; server không nhớ gì giữa hai yêu cầu. Người không phải owner hoặc admin: Fleet trả 403 (Task 3) và server chuyển nguyên thành 403, không đổi thành `unavailable`.
- **D4 (ánh xạ trạng thái):** không có quyền hoặc Fleet chưa cấu hình → `unavailable` (`reason` `not_entitled` hoặc `not_configured`, không gọi Fleet); `running` → `running`; `pending`, `launching`, `stopped`, `stopping` → `preparing` (`reason` là trạng thái node); `failed`, `terminating` → `failed` (`reason` là trạng thái node); Fleet trả lỗi có `code:"cap_reached"` → `unavailable` với `reason:"cap_reached"`; Fleet lỗi khác, không tới được, thân không đọc được, hoặc trạng thái node lạ → `unavailable` với `reason:"fleet_unavailable"`. Lời lẽ lỗi của Fleet và lỗi truyền tải không bao giờ tới người dùng (có test). `reason` luôn có mặt, rỗng khi `running`.
- **Hợp đồng chạm trần là giả định:** API node của Fleet (Task 3) chưa gọi `Service.Ensure`, nên chưa có chỗ nào trả `cap_reached` hay `not_entitled`. Server đọc `code` trong thân lỗi của Fleet (mọi mã HTTP không phải 2xx) và Fleet sẽ phải phát ra mã đó khi nối `Ensure` vào route create (D7).
- **D5 (trần mô hình từ daemon):** lý do `model_cap_reached` (không tiền tố `agent_error.`, là hạn mức của nền tảng). `Classify` coi chuỗi `model_cap_reached` trong lỗi là lý do này trước mọi luật khác (một 402 thường vẫn là `provider_quota_limit`); `NormalizeDaemonReason` đổi lý do daemon báo (rỗng, `agent_error`, hoặc bất kỳ `agent_error.*`) thành `model_cap_reached` theo chữ của lỗi, nên daemon cũ cũng đúng; lý do phía nền tảng (ví dụ `runtime_offline`) giữ nguyên. Không nằm trong `retryableReasons`, nên không có lượt thử lại (test có đối chứng: `timeout` để lại 1 lượt thử lại, `model_cap_reached` để lại 0). Mã nằm trong `model_cap_fork.go`, hai dòng móc ở `classify.go`.
- **Lệch có chủ ý (D5):** `ReasonModelCapReached` **chưa** có trong `allReasons`. Danh sách đó sinh ra fixture `server-failure-reasons.json`, và test nhãn của web (9 ngôn ngữ) và mobile (3) đòi một nhãn cho mỗi lý do trong fixture; viết nhãn là việc Task 7 (đề bài: ở đây chỉ đặt lý do). Hậu quả tạm: nhãn Prometheus `failure_reason` của các lượt này là `other` (`NormalizeFailureReason`) cho tới khi Task 7 thêm lý do vào `allReasons`, tái sinh fixture (`UPDATE_FAILURE_REASON_FIXTURE=1 go test ./pkg/taskfailure -run TestClientFailureReasonFixture`) và thêm nhãn trong cùng một thay đổi. Cột `failure_reason` không có ràng buộc CHECK, giá trị lưu đúng.
- **D6 (runtime của máy được quản lý):** nhánh đăng ký của daemon (`daemon.go`, hai dòng móc) ghi `metadata.managed_node = true` khi yêu cầu xác thực bằng token `mcn_` (đường `cloud_pat`), và đặt runtime thành `public` với `shared_with` rỗng (mọi thành viên workspace dùng được; chủ trên hàng là người tạo máy). Đăng ký lại giữ cả hai. Daemon của người dùng không bị ảnh hưởng (test đối chứng). `managedRuntimeWriteAllowed` (đã là cửa của sửa, chia sẻ, đổi chế độ hiển thị, xóa, gỡ agent rồi xóa, thu hồi quyền workspace) từ chối 403 mọi người, kể cả owner workspace và người vận hành managed-agent, khi runtime có `managed_node`. Test đi qua sáu thao tác cho hai vai. Hệ quả: người dùng không tự xóa được runtime này; gỡ máy là việc của Fleet và route xóa của nhân viên (`DeleteRuntimeForStaff`, không đổi). Hàng của hồ sơ lỗi (profile thất bại) không bị đánh dấu.
- **D7 (mục mở, không giải ở đây):** (a) route `start` của Fleet (Task 3) chưa cấp token mới nên chưa xoay token (Task 4 D3); (b) truy vấn hàng đợi vẫn đếm theo workspace, chưa lọc theo runtime `managed_node`, nên việc chờ của runtime tự cài cũng đánh thức máy: `metadata.managed_node` nay đã có để Task 8 hoặc runbook thu hẹp; (c) `main.go` của platform chỉ chạy `Sweep` khi đặt `PLATFORM_FLEET_DRIVER=docker` (mặc định tắt), và `fleet.Entitlement` chưa nối với catalogue (nil nghĩa là có quyền, nên nối trước khi bật Sweep); (d) API create của Fleet chưa gọi `Ensure` nên chưa kiểm quyền hay trần; (e) Fleet chưa đọc cờ `managed_machine`. Các file Fleet không nằm trong danh sách file của Task 6 nên không đổi.
- Môi trường kiểm: test handler chạy trên CSDL test riêng `delegora_multica_51_test` (đã `migrate up` tới 1185); không dùng CSDL `multica` hay `.env`. Không đổi SQL nên không chạy `make sqlc`. Không ghi vào `apps/docs` hay README: tính năng nằm sau cờ tắt mặc định.
- Bước 2: **đã quan sát** lần chạy FAIL: khung (hằng số, hàm trả `false`, handler trả 501) có trước. Ví dụ: `flag off: 501 ..., want 404`, `ManagedMachineEntitled = false, want true`, `managed_machine is not a valid gate`, `FeatureKeys = [audit_export sso workspace_policies viewer_role], want managed_machine in it`, `Classify(...) = "agent_error.provider_quota_limit", want "model_cap_reached"`, `node runtime: managed_node false, visibility "private"; want true and public`, `failure_reason = "agent_error.provider_quota_limit", want model_cap_reached`; lần chạy runtime còn cho thấy lỗ thật: chủ hàng là thành viên thường sửa (200), đổi chế độ hiển thị (200) và xóa (200) được runtime đánh dấu. Sau khi cài, mọi test trên PASS (kể cả `-race`).
- Bước 5 (commit) chưa làm.

### Task 7: Core và giao diện

**Files:**
- Modify: `packages/core/api/{client.fork.ts,schemas.fork.ts}`, `packages/core/simple/start-job.ts`
- Create: `packages/core/simple/onboarding.ts` và test
- Modify: `packages/views/simple/job-form.tsx`, `packages/views/onboarding/onboarding-flow.tsx`, `packages/views/runtimes/`, `packages/views/locales/*/simple.json`

**Interfaces — Produces:**

```ts
ensureManagedMachine(): Promise<{ status: "running"|"preparing"|"unavailable"|"failed"; reason: string }>;
// StartJobResult thêm: { kind: "preparing" } | { kind: "cap_reached" }
export function simpleWorkspaceDraft(userName: string, attempt: number): { name: string; slug: string; issuePrefix: string };
```

- [x] **Step 1: Test hỏng core:** không có runtime và `preparing` → `preparing`; `unavailable` → `no_machine` như giai đoạn 1; phản hồi hỏng dạng → `unavailable`; `simpleWorkspaceDraft` bỏ dấu tiếng Việt, hợp lệ với quy tắc slug, thêm hậu tố ở lần thử sau, tránh slug dành riêng.
- [x] **Step 2: Test hỏng views:** `preparing` hiện "Đang chuẩn bị máy làm việc", tự chạy tiếp khi runtime online, đúng một issue; quá 5 phút → báo và "Thử lại"; `cap_reached` → "Đã dùng hết mức của tháng này"; onboarding `simple` bỏ bước đặt tên workspace và kết nối máy; trang máy không có nút sửa, chia sẻ với máy được quản lý.
- [x] **Step 3–4:** FAIL, cài, PASS: `pnpm --filter @delegora/core exec vitest run simple && pnpm --filter @delegora/views exec vitest run simple onboarding runtimes locales && pnpm typecheck`.
- [ ] **Step 5: Commit** `feat(app): onboard without connecting a machine`

**Ghi chú Task 7:**

- **D1:** `ensureManagedMachine()` trong `packages/core/api/client.fork.ts`, dùng schema `ManagedMachineEnsureResponseSchema` trong `packages/core/api/schemas.fork.ts` qua `parseWithFallback`; 404 và phản hồi sai dạng đều trả về `{ status: "unavailable", reason: "" }`.
- **D2:** `StartJobResult` thêm `{ kind: "preparing" }` và `{ kind: "cap_reached" }`. Khi chưa có runtime và `ensureManagedMachine()` trả `preparing` (hoặc `running` khi danh sách runtime chưa kịp cập nhật) → `preparing`; `unavailable` với `reason: "cap_reached"` → `cap_reached`; các trường hợp `unavailable` khác giữ nguyên `no_machine` như giai đoạn 1.
- **D3:** `simpleWorkspaceDraft(userName, attempt)` trong `packages/core/simple/onboarding.ts` bỏ dấu tiếng Việt (kể cả `đ`/`Đ`), tạo slug hợp lệ, thêm hậu tố khi `attempt > 0`, và tránh `RESERVED_SLUGS` từ `packages/core/paths/reserved-slugs.ts` (không sửa file sinh tự động).
- **D4:** Khi `preparing`, `JobForm` hiện "Đang chuẩn bị máy làm việc", giữ nguyên bản nháp, thăm dò `runtimeListOptions` mỗi 3s và tự gửi lại một lần khi có runtime online (tạo đúng một issue). Sau 5 phút báo chưa chuẩn bị được và hiện nút "Thử lại".
- **D5:** `cap_reached` hiện "Đã dùng hết mức của tháng này", không lộ `reason` nội bộ.
- **D6:** Onboarding khi `ui_mode` `simple` (hoặc nghề thí điểm khi bật `simple_mode`) bỏ qua bước đặt tên workspace và kết nối máy, tự tạo workspace qua `simpleWorkspaceDraft`, đặt `ui_mode: "simple"` và vào thẳng Trang chủ. Trang máy (`runtime-machines.ts`, `runtime-detail-page.tsx`, `runtime-detail.tsx`, `runtime-list.tsx`, `runtimes-page.tsx`) hiện "Máy của Delegora" (qua `machine.managed_title`) cho máy có `metadata.managed_node === true` và ẩn các nút sửa, đổi tên, chia sẻ, xóa.
- **D7:** Thêm `ReasonModelCapReached` vào `allReasons` trong `server/pkg/taskfailure/failure.go`, tái sinh `packages/views/agents/components/tabs/test-fixtures/server-failure-reasons.json` bằng `UPDATE_FAILURE_REASON_FIXTURE=1 go test ./pkg/taskfailure -run TestClientFailureReasonFixture`, ánh xạ `model_cap_reached` trong `task-failure.ts` và thêm nhãn cho cả 9 ngôn ngữ web (`en`, `es`, `fr`, `ja`, `ko`, `ru`, `vi`, `zh-Hans`, `zh-Hant`) cùng với các khóa mới trong `simple.json` và `runtimes.json`. `copy-hygiene.test.ts` và `parity.test.ts` đều PASS.
- **D8:** Không thêm tài liệu trong `apps/docs` vì tính năng nằm sau cờ mặc định tắt `managed_machine`.

### Task 8: Console vận hành và số đo

**Files:**
- Create: `platform-management/internal/console/fleet.go` và test; `platform-management/console/src/screens/Fleet.tsx` và test
- Modify: console routes, i18n, audit actions, metrics

- [x] **Step 1: Test hỏng:** danh sách máy; dừng và gỡ chỉ cho quản trị hệ thống; đặt trần được ghi vào nhật ký; số đo xuất hiện. *(Phần Go. Giao diện `Fleet.tsx` và test của nó chưa làm: thuộc lượt frontend.)*
- [x] **Step 2–4:** FAIL, cài, PASS theo lệnh test của `platform-management` và console. *(Phần Go đã xong; phần console đã chạy `pnpm --filter @delegora/platform-console exec vitest run src/screens/Fleet.test.tsx src/api/schemas.test.ts` ở bước FAIL trước khi cài, sau khi cài chạy `pnpm --filter @delegora/platform-console test` (54 file, 685 test PASS), `pnpm --filter @delegora/platform-console typecheck` (PASS), và `pnpm sync:register --check` (PASS).)*
- [x] **Step 5: Commit** `feat(platform-console): manage nodes and model caps` (`f4bc96c107`)

**Ghi chú Task 8 (phần Go):**

- **D1 (trần đặt từ console, lưu bền):** migration `1186_platform_model_cap` (bảng) và `1187_platform_model_cap_uidx` (index duy nhất `(kind, workspace_id)`, tạo `CONCURRENTLY`, một file, đăng ký trong `concurrentIndexCleanups`). Số kiểm với `origin/main` sau `git fetch origin main`: cao nhất ở origin là 1185, cây cục bộ trùng. Theo mẫu `1177`: không khóa chính, không khóa ngoại; khóa duy nhất là index riêng. `kind` là `global_daily` (USD cho mọi workspace theo ngày UTC), `workspace_monthly_default` (theo workspace theo tháng UTC) hoặc `workspace_monthly` (ghi đè cho một workspace); hai loại đầu mang UUID rỗng (toàn số 0) làm `workspace_id`. Giá trị lưu bằng micro-USD (số nguyên, cùng đơn vị với `platform_model_usage`), phải lớn hơn 0 và không quá một tỷ USD.
- **D2 (một nguồn; đổi có chủ ý Task 5 D1):** cổng đọc trần từ bảng đó qua `modelgateway.CapSource`, bọc `CachedCaps` giữ một lần đọc tối đa 30 giây cho mỗi workspace (`MaxCapAge`; lỗi không được giữ; test bỏ qua cache bằng `PgCapStore` trực tiếp). Hai biến `PLATFORM_MODEL_CAP_WORKSPACE_MONTHLY_USD` và `PLATFORM_MODEL_CAP_GLOBAL_DAILY_USD` bị bỏ khỏi `internal/config` và khỏi `modelgateway.Config`; đặt chúng không còn tác dụng và không làm hỏng việc nạp cấu hình (có test). Chưa có dòng cho một trần thì không cấu hình, cổng từ chối mọi yêu cầu (402 `model_cap_reached`) như trước; không đọc được bảng thì 503 `gateway_unavailable`, không chuyển tiếp. Trần mới có hiệu lực sau tối đa 30 giây. `New` đòi `Deps.Caps`.
- **D3 (ai được dừng và gỡ):** hai hành động ma trận mới, `fleet.read` và `fleet.write`, cả hai chỉ `system_admin` (hàng FL1 và FL2 trong test ma trận, 67 thành 69 hàng). Hai route đọc (`GET /api/platform/fleet/nodes`, `GET /api/platform/fleet/model-caps`) chỉ `system_admin` thấy; vai khác nhận 404 như route không tồn tại. Ba route ghi (`POST .../fleet/nodes/{id}/stop`, `POST .../fleet/nodes/{id}/remove`, `PUT .../fleet/model-caps`) nhận mọi vai nhân viên ở middleware (hành động `console.sign_in`) và handler trả **403 `forbidden`** cho vai không có `fleet.write` (support, billing, admin của tenant), trước khi đụng tới dịch vụ; người không phải nhân viên vẫn nhận 404. Có test cho từng vai, kiểm cả driver không bị gọi và nhật ký trống.
- **D4 (kiểm toán):** ba hành động mới trong `audit` và `Catalog`: `fleet.node_stopped`, `fleet.node_removed`, `model_cap.changed`; actor là nhân viên, đích là máy (`fleet_node`, id máy, chi tiết có `workspace_id`) hoặc loại trần (`model_cap`, chi tiết có số cũ nếu có, số mới và `workspace_id` của ghi đè). Đặt trần: dòng trần và dòng kiểm toán nằm trong **một giao dịch** (`PgCapStore.Set`); không ghi được dòng kiểm toán thì trần không đổi (test DB). Dừng và gỡ: dòng kiểm toán ghi **sau** khi lời gọi tới máy chủ chứa máy thành công; lỗi của máy chủ chứa máy hay không tìm thấy máy thì không có dòng nào. Giới hạn đã chấp nhận: nếu máy đã dừng hoặc đã gỡ mà ghi kiểm toán hỏng thì route trả 500 và log lỗi kèm id máy (đúng như `managedagent.Create`), vì hai việc không chung một giao dịch được.
- **D5 (số đo):** `fleet.Metrics` (stdlib, định dạng văn bản Prometheus) với `platform_fleet_nodes_running` (gauge, đọc lúc scrape), `platform_fleet_provision_duration_seconds` (histogram), `platform_fleet_provision_errors_total{reason}` (lý do thuộc tập cố định `create_failed`, `start_failed`, `cap_reached`, `not_entitled`, `no_owner`, `other`; giá trị lạ gộp vào `other`), `platform_model_usage_ratio{window="global_day"|"workspace_month_max"}` và `platform_model_workspaces_over_cap{window="month"}`. Không có nhãn hay dòng nào chứa tên hoặc id workspace hay máy (test); mức dùng so với trần được rút thành tỷ lệ và số workspace. Ghi nhận ở `fleet.Service` (`Ensure`, `start`) và ở `API.create` (đường tạo máy đang chạy thật). Phục vụ ở `GET /api/v1/internal/fleet/metrics` trên listener API (nội bộ; listener console trả 404 cho mọi `/api/` ngoài `/api/platform/`), chỉ đăng ký khi bật Fleet.
- **Giả định (D5), ghi rõ:** đề bài nói "gói số đo hiện có" và "đầu ra số đo mà các số đo console khác dùng"; trong `platform-management` **không có gói hay endpoint số đo nào** (gói `server/internal/metrics` thuộc module khác và dùng thư viện Prometheus mà module này không có). Nên bộ số đo trên là mới, không thêm phụ thuộc, và endpoint nội bộ ở trên là nơi duy nhất xuất chúng. Nếu người vận hành muốn đẩy chúng vào hệ thống số đo khác thì đó là việc triển khai.
- **D6:** handler nằm ở `internal/console/fleet.go`, route đăng ký trong `routeTable` của `handler.go`. Cần thêm hai gói nhỏ vì logic không thuộc về console: `internal/fleetadmin` (`Admin`: danh sách kèm mức dùng tháng, dừng, gỡ, đọc và đặt trần, tính tỷ lệ cho số đo) và các file `fleet/{ops,metrics,audit}.go`, `modelgateway/capstore.go`. Mọi file mới đã đăng ký bằng `pnpm sync:register`.
- **Dừng, gỡ và `Service`:** `Service.StopNode` giữ dữ liệu; `Service.RemoveNode` thu hồi token, rồi gỡ máy **giữ dữ liệu** (`keepData=true`, như route gỡ của API Task 3) và xóa bản ghi; cả hai lấy khóa theo workspace như `Ensure` và `Sweep`. Máy đã dừng hoặc đang gỡ thì dừng bị từ chối (409 `node_state`); gỡ máy hỏng được thử lại. Lỗi của máy chủ chứa máy trả 502 `host_unavailable`, nội dung lỗi chỉ vào log. **Dừng chỉ là dừng mềm:** `Sweep` vẫn khởi động lại máy khi workspace có việc chờ; muốn dứt hẳn thì gỡ.
- **Chưa nối (đã có từ trước, không đổi ở đây):** `main.go` dùng `UnavailableDriver` và không chạy `Service.Run` trừ khi đặt `PLATFORM_FLEET_DRIVER=docker` (mặc định tắt), nên dừng và gỡ từ console trả 502 khi để mặc định; `NodeStore` có thêm `NodeByID`.
- **Ghi chú Task 8 (phần frontend):**
  - **D-UI1:** Quy đổi USD sang micro-USD thực hiện ở giao diện (`Math.round(usd * 1_000_000)`), từ chối giá trị rỗng hoặc không dương trước khi gửi yêu cầu.
  - **D-UI2:** Nút dừng, gỡ và biểu mẫu đặt trần chỉ hiển thị cho `system_admin`, khớp quy tắc `fleet.write` ở Go. Máy chủ vẫn là nguồn kiểm soát chính; giao diện ẩn các điều khiển này chỉ để thuận tiện.
  - **D-UI3:** Chuỗi i18n dùng khóa tiếng Anh qua `t(...)` và thêm bản dịch tiếng Việt trong `platform-management/console/src/i18n/vi.ts`, theo đúng mẫu hiện có của console.
  - Đã quan sát lần chạy FAIL trước khi cài (`Fleet.test.tsx` lỗi không tìm thấy `./Fleet`; `schemas.test.ts` thiếu 3 mã `fleet.node_stopped`, `fleet.node_removed`, `model_cap.changed` trong `AUDIT_ACTIONS`). Sau khi cài, `Fleet.test.tsx`, `schemas.test.ts`, `App.test.tsx`, toàn bộ `pnpm --filter @delegora/platform-console test` (54 file, 685 test), `typecheck`, và `pnpm sync:register --check` đều PASS.
- Bước 1: **đã quan sát** lần chạy FAIL, trước khi cài. Khung (kiểu, hàm trả "not implemented", handler trả 501) có trước. Lần một: `console` panic lúc đăng ký route (`console: GET /api/platform/fleet/nodes lists no staff role`, vì ma trận chưa có hành động), `modelgateway` 10 test hỏng (ví dụ `status = 402, want 503`, `New accepted a gateway with no cap source`, `reads after 31s with ttl=1h = 0, want 2`), `fleet` 7 test (ví dụ `StopNode: fleet: not implemented`, `metrics lack the line "platform_fleet_nodes_running 1"`), `staff` 2 test (`FL1 fleet.read: Allowed(system_admin) = 0, want 2`), `audit` 2 test. Lần hai (sau khi thêm hai hàng ma trận): 12 test fleet của `console` hỏng với `status = 501, want 200/403/502/...`. Sau đó cài và các gói PASS.
- Kiểm chứng: test DB chạy trên CSDL test riêng `delegora_multica_51_test` (đã `migrate up` tới 1187); không dùng CSDL `multica` hay `.env`. `go test ./...` chạy song song trên CSDL dùng chung cho vài lỗi ngẫu nhiên ở gói `billing`, `billingapi` và các test DB cũ của `console` (tranh chấp dòng tài khoản thanh toán); chạy `-p 1` thì cả 57 gói PASS.
- Chưa kiểm chứng: dừng và gỡ qua Docker thật từ console (chỉ có driver giả; driver thật chưa nối); endpoint số đo chưa được scrape bởi hệ thống thật; `workspace_id` của ghi đè trần chưa được đối chiếu với bảng workspace (một id gõ nhầm tạo dòng không dùng tới).
- Bước 5 (commit) chưa làm.

### Task 9: Đầu cuối, tài liệu, nghiệm thu

**Files:**
- Create: `e2e/managed-machine.spec.ts`; `docs/specs/non-tech-experience/fleet-runbook.md`
- Modify: `SELF_HOSTING_ADVANCED.md` (cách cấu hình Fleet, tùy chọn)

- [ ] **Step 1:** E2E với driver giả đăng ký một runtime thật của môi trường phát triển: đăng ký mới → thẻ việc → "Đang chuẩn bị" → việc chạy. *(Trạng thái: written, not run. Spec đã viết và biên dịch; chưa chạy được trên stack hiện tại, xem ghi chú Task 9.)*
- [ ] **Step 2:** Diễn tập với Docker thật trên máy phát triển: một việc từ đầu đến kết quả qua cổng mô hình.
- [x] **Step 3:** Runbook: dựng máy chủ riêng, tường lửa, khóa, trần, xoay khóa, gỡ khẩn cấp. Không ghi địa chỉ hay giá trị thật. *(`fleet-runbook.md` và mục "Managed Machines (Optional)" trong `SELF_HOSTING_ADVANCED.md`.)*
- [ ] **Step 4:** `make check`, test của `platform-management`, `pnpm sync:register --check` → sạch. *(Phần đã chạy; `make check` không chạy, xem ghi chú.)* `make check` was not run because `scripts/check.sh` reuses services already listening on their ports and runs the Go tests against the database in `.env.worktree`, which is the live dev stack's database. Decision for the operator.
- [ ] **Step 5: Commit** `test(e2e): cover the managed machine path`

**Ghi chú Task 9 (phần backend và tài liệu):**

- **Step 1 (e2e):** `e2e/managed-machine.spec.ts` đi theo đường: workspace mới chưa có runtime, điền biểu mẫu việc, thấy "Đang chuẩn bị máy làm việc", runtime của máy đăng ký (hàng `agent_runtime` có `metadata.managed_node`, tạo bằng fixture, không có máy hay khóa thật), biểu mẫu tự chạy tiếp, việc chuyển sang "Đang làm". Điều kiện do stack đáp ứng (cờ `managed_machine` bật, gói có quyền, Fleet giả mà API trỏ tới trả máy chưa chạy); spec gọi `POST /api/managed-machine/ensure` một lần và tự bỏ qua kèm lý do khi cờ tắt (404) hoặc `unavailable`. `playwright test --list` biên dịch được. **Chạy thật: chưa.** Trên stack hiện tại spec dừng ở `TestApiClient.login` (`relation "verification_code_lockout" does not exist`): CSDL `delegora_multica_51` chưa chạy các migration mới nhất và api đang chạy commit cũ (`make status`: stale). Không khởi động lại hay migrate stack theo yêu cầu của lượt này; cờ và Fleet giả cũng chưa được cấu hình ở đó.
- **Step 2 (Docker thật): CHƯA LÀM.** `platform-management/cmd/platform-server/main.go` dòng 316 (`var fleetDriver fleet.Driver = fleet.UnavailableDriver{}`) dựng Fleet không có driver Docker, và `fleet.NewService` ở dòng 327 không được gọi `Run` hay `Sweep`; đây là các mục mở của Task 4 và Task 8. Diễn tập thật cần nối chúng trước (việc riêng). Docker có trên máy phát triển (`docker info`: 29.10.1), nhưng không tạo nút, container hay volume nào.
- **Step 3:** runbook ở `fleet-runbook.md` (tiếng Việt, địa chỉ minh họa `192.0.2.x` và `example.invalid`); mở đầu bằng trạng thái mã và các mục mở. Mục operator của `SELF_HOSTING_ADVANCED.md` nói cờ `managed_machine` mặc định tắt. Không thêm gì vào `apps/docs/` hay `README*.md`.
- **Step 4:** `make check` không chạy (bị cấm trong lượt này vì khởi động dịch vụ). Đã chạy test của `platform-management`, `pnpm sync:register` (đăng ký spec mới trong `scripts/sync/fork-contract.json`), `--list`, và test của `@delegora/docs`.

Bật cờ trên môi trường phục vụ khách là việc của người vận hành, sau khi đủ ba điều kiện ở spec mục 7.
