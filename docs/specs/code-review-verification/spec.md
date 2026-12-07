# Spec: lớp Verify độc lập cho code do SDLC Squad tạo ra

Trạng thái: đề xuất, chưa triển khai. Ngày soạn: 2026-12-05.
Đi kèm: [plan.md](plan.md). Nền: [sdlc-harness.md](../../engineering/sdlc-harness.md), [sdlc-harness-calibration.md](../../engineering/sdlc-harness-calibration.md) (mục 5.10 đến 5.12), [scripts/sdlc-review-eval/README.md](../../../scripts/sdlc-review-eval/README.md), [catalog/README.md](../../../catalog/README.md), [upstream-sync/runbook.md](../upstream-sync/runbook.md).

Ngôn ngữ: tiếng Việt; tên lệnh, status, file, hàm và đoạn văn bản dành cho agent giữ nguyên tiếng Anh vì skill của agent viết bằng tiếng Anh.

Nhãn bằng chứng dùng trong tài liệu:

- **[chạy]**: tác giả spec đã chạy lệnh và thấy kết quả (mục 3.9, phụ lục A).
- **[đọc]**: đọc từ mã nguồn hoặc tài liệu của repo, chưa chạy.
- **[tuyên bố]**: lời của dự án open-code-review (README, tài liệu), chưa kiểm chứng.
- **GIẢ ĐỊNH**: quyết định tạm của spec, có thể đảo ngược (mục 9).

## 1. Tóm tắt

Hiện nay code do agent tạo ra đi qua một Reviewer (một agent LLM, skill `sdlc-code-review`) rồi một QA (một agent LLM, skill `sdlc-qa-verification`) trước khi QA đẩy commit lên `main`. Verdict của hai bước này là văn bản trong comment. Server chỉ đọc việc đổi status, không đọc verdict. Không có kiểm tra xác định nào gắn verdict với commit sẽ vào `main`, và không có bằng chứng xác định rằng mọi file đổi đã được xem.

Đề xuất: thêm một **Verify pass** dùng open-code-review (OCR, Apache-2.0) làm công cụ chọn file và giải rule; lệnh `check` của ta đối chiếu coverage với kết quả của OCR. Verify pass chạy bên trong bước `in_review` hiện có, tạo một bản ghi `verification` gắn với đúng commit, và QA kiểm tra bản ghi đó ngay trước khi land. Không thêm status, role, bảng hay mã server. Không thay Reviewer hay QA.

**(cập nhật 2026-12-05: chỉ còn một chế độ, delegate.)** OCR không có đường chạy pipeline review qua runtime CLI của Delegora (mục 3.10), và người vận hành không có endpoint LLM bên ngoài (Q1 đã chốt). Vì vậy Verify pass chỉ dùng chế độ delegation của OCR: OCR chọn file, giải rule, và `run` không gọi LLM; phần review do chính agent Reviewer làm bằng runtime, model và effort đang được cấu hình cho agent đó trong workspace (Q4 đã chốt). Spec không đặt, không hardcode, không suy đoán giá trị nào; `run` chỉ đọc cấu hình hiện có để ghi vào bản ghi (mục 6.2a). Hệ quả cần nói thẳng: lớp này **không** thêm độc lập về model và không thêm nguồn phát hiện mới; nó thêm coverage xác định theo file, rule theo ngôn ngữ, toàn vẹn rule và bản ghi gắn commit. Chế độ native của OCR (OCR tự gọi endpoint HTTP) và adapter proxy tới runtime CLI nằm ở mục "ngoài phạm vi" (4.3).

Không chọn thay thế review/QA bằng OCR, vì OCR chỉ review diff: không có bảng tiêu chí chấp nhận, không chạy hệ thống, không land, và dự án tự nhận recall thấp hơn agent đa dụng. Nếu rà soát bảo mật không chấp nhận chạy binary ngoài, hoặc S7 cho thấy phần OCR (bộ lọc file, rule, preview) không thêm gì so với tự viết, chọn phương án C (mục 5).

## 2. Hiện trạng

Tất cả mục này **[đọc]** từ repo trừ khi ghi khác. Điểm không chắc chắn nằm ở mục 2.6.

### 2.1 Các bước review và QA

Squad: `catalog/squads/sdlc_greenfield` (workflow `sdlc_auto`) và `catalog/squads/sdlc_maintenance` (không khai báo `workflow`; xem 2.6). Vai trò sinh từ agent template trong `catalog/agents/`.

| Bước | Status | Vai trò | Skill | Đầu vào | Verdict và nơi ghi | Chuyển status |
| --- | --- | --- | --- | --- | --- | --- |
| Plan review | `plan_review` | Reviewer | `sdlc-code-review` | Tài liệu kế hoạch | PASS, CONCERNS, FAIL; comment | PASS: `stage_done`. Còn lại: `blocked` |
| Build | `todo`, `in_progress` | Developer (maintenance: Bug Fixer) | `sdlc-development`, `sdlc-bug-fix` | Story, epic, AC | Commit trên nhánh đã push; comment handoff có commit id và nhánh | `in_review` |
| Code review | `in_review` | Reviewer | `sdlc-code-review` (chạy `bmad-code-review`) | AC, spec, ADR, diff, bằng chứng của tác giả | PASS, PASS_WITH_CONDITIONS, REQUEST_CHANGES, BLOCKED; comment, có bảng coverage theo AC | `qa`, hoặc về `in_progress` |
| QA | `qa` | QA Tester | `sdlc-qa-verification`, `ui-e2e` | Commit đã push | GO, CONDITIONAL GO, NO GO; comment | `done`, hoặc về `in_progress`; sau GO: `SDLC_ROLE=qa git push origin <commit>:main` |
| Security | `security_review` | Security Reviewer | `sdlc-security-review` | Thay đổi High-risk hoặc cả sản phẩm | PASS, PASS_WITH_CONDITIONS, FAIL, NO_GO; comment | `stage_done` hoặc `blocked` |

Lead (`sdlc-squad-lead`) tạo issue, xếp hàng, đọc báo cáo, và với thay đổi High-risk tạo thêm một issue Reviewer "second opinion": một lượt chạy mới của cùng member Reviewer, không thấy verdict đầu.

### 2.2 Đường đi của code

Không có pull request. Code đi theo đường này:

1. Developer commit trong thư mục project (`local_directory`, chế độ `in_place` hoặc `worktree`), rồi `git push origin HEAD:<nhánh của mình>`, và ghi commit id cùng nhánh vào handoff (`sdlc-delivery-core`, mục "The state of the workspace is never a stop").
2. Reviewer đọc diff của khoảng commit đó và chạy lại các check quyết định verdict.
3. QA kiểm tra đúng commit đó, rồi fast-forward `main` tới đúng commit đó (`sdlc-qa-verification`, mục "Landing").
4. Lead đọc báo cáo của issue và mở các file và bằng chứng mà báo cáo nêu (`sdlc-squad-lead` Step 6); không có bước nào của Lead so báo cáo với diff một cách có hệ thống.

Chứng cứ vận hành: `docs/engineering/sdlc-harness-calibration.md` mục 5.7, 5.10, 5.11.

### 2.3 Gate hiện có

| Gate | Chặn gì | Cách thực thi | Giới hạn |
| --- | --- | --- | --- |
| `reworkReturnLimit = 3` (`server/internal/handler/issue_workflow_entry.go`) | Lần trả lại thứ ba từ review hoặc QA về `in_progress` | Server, tự chuyển thành `blocked` class `rework-loop` | Chỉ đếm số lần trả lại, không xét nội dung |
| `guard-push.sh` (`catalog/skills/builtin/sdlc-harness/scripts`) | Push lên `main` khi không có `SDLC_ROLE=qa` | Git pre-push hook trong clone | Dựa vào biến môi trường; `--no-verify` bỏ qua; kiểm tra phía remote "không do skill này cài" |
| `check-harness --quick` | Developer bắt đầu code khi harness hỏng | Script trong skill, luật prose | Không xét chất lượng thay đổi |
| `harness-metrics.mjs --lint-report` | Báo cáo cuối của Lead nói "xong" khi còn issue chưa xong | Script, luật prose | Không xét code |
| "The checks are not part of the change" (`sdlc-delivery-core`) | Thay đổi sửa check để tự qua | Prose; Reviewer và QA so với base | Ghi rõ "Enforced by: prose" |

Server không có mã nào đọc verdict: tìm `REQUEST_CHANGES`, `PASS_WITH_CONDITIONS`, `NO GO` trong `server/`, `packages/`, `apps/` chỉ thấy `packages/core/squads/sdlc-previous-texts.ts`. Không gate nào bắt buộc "bản ghi review này thuộc đúng commit sắp vào `main`".

### 2.4 Điểm yếu quan sát được

| # | Điểm yếu | Bằng chứng |
| --- | --- | --- |
| W1 | Mức xem xét hoàn toàn do một agent LLM tự giữ. Bảng coverage theo AC, không theo file; không có nơi nào liệt kê mọi file đổi kèm trạng thái đã xem hay bỏ qua | `sdlc-code-review/SKILL.md` mục Workflow bước 3 |
| W2 | "Độc lập" nghĩa là một lượt chạy khác hoặc một member khác trong cùng squad. Không có gì đảm bảo khác model hay khác quy trình. Second opinion chỉ dành cho High-risk và do Lead tạo | `sdlc-code-review/SKILL.md` ("High-risk changes"); `sdlc-squad-lead/SKILL.md` Step 6 |
| W3 | Verdict là văn bản tự do. Không có bản ghi có cấu trúc gắn verdict với commit, nên QA không kiểm máy được "review này là của commit này" | Mục 2.3 |
| W4 | Chất lượng của Reviewer chưa đo được. Bộ eval chỉ có 2 bug và 1 control | `scripts/sdlc-review-eval/cases.json`, `README.md` ("so no recall rate can be drawn") |
| W5 | Gate tới `main` không xét chất lượng; chỉ xét ai push | `guard-push.sh` |
| W6 | Thêm một bước nữa dễ bị lặp. Pilot đã thấy cùng một commit đi qua hai issue QA (issue Developer và issue QA do Lead tạo) | `sdlc-harness-calibration.md` mục 5.11 ("Phát hiện phụ") |

W6 quyết định một ràng buộc thiết kế: Verify pass **không** là issue hay status mới.

### 2.5 Dữ liệu vào và ra của lớp review hiện tại

Vào: issue, AC, spec hoặc story, ADR, diff của khoảng commit, bằng chứng của tác giả. Ra: một comment có verdict, bảng coverage theo AC, finding (`F-n`, severity, file, dòng, bằng chứng, state), danh sách check đã chạy và chưa chạy. Mỗi finding chặn có `Owner-role`.

