# Nghiên cứu Fanpage cho Delegora (ngày 1/12/2026)

Báo cáo này phục vụ người viết bài của Delegora. Nó dựa trên `marketing/README.md`, `marketing/PLAN.md` và `marketing/posts-v3.md`. Mọi bài đăng vẫn phải qua quy trình nháp, chủ page duyệt, rồi mới đăng.

## Giới hạn của nghiên cứu (đọc trước)

- **Không đọc được bài đăng thật của các fanpage.** Facebook yêu cầu đăng nhập, nên các lần mở `facebook.com/notion`, `facebook.com/haravan.vn` và bản `mbasic` đều không trả về nội dung. Tôi không đăng nhập và không dùng API Facebook, đúng giới hạn của nhiệm vụ.
- Vì vậy mục (a) không mô tả "bài X đạt bao nhiêu like". Mục này nêu những gì tôi **đã xác minh** trên website chính thức hoặc báo cáo đo lường, và ghi rõ phần nào là suy ra từ nguồn thứ cấp.
- Chưa tìm được nguồn kiểm chứng được cho thói quen đọc của người Việt trên Facebook (độ dài bài, thời gian đọc trên điện thoại) và cho khảo sát về nỗi lo của chủ doanh nghiệp Việt đối với AI agent. Các phần đó là **giả định** và được đánh dấu như vậy.
- Số liệu benchmark bên dưới là trung bình toàn cầu của nhiều ngành, không riêng SaaS B2B hay Việt Nam. Dùng để chọn hướng thử, không dùng để hứa kết quả.

---

## (a) Những gì các fanpage và thương hiệu phần mềm mạnh làm

Cột "Mức xác minh" cho biết tôi đã thấy trực tiếp điều gì.

| # | Ví dụ | Điều làm tốt | Mức xác minh |
| --- | --- | --- | --- |
| 1 | **Base.vn** (SaaS Việt Nam, đối thủ gần nhất về định vị) | Trang chủ nói thẳng một câu: nơi con người, phần mềm và AI agent cùng làm việc trên một ngữ cảnh. Mỗi quy trình ghi rõ đầu vào, đầu ra, quy tắc và số người, số agent phụ trách. Bài học cho fanpage: giải thích bằng ví dụ quy trình cụ thể ("chiết khấu trên 10% chuyển sang người duyệt"), không dùng khẩu hiệu chung. | `verified` cho website. Nội dung fanpage: chưa đọc được. |
| 2 | **Lark (bản tiếng Việt)** | Trang tiếng Việt, dùng con số và tình huống cụ thể ("tự động xử lý 70% thắc mắc của cửa hàng"). Có mục câu chuyện khách hàng riêng. Bài học: câu chuyện khách hàng là một trụ nội dung, nhưng chỉ dùng khi có khách thật và số liệu thật. Delegora hiện chưa có để dùng. | `verified` cho website. Fanpage: chưa đọc được. |
| 3 | **Socialinsider** (công ty phân tích mạng xã hội, tự vận hành cộng đồng Facebook) | Tự mô tả đang chạy một nhóm Facebook riêng để thảo luận, hỏi đáp và thử ý tưởng. Theo bài viết, hoạt động trong nhóm làm bài của Page dễ hiện hơn trên bảng tin của người đó. Bài học: cộng đồng thật, có người trả lời, quan trọng hơn số bài đăng. | `verified` (bài viết của họ, thuật lại kinh nghiệm riêng, không phải thử nghiệm độc lập) |
| 4 | **HubSpot** (hướng dẫn cho doanh nghiệp B2B trên Facebook) | Khuyên: thiết kế đồng bộ với bộ nhận diện, trả lời bình luận bằng tài khoản Page và giọng thân thiện, ghim một bài giới thiệu, xem Page Insights để chọn giờ đăng, thử nhiều định dạng. Bài viết cập nhật 25/9/2024 nên đã cũ. | `verified` (nội dung trang). Các con số trong đó không có nguồn dẫn, xem mục (f). |
| 5 | **Notion** | Chiến lược nội dung dựa vào template do người dùng tạo và chia sẻ, và vòng lặp "người dùng thành người sáng tạo nội dung". Đây là kết luận từ bài của ContentGrip và blog Notion, **không phải** quan sát fanpage. | `unverified` (chỉ đọc đoạn trích tìm kiếm) |
| 6 | **Canva** | Có hướng dẫn thiết kế Facebook Page riêng, nhắc việc đăng nội dung khán giả quan tâm thay vì nội dung hợp tài khoản cá nhân. Chưa mở được trang (lỗi 403). | `unverified` |
| 7 | **Haravan, KiotViet, MISA, Trello, Asana, ClickUp** | Chưa quan sát được. Trang Haravan không tải được. Với các thương hiệu còn lại tôi không có nguồn kiểm chứng nào về nội dung fanpage, nên không đưa nhận xét. | Không có dữ liệu |

