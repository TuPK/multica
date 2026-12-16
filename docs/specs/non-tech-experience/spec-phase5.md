# Giai đoạn 5: Delegora Connect, ứng dụng cài và cấu hình daemon

Trạng thái: thiết kế đã chốt (2026-12-16); mã đã có trên main (giai đoạn 1–5). Chưa kiểm thử trên máy sạch Windows, macOS, Linux (plan-phase5.md, Task 15); chưa publish /downloads/app/.
Nền: [spec-phase4.md](spec-phase4.md) (giao diện đơn giản, đội mẫu, banner kết nối máy). Kế hoạch: [plan-phase5.md](plan-phase5.md).

## 1. Mục đích

Người không làm kỹ thuật muốn trợ lý chạy trên máy của mình chỉ cần: tải Delegora Connect, mở, đăng nhập, chọn công cụ AI để cài nếu máy chưa có. Họ không mở terminal.

**Delegora Connect chỉ để cài đặt và cấu hình daemon.** Nó không phải bản Delegora trên máy tính: không có issue, chat, đội hay bất kỳ màn làm việc nào. Công việc vẫn làm trên web; ứng dụng có nút "Mở Delegora" để mở trình duyệt.

## 2. Hiện trạng

Dùng lại được:

- CLI `delegora`: đăng nhập bằng mã thiết bị, khởi động và dừng daemon, tự chạy cùng máy trên macOS, Windows, Linux, dò công cụ AI khi daemon chưa chạy (`daemon probe-runtimes`), tự cập nhật khi rảnh.
- Trang `delegora.io.vn/downloads` đã phát tệp CLI cho sáu cặp hệ điều hành và kiến trúc, kèm `checksums.txt`.

Chưa đáp ứng:

| # | Vấn đề | Nơi |
|---|---|---|
| H1 | CLI và trang web hỏi "bản mới nhất" ở GitHub của dự án gốc, không ở máy chủ phát tệp của Delegora. | `server/internal/cli/update.go`, `update-section.tsx` |
| H2 | Máy chủ phát tệp không công bố số phiên bản; bản build mang chuỗi `git describe` nên daemon bỏ qua tự cập nhật. | `build-daemon-clients.sh` |
| H3 | Tắt tự cập nhật thì daemon không kiểm tra nữa, nên không báo được gì cho người dùng. | `server/internal/daemon/auto_update.go` |
| H4 | Daemon không khởi động khi máy chưa có công cụ AI. | `config.go`, `daemon.go` |
| H5 | Nút "Tải ứng dụng" trong onboarding mở `/download`, đường dẫn bị chuyển hướng đi nơi khác trên máy chủ ứng dụng. | `step-platform-fork.tsx`, `apps/web/proxy.ts` |
| H6 | Chưa có ứng dụng chỉ làm việc cài đặt. `apps/desktop` là ứng dụng làm việc đầy đủ và không được phát hành cho Delegora. | |

## 3. Mục tiêu và ngoài phạm vi

Mục tiêu:

- G1. Từ bước "Kết nối máy" trên web đến khi máy sẵn sàng: không lệnh terminal.
- G2. Ứng dụng tự nhận ra công cụ AI đã có trên máy; chưa có thì cho chọn và tự cài.
- G3. Daemon và ứng dụng nhận ra bản mới trên máy chủ Delegora, tự cập nhật, hoặc báo và chờ người dùng đồng ý khi tự cập nhật đang tắt.
- G4. Mỗi bản phát hành có đủ macOS, Windows và Linux.
- G5. Sau khi khởi động lại máy, trợ lý tiếp tục làm việc mà không cần thao tác.

Ngoài phạm vi: mọi chức năng làm việc trong ứng dụng; Delegora cấp quyền dùng model; thay đổi `apps/desktop`; kênh beta; quay về bản cũ.

Không được xảy ra: tải tệp chạy được từ dự án gốc; cài phần mềm khi người dùng chưa bấm; thay tệp daemon mà không khớp SHA-256; khởi động lại daemon khi đang có việc chạy.