### 2.6 Điều chưa biết (không đoán)

- Model, runtime và effort thật của từng agent: cấu hình nằm trong workspace, không nằm trong repo, và spec không đặt giá trị nào (Q4 đã chốt). Vì vậy chưa biết Reviewer và Developer có dùng cùng model hay không; `run` đọc cấu hình của Reviewer lúc chạy và ghi vào bản ghi (6.2a).
- Squad `sdlc_maintenance` có `workflow: null`. Spec giả định project của nó dùng workflow `sdlc_auto`. **Chưa xác nhận (S0, 2026-12-06)**, lý do: môi trường dev đã có không có squad maintenance nào (`delegora squad list --output json` không có squad nào dùng `sdlc_maintenance`), nên không có project để hỏi; ngoài ra `delegora project get <id> --output json` trên cả hai project hiện có trả về object không có trường `workflow_id` (cũng không có `active_workflow_id`), nên dù có project thì lệnh này không trả được trường mà plan S0 mục 3 yêu cầu. Workflow đang gắn nằm ở squad: `delegora squad list --output json` có `active_workflow_id` và `active_workflow_name`.
- Sandbox và mạng của daemon: **đã xác nhận một phần (S0, 2026-12-06)** trên máy dev này (không phải trong tiến trình agent): `curl -sSIL` tới asset `sha256sum.txt` của `alibaba/open-code-review` v1.14.9 trả `200`, tải về được 572 byte, 6 dòng (lưu ở thư mục tạm, đã xóa). Thư mục `~/.delegora/tools/` chưa tồn tại nên `mktemp -d "$HOME/.delegora/tools/.probe.XXXXXX"` lỗi `No such file or directory`; sau khi `mkdir ~/.delegora/tools`, cùng lệnh `mktemp` chạy được, và cả hai thư mục đã được xóa. Kết luận: hàm tải của S1 phải tạo thư mục (`mkdir -p`) trước. Chưa xác nhận: sandbox của từng runtime (claude, codex, kiro) khi agent chạy, và `git fetch origin` từ bản clone.
- Token của agent có gọi được `delegora agent get "$DELEGORA_AGENT_ID" --output json` cho chính nó. **Chưa xác nhận (S0, 2026-12-06)**, lý do: phiên chạy S0 không có `DELEGORA_AGENT_ID` và `DELEGORA_TOKEN` (`[ -n "$DELEGORA_AGENT_ID" ]` cho kết quả rỗng trong tool Bash của runtime kiro), nên không có token agent để thử; `taskDelegoraEnvironment` (`daemon.go`) đặt `DELEGORA_AGENT_ID` bằng `task.AgentID` cho môi trường task, nhưng đó là đọc mã, không phải xác nhận. Runtime claude và codex chưa kiểm. **Đã xác nhận một phần**: `delegora agent get <agent-id> --output json` chạy được bằng đăng nhập người dùng (không phải token agent) trên một agent Reviewer của môi trường dev, mã thoát 0, response có đủ ba trường `runtime_id`, `model`, `thinking_level` và không có `custom_env`. Khi giá trị rỗng, trường vẫn có mặt với chuỗi rỗng `""` (không phải thiếu trường, không phải `null`), đã thấy ở cả trường `model` lẫn `thinking_level`. `run` phải đổi `""` thành `null`. Số lượt agent thật đã dùng: 0.
- Hình dạng JSON thật của `delegora issue comment list --output json`. **Đã xác nhận (S0, 2026-12-06)** bằng `delegora issue comment list <issue> --output json` (chỉ đọc) trên một issue có nhiều comment: kết quả là mảng JSON, mỗi phần tử có `content` (Markdown), `created_at` (RFC3339), `updated_at`, `author_id` và `author_type` (`agent` hoặc `member`; không có trường tên tác giả), `type` (`comment`), `id`, `issue_id`, `parent_id` (`null` cho comment gốc), `source_task_id`, `revision`, `attachments`, `reactions`, và các trường `pinned_*`, `resolved_*`. `check` đọc comment từ stdin nên phải chấp nhận mảng này hoặc từng phần tử, và lấy nội dung ở `content`. Cờ `--compact` bỏ trường null và mảng rỗng.
- Chi phí token và độ trễ thật của lượt Reviewer khi có Verify pass, trên code của Delegora.
- Baseline test: lúc soạn spec, `pnpm --filter @delegora/core exec vitest run squads/sdlc-skills.test.ts` có 2 test đỏ (16 đạt), cả hai khẳng định văn bản cũ của `sdlc-squad-lead` (`Watchdog: read the unblock issue`, `--until-issue <unblock issue>`); skill đã đổi ở commit `88498d25b2` (2026-12-04) mà test chưa đổi. `squads/sdlc-harness-check.test.ts` có 3 test hết giờ 5 giây trên máy này. Cả hai có từ trước và không do spec này.

## 3. open-code-review

Nguồn: kho `alibaba/open-code-review` (đọc 2026-12-05), tag `v1.14.9`.

### 3.1 Là gì

CLI `ocr` bằng Go. Đọc git diff, đưa các file đổi cho một agent LLM có công cụ đọc, và trả về comment theo dòng. Mô tả của dự án: pipeline xác định kết hợp agent LLM. **[tuyên bố]**: nguồn gốc là trợ lý review nội bộ của Alibaba, có benchmark AACR-Bench (200 PR, 10 ngôn ngữ), precision và F1 cao hơn agent đa dụng cùng model, dùng khoảng 1/9 token, recall thấp hơn "có chủ ý".

### 3.2 Kiến trúc **[đọc]** (`pages/src/content/docs/en/architecture.md`, `internal/`)

1. Diff provider: ba chế độ, workspace, `--commit`, `--from/--to` (merge-base tới head, hai đầu được đóng băng thành commit).
2. Bộ lọc file sáu cổng: `binary`, `secret_exclude` (`.env`, `id_rsa`, `.netrc`, không rule nào đưa lại được), `user_exclude`, `user_include`, `unsupported_ext`, `default_path` (file test và thư mục phụ thuộc, build).
3. Gom file liên quan thành nhóm tối đa 10 file bằng một lần gọi LLM chỉ với metadata (không gửi nội dung diff); mỗi nhóm là một sub-agent có ngữ cảnh riêng, chạy song song (mặc định 8).
4. Mỗi sub-agent: pha plan tùy chọn, rồi các vòng review (`--effort` low 1, medium 2, high 3), rồi một lượt lọc comment và một module định vị lại dòng.
5. Sáu công cụ đọc: `file_read`, `file_read_diff`, `file_find`, `code_search`, `code_comment`, `task_done`. Không có công cụ chạy lệnh tùy ý.
6. Rule review: `.opencodereview/rule.json` của project, `~/.opencodereview/rule.json`, cờ `--rule`, và 70 file rule hệ thống theo ngôn ngữ và loại file (`internal/config/rules/rule_docs/`).
7. Manifest của lần chạy (chỉ có ở `ocr review` native; `ocr delegate` không tạo manifest) (`internal/session/manifest.go`): `coverage.selected` bằng hợp rời của `completed`, `reused`, `failed`, `waived`; `coverage.excluded` kèm lý do; `input.resolved_base`, `input.resolved_head`; `execution.model`, `execution.rule_config_sha256`; `terminal_state`.

### 3.3 Chạy, cấu hình, LLM

- Cài: binary release (`opencodereview-<os>-<arch>`, có `sha256sum.txt`), script `install.sh` (có kiểm checksum), hoặc `npm install -g` (có `postinstall` tải binary). Cần Git >= 2.41.
- LLM: pipeline native chỉ gọi LLM qua HTTP (mục 3.10) và đã nằm ngoài phạm vi (4.3). Spec chỉ dùng `ocr delegate preview` và `ocr delegate rule`, không cần cấu hình LLM nào.
- **Delegation mode** (`ocr delegate preview`, `ocr delegate rule`): OCR chỉ chọn file và giải rule, không gọi LLM; agent chủ làm phần review bằng model của mình. Tài liệu nói rõ chế độ này "không chạy pipeline native đầy đủ".
- `--background-file`: nhận AC của thay đổi (tối đa 8.000 ký tự sau khi làm sạch) để review theo yêu cầu.

### 3.4 Đầu ra **[đọc]**

(Tham khảo; đây là đầu ra của `ocr review` native, đã ngoài phạm vi. Verify pass đọc JSON của `ocr delegate`, phụ lục A mục 14.) `--format json`: `status`, `llm`, `summary` (file, token vào, token ra, thời gian), `comments[]` (`path`, `start_line`, `end_line`, `content`, `existing_code`, `suggestion_code`, `category`, `severity`), `warnings`, `manifest`. `severity` là `critical|high|medium|low`; `category` là `bug|security|performance|maintainability|test|style|documentation|other` (định nghĩa công cụ `code_comment`). Ví dụ JSON trong tài liệu không hiện hai trường này; spec dựa vào định nghĩa công cụ. Có thêm `--format sarif`.

Mã thoát: `0` khi review xong hoặc bị bỏ qua, kể cả khi review dừng một phần vì hết ngân sách; `1` khi lỗi nghiêm trọng hoặc lỗi theo nhóm.

### 3.5 Tích hợp CI

`action.yml` (GitHub Action đăng comment inline lên PR, kèm tổng kết), ví dụ cho GitLab, Bitbucket, Gerrit, GitFlic, Codeup. Tất cả giả định có PR hoặc merge request. SDLC Squad không có PR (mục 2.2), nên không dùng được các tích hợp này; dùng trực tiếp CLI trên khoảng commit.

### 3.6 License

Apache-2.0, bản quyền 2026 Alibaba (`LICENSE`). Giấy phép của repo này (Multica License) gồm toàn văn Apache-2.0 cộng điều kiện bổ sung, nên về nguyên tắc nhận mã Apache-2.0 là tương thích. Điều kiện khi dùng:

- Chỉ **gọi** binary phát hành nguyên bản, không sửa, không phân phối lại: không có nghĩa vụ sao chép giấy phép vào sản phẩm; vẫn ghi nguồn và phiên bản trong tài liệu.
- Nếu **đóng gói binary** vào bản phân phối của Delegora hoặc **chép mã, prompt, rule**: phải giữ văn bản Apache-2.0, giữ thông báo bản quyền, ghi rõ file đã sửa, và đưa NOTICE tương ứng (OCR có `NOTICE` riêng cho icon của viewer).
- Đây là phân tích kỹ thuật, không phải ý kiến pháp lý.

### 3.7 Sức khỏe dự án (đo 2026-12-05)

