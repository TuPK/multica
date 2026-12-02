# Bài Fanpage Delegora, phiên bản 5

Ngày soạn: 1/12/2026
Trạng thái: **Đã đăng** (2/12/2026: Thứ Ba 08:02, Thứ Năm 08:05, Thứ Bảy 08:06, theo Thư viện nội dung của Trang)

Ảnh nằm trong `marketing/assets/`, tạo bằng `node marketing/assets/render-v5.mjs` (chạy từ thư mục gốc kho mã). Font: Noto Sans.

---

## Bài 1: Thứ Ba, Tips

**Lịch:** Thứ Ba, trụ Tips. Album 5 ảnh.

**Đối tượng:** Trưởng nhóm và chủ doanh nghiệp đã giao việc cho AI. Lý do: trang chủ nói người dùng "không phải ngồi nhắc việc", và tài liệu cho biết khi tạo việc bằng agent, agent chép lại yêu cầu "đúng như bạn viết", không tự thêm yêu cầu hay tiêu chí nghiệm thu. Chất lượng đầu ra phụ thuộc vào cách viết yêu cầu.

**Hook (đứng một mình trước "Xem thêm"):**
Giao việc cho agent mà kết quả lệch ý? Thường là yêu cầu thiếu một trong 5 dòng dưới đây.

**Body:**

Khi bạn tạo việc bằng agent trong Delegora, agent chép lại yêu cầu đúng như bạn viết. Nó không tự thêm yêu cầu hay tiêu chí nghiệm thu mà bạn chưa đưa ra. Vì vậy chất lượng kết quả bắt đầu từ chất lượng yêu cầu. Năm dòng dưới đây dùng được cả khi bạn giao cho người.

Lấy ví dụ một cửa hàng online cần báo cáo doanh thu tuần.

Bản yêu cầu thiếu: "Làm báo cáo doanh thu tuần."

Bản đủ ý, đi qua từng dòng:

1. Kết quả, không phải hành động. "Làm báo cáo" là hành động. Kết quả là: báo cáo 1 trang, doanh thu theo 3 kênh bán hàng, so với tuần trước, 3 món bán chạy nhất. Số nào không khớp với file đơn hàng thì đánh dấu, không tự sửa.

2. Hạn chót có chỗ để sửa. Bạn cần xem báo cáo lúc 9:00 Thứ Hai? Đặt hạn cho bản đầu là 15:00 Thứ Sáu. Bản đầu hiếm khi là bản cuối, nên cần một vòng chỉnh.

3. Một người nhận việc. Trong Delegora, mỗi việc có một người phụ trách: thành viên, agent hoặc đội. Giao cho "cả nhóm" thì không ai nhận. Ghi thêm ai là người duyệt.

4. Điểm kiểm tra. Tách việc thành hai giai đoạn: bảng số liệu thô trước, báo cáo sau. Việc giai đoạn 2 để ở Backlog. Agent chỉ bắt đầu khi bạn chuyển việc ra khỏi Backlog, tức là sau khi bạn xem xong số liệu.

5. Ranh giới quyết định. Ghi trong mô tả: agent được tự chọn cách trình bày; không tự đổi cách tính doanh thu; thiếu số liệu thì ghi rõ chỗ thiếu và hỏi lại. Đây là hướng dẫn cho người nhận, không phải khóa cứng. Agent đọc mô tả và phần thảo luận của việc, nên điều bạn muốn nó tuân theo cần nằm ở đó.

Bạn đã từng giao một việc mà kết quả khác hẳn ý mình chưa? Dòng nào bị thiếu?

**CTA:** Câu hỏi về trải nghiệm của chính người đọc (dòng cuối).

**Hashtags:** #Delegora #GiaoViệc #AIAgent

**Ảnh (album, 1080x1350):**

