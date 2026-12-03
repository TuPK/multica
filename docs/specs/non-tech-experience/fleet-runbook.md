# Runbook vận hành máy do Delegora cấp (Fleet)

Trạng thái: bản nháp cho người vận hành. Thuộc [plan-phase2.md](plan-phase2.md) Task 9, theo [spec-phase2.md](spec-phase2.md). Mọi địa chỉ trong tài liệu là địa chỉ minh họa (`192.0.2.0/24` và `example.invalid`); thay bằng giá trị của môi trường mình khi làm, và không ghi giá trị thật vào tài liệu này.

Tính năng nằm sau cờ `managed_machine`, mặc định tắt. Chưa cấu hình Fleet thì bản cài không có tính năng này.

## 0. Tình trạng mã khi viết runbook

Đọc trước khi dựng máy chủ thật. Những mục dưới đây là việc mở đã ghi ở [plan-phase2.md](plan-phase2.md); runbook không giải chúng.

- `platform-management/cmd/platform-server/main.go` chọn driver bằng `PLATFORM_FLEET_DRIVER`. Để trống (mặc định, tắt) thì Fleet dùng `fleet.UnavailableDriver{}`: tạo, dừng và gỡ máy qua API hoặc console trả 502, và `Service.Run` không chạy, nên chưa có vòng đời tự động (dừng khi rảnh, xoay token, khởi động lại khi có việc). Đặt `docker` thì dùng driver Docker Engine và chạy `Service.Run` mỗi phút cho tới khi server tắt; mọi giá trị khác làm việc nạp cấu hình báo lỗi. `PLATFORM_FLEET_QUEUE_DSN` chỉ được đọc khi driver là `docker`. Chưa kiểm với máy chủ chứa máy thật.
- Route `start` của Fleet chưa cấp token mới (Task 4 D3 chưa nối hết), nên mục 4.3 dưới đây mô tả cách làm đúng khi đã nối.
- API create của Fleet chưa gọi `Ensure`, chưa kiểm quyền hay trần; `fleet.Entitlement` chưa nối với catalogue (nil nghĩa là có quyền); Fleet chưa đọc cờ `managed_machine`.
- Hàng đợi vẫn đếm việc chờ theo workspace, chưa lọc theo runtime có `metadata.managed_node`.

Bật cờ trên môi trường phục vụ khách chỉ sau khi các mục trên được xử lý và đủ ba điều kiện ở mục 7.

## 1. Dựng máy chủ riêng cho Fleet

Hai máy khác nhau, không dùng chung:

| Máy | Chạy | Không chạy |
| --- | --- | --- |
| Máy nền tảng (đã có) | server Delegora, CSDL, `platform-server` | máy khách |
| Máy chủ chứa máy (mới) | Docker và các container của máy khách | server, CSDL, `platform-server`, dịch vụ nội bộ |

Máy chủ chứa máy chỉ có một việc, nên một lần thoát khỏi container không chạm tới dữ liệu nền tảng.

`platform-server` mở các listener riêng (mã: `cmd/platform-server/main.go`):

- Listener API, cổng `PLATFORM_API_PORT`. Phục vụ `/api/v1/nodes`, `/api/v1/pat/verify`, `/api/v1/internal/` (kể cả số đo `/api/v1/internal/fleet/metrics`) và cổng mô hình `/gateway/anthropic/`. Listener này là **nội bộ**, không để ra internet. Route `pat/verify` không đòi thông tin xác thực.
- Listener console, cổng `PLATFORM_CONSOLE_PORT` (khác cổng API). Giới hạn bằng `PLATFORM_ADMIN_CIDRS` (danh sách mạng được vào console; trống nghĩa là không giới hạn, nên luôn đặt).
- `PLATFORM_TRUSTED_CIDRS`: mạng mà API tin `X-User-ID`. Mặc định là loopback và RFC 1918; chỉ thu hẹp, không mở rộng ra mạng của máy khách.

Cấu hình tối thiểu cho Fleet (đặt trong môi trường của `platform-server`; mọi giá trị là minh họa):

```bash
PLATFORM_FLEET_API_URL=https://api.example.invalid          # địa chỉ công khai của API Delegora, máy khách gọi vào
PLATFORM_FLEET_GATEWAY_URL=https://gateway.example.invalid  # địa chỉ cổng mô hình máy khách được cấp (tùy chọn)
PLATFORM_FLEET_DRIVER=docker                                 # để trống = tắt (mặc định); chỉ "docker" được nhận
PLATFORM_FLEET_MAX_NODES=0                                  # 0 = không tạo máy nào; đặt số tối đa khi sẵn sàng
PLATFORM_FLEET_TOKEN_TTL=720h                               # từ 1h đến 2160h
PLATFORM_FLEET_QUEUE_DSN=<chuỗi kết nối chỉ đọc tới CSDL của server>
```

