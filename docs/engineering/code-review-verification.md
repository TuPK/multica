# SDLC squad: Verify pass cho code review

Tài liệu vận hành. Đặc tả: [spec.md](../specs/code-review-verification/spec.md). Kế hoạch: [plan.md](../specs/code-review-verification/plan.md).
Bổ sung cho [sdlc-harness.md](sdlc-harness.md).

Ngôn ngữ: viết bằng tiếng Việt để người dùng đọc; tên lệnh, cờ, trường JSON, status và file giữ nguyên tiếng Anh, vì skill của agent viết bằng tiếng Anh.

## 1. Tổng quan

Verify pass là một lớp kiểm chứng độc lập cho code do squad tạo ra. Nó chạy `open-code-review` (OCR) ở chế độ `delegate` để lập danh sách file phải review,
nhóm rule áp dụng và lệnh xem diff. Sau đó `check` đối chiếu bản ghi mà Reviewer điền với diff thật.

- Verify pass không thay Reviewer. Reviewer vẫn đọc code và đưa verdict; lớp này chỉ buộc coverage khai báo phải khớp với diff.
- Không có lượt gọi LLM nào trong lớp này. `ocr delegate` không gọi LLM, nên không có endpoint hay khóa để cấu hình.
- Chỉ có một chế độ. Không có cờ `--mode`.

Mã nằm trong skill `sdlc-code-review`: `scripts/verify-change.mjs`, `scripts/ocr-pin.json`.

## 2. Vai trò

| Vai | Skill | Việc |
| --- | --- | --- |
| Reviewer | `sdlc-code-review` | Chạy `run` trước khi cho verdict. Điền `files` và `findings`. Chạy `check` rồi dán nguyên văn bản ghi và kết quả vào báo cáo |
| QA | `sdlc-qa-verification` | Chạy `check --commit <commit>` ngay trước Landing, với bản ghi mà Reviewer đã dán |
| Security | `sdlc-security-review` | Không dùng Verify pass (spec 6.2a) |

Reviewer chạy bằng cấu hình runtime, model và effort đã gắn cho agent. Verify pass không đặt các giá trị này.

## 3. Lệnh

```
node <skill>/scripts/verify-change.mjs [ensure]
node <skill>/scripts/verify-change.mjs run   --repo <dir> --commit <rev> --criteria <file> [--base <rev>] [--ocr <bin>] [--out <dir>]
node <skill>/scripts/verify-change.mjs check --repo <dir> --commit <rev> [--pack <file>] [--file <file>]
```

`<skill>` là thư mục của skill `sdlc-code-review`. Mỗi cờ cần một giá trị đi kèm; cờ lạ hoặc thiếu cờ bắt buộc là sai tham số.

**`ensure`** (mặc định khi không có lệnh): đặt binary OCR ghim vào cache nếu chưa có, rồi in một dòng JSON `{ok, path, downloaded}` hoặc
`{ok: false, status: "NOT_RUN", class: "tooling", reason}`. Có thể cần mạng.

**`run`**: không gọi LLM. Tạo bản clone tạm tại `--commit`, đặt rule từ base cộng các `include` cho test và build, gọi `ocr delegate preview` và
`ocr delegate rule`, rồi xóa thư mục tạm.

- `--criteria`: file chứa tiêu chí chấp nhận. Script bỏ ký tự điều khiển (trừ xuống dòng và tab) và cắt còn 8000 ký tự.
- `--base`: mặc định là `merge-base` của `origin/main` và commit. Không tính được thì `run` trả `NOT_RUN` và yêu cầu truyền `--base`.
- `--ocr`: dùng binary có sẵn thay cho bản ghim. Binary phải báo đúng phiên bản ghim.
- `--out`: thư mục đầu ra. Mặc định `~/.delegora/verify/<commit đầy đủ>/`.
- Đầu ra trong `--out`: `verification.json` (bản ghi) và `review-pack.json` (gói review: `criteria`, `reviewable_files`, `excluded_files`,
  `rule_groups`, `diff_commands`, `show_commands`).