1. `v5-tue-tips-1.png`: "MẸO GIAO VIỆC · 1/5". "Giao việc cho agent mà kết quả lệch ý?" "5 dòng thường bị thiếu trong một yêu cầu giao việc." "Vuốt để xem →". Alt: Ảnh bìa nền đen, tiêu đề "Giao việc cho agent mà kết quả lệch ý?", dòng phụ về 5 dòng thường bị thiếu.
2. `v5-tue-tips-2.png`: "1 Nói kết quả, không nói hành động". TRƯỚC: "Làm báo cáo doanh thu tuần." SAU: "Báo cáo 1 trang: doanh thu theo 3 kênh, so với tuần trước, 3 món bán chạy nhất. Số nào lệch thì đánh dấu." Alt: So sánh yêu cầu giao việc trước và sau khi viết rõ kết quả.
3. `v5-tue-tips-3.png`: "2 Hạn chót có chỗ sửa: Cần xem lúc Thứ Hai 9:00? Đặt hạn bản đầu: Thứ Sáu 15:00." "3 Một người nhận việc: Không giao cho “cả nhóm”. Ghi người làm và người duyệt." Alt: Hai mẹo về hạn chót và người nhận việc.
4. `v5-tue-tips-4.png`: "4 Điểm kiểm tra: Giai đoạn 1: số liệu thô. Giai đoạn 2: báo cáo, để ở Backlog đến khi bạn xem xong." "5 Ranh giới quyết định: Ghi rõ việc agent tự quyết và việc phải hỏi lại bạn." Alt: Hai mẹo về điểm kiểm tra và ranh giới quyết định.
5. `v5-tue-tips-5.png`: "Một yêu cầu đủ 5 dòng": Kết quả: báo cáo 1 trang, số lệch có đánh dấu. Hạn: Thứ Sáu 15:00, sửa trong hôm đó. Người làm: một agent, người duyệt: bạn. Kiểm tra: bảng số thô trước, báo cáo sau. Ranh giới: không tự đổi cách tính doanh thu. Alt: Bảng tóm tắt một yêu cầu giao việc hoàn chỉnh với năm dòng.

---

## Bài 2: Thứ Năm, Questions and polls

**Lịch:** Thứ Năm, trụ Questions and polls. 1 ảnh.

**Đối tượng:** Chủ doanh nghiệp nhỏ và trưởng nhóm đang cân nhắc giao việc nào cho agent trước. Lý do: trang chủ và phần hỏi đáp nói đội AI soạn bản nháp, còn bước đưa ra bên ngoài do người quyết. Hai việc trong bài khác nhau đúng ở điểm đó: một việc kiểm được bằng số, một việc đi ra ngoài mang tên bạn.

**Hook:**
Cuối tháng, bạn chỉ giao được một việc cho agent. Đối chiếu hóa đơn hay soạn trả lời khách?

**Body:**

Cuối tháng bạn có hai việc đang chờ, và chỉ có thời gian để giao một việc cho agent trước.

Hướng 1: đối chiếu hóa đơn với bảng kê. Việc lặp lại, mỗi dòng đều có số để kiểm. Agent làm xong, bạn chỉ cần soát những dòng bị đánh dấu lệch. Nhược điểm: một dòng sai sót lọt qua vẫn tốn tiền.

Hướng 2: soạn trả lời cho khách đang hỏi giá. Việc nhanh, và bạn không muốn khách chờ. Agent soạn nháp, bạn đọc rồi mới gửi. Nhược điểm: đây là chữ đi ra ngoài mang tên bạn, nên bạn vẫn phải đọc từng câu.

Một bên dễ kiểm nhưng ít ai thấy. Một bên ai cũng thấy nhưng khó kiểm hơn.

Bạn sẽ giao việc nào trước, và điều gì làm bạn chọn như vậy: sợ sai, tiếc thời gian hay chuyện khác? Kể giúp chúng tôi bằng lời của bạn, không cần chọn theo ký hiệu nào.

**CTA:** Câu hỏi mở về lý do chọn (dòng cuối). Không có link.

**Hashtags:** #Delegora #AIAgent