## 4. Các hướng đã xét

| Hướng | Được và mất | Kết luận |
|---|---|---|
| Lệnh một dòng kèm mã ghép máy | Ít việc nhất, vẫn phải mở terminal | Không chọn |
| Thêm "chế độ cài đặt" vào `apps/desktop` | Dùng lại nhiều mã, nhưng mang theo cả ứng dụng làm việc và sửa nhiều tệp của dự án gốc | Không chọn |
| Ứng dụng mỏng mới `apps/connect`, gọi CLI làm mọi việc | Gọn, tệp thuộc hẳn fork; phải viết giao diện mới | **Chọn** |

## 5. Luồng người dùng

1. Web, bước "Kết nối máy": nút chính "Tải Delegora Connect cho <hệ điều hành>". Cài bằng dòng lệnh là liên kết phụ.
2. Người dùng chạy trình cài. Web hiện "Đang chờ máy của bạn" và nhắc làm tiếp trong ứng dụng.
3. **Đăng nhập.** Ứng dụng hiện mã và mở trình duyệt; người dùng xác nhận mã.
4. **Công cụ AI.** Ứng dụng dò máy. Đã có ít nhất một: hiện danh sách đã tìm thấy và cho sang bước sau. Chưa có: hiện bốn lựa chọn Claude Code, Codex, Antigravity, Kiro và nút "Loại khác". Chọn một hay nhiều rồi bấm "Cài".
5. Với từng công cụ: cài, đăng nhập, kiểm tra.
6. **Xong.** Daemon chạy, tự chạy cùng máy được bật. Web tự chuyển bước khi máy đăng ký.

Sau đó ứng dụng chỉ còn một màn trạng thái: daemon (đang chạy, dừng, có lỗi), công cụ AI (thêm, đăng nhập lại), phiên bản và cập nhật, cài đặt, nhật ký, đăng xuất.

## 6. Ứng dụng

**D1. `apps/connect`**, Electron, `productName` "Delegora Connect", `appId` `ai.delegora.connect`. Ba hệ điều hành dùng chung mã.

**D2. Mọi thao tác daemon đi qua CLI.** Ứng dụng mang sẵn CLI, chép vào `~/.delegora/bin` ở lần chạy đầu, và chỉ chạy bản đó. Bản đã chép cũ hơn bản đi kèm thì thay; mới hơn (daemon đã tự cập nhật) thì giữ. Dùng profile mặc định.
Máy đã có daemon đang chạy từ bản CLI khác: không chạy daemon thứ hai; khi không có việc đang chạy thì khởi động lại bằng bản của ứng dụng.

**D3. Đăng nhập bằng mã thiết bị** qua `delegora login`, thêm đầu ra JSON để ứng dụng đọc mã và trạng thái. Ứng dụng không giữ token.

**D4. Daemon chạy được khi chưa có công cụ AI.** Cấu hình `allow_no_agents`, do ứng dụng bật. Daemon không đăng ký runtime nào và tiếp tục dò. CLI cài tay giữ hành vi cũ.

**D5. Tự chạy cùng máy:** daemon qua `delegora daemon autostart enable`; ứng dụng mở ẩn ở khay hệ thống khi đăng nhập hệ điều hành để báo cập nhật. Cả hai bật mặc định, nói rõ ở màn đầu, tắt được trong cài đặt.

## 7. Dò và cài công cụ AI

**D6. Dò bằng `daemon probe-runtimes`**, là cùng phép dò daemon dùng, nên ứng dụng và web không lệch nhau.

**D7. Một danh mục công cụ** trong ứng dụng, mỗi mục có: tên, lệnh nhận diện, lệnh cài theo từng hệ điều hành, lệnh đăng nhập, lệnh kiểm tra đăng nhập, liên kết hướng dẫn. Danh mục phải phủ mọi công cụ daemon hỗ trợ; có test so hai danh sách.

**D8. Bốn lựa chọn mặc định:**