**Mẫu hình rút ra, có nguồn đỡ lưng:**

1. Định dạng mang tính hội thoại có kết quả tốt hơn bài kéo người ra ngoài. Dữ liệu 2025 của Socialinsider (25 triệu bài, hơn 130.000 page, đọc qua bài viết của họ): bài trạng thái 0,20%, album 0,18%, Reels 0,18%, ảnh đơn 0,15%, bài có link 0,05%. Trung bình toàn nền tảng là 0,15%. `verified` (bài viết), báo cáo gốc chưa mở trực tiếp.
2. Các page thường đăng nhiều nhất những định dạng kém hiệu quả: ảnh đơn và link, mỗi loại khoảng 10 bài một tháng. Reels và album đăng ít hơn nhưng hiệu quả hơn. `verified`.
3. Trả lời bình luận nhanh làm người khác dễ bình luận hơn. Đây là nhận định của tác giả Socialinsider, không phải thí nghiệm. `verified` (là nhận định).
4. Hai bài của Socialinsider cho số hơi khác nhau (bài này Reels 0,18%, bài kia 0,20%; trạng thái 0,20% so với 0,13%) vì khác cách lấy dữ liệu. Kết luận chung giống nhau: link thấp nhất.

---

## (b) Định dạng đề xuất cho Delegora, xếp theo thứ tự ưu tiên

Nền tảng chung, áp dụng cho mọi định dạng:

- Người xem chỉ thấy vài dòng đầu trước nút "Xem thêm". Meta không công bố điểm cắt. Thông số quảng cáo của Meta gợi ý 50-150 ký tự cho chữ trên feed, theo PostBoost (`verified` ở trang PostBoost; đây không phải khuyến nghị cho bài tự nhiên). Nguồn khác nói điểm cắt trên điện thoại khoảng 125 ký tự, `unverified`. Quy ước đề xuất: **câu mở đầu phải đứng được một mình trong khoảng 120 ký tự.**
- Link tính đủ độ dài trong chữ. Không đặt link ở dòng đầu. Đặt link ở cuối bài.
- Ảnh luôn đi kèm, theo yêu cầu của chủ page.
- Độ dài mẫu dưới đây là **giả định** của tôi (xem phần Giả định). Chưa có dữ liệu Việt Nam nào kiểm chứng.

### 1. Bài mẹo dạng hướng dẫn từng bước, kèm album 3-5 ảnh (ưu tiên cao nhất)

- Lý do: album có tỷ lệ tương tác cao hơn ảnh đơn trong dữ liệu Socialinsider (0,17-0,18% so với 0,15%). Nội dung hữu ích dễ được lưu và chia sẻ. Phù hợp trụ "Tips".
- Hook mẫu: *"Giao việc cho agent mà kết quả lệch ý? 4 dòng này thường thiếu trong yêu cầu."*
- Độ dài mẫu: 180-260 từ (khoảng 1.000-1.500 ký tự). Câu đầu nêu vấn đề, rồi 3-4 bước đánh số, mỗi bước kèm một ví dụ cụ thể, kết bằng một câu hỏi thật.
- Ảnh: album 1080x1350 (4:5), mỗi ảnh một bước. Ảnh đầu là tiêu đề, các ảnh sau là một ví dụ "trước/sau" của một yêu cầu giao việc, ảnh cuối là câu tóm tắt.

### 2. Bài câu hỏi dựa trên tình huống thật, kèm một ảnh (ưu tiên cao)

- Lý do: Socialinsider khuyên dùng bài hỏi vì tốn ít công để trả lời, nhưng phải cụ thể và gần gũi, không giống khảo sát. Phù hợp trụ "Questions and polls".
- Hook mẫu: *"Báo cáo tuần: bạn thà tự làm hay giao cho người khác rồi ngồi soát lại?"*
- Độ dài mẫu: 60-110 từ. Nêu tình huống 2-3 câu, hai hướng lựa chọn rõ ràng, một câu hỏi mở "vì sao".
- Ảnh: một thẻ 1080x1350 hoặc 1080x1080, hai lựa chọn đặt cạnh nhau, ít chữ.
- Lưu ý chính sách: xem mục (e) về "engagement bait". Đừng viết "bình luận chữ cái bạn chọn". Hãy đặt câu hỏi và để người đọc tự trả lời.

