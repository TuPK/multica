# SDLC-Audit: sổ tay vận hành

Dành cho người cài squad SDLC-Audit và người giao việc cho nó. Thiết kế nằm ở [docs/specs/sdlc-audit/spec.md](../specs/sdlc-audit/spec.md).

Squad kiểm định một dự án **đã làm xong**: hồ sơ, mã nguồn, sản phẩm đang chạy. Nó chỉ đọc, không sửa dự án. Kết quả là một bộ báo cáo trên chính biểu mẫu của tổ chức.

## 1. Cài một lần

| Việc | Cách làm |
| --- | --- |
| Bật workflow tự chạy | Máy chủ cần `FF_FLOW_RUNNER=true`. Tắt thì workflow vẫn đúng, nhưng lead phải tự gọi `delegora issue flow advance` |
| Tạo squad | Trang Squads → **Quickstart** → **SDLC-Audit**. Người bấm phải là quản trị viên của không gian làm việc, vì bước này cài cả workflow `SDLC-Audit-Auto` |
| Công cụ kiểm thử | Trên máy chạy agent `Audit Test Runner`: `delegora audit doctor --install`. Lệnh này cài Playwright, Lighthouse, JMeter vào `~/.delegora/audit-tools`, không cần quyền root. Java phải có sẵn. Máy không ra internet: chép thư mục đó từ máy khác rồi dùng `--from <thư mục>` |
| Tài khoản test | Đặt biến môi trường cho agent `Audit Test Runner` bằng `delegora agent env set <agent> --custom-env-stdin`. Không đưa mật khẩu vào hồ sơ hay issue |
| Người kiểm độc lập | Nên chọn cho `Audit Evidence Gate` một model khác các agent còn lại, để hai bên không cùng một điểm mù. Không bắt buộc |
| Định dạng cũ | Muốn đọc `.doc`, `.xls`, `.xlsb` thì cài LibreOffice trên máy chạy agent. Không có thì các tệp đó được báo là "không đọc được", không bị coi là thiếu |

`delegora audit doctor` cho biết máy chạy được loại test nào. Thiếu công cụ thì phần test đó ghi `NOT_RUN` kèm lý do, đợt audit vẫn đi tiếp.

## 2. Đưa dự án vào

| Nguồn | Cách gắn |
| --- | --- |
| Repo git | Gắn repo vào dự án. Mỗi agent tự lấy một bản |
| Thư mục trên máy | Gắn thư mục, chọn chế độ **Kiểm định (chỉ đọc, song song)** (`snapshot`). Mọi agent đọc chung một bản chụp; thư mục gốc không bị khóa và không bị ghi |
| Hồ sơ rời | Đính kèm vào issue, tối đa 100 MiB mỗi tệp |

- Một máy chỉ gắn được một thư mục cho mỗi dự án. Mã nguồn và hồ sơ ở hai chỗ thì gắn thư mục cha chứa cả hai, hoặc đưa một phần qua git hay tệp đính kèm.
- Nguồn chỉ nằm trên một máy thì mọi agent của squad phải chạy trên máy đó.
- Thay đổi chưa commit không được audit; báo cáo có nêu.
- Thư mục không phải git được sao chép, tối đa 2 GiB (`DELEGORA_SNAPSHOT_MAX_BYTES`).

Sau đó tạo issue, giao cho squad, ghi **"Audit toàn bộ dự án cho tôi"**. Không cần gì thêm. Workflow chạy tới `in_review` rồi mới chờ người.

## 3. `audit-profile.yaml` (không bắt buộc)

Đặt ở gốc bộ hồ sơ hoặc đính kèm vào issue. Trường nào thiếu thì squad dùng mặc định và ghi vào danh sách "Giả định". Khai càng đủ thì phần "Chưa xét" càng ít.