- `run` in ba dòng: `verification: <đường dẫn>`, `review-pack: <đường dẫn>`, `status=<status> reviewable=<n> excluded=<n>`.
- Diff sửa `.opencodereview/**` làm `run` thêm finding `V-0` (`high`, `ownerRole: architect`): đó là định nghĩa check, cần ruling của Architect.

**`check`**: đối chiếu bản ghi với review pack và diff.

- Bản ghi đọc từ `--file`. Không có `--file` thì đọc từ stdin. Đầu vào là khối ```` ```verification ```` trong văn bản, hoặc JSON của một comment
  (hoặc mảng comment) có trường `content`. Có nhiều khối thì lấy khối có `created_at` mới nhất.
- Review pack đọc từ `--pack`; mặc định `~/.delegora/verify/<commit>/review-pack.json`. Không có pack của đúng commit thì `check` FAIL
  với "no review-pack for commit; run verify-change run first".
- Đầu ra: dòng `PASS` hoặc `FAIL`, dòng `status: <status>`, rồi mỗi lý do một dòng `reason: ...`.
- Mã thoát: 0 là PASS, 1 là FAIL, 2 là sai tham số (in kèm `USAGE`).
- `check` FAIL khi còn file `pending`, status `PENDING` hoặc `NOT_RUN`, status `INCOMPLETE`, finding sai schema hoặc nằm ngoài hunk phía mới của diff,
  finding chặn còn `open`, `false-positive` thiếu `evidence` dạng `file:line`, hoặc `accepted-risk`/`waived` thiếu `ownerWaiver` dạng `O-<n>`.
- Finding chặn là finding có `severity` `critical` hoặc `high`, `state` `open`, `preExisting` khác `true`.

## 4. Đặt sẵn binary ghim khi máy không có mạng

`ocr-pin.json` ghi phiên bản ghim, `releaseBase` và, cho từng nền tảng, tên `asset` cùng `sha256`. Nền tảng hỗ trợ: `linux-amd64`, `linux-arm64`,
`darwin-amd64`, `darwin-arm64`, `windows-amd64`.

Binary nằm ở `~/.delegora/tools/ocr/<version>/<asset>`. Trước khi chạy, `run` kiểm hai điều: sha256 của file khớp `ocr-pin.json`, và
`--version` có dòng đầu chứa `open-code-review <version> `. Sai một trong hai thì file bị xóa và `run` thử tải lại; không tải được thì trả `NOT_RUN`.

Cách đặt sẵn:

1. Ở máy có mạng, tải đúng asset của nền tảng đích từ `releaseBase` trong `ocr-pin.json`.
2. Tính sha256 và so với giá trị trong `ocr-pin.json`. Lệch thì bỏ file.
3. Chép file vào `~/.delegora/tools/ocr/<version>/<asset>` trên máy daemon và cấp quyền thực thi (không cần trên Windows).
4. Chạy `verify-change.mjs ensure`; kết quả `"downloaded":false` xác nhận cache dùng được.

Cách khác: truyền `--ocr <bin>`. Binary phải báo đúng phiên bản ghim.

Không cài bằng `npm install -g`. Bản cài kiểu đó không qua kiểm sha256 và không bị ghim.

## 5. Đọc `verification.json`

| Trường | Ý nghĩa |
| --- | --- |
| `schema` | Luôn là `1` |
| `commit` | SHA 40 ký tự của commit được kiểm. `check` yêu cầu khớp `--commit` |
| `base` | SHA 40 ký tự của base. `check` yêu cầu khớp `base` trong review pack |
| `status` | Trạng thái do `run` đặt; `check` tính lại trạng thái hiệu lực (bảng dưới) |
| `reason` | Một dòng, chỉ có khi `status` là `NOT_RUN` hoặc `CLEAN` |
| `engine` | `name` (`open-code-review`), `version`, `mode` (`delegate`), `ruleConfigSha256` (sha256 của `rule.json` mà `run` đặt trong bản clone) |
| `reviewer` | Cấu hình agent đã chạy review, chỉ để đối chiếu (xem dưới) |
| `files` | Mỗi file đổi một mục: `path`, `state` (`pending`, `reviewed`, `skipped`, `excluded`), `reason` (bắt buộc khi `skipped` hoặc `excluded`) |
| `findings` | Mỗi finding: `id`, `path`, `startLine`, `endLine`, `severity`, `category`, `summary`, `existingCode`, `state`, `preExisting`, `evidence`, `ownerRole`, `ownerWaiver` khi cần |

| status | Điều kiện |
| --- | --- |
| `NOT_RUN` | `run` đặt: không có binary đúng bản ghim, `ocr delegate` lỗi hoặc trả `schema_version` khác `"1"`, hoặc có file code đổi mà OCR không báo file reviewable nào |
| `PENDING` | `run` đã phát gói review, Reviewer chưa điền. `check` coi là FAIL |
| `INCOMPLETE` | Còn file `pending`, file `skipped` hoặc `excluded` thiếu `reason`, hoặc file reviewable thiếu trong `files`. `check` FAIL |
| `FINDINGS` | Đủ coverage và có ít nhất một finding `critical` hoặc `high`, bất kể state |
| `CLEAN` | Đủ coverage và không có finding `critical` hay `high` |

`FINDINGS` mà mọi finding chặn đã đóng đúng luật vẫn cho `check` PASS. `check` in `UNKNOWN` khi không đọc được bản ghi.

**`reviewer`** có ba trường: `runtimeId`, `model`, `thinkingLevel`. `run` lấy chúng từ `delegora agent get "$DELEGORA_AGENT_ID" --output json`.

- Một trường con là `null` nghĩa là agent dùng mặc định của runtime. Không ai điền giá trị suy đoán.
- `reviewer: null` là mặc định khi `run` không đọc được cấu hình: thiếu `DELEGORA_AGENT_ID`, hoặc lệnh `delegora agent get` lỗi. `run` vẫn tạo bản ghi.
- `reviewer` chỉ để tham chiếu. Nó không quyết định `status` và không ảnh hưởng `check`.

## 6. `NOT_RUN`

`reason` của `NOT_RUN` luôn bắt đầu bằng `tooling:` (ví dụ `tooling: download failed: ...`, `tooling: checksum mismatch`,
`tooling: base not resolvable, pass --base`). Skill `sdlc-code-review` yêu cầu ghi Blocker-class là `tooling` hoặc `environment`.

Luật đi tiếp:

- Squad vẫn review như trước. Reviewer ghi "Verify pass: not verified" ở phần chưa xác minh.
- QA, không có bản ghi hoặc `NOT_RUN`, thay đổi không phải High-risk: vẫn Landing, ghi "Verify pass not run" trong Remaining và trong
  `docs/sdlc/release-conditions.md`.
- High-risk (auth, tiền, migration hoặc xóa dữ liệu, hợp đồng công khai, kiểm soát bảo mật, release production): QA block với class `tooling`.
  Lead định tuyến như mọi blocker.
- `CLEAN` với reason "no reviewable code files" (diff chỉ có tài liệu, binary hoặc file bí mật) không phải `NOT_RUN`.

## 7. Số liệu

Chưa đo. Môi trường dev chưa chạy bản code mới, và workspace chưa có skill Verify pass, nên chưa có lượt đo thật. Tài liệu này không nêu
mức tăng recall, chi phí token hay thời gian. Theo AC-13, chỉ khi AC-12 có số thì mới được ghi tuyên bố đó vào đây.

## 8. Liên kết

- [Đặc tả](../specs/code-review-verification/spec.md): mục 6.2a (chế độ delegate), 6.3 (bản ghi), 6.4 (verdict và luật chặn), mục 8 (R9, R12).
- [Kế hoạch](../specs/code-review-verification/plan.md).
