# Plan: lớp Verify độc lập cho code do SDLC Squad tạo ra

Trạng thái: đề xuất, chưa triển khai. Ngày soạn: 2026-12-05.
Đi kèm [spec.md](spec.md). Mã tiêu chí `AC-n` và giả định `A-n` lấy từ spec. Plan này không chứa mã triển khai.

> (cập nhật 2026-12-05: Q1 và Q4 đã chốt. Không có endpoint LLM bên ngoài nên bỏ hoàn toàn chế độ native; Verify pass chỉ còn chế độ delegate, và runtime, model, effort của Reviewer là cấu hình hiện có của agent, không đặt mới. Các bước bị ảnh hưởng: S0, S2, S3, S4, S5, S7, S8, bảng ánh xạ AC, mục 5 và mục 6. S1, S6, S9 không đổi về nội dung.)

Mọi lệnh chạy từ gốc repo trừ khi ghi khác. Lệnh test của script dùng `--testTimeout=60000`, vì baseline cho thấy `squads/sdlc-harness-check.test.ts` hết giờ 5 giây trên máy chậm (spec 2.6).

## 1. Tổng quan thứ tự

```
S0 (kiểm giả định)
 |
 +--> Nhánh A (script):  S1 ghim + tải  -->  S2 run  -->  S3 check      (mỗi bước viết test trước, thuộc S4)
 |                                \_____________________/
 +--> Nhánh B (skill):   S5 văn bản skill và test skill                  (nháp song song, chốt sau S3)
 +--> Nhánh C (eval):    S6 mở rộng bộ eval                              (độc lập)
                          |
S2, S3, S5, S6 đã vào nhánh  -->  S7 đo thật
S5 (và S7 nếu có)            -->  S8 tài liệu
tất cả                       -->  S9 kiểm tra cuối và đăng ký fork
```

| Có thể chạy song song | Phải chạy tuần tự |
| --- | --- |
| Nhánh A, B, C sau S0 | S1 trước S2 (S2 đọc `ocr-pin.json` và dùng hàm tải); S2 trước S3 (S3 đọc schema mà S2 sinh, nhưng schema đã chốt ở spec 6.3 nên S3 có thể viết song song với S2 nếu hai bên cùng theo spec) |
| S4 (test) viết cùng lúc với S1, S2, S3 | S5 chốt sau S3, vì tên cờ và thông điệp của script đi vào văn bản skill |
| S6 độc lập | S7 sau S2, S3, S5, S6 |
| | S9 sau cùng |

## 2. Các bước

### S0. Kiểm các giả định chưa kiểm chứng (cập nhật 2026-12-05: bỏ phần native, thêm đọc cấu hình agent)

- Việc:
  1. **Đọc cấu hình agent (A-14, AC-9).** Trong môi trường dev đã có, cho một agent chạy lệnh `delegora agent get "$DELEGORA_AGENT_ID" --output json` bằng token của chính nó (không in token), và ghi lại: lệnh có chạy được không; response có `runtime_id`, `model`, `thinking_level` không; `model` và `thinking_level` rỗng thể hiện thế nào (chuỗi rỗng hay thiếu trường); `DELEGORA_AGENT_ID` có mặt trong tool Bash của từng runtime đang dùng (claude, codex, kiro...) không. Chỉ đọc; không đổi cấu hình agent nào.
  2. Chạy `delegora issue comment list <issue> --output json` trên một issue thử trong môi trường dev (`make status` để biết môi trường) và ghi hình dạng JSON (trường tác giả, nội dung, thời gian). `check` cần đọc comment từ stdin.
  3. Xác nhận workflow của project squad maintenance (A-9): `delegora project get <id> --output json`, trường `workflow_id`.
  4. Xác nhận máy daemon thử có mạng ra GitHub release và có ghi được `~/.delegora/tools/` (R9).
  5. Chốt các tên cờ của `run` và `check` (spec 6.2) và ghi vào đầu `verify-change.mjs` khi triển khai.
  6. **Thử một lượt delegate trên runtime thật** (tốn token của agent; Q2 không giới hạn): dựng bản clone, chạy `run` trên một case của bộ eval, rồi để agent Reviewer, bằng đúng cấu hình đang có của nó, review theo `review-pack.json`. Kiểm: agent có điền `files[].state` cho mọi file reviewable, đặt lý do cho file `skipped`, neo finding trong hunk phía mới của file không; `check` có bắt các lỗi cố ý (bỏ một file, neo sai dòng) không. Nếu agent bỏ file hoặc neo sai thường xuyên, ghi vào PR và xem lại thiết kế gói review trước khi viết S5.
