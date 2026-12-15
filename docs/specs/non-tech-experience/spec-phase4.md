# Giai đoạn 4: giao diện đơn giản hoàn chỉnh và đường vào mặc định

Trạng thái: thiết kế đã chốt (2026-12-15) sau khi rà soát với các mục tiêu đã duyệt; chưa có mã. Các quyết định D1 đến D15 do người thiết kế chọn theo ủy quyền của chủ dự án; lý do ghi cạnh từng quyết định.
Nền: [spec.md](spec.md) mục 6, [plan-phase1.md](plan-phase1.md) (khung giao diện đơn giản đã có), [spec-phase2.md](spec-phase2.md) (máy do Delegora cấp). Kế hoạch: [plan-phase4.md](plan-phase4.md).

## 1. Mục đích

Người không làm kỹ thuật làm việc được ngay sau khi đăng ký: chọn giao diện đơn giản ở bước đầu, giao việc cho một đội, theo dõi đội và nhận kết quả. Họ không cần học khái niệm agent, runtime hay cấu hình.

## 2. Hiện trạng trong code

Đã có:

- Thuộc tính `ui_mode` (`simple` hoặc `full`), cờ `simple_mode` và công tắc trong menu tài khoản khi cờ bật.
- Thanh điều hướng đơn giản chỉ có Trang chủ và Việc của tôi, cùng các trang Trang chủ, Việc của tôi và chi tiết việc.
- Chọn nghề và thẻ việc. Với hai nghề giáo viên và môi giới bất động sản, khi cờ bật, onboarding bỏ qua bước đặt tên workspace và bước kết nối máy.

Thiếu hoặc chưa đạt:

- Cờ `simple_mode` tắt mặc định, nên không ai thấy giao diện đơn giản.
- Chỉ hai nghề được vào giao diện đơn giản khi onboarding. Người có nghề khác không được hỏi.
- Không có chỗ xem đội trong giao diện đơn giản. Muốn xem đội phải sang màn Đội đầy đủ, có sơ đồ quy trình và cấu hình agent.
- Đường vào nhanh không kiểm tra máy có sẵn sàng hay không. Khi máy do Delegora cấp đang tắt, người dùng có thể bị kẹt ở trạng thái "Đang chuẩn bị máy làm việc".
- Trang Công ty với 9 phòng ban và hàng chục agent chỉ xuất hiện khi chủ workspace chạy trình tạo công ty mẫu. Đây không phải trạng thái mặc định của người mới. Vấn đề CX nằm ở các workspace đã áp dụng mẫu đó.
- Mẫu đội hiện có có 7 đến 9 vai trò. Luồng cài đội mẫu (`runSquadQuickstart`) cài toàn bộ vai trò, không cho chọn một phần. Người mới không có đội nhỏ để bắt đầu.
- Landing (`apps/landing`, site tĩnh) chỉ có lệnh cài CLI và các tệp tải CLI, không có đường tải ứng dụng máy tính. Màn chào mừng trong app lại nói ứng dụng máy tính đi kèm.
- Bước workspace hỏi tên và tiền tố issue mà không gợi ý gì từ tên người dùng.

## 3. Mục tiêu, không làm, phản mục tiêu

**Mục tiêu**

- G1. Người mới chọn được giao diện ngay trong bước "Về bạn", không thêm màn hình mới.
- G2. Giao diện đơn giản đủ ba việc: giao việc, xem đội và trợ lý, xem kết quả.
- G3. Mọi tài khoản đổi qua lại giữa hai giao diện bất cứ lúc nào, không mất dữ liệu.
- G4. Giao diện đơn giản không hiện khái niệm kỹ thuật: model, runtime, biến môi trường, MCP, daemon, workflow, pipeline.
- G5. Người dùng giao diện đầy đủ không thấy thay đổi nào.
- G6. Landing không hứa "không cần cài" trước khi điều kiện đó đúng (D8).
- G7. Người mới thấy một đội đang làm việc ngay khi vào Trang chủ, không phải tự đi tìm mẫu (D11).
- G8. Trợ lý không thuộc đội nào vẫn xem và giao việc được trong giao diện đơn giản (D12).