Quy tắc của các URL: `http` hoặc `https`, không có thông tin đăng nhập, không có query hay fragment, không có dấu `/` cuối. `PLATFORM_FLEET_QUEUE_DSN` dùng một vai CSDL chỉ có quyền đọc hàng đợi; để trống thì vòng đời không dừng máy vì rảnh.

Trên server Delegora, trỏ tới `platform-server` bằng `DELEGORA_CLOUD_URL` (địa chỉ nội bộ, ví dụ `http://192.0.2.20:<PLATFORM_API_PORT>`).

Cả hai địa chỉ mà máy khách được cấp (`PLATFORM_FLEET_API_URL`, `PLATFORM_FLEET_GATEWAY_URL`) phải đứng sau một reverse proxy chỉ chuyển đúng đường dẫn cần: với API là các route daemon của server Delegora, với cổng là `/gateway/anthropic/`. Proxy không chuyển `/api/v1/internal/` và `/api/v1/pat/verify`.

## 2. Tường lửa của máy chủ chứa máy

Script `scripts/node-host-firewall.sh` sinh các quy tắc. Máy khách được ra: địa chỉ công khai của API, cổng mô hình, bộ phân giải tên được cấp, và internet công khai. Không được ra: máy khác, dải RFC 1918, `100.64.0.0/10`, loopback, link-local và metadata (`169.254.169.254`), và chính máy chủ chứa máy ngoài các địa chỉ được cho phép.

Bước xem trước (không đổi gì trên máy):

```bash
NODE_API_ADDR=192.0.2.10:8080 NODE_GATEWAY_ADDR=192.0.2.10:8081 NODE_DNS=192.0.2.53 \
  scripts/node-host-firewall.sh --print
```

`NODE_API_ADDR` và `NODE_GATEWAY_ADDR` là địa chỉ IPv4 và cổng thật mà máy khách gọi tới; `NODE_DNS` là danh sách bộ phân giải ngăn cách bằng dấu phẩy (tùy chọn). Kết quả gồm hai chuỗi quy tắc riêng, `DELEGORA-NODE` (lưu lượng chuyển tiếp, móc từ `DOCKER-USER`) và `DELEGORA-NODE-HOST` (lưu lượng tới chính máy chủ, móc từ `INPUT`), áp cho mọi cầu `dn-+`.

Việc áp quy tắc (`--apply`, cần root và `iptables`) là việc của người vận hành, sau khi đọc kết quả `--print`; runbook và Task 9 không áp. Chạy lại `--apply` sau mỗi thay đổi địa chỉ được an toàn: nó ghi đè hai chuỗi và chỉ thêm mỗi móc một lần.

Kiểm tra sau khi áp, từ trong một máy thử (không phải của khách): không gọi được máy khác, `169.254.169.254`, một địa chỉ RFC 1918 bất kỳ và `/api/v1/internal/`.

## 3. Khóa

| Khóa | Đặt ở đâu | Ghi chú |
| --- | --- | --- |
| Token máy `mcn_` | Cấp cho từng máy khi tạo và khi khởi động; CSDL chỉ giữ băm | Gắn một workspace và một máy; thu hồi khi gỡ máy |
| Khóa nhà cung cấp mô hình | `PLATFORM_MODEL_UPSTREAM_KEY`, trong môi trường của `platform-server` | **Không bao giờ** đặt trên máy khách, trong ảnh, log hay phản hồi |
| `PLATFORM_MODEL_UPSTREAM_URL` | Môi trường của `platform-server` | Địa chỉ nhà cung cấp; có giá trị mặc định |
| `PLATFORM_MODEL_PRICE_JSON` | Môi trường của `platform-server` | Bảng giá theo mô hình, do người vận hành đặt |
| `PLATFORM_SESSION_SECRET` | Môi trường của `platform-server` | Bắt buộc, theo cấu hình hiện có |

- Máy khách chỉ nhận địa chỉ cổng và token riêng của nó (`ANTHROPIC_BASE_URL` và khóa tương ứng). Cổng gắn khóa thật ở yêu cầu đi ra, cắt khóa khỏi thân và header lỗi của nhà cung cấp.
- Không có `PLATFORM_MODEL_UPSTREAM_KEY` thì cổng trả 503 `gateway_unavailable` cho mọi yêu cầu (đóng khi lỗi).
- Lưu các khóa trong kho bí mật của hệ thống triển khai; không đưa vào mã, tệp `.env` được commit hay tài liệu.

## 4. Trần chi tiêu

Cổng mô hình từ chối mọi yêu cầu (402 `model_cap_reached`) khi chưa có trần được cấu hình, và khi chạm trần.