- Chạm tới: không file. Kết quả ghi vào PR description hoặc cập nhật mục 2.6 và 9 của spec.
- Kiểm chứng: lệnh nêu trên; mỗi mục có "đã xác nhận bằng lệnh X" hoặc "chưa xác nhận, lý do". Mục 1 và 6 dùng agent thật, nên nêu số lượt agent đã dùng.
- Phụ thuộc: không. Không chạy `make up`, `make destroy`, migration hay lệnh đụng DB ngoài môi trường dev đã có.
- Tiêu chí: tiền đề của AC-1, AC-2, AC-8, AC-9, AC-10, AC-17.

### S1. Ghim phiên bản và tải có kiểm checksum

- Chạm tới: `catalog/skills/builtin/sdlc-code-review/scripts/ocr-pin.json` (mới), phần tải trong `scripts/verify-change.mjs`.
- Việc: `ocr-pin.json` có `version` (v1.14.9), `repo`, `license` (Apache-2.0), và theo từng nền tảng (`linux-amd64`, `linux-arm64`, `darwin-amd64`, `darwin-arm64`, `windows-amd64`) tên asset và `sha256`. Lấy sha256 từ `sha256sum.txt` của release rồi đối chiếu bằng cách tải asset và băm lại (đã làm tay với linux-amd64 ở spec phụ lục A mục 1). Hàm tải ghi vào `~/.delegora/tools/ocr/<version>/`, kiểm sha256 trước khi `chmod +x`, và kiểm `--version` khớp bản ghim. Không dùng `npm install -g`.
- Kiểm chứng: test S4 (AC-1) cho: binary đã có đúng phiên bản (không tải), sai phiên bản (từ chối), sai sha256 (từ chối, xóa file), không có mạng (trả `NOT_RUN` class `tooling`). Kiểm tay một lần: `sha256sum` của asset tải về bằng giá trị trong `ocr-pin.json`.
- Phụ thuộc: S0.
- Tiêu chí: AC-1.

### S2. Lệnh `run` (cập nhật 2026-12-05: một chế độ, delegate)

- Chạm tới: `catalog/skills/builtin/sdlc-code-review/scripts/verify-change.mjs`.
- Việc, theo thứ tự thực hiện của một lượt chạy (spec 6.1, 6.2a, 6.6):
  1. Giải `<commit>` và `<base>` ra SHA đầy đủ. Tạo bản clone riêng (`git clone --local --no-checkout`, checkout detached), đặt URL `origin` của clone bằng URL `origin` của project, `git fetch origin` trong clone.
  2. Trong clone: xóa `.opencodereview/` của nhánh; đặt `rule.json` lấy từ `<base>` nếu có, cộng rule `include` cho file test và file định nghĩa check (spec 3.9, phát hiện 2 và 4). Nếu diff sửa `.opencodereview/**`, sinh finding tổng hợp `high`, `ownerRole: architect`. Tính `ruleConfigSha256`.
  3. Dựng môi trường con của `ocr`: chỉ `PATH`, `HOME` và `OCR_HOME` là hai thư mục tạm tuyệt đối, rỗng (spec C3). Không lọc `ANTHROPIC_*` hay `OCR_LLM_*`: `ocr delegate` bỏ qua chúng.
  4. Gọi `ocr delegate preview --format json` và `ocr delegate rule --format json` (không LLM). Kiểm `schema_version` là `"1"` và mã thoát; sai thì `NOT_RUN` class `tooling`. Áp bảng 6.4 để quyết định `NOT_RUN` do không có gì trong phạm vi, hoặc `CLEAN` cho diff chỉ có tài liệu.
  5. Đọc cấu hình agent đang chạy: `delegora agent get "$DELEGORA_AGENT_ID" --output json`, ghi `reviewer.runtimeId`, `reviewer.model`, `reviewer.thinkingLevel`; rỗng hay lỗi thì `null` (spec 6.2a). Không đặt, không hardcode, không suy đoán giá trị nào.
  6. Ghi `review-pack.json` và `verification.json` (`status: PENDING`) vào thư mục đầu ra của lượt chạy (giữ lại cho Reviewer), in đường dẫn và một dòng tóm tắt. Xóa thư mục làm việc tạm (bản clone, `HOME`, `OCR_HOME`) khi xong: Reviewer đọc diff trực tiếp từ thư mục project bằng lệnh `git` chỉ đọc theo commit (`git -C <project> diff <merge_base>..<commit> -- <path>`, `git -C <project> show <commit>:<path>`), nên không phụ thuộc cây làm việc và không cần bản clone.