| Công cụ | Lệnh nhận diện | Cài trên macOS, Linux | Cài trên Windows | Đăng nhập / kiểm tra |
|---|---|---|---|---|
| Claude Code | `claude` | `https://claude.ai/install.sh` | `https://claude.ai/install.ps1` | `claude auth login` / `claude auth status` |
| Codex | `codex` | `https://chatgpt.com/codex/install.sh` | `https://chatgpt.com/codex/install.ps1` | `codex login` / `codex login status` |
| Antigravity | `agy` | `https://antigravity.google/cli/install.sh` | `https://antigravity.google/cli/install.ps1` | `agy login` / chưa rõ, cần thử |
| Kiro | `kiro-cli` | `https://cli.kiro.dev/install` | `https://cli.kiro.dev/install.ps1` | `kiro-cli login` / `kiro-cli whoami` |

**D9. "Loại khác"** hiện mọi công cụ còn lại mà Delegora hỗ trợ. Mục nào có trình cài chính thức đã chạy thử đạt trên hệ điều hành đó thì có nút "Cài": ứng viên là OpenCode, Cursor, Factory Droid, Copilot, OpenClaw, Grok, Devin. Mục còn lại có nút "Xem hướng dẫn"; cài xong ứng dụng tự nhận ra. Công cụ chỉ chạy bằng khóa API (Amp) luôn là hướng dẫn.

**D10. Quy tắc khi cài.** Chỉ chạy khi người dùng bấm. Lệnh cài cố định trong ứng dụng, chỉ lấy qua HTTPS từ tên miền của nhà phát hành, không nhận từ máy chủ Delegora. Hiện nguồn tải trước khi cài, tiến độ khi cài, có nút hủy. Lỗi hiện đúng bước lỗi, có thử lại và liên kết hướng dẫn. Một công cụ lỗi không chặn công cụ khác. Mỗi mục nói trước rằng cần tài khoản của nhà cung cấp đó. Không dùng quyền quản trị.

## 8. Cập nhật

**D11. Máy chủ Delegora là nguồn duy nhất.** `https://delegora.io.vn/downloads/version.json` công bố phiên bản daemon và tệp; `.../downloads/app/` chứa trình cài ứng dụng và tệp mô tả cập nhật. CLI, daemon, ứng dụng và trang web đều đọc từ đây.

**D12. Số phiên bản `1.YYMMDD.M`**, M là số phút trong ngày (UTC) của commit được build. CLI, ứng dụng và `version.json` dùng cùng số.
*Lý do:* đúng dạng ba số mà daemon yêu cầu, tăng đơn điệu, không đụng tag của dự án gốc.
Máy đang chạy bản có chuỗi `git describe` không tự cập nhật được; cài lại một lần.

**D13. Daemon tự cập nhật chính nó.** Cơ chế hiện có (kiểm tra định kỳ, chỉ thay khi rảnh, xác minh SHA-256) chuyển sang đọc `version.json`. Áp dụng cho cả daemon do ứng dụng cài và CLI cài tay.

**D14. Một công tắc "Tự động cập nhật"**, mặc định bật, cho cả ứng dụng và daemon.

| | Bật | Tắt |
|---|---|---|
| Daemon | Tự tải, thay, khởi động lại khi rảnh | Vẫn kiểm tra; báo trong ứng dụng, ở khay hệ thống và trên trang máy của web; chờ bấm "Cập nhật" |
| Ứng dụng | Tự tải, cài ở lần thoát tiếp theo | Báo; chờ bấm "Cập nhật" |

Kiểm tra lúc khởi động và mỗi 6 giờ. Lỗi mạng thì giữ bản hiện tại và thử lại.

**D15. Giới hạn.** macOS chưa ký: ứng dụng không tự cài được bản mới, nên báo và mở trang tải. Gói `deb`: tương tự. AppImage, Windows và macOS đã ký: tự cài. Daemon tự cập nhật trên mọi nền tảng.

## 9. Build và phát hành

**D16. Mỗi lần phát hành build đủ ba nền tảng:**

