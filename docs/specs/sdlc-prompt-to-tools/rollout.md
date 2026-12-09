# Đưa skill và template mới lên squad SDLC đã cài: quy trình phát hành và đo lại

Trạng thái: chưa chạy bước nào. Tài liệu này là hồ sơ cho Task 16 (Step 4 và 5) của [plan.md](plan.md). Đặc tả:
[spec.md](spec.md). Số đo trước: [baseline.md](baseline.md).

Ba dự án đã cài được gọi là P1, P2, P3 (như trong baseline). Mỗi dự án chạy một squad SDLC riêng, đã cài từ template
`sdlc_greenfield` rồi đổi tên.

**Quy ước.** Bước nào đổi production được đánh dấu **[ĐỔI PRODUCTION]** và chỉ chạy khi chủ sở hữu đồng ý rõ ràng cho
đúng bước đó. Bước chỉ đọc không đánh dấu. Mọi lệnh `delegora` chạy với workspace của ba dự án đã đăng nhập; không đưa mật
khẩu hay token vào lệnh.

## 1. Cơ chế thật (đọc từ code, đã đối chiếu với production bằng lệnh đọc)

| Điều cần biết | Kết quả | Hệ quả |
| --- | --- | --- |
| Skill của squad đã cài nằm ở đâu | Là hàng skill của workspace (tên `sdlc-*`, `config.source = sdlc_built_in`), dùng chung cho mọi squad của workspace. Cập nhật một hàng là cập nhật cho cả ba squad cùng lúc | Không có cách nâng cấp "riêng một dự án" |
| `upgradeSdlcSquad` (`packages/core/squads/upgrade.ts`, kiểm trong `upgrade.test.ts`) | Có hàm, có test, **không có nơi nào gọi** (không có nút trên giao diện, không có lệnh CLI). Hàm tìm squad theo tên template ("SDLC Greenfield") và agent theo tên role ("SDLC Lead"). Squad đã cài đã được đổi tên, agent mang tên kèm squad, nên hàm trả `missing` | Không dùng được cho ba squad này |
| `runSquadQuickstart` (modal quickstart) | Chỉ tìm squad theo tên template. Không thấy thì **tạo mới squad và agent**. Nó mới là chỗ gọi `importBuiltinSkills`, nơi cập nhật skill built-in theo bản đóng gói | **Cấm chạy** trên workspace này: sẽ tạo squad thứ hai cạnh ba squad đang chạy |
| Cách cập nhật skill còn lại | `delegora skill update <id> --content-file … --base-revision N`, và `delegora skill files upsert <id> --path … --content-file …` cho từng file kèm | Đây là đường dùng. `--base-revision` chặn ghi đè nếu ai đó vừa sửa skill |
| Template `outcomeVerification: workflow_qa` được áp dụng thế nào | Nó không nằm trong squad đã cài. Server đọc catalog nhúng trong binary (`squad-outcome-verification.json`, sinh bởi `pnpm catalog:build`) rồi tra theo cột `squad.template_key` (`server/internal/service/durable_workflow_qa_fork.go`) | Cần **deploy server mới**, và squad phải có `template_key` đúng |
| `template_key` của ba squad | P3: `sdlc_greenfield`. **P1 và P2: rỗng** (squad tạo trước khi có cột, hoặc đổi tên khi cài). Không có API, lệnh CLI hay giao diện nào đặt `template_key` sau khi tạo (`UpdateSquad` không nhận trường này) | A2 sẽ chỉ có tác dụng ở P3. P1 và P2 cần bước riêng (mục 3, bước 6) |
| Durable outcome đã chạy trên production chưa | Có. Issue vừa xong của các squad SDLC có outcome ở trạng thái `pending`, `sampled: true`, `verification_mode: full`, hạn chốt sau 7 ngày. `outcome show` ở dạng bảng không in danh sách check, nên chưa xác nhận được ghi chú "Passed by the squad's QA step"; theo lịch sử commit, hook A2 mới vào `main` ngày 2026-12-09 | Sau khi deploy, hook A2 chạy ngay trên luồng này, không cần bật cờ |
| `--until-stalled` (A1) | Skill `sdlc-squad-lead` mới gọi `delegora issue wakeup create … --until-stalled`. Điều kiện `stalled` nằm ở server (`issue_wakeup_stalled_fork.go`); cờ nằm ở CLI. CLI trên máy chạy daemon hiện chưa có cờ này (`delegora issue wakeup create --help` không liệt kê) | Phải deploy server và cài CLI mới trên máy daemon **trước** khi cập nhật skill Lead. Nếu đảo thứ tự, Lead gọi một cờ không tồn tại |
| Template agent và workflow | Không đổi từ lúc đo baseline (`git diff 688a5a8ee9..HEAD -- catalog/agents catalog/workflows` rỗng). Template squad chỉ thêm một dòng `outcomeVerification` | Không có gì để nâng cấp ở agent, squad instructions hay workflow |
| Migration | Không có (kế hoạch này không thêm file trong `server/migrations/`) | Deploy không cần chạy migration riêng |