| Chỉ số | Giá trị | Nhãn |
| --- | --- | --- |
| Tuổi | Tạo 2026-05-18, khoảng 6,5 tháng | [chạy] (API công khai) |
| Phát hành | v1.14.0 (2026-11-21) đến v1.14.9 (2026-12-04): gần như mỗi ngày một bản vá | [chạy] |
| Commit 30 ngày | 127, 50 tác giả; tác giả nhiều nhất 33 commit | [chạy] (clone nông 300 commit) |
| Issue và PR | 106 issue mở, 546 issue đã đóng; 205 PR mở (con số 312 "open issues" trên trang repo gồm cả PR) | [chạy] |
| Test | 384 file `_test.go` trên 610 file Go; CI chạy `go test -race`, `govulncheck`, CodeQL | [đọc] |
| Quản trị | Có `GOVERNANCE.md`, `ASSURANCE_CASE.md` (mô hình đe dọa, 7 mối đe dọa) | [đọc] |
| Hiệu quả phát hiện | Chỉ có số của chính dự án | [tuyên bố] |

Nhận định: được bảo trì tích cực và có kỷ luật kiểm thử, nhưng còn trẻ và thay đổi nhanh. Cờ và JSON có thể đổi giữa các bản. Phải ghim phiên bản.

### 3.8 Rủi ro bảo mật khi chạy

| Rủi ro | Đánh giá | Nhãn |
| --- | --- | --- |
| Thực thi code của repo bị review | Không: công cụ của agent chỉ đọc; lệnh ngoài chỉ là `git` với tham số cố định. Ngoại lệ do người dùng tự cấu hình: máy chủ MCP, `api_key_cmd`, lệnh `setup`; các mục này chỉ đọc từ config cấp người dùng, không từ repo bị review | [đọc] (grep `exec.Command`, `internal/mcp`, `cmd/opencodereview/review_cmd.go`) |
| Gửi source ra ngoài | Không từ OCR: `ocr delegate` không gọi LLM (chạy với `OCR_LLM_URL` trỏ cổng đóng vẫn thành công, phụ lục A mục 17). Nội dung diff đi tới nhà cung cấp của runtime Reviewer như mọi lượt review hiện nay. File đường dẫn bí mật (`.env`...) bị OCR loại khỏi danh sách reviewable; nội dung bí mật nằm trong file source vẫn nằm trong diff mà agent đọc | [đọc], [chạy] |
| Quyền cần | Đọc repo; chạy `git`; không cần mạng cho `ocr delegate`; không ghi file nào dưới `HOME` hay `OCR_HOME` (phụ lục A mục 18); telemetry tắt mặc định. Đọc `rule.json` toàn cục ở `HOME` hoặc `OCR_HOME` nếu có (phụ lục A mục 16) | [đọc], [chạy] |
| Prompt injection từ nội dung diff | Không thấy biện pháp được tài liệu hóa (`ASSURANCE_CASE.md` xử lý "phản hồi LLM độc hại", không xử lý nội dung diff có chỉ dẫn). Agent tạo ra code có thể vô tình hoặc cố ý chứa chỉ dẫn | [đọc]; chưa thử |
| Chuỗi cung ứng | Binary tải về; `npm install -g` có `postinstall` | [đọc] |

### 3.9 Đã chạy thử gì

Chỉ phần xác định, không gọi LLM: binary `v1.14.9` tải về thư mục tạm ngoài repo, đối chiếu sha256, chạy với `env -i`, `HOME` riêng, trên một repo git tạm. Ba phát hiện thay đổi thiết kế:

1. **Rule trong nhánh bị review tự tắt được review.** Một commit thêm `.opencodereview/rule.json` có `{"exclude":["**/*"]}` làm `ocr delegate preview` và `ocr review --preview` báo `0 reviewable / 4 total`, mã thoát `0`. Cờ `--rule` đặt ngoài repo **không** vô hiệu hóa `exclude` của file trong cây làm việc. Giảm thiểu đã kiểm: review trong một cây làm việc riêng, nơi thư mục `.opencodereview/` lấy từ base; khi đó 3 trong 4 file reviewable và file rule bị sửa hiện ra như một file đổi bình thường.
2. **File test bị loại mặc định** (`excluded: default_path`), cùng với `README.md` (`unsupported_ext`). Đây đúng là chỗ agent hay làm yếu test. Giảm thiểu đã kiểm: rule `include` đặt trong cây làm việc do ta kiểm soát làm `src/add_test.go` và `README.md` thành reviewable. `Makefile`, `package.json`, `ci.yml`, `.sql` vốn reviewable.
3. **Mã thoát `0` không có nghĩa là đã review.** Preview với 0 file reviewable cũng thoát `0`. Bản ghi của ta phải tự suy ra `NOT_RUN` từ `reviewable_count`.
4. **Danh sách đuôi file được hỗ trợ rộng nhưng không gồm tài liệu** (`.md` bị loại với `unsupported_ext`), và mẫu loại test của OCR theo từng ngôn ngữ (`default_exclude_patterns.json`: `*_test.go`, `*.test.*`, `__tests__`, `testdata`, `fixtures`, `*.snap`, `*.pb.go`...). Vì vậy `run` phải tự sinh rule `include` cho file test và file định nghĩa check.

Chưa chạy: bất kỳ lượt review có mô hình thật nào (không được gọi dịch vụ tính phí, không có endpoint). Vì vậy chưa có số về precision, recall, token, thời gian trên code của Delegora, và chưa biết agent Reviewer có điền đúng gói review hay không (S0).

### 3.10 LLM provider của OCR và runtime của Delegora (bổ sung 2026-12-05)

> (cập nhật 2026-12-05: Q1 đã chốt, không có endpoint LLM bên ngoài. Bản trước của mục này thiết kế hai chế độ, native và delegate, và so sánh bốn đường tích hợp. Chỉ còn delegate; mục này giữ phần nghiên cứu làm lý do loại native và adapter.)

**Kết luận nghiên cứu.**

1. Pipeline native của OCR (`ocr review`, `ocr scan`, `--analysis`) chỉ gọi LLM qua HTTP, nói một trong bốn giao thức. Không có provider kiểu lệnh CLI hay plugin; không thể trỏ nó vào kiro, claude hay codex bằng cấu hình.
2. Cách duy nhất để OCR "chạy bằng runtime của Delegora" là chế độ delegation (`ocr delegate preview`, `ocr delegate rule`): OCR không gọi LLM, agent review bằng model và effort đã cấu hình cho nó.
3. Người vận hành không có endpoint LLM bên ngoài (Q1), nên native bị loại khỏi phạm vi; adapter proxy tới runtime CLI cũng bị loại (bảng cuối mục).

**Căn cứ phía OCR** (tag `v1.14.9`; "mục 13" đến "mục 19" là hàng của phụ lục A):

| Điều khẳng định | Căn cứ | Nhãn |
| --- | --- | --- |
| Chỉ có bốn giao thức HTTP: `anthropic`, `openai` (Chat Completions), `openai-responses`, `anthropic-bedrock`. Một nơi tạo client, một `switch` đóng; ba nơi gọi (review và scan, analysis, `ocr llm test`) | `internal/llm/protocol.go` (`ValidateProtocol`); `internal/llm/client.go` `NewLLMClient` (dòng 517-526) | [đọc], [chạy] (mục 13) |
| `api_key_cmd` và `auth_token_cmd` chỉ lấy credential bằng lệnh, không phải provider LLM | `internal/llm/keycmd.go` | [đọc] |
| Thêm giao thức mới phải sửa `NewLLMClient`; không có gì để import: logic dưới `internal/`, điểm vào `cmd/opencodereview` là `package main` | Chú thích trong `internal/llm/providers.go`; cấu trúc repo | [đọc] |
| `ocr delegate` không dùng `internal/llm`; chạy với `OCR_LLM_*` trỏ cổng đóng và `ANTHROPIC_*` đặt vẫn thành công; không ghi file nào dưới `HOME` hay `OCR_HOME` | `internal/delegate/` (không import `llm`); `skills/open-code-review-delegate/SKILL.md` ("LLM-free on the OCR side") | [đọc], [chạy] (mục 17, 18) |
| `ocr delegate rule` vẫn đọc `rule.json` toàn cục ở `<HOME>/.opencodereview/` hoặc `<OCR_HOME>/` | Chuỗi ưu tiên của `review-rules.md` | [chạy] (mục 16) |
| `--effort` của OCR chỉ là số vòng review của pipeline native, không phải mức suy luận của model | `cli-reference.md`; payload không đổi theo `--effort` | [đọc], [chạy] (mục 13) |

**Căn cứ phía Delegora:**

| Điều khẳng định | Căn cứ | Nhãn |
| --- | --- | --- |
| Mỗi agent có `runtime_id`, `model`, `thinking_level`, `custom_env`, `custom_args` | `server/pkg/db/generated/models.go` (struct `Agent`) | [đọc] |
| Khi nhận task, daemon đưa `model` và `thinking_level` của agent vào `ExecOptions.Model`, `ExecOptions.ThinkingLevel`, rồi vào runtime: claude `--model`, `--effort`; codex `model_reasoning_effort`; kiro effort qua ACP | `server/internal/daemon/daemon.go` (`taskModelSelection`, dựng `ExecOptions` quanh dòng 9537-9571); `claude.go` (`buildClaudeArgs`, dòng 1526-1561); `codex.go` (`applyCodexReasoningEffort`); `kiro.go` | [đọc] |
| API agent trả `runtime_id`, `model`, `thinking_level`; `custom_env` không nằm trong response; `delegora agent get <id> --output json` in response đó | `server/internal/handler/agent.go` (`AgentResponse`); `server/cmd/delegora/cmd_agent.go` (`runAgentGet`) | [đọc]; chưa chạy với token agent |
| Môi trường của run có `DELEGORA_AGENT_ID` | `server/internal/daemon/daemon.go` (`taskDelegoraEnvironment`, dòng 195) | [đọc] |
| Backend sẵn có chạy quyền ghi cố định: claude luôn `--permission-mode bypassPermissions`, kiro luôn `acp --trust-all-tools`, cả hai chặn ghi đè | `claude.go` (`claudeBlockedArgs`), `kiro.go` dòng 142 và `kiroBlockedArgs` | [đọc] |

**Các đường đã loại khỏi phạm vi:**