**Phụ thuộc:** G1 và G6 cần cờ `managed_machine` bật trên môi trường đó ([spec-phase2.md](spec-phase2.md)). Spec này không thay đổi điều kiện đó. Khi cờ tắt, người dùng vẫn thấy bước kết nối máy (D6, D8).

**Không làm**

- Tạo, sửa, xóa, đổi tên agent hoặc đội trong giao diện đơn giản.
- Sơ đồ quy trình, cấu hình runtime, quản lý kênh.
- Thay đổi quyền truy cập, dữ liệu, gói dịch vụ.
- Giao diện đơn giản trên điện thoại riêng (ứng dụng di động có bộ chuỗi riêng, nằm ngoài giai đoạn này).

**Phản mục tiêu**

- Ẩn trang theo giao diện bằng cách chặn URL. Trang đầy đủ vẫn mở được bằng URL, như spec mục 6.2 đã quy định.
- Đưa người đã chọn giao diện đầy đủ sang đơn giản khi họ chưa yêu cầu.

## 4. Quyết định

**D1. Màn Agent và Đội có bản riêng cho giao diện đơn giản, chỉ xem và giao việc.**
Chỉ đổi thanh điều hướng thì người dùng vẫn rơi vào màn Đội đầy đủ, nơi có sơ đồ quy trình và cấu hình agent. Bản riêng gồm danh sách đội, chi tiết đội với danh sách trợ lý, nút giao việc và nút thêm đội mẫu.
*Lý do:* người dùng cần kết quả của đội chứ không cần biết cấu trúc của đội.

**D2. Agent không có trang riêng trong giao diện đơn giản.** Trợ lý chỉ hiện trong thẻ đội, với tên và vai trò viết bằng lời thường.
*Lý do:* agent là khái niệm cấu hình. Giao diện đơn giản không cho cấu hình.

**D3. Giao diện đơn giản không có thao tác sửa, xóa, đổi tên hay đổi runtime.** Muốn làm các việc đó thì chuyển sang giao diện đầy đủ bằng công tắc trong menu tài khoản.
*Lý do:* các thao tác này cần hiểu cấu hình. Chuyển giao diện là cách rõ ràng nhất để người dùng vào phần đó.

**D4. Cờ `simple_mode` mặc định bật.** Vẫn tắt được toàn hệ thống bằng `FF_SIMPLE_MODE=false`.
*Lý do:* yêu cầu "luôn bật". Đổi mặc định làm thay đổi hành vi người dùng, nên tài liệu người dùng được viết trong cùng thay đổi, theo quy tắc của [AGENTS.md](../../../AGENTS.md).

**D5. Chọn giao diện theo từng tài khoản.**

- Tài khoản đã có giữ `ui_mode` hiện tại, mặc định `full`. Hệ thống không tự chuyển. Họ đổi bằng công tắc trong menu.
- Tài khoản mới có thêm nhóm "Giao diện" trong bước "Về bạn", với hai lựa chọn. Lựa chọn được chọn sẵn theo nghề. Bỏ qua được và không chặn bước.

Nghề được chọn sẵn "đơn giản": giáo viên, môi giới bất động sản, y tế, chủ cửa hàng, kế toán, người viết. Nghề được chọn sẵn "đầy đủ": kỹ sư, thiết kế, sản phẩm, nghiên cứu, vận hành. Nghề khác và người bỏ qua: "đầy đủ".

*Lý do:* giữ đúng tài khoản đã có. Với tài khoản mới, chọn sẵn giúp người không kỹ thuật không phải tự quyết khi chưa biết hai giao diện khác nhau thế nào. Mặc định khi không chắc là "đầy đủ" để không làm chậm người kỹ thuật.