Skill nào lệch so với production (đo bằng hash file, chỉ đọc, ngày 2026-12-09):

| Skill | Production | Thay đổi so với bản trong repo |
| --- | --- | --- |
| `sdlc-squad-lead` | rev 2 | `SKILL.md` |
| `sdlc-delivery-core` | rev 2 | `SKILL.md`; file mới `scripts/find-ruling.mjs` |
| `sdlc-harness` | rev 1, 9 file | `SKILL.md`; file mới `references/lint-pack-web.md`, `scripts/check-docs.mjs`; đổi `references/profile-web.md`, `scripts/check-harness.mjs`, `scripts/harness-metrics.mjs` |
| `sdlc-devops-release` | rev 1 | `SKILL.md`; file mới `scripts/preflight.mjs` |
| `sdlc-architecture` | rev 1 | `SKILL.md` |
| `sdlc-qa-verification` | rev 2 | `SKILL.md` |

Sáu skill còn lại (`sdlc-development`, `sdlc-bug-fix`, `sdlc-code-review`, `sdlc-product-analysis`, `sdlc-security-review`,
`sdlc-ux-design`) không đổi trong đợt này, nên không đụng tới.

## 2. Thứ tự và phụ thuộc

```
0 kiểm đọc -> 1 deploy server -> 2 CLI trên máy daemon -> 3 xác nhận A2/A1 chạy trên P3 ->
4 skill (không phụ thuộc lẫn nhau, trừ squad-lead cần bước 1-2) -> 5 wakeup cũ của Lead ->
6 template_key cho P1 và P2 -> 7 theo dõi và đo lại
```

Bước 1 và 2 phải xong trước bước 4 với `sdlc-squad-lead`. Năm skill còn lại chỉ thêm hướng dẫn và script, cập nhật trước
cũng không gãy gì, nhưng làm cùng đợt cho dễ theo dõi. Làm từng dự án một chỉ có nghĩa ở bước 5 và 6; bước 1 đến 4 là
của cả workspace.

## 3. Quy trình từng bước

### Bước 0. Kiểm đọc trước khi đổi gì (chỉ đọc)

Lưu bản sao hiện tại của sáu skill để quay lui. Thư mục lưu nằm ngoài repo (không commit).

```bash
mkdir -p ~/rollout-backup/skills
delegora skill list --output json > ~/rollout-backup/skills/list.json
for name in sdlc-squad-lead sdlc-delivery-core sdlc-harness sdlc-devops-release sdlc-architecture sdlc-qa-verification; do
  id=$(delegora skill list --output json | node -e 'const n=process.argv[1];const l=JSON.parse(require("fs").readFileSync(0,"utf8"));console.log(l.find(s=>s.name===n).id)' "$name")
  delegora skill get "$id" --with-content --output json > ~/rollout-backup/skills/"$name".json
done
```

Ghi lại `revision` của từng skill (cần cho `--base-revision`) và `template_key` của ba squad:

```bash
delegora squad list --output json | node -e 'for (const s of JSON.parse(require("fs").readFileSync(0,"utf8"))) if (/^SDLC_/.test(s.name)) console.log(s.name, s.template_key)'
```

Điều kiện đi tiếp: bản sao có đủ nội dung và file của sáu skill. Không có bản sao thì không làm bước 4.

### Bước 1. Deploy server mới **[ĐỔI PRODUCTION]**

Điều kiện: commit cần đã nằm trên `origin/main` và đã qua CI; `pnpm catalog:build` chạy được. Server nhúng catalog khi build
image, nên **image phải build sau `pnpm catalog:build`** (`make build` và các build Docker đã chạy bước này trước, theo
AGENTS.md). Không có migration.

```bash
make deploy ENV=<server-ip> SERVICES="backend"
```

