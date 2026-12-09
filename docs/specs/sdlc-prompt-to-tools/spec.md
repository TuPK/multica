# SDLC squad: đưa kiểm soát từ prompt vào công cụ — đặc tả

Trạng thái: đặc tả, chưa triển khai. Kế hoạch: [plan.md](plan.md).
Ngày: 2026-12-09, trên HEAD `a657a157be`.
Ngôn ngữ: tiếng Việt. Định danh, đường dẫn, lệnh, tên bảng và tên trường giữ nguyên tiếng Anh.
Quy ước: đường dẫn kèm "(mới)" là đề xuất, chưa tồn tại. Các đường dẫn còn lại đã được đọc lúc viết.

## 0. Bối cảnh

Bài "7 lớp" của Lauren đặt lại thứ tự ưu tiên: việc gì kiểm được bằng code thì để code làm; agent chỉ làm phần cần phán
đoán. Đối chiếu với Delegora, squad SDLC đã có nền tốt (harness, `check-harness`, reviewer và QA độc lập, ruling có định
dạng). Khoảng cách chính là nhiều kiểm soát còn nằm trong prompt.

Ba subagent đã đọc khoảng 47 issue trên production (workspace TUPK: Thú Mệnh, Chăn Tâm, Mùa Ngon), chỉ đọc. Kết luận:
**phần hao nhất là các lượt chạy không làm ra gì và lỗi môi trường, không phải thiếu gate.**

| Hiện tượng | Bằng chứng | Hạng mục |
| --- | --- | --- |
| Lead tự đánh thức mỗi 2 giờ, phần lớn lượt không có gì để làm | TUPK-229: 16 lượt không bình luận; TUPK-247: 8 lượt | A1 |
| Secretary chạy sau khi issue Done chỉ để ghi "không có việc" | TUPK-282, 285, 288, 443, 363, 365–369, 400, 401, 410 | A2 |
| Mô tả issue build lặp khoảng 40 dòng giống nhau | hơn 20 issue E01–E30 của Chăn Tâm | A3 |
| e2e fail vì server cũ giữ cổng, mất một vòng ruling | TUPK-289 (21/24 fail) → TUPK-459 | B1 |
| Chẩn đoán sai vì flag môi trường đang tắt | TUPK-365 | B1 |
| Test flaky khi tải máy cao (load 20–30 trên 12 core) | TUPK-373, 411, 459 | B1 |
| Lỗi test mà lint bắt được, bị phát hiện ở review/QA | TUPK-411 (query DOM), 282 (hex màu), 368 (regex trên CSS), 288 (tràn ngang 390px) | C1 |
| Mâu thuẫn tài liệu sau khi ADR bỏ một thứ | TUPK-253: 4/5 lỗi RV-1..RV-5 | C2 |
| Block dù đáp án đã có trong ADR/ruling | TUPK-368 (ADR-005), 366 (R-066), 316 (có mặc định) | D1 |
| Hai ruling ngược nhau, không biết cái nào mới hơn | O-3 và R-066 (TUPK-366) | D2 |
| Lỗi check của repo bị xếp class `design`, tốn quota Architect | TUPK-410 | D3 |
| Issue Done nhưng Nghiệm thu "Chưa có tiêu chí" / "Chưa kiểm" | TUPK-247, 316, 305, 306, 309, 315 | E1 |
| Quy tắc trong mô tả issue tự mâu thuẫn | TUPK-316 ("không push main" và "push origin main") | E2 |

## 1. Nguyên tắc

1. **Không phá squad.** Không thêm, bớt hay đổi thứ tự bước của workflow `sdlc_auto`. Không đổi vai.
2. **Auto-push giữ nguyên.** Không hạng mục nào chặn hay hỏi trước khi push.
3. **Không thêm gate chặn chuyển trạng thái.** Mọi hạng mục thuộc một trong ba loại:
   - bỏ một lượt chạy agent không cần (A1, A2);
   - phản hồi nhanh bằng công cụ, chạy trong lệnh Quick/Done mà repo đã có (B1, C1, C2);
   - công cụ hỗ trợ agent quyết định, chỉ in kết quả, không chặn (D1, D2).
   Check mới trong `check-harness` chỉ ở mức `warning`.
4. **Đo trước và sau.** Mỗi hạng mục nêu số đo. `harness-metrics.mjs` lấy baseline trước khi bật.
5. **Code fork đặt trong file fork.** Thay đổi file upstream chỉ là một dòng hook (theo [AGENTS.md](../../../AGENTS.md)).