### 3. Bài sản phẩm "một tính năng, một tình huống", kèm ảnh chụp màn hình có chú thích (ưu tiên trung bình)

- Lý do: giữ trụ "Product" nhưng kể theo tình huống, không liệt kê tính năng. Bài có link đạt tương tác thấp nhất (0,05%), nên đặt link ở cuối và bài phải có giá trị ngay cả khi không bấm link.
- Hook mẫu: *"Agent làm xong bản nháp, nhưng chỉ bạn mới được bấm gửi. Delegora dừng đúng chỗ đó."* Chỉ dùng khi tính năng thực sự tồn tại như mô tả. Người viết phải đối chiếu với `apps/docs/content/docs`.
- Độ dài mẫu: 150-220 từ. Tình huống, cách Delegora xử lý, một ranh giới rõ ràng ("việc này agent không tự làm").
- Ảnh: ảnh chụp màn hình thật của sản phẩm, cắt gọn 1080x1350, kèm 1-2 mũi tên hoặc khung nhấn. Không dùng ảnh minh họa của tính năng chưa có.

### 4. Bài kể nội bộ: "chúng tôi dùng Delegora để vận hành chính Page này" (ưu tiên trung bình, chỉ khi đúng sự thật)

- Lý do: Socialinsider nói nội dung "đằng sau hậu trường" và các khoảnh khắc đời thường dễ tạo bình luận. Delegora có chất liệu thật: quy trình nháp, duyệt, đăng của `marketing/README.md`.
- Hook mẫu: *"Một bài đăng của Page này đi qua 3 cổng trước khi lên feed. Đây là cả ba."*
- Độ dài mẫu: 120-200 từ. Chỉ mô tả cách làm thực tế: agent soạn nháp, chủ page duyệt, rồi mới đăng. Không thổi phồng.
- Ảnh: sơ đồ ba bước đơn giản, 1080x1350.
- Điều kiện: chỉ mô tả đúng những gì đang chạy.

### 5. Reels hoặc video ngắn quay màn hình (ưu tiên thấp, thử sau)

- Lý do: Reels dẫn đầu ở bảng tần suất của Socialinsider (0,20%). Với một page nhỏ chưa có người làm video, chi phí cao hơn lợi ích trước mắt.
- Hook mẫu: *"30 giây: giao một việc cho agent và xem nó dừng lại ở đâu."*
- Độ dài: video 20-45 giây, chú thích dưới 60 từ, có phụ đề.
- Ảnh: 1080x1920 (9:16). Giữ chữ xa mép trên và dưới.
- Chỉ làm khi ba định dạng đầu đã chạy ổn trong khoảng 4 tuần.

### Không ưu tiên

- Bài chỉ có link kèm ảnh bìa: tương tác thấp nhất (0,05%).
- Cuộc thi tặng quà kiểu "bình luận và chia sẻ để nhận quà": Socialinsider nhắc tới như một cách kéo tương tác, nhưng nó gần với engagement bait (mục (e)) và cần ngân sách quà tặng. Không làm khi chưa có chủ page duyệt riêng.
- Facebook Live: HubSpot và Socialinsider nhắc tới, nhưng cần người dẫn và khán giả sẵn có. Chưa phù hợp giai đoạn này.

---

## (c) Lịch nội dung tuần cho 3 bài mỗi tuần

PLAN.md đã chọn Thứ Ba, Thứ Năm, Thứ Bảy làm ví dụ. Tôi giữ nguyên.

| Ngày | Trụ | Định dạng | Mục tiêu |
| --- | --- | --- | --- |
| Thứ Ba | Tips | Album 3-5 ảnh hướng dẫn (định dạng 1) | Được lưu và chia sẻ |
| Thứ Năm | Questions and polls | Câu hỏi tình huống kèm một ảnh (định dạng 2) | Bình luận thật |
| Thứ Bảy | Product | Một tính năng, một tình huống, ảnh chụp màn hình (định dạng 3) hoặc bài kể nội bộ (định dạng 4) | Hiểu sản phẩm |

Quy tắc xoay vòng, đề xuất:

- Bốn tuần một chu kỳ. Thứ Bảy luân phiên: tuần 1 và 3 là sản phẩm, tuần 2 là bài kể nội bộ, tuần 4 là bài tổng kết các câu trả lời đã nhận được trong tháng (chỉ trích đúng những gì khách đã bình luận, có xin phép nếu nêu tên).
- Một bài Tips nên mở rộng ý từ bài Tips trước, tạo thành chuỗi. Điều này giúp người đọc quay lại.
- Bài hỏi Thứ Năm nên liên hệ với chủ đề của bài Tips Thứ Ba để người đọc có chất liệu trả lời.
- Sau mỗi tuần, chạy `node marketing/meta.mjs posts 10` (lệnh chỉ đọc) và so sánh bình luận, chia sẻ, lượt thích. Theo Socialinsider, nên so sánh với lịch sử của chính page thay vì mức trung bình ngành.
- Về tần suất: HubSpot khuyên 4-6 bài một tuần cho B2B (`verified` là nội dung trang, nhưng không dẫn nguồn). PLAN.md chọn 3 bài. Giữ 3 bài dài hơn, kỹ hơn, vì chủ page đã nhận xét bài cũ quá ngắn. Nên đổi khi có dữ liệu.
- Thời điểm: HubSpot nêu khung 6-9 giờ tối và 12-3 giờ chiều cho nhiều ngành (`verified` là nội dung trang; HubSpot không dẫn nguồn cho con số này). Dùng Page Insights của chính page để quyết định, đừng cố định.

---

## (d) Hook và lời kêu gọi hành động phù hợp vị thế của Delegora

Vị thế: nền tảng nơi người và agent làm việc như một đội, agent dừng ở điểm cần con người quyết định. Chính các bài đã đăng cũng nhấn mạnh điều này.

### Loại hook nên dùng

1. **Một lỗi có thật trong công việc hằng ngày.** Ví dụ: *"Yêu cầu 'sửa báo cáo' có ba cách hiểu. Agent chọn một, bạn mong một khác."*
2. **Một ranh giới cụ thể.** Ví dụ: *"Có ba việc agent không nên tự làm. Việc thứ hai hay bị bỏ sót."* (Chỉ dùng nếu bài sau đó giải thích đúng ba việc.)
3. **Câu hỏi chọn giữa hai phương án thật.** Ví dụ: *"Giao việc lặp lại trước hay việc quan trọng trước?"*
4. **Con số đếm được từ chính cách làm của Delegora.** Ví dụ: *"Bài đăng này đi qua 3 bước duyệt."* Chỉ dùng con số có thể chứng minh được.

### Hook nên tránh

- Hứa hẹn tuyệt đối: "tiết kiệm 70% thời gian", "thay thế cả phòng ban". Không có số liệu thật thì không dùng. Các con số "10x", "70%" trên trang Lark là của Lark, không phải bằng chứng cho Delegora.
- Hook gây sợ hãi về việc mất việc làm. Không phù hợp với thông điệp "người vẫn quyết định".
- Câu mở đầu bằng "Bạn có biết...?" lặp đi lặp lại.

### Lời kêu gọi hành động

| Mục đích | Mẫu | Ghi chú |
| --- | --- | --- |
| Bình luận | *"Bạn đang xử lý việc này thế nào? Kể giúp chúng tôi một cách làm."* | Hỏi kinh nghiệm thật, không yêu cầu bình luận theo chữ cái, không "tag bạn bè". |
| Lưu bài | *"Lưu lại để dùng khi giao việc tuần sau."* | Xem lại với Meta: đây là lời mời hợp lý nhưng không nên lặp ở mọi bài. |
| Dùng thử | *"Muốn xem cách này chạy trong Delegora: delegora.io.vn"* | Đặt cuối bài, một lần, không lặp. |
| Phản hồi riêng | *"Nhắn Page nếu muốn xem ví dụ đầy đủ."* | Chỉ khi có người thật trả lời tin nhắn. Không nhắn tin chủ động cho người lạ. |

Nhận xét về các bài đã đăng, dựa trên `posts-v3.md`:

- Bài 3 kết bằng "Bình luận chữ cái bạn chọn". Meta định nghĩa "engagement bait" là bài yêu cầu rõ ràng việc bình luận, chia sẻ, thả cảm xúc, gắn thẻ ngoài mục đích hợp lệ (`unverified`: nguồn Meta, nội dung trang không đọc được trong lượt này; cần kiểm lại trước khi trích nguyên văn). Mẫu bình luận theo chữ cái nằm gần ranh giới đó. Nên bỏ cụm này ở các bài sau.
- Cả ba bài đều có link ngay trong thân bài. Với bài có ảnh, link vẫn là chữ thường. Hãy thử đặt ở cuối và theo dõi.

---

## (e) Rủi ro và giới hạn bắt buộc