| Đường | Lý do loại (một dòng) | Mở lại khi |
| --- | --- | --- |
| Native: OCR gọi endpoint HTTP (`OCR_LLM_*` hoặc `--provider`) | Không có endpoint LLM bên ngoài (Q1), và native cần model có tool calling gốc | Có endpoint do người vận hành chọn |
| Adapter: proxy HTTP cục bộ đứng trước runtime CLI | Công việc lớn; backend sẵn có chạy quyền ghi cố định nên không dùng lại nguyên trạng; chi phí, độ trễ và chất lượng tool call qua văn bản chưa kiểm chứng | Có endpoint (cùng điều kiện với native) và plan mục 6 |
| Nhúng OCR như thư viện Go trong daemon hay server | Không có gì để import (`internal/`, `package main`); chỉ còn fork | Không mở lại |

**Kết luận.** Verify pass dùng đúng một chế độ, delegate. Runtime, model và effort của lượt review là cấu hình hiện có của agent Reviewer, mục 6.2a.

## 4. Mục tiêu, phạm vi, ngoài phạm vi

### 4.1 Mục tiêu

1. Mọi thay đổi code của squad có một lần review theo một quy trình có coverage xác định (OCR chọn file và giải rule, `check` đối chiếu), do chính Reviewer thực hiện bằng runtime, model và effort đã cấu hình cho nó (Q4). Spec không thêm độc lập về model; việc đó, nếu cần, là cấu hình agent của người vận hành và nằm ngoài spec.
2. Có bằng chứng xác định rằng mọi file đổi đã được xử lý hoặc được loại với lý do ghi rõ, kể cả file test và định nghĩa check.
3. Verdict review gắn với đúng commit, đọc được bằng máy, và QA kiểm trước khi land.
4. Squad vẫn chạy không cần người. Không thêm bước chờ.

### 4.2 Trong phạm vi

- Review thay đổi code trong `in_review`, gồm route Bug Fixer của squad maintenance.
- Kiểm tra bản ghi ở bước Landing của QA.
- Ghim phiên bản OCR và cách tải có kiểm checksum.
- Mở rộng bộ eval `scripts/sdlc-review-eval` để đo lớp này.

### 4.3 Ngoài phạm vi

- Thay Reviewer, QA, Security hay bước `plan_review`.
- Status, vai trò, agent template hoặc workflow mới; mã server, migration, API, giao diện.
- GitHub Action, PR, SARIF, plugin IDE, session viewer, `ocr scan`, `--analysis`, MCP, tự động sửa code.
- Chặn push ở tầng git hoặc remote (câu hỏi mở, mục 10).
- **Chế độ native của OCR** (OCR tự gọi endpoint HTTP) và **adapter proxy HTTP tới runtime CLI** (cập nhật 2026-12-05): loại khỏi phạm vi vì không có endpoint LLM bên ngoài (Q1); chỉ mở lại khi có endpoint (mục 3.10, plan mục 6).
- Review tài liệu kế hoạch.

## 5. Phương án và quyết định

| Tiêu chí | A. Lớp độc lập thêm vào, engine OCR | B. Thay review/QA bằng OCR | C. Tự xây, chỉ mượn ý tưởng |
| --- | --- | --- | --- |
| Chất lượng kỳ vọng | Thêm coverage xác định theo file, rule theo ngôn ngữ (70 file rule của OCR), toàn vẹn rule và bản ghi gắn commit. Không thêm nguồn phát hiện hay model độc lập: phần review vẫn do Reviewer làm bằng cấu hình hiện có của nó. Cộng với Reviewer hiện tại nên recall của hợp không thấp hơn hôm nay. Hiệu quả thật **chưa đo** | Giảm. OCR chỉ review diff: không bảng AC, không chạy hệ thống, không land, không so check với base. Dự án tự nhận recall thấp hơn agent đa dụng | Không thêm sức phát hiện (cùng LLM, cùng agent). Thêm kỷ luật: coverage theo file, finding có neo dòng, bản ghi gắn commit |
| Chi phí LLM, độ trễ | Lượt Reviewer dài hơn (đọc gói review, review từng file, điền bản ghi); không thêm nguồn chi tiêu hay endpoint. Chưa đo. Số liệu "1/9 token" của dự án áp dụng cho pipeline native, không áp dụng cho delegate | Thay chứ không cộng, nhưng mất phần QA chạy thật | Không tăng chi phí LLM |
| Phụ thuộc ngoài | Binary Go 62 MB, dự án 6,5 tháng tuổi, phát hành hằng ngày; ghim phiên bản. Không cần endpoint hay credential | Như A, và squad không còn chạy được nếu OCR hỏng | Không |
| Bảo mật, license | Apache-2.0, tương thích. `ocr delegate` không gửi gì ra ngoài và không chạy code repo. Phải xử lý rule trong nhánh và rule toàn cục (3.9, 6.2a) | Như A | Không phụ thuộc. Chép rule hay prompt thì phải giữ ghi công Apache-2.0 |
| Automation first | Chạy không người, không cần credential mới. Thiếu binary thì `NOT_RUN`, squad đi tiếp (trừ High-risk, Q3) | Như A, nhưng đổi workflow đang chạy của mọi squad | Chạy không người, không cần credential mới |
| Khả năng test | Wrapper test xác định bằng `ocr` giả, không cần LLM. Hiệu quả đo bằng eval có sẵn | Phải viết lại test workflow và skill | Test xác định đầy đủ |
| Chi phí bảo trì | Nâng bản ghim, theo dõi đổi cờ và JSON | Cao: viết lại bước, skill, test, upgrade | Tự gánh phân tích diff, bộ lọc, neo dòng, rule theo ngôn ngữ |
| Rủi ro merge upstream | Thấp: mọi thay đổi trong `catalog/` (upstream không có thư mục này, đã kiểm `git ls-tree upstream/main`) | Trung bình: sửa `catalog/workflows` và có thể `server/internal/issueworkflow` | Thấp, như A |

**Khuyến nghị: A, thu hẹp như mục 6.**

Lý do:

1. A và C cho cùng loại lợi ích sau khi bỏ native: coverage xác định, rule và bản ghi gắn commit, không thêm sức phát hiện hay độc lập về model. A khác C ở chỗ dùng sẵn bộ lọc file sáu cổng, 70 file rule theo ngôn ngữ và JSON preview của OCR thay vì tự viết; đổi lại phụ thuộc một binary ngoài. S7 đo xem phần đó có đáng không.
2. A cộng thêm chứ không thay, nên không làm giảm mức đảm bảo hiện có. B làm giảm.
3. Rủi ro của A được chặn bằng thiết kế: ghim phiên bản và checksum, chạy trong bản clone riêng, cô lập `HOME` và `OCR_HOME`, `check` tự suy ra coverage từ preview và diff, và không cần endpoint để hoạt động.
4. Phần xác định của A (clone riêng, rule từ base, include test, bản ghi, `check`) dùng nguyên cho C. Rút về C chỉ thay lời gọi engine, không làm lại.

> (cập nhật 2026-12-05: Q1 đã chốt, không có endpoint LLM bên ngoài. Phương án A giữ nguyên nhưng chỉ còn chế độ delegate; native loại khỏi phạm vi, mục 3.10. Hệ quả được nêu ở mục 1: A bây giờ gần C về tác dụng.)

**Điều kiện chọn C thay A** (bất kỳ một điều kiện đủ):

- S7 cho thấy phần OCR (bộ lọc file, rule, preview) không thêm gì so với tự viết tương đương, hoặc tự viết rẻ hơn bảo trì một binary ngoài.
- Đo ở bước S7 của plan cho thấy precision sau triage thấp hoặc chi phí và độ trễ vượt ngưỡng ở mục 9 (GIẢ ĐỊNH A-6).
- Rà soát bảo mật không chấp nhận chạy binary bên ngoài trên máy daemon.
- OCR đổi giấy phép hoặc ngừng bảo trì.

Phương án B không có điều kiện nào hợp lý để chọn.

## 6. Thiết kế

### 6.1 Vị trí trong luồng

```
Developer: commit, git push origin HEAD:<nhánh>, handoff nêu <commit> và <nhánh>
  |
  v  status in_review: Reviewer (như hiện nay, thêm bước 3)
  1. Đọc AC, ADR, quy tắc repo.
  2. Chạy bmad-code-review (giữ nguyên).
  3. VERIFY PASS:
       node <skill>/scripts/verify-change.mjs run --repo <project dir> --commit <commit> --criteria <file AC>
       -> bản clone cục bộ riêng tại <commit>; .opencodereview/ lấy từ base; include test và check
       -> ocr delegate preview và ocr delegate rule (không LLM)
       -> review-pack.json và bản ghi verification (status PENDING); ghi cấu hình agent đang chạy (6.2a)
  3b. Reviewer review từng file reviewable theo gói, bằng runtime, model, effort đã cấu hình cho nó,
      và điền files[] (reviewed hoặc skipped kèm lý do) và findings[] vào bản ghi.
  4. Reviewer triage từng finding critical/high: giữ open, hoặc false-positive kèm bằng chứng file:dòng.
  5. Bảng coverage theo AC, check đã chạy, verdict (luật ở 6.4).
  6. Một comment: verdict, bảng coverage, finding, và khối ```verification``` nguyên văn.
  |
  v  status qa: QA (như hiện nay, thêm một lệnh trước Landing)
       node <skill>/scripts/verify-change.mjs check --repo <project dir> --commit <commit> < comment
       exit khác 0 -> NO GO (hoặc block theo class)
       exit 0 -> Landing như cũ
```

Không thêm issue, status hay vai trò. Reviewer và QA đã được đánh thức đúng trên issue Developer, nên không tạo thêm lần QA hay review lặp (W6).

### 6.2 Dữ liệu vào và ra

`run`:

- Vào: `--repo` (thư mục project), `--commit` (head), `--criteria` (AC, file Markdown, tối đa 8.000 ký tự sau làm sạch, giới hạn của `--background-file`), tùy chọn `--base` (mặc định `git merge-base origin/main <commit>` sau `git fetch origin` trong bản clone), tùy chọn `--ocr <đường dẫn binary>` (mặc định: binary ghim trong `~/.delegora/tools/ocr/<version>/`, tải về nếu thiếu), tệp ghim `ocr-pin.json`. Biến môi trường chỉ đọc `DELEGORA_AGENT_ID` (6.2a). Spec này không thêm biến môi trường `DELEGORA_*` nào và không cần biến LLM nào.
- Ra: `verification.json` và `review-pack.json` trong thư mục đầu ra của lượt chạy (giữ lại cho Reviewer; khác thư mục làm việc tạm chứa bản clone, `HOME`, `OCR_HOME` mà `run` xóa khi xong), in đường dẫn và một dòng tóm tắt. Mã thoát `0` khi đã ghi được bản ghi (kể cả `NOT_RUN`, `PENDING`: trạng thái là dữ liệu), `1` lỗi nội bộ, `2` sai tham số.