- Kiểm chứng: test S4 cho AC-2, AC-3, AC-4, AC-5, AC-8, AC-9, AC-16. Kiểm tay với binary thật chỉ ở chế độ không LLM: các thí nghiệm của spec phụ lục A (mục 3, 5, 7, 8, 14, 16, 17) phải cho kết quả giống. Kiểm AC-19 bằng `rg` ở spec mục 7.
- Phụ thuộc: S1.
- Tiêu chí: AC-2, AC-3, AC-4, AC-5, AC-8, AC-9, AC-16, AC-19.

### S3. Lệnh `check`

- Chạm tới: cùng `verify-change.mjs`.
- Việc: đọc khối `verification` từ stdin (comment) hoặc file; kiểm schema, `commit` bằng `--commit`, `status`; áp luật finding chặn và luật `evidence`, `ownerWaiver` (spec 6.4). Coi `PENDING` và file `pending` là FAIL; đối chiếu `files` với preview và với `git diff --name-only <base>..<commit>` trong `--repo`; `skipped` hay `excluded` phải có `reason`; kiểm `startLine`, `endLine` nằm trong hunk phía mới của file. `check` không đọc `reviewer` để quyết định. In `PASS` hoặc `FAIL` kèm từng lý do; mã thoát 0, 1, 2.
- Kiểm chứng: test S4 cho AC-5 (phần `check`), AC-6, AC-7, AC-17.
- Phụ thuộc: schema ở spec 6.3 (có thể song song với S2). Hình dạng comment từ S0 mục 2.
- Tiêu chí: AC-5 (phần `check`), AC-6, AC-7, AC-17.

### S4. Test của script

- Chạm tới: `packages/core/squads/sdlc-verify-change.test.ts` (mới, cùng kiểu với `sdlc-harness-check.test.ts`).
- Việc: mỗi test dựng repo git tạm bằng `git init` trong thư mục tạm của test, một `ocr` giả (script shell do test sinh) trả JSON cố định cho `delegate preview`, `delegate rule` và `--version`, và ghi lại môi trường và đối số nó nhận được (cho AC-8, AC-16); một `delegora` giả trên `PATH` trả JSON agent cho AC-9 (có đủ trường, trường rỗng, lệnh lỗi). `ocr` giả mô phỏng đọc `.opencodereview/rule.json` từ thư mục làm việc để tái hiện phát hiện 1, và đọc `rule.json` toàn cục từ `HOME` hoặc `OCR_HOME` để kiểm AC-16. Nhóm test dùng `ocr` thật (`delegate preview`, `delegate rule`) chỉ chạy khi `OCR_REAL_BIN` được đặt, để CI không cần mạng hay binary. Bảng quyết định cho AC-5, AC-6, AC-17 viết dạng `it.each`. Test không gọi LLM, không đụng DB, không đọc `.env`.
- Kiểm chứng: `pnpm --filter @delegora/core exec vitest run squads/sdlc-verify-change.test.ts --testTimeout=60000`. Phải đỏ trước khi viết mã tương ứng (đỏ vì thiếu script), xanh sau.
- Phụ thuộc: viết cùng S1, S2, S3.
- Tiêu chí: AC-1 đến AC-9, AC-16, AC-17.

### S5. Văn bản skill và test skill

- Chạm tới:
  - `catalog/skills/builtin/sdlc-code-review/SKILL.md` và `template.json` (nâng `version`),
  - `catalog/skills/builtin/sdlc-qa-verification/SKILL.md`,
  - `catalog/skills/builtin/sdlc-squad-lead/SKILL.md` (hai dòng),
  - `catalog/skills/builtin/sdlc-delivery-core/SKILL.md` (một dòng),
  - `packages/core/squads/sdlc-skills.test.ts`.
