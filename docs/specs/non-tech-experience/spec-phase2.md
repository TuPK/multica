# Giai đoạn 2: máy do Delegora vận hành, tự đăng ký dùng được ngay

Trạng thái: thiết kế đã chốt (2026-12-02), chưa có mã. Các quyết định do người thiết kế chọn, lý do ghi cạnh từng quyết định.
Nền: [spec.md](spec.md) (mục 1 đến 4, và giao diện đơn giản ở mục 6). Kế hoạch: [plan-phase2.md](plan-phase2.md).

## 1. Mục đích

Người tự đăng ký chọn nghề, bấm một thẻ việc và nhận kết quả mà không cài gì, không có tài khoản công cụ AI riêng, không cần người vận hành làm tay.

## 2. Mục tiêu, không làm, phản mục tiêu

**Mục tiêu**

- G1. Tự đăng ký đến kết quả đầu tiên không có bước cài đặt nào.
- G2. Máy được cấp trong dưới 2 phút kể từ khi cần.
- G3. Một workspace không đọc, không ghi, không gọi được gì của workspace khác hoặc của hạ tầng nội bộ.
- G4. Chi phí mô hình có trần theo workspace và theo toàn hệ thống; chạm trần thì dừng nhận việc, không vượt.
- G5. Người dùng tự kết nối máy của họ không thấy gì thay đổi.

**Không làm**

Chạy nhiều vùng; nhiều nhà cung cấp hạ tầng; người dùng chọn cấu hình máy; người dùng SSH vào máy; máy cho gói không đủ số agent của một đội; thay đổi bảng giá (người vận hành quyết).

**Phản mục tiêu**

- Khóa của nhà cung cấp mô hình nằm trên máy của khách.
- Một thông tin đăng nhập trên máy dùng được cho nhiều hơn workspace của nó.
- Máy chạy mãi khi không có việc.

## 3. Phương án

| Phương án | Được | Mất | Chọn |
| --- | --- | --- | --- |
| A. Mỗi workspace một container chạy daemon hiện có | Dùng nguyên toàn bộ kỹ năng, cổng kiểm, quy trình; ranh giới cách ly rõ | Phải vận hành hạ tầng container | **Có** |
| B. Máy chủ tự thực thi qua một dịch vụ agent được lưu trữ sẵn (như `server/internal/qoderruntime`) | Không vận hành máy | Phụ thuộc một nhà cung cấp, thiếu công cụ mà đội ngành cần | Không |
| C. Người dùng tự kết nối một dịch vụ đám mây | Không tốn hạ tầng | Vẫn là một bước cài đặt kỹ thuật | Không (đang có sẵn cho ai muốn) |

## 4. Thiết kế

### 4.1 Dịch vụ cấp máy (Fleet) nằm trong `platform-management`

Server đã nói chuyện với một dịch vụ cấp máy qua `DELEGORA_CLOUD_URL`: `/api/v1/nodes` (list, create, delete, start, stop, status) qua `server/internal/handler/cloud_runtime.go`, và `/api/v1/pat/verify` cho token `mcn_` qua `server/internal/auth/cloud_pat.go`. Dịch vụ này chưa có trong kho. Giai đoạn 2 cài nó trong `platform-management` (đã là đích của `DELEGORA_CLOUD_URL` cho gói và hạn mức), theo đúng hợp đồng hiện có.

- Gói mới `platform-management/internal/fleet/`: trạng thái máy, token, driver.
- Giao diện `Driver { Create, Start, Stop, Remove, Status }`; bản đầu là Docker trên một máy chủ dành riêng cho máy khách. Máy chủ đó không chạy server, CSDL hay dịch vụ nội bộ.
- Bảng `platform_node` (workspace_id, owner_id, instance_id, trạng thái, hoạt động cuối) và `platform_node_token` (hash, node, hết hạn, thu hồi). Không khóa ngoại.
- Mỗi workspace nhiều nhất một máy.

### 4.2 Ảnh máy

Ảnh container mới (`Dockerfile.node`): CLI `delegora`, một công cụ agent được hỗ trợ, Python và các công cụ mà các đội ngành cần. Người dùng không phải root. Ổ dữ liệu riêng cho mỗi máy (thư mục làm việc); gỡ máy thì giữ ổ, xóa workspace thì xóa ổ.

### 4.3 Token của máy

- Token `mcn_` gắn với **một** workspace và một máy. Phản hồi verify có thêm `workspace_id`.
- Server chỉ chấp nhận token này trên các route daemon cần, và chỉ cho workspace đó: đăng ký, nhận việc, báo cáo, cùng các lời gọi đọc mà daemon cần lúc khởi động (xác định ở plan, task đo). Mọi route khác trả 403.
- Token có hạn ngắn, được gia hạn khi máy còn sống; thu hồi khi gỡ máy.

### 4.4 Cổng mô hình

Khóa của nhà cung cấp mô hình chỉ nằm ở dịch vụ nền tảng. Máy nhận một địa chỉ cổng và token riêng của nó (biến `ANTHROPIC_BASE_URL` và khóa tương ứng).

