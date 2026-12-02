# Giai đoạn 3: kênh Zalo — nhận kết quả và trả lời

Trạng thái: thiết kế đã chốt (2026-12-02), chưa có mã. Các quyết định do người thiết kế chọn, lý do ghi cạnh từng quyết định.
Nền: [spec.md](spec.md), mục 6. Kế hoạch: [plan-phase3.md](plan-phase3.md). Không phụ thuộc giai đoạn 2.

## 1. Mục đích

Người dùng giao diện đơn giản biết việc đã xong hoặc đang chờ họ, trả lời được, và giao việc ngắn, ngay trong Zalo.

## 2. Mục tiêu, không làm, phản mục tiêu

**Mục tiêu**

- G1. Việc chuyển sang "Chờ bạn" hoặc "Xong" thì người đã liên kết nhận tin trong dưới 1 phút.
- G2. Trả lời trên Zalo: đóng việc hoặc yêu cầu sửa.
- G3. Nhắn tin tự do cho trợ lý như mọi kênh chat đang có.
- G4. Kết nối trong ba bước, không cần kiến thức kỹ thuật.

**Không làm**

Tài khoản Zalo cá nhân hoặc công cụ không chính thức; Zalo Official Account và tin theo mẫu; nhóm chat; chuyển giọng nói thành chữ; gửi tệp kết quả qua Zalo; bot dùng chung cho mọi workspace.

**Phản mục tiêu**

- Nội dung nhạy cảm đi qua Zalo ngoài ý muốn người dùng.
- Một câu trả lời mơ hồ làm đổi trạng thái sai việc.

## 3. Phương án

| Phương án | Được | Mất | Chọn |
| --- | --- | --- | --- |
| A. Zalo Bot Platform, mỗi workspace một bot của mình | Giống kênh Telegram đang có; không cần doanh nghiệp xác thực | Người dùng phải tạo bot; hạn mức của bot do Zalo đặt | **Có** |
| B. Một bot Delegora dùng chung | Không phải tạo bot | Hạn mức người dùng mỗi bot là trần của cả hệ thống | Không; thiết kế cài đặt không cản việc thêm sau |
| C. Zalo Official Account | Chính thức cho doanh nghiệp | Cần gói trả phí và quy tắc tin riêng | Không trong giai đoạn này |

## 4. Nền tảng Zalo (theo tài liệu chính thức, đọc 2026-12-02)

- API: `https://bot-api.zaloplatforms.com/bot<token>/<method>`, `POST`. Có `getMe`, `sendMessage`, `getUpdates`, `setWebhook`.
- `setWebhook` cần HTTPS công khai và `secret_token` 8 đến 256 ký tự; Zalo gửi lại trong header `X-Bot-Api-Secret-Token`.
- `getUpdates` và webhook loại trừ nhau; tài liệu khuyên chỉ dùng `getUpdates` khi phát triển.
- Sự kiện: `message.text.received`, `message.image.received`, `message.sticker.received`, `message.voice.received`, `message.unsupported.received`.
- `sendMessage`: `chat_id`, `text` 1 đến 2000 ký tự. Tài liệu API không mô tả nút bấm kèm phản hồi, nên thiết kế không dùng nút.