- Việc: viết theo spec 6.4 và 6.5. Giữ giọng văn và cấu trúc hiện có của từng skill; không sao chép nguyên văn skill này vào skill kia. Không sửa `catalog/workflows/`, `catalog/squads/*/roles/`, `catalog/agents/` (AC-11). Thêm vào `sdlc-skills.test.ts` các khẳng định về: Reviewer chạy `verify-change.mjs run` và không PASS khi còn finding chặn; QA chạy `check` trước Landing; bảng High-risk. Không sửa hai test đã đỏ từ trước trong cùng commit này; nếu muốn sửa, tách một commit riêng và nêu rõ trong PR.
- Nội dung thêm cho Reviewer (spec 6.2a): đọc `review-pack.json`, lập checklist mọi file reviewable, review từng file theo rule nhóm bằng lệnh `git --no-pager diff --no-ext-diff --no-textconv --no-color`, đặt `reviewed` hoặc `skipped` có lý do, không dừng sau finding đầu tiên; không dùng `--analysis`. Skill không nêu tên model, mức effort hay runtime nào: lượt review chạy bằng cấu hình hiện có của agent (Q4, AC-19).
- Kiểm chứng: `pnpm catalog:check`; `pnpm catalog:build`; `pnpm --filter @delegora/core exec vitest run squads/sdlc-skills.test.ts`. Kết quả mong đợi: 16 đạt trước đó giữ nguyên, thêm các test mới đạt, vẫn đúng 2 test đỏ đã biết.
- Phụ thuộc: tên cờ và thông điệp từ S0, S2, S3 (nháp song song, chốt sau S3).
- Tiêu chí: AC-10, AC-11, AC-19.

### S6. Mở rộng bộ eval

- Chạm tới: `scripts/sdlc-review-eval/cases.json`, `scripts/sdlc-review-eval/README.md`.
- Việc: theo phần "Growing the set" của README: tìm commit bị revert hoặc sửa lỗi sau đó trong lịch sử repo (`git log --grep="^Revert"`, liệt kê commit fix chạm cùng file), thêm đến ít nhất 10 case bug và 5 control, chia `tuning` và `fixed`. Mỗi case có `base`, `head`, `files`, `keywords`, `answer`, `fixedBy`. Thêm hướng dẫn chạy hai nguồn (Reviewer một mình, Reviewer cộng Verify pass) và cách ghi `raw`, `verified`, `final`. Chỉ ghi vào `answer` và README những gì kiểm được từ lịch sử git công khai trong repo; không đưa dữ liệu sản xuất hay tên người.
- Kiểm chứng: `node scripts/sdlc-review-eval/score.mjs --selftest`; với mỗi case mới, `git cat-file -t <base>` và `<head>` có mặt, và `git diff --name-only <base> <head>` chứa các file nêu trong `files`.
- Phụ thuộc: không.
- Tiêu chí: một phần AC-12 (đủ số case).

### S7. Đo thật (cập nhật 2026-12-05: hai nhánh, không còn nhánh native)

- Điều kiện bắt đầu: S2, S3, S5, S6 đã vào nhánh. Q2 đã chốt là không giới hạn token. Verify pass làm lượt Reviewer tốn thêm token; số lượt LLM được ghi lại để báo cáo.
- Việc: (1) trên mọi case của S6, chạy hai nhánh bằng đúng cấu hình hiện có của agent Reviewer, không đổi cấu hình nào: Reviewer một mình (theo README của eval), và Reviewer cộng Verify pass; (2) chấm bằng `score.mjs` ba tầng cho từng nhánh; (3) ghi thời gian và token của từng lượt từ usage của task Delegora (`reviewer` trong bản ghi cho biết cấu hình đã dùng); (4) so với A-6, đặt lại ngưỡng bằng số đo; (5) tính tỉ lệ finding `critical` hoặc `high` bị Reviewer đóng `false-positive` trên control; (6) trả lời một câu: coverage, rule và bản ghi gắn commit của Verify pass có thêm gì so với Reviewer một mình, và có đáng hơn phương án C không (điều kiện chọn C ở spec mục 5).
- Kiểm chứng: file kết quả và đầu ra của `score.mjs` đính vào PR; nêu số lượt LLM đã dùng. Không dùng dữ liệu của project thật.
- Quyết định rút về C theo điều kiện ở spec mục 5 được ghi tại đây, kèm số liệu.
- Phụ thuộc: S2, S3, S5, S6.
- Tiêu chí: AC-12, AC-13.