`check`:

- Vào: comment (stdin) hoặc file chứa khối `verification`, `--commit`, và `--repo` (để đối chiếu `files` và hunk với `git diff <base>..<commit>`).
- Ra: `PASS` hoặc `FAIL` kèm danh sách lý do. Mã thoát `0` khi PASS, `1` khi FAIL, `2` sai tham số.

### 6.2a Chế độ delegate và cấu hình runtime, model, effort của agent (cập nhật 2026-12-05)

> (cập nhật 2026-12-05: chỉ còn một chế độ. Bỏ `--mode`, `--reasoning-effort`, `OCR_LLM_*`, cấu hình provider theo vai trò và việc lọc `ANTHROPIC_*`. Q1 và Q4 đã chốt.)

**Luồng của `run`** (không gọi LLM):

1. Tạo bản clone riêng và đặt rule từ base như 6.6 (C1, C2), rồi gọi `ocr delegate preview --format json --from <base> --to <commit>` và `ocr delegate rule --format json ... <đường dẫn>` trong bản clone.
2. Ghi `review-pack.json` (danh sách `reviewable_files`, `excluded_files` kèm lý do, các nhóm rule, lệnh `git -C <project> --no-pager diff --no-ext-diff --no-textconv --no-color <merge_base>..<commit> -- <path>` cho từng file, chạy trong thư mục project, chỉ đọc, theo commit nên không phụ thuộc cây làm việc; AC) và `verification.json` với `status: PENDING`, mỗi file reviewable có `state: pending`.
3. Reviewer review từng file theo rule nhóm bằng cấu hình hiện có của nó, đặt `state` là `reviewed` hoặc `skipped` kèm lý do, và thêm finding. Khai báo coverage là việc của agent; OCR không thực thi nó trong chế độ này.
4. `check` tính trạng thái hiệu lực từ bản ghi, preview và diff (bảng 6.4).

**Quyết định Q4: dùng cấu hình hiện có của agent.**

- Verify pass không đặt, không hardcode, không suy đoán runtime, model hay effort. Không có biến môi trường, cờ hay hằng nào trong script chứa tên model hay mức effort.
- Reviewer chạy lượt review bằng cấu hình mà Delegora đã gắn cho agent Reviewer: daemon đọc `runtime_id`, `model`, `thinking_level` của agent khi nhận task và đưa vào runtime (3.10). Muốn đổi các giá trị đó thì đổi ở phần quản lý agent của Delegora; việc đó ngoài spec này.
- Các agent khác: QA chỉ chạy `check` (script, không LLM) và chạy bằng cấu hình của chính QA; Security không dùng Verify pass; lượt second opinion của High-risk là một lượt chạy mới của cùng Reviewer nên dùng cùng cấu hình. Spec không tạo agent hay vai trò mới.
- `run` **đọc** cấu hình, chỉ để ghi vào bản ghi và phục vụ đối chiếu về sau: `delegora agent get "$DELEGORA_AGENT_ID" --output json`, lấy `runtime_id`, `model`, `thinking_level` thành `reviewer.runtimeId`, `reviewer.model`, `reviewer.thinkingLevel`. Trường rỗng ghi `null` (nghĩa là agent dùng mặc định của runtime; không điền giá trị suy đoán). Không đọc được (lệnh lỗi, thiếu `DELEGORA_AGENT_ID`, thiếu quyền) thì ghi `reviewer: null` và `run` vẫn tạo bản ghi. Giá trị này không tham gia quyết định `status`.
- `run` không đọc `custom_env` (không có trong response) và không in biến môi trường.

**Môi trường của `ocr`.** `ocr delegate` không dùng endpoint, nên không cần `OCR_LLM_*` hay `ANTHROPIC_*`, và cũng không cần lọc chúng: kết quả không đổi khi chúng được đặt (phụ lục A mục 17). Việc cô lập `HOME` và `OCR_HOME` thì **vẫn cần**: `ocr delegate rule` đọc `rule.json` toàn cục ở `<HOME>/.opencodereview/` hoặc `<OCR_HOME>/` và dùng làm rule cho mọi project (phụ lục A mục 16). Môi trường con của `ocr` chỉ gồm `PATH`, `HOME` và `OCR_HOME` là thư mục tạm riêng, rỗng, bị xóa sau lượt chạy. Nhờ vậy rule toàn cục trên máy daemon không đổi kết quả, và không biến nhạy cảm nào của agent (ví dụ `DELEGORA_TOKEN`) sang tiến trình con.

### 6.3 Bản ghi `verification` (schema 1)

```
{
  "schema": 1,
  "commit": "<40 hex>", "base": "<40 hex>",
  "status": "CLEAN | FINDINGS | INCOMPLETE | NOT_RUN | PENDING",
  "reason": "<một dòng; bắt buộc khi INCOMPLETE hoặc NOT_RUN, nêu Blocker-class tooling|environment>",
  "engine": { "name": "open-code-review", "version": "1.14.9", "mode": "delegate", "ruleConfigSha256": "..." },
  "reviewer": { "runtimeId": "<id> | null", "model": "<giá trị đã cấu hình> | null", "thinkingLevel": "<giá trị đã cấu hình> | null" },
  "files": [ { "path": "...", "state": "pending | reviewed | skipped | excluded", "reason": "bắt buộc khi skipped hoặc excluded" } ],
  "findings": [ { "id": "V-1", "path": "...", "startLine": 0, "endLine": 0,
                  "severity": "critical|high|medium|low",
                  "category": "bug|security|performance|maintainability|test|style|documentation|other",
                  "summary": "...", "existingCode": "...",
                  "state": "open | false-positive | accepted-risk | waived",
                  "preExisting": false, "evidence": "file:line và lý do", "ownerWaiver": "O-<n>",
                  "ownerRole": "developer" } ]
}
```

Quy tắc dữ liệu: không lưu token, biến môi trường hay nội dung `thinking`. `commit` và `base` là SHA đã giải trong bản clone. `engine.ruleConfigSha256` là sha256 của `rule.json` mà `run` đặt trong bản clone (rule của base cộng các `include`). `reviewer` chỉ để đối chiếu; `null` nghĩa là mặc định của runtime hoặc không đọc được, không phải giá trị mặc định do spec đặt. Giá trị `severity` và `category` dùng cùng bảng với OCR (3.4). State dùng lại bộ state của `sdlc-code-review` (`open`, `accepted-risk`, `waived`, `false-positive`, và cờ `preExisting`); không tạo vòng đời mới.

### 6.4 Verdict và luật chặn

`run` đặt `status` ban đầu và `check` tính lại trạng thái hiệu lực sau khi Reviewer điền, cùng một bảng luật xác định:

| status | Điều kiện |
| --- | --- |
| `NOT_RUN` | `run` đặt. Không có binary đúng bản ghim (và không tải được); hoặc `ocr delegate` thoát khác 0 hay trả `schema_version` khác `"1"`; hoặc không có gì trong phạm vi: diff không rỗng, `reviewable_count` bằng 0, và có file đổi không phải tài liệu (`.md`, `.txt`, `.rst`), không phải binary, không bị `secret_exclude` (ví dụ code của một ngôn ngữ OCR không hỗ trợ). `reason` nêu lý do |
| `PENDING` | `run` đặt. Đã phát gói review, Reviewer chưa điền. `check` coi `PENDING` là FAIL |
| `INCOMPLETE` | `check` tính. Còn file `pending`; file `skipped` hay `excluded` thiếu `reason`; hoặc file reviewable của preview thiếu trong `files`. Finding có `startLine`, `endLine` ngoài hunk phía mới của file làm `check` FAIL (finding không hợp lệ) và không đổi `status` |
| `FINDINGS` | Đủ coverage và có ít nhất một finding `critical` hoặc `high` (bất kể state) |
| `CLEAN` | Đủ coverage, không có finding `critical` hay `high` (finding `medium`, `low` được liệt kê, không chặn). Diff chỉ gồm tài liệu, binary hoặc file bí mật: `run` đặt `CLEAN` ngay, `reason` ghi "no reviewable code files", các file đó vẫn nằm trong `files` |

Finding **chặn** khi: `severity` là `critical` hoặc `high`, `state` là `open`, `preExisting` là false.

`run` thêm một finding tổng hợp `high`, `ownerRole: architect`, khi diff sửa `.opencodereview/**`: đây là định nghĩa check, nên theo `sdlc-delivery-core` ("The checks are not part of the change") thay đổi đó bị hoàn nguyên trừ khi Architect có ruling.

Reviewer (`sdlc-code-review`):

- Phải chạy `run` trước khi cho verdict, phải điền bản ghi (`files`, `findings`) trước khi chạy `check`, và dán nguyên văn bản ghi.
- Không cho `PASS` hay `PASS_WITH_CONDITIONS` khi còn finding chặn, hoặc khi `status` là `INCOMPLETE`.
- Đóng một finding bằng `false-positive` chỉ khi ghi `evidence` có file và dòng đã mở. Không đóng theo lời tác giả (luật hiện có). `accepted-risk` và `waived` chỉ khi có `Owner waiver O-<n>` trong `docs/sdlc/rulings.md`.
- `NOT_RUN`: nêu lý do và Blocker-class, tiếp tục review như hôm nay, ghi "Verify pass: not verified" ở mục Remaining.

QA (`sdlc-qa-verification`), ngay trước Landing, chạy `check --commit <commit>`:

| Tình huống | Hành động của QA |
| --- | --- |
| `check` PASS | Land như cũ |
| `check` FAIL vì finding chặn còn open, `INCOMPLETE`, hoặc bản ghi của commit khác (cũ) | NO GO, nêu lý do; finding chặn cho `Owner-role` như hiện nay |
| Không có bản ghi, hoặc `NOT_RUN`, thay đổi không phải High-risk | Land như cũ; ghi "Verify pass not run" vào Remaining và release conditions |
| Không có bản ghi, hoặc `NOT_RUN`, thay đổi **High-risk** (auth, tiền, migration hay xóa dữ liệu, hợp đồng công khai, kiểm soát bảo mật, release production) | Block với class `tooling` (thiếu binary hay công cụ); Lead định tuyến như mọi blocker |

Quy tắc ngoại lệ này là hậu quả của việc **không** có cờ cấu hình: lớp chỉ chặn khi nó đang hoạt động, và chặn bắt buộc khi rủi ro cao. Đây là chỗ cần xác nhận ở câu hỏi Q3.

Bất đồng giữa Verify pass và Reviewer giữ nguyên luật hiện có: hiển thị cả hai, không lấy trung bình. Mọi finding Reviewer đóng bằng `false-positive` nằm trong bản ghi, nên QA và Lead thấy được.