- Cổng chuyển tiếp yêu cầu, gắn khóa thật, ghi token đã dùng theo workspace.
- Kiểm trần trước khi chuyển tiếp. Chạm trần: trả lỗi có mã riêng; lượt chạy hỏng với lý do riêng, không tự thử lại, và người dùng thấy "Đã dùng hết mức của tháng này".
- Có trần theo workspace theo tháng và trần toàn hệ thống theo ngày. Chưa cấu hình trần thì cổng từ chối mọi yêu cầu.
- Không lưu nội dung yêu cầu hay phản hồi.

### 4.5 Mạng

Mạng riêng cho máy khách, các máy không thấy nhau. Chỉ được ra: địa chỉ công khai của API, cổng mô hình, và internet cho việc tra cứu. Chặn mọi dải địa chỉ nội bộ, link-local và metadata. `/api/v1/pat/verify` và `/api/v1/internal/` không truy cập được từ mạng này.

### 4.6 Vòng đời

| Sự kiện | Hành động |
| --- | --- |
| Việc cần máy mà workspace đủ điều kiện chưa có | Tạo máy |
| Có việc trong hàng đợi, máy đang dừng | Khởi động |
| Không có lượt chạy nào trong 30 phút | Dừng |
| Gói hết hiệu lực | Dừng, giữ ổ dữ liệu |
| Xóa workspace | Gỡ máy, thu hồi token, xóa ổ (theo quy trình xóa workspace hiện có) |
| Tạo hoặc khởi động hỏng | Thử lại có giãn cách, tối đa 3 lần, rồi báo lỗi cho người dùng và người vận hành |

Fleet đọc hàng đợi lượt chạy (chỉ đọc) để biết máy đang rảnh hay có việc chờ; server không phải gọi Fleet mỗi lần có việc.

Điều kiện được cấp máy là một mục hạn mức mới `managed_machine` trong `platform-management/internal/plan/catalogue.json`; gói nào bật là cấu hình của người vận hành.

Việc tạo máy tốn tiền nhưng chạy tự động: người vận hành duyệt một lần bằng cách đặt trần (số máy tối đa, trần mô hình). Vượt số máy tối đa thì việc chờ và người vận hành được báo.

### 4.7 Phía người dùng

- Onboarding khi `ui_mode` là `simple`: chọn nghề rồi vào thẳng Trang chủ. Tên workspace, địa chỉ và tiền tố được tự đặt; trùng địa chỉ thì thêm hậu tố. Không có bước kết nối máy.
- Bấm "Bắt đầu" khi chưa có máy: hiện "Đang chuẩn bị máy làm việc", giữ bản nháp, tự chạy tiếp khi máy online. Quá 5 phút thì báo chưa chuẩn bị được và cho thử lại.
- Máy do Delegora vận hành hiện trong trang đầy đủ với tên "Máy của Delegora"; không sửa, không chia sẻ, không xem cấu hình.
- Đội cài trên máy này dùng chính máy này, không hỏi.

### 4.8 Vận hành

Console có danh sách máy (trạng thái, workspace, hoạt động cuối, mức dùng mô hình), dừng và gỡ máy, đặt trần. Mọi thao tác ghi vào nhật ký kiểm toán hiện có. Số đo: máy đang chạy, thời gian cấp máy, lỗi cấp máy, mức dùng so với trần.

## 5. Cờ và tương thích

Cờ `managed_machine` mặc định tắt. Tắt thì không tạo máy mới, máy đang có được dừng, mọi thứ khác như giai đoạn 1. Bản cài tự triển khai không cấu hình Fleet thì không có tính năng này.

## 6. Kiểm tra

- Cách ly: từ trong một máy không gọi được máy khác, dải nội bộ, `/api/v1/internal/`; token của máy A bị từ chối với workspace B và với route người dùng.
- Cổng mô hình: chạm trần thì từ chối; chưa cấu hình trần thì từ chối; khóa thật không xuất hiện trong môi trường, log hay phản hồi.
- Vòng đời: mỗi dòng ở bảng 4.6 có test với driver giả; một test tích hợp với Docker thật.
- Đầu cuối: đăng ký mới đến kết quả, không có máy tự kết nối nào.

## 7. Điều kiện bắt đầu

- Giai đoạn 1 đã chạy thật và có số đo (`measurement.md`): thời gian và token mỗi loại việc, dùng để đặt trần.
- Người vận hành có một máy chủ riêng cho máy khách, một khóa API thương mại và đã đặt trần. Đây là việc ngoài mã; mã vẫn xây và kiểm được trên máy phát triển.
- Đã rà soát pháp lý việc xử lý dữ liệu cá nhân gửi tới nhà cung cấp mô hình, trước khi bật cho khách thật.

## 8. Chưa kiểm chứng

- Daemon chạy được hoàn toàn bằng token máy: những lời gọi nào ngoài route daemon nó cần.
- Công cụ agent dùng trong ảnh hoạt động đúng qua cổng mô hình (đặc biệt luồng streaming).