**Ảnh:** `v5-thu-question-1.png`
Chữ trên ảnh: "CÂU HỎI TUẦN NÀY". "Cuối tháng, bạn giao việc nào cho agent trước?" HƯỚNG 1: "Đối chiếu hóa đơn với bảng kê. Lặp lại, có số để kiểm." HƯỚNG 2: "Soạn trả lời khách hỏi giá. Nhanh, nhưng chữ đi ra ngoài."
Alt: Thẻ câu hỏi nền đen với hai hướng lựa chọn: đối chiếu hóa đơn với bảng kê, hoặc soạn trả lời khách hỏi giá.

---

## Bài 3: Thứ Bảy, Product

**Lịch:** Thứ Bảy, trụ Product. 2 ảnh (sơ đồ có nhãn, không dùng ảnh chụp màn hình).

**Đối tượng:** Chủ doanh nghiệp nhỏ muốn xem bước duyệt hoạt động thế nào. Lý do: thông điệp chính của trang chủ là "người ký tên cuối cùng là bạn", và tài liệu mô tả rõ hàng chờ Quyết định mà agent không thể tự duyệt.

**Hook:**
Đội agent soạn xong đề xuất, nhưng không tự bấm duyệt được: máy chủ từ chối mọi quyết định đến từ agent.

**Body:**

Tình huống minh họa (giả định, không phải khách hàng thật): một cửa hàng nhỏ muốn thử giao hàng khung giờ tối trong hai tuần.

Trong Delegora, một đội agent (squad) không tự bắt tay làm những việc cần bạn quyết. Nó nộp một đề xuất. Với loại đề xuất "quyết định", đội phải điền đủ sáu mục: tóm tắt, ít nhất một liên kết dẫn chứng, khuyến nghị, các phương án đã cân nhắc, chi phí và rủi ro, và điều đội đề nghị bạn duyệt. Thiếu mục nào, đề xuất không nộp được.

Ví dụ: đội nghiên cứu nộp đề xuất "Thử giao hàng khung giờ tối trong hai tuần". Phương án đã cân nhắc: giữ nguyên, hoặc thử hai tuần. Đề nghị: duyệt thử hai tuần.

Đề xuất chờ ở mục **Quyết định** trong màn hình công ty, và hiện trong bản tin buổi sáng của Thư ký (mặc định 8:00 hằng ngày). Chưa duyệt thì chưa có việc nào bắt đầu. Bạn có bốn lựa chọn:

- **Duyệt**, có thể kèm ghi chú. Nếu đề xuất nêu đội nhận bàn giao, hệ thống tạo một dự án kèm việc khởi động cho đội đó.
- **Từ chối**, kèm ghi chú. Ghi chú được đăng thành bình luận gắn tên trưởng đội, để đội sửa và nộp lại.
- **Yêu cầu chỉnh sửa**. Đề xuất quay về đội.
- **Quyết định sau**. Đề xuất ẩn đến ngày bạn chọn.

Agent dừng ở đâu: Thư ký cũng là agent và cũng không duyệt thay bạn. Mỗi đội chỉ được có 3 đề xuất chờ cùng lúc, nên hàng chờ không bị dồn ngập.

Giới hạn cần nói thẳng: các mức tự chủ chỉ giới hạn việc nền tảng làm, không giới hạn những gì agent làm bên trong một lần chạy. Nếu agent có thông tin đăng nhập vào dịch vụ bên ngoài, nó có thể dùng. Hãy cấp quyền hẹp. Delegora cũng chạy bằng tài khoản công cụ AI bạn tự có, và mục công ty chỉ có trên web và máy tính, chưa có trên điện thoại.

Muốn xem bước này chạy thử: https://delegora.io.vn

**CTA:** "Muốn xem bước này chạy thử" kèm link, một lần, ở cuối bài.

**Hashtags:** #Delegora #AIAgent

**Ảnh:**