Nguồn: [Zalo Platform Document Hub](https://docs.zaloplatforms.com/docs/BOT).

## 5. Thiết kế

### 5.1 Adapter

Gói mới `server/internal/integrations/zalo/`, theo khuôn `telegram/`: đăng ký trong `channel.Registry`, cài `Channel` và `Notifier`, dùng `channel_installation`, `channel_user_binding`, token liên kết và engine hiện có. Khả năng khai báo: `CapText`, `CapAttachment` (nhận ảnh). Token bot được mã hóa bằng khóa `DELEGORA_ZALO_SECRET_KEY`; không có khóa thì tính năng tắt.

- Có URL công khai: webhook `POST /api/zalo/webhook/{installationId}`, so `secret_token` bằng so sánh thời gian không đổi, trả 200 ngay rồi xử lý.
- Không có URL công khai: long polling như Telegram.

### 5.2 Cài đặt ba bước

Trong Cài đặt → Kênh, và một thẻ ở Trang chủ đơn giản:

1. Mở Zalo, tìm "Zalo Bot Manager", tạo bot (hướng dẫn bằng ảnh).
2. Dán mã bot vào ô. Server gọi `getMe`, cài đặt, đặt webhook.
3. Mở bot, nhắn một tin; bot trả liên kết liên kết tài khoản (token một lần, hạn 15 phút như các kênh khác).

Bot gắn với trợ lý Mika.

### 5.3 Thông báo việc

Tính năng trung lập theo kênh, Zalo là nơi dùng đầu tiên.

- Bảng `job_notice_delivery` theo mẫu `brief_delivery`: một dòng cho mỗi (issue, người nhận, mốc), mốc là `needs_you` hoặc `done`. Cùng mốc không gửi hai lần liên tiếp.
- Người nhận: người yêu cầu việc đã liên kết kênh và bật thông báo việc. Mặc định bật khi liên kết.
- Nội dung: tên việc, trạng thái bằng lời thường, tối đa 3 dòng tóm tắt khi `needs_you`, và liên kết mở ứng dụng. Không gửi toàn bộ kết quả, không gửi tệp. Người dùng tắt được phần tóm tắt.
- Gửi lại theo giãn cách 1, 2, 4, 8 phút; lần thứ năm hỏng thì dừng. Gửi hỏng không ảnh hưởng việc.
- Giờ yên lặng của workspace áp dụng như với bản tin.

### 5.4 Trả lời

Mỗi thông báo mang một số ngắn riêng cho người nhận, ví dụ `#3`.

| Tin nhắn | Hành động |
| --- | --- |
| `XONG 3` | Đóng việc #3 |
| `SỬA 3 <nội dung>` | Thêm bình luận yêu cầu sửa vào việc #3 |
| `XONG` hoặc `SỬA …` không có số, chỉ một việc đang chờ | Áp vào việc đó |
| Không có số, nhiều việc đang chờ | Hỏi lại số, không đổi gì |
| Tin khác | Đi vào trò chuyện với trợ lý |

Không phân biệt hoa thường và dấu. Quyền được kiểm như người đó thao tác trên web. Số hết hiệu lực khi việc đóng hoặc sau 7 ngày. Quyết định của công ty (đề xuất, cổng) không trả lời được qua cách này; tin mang liên kết, như các kênh không có nút.

### 5.5 Tin đến khác

Ảnh được tải về và đính vào cuộc trò chuyện như các kênh khác. Tin thoại, sticker và `message.unsupported.received`: trả lời ngắn mời gõ chữ.

### 5.6 Hạn mức

Zalo đặt hạn mức số người dùng và số tin cho mỗi bot (giá trị theo gói của Zalo, xem tại trang của Zalo). Lỗi do hạn mức hoặc người dùng chặn bot được xếp loại vĩnh viễn hay tạm thời như `channel.DeliveryError`; trang kênh hiện lỗi gửi gần nhất. Thông báo việc được ưu tiên hơn tin tiến độ; không gửi tin tiến độ từng bước qua Zalo.

## 6. Dữ liệu cá nhân

Tin đi qua hạ tầng của Zalo. Màn hình cài đặt nói rõ điều đó trước khi kết nối. Chỉ gửi những gì ở 5.3. Gỡ kênh thì ngừng gửi ngay và xóa liên kết theo quy trình hiện có; xóa tài khoản và workspace dọn các bảng mới.

## 7. Cờ

`zalo_channel` mặc định tắt: tắt thì không có route, không có mục cài đặt, không gửi gì.

## 8. Kiểm tra

- Adapter với Bot API giả: cài đặt, webhook đúng và sai secret, polling, chia tin dài, phân loại lỗi, chống trùng tin đến.
- Thông báo: mỗi mốc gửi một lần, giãn cách, giờ yên lặng, người đã rời workspace hoặc gỡ liên kết không nhận.
- Trả lời: mọi dòng của bảng 5.4, số của người khác, số hết hạn, người không có quyền.
- Giao diện: ba bước cài đặt ở 375px.
- Một lần chạy thật với bot thử, do người vận hành cung cấp token.

## 9. Chưa kiểm chứng

- Giới hạn tốc độ gửi và mã lỗi cụ thể của Zalo.
- Hạn mức hiện hành của gói miễn phí.
- Bot gửi được tin sau bao lâu kể từ tin cuối của người dùng (tài liệu đã đọc không nêu cửa sổ thời gian). Nếu có cửa sổ, thông báo ngoài cửa sổ phải xếp hàng chờ và trang kênh nói rõ.
