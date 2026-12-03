# Thử nghiệm daemon chạy bằng token máy (`mcn_`)

Trạng thái: đã đo (2026-12-03). Thuộc [plan-phase2.md](plan-phase2.md) Task 1; trả lời hai mục "Chưa kiểm chứng" của [spec-phase2.md](spec-phase2.md) mục 8.

**Kết quả cổng (Step 5): PASS.** Daemon đăng ký, nhận việc, chạy một lượt agent, báo cáo và tắt chỉ bằng route trong nhóm `/api/daemon`. Không có route người dùng ghi dữ liệu nào bị cần. Spec 4.3 không phải sửa.

## 1. Cách làm

Mọi thứ chạy trên máy phát triển, tách khỏi môi trường đang chạy: cổng riêng, CSDL riêng, thư mục nhà riêng cho container. Không dùng `.env` chính, không khởi động lại dịch vụ nào có sẵn.

- **Server**: bản dựng từ nhánh `main` hiện tại (`go build ./cmd/server`), CSDL mới `<spike-db>` trên PostgreSQL dùng chung, `migrate up`, cổng `<api-port>`. `APP_ENV=development`, `DELEGORA_DEV_VERIFICATION_CODE` bật để tạo một người dùng và một workspace; `DELEGORA_CLOUD_URL` trỏ tới Fleet giả. Không đặt `REDIS_URL` (verify không được cache, mỗi lời gọi `mcn_` hỏi Fleet giả một lần).
- **Fleet giả** (script Node ~15 dòng, ghi từng yêu cầu vào log): `POST /api/v1/pat/verify` trả `{"valid":true,"owner_id":"<owner-id>","instance_id":"<instance-id>","instance_record_id":"<record-id>"}` cho đúng một token thử, còn lại `valid:false`. Đây là dạng phản hồi hiện tại; `workspace_id` (Task 2) chưa có, nên token chưa bị ràng workspace.
- **Container**: ảnh Debian có sẵn (`pgvector/pgvector:pg17`, chỉ dùng làm nền), chạy không phải root, mạng cầu mặc định của Docker (không dùng `--network host`: cổng sức khỏe daemon `19514` của daemon trên máy chủ sẽ đụng với daemon trong container). Gắn vào chỉ đọc: binary `delegora` dựng từ cùng nhánh, và binary Claude Code. Thư mục nhà là thư mục tạm riêng.
- **Nhật ký route**: log yêu cầu của server (`http request method=… path=… status=…`), cắt theo mốc dòng trước và sau mỗi pha. Log ghi đường dẫn thật; tài liệu này thay id bằng `{…}`. Route `/health` bị bỏ khỏi log.
- **Cổng mô hình giả (Step 4)**: hai script Node. Upstream giả trả luồng SSE theo định dạng Messages API, mỗi sự kiện cách nhau 150 ms. Proxy chuyển tiếp thay `x-api-key` bằng khóa giả của upstream, ghi thời điểm chunk đầu và các khối `usage`. Không có khóa nhà cung cấp thật ở đâu; khóa trong container là chuỗi giả.

Lệnh (giá trị thay bằng placeholder; `<bridge-gateway>` là địa chỉ cổng của mạng cầu Docker):

```bash
# Server và CSDL riêng
createdb <spike-db>
(cd server && go build -o <tmp>/server ./cmd/server && go build -o <tmp>/migrate ./cmd/migrate && go build -o <tmp>/delegora ./cmd/delegora)
(cd server && DATABASE_URL=<spike-db-url> <tmp>/migrate up)
APP_ENV=development JWT_SECRET=<fake> DELEGORA_DEV_VERIFICATION_CODE=<code> PORT=<api-port> \
  DATABASE_URL=<spike-db-url> DELEGORA_CLOUD_URL=http://127.0.0.1:<fleet-port> <tmp>/server

# Người dùng, workspace (API, bằng JWT của người dùng thử)
POST /auth/send-code, POST /auth/verify-code, POST /api/workspaces

# Container nút
docker run -d --name <node> --user <uid>:<gid> -e HOME=/home/node \
  -v <tmp-home>:/home/node -v <tmp>/delegora:/usr/local/bin/delegora:ro \
  -v <claude-binary>:/usr/local/bin/claude:ro \
  -e DELEGORA_SERVER_URL=http://<bridge-gateway>:<api-port> <base-image> sleep infinity

# Step 1: đăng nhập bằng token máy, rồi khởi động daemon
docker exec <node> delegora login --token <node-token>
docker exec -d <node> delegora daemon start --foreground --no-auto-update --no-auto-reload --poll-interval 2s

# Pha 2 (Step 2 và 4): khởi động lại daemon với gateway giả, tạo agent và một thẻ việc
docker exec -d -e ANTHROPIC_BASE_URL=http://<bridge-gateway>:<proxy-port> -e ANTHROPIC_API_KEY=<fake-key> \
  <node> delegora daemon start --foreground --no-auto-update --no-auto-reload --poll-interval 2s
POST /api/agents   (runtime của daemon vừa đăng ký)
POST /api/issues   (giao cho agent đó)

# Tắt
docker exec <node> delegora daemon stop
```