*Ghi chú về ràng buộc tự động hóa:* đây là một lựa chọn có mặc định, bỏ qua được, nên không phải một điểm chờ người duyệt.

**D6. Đường vào nhanh chỉ chạy khi máy do Delegora cấp sẵn sàng.** Trước khi bỏ bước kết nối máy, onboarding gọi `ensure` của máy. Nếu máy không ở trạng thái `running` hoặc `preparing`, onboarding giữ bước kết nối máy hiện có, có nút bỏ qua.
*Lý do:* không đưa người dùng vào trạng thái chờ máy không bao giờ có.

**D7. Managed agents hiện trong thẻ đội như trợ lý "Delegora quản lý", chỉ xem.** Không mở cấu hình của chúng.
*Lý do:* operator quản trị các agent này. Spec mục 6.3 loại chúng khỏi thí điểm vì chúng được tạo qua route riêng của operator. Hiển thị để người dùng thấy đội của mình đầy đủ là một việc khác với cho họ tạo hay sửa.

**D8. Landing có CTA "Thử ngay, không cần cài" chỉ khi điều kiện máy đã đúng.** CTA chính vẫn là "Dùng thử". Mục "Tải client" chuyển xuống dưới, gắn nhãn cho người dùng kỹ thuật hoặc người muốn agent chạy trên máy của mình. Mục này có ba bước và nút sao chép lệnh đúng hệ điều hành, dựa trên `apps/landing/src/config/install.ts` đã có.
*Lý do:* không hứa điều kiện chưa đúng. Landing là site tĩnh, nên CTA có điều kiện phải được build lại khi đổi cờ (xem §11).

**D9. Màn chào mừng và landing nói cùng một đường tải.** Màn chào mừng chỉ nhắc ứng dụng máy tính khi có liên kết tải thật cho bản đó. Nếu chưa có, câu nhắc và nút được ẩn. Kiểm tra trước khi phát hành.
*Lý do:* hiện hai nơi nói khác nhau, người dùng không biết nên làm theo đường nào.

**D10. Bước workspace gợi ý tên và tiền tố issue từ tên người dùng.** Người dùng sửa được ngay. Tiền tố đổi được sau khi tạo. Địa chỉ (slug) vẫn cố định như hiện nay.
*Lý do:* giảm quyết định không hoàn tác được ở ngay đầu. Cần xác nhận quyền đổi tiền tố qua `PATCH /api/workspaces/{id}` trước khi làm (§11).

**D11. Đội nhỏ có ngay ở bước "Về bạn".** Nhóm "Về bạn" có thêm lựa chọn đội mẫu theo nghề, chọn sẵn và bỏ qua được. Mẫu là một đội nhỏ gồm trưởng nhóm và tối đa hai vai trò lấy từ mẫu có sẵn của nghề đó. Mẫu dùng lại khóa vai trò `SQUAD_ROLES`, không định nghĩa vai trò mới.
Đội chỉ cài được khi có máy chạy, vì `runSquadQuickstart` cần `runtimeId`. Trước khi có máy, Trang chủ hiện đội đã chọn với trạng thái "Chờ máy".
Nghề nào chưa có mẫu nhỏ thì không đưa mẫu ở bước này. Mẫu đầy đủ vẫn có ở "Thêm đội mẫu".
*Lý do:* mẫu hiện có quá nhiều vai trò cho người mới. Nội dung vai trò của mẫu nhỏ cần người nghiệp vụ duyệt, và việc này nằm trong catalog, không phải mã.

**D12. Trợ lý không thuộc đội nào có mục riêng.** Trên trang Đội, mục "Trợ lý riêng" chỉ xem và giao việc, theo cùng quy tắc như đội. Khi workspace chưa có đội, trang Đội hiện thẻ đội mẫu đã chọn và nút "Thêm đội mẫu".
*Lý do:* yêu cầu "mọi loại agent". Agent có `home_squad_id` rỗng vẫn là agent của workspace.