## 2. Ngoài phạm vi

Formal methods (TLA+), mutation testing, fuzzing, canary và feature flag cho sản phẩm do squad làm. Các mục này có giá
trị nhưng thêm việc cho agent. Xem lại sau khi đo được kết quả của đặc tả này.

## 3. Hạng mục

### A1. Điều kiện wakeup `stalled` thay cho đánh thức định kỳ

**Vấn đề.** [sdlc-squad-lead](../../../catalog/skills/builtin/sdlc-squad-lead/SKILL.md) dòng 178 đăng ký
`--kind every --every 2h`. Dòng 253–255 đăng ký thêm watchdog `--kind every --every 1h --max-fires 24` cho mỗi issue bị
block. Cả hai đều để tìm issue bị kẹt (mục "Stalls" của skill). Khi mọi thứ đang chạy, mỗi lượt chỉ để gọi
`multica issue wakeup checkin`.

**Thiết kế.** Thêm loại điều kiện `stalled`, do platform tự đánh giá, đúng như các điều kiện hiện có trong
`server/internal/service/issue_wakeup_condition.go`. Rule chỉ đánh thức khi tập issue bị kẹt **thay đổi**. Cơ chế
fingerprint của điều kiện đã làm sẵn việc này.

```json
{ "type": "stalled", "idle_minutes": 20 }
```

- Phạm vi: project của issue mang rule. Issue không có project thì validation trả lỗi
  `stalled needs an issue in a project`.
- `idle_minutes`: số nguyên từ 5 đến 1440, mặc định 20.
- Một issue `i` **bị kẹt** khi thỏa đủ các điều sau:
  - cùng project, khác issue mang rule;
  - category trạng thái là `started`, hoặc là `unstarted` nhưng đã từng có task (không tính issue backlog chưa bao giờ
    chạy, vì đó là việc xếp hàng có chủ đích);
  - `triage_state IS NULL`;
  - không có blocker còn mở (`HasOpenIssueBlockers` = false), vì issue chờ `--after` không phải bị kẹt;
  - không có task ở trạng thái `queued`, `dispatched`, `running`, `deferred`, `waiting_local_directory`;
  - không có `issue_wakeup` nào đang bật trên chính `i`;
  - lần hoạt động gần nhất (lớn nhất của `issue.updated_at` và `finished_at` của task cuối) cũ hơn `idle_minutes`.