Hai pha:

1. **Pha 1**: `daemon start` rồi để chạy ~25 giây rảnh, rồi `daemon stop`. Cho danh sách khởi động, đăng ký, tắt.
2. **Pha 2**: khởi động lại với `ANTHROPIC_BASE_URL` trỏ proxy, tạo agent và một thẻ việc ("Say hello"), đợi lượt chạy xong, đợi thêm ~25 giây (qua một chu kỳ heartbeat), `daemon stop`.

Kiểm tra bằng CSDL của lần chạy: hàng nhiệm vụ ở trạng thái `completed`, có 1 bình luận trả lời, và bảng usage nhiệm vụ có `12` token vào, `5` token ra, trùng với con số upstream giả phát.

Các `--no-auto-update --no-auto-reload` được đặt để daemon không gọi ra internet; trong ảnh máy thật hai cờ này cũng nên đặt (ảnh cố định phiên bản).

## 2. Route daemon đã gọi

Tất cả thuộc nhóm `r.Route("/api/daemon")` (middleware `DaemonAuth`). Mọi lời gọi dưới đây trả 2xx (hoặc 304/204) với token `mcn_`; riêng `GET /api/daemon/ws` là nâng cấp WebSocket (log ghi `status=0`).

**Khởi động và đăng ký (pha 1 và pha 2):**

| Phương thức | Mẫu đường dẫn | Ghi chú |
| --- | --- | --- |
| GET | `/api/daemon/workspaces` | Đọc danh sách workspace. Lặp lại, thường 304 |
| GET | `/api/daemon/workspaces/{workspaceId}/runtime-profiles` | Đọc lúc khởi động và lặp lại |
| GET | `/api/daemon/workspaces/{workspaceId}/repos` | Đọc lúc khởi động và lặp lại |
| POST | `/api/daemon/register` | Đăng ký runtime |
| POST | `/api/daemon/runtimes/{runtimeId}/recover-orphans` | Ngay sau đăng ký |
| GET | `/api/daemon/ws` | WebSocket đánh thức việc |
| POST | `/api/daemon/tasks/claim` | Nhận việc, lặp lại theo chu kỳ poll |
| POST | `/api/daemon/runtimes/{runtimeId}/web-engine` | Báo trạng thái (204), xuất hiện ở pha 2 |

**Chạy một việc (pha 2):**

| Phương thức | Mẫu đường dẫn |
| --- | --- |
| POST | `/api/daemon/workspaces/{workspaceId}/issues/gc-check` |
| POST | `/api/daemon/runtimes/{runtimeId}/tasks/{taskId}/skill-bundles/resolve` |
| GET | `/api/daemon/tasks/{taskId}/status` |
| POST | `/api/daemon/tasks/{taskId}/start` |
| POST | `/api/daemon/tasks/{taskId}/supplements/claim` |
| POST | `/api/daemon/tasks/{taskId}/environment-configs` |
| POST | `/api/daemon/tasks/{taskId}/context-receipt` |
| POST | `/api/daemon/tasks/{taskId}/messages` |
| POST | `/api/daemon/tasks/{taskId}/progress` |
| POST | `/api/daemon/tasks/{taskId}/session` |
| POST | `/api/daemon/tasks/{taskId}/usage` |
| POST | `/api/daemon/tasks/{taskId}/complete` |