| Nền tảng | Kiến trúc | Gói | Máy build |
|---|---|---|---|
| macOS 13 trở lên | arm64, x64 | `dmg`, `zip` | macOS |
| Windows | x64, arm64 | trình cài NSIS | Windows |
| Linux | x64, arm64 | `AppImage`, `deb` | Linux |

CLI build cho cả sáu cặp. Thiếu một gói thì bản phát hành không được công bố.

**D17. Đường phát hành.** Workflow riêng của fork, chạy thủ công, build rồi gắn tệp vào một GitHub Release tag `app-v<phiên bản>` (tag này không kích hoạt `release.yml`). Trên máy chủ, một script kéo tệp về thư mục phát, kiểm SHA-256, chép tệp trước và tệp mô tả sau.

**D18. Ký ứng dụng.** Có secret thì macOS được ký và notarize, Windows được ký. Không có secret thì vẫn build: macOS ký ad-hoc, người dùng phải cho phép trong System Settings; Windows hiện SmartScreen. Trang tải ghi hướng dẫn tương ứng ngay cạnh nút.
*Điểm cần người làm:* mua chứng chỉ và nạp secret. Đây là việc chi tiền.

**D19. Nút tải trên web và trang giới thiệu** đọc tệp mô tả ở D11 và trỏ thẳng vào tệp. Không đọc được thì ẩn nút, còn lại hướng dẫn dòng lệnh.

## 10. Giai đoạn

| Giai đoạn | Nội dung | Xong khi |
|---|---|---|
| S1 | D11–D13: số phiên bản, `version.json`, CLI đọc từ Delegora | Daemon bản cũ tự lên bản mới sau khi triển khai máy chủ |
| S2 | D3, D4, phần daemon của D14 | Daemon chạy được trên máy không có công cụ AI; tắt tự cập nhật vẫn thấy thông báo |
| S3 | D1, D2, D5–D10 | Máy sạch đi từ mở ứng dụng đến trợ lý chạy việc đầu tiên |
| S4 | D14, D15 trong ứng dụng; D16–D18 | Có bản phát hành đủ ba nền tảng; bản cũ tự cập nhật |
| S5 | D19, onboarding, tài liệu, bản dịch | Luồng web → tải → sẵn sàng đạt G1 |

## 11. Cần thử trên máy thật

- Mỗi trình cài ở D8 và D9 trên máy sạch của từng hệ điều hành: cài không hỏi gì qua bàn phím, và daemon tìm thấy lệnh sau khi cài.
- Claude Code trên Windows sạch có còn đòi Git for Windows không.
- Lệnh đăng nhập chạy từ tiến trình không có terminal; cách biết Antigravity đã đăng nhập.
- Daemon tự thay tệp đang chạy trên Windows.

Công cụ nào không qua được thử thì chuyển sang "Xem hướng dẫn" cho hệ điều hành đó.

## 12. Kiểm thử

Test trước cho: nguồn cập nhật (mới, bằng, cũ, hỏng, sai SHA-256), daemon không có công cụ AI, chế độ chỉ báo, máy trạng thái cài và đăng nhập, danh mục phủ đủ công cụ, chọn tệp tải theo hệ điều hành. Test mặc định không chạy trình cài hay CLI thật.

## 13. Rủi ro

- Daemon chạy công cụ AI với quyền của người dùng trên máy cá nhân. Màn đầu nói điều này bằng lời thường.
- Trình cài của bên thứ ba có thể đổi mà không báo. Lỗi được hiện ra và có đường hướng dẫn thay thế.
- Ai kiểm soát máy chủ phát tệp thì kiểm soát được bản cập nhật, vì SHA-256 lấy từ cùng nơi. Ký ứng dụng (D18) che phần ứng dụng; ký tệp daemon để đợt sau.

## 14. Giao cho người thực hiện

Bố cục màn hình và chữ cụ thể, miễn không dùng daemon, runtime, CLI trong chữ cho người dùng. Đủ ngôn ngữ trong `SUPPORTED_LOCALES`. Tệp của fork đặt riêng theo [AGENTS.md](../../../AGENTS.md) và đăng ký bằng `pnpm sync:register`.