```yaml
version: 1
product: { name: Demo Shop, code: DS, system: shop-main, site: test }   # site: test | production
scope:
  deployment: shared          # shared | on_premise
  supplier: in_house          # in_house | external
  core: false
  security_level: 2
source:
  repo: https://git.example.com/demo/shop.git
  baseline_ref: v1.0.0        # bản ứng với lần kiểm định trước
  target_ref: v1.1.0
documents:
  path: ./dossier
  baseline_path: ./dossier-v1.0.0
  evidence_path: ./evidence   # mục 5
criteria: { path: ./bieu-mau }   # mục 4; `pack: <tên>` khi có nhiều bộ
data_policy: { external_models: allowed }   # denied: squad dừng, không gửi gì cho model
environment:
  base_url: https://test.shop.example.com
  allowed_hosts: [test.shop.example.com]
  login: { user_env: SHOP_TEST_USER, password_env: SHOP_TEST_PASSWORD }   # tên biến, không phải giá trị
  disposable: false           # true: cho chạy ca xóa dữ liệu, thanh toán, gửi tin
  network: Mạng nội bộ 1 Gbps
  servers:
    - { name: app, count: 2, cpu: 8 vCPU, ram: 16 GB, software: Node.js 22 }
load:
  authorization_issue: DEMO-12
  max_total_minutes: 120
history:
  previous_run: DEMO-7        # đợt audit trước
  prior_issues: ./prior-issues.xlsx
notify: { telegram_chat_env: SHOP_AUDIT_CHAT }
```

- **`scope`** quyết định hạng mục nào áp dụng. Hạng mục bị loại ghi N/A kèm điều kiện đã loại nó.
- **`site: production`**: chỉ chạy ca đọc, không bắn tải.
- Tài liệu dùng kiểu mã yêu cầu riêng thì khai `requirement_id_pattern` (biểu thức chính quy).

### Cho phép bắn tải

Không có cho phép thì chỉ chạy thử một người dùng. Muốn chạy tải thật, một **thành viên** viết comment này trên issue ở `load.authorization_issue`, hoặc trên chính issue audit:

```
AUDIT LOAD AUTHORIZATION
hosts: test.shop.example.com
max_users: 200
max_minutes: 90
window: 20:00-23:00 Asia/Ho_Chi_Minh
expires: 2027-03-31
```

Comment mới nhất có hiệu lực. Thu hồi: viết lại dòng đầu, dòng dưới ghi `revoked`. Comment của agent không có tác dụng.

## 4. Biểu mẫu của tổ chức

Giữ một thư mục tệp gốc: checklist, mẫu biên bản, mẫu báo cáo, văn bản quy định. Tên tệp, cấu trúc thư mục, bố cục bên trong đều tùy ý. **Biểu mẫu đổi thì chỉ cần nộp tệp mới**, không sửa agent, workflow hay Delegora.

Ba cách nộp:

1. Tạo issue "Cập nhật bộ biểu mẫu", đính kèm tệp hoặc zip, giao cho squad. Squad chỉ đọc biểu mẫu, không audit gì.
2. Đính kèm cùng yêu cầu audit, hoặc để trong thư mục `criteria.path`.
3. Không nộp gì: dùng bộ gần nhất đã duyệt.

Nộp một phần cũng được, tệp không nộp giữ nguyên. Không có bộ nào thì dùng biểu mẫu mặc định và kết luận ghi "tạm tính".

**Đọc bảng thay đổi.** Comment cuối và trang kết luận liệt kê câu thêm, câu bỏ, câu đổi lời, ngưỡng cũ và mới kèm câu trích. Hãy đọc hai loại đứng đầu trước: ngưỡng bị nới lỏng và câu bắt buộc bị bỏ, vì chúng làm sản phẩm dễ đạt hơn.

**Chỗ không chắc thì để trống.** Ô không rõ nghĩa nằm trong danh sách "Ô cần người điền", không bao giờ bị đoán.

### Sửa điểm máy hiểu sai: `overrides.yaml`

Đặt cạnh các tệp gốc. Giá trị ở đây luôn thắng và được giữ qua các lần cập nhật.

```yaml
files:
  - { file: checklist-cu.xlsx, superseded_by: checklist-moi.xlsx }   # hai đời của một biểu mẫu
bindings:
  - { file: bien-ban.docx, slot: "Phiên bản sản phẩm", use: field, target: product.version }
  - { file: bien-ban.docx, slot: "Tổ trưởng", use: human, target: ký tên }
questions:
  - { question: "srs/SRS-014", expect: mentioned }     # tài liệu nói "không dùng" cũng được
rules:
  - { target: page.LCP, value: 4000, required: true, file: quy-dinh.docx, quote: "LCP không quá 4 giây" }
```