### 6.5 Cách gắn vào SDLC Squad

Mọi thay đổi nằm trong thư mục skill, được đồng bộ vào workspace bằng cơ chế import skill hiện có (`importBuiltinSkills`, `scripts/upgrade-sdlc-squad.mjs`; nội dung khác bản built-in thì cập nhật).

| File | Thay đổi |
| --- | --- |
| `catalog/skills/builtin/sdlc-code-review/SKILL.md` | Thêm bước Verify pass, luật verdict (6.4), mục Report, Self-check |
| `catalog/skills/builtin/sdlc-code-review/scripts/verify-change.mjs` | Mới: lệnh `run` và `check` |
| `catalog/skills/builtin/sdlc-code-review/scripts/ocr-pin.json` | Mới: phiên bản, URL và sha256 theo nền tảng, license |
| `catalog/skills/builtin/sdlc-qa-verification/SKILL.md` | Thêm lệnh `check` ở Mode 2 bước 8 và mục Landing |
| `catalog/skills/builtin/sdlc-squad-lead/SKILL.md` | Một dòng ở Step 6 (High-risk cần bản ghi) và một dòng trong báo cáo cuối (số bản ghi, số `NOT_RUN`) |
| `catalog/skills/builtin/sdlc-delivery-core/SKILL.md` | Một dòng: `.opencodereview/rule.json` là định nghĩa check |
| `catalog/skills/builtin/sdlc-code-review/template.json` | Nâng `version` |
| `packages/core/squads/sdlc-verify-change.test.ts` | Mới: test của script |
| `packages/core/squads/sdlc-skills.test.ts` | Thêm khẳng định về luật mới |
| `scripts/sdlc-review-eval/` | Thêm case, đo hai nhánh: Reviewer một mình và Reviewer cộng Verify pass |

Không đổi: `catalog/workflows/`, `catalog/squads/*/roles/`, `catalog/agents/`, mọi mã `server/`, `packages/views`, `apps/`. Vì vậy không cần thêm mục vào `sdlc-previous-texts.ts` (file này chỉ giữ văn bản agent, squad, bước workflow) và không đụng bản dịch.

### 6.6 Kiểm soát bảo mật

| # | Kiểm soát | Cách |
| --- | --- | --- |
| C1 | Không chạy code repo; không sửa project | `run` tạo bản clone riêng (`git clone --local --no-checkout` rồi checkout detached tại `<commit>`) trong thư mục tạm; không ghi vào thư mục project, ref hay index. `git fetch origin` chạy **trong bản clone**, sau khi đặt URL `origin` của clone bằng URL `origin` của project, nên không đổi ref theo dõi của project. Cấu hình git là của clone cục bộ, không phải của nhánh |
| C2 | Rule không do thay đổi quyết định | Trong clone, xóa `.opencodereview/` của nhánh rồi đặt `rule.json` lấy từ `<base>` (nếu có) cộng rule `include` do `run` sinh cho file test và file định nghĩa check (3.9, phát hiện 1 và 2). Diff có sửa `.opencodereview/**` thì thêm finding chặn |
| C3 | Không rò credential; rule toàn cục không đổi kết quả | Môi trường con của `ocr` chỉ có `PATH`, `HOME`, `OCR_HOME`; `HOME` và `OCR_HOME` là thư mục tạm riêng, rỗng, tuyệt đối (`OCR_HOME` bắt buộc tuyệt đối), xóa sau lượt chạy. Lý do: `ocr delegate rule` đọc `rule.json` toàn cục ở `HOME` hoặc `OCR_HOME` (phụ lục A mục 16), và môi trường của agent chứa `DELEGORA_TOKEN`. Không cần lọc `ANTHROPIC_*` hay `OCR_LLM_*`: `ocr delegate` bỏ qua chúng (phụ lục A mục 17). `run` không in biến môi trường; bản ghi không chứa token |
| C4 | Chuỗi cung ứng | Ghim `version` và sha256 theo nền tảng **trong repo này** (mạnh hơn `sha256sum.txt` cùng nguồn tải); không dùng `npm install -g`; từ chối binary có `--version` khác bản ghim |
| C5 | Giới hạn chi phí và thời gian | `run` không gọi LLM: timeout tổng 2 phút cho `git` và `ocr delegate` (A-6). Chi phí phần review nằm trong lượt chạy của Reviewer, bị giới hạn bởi giới hạn chạy hiện có của agent (`AgentTimeout` của daemon); spec không thêm trần token (Q2) |
| C6 | Dữ liệu ra ngoài | OCR không gửi gì: `ocr delegate` không gọi LLM. Nội dung diff đi tới nhà cung cấp của runtime Reviewer như mọi lượt review hiện nay. Không bật telemetry. File đường dẫn bí mật bị OCR loại khỏi danh sách; nội dung bí mật nằm trong file source vẫn nằm trong diff mà agent đọc |
| C7 | Prompt injection | Không có biện pháp trong OCR. Giảm thiểu: lớp này chỉ **thêm** vào Reviewer và QA, `INCOMPLETE` do `check` suy ra từ preview và diff chứ không từ lời của Reviewer, và `CLEAN` không thay verdict của Reviewer. Rủi ro còn lại được chấp nhận và ghi ở mục 8 |
| C8 | Lỗi im lặng | Mã thoát `0` của OCR không dùng làm tín hiệu thành công (3.9, phát hiện 3) |

### 6.7 Automation first

Không có bước chờ người mới. Verify pass chỉ cần binary đã ghim, không cần credential hay endpoint. Không còn điều khoản nào của spec yêu cầu người trả lời trước khi bắt đầu: Q1 đến Q4 đã chốt. Mọi giá trị mặc định khác là GIẢ ĐỊNH có nhãn, ghi vào `docs/sdlc/assumptions.md` của project khi áp dụng.

### 6.8 Upstream và license

Toàn bộ thay đổi nằm trong `catalog/`, `packages/core/squads/` và `scripts/`, là phần của fork. `git ls-tree -r upstream/main` không có file nào dưới `catalog/` (đã kiểm), nên không có seam hay conflict khi sync. Mục `catalog` trong `scripts/sync/fork-contract.json` đã kiểm `catalog/skills` không rỗng; PR vẫn chạy `pnpm sync:register --check` để biết có cần đăng ký thêm không. Ghi nguồn OCR (repo, phiên bản, license) trong `ocr-pin.json` và trong tài liệu vận hành.

## 7. Tiêu chí chấp nhận

Mỗi tiêu chí có thể kiểm bằng lệnh. "Test" là `pnpm --filter @delegora/core exec vitest run squads/sdlc-verify-change.test.ts` (dùng `ocr` giả do test sinh, không cần mạng hay LLM, đặt timeout lớn hơn 5 giây vì baseline đã thấy hết giờ).

| ID | Tiêu chí | Kiểm chứng | Bước plan |
| --- | --- | --- | --- |
| AC-1 | `run` từ chối binary có `--version` khác bản ghim; tải binary chỉ khi sha256 khớp `ocr-pin.json`; lỗi cho ra `NOT_RUN` với class `tooling` | Test: binary giả sai version, sai checksum | S1, S4 |
| AC-2 | Chạy `run` không đổi thư mục project: `git status --porcelain`, `git for-each-ref`, `git worktree list` giống trước và sau | Test so sánh trước/sau trên repo tạm có thay đổi chưa commit | S2, S4 |
| AC-3 | Commit thêm `.opencodereview/rule.json` có `exclude: ["**/*"]` vẫn cho `reviewable_count` lớn hơn 0 và sinh finding chặn `ownerRole: architect` | Test với `ocr` giả mô phỏng đọc rule từ cây làm việc; thêm kiểm với `ocr delegate preview` thật khi test đặt biến `OCR_REAL_BIN` (biến chỉ của test, không phải của sản phẩm) | S2, S4 |
| AC-4 | Tập `files` của bản ghi bằng tập `git diff --name-only <base>..<commit>`, mỗi file có `state` và, nếu `skipped` hoặc `excluded`, có `reason`. File test (`*_test.*`, `*.test.*`, `*.spec.*`, `__tests__/`, `tests/`) và file định nghĩa check (`Makefile`, `package.json`, `.github/workflows/*`) có `state` khác `excluded` | Test với `ocr` giả; kiểm lại bằng `ocr delegate preview` thật khi `OCR_REAL_BIN` được đặt | S2, S4 |
| AC-5 | Bảng 6.4: `run` cho `NOT_RUN` khi không có gì trong phạm vi hay `schema_version` lạ, `CLEAN` cho diff chỉ có tài liệu, `PENDING` còn lại; `check` cho `INCOMPLETE`, `FINDINGS`, `CLEAN` theo coverage và severity | Test bảng quyết định với `ocr` giả | S2, S3, S4 |
| AC-6 | `check` FAIL khi `commit` của bản ghi khác `--commit`, khi schema sai, khi còn finding chặn `open`; PASS khi mọi finding chặn đã `false-positive` có `evidence` | Test bảng quyết định | S3, S4 |
| AC-7 | `false-positive` thiếu `evidence`, `accepted-risk` hoặc `waived` thiếu `ownerWaiver` làm `check` FAIL | Test | S3, S4 |
| AC-8 | Giá trị mẫu đặt trong `DELEGORA_TOKEN` của môi trường `run` không xuất hiện trong stdout, stderr, bản ghi, gói review, môi trường con của `ocr` hay file tạm còn lại; thư mục `HOME` và `OCR_HOME` tạm bị xóa | Test tìm chuỗi mẫu; `ocr` giả ghi lại môi trường nhận được | S2, S4 |
| AC-9 | Bản ghi có `engine.version`, `engine.ruleConfigSha256` và `reviewer.{runtimeId, model, thinkingLevel}` lấy từ `delegora agent get`; trường rỗng là `null`; khi lệnh lỗi thì `reviewer` là `null` và `run` vẫn tạo bản ghi | Test với `delegora` giả trên `PATH` | S2, S4 |
| AC-10 | Skill nêu: Reviewer phải chạy `run` và không PASS khi còn finding chặn; QA chạy `check` trước Landing; bảng 6.4 cho High-risk | `sdlc-skills.test.ts` khẳng định các câu then chốt | S5 |
| AC-11 | Không hồi quy: `pnpm catalog:check` ok; không có test đỏ mới so với baseline (2 test đỏ có sẵn ở `sdlc-skills.test.ts`; `sdlc-harness-check.test.ts` có thể hết giờ trên máy chậm); `git diff --name-only` không chứa `catalog/workflows/`, `catalog/squads/*/roles/`, `catalog/agents/`, `server/` | Lệnh ở S9 | S9 |
| AC-12 | Bộ eval có ít nhất 10 case bug và 5 control, `node scripts/sdlc-review-eval/score.mjs --selftest` đạt, và có báo cáo so Reviewer một mình với Reviewer cộng Verify pass trên ba tầng `raw`, `verified`, `final` | Lệnh score; số lượt LLM cần chấp thuận (Q2) | S6, S7 |
| AC-13 | Tuyên bố "Verify pass tăng recall" chỉ vào tài liệu sau khi AC-12 có số; nếu không, tài liệu ghi "chưa đo" | Đọc tài liệu | S7, S8 |
| AC-14 | `pnpm sync:contract` không báo mất tính năng; `pnpm sync:register --check` không liệt kê đường dẫn mới chưa đăng ký | Lệnh | S9 |
| AC-15 | `git diff --check` sạch; tài liệu không chứa tên người, email, host nội bộ, đường dẫn máy, giá, dữ liệu sản xuất | `git diff --check` và `rg` theo danh sách ở S8 | S8 |
| AC-16 | Môi trường con của `ocr` chỉ gồm `PATH`, `HOME`, `OCR_HOME` (hai thư mục tạm tuyệt đối). Một `rule.json` toàn cục đặt trong `HOME` thật hoặc `OCR_HOME` thật của `run` không đổi rule mà gói review nhận (nguồn rule không là `global`) | Test: `ocr` giả ghi lại môi trường; thêm kiểm với `ocr delegate rule` thật khi `OCR_REAL_BIN` được đặt | S2, S4 |
| AC-17 | `check` FAIL khi còn file `pending`, khi file reviewable của preview thiếu trong `files`, khi `skipped` thiếu lý do, khi finding nằm ngoài hunk phía mới của file; PASS khi mọi file là `reviewed` hoặc `skipped` có lý do và không còn finding chặn open | Test bảng quyết định trên repo tạm | S3, S4 |
| AC-18 | (Đã loại 2026-12-05: chỉ dành cho chế độ native, mục 4.3.) Thay bằng AC-19 | | |
| AC-19 | Không có giá trị runtime, model hay effort nào được hardcode: `rg -n -i "claude-|gpt-|gemini|opus|sonnet|haiku|reasoning_effort|--effort|--model" catalog/skills/builtin/sdlc-code-review/scripts` không có kết quả; skill không nêu tên model hay mức effort | `rg` ở lệnh bên cạnh và test của `sdlc-skills.test.ts` | S2, S5 |