### S8. Tài liệu

- Chạm tới: `docs/engineering/code-review-verification.md` (mới, tiếng Việt, cùng kiểu với `sdlc-harness.md`): cách vận hành, cách đặt sẵn binary khi không có mạng, đọc bản ghi, trường `reviewer` nghĩa là gì (`null` là mặc định của runtime hoặc không đọc được), xử lý `NOT_RUN`. Không nhắc cấu hình endpoint hay khóa LLM vì Verify pass không cần. Không ghi tên người, email, host nội bộ, đường dẫn máy, giá, dữ liệu sản xuất.
- Việc kèm theo: chạy `rg -n -i "review|QA" apps/docs/content/docs/squads.mdx apps/docs/content/docs/company.mdx` và các trang nhắc SDLC Squad để xem có câu nào thành sai. Phần chỉ thiếu nội dung mới (hướng dẫn cho người vận hành) thì mở một issue theo dõi và nêu trong PR, theo quy tắc "docs follow-up" của `AGENTS.md`; câu nào thành sai thì sửa cùng PR ở mọi bản dịch.
- Kiểm chứng: `git diff --check`; `rg -n -i "/home/|@[a-z0-9.-]+\.[a-z]{2,}|password|token=" docs/specs/code-review-verification docs/engineering/code-review-verification.md` không có kết quả đáng ngại; đọc lại theo mục "Public Repository Writing" của `AGENTS.md`. Chưa chạy test mã vì đây là thay đổi tài liệu.
- Phụ thuộc: S5; số liệu từ S7 nếu có, nếu không ghi "chưa đo" (AC-13).
- Tiêu chí: AC-13, AC-15.

### S9. Kiểm tra cuối, đăng ký fork và nâng cấp squad

- Chạm tới: có thể `scripts/sync/fork-contract.json` (chỉ nếu `sync:register --check` liệt kê đường dẫn mới).
- Kiểm chứng, theo thứ tự:
  1. `pnpm catalog:check`
  2. `pnpm catalog:build`
  3. `pnpm --filter @delegora/core exec vitest run squads/sdlc-verify-change.test.ts squads/sdlc-skills.test.ts squads/sdlc-harness-check.test.ts --testTimeout=60000` (so với baseline: 2 đỏ có sẵn ở `sdlc-skills`, `sdlc-harness-check` có thể hết giờ trên máy chậm)
  4. `pnpm --filter @delegora/core typecheck` và `pnpm --filter @delegora/core lint`
  5. `node scripts/sdlc-review-eval/score.mjs --selftest`
  6. `pnpm test:scripts` (nếu S6 hay S9 thêm `*.test.mjs`)
  7. `pnpm sync:contract` và `pnpm sync:register --check`
  8. `git diff --name-only origin/main...HEAD` không chứa `catalog/workflows/`, `catalog/squads/*/roles/`, `catalog/agents/`, `server/`, `apps/`, `packages/views`
  9. `git diff --check`
- Nâng cấp squad đang chạy (sau khi merge): `node scripts/upgrade-sdlc-squad.mjs --template sdlc_greenfield` (và `--template sdlc_maintenance`) để xem dry run, rồi `--apply` trên workspace mục tiêu. Việc này gọi API của workspace thật nên người vận hành tự chạy `--apply`; plan này không chạy.
- Phụ thuộc: tất cả bước trước.
- Tiêu chí: AC-11, AC-14, AC-15.

## 3. Ánh xạ tiêu chí chấp nhận và bước