Tên image theo quy ước của repo: tên `delegora`, tag `1.0.0-<ddmmyy>-<hhmmss>` (giờ build). Script `scripts/deploy.sh` kiểm
`.env` của server bằng `scripts/deploy-preflight.sh` trước khi build.

Đổi gì: backend nhận điều kiện wakeup `stalled`, hook A2 (`passByWorkflowQA`) và catalog có `outcomeVerification`. Không đổi
dữ liệu. Hành vi cũ giữ nguyên với squad chưa khai báo (squad không có `template_key` hoặc template không khai báo).

Hoàn tác: deploy lại tag image trước đó (`make deploy` với `DEPLOY_TAG=<tag cũ>` nếu image còn trên registry). Ghi tag đang
chạy trước khi deploy. Hoàn tác an toàn vì không có migration và không có dữ liệu mới bắt buộc.

Kiểm sau deploy (chỉ đọc): `delegora workspace list` và `delegora issue list --limit 1` trả kết quả bình thường. Hook A2 và
điều kiện `stalled` chỉ lộ ra khi có issue thật đi qua, nên kiểm chính thức làm ở bước 3.

### Bước 2. CLI mới trên máy chạy daemon **[ĐỔI PRODUCTION]**

Agent chạy `delegora` từ máy của daemon. Cần bản CLI có `--until-stalled`.

```bash
delegora update
delegora version
delegora issue wakeup create --help | grep -- --until-stalled
```

Điều kiện đi tiếp: dòng `--until-stalled` có trong help. Nếu bản phát hành chưa có commit `19ca0c1623`/Task 4, build CLI từ
`main` (`make build`) và thay binary theo cách máy đó đang dùng.

Đổi gì: binary `delegora` trên máy daemon; daemon chạy run mới bằng bản mới. Run đang chạy không bị ảnh hưởng.
Hoàn tác: cài lại bản trước (giữ lại binary cũ bằng `cp $(which delegora) ~/rollout-backup/delegora.prev` trước khi cập nhật).

### Bước 3. Xác nhận trên một dự án trước khi cập nhật skill (chỉ đọc, cộng một issue thật chờ tự nhiên)

Không tạo issue thử trên production. Chờ một issue P3 đi `qa → done` bằng agent QA (xảy ra trong vận hành bình thường) rồi:

```bash
delegora outcome show <issue-id> --output json
```

Mong đợi: các tiêu chí `agent_judgment` và `command` có check `pass`, verifier `system`, ghi chú
`Passed by the squad's QA step: transition … by agent …`, và run Secretary kiểm lại không được giao. Issue mà Lead đặt `done`
thẳng từ `in_review` vẫn có verifier như cũ (chấp nhận 2 và 3 của A2 trong spec).

Nếu check không xuất hiện: dừng, hoàn tác bước 1 nếu có lỗi, không đi tiếp tới bước 4.

### Bước 4. Cập nhật sáu skill **[ĐỔI PRODUCTION]**

Mỗi skill: một lệnh `skill update` cho nội dung `SKILL.md` và một lệnh `skill files upsert` cho mỗi file mới hoặc đổi (bảng ở
mục 1). `--base-revision` là `revision` ghi ở bước 0; nếu ai đó vừa sửa skill, lệnh báo xung đột và không ghi gì.

Mô tả (`--description`) không đổi nên không truyền. Nội dung lấy từ chính repo, nhánh `main` đã deploy:

```bash
cd <thư mục repo>/catalog/skills/builtin
id_lead=$(delegora skill list --output json | node -e 'const l=JSON.parse(require("fs").readFileSync(0,"utf8"));console.log(l.find(s=>s.name==="sdlc-squad-lead").id)')
delegora skill update "$id_lead" --content-file sdlc-squad-lead/SKILL.md --base-revision <revision ở bước 0>
```

Lặp lại cho từng skill với đúng `<id>` và `<revision>`:

```bash
delegora skill update <id> --content-file sdlc-delivery-core/SKILL.md --base-revision <rev>
delegora skill files upsert <id> --path scripts/find-ruling.mjs --content-file sdlc-delivery-core/scripts/find-ruling.mjs

delegora skill update <id> --content-file sdlc-harness/SKILL.md --base-revision <rev>
delegora skill files upsert <id> --path references/lint-pack-web.md --content-file sdlc-harness/references/lint-pack-web.md
delegora skill files upsert <id> --path references/profile-web.md --content-file sdlc-harness/references/profile-web.md
delegora skill files upsert <id> --path scripts/check-docs.mjs --content-file sdlc-harness/scripts/check-docs.mjs
delegora skill files upsert <id> --path scripts/check-harness.mjs --content-file sdlc-harness/scripts/check-harness.mjs
delegora skill files upsert <id> --path scripts/harness-metrics.mjs --content-file sdlc-harness/scripts/harness-metrics.mjs

delegora skill update <id> --content-file sdlc-devops-release/SKILL.md --base-revision <rev>
delegora skill files upsert <id> --path scripts/preflight.mjs --content-file sdlc-devops-release/scripts/preflight.mjs

delegora skill update <id> --content-file sdlc-architecture/SKILL.md --base-revision <rev>
delegora skill update <id> --content-file sdlc-qa-verification/SKILL.md --base-revision <rev>
delegora skill update <id> --content-file sdlc-squad-lead/SKILL.md --base-revision <rev>
```

Thứ tự khuyến nghị: `sdlc-delivery-core`, `sdlc-devops-release`, `sdlc-harness`, `sdlc-architecture`,
`sdlc-qa-verification`, rồi `sdlc-squad-lead` cuối cùng (nó dẫn tới các skill kia).

Ghi chú: file `scripts/*.mjs` có thể có quyền thực thi khác; skill lưu nội dung, không lưu quyền. Phần `files upsert` lặp
được (ghi đè theo `--path`). Skill được cập nhật tại chỗ, nên run **đang chạy** vẫn dùng nội dung đã nạp; run mới dùng bản mới.

Đổi gì: hành vi của agent trong các run kế tiếp ở cả ba squad (Lead dùng `--until-stalled`, tra ruling trước khi block,
ghi tiêu chí nghiệm thu lên issue, preflight môi trường, bản kiểm thuật ngữ).

Hoàn tác từng skill: đọc lại bản sao ở bước 0 và ghi ngược. Lấy `revision` mới bằng `skill get`, rồi:

```bash
node -e 'const d=JSON.parse(require("fs").readFileSync(process.argv[1],"utf8"));require("fs").writeFileSync("/tmp/skill-md.txt",d.content)' ~/rollout-backup/skills/<tên>.json
delegora skill update <id> --content-file /tmp/skill-md.txt --base-revision <revision hiện tại>
```

File kèm: ghi lại nội dung cũ bằng `skill files upsert` theo bản sao. File **mới** (`find-ruling.mjs`, `preflight.mjs`,
`check-docs.mjs`, `lint-pack-web.md`) không có bản cũ để ghi; xóa bằng `delegora skill files delete <id> <file-id>` (lấy
`file-id` từ `delegora skill files list <id>`) hoặc để nguyên, vì SKILL.md cũ không nhắc tới chúng nên vô hại.

Kiểm sau cập nhật (chỉ đọc): `delegora skill get <id>` cho `revision` tăng và `content_size` khớp độ dài file trong repo;
`delegora skill files list <id>` có đủ file.

### Bước 5. Wakeup định kỳ cũ của Lead **[ĐỔI PRODUCTION]**

Skill mới không tự xóa wakeup 2 giờ đã tạo trước đây. Chúng hết hạn theo `--expires-in` đã đặt; trong lúc đó Lead vẫn bị đánh
thức mỗi 2 giờ ở request đó. Với mỗi request đang chạy có wakeup cũ:

```bash
delegora issue wakeup list <request-id>
delegora issue wakeup disable <request-id> <wakeup-id>
```

Lead ở lần chạy kế tiếp đọc skill mới và tự đăng ký wakeup `--until-stalled`; kiểm lại bằng `wakeup list`. Nên dùng `disable`
(đảo ngược được bằng `wakeup update`, vì cấu hình còn) thay vì `delete` (xóa và rút run chưa chạy).

Chỉ làm sau khi chắc Lead đã đăng ký wakeup mới, nếu không request không còn gì đánh thức Lead. Làm từng dự án một: P3 trước,
rồi P1, P2.

### Bước 6. `template_key` cho P1 và P2 (để A2 áp dụng) **[ĐỔI PRODUCTION, cần quyết định riêng]**

Chỉ cần nếu chủ sở hữu muốn A2 ở P1 và P2. Không có API nên có hai cách; chọn một:

- **A. Một câu lệnh SQL trên cơ sở dữ liệu production** (cần quyền DB; sao lưu trước; `squad.template_key` không là khóa ngoại):

  ```sql
  UPDATE squad SET template_key = 'sdlc_greenfield' WHERE id = '<squad-id P1>' AND template_key IS NULL;
  UPDATE squad SET template_key = 'sdlc_greenfield' WHERE id = '<squad-id P2>' AND template_key IS NULL;
  ```

  Hoàn tác: `UPDATE squad SET template_key = NULL WHERE id = '<squad-id>'`. Tác dụng phụ đã kiểm: template `sdlc_greenfield`
  không khai báo tiêu chí outcome tự động, không có quy tắc ký duyệt, nên chỉ thêm hook A2. Mã đọc `template_key` ở các chỗ
  khác (`signoff_fork.go`, `regulation_watch_fork.go`, `durable_squad_criteria_fork.go`) cần đối chiếu lại một lần trước khi
  chạy, vì danh sách này có thể đã đổi.
- **B. Thêm `template_key` vào `PATCH /squads/{id}` và `delegora squad update`.** Việc code nằm ngoài tài liệu này; cần một
  issue riêng và một lần deploy. Sạch hơn và để lại dấu vết kiểm toán.

Nếu không làm bước này, P1 và P2 vẫn nhận mọi thay đổi khác; chỉ A2 không có tác dụng ở hai dự án đó, và khi đo lại số Secretary
verifier ở P1, P2 sẽ không giảm. Ghi rõ điều đó trong `result.md`.

### Bước 7. Theo dõi sau phát hành (chỉ đọc)

Trong 24 giờ đầu sau bước 4: chạy lại mục "Kiểm tra nhanh" bên dưới trên mỗi dự án. Dấu hiệu phải hoàn tác: Lead gọi lệnh lỗi
(`unknown flag`), request không có wakeup nào đánh thức Lead, hoặc issue qua QA không có check `pass` của hệ thống mà cũng
không có verifier.

Kiểm tra nhanh:

```bash
delegora issue wakeup list <request-id> --output json
delegora outcome show <issue-id> --output json
```

## 4. Tóm tắt các bước đổi production

| Bước | Thay đổi | Hoàn tác | Cần đồng ý rõ |
| --- | --- | --- | --- |
| 1 | Deploy image backend mới | Deploy lại tag trước | Có |
| 2 | CLI mới trên máy daemon | Cài lại binary cũ | Có |
| 4 | Cập nhật sáu skill của workspace (ba squad cùng lúc) | Ghi lại từ bản sao bước 0 | Có |
| 5 | Tắt wakeup 2 giờ cũ của Lead, từng request | `wakeup update` bật lại | Có, theo từng dự án |
| 6 | Đặt `template_key` cho P1 và P2 | `SET template_key = NULL` | Có, quyết định riêng |

Bước 0, 3 và 7 chỉ đọc.

## 5. Đo lại

**Khi nào.** Sau khi mỗi dự án hoàn thành hai epic kể từ ngày bước 4 xong (kế hoạch Task 16 Step 5; spec mục 4). Đếm epic
bằng số epic có issue `done` mới sau ngày phát hành, tính theo từng dự án. Dự án nào chưa đủ hai epic thì ghi "chưa đủ mẫu"
và không đưa vào kết luận.

**Lệnh** (chạy lại đúng cách của baseline; mọi lệnh đều đọc):

```bash
# 1. Danh sách issue của dự án
delegora project list --output json
delegora issue list --project <project-id> --limit 100 --offset <n> --output json
# 2. Dữ liệu từng issue
delegora issue runs <issue-id> --output json
delegora issue timeline <issue-id> --activity-only --output json
delegora issue comment list <issue-id> --output json
delegora agent list --output json
# 3. Số đo của harness (cùng phiên bản số đo `metric_version` 3 trở lên)
node catalog/skills/builtin/sdlc-harness/scripts/harness-metrics.mjs --issues <id,id,...> --output json
# hoặc đọc từ thư mục đã tải: node harness-metrics.mjs --from-dir <dir>
```

Chỉ tính issue tạo hoặc chạy **sau** ngày phát hành; issue cũ làm nhiễu. Lưu dữ liệu thô ngoài repo.

**Cách tính từng dòng** (giữ đúng định nghĩa ở baseline mục 1, 2 và 4, để so sánh được):