**Tắt (cả hai pha):**

| Phương thức | Mẫu đường dẫn |
| --- | --- |
| POST | `/api/daemon/deregister` |

Tổng: 21 route khác nhau, đều trong `/api/daemon` (khởi động và đăng ký 8, chạy một việc 12, tắt 1).

**Route daemon có trong mã nhưng chưa gặp trong lượt đo.** `POST /api/daemon/heartbeat` có trong mã daemon (`client.go`) và là đường dự phòng khi kênh WebSocket không báo sống; trong ~60 giây chạy, log server không có lời gọi nào, nên tim đập đi qua WebSocket. Các route khác chỉ xuất hiện ở nhánh lỗi hoặc tính năng không dùng trong lượt này: `tasks/{taskId}/fail`, `cancel-ack`, `rate-limits`, `environments`, `wait-local-directory`, `supplements/{commentId}/ack`, `runtimes/{runtimeId}/tasks/{taskId}/prepare-lease`, `runtimes/{runtimeId}/environment-commands/...`, các `.../result` của runtime (models, update, local-skills, local-directory, quickstart), `gc-check` của issue, chat, autopilot và task, `knowledge/...` của workspace, `plugin-hooks` và các `credential`. Đề nghị Task 2 cho **cả nhóm `/api/daemon`** qua (đã là danh sách phản ánh đúng những gì daemon có thể gọi), thay vì chỉ 21 route đo được.

## 3. Lời gọi ngoài nhóm route daemon

| Lời gọi | Từ đâu | Kết quả với `mcn_` hôm nay | Có cần không |
| --- | --- | --- | --- |
| `POST /api/tokens/current/renew` | Daemon, mỗi lần khởi động và mỗi chu kỳ gia hạn | 403 ("chỉ người đã đăng nhập mới làm được, không phải lượt agent hay token máy"). Daemon ghi một dòng debug, thử lại ở chu kỳ sau và chạy bình thường | Không. Phải tiếp tục bị 403; gia hạn token máy là việc của dịch vụ Fleet, không phải của daemon |
| `GET /api/me` | `delegora login --token` (CLI, một lần lúc đăng nhập) | 200 | Chỉ nếu ảnh máy chạy `delegora login --token`. Không gặp ở daemon |
| `GET /api/workspaces` | `delegora login --token` (một lần lúc đăng nhập) | 200 | Như trên |

Không có lời gọi ghi dữ liệu người dùng nào ngoài nhóm daemon. Trong cả hai pha daemon không gọi `GET /api/me` hay bất kỳ route người dùng nào khác.

**Danh sách cho phép của Task 2:**

- Toàn bộ nhóm `/api/daemon` (mục 2), đúng workspace của token.
- Nếu ảnh vẫn dùng `delegora login --token`: thêm `GET /api/me` và `GET /api/workspaces` (chỉ đọc, kết quả không lộ workspace khác khi đã lọc theo workspace của token). Cách gọn hơn là Fleet ghi sẵn cấu hình CLI trong ảnh và bỏ bước đăng nhập; khi đó không cần hai route này.
- `POST /api/tokens/current/renew` không thêm vào; giữ 403.

Hai lời gọi khác xuất hiện ở Fleet giả, cả hai từ phía **server** chứ không phải từ máy, ghi lại để Task 3 biết:

- `POST /api/v1/pat/verify`: gọi mỗi yêu cầu `mcn_` (49 lần trong cả buổi đo gồm hai lần đăng nhập và hai pha, không có Redis nên không cache). Task 3 phải chịu tải này, hoặc server cần Redis để cache 60 giây như thiết kế.
- `GET /api/v1/internal/entitlement-policies/{workspaceId}`: server hỏi chính sách theo workspace vì `DELEGORA_CLOUD_URL` được đặt; Fleet giả trả 404 và server vẫn chạy bình thường. Không liên quan token máy.

## 4. Streaming và usage qua cổng mô hình

Công cụ agent: Claude Code `2.1.332`, chạy trong container bởi daemon, với `ANTHROPIC_BASE_URL` trỏ proxy và `ANTHROPIC_API_KEY` là chuỗi giả.