- Điều kiện đúng khi tập bị kẹt khác rỗng. Fingerprint là danh sách id đã sắp xếp, nối bằng dấu phẩy.
- Observation cho agent: `{ "stalled": [{ "identifier", "status", "idle_minutes" }] }`, tối đa 20 mục, kèm `"total"`.
- CLI: `multica issue wakeup create <issue> --until-stalled [--idle-minutes N]`.
- Web/desktop: zod schema nhận loại mới; nhãn hiển thị "Khi có việc bị kẹt trong dự án" (en: "When work in the project
  stalls"). Client cũ gặp loại lạ thì dùng fallback hiện có.

**Thay đổi skill.** Dòng 178 thay bằng
`multica issue wakeup create <request> --until-stalled --mode continuous --expires-in 336h`. Watchdog ở dòng 253–255 bị
bỏ, vì rule `stalled` trên request đã phủ issue unblock bị kẹt. Mục "Stalls" giữ nguyên cách xử lý.

**Không làm.** Không đổi kind `every`, không đổi cơ chế tick.

**Chấp nhận.**
- Project có một issue đang chạy và các issue khác chờ `--after`: rule không đánh thức.
- Một run kết thúc mà issue chưa đóng, không có task hay wakeup nào: sau `idle_minutes` rule đánh thức đúng một lần.
  Không có thay đổi gì thêm thì không đánh thức lần nữa.
- Có thêm issue thứ hai bị kẹt: đánh thức lần nữa.
- Số lượt Lead không bình luận trên mỗi request giảm ít nhất 80% so với baseline.

### A2. Kiểm chứng outcome lấy từ bước QA của workflow

**Vấn đề.** Khi issue vào `done`, durable outcome (`durable_outcome_store_fork.go`, `enterDone`) tạo outcome. Với
outcome được lấy mẫu mà không có tiêu chí, `addImplicitCriterion` thêm tiêu chí "Resolves the request". `PickVerifier`
có thể chọn Secretary. Với issue SDLC, QA (một agent khác người làm) vừa kiểm xong trên hệ thống đang chạy, nên lượt
Secretary là kiểm lại lần hai. Giả thuyết này giải thích các lượt Secretary "không có việc". Bước 0 của kế hoạch xác nhận
nó bằng dữ liệu trước khi sửa.

**Thiết kế.** Template squad khai báo:

```json
"squad": { "outcomeVerification": "workflow_qa" }
```

`catalog/squads/sdlc_greenfield` và `sdlc_maintenance` khai báo giá trị này. Khi gán kiểm chứng cho một outcome, nếu
thỏa đủ các điều kiện dưới đây thì hệ thống ghi một check `pass` (verifier `system`) cho mỗi tiêu chí `agent_judgment` và
`command` còn mở, và **không** giao task cho verifier:

- squad của outcome có `template_key` mà catalog khai báo `workflow_qa`;
- transition vào `done` của outcome (`issue_status_transition`, id = `done_transition_id`) có `from_status_key = 'qa'`,
  `actor_type = 'agent'`, và `actor_id` khác agent làm việc.

Ghi chú của check: `Passed by the squad's QA step: transition <id> by agent <id>.`

Tiêu chí `manual`, `artifact`, `metric` và jury vẫn đi đường hiện tại. Issue mà Lead đặt `done` thẳng (không qua QA)
cũng vẫn đi đường hiện tại, vì đó là chỗ kiểm lại có giá trị.

**Đánh đổi.** Issue SDLC đã qua QA mất một lần kiểm độc lập sau Done. Chấp nhận được vì QA đã là agent độc lập với người
làm, và chỉ áp dụng cho squad có khai báo.

**Chấp nhận.**
- Issue của squad SDLC đi `qa → done` bởi agent QA: không có task verifier, outcome có check `pass` kèm ghi chú trên.
- Cùng issue nhưng Lead đặt `in_review → done`: verifier vẫn được giao như cũ.
- Squad không khai báo: không đổi gì.
- Số lượt Secretary verifier trên issue SDLC giảm ít nhất 80%.

### A3. Mô tả issue gọn

**Vấn đề.** Lead chép quy tắc chung của dự án vào từng issue build.

**Thiết kế (chỉ sửa skill).** Mục "Each issue's description holds" của sdlc-squad-lead thêm câu: quy tắc chung của dự án
(thư mục, nhánh, tài liệu phải đọc, quy tắc UI) nằm trong `AGENTS.md` mục Rules hoặc Read when. Mô tả issue chỉ giữ
mục tiêu, input, output, skill, acceptance check và câu "unattended". Quy tắc chủ sở hữu mới gặp lần đầu được thêm vào
`AGENTS.md` qua issue Harness refresh, không chép vào issue.

**Chấp nhận.** Một request mới: mô tả issue build không chứa khối quy tắc chung. `sdlc-skills.test.ts` khóa câu mới.

### B1. Preflight môi trường

**Vấn đề.** Ba loại lỗi môi trường lặp lại: tiến trình cũ giữ cổng, flag tắt mà không ai biết, và e2e chạy song song khi
máy quá tải.

**Thiết kế.** Script mới `catalog/skills/builtin/sdlc-devops-release/scripts/preflight.mjs` (mới), Node thuần, không
dependency. Đọc `docs/sdlc/environment.md` của repo:

```
Ports: 3100, 54321
Flags: NEXT_PUBLIC_PILOT_ENABLED, ENABLE_CONFIRMATIONS
```

Hai dòng này là tùy chọn; thiếu thì bỏ phần tương ứng.

1. **Cổng.** Với mỗi cổng, tìm tiến trình đang nghe (`ss -ltnp`; macOS dùng `lsof -nP -iTCP:<port> -sTCP:LISTEN`).
   Tiến trình có `cwd` nằm trong repo là `stale` khi nó bắt đầu trước lần sửa gần nhất của thư mục build (`.next/`,
   `dist/`, `build/`, lấy cái nào tồn tại). Có `--fix` thì gửi `SIGTERM` cho tiến trình `stale`. Tiến trình ngoài repo
   chỉ được báo, không bao giờ bị kill.
2. **Flag.** In tên và giá trị của các flag đã liệt kê, đọc theo thứ tự `.env.local`, `.env`, biến môi trường. Chỉ in tên
   có trong dòng `Flags`. Không có giá trị thì in `unset`.
3. **Tải máy.** `workers = max(1, floor((cores - load1) / 2))`, tối đa `cores / 2`. In `E2E_WORKERS=<n>`.

Đầu ra là JSON trên stdout (`ports`, `flags`, `load`, `workers`, `actions`) và một dòng tóm tắt trên stderr. **Exit code
luôn là 0** trừ khi dùng sai cờ (2). Đây là thông tin, không phải gate.

Script không hỗ trợ Windows: trên đó nó in `unsupported platform` và thoát 0.

**Thay đổi skill.** Mục Environment mode của sdlc-devops-release: chép `preflight.mjs` vào `scripts/sdlc/preflight.mjs`
của repo, gọi nó với `--fix` ở đầu lệnh Ensure, và cho test runner e2e đọc `E2E_WORKERS`.
`sdlc-qa-verification`: một e2e fail khi `load1 > cores` thì chạy lại đúng test đó một lần với `--workers=1` trước khi ghi
defect, và ghi cả hai kết quả.

### B2. Cảnh báo harness cho preflight

`check-harness` thêm **H20 (warning)**: `docs/sdlc/environment.md` có dòng `Ensure command:` nhưng không có dòng
`Ports:`, hoặc lệnh Ensure không gọi `preflight.mjs`. Finding có `what`, `why`, `fix` như các check khác.

### C1. Bộ rule lint tham chiếu cho dự án web

**Vấn đề.** Các lỗi test lặp lại mà lint bắt được.

**Thiết kế.** `catalog/skills/builtin/sdlc-harness/references/lint-pack-web.md` (mới) gồm:

| Rule | Bắt lỗi | Cách bật |
| --- | --- | --- |
| `testing-library/no-node-access`, `testing-library/no-container` | query DOM thay vì role (TUPK-411) | `eslint-plugin-testing-library`, chỉ trong thư mục test |
| `no-restricted-syntax` với `Literal[value=/^#[0-9a-fA-F]{3,8}$/]` | hex màu trong `e2e/` (TUPK-282) | override cho `e2e/**` |
| `no-restricted-syntax` cấm `readFileSync` file `.css` trong test | test regex trên mã CSS (TUPK-368) | override cho `**/*.test.*` |
| helper `expectNoHorizontalOverflow(page)` | tràn ngang ở 390px (TUPK-288) | gọi trong spec e2e theo viewport |

`profile-web.md` trỏ tới file này. Harness Mode 1 bước 6 và Mode 3 bước 4 nói rõ: rule nào khớp stack thì bật trong lint
của Quick/Done. Mỗi rule in ra `what`, `why`, `fix`.

### C2. Kiểm thuật ngữ đã bỏ trong tài liệu

`catalog/skills/builtin/sdlc-harness/scripts/check-docs.mjs` (mới) đọc `docs/sdlc/retired-terms.md` (mới, trong repo dự
án). Mỗi dòng có dạng:

```
- `Realtime Presence` — retired by ADR-0008
```

Script grep `docs/` và thư mục nguồn (bỏ qua `docs/sdlc/retired-terms.md`, `docs/**/adr*/**`, `.git`, `node_modules`) và
in từng lần xuất hiện với file, dòng, và ADR liên quan. Exit 1 khi có kết quả, nên lệnh Quick/Done bắt được. Không có
file `retired-terms.md` thì exit 0.

Skill sdlc-architecture: ADR nào bỏ một thuật ngữ, khái niệm hay công nghệ thì thêm một dòng vào `retired-terms.md`.

### D1. Tra ruling trước khi block

`catalog/skills/builtin/sdlc-delivery-core/scripts/find-ruling.mjs` (mới):

```
node <skill>/scripts/find-ruling.mjs <term> [<term>...]
```

Script tìm không phân biệt hoa thường trong `docs/sdlc/rulings.md`, `docs/sdlc/assumptions.md`, các file có `adr` trong
đường dẫn dưới `docs/`, và `docs/**/architecture*.md`. In tối đa 20 kết quả dạng `file:line: text`, cái nào khớp nhiều từ
hơn đứng trước. Exit code luôn là 0.

sdlc-delivery-core, mục "When you cannot proceed": trước khi block với class `requirement`, `design`, `ux` hay `security`,
chạy `find-ruling` với 2–4 từ khóa của câu hỏi và dán kết quả vào blocker report, dưới dòng `Searched:`. Có kết quả trả
lời được câu hỏi thì dùng nó và không block. sdlc-squad-lead bước 7: đọc `Searched:` trước khi tạo issue unblock.

### D2. Ruling có Topic, Date, Supersedes

Mỗi dòng trong `docs/sdlc/rulings.md` có thêm `Topic: <slug>` và `Date: YYYY-MM-DD`, và `Supersedes: R-n` khi thay ruling
cũ. Khối Ruling comment trong delivery-core thêm hai dòng `Topic:` và `Supersedes:`.

`check-harness` thêm **H21 (warning)**: hai ruling còn hiệu lực cùng `Topic`, mà không cái nào `Supersedes` cái kia; hoặc
`Supersedes` trỏ tới id không tồn tại. Ruling cũ không có `Topic` thì bỏ qua, không cảnh báo.

### D3. Phân loại block do check fail

sdlc-delivery-core, bảng class: blocker mà bằng chứng là một check của repo fail (typecheck, lint, test, build, kèm exit
code) thì class là `tooling` nếu check sai, `defect` nếu code sai, không phải `design`. sdlc-squad-lead bước 7: Lead đổi
class khi thấy sai, trước khi tính vào giới hạn "two per class".

### E1. Acceptance criteria vào mục Nghiệm thu

sdlc-squad-lead, khi tạo issue build: với mỗi acceptance criterion của issue, chạy
`multica criteria add <issue> "<AC text>"`. Như vậy verifier (khi được giao, xem A2) và mục Nghiệm thu có thứ để kiểm. Một
issue nhiều hơn 8 AC thì chỉ thêm 8 cái chính và trỏ tới file spec cho phần còn lại. Giới hạn số tiêu chí mở của
platform vẫn áp dụng; lỗi giới hạn thì ghi trong comment và đi tiếp.

### E2. Một nguồn cho quy tắc push và nhánh

Quy tắc push và nhánh của chủ sở hữu chỉ nằm ở `AGENTS.md` mục Rules của repo dự án (A3). Skill không tự viết lại chúng.
Rà các skill `sdlc-*` để không câu nào nói "không push main" trái với `AGENTS.md` của repo. Riêng guard trong
sdlc-harness (`install-guard.sh`) vẫn là tùy chọn, như hiện tại.

## 4. Đo lường

`harness-metrics.mjs` thêm hai số đo, đọc từ dữ liệu run sẵn có:

- **M10 silent runs**: số run kết thúc mà không tạo comment, không đổi trạng thái và không tạo issue, nhóm theo agent và
  nguồn kích hoạt (wakeup kind, verification task, comment).
- **M11 blocks with prior answer**: số blocker report có dòng `Searched:` khác rỗng mà vẫn block.

| Số đo | Baseline | Mục tiêu |
| --- | --- | --- |
| Lượt Lead không bình luận / request | đo ở bước 0 | giảm ≥ 80% |
| Lượt Secretary verifier / issue SDLC đã qua QA | đo ở bước 0 | giảm ≥ 80% |
| Sent-back do môi trường / epic | đo ở bước 0 | giảm ≥ 50% |
| Run / issue giao được (`harness-metrics`) | đo ở bước 0 | giảm |
| First-pass rate | đo ở bước 0 | không giảm |

Mục tiêu là giả thuyết. Đo lại sau hai epic trên mỗi dự án.

## 5. Rủi ro

| Rủi ro | Giảm thiểu |
| --- | --- |
| `stalled` bỏ sót một kiểu kẹt mà wakeup 2 giờ bắt được | Lead vẫn sweep ở mọi lần thức (mục Stalls); `--expires-in` có `--on-timeout wake` |
| `stalled` đánh thức liên tục | fingerprint chỉ đổi khi tập issue đổi; giới hạn 12 run/giờ của wakeup vẫn áp dụng |
| A2 bỏ qua một lỗi mà Secretary lẽ ra bắt được | chỉ áp dụng cho squad khai báo và cho transition từ QA; Lead đặt done thẳng vẫn được kiểm |
| `preflight --fix` kill nhầm tiến trình | chỉ tiến trình có `cwd` trong repo và cũ hơn bản build; tiến trình khác chỉ báo |
| Lint mới làm Done đỏ trên code cũ | bật cho thư mục test và `e2e/`; Harness refresh sửa code cũ trong cùng issue |

## 6. Chưa kiểm chứng

- Nguồn các lượt Secretary "không có việc" là verification task (A2): đã xác nhận từ dữ liệu run và thời điểm (80 lượt Secretary sau `qa → done` trên 82 issue, xem `baseline.md`), nhưng không có quyền đọc cơ sở dữ liệu nên chưa đối chiếu được trường `durable_kind` của task.
- Lý do sent-back chi tiết ở Chăn Tâm: UI cắt ngắn dòng thời gian.
- Token theo issue: UI không hiện. Số đo dùng số run và thời lượng.