**D13. Banner kết nối máy trên Trang chủ đơn giản.** Khi không có máy đang chạy, Trang chủ hiện một banner ngắn "Kết nối máy để trợ lý bắt đầu làm việc", bấm mở hướng dẫn. Bỏ qua được và không chặn gì.
*Lý do:* bước kết nối máy được chuyển sang sau, nên cần một lối quay lại rõ ràng.

**D14. Giao diện đầy đủ: checklist "Thiết lập công ty" không chặn thao tác.** Checklist có nút ẩn. Chỉ thay đổi sau khi xác nhận hiện nó có chặn thao tác nào không.
*Lý do:* đề xuất đã duyệt. Việc này nằm trong giao diện đầy đủ, nên không ảnh hưởng người dùng đơn giản.

**D15. Workspace mẫu để xem trước, làm sau cùng.** Một workspace chỉ đọc với dữ liệu tổng hợp, mở từ landing. Không dùng dữ liệu của khách.
*Lý do:* tốn công vận hành và cần chính sách công khai dữ liệu rõ ràng. Làm sau khi các mục D1 đến D14 đã xong.

## 5. Màn hình

**Thanh điều hướng đơn giản:** Trang chủ, Việc của tôi, Đội. Trên điện thoại, cùng ba mục ở thanh dưới.

**Đội (danh sách):** mỗi đội là một thẻ, gồm:

- Tên đội và một dòng mô tả ngắn.
- Trạng thái bằng lời thường: "Đang làm n việc", "Cần bạn xem n việc", "Chưa có việc".
- Nút "Giao việc".

Dưới cùng có nút "Thêm đội mẫu", dùng luồng cài đội mẫu hiện có.

Khi chưa có đội, trang hiện thẻ đội mẫu đã chọn ở bước "Về bạn" (D11) và nút "Thêm đội mẫu". Mục "Trợ lý riêng" hiện các trợ lý không thuộc đội nào, chỉ xem và giao việc (D12).

**Trang chủ (giao diện đơn giản):** giữ nguyên. Khi không có máy đang chạy, có banner kết nối máy (D13).

**Landing:** CTA "Dùng thử" là chính. "Thử ngay, không cần cài" chỉ hiện khi điều kiện đúng (D8). Mục "Tải client" nằm dưới, gắn nhãn cho người dùng kỹ thuật, có ba bước và nút sao chép lệnh đúng hệ điều hành.

**Đội (chi tiết):**

- Tên đội và mô tả.
- Danh sách trợ lý: tên, vai trò bằng lời thường, nhãn "Delegora quản lý" nếu là managed agent. Không có model, runtime, biến môi trường hay MCP.
- Việc gần đây của đội. Trạng thái dùng lại bộ ánh xạ hiện có `simpleTaskState`.
- Không có thao tác sửa.

**Từ ngữ:** Trợ lý, Đội trợ lý, Việc. Không dùng runtime, daemon, CLI, backlog, mã issue, token. Đây là ràng buộc đã có ở [plan-phase1.md](plan-phase1.md) và được giữ nguyên.

## 6. Ràng buộc

- Mọi chuỗi mới nằm trong namespace `simple` hoặc `onboarding` và có đủ 10 ngôn ngữ của `SUPPORTED_LOCALES`. Chuỗi máy dịch được đánh dấu cần người duyệt trước khi phát hành.
- Dùng được ở rộng 375px. Icon lấy từ `@delegora/ui/icons`.
- Không thêm khóa ngoại, không đổi schema `ui_mode` (đã có).
- Không đổi quyền truy cập. Dữ liệu đội đã nằm trong phạm vi workspace.
- Trang đơn giản mới đặt tại đường dẫn của workspace, cùng kiểu với `home` và `tasks` hiện có.

## 7. Đo lường