| AC | Bước chính | Kiểm chứng chính |
| --- | --- | --- |
| AC-1 | S1, S4 | `vitest run squads/sdlc-verify-change.test.ts` |
| AC-2 | S2, S4 | như trên |
| AC-3 | S2, S4 | như trên, cộng kiểm tay binary thật chế độ preview |
| AC-4 | S2, S4 | như trên |
| AC-5 | S2, S3, S4 | như trên |
| AC-6, AC-7 | S3, S4 | như trên |
| AC-8, AC-9 | S2, S4 (AC-9 cần S0 mục 1) | như trên |
| AC-16 | S2, S4 | như trên (`ocr` giả ghi môi trường), cộng kiểm tay `ocr delegate rule` thật |
| AC-17 | S3, S4 | như trên |
| AC-18 | (đã loại, chỉ dành cho native) | |
| AC-19 | S2, S5 | `rg` ở spec mục 7; `vitest run squads/sdlc-skills.test.ts` |
| AC-10 | S5 | `vitest run squads/sdlc-skills.test.ts` |
| AC-11 | S5, S9 | `pnpm catalog:check`, `git diff --name-only` |
| AC-12 | S6, S7 | `score.mjs --selftest`, `score.mjs --cases ... --results ...` |
| AC-13 | S7, S8 | đọc tài liệu |
| AC-14 | S9 | `pnpm sync:contract`, `pnpm sync:register --check` |
| AC-15 | S8, S9 | `git diff --check`, `rg` |

## 4. Commit và PR

Theo `AGENTS.md` và `CONTRIBUTING.md` (mục Pull request): commit nhỏ, đúng một ý, kiểu conventional; PR theo mẫu `.github/PULL_REQUEST_TEMPLATE.md` gồm Problem, Goal, Proposal, Alternatives (A, B, C của spec), Screenshots (không áp dụng: không có thay đổi giao diện). Đề xuất chuỗi commit:

1. `feat(sdlc): pin the code review engine and verify its checksum` (S1, một phần S4)
2. `feat(sdlc): add verify-change run and check` (S2, S3, S4)
3. `feat(sdlc): wire the verify pass into review and QA` (S5)
4. `test(sdlc): grow the reviewer eval set` (S6)
5. `docs(sdlc): describe the verify pass` (S8)

Trước khi `gh pr create`, đọc lại tiêu đề, mô tả và commit theo mục "Public Repository Writing": không đưa chi phí, hạn mức, tên khách hàng, hay lý do nội bộ; nêu động cơ bằng tác dụng trong mã. Không có thay đổi migration, nên các quy tắc migration không áp dụng. Không có thay đổi API hay giao diện, nên không có việc zod, `parseWithFallback`, hay dịch.

## 5. Rủi ro của kế hoạch

| Rủi ro | Cách xử lý |
| --- | --- |
| S0 cho thấy hình dạng comment khác dự kiến | Sửa cách `check` đọc đầu vào trước khi viết S3; schema bản ghi không đổi |
| Bản `ocr` ghim bị gỡ hoặc đổi asset | Pin theo tag và sha256; nếu tải lỗi thì `NOT_RUN` class `tooling`; người vận hành đặt sẵn binary |
| S7 không chạy được (không có chấp thuận) | Các bước còn lại vẫn đủ để merge; AC-12 và AC-13 ở trạng thái "chưa đo" và tài liệu nói rõ |
| Hai test baseline đỏ che lỗi mới | S5 ghi rõ danh sách test đỏ trước và sau; test mới nằm trong file riêng (`sdlc-verify-change.test.ts`) để không lẫn |
| Người vận hành chạy `--apply` nâng cấp khi chưa có binary ghim trên máy daemon | Vô hại: `run` trả `NOT_RUN` class `tooling`, squad chạy như cũ; chỉ chặn High-risk (Q3, đã chốt) |
| Agent điền sai gói review (bỏ file, neo dòng sai) | `check` đối chiếu với preview và hunk; S0 mục 6 thử trên agent thật trước khi chốt văn bản skill |
| `delegora agent get` không đọc được cho token agent (A-14) | `reviewer` ghi `null`, không ảnh hưởng `status`; S0 mục 1 kiểm sớm |

## 6. Không làm trong plan này, và khi nào mở lại (cập nhật 2026-12-05)

- **Chế độ native của OCR** (OCR tự gọi endpoint HTTP): không làm vì không có endpoint LLM bên ngoài (Q1) và runtime CLI không phải endpoint HTTP.
- **Adapter proxy HTTP tới runtime CLI**: không làm vì công việc lớn, backend sẵn có chạy quyền ghi cố định, và chất lượng chưa kiểm chứng (spec 3.10).

Mở lại cả hai chỉ khi có endpoint LLM; khi đó viết lại spec 6.2a trước, vì thiết kế hiện tại chỉ có một chế độ.