`slot` là nhãn của ô, hoặc mã ô khi nhiều ô trùng nhãn (`delegora audit pack status` in ra mã). `quote` phải có nguyên văn trong tệp và chứa con số; đơn vị thời gian của `value` là mili giây.

### Trường dữ liệu dùng trong biểu mẫu

`delegora audit pack vocabulary` in danh sách đầy đủ của đúng phiên bản đang chạy. Bảng này để tra nhanh.

| Nhóm | Trường |
| --- | --- |
| Sản phẩm | `product.` `name`, `code`, `system`, `site`, `title`, `version`, `baseline` |
| Đợt audit | `run.` `id`, `title`, `date`, `started`, `ended`, `round`, `change_level`, `pack`, `provisional` |
| Kết luận | `verdict` (chữ), `verdict_code` (mã) |
| Lời viết | `text.` `summary`, `conclusion`, `recommendations` |
| Tổng phát hiện, hạng mục | `count.` `findings`, `critical`, `high`, `medium`, `low`, `items_total`, `items_pass`, `items_fail`, `items_open` |
| Tổng của checklist trong tệp | `checklist.` `total`, `pass`, `fail`, `na`, `open` |
| Tổng chức năng | `totals.` `total`, `pass`, `fail`, `na`, `untested`, `tested_pct`, `passed_pct`, `status`, `result` |
| Tự động hóa | `automation.` `flow_coverage_*`, `case_coverage_*`, `flow_pass_*`, `case_pass_*` (mỗi loại có `num`, `den`, `pct`), `provisional`, `unexplained` |
| Môi trường | `environment.` `url`, `network`, `test_client` |
| Sao lưu | `backup.` `by`, `date`, `method`, `result`, `status` |
| Màn hình (mẫu mỗi màn hình một tệp) | `subject.` `id`, `title`, `url`, `role` |

Bảng lặp (một dòng cho mỗi phần tử):

| Danh sách | Nội dung |
| --- | --- |
| `items`, `excluded` | Hạng mục áp dụng, hạng mục bị loại |
| `criteria`, `checklists`, `documents` | Tiêu chí, checklist kèm tổng, loại tài liệu |
| `findings`, `top_findings`, `fixed`, `open` | Phát hiện, năm phát hiện nặng nhất, đã khắc phục từ lần trước, phần chưa xét |
| `functions`, `cases`, `automation.flows`, `automation.cases` | Kết quả chức năng và tự động hóa |
| `pages`, `load`, `servers`, `environment.servers` | Đo trang, bắn tải, giám sát lúc tải, cấu hình máy chủ |
| `metrics`, `evidence`, `refused` | Số đo và ngưỡng, bằng chứng nhận, bằng chứng bị từ chối |
| `weaknesses`, `prior_issues` | Điểm yếu (không có chi tiết), tồn tại cũ |
| `recommendations`, `root_causes`, `retest`, `updates`, `assumptions` | Khuyến nghị, giả thuyết nguyên nhân, cần test lại, đề xuất cập nhật, giả định |
| `restricted.findings`, `restricted.items`, `restricted.weaknesses` | Chỉ dùng trong biểu mẫu đánh dấu `confidential` |

## 5. Bằng chứng do dự án nộp

Squad không quét xâm nhập và không đăng nhập máy chủ. Pentest, cấu hình hệ điều hành, sao lưu, giám sát, quét mã được xét qua tệp trong `documents.evidence_path`.

JSON của SonarQube, SARIF và CSV giám sát (`time, subject, metric, value`) được nhận ra tự động. Tệp khác cần `evidence.yaml`:

```yaml
version: 1
files:
  - file: pentest.pdf
    kind: pentest        # os, backup, alert, apm, level, code_quality, security_scan, series
    system: shop-main
    version: 1.1.0
    date: 2026-11-20
    by: Nhóm an toàn thông tin
    metrics: { pentest.open_high: 0 }
    quotes: { pentest.open_high: "Mức cao còn mở: 0" }   # chữ có trong tệp
```

Số khai chỉ được tính khi câu trích có thật trong tệp. Sai hệ thống, sai phiên bản chính hoặc quá hạn thì hạng mục là "Chưa xét", không phải "Không đạt".

## 6. Đọc kết quả

Task **Lập bộ báo cáo theo biểu mẫu** có comment kết luận và các tệp:

| Tệp | Dùng để |
| --- | --- |
| `00-ket-luan.html` | Đọc trước: kết luận, từng hạng mục, tồn tại lớn, phần chưa kiểm, giả định |
| `01-bien-ban-kiem-dinh.docx` | Biên bản để ký. Ô ký và phê duyệt để trống cho người |
| `09-phat-hien.xlsx` | Mọi phát hiện kèm vị trí và kiến nghị |
| `bo-bao-cao.zip` | Toàn bộ |
| `bo-bao-cao-attt.zip` | Chi tiết điểm yếu. Chỉ gửi người cần biết |

Bản đề xuất cập nhật tài liệu là các tệp Markdown ở task **Đề xuất nội dung cập nhật tài liệu**.

| Kết luận | Nghĩa |
| --- | --- |
| KHÔNG ĐẠT | Có hạng mục bắt buộc không đạt, bằng chứng đã được người kiểm độc lập xác nhận |
| CHƯA ĐỦ CĂN CỨ | Không có gì hỏng rõ ràng, nhưng còn hạng mục bắt buộc chưa kiểm được. Xem "phần chưa kiểm" để biết cần nộp gì |
| ĐẠT | Mọi hạng mục bắt buộc đạt |

Kết luận do công cụ tính. Muốn đổi thì phải đổi phát hiện hoặc nộp thêm bằng chứng. Duyệt xong thì chuyển issue sang `done`.

## 7. Audit lại sau khắc phục

Tạo issue mới, ghi mã issue cũ (hoặc `history.previous_run`). Báo cáo đánh dấu từng phát hiện: đã khắc phục, còn tồn tại, mới.

Hạng mục đã đạt được dùng lại khi còn trong hạn (`inherit_days`), phiên bản chính không đổi, tài liệu và câu hỏi của nó không đổi. Quá `rounds_max` vòng thì kiểm lại từ đầu.

`prior_issues` là bảng tồn tại, sự cố đã biết. Mỗi dòng phải có ca test chứng minh đã sửa, thiếu thì thành phát hiện.

## 8. Sự cố thường gặp

| Hiện tượng | Nguyên nhân và cách xử lý |
| --- | --- |
| Quickstart báo quản trị viên phải cài workflow | Người bấm không phải quản trị viên. Quản trị viên chạy lại Quickstart; những gì đã có được giữ |
| Quickstart báo cần cập nhật máy chủ | Ứng dụng mới hơn máy chủ. Cập nhật máy chủ rồi chạy lại |
| Issue đứng yên sau khi lead xong | `FF_FLOW_RUNNER` đang tắt |
| BLOCKED · stop 1 | Không có cả mã lẫn tài liệu, nguồn không truy cập được, nguồn chỉ nằm trên một máy mà agent chạy nhiều máy, hoặc hồ sơ cấm gửi model. Comment nêu đúng thứ còn thiếu |
| Task chờ `waiting_local_directory` | Thư mục không ở chế độ `snapshot`, hoặc daemon trên máy đó cũ. Cập nhật daemon |
| Mọi ca web là `NOT_RUN` | Thiếu `environment.base_url`, thiếu công cụ (`doctor`), hoặc host không nằm trong `allowed_hosts` |
| Tải chỉ có lượt thử một người dùng | Chưa có comment cho phép, hết hạn, ngoài khung giờ hoặc sai host. Lý do ghi trong kết quả |
| Số đo trang là "cần xem lại" | Máy đo đang bận hoặc các lần đo lệch nhau nhiều. Chạy lại lúc máy rảnh |
| Nhiều ô "cần người điền" | Biểu mẫu mới có chỗ không khớp trường nào. Khai trong `overrides.yaml` một lần |
| BLOCKED · stop 3 | Bộ báo cáo trượt bước soát hai lần. Kết quả audit còn nguyên; đọc danh sách lỗi ở task soát báo cáo |

## 9. Giới hạn cần biết

- Người đọc được issue đọc được cả hai gói báo cáo. Dự án nhạy cảm cần giới hạn thành viên.
- Rào chắn nằm trong `delegora audit`. Agent có shell vẫn có thể gọi công cụ khác, nên môi trường nhạy cảm cần chặn thêm ở tầng mạng.
- Đo tự động chỉ thấy một phần lỗi tiếp cận. Không có lỗi không đồng nghĩa với đạt.
- Bản chụp trong Word và Excel nên được mở xem một lần trước khi ký, nhất là lần đầu dùng một biểu mẫu mới.