- **Yêu cầu CLI gửi tới proxy:** `HEAD /api/hello` (kiểm tra kết nối, không thân) và `POST /v1/messages?beta=true` với `stream: true`. Khóa đi trong header `x-api-key`; không có `Authorization`. Proxy cần chấp nhận cả `HEAD` lẫn đường dẫn có query `?beta=true`. Mô hình lấy từ thân yêu cầu (`model`).
- **Streaming chạy:** phản hồi `text/event-stream` được chuyển tiếp từng chunk. Chunk đầu tới sau 154 ms, kết thúc sau 1206 ms; upstream giả phát bảy sự kiện cách nhau 150 ms, nên proxy không gom đệm. Daemon ghi `first_output_received` và hai tin nhắn agent cho server qua `tasks/{taskId}/messages`. Lượt chạy kết thúc `completed`.
- **Dạng usage trong luồng** (theo định dạng Messages API mà upstream giả phát, proxy tách bằng cách đọc luồng khi chuyển tiếp):
  - `message_start.message.usage`: `input_tokens`, `output_tokens` (giá trị ban đầu), `cache_creation_input_tokens`, `cache_read_input_tokens`.
  - `message_delta.usage`: `output_tokens` cuối cùng (cộng dồn cả lượt, không phải phần tăng thêm). Cổng phải lấy giá trị `output_tokens` của sự kiện cuối, không cộng với giá trị ở `message_start`.
  - Không phản hồi nào chứa số tiền; cổng tự tính từ token.
- **Daemon cũng báo usage riêng** qua `POST /api/daemon/tasks/{taskId}/usage`: ở lần đo là `12` vào, `5` ra, `0` cache, ghi theo `claude-…` model. Có thể đối chiếu số của cổng với số này.
- Khóa của client không tới upstream: proxy bỏ `x-api-key` của client và đặt khóa upstream.

## 5. Cổng (Step 5)

**PASS.** Daemon chạy bằng `mcn_` chỉ với route trong `/api/daemon`: khởi động, đăng ký, nhận việc, chạy, báo cáo và tắt đều thành công, kèm một lượt agent hoàn tất qua proxy. Lời gọi ngoài nhóm duy nhất của daemon là `POST /api/tokens/current/renew`, bị 403 mà daemon bỏ qua. Spec 4.3 giữ nguyên: câu "cùng các lời gọi đọc mà daemon cần lúc khởi động" khớp với kết quả (đó là các `GET /api/daemon/workspaces...` trong chính nhóm daemon).

## 6. Giả định và điểm chưa kiểm chứng

Giả định đã dùng:

- Fleet giả trả `valid:true` không kèm `workspace_id`; token chưa ràng workspace vì Task 2 chưa làm. Danh sách route không phụ thuộc điều này, nhưng việc "đúng workspace" chưa được đo.
- Container chạy trên mạng cầu mặc định, không áp quy tắc mạng của spec 4.5. Chỉ đo route, không đo cách ly mạng.
- Ảnh nền là ảnh Debian có sẵn trên máy, không phải `Dockerfile.node` (chưa tồn tại). Claude Code gắn từ binary của máy phát triển.
- Người dùng thử được duyệt trực tiếp trong CSDL riêng của lần đo để qua cổng duyệt tài khoản.

Chưa kiểm chứng:

- Upstream là giả, nên chỉ chứng minh đường truyền (streaming, tên trường usage theo định dạng đã biết). Các trường usage thật có thể nhiều hơn (ví dụ chi tiết tạo cache, tầng dịch vụ); cổng phải bỏ qua trường lạ. Chưa chạy lượt có công cụ (tool use) hay `count_tokens`, chưa chạy lượt dài hay hủy giữa chừng.
- Lệnh `delegora` mà agent gọi bên trong lượt chạy (ví dụ bình luận, đổi trạng thái) dùng token theo lượt, không phải `mcn_`; lượt đo không gọi lệnh nào nên chưa xác nhận trên token máy.
- Chỉ một workspace, một runtime, một việc; chưa đo hai việc đồng thời hay khởi động lại giữa chừng việc.
- Công cụ agent khác (Codex và các công cụ khác) chưa thử.
- Log server không ghi `GET /health`, và chỉ ghi route đã khớp; những route daemon chưa gặp ở mục 2 chưa được thực thi.