- Thời gian từ đăng ký đến việc đầu tiên được giao. Dùng sự kiện `trackSimpleJobStarted` đã có.
- Tỷ lệ chọn giao diện đơn giản ở bước "Về bạn", theo nghề.
- Tỷ lệ chuyển ngược sang giao diện đầy đủ trong 7 ngày đầu. Chỉ ghi sự kiện chuyển, không lưu nội dung.
- Tỷ lệ rời ở bước kết nối máy khi đường vào nhanh không chạy.

## 8. Điều kiện bật trên môi trường khách

- Có thể bật `simple_mode` trước khi máy do Delegora cấp sẵn sàng, vì D6 đảm bảo người dùng không bị kẹt.
- Bật `managed_machine` cho khách vẫn cần đủ các điều kiện ở [fleet-runbook.md](fleet-runbook.md) mục 7. Giai đoạn này không thay đổi điều kiện đó.

## 9. Tiêu chí nghiệm thu

1. Người mới chọn nghề giáo viên, chọn giao diện đơn giản ở bước "Về bạn", vào Trang chủ, giao một việc, thấy đội đang làm việc đó, và không thấy từ kỹ thuật nào trên màn hình (kiểm trong e2e).
2. Tài khoản đã có bật và tắt công tắc được hai chiều, dữ liệu không đổi, URL của trang đầy đủ vẫn mở được.
3. Khi `simple_mode` tắt bằng `FF_SIMPLE_MODE=false`, giao diện như trước giai đoạn này và không còn công tắc.
4. Máy do Delegora cấp không sẵn sàng: người dùng đơn giản thấy bước kết nối máy, không thấy "Đang chuẩn bị máy làm việc" kéo dài.
5. Mọi chuỗi mới có đủ 10 ngôn ngữ.
6. Người nghề giáo viên hoặc môi giới bất động sản có máy chạy thấy đội mẫu nhỏ đã cài trên Trang chủ, với ít nhất một việc gợi ý. Chưa có máy thì đội hiện "Chờ máy".
7. Trợ lý không thuộc đội nào hiện ở mục "Trợ lý riêng" và giao việc được.
8. Bước workspace gợi ý tên và tiền tố từ tên người dùng. Tiền tố đổi được sau khi tạo.
9. Màn chào mừng không nhắc ứng dụng máy tính khi chưa có liên kết tải thật.

## 10. Phần để người thi công quyết

Bố cục chi tiết của thẻ đội; tên sự kiện analytics mới; cách tổng hợp "Cần bạn xem n việc"; có cần migration hay không (dự kiến không cần, vì `ui_mode` đã có).

## 11. Chưa kiểm chứng

- Đổi mặc định cờ có làm thay đổi người dùng đang ở `full` hay không. Theo code thì không, nhưng cần e2e xác nhận.
- Tỷ lệ chọn giao diện theo nghề là giả định, chưa có số liệu.
- Thẻ đội lấy từ `squadListOptions`, trạng thái việc từ `simpleTaskState`. Chưa đo khối lượng dữ liệu một workspace lớn.
- Đổi tiền tố issue sau khi tạo: `PATCH /api/workspaces/{id}` có nhận `issue_prefix` và kiểm quyền thế nào. Cần đọc handler trước khi làm D10.
- Landing là site tĩnh. Cờ máy không đọc được lúc chạy, nên CTA có điều kiện (D8) phải build lại khi đổi cờ. Cần chọn: build theo môi trường, hay đưa câu "không cần cài" sang một trang nằm ngoài landing.
- `install.ps1` có trong `apps/landing/public` (đã kiểm tra tệp tồn tại, chưa chạy script).
- Nội dung vai trò của mẫu đội nhỏ (D11) cần người nghiệp vụ duyệt.
- Con số 9 phòng ban và hàng chục agent chỉ xảy ra khi chủ workspace áp dụng mẫu công ty. Chưa đo tỷ lệ thực tế.