1. `v5-sat-product-1.png`: "SẢN PHẨM · 1/2". "Agent đề xuất. Bạn quyết định." BƯỚC 1: "Đội agent soạn đề xuất". BƯỚC 2: "Đề xuất chờ ở mục Quyết định". BƯỚC 3 · BẠN: "Duyệt, Từ chối, Yêu cầu chỉnh sửa, Quyết định sau". Nhãn "Sơ đồ minh họa". Alt: Sơ đồ ba bước: đội agent soạn đề xuất, đề xuất chờ ở mục Quyết định, người dùng duyệt, từ chối, yêu cầu chỉnh sửa hoặc quyết định sau.
2. `v5-sat-product-2.png`: "SẢN PHẨM · 2/2". "Ai làm gì". AGENT LÀM: "Tìm dẫn chứng, so các phương án, nêu chi phí và rủi ro, rồi đề nghị. Agent không bấm duyệt được." BẠN QUYẾT ĐỊNH: "Duyệt, từ chối, xin sửa hoặc để sau. Chưa duyệt thì việc chưa bắt đầu." Nhãn "Sơ đồ minh họa". Alt: Sơ đồ phân vai: agent chuẩn bị đề xuất, người dùng quyết định.

---

## Kiểm tra tính năng (không đăng)

| Điều khẳng định trong bài | Nguồn xác nhận |
| --- | --- |
| Tạo việc bằng agent: agent chép lại yêu cầu, không thêm yêu cầu hay tiêu chí nghiệm thu bạn chưa đưa | `apps/docs/content/docs/issues.mdx`, mục "Create with agent" |
| Việc có hạn (due date) | `issues.mdx` (mục Create with agent và Batch edits) |
| Một việc có một người phụ trách: thành viên, agent hoặc đội | `issues.mdx`, mục "Choose an assignee" |
| Việc con chia giai đoạn; agent không bắt đầu khi việc nằm ở Backlog, chỉ chạy sau khi chuyển ra khỏi Backlog | `issues.mdx` (Sub-issues, stage); `assigning-issues.mdx`, mục "Assign without starting" |
| Agent đọc mô tả và phần thảo luận của việc | `assigning-issues.mdx` ("Whatever the agent needs to know ... goes in the issue's description and discussion") |
| Ranh giới ghi trong mô tả là hướng dẫn, không phải khóa cứng | `autonomy-and-approvals.mdx` (Callout: autonomy "does not limit what an agent does inside a run") |
| Đề xuất loại decision cần đủ sáu mục (tóm tắt, dẫn chứng, khuyến nghị, phương án, chi phí và rủi ro, đề nghị) | `proposals.mdx`, mục "Filing a proposal" |
| Đề xuất chờ ở Decisions và trong bản tin của Thư ký; không bắt đầu việc khi chưa duyệt | `proposals.mdx` (đoạn mở đầu); `company.mdx`, mục "Decisions and proposals" |
| Bản tin hằng ngày 8:00 theo múi giờ chọn lúc thiết lập | `secretary.mdx`, mục "Daily brief and weekly review" |
| Duyệt (ghi chú tùy chọn), Từ chối (ghi chú đăng thành bình luận gắn tên trưởng đội), Yêu cầu chỉnh sửa, Quyết định sau | `proposals.mdx`, mục "Deciding"; nhãn tiếng Việt trong `packages/views/locales/vi/issues.json` (`decision_approve`, `decision_reject`, `decision_ask_changes`, `decision_snooze`, `decisions_title`) |
| Duyệt đề xuất có nêu đội bàn giao sẽ tạo dự án kèm việc khởi động | `proposals.mdx`, bảng "Kinds" (`decision`) |
| Agent, kể cả Thư ký, không duyệt được | `proposals.mdx` ("The server refuses a decision from an agent, including the Secretary"); `secretary.mdx` |
| Tối đa 3 đề xuất chờ mỗi đội | `proposals.mdx`, mục "Limits on filing" |
| Mức tự chủ không giới hạn việc agent làm trong một lần chạy; cấp quyền hẹp | `autonomy-and-approvals.mdx` (Callout) |
| Mục công ty chỉ có trên web và máy tính | `company.mdx` (Callout) |
| Cần tài khoản công cụ AI sẵn có | `apps/landing/src/i18n/vi.ts`, FAQ "Tôi cần có sẵn tài khoản AI không?" |
| "Người ký cuối là bạn", đội soạn bản nháp và người quyết định bước đưa ra ngoài | `vi.ts` (`hero.h1`, `faq`) |
| Trang chủ nói "không phải ngồi nhắc việc" | `vi.ts` dòng `hero.lead` |