| Rủi ro | Giới hạn |
| --- | --- |
| Tương tác giả | Không mua, không nhờ người quen thả cảm xúc hàng loạt, không dùng tài khoản phụ để bình luận, không "pod". Meta nêu rõ tương tác thật là điều thuật toán thưởng. |
| "Engagement bait" | Meta giảm phân phối các bài yêu cầu rõ ràng bình luận, chia sẻ, thả cảm xúc, gắn thẻ, bình chọn (`unverified`, cùng lý do nguồn 3). Đặt câu hỏi thật là được. Viết "like và share nếu đồng ý" thì không. |
| Tự động đăng vào nhóm | Cấm. PLAN.md ghi API nhóm đã bị Meta gỡ năm 2024. Nguồn của PLAN.md là nguồn thứ cấp và chưa được kiểm chứng lại trong lượt nghiên cứu này. Chủ page tự đăng vào nhóm bằng tài khoản của mình, người viết chỉ soạn bản nháp. |
| Tin nhắn hàng loạt | Cấm. Chỉ trả lời tin nhắn và bình luận do người dùng chủ động gửi. |
| Tuyên bố kết quả không có thật | Không dùng "khách hàng đã tiết kiệm X%", "hàng nghìn doanh nghiệp tin dùng", "đã giúp N công ty" khi không có dữ liệu nội bộ chứng minh. Trang Base.vn nêu "12.000+ doanh nghiệp" và Lark nêu "hơn 2.000 nhà lãnh đạo": đó là con số của họ, không được dùng làm chuẩn so sánh. |
| Khách hàng và câu chuyện giả | Không bịa tên khách, trích dẫn hay ảnh người dùng. Chưa có khách thì không có bài "câu chuyện khách hàng". |
| Tính năng không tồn tại | Mỗi bài sản phẩm cần tên tính năng, đường dẫn tài liệu trong `apps/docs/content/docs` và người viết xác nhận trước khi nộp nháp. Không nhắc tính năng sắp ra mắt. |
| So sánh đối thủ | Không nêu tên hay công kích Base, Lark, Notion, Asana, ClickUp. So sánh chỉ khi có số liệu công khai kiểm chứng được và đã được chủ page duyệt. |
| Dữ liệu cá nhân và nội bộ | Không đưa tên người dùng, workspace, ID, số liệu sản xuất, ảnh chụp có thông tin thật. Ảnh chụp màn hình chỉ dùng dữ liệu mẫu. Theo `AGENTS.md`, kho mã này công khai, nên không ghi chi tiết kinh doanh nội bộ. |
| Ảnh có chữ sai hoặc khó đọc | Người duyệt phải đọc từng ảnh trước khi đăng. Lỗi chính tả tiếng Việt trong ảnh khó sửa sau khi đăng. |
| Dùng nguồn yếu | Số liệu từ nguồn không rõ phải ghi `unverified` trong bài nháp nội bộ, không dùng làm thông điệp công khai. |
| Về AI agent và dữ liệu | Không hứa "an toàn tuyệt đối" hay "không bao giờ sai". Luật Bảo vệ dữ liệu cá nhân 91/2025/QH15 có hiệu lực từ 1/1/2026 (theo một tài liệu thứ cấp, `unverified`), nên mọi lời hứa về dữ liệu phải được người có chuyên môn pháp lý xem lại. |
| Hoạt động chưa được duyệt | Không chạy `publish` hay `approve` khi chưa có "đồng ý" rõ ràng của chủ page trong cuộc trò chuyện. |

---

## (f) Danh sách nguồn

Nhãn `verified` nghĩa là tôi đã mở trang và đọc được phần nội dung nêu bên cạnh. Với trang `verified`, tôi chỉ xác nhận những gì ghi ở cột "Dùng cho". Nhãn `unverified` nghĩa là chỉ thấy đoạn trích tìm kiếm hoặc nguồn thứ cấp.

### Đã xác minh (mở và đọc)