## 8. Rủi ro và cách giảm

| # | Rủi ro | Khả năng và hậu quả | Giảm thiểu |
| --- | --- | --- | --- |
| R1 | False positive tạo vòng trả lại, chạm `rework-loop` | Có thể, tốn lượt agent | Reviewer triage `false-positive` có bằng chứng, nên Developer không phải sửa; chỉ finding `critical` và `high` chặn |
| R2 | Cấu hình hoặc JSON của OCR đổi giữa các bản | Chắc chắn xảy ra theo nhịp phát hành hằng ngày | Ghim bản; `run` kiểm `schema_version` của `ocr delegate` và trả `NOT_RUN` class `tooling` nếu khác bản đã test; nâng bản là một thay đổi riêng có test |
| R3 | Chi phí token và độ trễ vượt dự kiến | Chưa đo | Không thêm nguồn chi tiêu; số liệu đo từ usage của task đã có sẵn trong Delegora ở S7; không đặt trần token (Q2) |
| R4 | Prompt injection làm Reviewer báo "sạch" | Thấp đến vừa; nội dung code do agent viết | Lớp này không phải cổng duy nhất (C7); `check` đối chiếu coverage với preview và diff chứ không với lời Reviewer |
| R5 | Diff gửi ra ngoài ý muốn | Thấp | OCR không gửi gì (`ocr delegate` không gọi LLM). Đường ra duy nhất là nhà cung cấp của runtime Reviewer, như hôm nay |
| R6 | Agent bỏ qua `run` rồi PASS | Có thể (luật là prose) | QA chạy `check`; Lead đếm `NOT_RUN` và thiếu bản ghi trong báo cáo cuối; High-risk bắt buộc |
| R7 | Bản ghi dán sai hoặc sửa tay | Có thể | `check` kiểm schema, `commit`, và ràng buộc state; không chống người cố ý giả mạo (ngoài phạm vi của mối đe dọa agent làm sai, không phải kẻ tấn công) |
| R8 | Thay đổi chạy trong `in_place` với cây làm việc bẩn | Thường xuyên | C1: clone riêng tại commit, không phụ thuộc cây làm việc |
| R9 | Máy daemon không có mạng hoặc không tải được binary | Chưa biết | `NOT_RUN` class `tooling`; người vận hành đặt sẵn binary vào thư mục cache |
| R10 | Eval có quá ít case nên số liệu là giai thoại | Chắc chắn nếu không mở rộng | AC-12 yêu cầu tối thiểu 10 bug, 5 control; README của eval đã ghi ngưỡng này |
| R11 | Verify pass không thêm độc lập về model, và coverage do agent tự khai | Chắc chắn, theo thiết kế (Q1, Q4) | `check` đối chiếu `files` với preview và neo dòng với diff; `reviewer` trong bản ghi cho phép người đọc so với cấu hình Developer; S7 đo xem lớp này có thêm gì so với Reviewer một mình |
| R12 | `delegora agent get` bị từ chối cho token agent, hoặc thiếu trường | Chưa biết (S0) | Ghi `reviewer: null` và đi tiếp; chỉ mất khả năng đối chiếu, không ảnh hưởng `status` |

## 9. Giả định

Mỗi giả định ghi quyết định, lý do, và cách đảo ngược.

| ID | GIẢ ĐỊNH | Lý do | Đảo ngược |
| --- | --- | --- | --- |
| A-1 | Chỉ có một chế độ: **delegate** (đổi 2026-12-05: bỏ native) | Q1: không có endpoint LLM bên ngoài; native cần endpoint HTTP mà runtime CLI không cung cấp (3.10) | Thêm lại native khi có endpoint (plan mục 6) |
| A-2 | Chặn khi `severity` là `critical` hoặc `high` | Khớp bảng `Critical/High: always report` của OCR và luật "Any Critical or High defect still open means NO GO" của QA | Đổi hằng trong `check` |
| A-3 | (Đã loại 2026-12-05: `--effort` của OCR chỉ có ở native. Effort của lượt review là `thinking_level` hiện có của agent, Q4.) | | |
| A-4 | Review khoảng `merge-base(origin/main, commit)..commit` (toàn bộ thay đổi của issue), chạy lại `run` từ đầu sau mỗi lần trả lại | Giống phạm vi "whole change" của Reviewer hiện tại | Chỉ review phần mới sau lần trả lại nếu S7 cho thấy chi phí quá cao |
| A-5 | Không bundle binary OCR vào bản phân phối; tải bản ghim vào thư mục cache cấp người dùng | Tránh nghĩa vụ phân phối lại Apache-2.0 (3.6) | Bundle và thêm NOTICE nếu cần |
| A-6 | Hai ngưỡng: `run` (chỉ `git` và `ocr delegate`, không LLM) có timeout tổng 2 phút; thời gian Verify pass thêm vào lượt Reviewer: trung vị tối đa 10 phút cho thay đổi tới 500 dòng | Ước lượng; chưa có số đo | Đặt lại sau S7 |
| A-7 | Không đặt trần token mới cho Verify pass; chi phí nằm trong giới hạn chạy hiện có của agent Reviewer (`AgentTimeout` của daemon). (Đổi 2026-12-05: bỏ `--max-tokens-budget`, chỉ có ở native) | Không có nguồn chi tiêu mới để đặt trần | Trần chi tiêu thật do Q2 quyết |
| A-8 | Verify pass không thay lượt second opinion của High-risk; hai lớp cùng chạy | Chưa có dữ liệu để bỏ lớp nào | Bỏ lượt second opinion nếu S7 cho thấy trùng lặp |
| A-9 | Project của squad maintenance dùng workflow `sdlc_auto` | Squad không khai báo `workflow` | Kiểm ở S0; nếu sai, spec áp dụng cho workflow thật của nó |
| A-10 | (Đã loại 2026-12-05: tên biến `OCR_LLM_*` chỉ dành cho native.) | | |
| A-11 | Thiếu bản ghi hoặc `NOT_RUN` không chặn thay đổi không phải High-risk (Q3, đã chốt) | Tránh làm mọi squad hiện có dừng ngay khi nâng cấp skill | Nếu người vận hành muốn chặn mọi thay đổi, đổi bảng 6.4 |
| A-12 | (Đã loại 2026-12-05: ánh xạ `reasoning_effort` vào `extra_body` chỉ dành cho native.) | | |
| A-13 | Không có endpoint nên không làm native và không làm adapter proxy HTTP tới runtime CLI | Q1; công việc lớn, backend quyền ghi cố định, chất lượng chưa kiểm chứng (3.10) | Mở lại theo plan mục 6 khi có endpoint |
| A-14 | Token của agent gọi được `delegora agent get "$DELEGORA_AGENT_ID" --output json` cho chính agent đó và thấy `runtime_id`, `model`, `thinking_level` | Đọc mã (`AgentResponse`, `runAgentGet`); chưa chạy với token agent | Kiểm ở S0; nếu sai, `reviewer` luôn `null` và R12 xảy ra |

**Kết quả kiểm S0 (2026-12-06)**