Không có điều khẳng định nào bị đánh `unverified`. Các con số "21 lĩnh vực", "14 đội" không dùng trong bài.

Phần "cửa hàng thử giao hàng khung giờ tối" và "báo cáo doanh thu tuần" là ví dụ giả định, ghi rõ trong bài là minh họa.

---

## Giả định

1. **[Giả định]** `marketing/posts-v4.md` và `marketing/assets/render-v4.mjs` không có trong kho mã ở thời điểm soạn. Tôi dùng `render.mjs` làm mẫu: nền #0b0b0c, logo chữ D, màu nhấn #FFB347, chân trang `delegora.io.vn`.
2. **[Giả định]** Font Noto Sans (có đủ dấu tiếng Việt, đã xem lại từng ảnh), dự phòng DejaVu Sans.
3. **[Giả định]** Nhóm đối tượng: trưởng nhóm và chủ doanh nghiệp đã giao việc cho AI (Thứ Ba), chủ doanh nghiệp nhỏ và trưởng nhóm đang chọn việc để giao (Thứ Năm), chủ doanh nghiệp nhỏ muốn xem bước duyệt (Thứ Bảy). Nhóm "cá nhân dùng AI một mình" không có bài riêng tuần này. Không dùng khảo sát, tên khách hay trích dẫn khách.
4. **[Giả định]** Dùng ảnh sơ đồ có nhãn "Sơ đồ minh họa" cho bài Product, không dùng ảnh chụp màn hình, để tránh rủi ro lộ tên hay ID thật.
5. **[Giả định]** Tên mục tiếng Việt "Quyết định", "Duyệt", "Từ chối", "Yêu cầu chỉnh sửa", "Quyết định sau" lấy từ bản dịch giao diện tiếng Việt. "Thư ký" là cách tôi dịch "Secretary", "đội" dịch "squad", "bản tin" dịch "brief".
6. **[Giả định]** Bài Thứ Năm không có link và không nhắc tính năng, vì đây là bài hội thoại; CTA là câu hỏi lý do. Tôi không dùng ký hiệu chữ cái cho lựa chọn ("Hướng 1/2" chỉ là nhãn) và không yêu cầu bình luận theo ký hiệu.
7. **[Giả định]** Mỗi bài có một CTA: bài Thứ Ba và Thứ Năm là câu hỏi, bài Thứ Bảy là link dùng thử. Link luôn ở cuối bài.
8. **[Giả định]** Số từ đếm theo dấu cách, gồm cả câu CTA cuối bài: Thứ Ba 355, Thứ Năm 161, Thứ Bảy 358 (mỗi bài nằm trong khoảng mục tiêu).
9. **[Giả định]** Không nhắc giá, gói, số liệu khách hàng hay tên đối thủ. Giờ đăng chưa chọn, để chủ page xem Page Insights.
10. **[Giả định]** Mặc định mức tự chủ của đội là L1 theo tài liệu, nên bài Thứ Bảy mô tả luồng "mọi quyết định do bạn". Bài không nói về duyệt tự động theo chính sách (standing approval) để giữ bài đơn giản.
11. **[Giả định]** Chữ trên ảnh hơi vượt 25-30 từ ở vài slide (ảnh 4 và 5 Thứ Ba, ảnh Thứ Bảy), vì có tiêu đề và nhãn. Chủ page có thể cắt bớt nếu muốn.