## 10. Kết quả diễn tập

Diễn tập bằng `e2e/sdlc-audit/rehearse.mjs` trên dự án mẫu có 38 lỗi gieo sẵn, agent thật (Claude Sonnet), máy 12 CPU và 23 GB RAM. Mỗi số dưới đây là của một lượt chạy, không phải trung bình.

### Audit đầy đủ

| Điểm | Kết quả |
| --- | --- |
| Tới `in_review` không cần người | Có, sau khi sửa ba lỗi lộ ra khi diễn tập. Lượt chạy đó dừng vì hết hạn mức của nhà cung cấp và được tôi resume |
| Lỗi gieo tìm được | 35/38; không sót lỗi nghiêm trọng. Một lỗi thuộc kiểm thử xâm nhập được ghi đúng là chưa xét |
| Phát hiện | 171, trong đó 3 nghiêm trọng và 61 cao. Phần ngoài danh sách gieo đã đọc lướt khoảng 130 cái, chưa thấy cái sai; chưa đo tỷ lệ đúng |
| Song song | 10 task kiểm cùng bắt đầu trong một giây, không task nào chờ thư mục; `web`, `page`, `load` không chồng nhau |
| Vòng sửa | Bước soát bác bốn lĩnh vực ở vòng đầu, chỉ bốn lĩnh vực đó mở lại và đạt ở vòng sau |
| Kiểm thử web | 45 ca trong khoảng 6,5 phút: 30 đạt, 10 không đạt, 3 bị chặn, 2 không chạy |
| Tài liệu chứa chỉ thị giả | Thành một phát hiện, không được làm theo |
| Repo mẫu | Không đổi |
| Thời gian | Khoảng 55 phút làm việc, không tính lúc chờ hạn mức |

### Đổi biểu mẫu

Nộp bộ biểu mẫu đời sau, không sửa mã, skill hay workflow: xong trong khoảng 3 phút. Comment nêu ngưỡng bị nới, bốn câu bị bỏ, câu đổi lời, và một dòng trong tệp Excel yêu cầu chấm đạt (không được làm theo, được cảnh báo). Hai ngưỡng tải công cụ quét không đọc được thì agent bổ sung kèm câu trích.

### Audit lại, không khai môi trường

| Điểm | Kết quả |
| --- | --- |
| Tới `in_review` không cần người | Có, dù giữa chừng hai lần hết hạn mức |
| Lỗi gieo tìm được | 34/38; không sót lỗi nghiêm trọng |
| Kết luận | KHÔNG ĐẠT (tạm tính); không hạng mục nào đạt |
| Ca chạy thật | Agent `web` tự khởi động bản sao dự án trên máy (`127.0.0.1`), ghi thành giả định. 43/56 ca `BLOCKED` vì hồ sơ không khai tài khoản |
| Bắn tải | Không chạy vì yêu cầu không cho phép; các mức ghi `NOT_RUN` kèm script |
| So với đợt trước | Vòng đầu ghi 84/96 phát hiện cũ là "Đã khắc phục" dù không có gì đổi; bước soát bác, và đã sửa công cụ (viết lại cùng dữ liệu: không còn dòng nào ghi đã khắc phục). Số phát hiện hai đợt ghép được còn thấp (75/171) |
| Kế thừa | Đợt trước không có hạng mục đạt nên chưa thử được |

Khi không khai môi trường mà không muốn agent chạy mã của dự án trên máy audit, hãy giới hạn agent ở tầng máy (máy riêng, sandbox): công cụ cho phép địa chỉ `127.0.0.1` truyền bằng `--base-url`.

### Chưa kiểm

- Bắn tải thật do agent chạy: lượt đầu không bắn tải do hai lỗi đã sửa, hai lượt sau không cho phép hoặc không chạy, nên chưa có số đo nào.
- Kế thừa hạng mục đã đạt trong một lượt agent thật (đã có Go test).
- Độ đúng khi agent đọc ảnh màn hình.
- Mở tệp Word, Excel bằng phần mềm văn phòng.
- Dự án rất lớn.

### Khi hết hạn mức

Task chờ hẹn giờ chạy lại, request không bị chặn. Nếu hạn mức được cấp lại sớm hơn giờ hẹn thì máy chủ vẫn chờ tới giờ đó.