- A-9: **chưa xác nhận**. Môi trường dev không có squad maintenance nên không có project để kiểm, và `delegora project get <id> --output json` không trả `workflow_id` (xem 2.6). GIẢ ĐỊNH: giữ A-9 như cũ cho đến khi có project của squad này; nơi đọc workflow là `active_workflow_id` của squad, không phải của project.
- A-14: **chưa xác nhận với token agent**, vì phiên chạy không có `DELEGORA_AGENT_ID` và `DELEGORA_TOKEN`. Phần đã xác nhận: `delegora agent get <agent-id> --output json` (đăng nhập người dùng) trả `runtime_id`, `model`, `thinking_level`, không có `custom_env`, và trường rỗng là chuỗi rỗng `""`. Phần chưa xác nhận: quyền của token agent, và `DELEGORA_AGENT_ID` trong tool Bash của claude và codex. Nếu token agent không đọc được thì `reviewer` luôn `null` (R12).
- Tên cờ (S0 việc 5): chốt theo spec 6.2, chưa có mã. `run`: `--repo`, `--commit`, `--criteria`, `--base`, `--ocr`. `check`: `--repo`, `--commit`, và đọc comment từ stdin.
- Việc 6 của S0 (lượt delegate trên runtime thật): **đã xác nhận (2026-12-06)** trên một case của bộ eval (commit có hai file đổi, một trong số đó là file `.sh` mới). Agent Reviewer chạy `verify-change.mjs run` (một lượt thử đầu chạy `run` cục bộ, lượt sau do agent chạy) rồi điền `files[].state` cho cả hai file reviewable (`reviewed`), đặt `status` và sáu finding (hai `high`, bốn `medium`). `check` trả đúng `FINDINGS` và lý do hai finding `high` còn mở. Lượt đầu thất bại vì prompt của người chạy không yêu cầu đặt `status`; đó là lỗi của prompt, không phải của agent hay của script. Kiểm bằng bản ghi đã sửa: `check` bắt đúng các lỗi cố ý (file thiếu, `skipped` không có lý do, finding ngoài hunk). Số lượt agent thật đã dùng ở S0: 2 (cùng một case). Hệ quả thiết kế: agent phải đặt `status` (verdict) khi điền bản ghi; spec mục 6.4 chưa nói rõ điều này nên cần ghi lại trong `sdlc-code-review`.
- Nâng cấp squad trên môi trường dev (chạy sau S0): `sdlc_greenfield` đã áp dụng (bốn skill cập nhật, không đổi agent hay workflow); `sdlc_maintenance` không có squad trên workspace dev nên không áp dụng gì.

## 10. Câu hỏi mở

Chỉ gồm những câu mà agent không tự trả lời được từ repo, web hay giả định hợp lý.

**Còn mở:** không còn câu nào.

**Đã chốt (2026-12-05), không còn mở:**

- **Q1. Endpoint LLM bên ngoài.** Người vận hành không có. Hệ quả: bỏ chế độ native và adapter (3.10, 4.3, plan mục 6).
- **Q2. Hạn mức token cho Verify pass.** Không giới hạn. Spec không đặt trần token; chi phí nằm trong giới hạn chạy hiện có của agent (A-7). Đo thật ở S7 vẫn ghi số lượt LLM đã dùng để báo cáo, không phải để xin phép.
- **Q3. Thiếu bản ghi verify thì chặn gì?** Người dùng ủy quyền cho tác giả spec. Quyết định: chỉ chặn thay đổi High-risk; thay đổi khác ghi `NOT_RUN` vào danh sách bàn giao và đi tiếp. Lý do: quy tắc Automation First trong `AGENTS.md`. Bản ghi thiếu thường do lỗi công cụ, không phải lỗi của thay đổi, nên không nên dừng toàn squad vì lý do đó (6.4, A-11).
- **Q4. Runtime, model, effort của Reviewer và các agent của Verify pass.** Dùng đúng cấu hình đang có cho chính các agent đó trong workspace. Không đặt giá trị mặc định mới, không hardcode, không suy đoán; `run` chỉ đọc cấu hình hiện có để ghi vào bản ghi (6.2a, AC-19).

Các câu còn lại (chặn ở tầng git hoặc remote, thay thế second opinion, bundle binary) đã có giả định mặc định ở mục 9 và đảo ngược được, nên không cần người trả lời trước khi bắt đầu.

## Phụ lục A. Các lệnh đã chạy để kiểm chứng

(cập nhật 2026-12-05: mục 13 gộp các lượt thử native, chỉ còn là căn cứ để loại native; mục 14 đến 19 là các kiểm chứng của chế độ delegate.) Mục 1 đến 12 và 14 đến 18: chạy ngoài repo này, trong thư mục tạm, với `env -i` và `HOME` riêng, không gọi LLM, không gọi mạng ngoài việc tải binary. Mục 13: `ocr review` gọi một **stub HTTP do tôi viết, chạy ở `127.0.0.1`**, không có mô hình, không có khóa thật (token là chuỗi giả); stub chỉ ghi lại request và luôn trả một lời gọi `task_done`. Mục 19 chỉ là đọc mã.

| # | Lệnh (rút gọn) | Kết quả |
| --- | --- | --- |
| 1 | Tải `opencodereview-linux-amd64` v1.14.9 và `sha256sum.txt`, so sha256 | Khớp. Lưu ý checksum cùng nguồn tải, chỉ chứng minh tải không lỗi |
| 2 | `ocr --version` | `open-code-review v1.14.9 (90457245)` |
| 3 | `ocr delegate preview --from main --to feature` trên repo có commit thêm `.opencodereview/rule.json` với `exclude: ["**/*"]` | `0 reviewable / 4 total`, mã thoát 0; `.env` loại bởi `secret_exclude` |
| 4 | Thêm `--rule <file ngoài repo>` | Vẫn `0 reviewable` |
| 5 | Cây làm việc riêng, xóa thư mục `.opencodereview/`, `delegate preview` | `3 reviewable / 4 total`; file rule hiện là file đổi |
| 6 | `ocr review --preview --format json` | JSON có `reviewable_count`, `excluded_count`, `exclude_reason` theo file; mã thoát 0 |
| 7 | Commit thêm `*_test.go`, `README.md`, `Makefile`, `package.json`, `.sql`, `ci.yml` rồi `delegate preview` | Test: `default_path`; README: `unsupported_ext`; còn lại reviewable |
| 8 | Rule `include: ["**/*_test.go", "**/*.md"]` trong cây làm việc, `delegate preview` | `8 reviewable / 9 total`; test và README thành reviewable |
| 9 | `ocr review --help`, lọc cờ | Có `--rule`, `--format`, `--background-file`, `--effort`, `--timeout`, `--max-tokens-budget`, `--preview`, `--from`, `--to`, `--commit`, `--repo`, `--audience`, `--output`, `--no-filter`, `--concurrency`, `--exclude` |
| 10 | Đọc mã: `grep exec.Command`, `internal/mcp`, `review_cmd.go`, `config_cmd.go` | Lệnh ngoài chỉ `git`; MCP, `api_key_cmd`, `setup` đọc từ config người dùng |
| 11 | Đọc `internal/session/manifest.go` | Cấu trúc `RunManifest` và `Coverage` như 3.2 |
| 12 | Trong repo Delegora (chỉ đọc): `pnpm catalog:check`, `node scripts/sdlc-review-eval/score.mjs --selftest`, `pnpm --filter @delegora/core exec vitest run squads/sdlc-skills.test.ts` và `squads/sdlc-harness-check.test.ts` | `catalog ok: 307 templates`; `selftest ok`; 2 và 3 test đỏ có từ trước (2.6) |
| 13 | (Căn cứ để loại native.) `ocr review ... --format json` với `OCR_LLM_URL`, `OCR_LLM_TOKEN` (giả), `OCR_LLM_MODEL` trỏ tới stub; thử `--effort low`, `medium`, `high`; `--model`; `ocr config set custom_providers.<tên>.extra_body`; `ANTHROPIC_*` trong môi trường hoặc trong `.bashrc` của `HOME` tạm | Chỉ nói HTTP: một `POST /v1/chat/completions` không streaming, sáu tool, token giả được chấp nhận. `--effort` không đổi payload. `extra_body` đi vào request và file config có quyền `600`. Khi không có `OCR_LLM_*`, OCR tự dùng `ANTHROPIC_*` từ môi trường hoặc `.bashrc` và gọi `/v1/messages`; stub trả sai dạng nên OCR thoát 1 và thử lại hàng chục lần |
| 14 | `ocr delegate preview --format json` và `ocr delegate rule --format json <path>` với `env -i`, không `OCR_*` | Có JSON: `schema_version: "1"`, `reviewable_files`, `excluded_files`, `merge_base`, `reviewable_count`; rule theo nhóm có `source`, `pattern`, `files`, `rule`. Không gọi mạng |
| 15 | `claude --help`, `codex exec --help`, `kiro-cli chat --help` với `HOME` tạm (không gọi mô hình); đọc script `delegate-agent` có sẵn trên máy (chạy kiro hoặc agy với `--model` và `--effort` theo từng lần gọi) | Có `--model`, `--effort`, chế độ không tool hoặc chỉ đọc và đầu ra có cấu trúc. Chỉ làm căn cứ cho việc loại adapter; chưa chạy thật vì sẽ gọi mô hình |
| 16 | `rule.json` toàn cục (`{"rules":[{"path":"**/*.go","rule":"<dấu mẫu>"}]}`) đặt trong `<HOME>/.opencodereview/`, rồi trong `<OCR_HOME>/`; `ocr delegate rule --from main --to feature --format json src/add.go` | Cả hai: nhóm rule có `source: global` và chứa dấu mẫu. `HOME` sạch, không `OCR_HOME`: `source: system`, không có dấu mẫu |
| 17 | `ocr delegate preview --format json` với `ANTHROPIC_BASE_URL`, `ANTHROPIC_AUTH_TOKEN`, `ANTHROPIC_MODEL`, `OCR_LLM_URL` (cổng đóng), `OCR_LLM_TOKEN`, `OCR_LLM_MODEL` cùng được đặt | Thành công, `reviewable_count: 1`, thoát 0: `delegate` bỏ qua các biến này |
| 18 | Liệt kê `HOME` sạch và `OCR_HOME` sau khi chạy `delegate preview` và `delegate rule` | Rỗng (ngoài file `rule.json` do chính tôi đặt ở mục 16): `delegate` không ghi gì |
| 19 | Đọc mã Delegora: `AgentResponse` (`server/internal/handler/agent.go`), `runAgentGet` (`server/cmd/delegora/cmd_agent.go`), `taskDelegoraEnvironment` (`server/internal/daemon/daemon.go`) | Response có `runtime_id`, `model`, `thinking_level`, không có `custom_env`; run có `DELEGORA_AGENT_ID`. Chưa chạy với token agent (S0) |
| 20 | Tải năm asset của v1.14.9 (linux-amd64, linux-arm64, darwin-amd64, darwin-arm64, windows-amd64.exe), băm bằng `sha256sum`, so với `ocr-pin.json` | Khớp cả năm. Asset linux-amd64 khớp `sha256sum.txt` của release. Test AC-1 (`squads/sdlc-verify-change.test.ts`): đỏ 6/6 khi chưa có `verify-change.mjs` (lỗi thiếu module), xanh 6/6 sau khi có module |

## Phụ lục B. Nguồn

- Repo: `https://github.com/alibaba/open-code-review` (README, `LICENSE`, `ASSURANCE_CASE.md`, `GOVERNANCE.md`, `ROADMAP.md`, `pages/src/content/docs/en/*`, `internal/`), API công khai của GitHub cho số liệu repo, issue, release.
- Trong repo này: các đường dẫn nêu trực tiếp trong từng mục.