| Số đo | Cách lấy |
| --- | --- |
| Lượt Lead không bình luận / request | baseline mục 4.1: run Lead đã kết thúc không có comment `source_task_id`, im lặng khi không đổi trạng thái hay người nhận trong khoảng chạy; nhóm theo issue có run |
| Lượt Secretary verifier / issue đã qua QA | baseline mục 2: run Secretary bắt đầu sau `qa → done` do agent; thêm `delegora outcome show` để xác nhận không còn task verifier |
| Sent-back do môi trường / epic | baseline mục 4.2: blocker `environment` và sent-back đọc tay |
| Run / issue giao được, first-pass rate | `harness-metrics` (M3, M2) |

Các script phân tích baseline là script tạm, chưa vào repo. Việc đưa hai phép đo mới (Lead im lặng theo request, sent-back do
môi trường) vào `harness-metrics.mjs` là việc tiếp theo nên làm trước lần đo lại, để hai lần đo dùng cùng một mã.

**Mẫu `result.md`** (đặt tại `docs/specs/sdlc-prompt-to-tools/result.md`, chỉ số tổng hợp theo P1, P2, P3, không tên người, tên
dự án, ID hay log):

```markdown
# Kết quả sau khi đưa kiểm soát từ prompt vào công cụ

Ngày đo: <YYYY-MM-DD>. Phát hành: <YYYY-MM-DD> (bước 1, 2, 4 của [rollout.md](rollout.md)). Baseline: [baseline.md](baseline.md).
Số epic đo sau phát hành: P1 <n>, P2 <n>, P3 <n>. A2 áp dụng ở: <P3 / P1, P2, P3>.

| Số đo | Dự án | Trước | Sau | Thay đổi | Mục tiêu | Kết luận |
| --- | --- | --- | --- | --- | --- | --- |
| Lượt Lead không bình luận / request (tổng) | P1 | 27 | <n> | <±%> | giảm ≥ 80% | đạt / chưa / chưa đủ mẫu |
| | P2 | 21 | <n> | | | |
| | P3 | 28 | <n> | | | |
| Lượt Secretary verifier / issue SDLC đã qua QA | P1 | 35 / 36 | <a> / <b> | | giảm ≥ 80% | |
| | P2 | 14 / 14 | <a> / <b> | | | |
| | P3 | 31 / 32 | <a> / <b> | | | |
| Sent-back do môi trường (tổng) / epic | P1 | 3 / 24 | <a> / <b> | | giảm ≥ 50% | |
| | P2 | 2 / 45 | <a> / <b> | | | |
| | P3 | 1 / 24 | <a> / <b> | | | |
| Blocker `environment` (tổng) / epic | P1 | 3 / 24 | | | giảm ≥ 50% | |
| | P2 | 5 / 45 | | | | |
| | P3 | 7 / 24 | | | | |
| Run / issue giao được (median / p90) | P1 | 5 / 11 | | | giảm | |
| | P2 | 10 / 26 | | | | |
| | P3 | 2 / 13 | | | | |
| First-pass rate (M2) | P1 | 67% | | | không giảm | |
| | P2 | 50% | | | | |
| | P3 | 90% | | | | |
| M10 run im lặng (giới hạn trên) | P1 | 22 | | | giảm | |
| | P2 | 20 | | | | |
| | P3 | 26 | | | | |

## Giới hạn của lần đo này

- Cỡ mẫu: <số epic, số issue>. Các số là mô tả, không phải bằng chứng nguyên nhân.
- Sau phát hành có thay đổi nào khác ảnh hưởng (đổi mô hình, đổi yêu cầu, đổi máy)? <ghi>
- Phép đo nào đổi định nghĩa so với baseline? <ghi, hoặc "không">

## Điều đã xảy ra với mỗi hạng mục

Với từng hạng mục A1, A2, B1, C1, C2, D1, D2, D3, E1, E2: có chạy không (bằng chứng: comment hoặc check), có tác dụng phụ
không mong muốn không.

## Quyết định

Giữ, chỉnh, hoặc hoàn tác từng hạng mục. Hạng mục không đạt mục tiêu: nêu giả thuyết vì sao và việc tiếp theo.
```

Cột "Trước" ở A2 lấy từ baseline mục 2 (Secretary sau `qa → done` / issue hoàn tất bằng `qa → done`). Các số còn lại lấy từ
baseline mục 1 và 4. Nếu lần đo lại đổi cách đo, ghi ở "Giới hạn" thay vì đổi số "Trước".