| # | Nguồn | Dùng cho | Nhãn |
| --- | --- | --- | --- |
| 1 | [How to Increase Facebook Engagement: 18 Strategies (Socialinsider)](https://www.socialinsider.io/blog/how-to-increase-engagement-on-facebook/) | Benchmark theo định dạng, bài hỏi, trả lời bình luận, nhóm cộng đồng. Số liệu thuật lại báo cáo 2026 của họ, tác giả chưa nêu phương pháp đầy đủ ở trang này | `verified` |
| 2 | [Social Media Posting Frequency vs Engagement (Socialinsider)](https://www.socialinsider.io/blog/social-media-posting-frequency/) | Tần suất và tương tác theo định dạng trên Facebook | `verified` |
| 3 | [Engagement bait (Meta Transparency Center)](https://transparency.meta.com/en-gb/features/approach-to-ranking/content-distribution-guidelines/engagement-bait) | Định nghĩa "engagement bait" | `unverified` (trang Meta không hiển thị nội dung khi tôi mở lại) |
| 4 | [Facebook Post Size 2026 (PostBoost)](https://postboost.co/learn/facebook-post-size) | Kích thước ảnh. Trang này trích thông số của Meta, không phải trang của Meta. Meta không có trang nêu cỡ ảnh bài đăng tự nhiên, chỉ có thông số cho quảng cáo | `verified` (nguồn thứ cấp) |
| 5 | [Facebook Post Character Limit 2026 (PostBoost)](https://postboost.co/learn/facebook-post-character-limit) | Điểm cắt "Xem thêm" chưa được Meta công bố; thông số quảng cáo gợi ý 50-150 ký tự | `verified` (nguồn thứ cấp) |
| 6 | [Digital 2026: Vietnam (DataReportal)](https://datareportal.com/reports/digital-2026-vietnam) | Facebook có 79,0 triệu người dùng theo số liệu quảng cáo của Meta cuối 2025 (không phải người dùng hoạt động), Zalo 78,3 triệu người dùng hằng tháng | `verified` |
| 7 | [How to Design an Engaging Facebook Business Page (HubSpot)](https://blog.hubspot.com/marketing/how-to-create-facebook-business-page-ht) | Lời khuyên B2B: giờ đăng, định dạng, trả lời bình luận. Cập nhật 25/9/2024, nhiều số liệu không dẫn nguồn | `verified` (nội dung trang, không phải số liệu) |
| 8 | [Technology adoption high amongst Vietnamese businesses (CPA Australia)](https://www.cpaaustralia.com.au/about-cpa-australia/media/media-releases/technology-adoption-high-amongst-vietnamese-businesses) | Rào cản: thiếu nhân lực công nghệ, chi phí và hiệu quả đầu tư với doanh nghiệp nhỏ. Mức độ coi trọng bảo mật và quyền riêng tư dữ liệu tài chính. Dữ liệu khảo sát năm 2024 | `verified` |
| 9 | [Base.vn (trang chủ)](https://base.vn) | Định vị "người, phần mềm và AI agent cùng làm việc" của một SaaS Việt Nam | `verified` (website, không phải fanpage) |
| 10 | [Lark Suite (bản tiếng Việt)](https://www.larksuite.com/vi_vn) | Cách trình bày số liệu và câu chuyện khách hàng | `verified` (website, không phải fanpage) |

### Chưa xác minh

| # | Nguồn | Điều nó nói | Vì sao chưa xác minh |
| --- | --- | --- | --- |
| 11 | [How to increase Facebook engagement (Hootsuite)](https://blog.hootsuite.com/facebook-engagement/) | Các loại tương tác và tín hiệu thuật toán | Lỗi 403, chỉ có đoạn trích |
| 12 | [20 design hacks for your Facebook Page (Canva)](https://www.canva.com/learn/facebook-page-design/) | Hướng dẫn thiết kế page | Lỗi 403, chỉ có đoạn trích |
| 13 | [Vietnam's AI Adoption Jumps to 26% (TechRepublic)](https://www.techrepublic.com/article/news-ai-adoption-2026-apac-vietnam/) | 26% doanh nghiệp Việt dùng AI, 61% trong số đó còn ở giai đoạn thử nghiệm (nghiên cứu do AWS đặt hàng) | Lỗi 403, chỉ có đoạn trích. Không dùng làm số liệu công khai |
| 14 | [Fighting Engagement Bait on Facebook (Meta, 2017)](https://about.fb.com/news/2017/12/news-feed-fyi-fighting-engagement-bait-on-facebook/) | Thông báo gốc về việc giảm phân phối | Chỉ có đoạn trích. Định nghĩa hiện hành đã xác minh ở nguồn số 3 |
| 15 | [How Notion, Figma, and Canva built the PLG-influencer flywheel (ContentGrip)](https://www.contentgrip.com/plg-influencer-flywheel/) | Vòng lặp người dùng thành người tạo nội dung | Chỉ có đoạn trích |
| 16 | [Facebook Character Counter (WordCharacterCounter)](https://wordcharactercounter.com/tools/facebook-character-counter/) | Điểm cắt "Xem thêm" khoảng 477 ký tự trên máy tính, khoảng 125 trên điện thoại | Chỉ có đoạn trích, Meta không công bố |
| 17 | [The AI Revolution in Southeast Asia (AInvest)](https://www.ainvest.com/news/ai-revolution-southeast-asia-time-invest-enabling-platforms-2506/) | 60% doanh nghiệp nhỏ Việt Nam từng bị tấn công mạng trong 2024, trích CPA Australia | Chỉ có đoạn trích, nguồn tổng hợp. Chưa thấy con số này trên trang CPA đã mở |
| 18 | Trang Facebook của Notion, Haravan | Nội dung và tần suất đăng | Yêu cầu đăng nhập, không đọc được |
| 19 | [Meta removes Facebook Groups API (Techpoint)](https://techpoint.africa/2024/02/06/meta-facebook-disrupts-scheduling) và [Graph API v19 thread](https://developers.facebook.com/community/threads/2076398286093257/) | Nguồn trong PLAN.md cho hạn chế đăng nhóm | Lấy từ PLAN.md, tôi không mở lại |
| 20 | Tài liệu pháp luật về dữ liệu cá nhân (edgecraft.digital, PDF) | Luật 91/2025/QH15 hiệu lực 1/1/2026 | Chỉ có đoạn trích, tài liệu tự nói không phải tư vấn pháp lý |

**Tổng kết:** 9 nguồn đã mở và xác minh nội dung nêu, 11 nguồn chưa xác minh (nguồn 3 đã hạ xuống vì trang Meta không đọc được trong lượt kiểm tra này).

---

## Hướng dẫn hình ảnh theo định dạng

Chỉ có kích thước đã được nguồn thứ cấp xác minh (PostBoost, trích thông số Meta). Quy tắc thiết kế còn lại là đề xuất.

| Định dạng | Kích thước | Ghi chú |
| --- | --- | --- |
| Ảnh hoặc album trên feed (khuyến nghị) | 1080x1350 (4:5) | Con số 1440x1800 cho quảng cáo là `unverified`. Feed tự nhiên dùng chung bảng tin nên dùng cùng tỷ lệ. Công cụ PostBoost cho phép tối đa 10 ảnh mỗi bài, giới hạn của Facebook không được trang này nêu. `verified` (qua PostBoost) |
| Ảnh vuông | 1080x1080 | Phương án an toàn, hiển thị ít diện tích hơn |
| Ảnh xem trước của link | 1200x630 (1,91:1), tối thiểu 600x315 | Đặt qua thẻ Open Graph trên trang web, không đính kèm trong bài. `verified` (qua PostBoost) |
| Story, Reel | 1080x1920 (9:16) | Chừa khoảng 14% phía trên, 35% phía dưới và 6% hai bên cho chữ, theo một nguồn thứ cấp (`unverified`) |
| Ảnh bìa page | 851x315 (`unverified`) | Giữ chữ ở giữa vì điện thoại và máy tính cắt khác nhau |

Lưu ý khi xuất ảnh: Chưa xác minh: có nguồn nêu PNG có chữ nên dưới 1 MB, nếu lớn hơn có thể bị vỡ hình. Nên xuất JPEG hoặc PNG nhẹ.

Quy tắc thiết kế (đều là **giả định**, không có nguồn đo lường):

- Chữ trên ảnh: tối đa khoảng 25-30 từ tiếng Việt, một ý mỗi ảnh. Cỡ chữ đủ đọc khi ảnh thu nhỏ bằng ngón tay cái.
- Nhất quán thương hiệu: một bảng màu, một font, logo đặt cùng một vị trí, một kiểu viền hoặc nền. Dùng màu và token trong `packages/ui/styles/` làm tham chiếu để ảnh khớp với sản phẩm.
- Với page không có ngân sách: dùng ảnh chụp màn hình thật của sản phẩm (dữ liệu mẫu), thẻ chữ đơn giản và sơ đồ. Không dùng ảnh stock gợi ý người thật là khách hàng. Dấu hiệu "trông thật" hơn "trông bóng bẩy" là điều HubSpot và các hướng dẫn cho doanh nghiệp nhỏ nhắc tới, nhưng không có số liệu đo.
- Tiếng Việt có dấu: kiểm tra từng ảnh sau khi xuất, đặc biệt các dấu ở chữ in hoa.
- Mỗi ảnh cần chữ thay thế (alt text) nếu công cụ đăng hỗ trợ.

---

## Giả định

Mọi lựa chọn dưới đây là của tôi, không phải kết luận từ nguồn đã xác minh.

1. **[Giả định]** Chỉ dùng thông tin công khai và không đăng nhập Facebook, vì nhiệm vụ cấm thao tác trên Facebook. Hệ quả: không quan sát được bài đăng thật của các fanpage.
2. **[Giả định]** Số liệu Socialinsider đủ tin để chọn hướng thử, dù là trung bình nhiều ngành và chủ yếu tính cho page lớn hơn Delegora hiện nay. Tôi coi nó là giả thuyết cần kiểm bằng dữ liệu của chính page.
3. **[Giả định]** Độ dài mẫu: bài mẹo 180-260 từ, bài hỏi 60-110 từ, bài sản phẩm 150-220 từ, bài kể nội bộ 120-200 từ. Chọn dựa trên nhận xét của chủ page rằng bài trước quá ngắn và trên quy tắc câu mở đầu đứng một mình. Không có dữ liệu về thói quen đọc của người Việt.
4. **[Giả định]** Giới hạn 120 ký tự cho câu mở đầu, lấy trong khoảng 50-150 ký tự của Meta cho quảng cáo feed và con số 125 ký tự trên điện thoại từ nguồn chưa xác minh.
5. **[Giả định]** Người đọc là chủ doanh nghiệp nhỏ và trưởng nhóm đọc trên điện thoại, nên cần chia đoạn ngắn và câu đơn giản. Tôi không có số liệu Việt Nam về thời gian đọc.
6. **[Giả định]** Các phản đối thường gặp của chủ doanh nghiệp nhỏ Việt Nam khi giao việc cho AI agent là: sợ sai mà không ai chịu trách nhiệm, sợ lộ dữ liệu khách hàng, sợ tốn công hướng dẫn mà không có kết quả, thiếu nhân lực kỹ thuật, và lo chi phí. Chỉ hai ý (thiếu nhân lực công nghệ, chi phí và hiệu quả đầu tư với doanh nghiệp nhỏ, và mức coi trọng bảo mật dữ liệu) có nguồn đỡ ở mức khảo sát CPA Australia 2024. Các ý còn lại là suy luận của tôi. Nên kiểm bằng chính bình luận thật dưới các bài hỏi.
7. **[Giả định]** Lịch Thứ Ba, Thứ Năm, Thứ Bảy giữ theo ví dụ trong PLAN.md. Giờ đăng chưa chọn, để người viết xem Page Insights.
8. **[Giả định]** Giữ 3 bài mỗi tuần theo PLAN.md thay vì 4-6 bài như HubSpot khuyên, ưu tiên chất lượng.
9. **[Giả định]** Xếp album hướng dẫn lên đầu danh sách vì dữ liệu album tốt hơn ảnh đơn và nội dung hữu ích dễ lưu. Trên thực tế album trong dữ liệu Socialinsider chủ yếu của các page thương hiệu, chưa chắc áp dụng cho Delegora.
10. **[Giả định]** Chữ trên ảnh tối đa 25-30 từ và các quy tắc nhất quán thương hiệu là thực hành tốt tôi tự đề xuất. Không tìm thấy nguồn đo lường giới hạn chữ trên ảnh.
11. **[Giả định]** Tính năng bình chọn (poll) của Facebook Page: tôi chưa kiểm chứng tính năng có sẵn cho Page hay không, nên đề xuất bài câu hỏi bằng chữ thay vì poll.
12. **[Giả định]** Coi các câu như "bình luận chữ cái bạn chọn" là rủi ro engagement bait, dù Meta chưa phân loại cụ thể mẫu này. Đây là cách đọc thận trọng của tôi về định nghĩa của Meta.
13. **[Giả định]** Link đặt cuối bài. Chưa kiểm chứng việc đặt link trong bình luận đầu tiên có lợi hơn hay không, nên không đề xuất.
14. **[Giả định]** Không nêu tên đối thủ trong bài đăng công khai, kể cả Base.vn dù cùng định vị người và agent làm việc cùng nhau.
15. **[Giả định]** Chu kỳ bốn tuần, bài tổng kết bình luận ở tuần 4, và việc luân phiên bài sản phẩm với bài kể nội bộ là đề xuất của tôi, không có nguồn.
16. **[Giả định]** Reels để sau cùng vì thiếu người làm video, dù dữ liệu cho thấy định dạng này tốt.
17. **[Giả định]** Các câu hook mẫu chỉ để minh họa kiểu mở bài. Người viết phải kiểm tra từng câu với sản phẩm thật trước khi dùng. Ví dụ, câu "chỉ bạn mới được bấm gửi" chỉ đúng nếu Delegora thực sự có bước đó.
18. **[Giả định]** Không có ngôn ngữ nào ngoài tiếng Việt cho bài đăng. Tên nguồn và đường dẫn giữ nguyên ngôn ngữ gốc.