- Trần đặt trong console (màn Fleet; người đặt cần vai `system_admin`), tương ứng route `PUT /api/platform/fleet/model-caps`. Có ba loại: `global_daily` (USD cho mọi workspace theo ngày UTC), `workspace_monthly_default` (mỗi workspace theo tháng UTC) và `workspace_monthly` (ghi đè cho một workspace). Giá trị lớn hơn 0 và không quá một tỷ USD.
- Mỗi lần đặt trần ghi vào nhật ký kiểm toán (`model_cap.changed`) cùng giao dịch với dòng trần.
- Trần mới có hiệu lực sau tối đa 30 giây (cổng giữ bộ nhớ đệm một lần đọc tối đa 30 giây cho mỗi workspace). Cần dừng chi tiêu ngay thì gỡ máy (mục 6), đừng chờ trần.
- Hai biến `PLATFORM_MODEL_CAP_WORKSPACE_MONTHLY_USD` và `PLATFORM_MODEL_CAP_GLOBAL_DAILY_USD` không còn được đọc; đặt chúng không có tác dụng.
- `PLATFORM_FLEET_MAX_NODES` là trần số máy: mặc định 0 (không tạo máy nào). Vượt thì việc chờ và người vận hành được báo.
- Số đo mức dùng so với trần xuất ở `GET /api/v1/internal/fleet/metrics` trên listener API (nội bộ): `platform_model_usage_ratio`, `platform_model_workspaces_over_cap`, cùng `platform_fleet_nodes_running`, `platform_fleet_provision_duration_seconds` và `platform_fleet_provision_errors_total`. Không có nhãn chứa tên hay id workspace hoặc máy. Việc đẩy các số đo này sang hệ thống giám sát là việc của triển khai.

## 5. Xoay token

Token không được gia hạn tại chỗ. Xoay bằng dừng rồi khởi động (Task 4 D3):

1. `Start` luôn thu hồi token cũ, cấp token mới, ghi vào máy trước khi chạy container.
2. `Sweep` (khi đã được chạy) dừng máy đang chạy có token hết hạn trong 24 giờ, khi không còn lượt nào đang chạy; nếu có việc chờ thì khởi động lại ngay với token mới. Máy không có token còn hiệu lực cũng được xoay.
3. Thời hạn token là `PLATFORM_FLEET_TOKEN_TTL` (mặc định 720 giờ).

Xoay thủ công khi nghi lộ token: dừng máy từ console (mục 6), rồi để vòng đời hoặc người vận hành khởi động lại. Token cũ bị thu hồi khi khởi động. Lưu ý trạng thái mã ở mục 0: route `start` hiện chưa cấp token mới, nên cho đến khi nối xong, cách chắc chắn là gỡ máy (thu hồi token) và để workspace tạo máy mới.

Xoay khóa nhà cung cấp: đổi `PLATFORM_MODEL_UPSTREAM_KEY` ở `platform-server` và khởi động lại dịch vụ đó; máy khách không phải đổi gì vì chưa bao giờ giữ khóa này.

## 6. Gỡ khẩn cấp

Cần sự cố hoặc nghi ngờ lạm dụng, theo thứ tự:

1. **Dừng** máy trong console (màn Fleet, `POST /api/platform/fleet/nodes/{id}/stop`). Dừng giữ dữ liệu. Đây là dừng mềm: `Sweep` vẫn có thể khởi động lại máy nếu workspace có việc chờ.
2. **Gỡ** máy (`POST /api/platform/fleet/nodes/{id}/remove`). Gỡ thu hồi token, gỡ container **giữ ổ dữ liệu** (như route gỡ của API) và xóa bản ghi máy.
3. Cần cắt chi tiêu mô hình ngay: đặt trần nhỏ (mục 4), hoặc xóa khóa `PLATFORM_MODEL_UPSTREAM_KEY` khỏi môi trường và khởi động lại `platform-server`.
4. Cần cắt mạng ngay: dừng container Docker trên máy chủ chứa máy (việc của người vận hành, trực tiếp trên máy đó).

Chỉ `system_admin` dừng và gỡ được; vai nhân viên khác nhận 403. Dừng và gỡ ghi nhật ký kiểm toán (`fleet.node_stopped`, `fleet.node_removed`) sau khi máy chủ chứa máy xác nhận; lỗi của máy chủ chứa máy trả 502 `host_unavailable` và không có dòng nhật ký. Khi driver chưa nối (mục 0), cả hai trả 502.

Xóa ổ dữ liệu của một workspace theo quy trình xóa workspace hiện có, không theo route gỡ.

## 7. Điều kiện trước khi bật cờ cho khách

Theo spec mục 7. Đây là việc của người vận hành, ngoài mã:

1. Giai đoạn 1 đã chạy thật và có số đo ở `measurement.md` (thời gian và token mỗi loại việc), dùng để đặt trần.
2. Có máy chủ riêng cho máy khách (mục 1), một khóa API thương mại ở `PLATFORM_MODEL_UPSTREAM_KEY`, tường lửa đã áp và đã kiểm (mục 2), và trần đã đặt (mục 4).
3. Đã rà soát pháp lý việc xử lý dữ liệu cá nhân gửi tới nhà cung cấp mô hình.

Thêm vào đó, các mục mở ở mục 0 phải được đóng. Sau khi đủ, bật cờ `managed_machine` cho môi trường phục vụ khách; spec 5 quy định cờ tắt thì không tạo máy mới và máy đang có được dừng, nhưng Fleet chưa đọc cờ (mục 0).
