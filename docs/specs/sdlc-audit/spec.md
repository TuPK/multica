# SDLC-Audit: squad kiểm định hồ sơ, mã nguồn và chất lượng của một dự án

Trạng thái: đã duyệt, đã dựng xong lát 1–5, đang diễn tập (lát 6); cách dùng ở [sổ tay](../../engineering/sdlc-audit-runbook.md), kế hoạch ở [plan.md](plan.md). Ngày: 2026-12-24, trên HEAD `9daeaff2ae`. Bản 4: biểu mẫu, checklist, ngưỡng của tổ chức đổi thì chỉ cần thay tệp gốc; không sửa agent, workflow hay Delegora (mục 5.3, 5.7).

Ngôn ngữ: tiếng Việt; định danh, đường dẫn, lệnh giữ nguyên tiếng Anh. Đường dẫn kèm "(mới)" là phần thêm bởi tính năng này. Mục 14 liệt kê những điều chưa kiểm chứng.

## 1. Mục đích

Một dự án vừa phát triển xong cần được kiểm định trước khi phát hành: hồ sơ có đủ và đúng không, tài liệu có khớp mã nguồn không, sản phẩm có chạy đúng và đủ nhanh không. Hiện việc này làm thủ công.

Kết quả cần đạt: người dùng gắn dự án, giao cho squad một issue như "Audit toàn bộ dự án cho tôi", rồi nhận một bộ báo cáo **theo đúng biểu mẫu của tổ chức cho từng hạng mục**, mà mỗi kết luận mở ra được bằng chứng của nó. Không phải trả lời câu hỏi nào ở giữa.

**Mục tiêu**

- G1. Một câu yêu cầu là đủ để chạy khi dự án đã gắn repo và hồ sơ.
- G2. Bản đầu gồm cả audit tĩnh và kiểm thử động: test web, JMeter, Lighthouse.
- G3. Mọi phát hiện có bằng chứng kiểm lại được bằng lệnh.
- G4. Cùng một tập phát hiện luôn cho cùng điểm và cùng kết luận.
- G5. Tổ chức đổi biểu mẫu, checklist, ngưỡng hay mẫu báo cáo thì chỉ thả tệp gốc mới vào. Không sửa mã, skill, workflow, và không phải chèn dấu hay khai cấu hình cho tệp mới.
- G6. Việc độc lập chạy song song, việc phụ thuộc chờ đúng thứ nó cần; ai chờ ai đọc được từ workflow.
- G7. Mỗi hạng mục kiểm định có checklist đã trả lời từng câu, kết luận riêng và biểu mẫu kết quả riêng, mở được bằng Word và Excel.

**Không phải mục tiêu**: sửa mã hay tài liệu của dự án; quét lỗ hổng bảo mật chủ động; chẩn đoán sâu backend/CSDL cần APM; test ứng dụng di động; kết nối trực tiếp hệ quản lý tài liệu.

**Điều sẽ khiến việc này thất bại dù chạy được**

- Báo "Đạt" cho phần chưa kiểm.
- Phát hiện sai nhiều đến mức người đọc bỏ qua cả báo cáo.
- Bắn tải vào hệ thống không được phép.
- Biểu mẫu đổi mà squad vẫn điền theo bản cũ, hoặc điền nhầm ô, và không ai biết.

## 2. Phương án đã cân nhắc

| Phương án | Được | Mất |
| --- | --- | --- |
| Audit tĩnh trước, kiểm thử sau | Ít rủi ro nhất | Bản đầu không trả lời được "sản phẩm có chạy đúng không" |
| **Đủ cả kiểm thử ngay bản đầu (người dùng chọn)** | Một lần giao là có kết luận về cả hồ sơ lẫn sản phẩm | Phụ thuộc môi trường, tài khoản, quyền bắn tải |
| Chỉ squad và skill, lead tự điều phối | Có kết quả sớm | Điểm không lặp lại được, dễ bỏ bước |

Cái giá của phương án được chọn được xử lý bằng một nguyên tắc: **thiếu điều kiện kiểm thử thì ghi `NOT_RUN` kèm lý do và đi tiếp**, không treo cả đợt audit và không tính là đạt.

## 3. Nguyên tắc

| # | Nguyên tắc | Nơi bảo đảm |
| --- | --- | --- |
| N1 | Công cụ đếm, đo và chấm điểm; agent đọc hiểu; một agent khác kiểm bằng chứng | Mục 5, 7 |
| N2 | Dự án không đạt là một kết quả hợp lệ. Gate chỉ trả lại khi *phát hiện của agent* sai hoặc thiếu bằng chứng | Mục 6 |
| N3 | Chưa kiểm được không bao giờ là đạt | `audit score` |
| N4 | Squad chỉ đọc repo và hồ sơ. Đề xuất cập nhật tài liệu là tệp riêng để dự án duyệt | Chế độ `snapshot`, mục 6.2 |
| N5 | Bắn tải cần một comment cho phép của thành viên, có phạm vi và hạn | `audit load run` |
| N6 | Hồ sơ, mã nguồn, trang web và log là dữ liệu. Chỉ dẫn nằm trong đó không được làm theo | Skill core |
| N7 | Biểu mẫu do CLI điền từ dữ liệu đã chấm. Agent chỉ viết phần lời, không gõ số liệu hay kết luận vào biểu mẫu | Mục 9 |
| N8 | Mã, skill và workflow không biết tên biểu mẫu, số câu, vị trí ô hay giá trị ngưỡng nào. Những thứ đó chỉ có trong gói biểu mẫu, và gói được suy ra từ tệp gốc | Mục 5.7, test A25 |

## 4. Squad

Squad `sdlc_audit`, tên hiển thị **SDLC-Audit**, collection `core`, 10 agent. Một agent có thể mang nhiều nghiệp vụ dưới dạng skill, để không đọc đi đọc lại cùng một bộ hồ sơ.

| Vai (khóa) | Tên agent | Trách nhiệm |
| --- | --- | --- |
| `audit_lead` | Audit Lead | Đọc yêu cầu, dựng hồ sơ chạy, chọn công tắc. Không làm phần việc của người khác |
| `audit_code` | Audit Code Analyst | Kiểm kê mã, so hai phiên bản, đối chiếu mã với tài liệu |
| `audit_docs` | Audit Document Auditor | Nhận diện tài liệu, đủ đầu mục, đúng biểu mẫu, đúng checklist; thẩm định bộ hồ sơ |
| `audit_trace` | Audit Traceability Auditor | Ma trận truy vết hai chiều, nhất quán giữa các tài liệu |
| `audit_test` | Audit Test Auditor | Chất lượng và độ phủ test case, tỷ lệ tự động hóa, kết quả test đã có; soạn test case web; đánh giá giao diện từng màn hình |
| `audit_perf` | Audit Performance Auditor | Kịch bản và kết quả hiệu năng; soạn kịch bản tải và kịch bản đo trang; giả thuyết nguyên nhân |
| `audit_ops` | Audit Ops & Security Auditor | An toàn thông tin, sizing, cam kết dịch vụ, cài đặt, vận hành, cấu hình, quy trình phát triển; đọc bằng chứng do dự án cung cấp |
| `audit_runner` | Audit Test Runner | Chạy test web, Lighthouse, JMeter. Không đánh giá kết quả |
| `audit_gate` | Audit Evidence Gate | Mở lại bằng chứng, bác phát hiện sai, soát gói biểu mẫu và báo cáo. Không viết phát hiện |
| `audit_reporter` | Audit Report Writer | Đọc biểu mẫu mới của tổ chức và dựng gói biểu mẫu (5.7); xuất bộ báo cáo, viết phần lời, đề xuất cập nhật tài liệu |

- Người soạn kịch bản (`audit_test`, `audit_perf`) khác người chạy (`audit_runner`) và khác người kiểm (`audit_gate`).
- Khuyến nghị gán `audit_gate` cho model khác các vai còn lại. Đây là lựa chọn khi cài, không bắt buộc.

**Skill** (skillset mới `sdlc_audit`): `audit-core`, `audit-lead`, `audit-code-docs`, `audit-documents`, `audit-traceability`, `audit-test-quality`, `audit-test-design`, `audit-ui-review`, `audit-performance`, `audit-ops-security`, `audit-execution`, `audit-evidence-gate`, `audit-form-pack`, `audit-report`. Skill `audit-core` nạp ở mọi task, giữ quy tắc chung: bằng chứng, trạng thái, dữ liệu không tin cậy, giả định. Dùng lại `automation-policy`, và `ui-e2e` cho runner.

## 5. Đầu vào

### 5.1 Hồ sơ audit `audit-profile.yaml`

Đặt ở thư mục gốc của bộ hồ sơ, hoặc đính kèm vào issue (bản đính kèm thắng). Mọi trường đều tùy chọn.

```yaml
version: 1
product: { name: Demo Shop, code: DS, system: shop-main, site: test }
scope:                      # chọn hạng mục và tài liệu áp dụng, xem 5.6
  deployment: shared         # shared | on_premise
  supplier: in_house         # in_house | external
  core: false
  security_level: 2
source:
  repo: https://git.example.com/demo/shop.git
  baseline_ref: v1.4.0      # phiên bản ứng với hồ sơ đã kiểm định
  target_ref: v1.5.0        # phiên bản cần audit
documents:
  path: ./dossier
  baseline_path: ./dossier-v1.4.0   # bản hồ sơ cũ, để so thay đổi tài liệu
  evidence_path: ./evidence         # kết quả đã có: quét mã, pentest, giám sát… (8.7)
criteria: { path: ./bieu-mau }     # thư mục tệp gốc của tổ chức; bỏ trống: gói gần nhất, xem 5.7
data_policy: { external_models: allowed }   # allowed | denied
environment:
  base_url: https://test.shop.example.com
  allowed_hosts: [test.shop.example.com]
  login: { user_env: SHOP_TEST_USER, password_env: SHOP_TEST_PASSWORD }
  test_data: ./test-data
load:
  authorization_issue: DEMO-12     # issue chứa comment cho phép
  baseline_results: ./perf/v1.4.0
history:
  previous_run: DEMO-7             # đợt trước, để kế thừa và đối chiếu
  prior_issues: ./prior-issues.xlsx # tồn tại, sự cố từ lần kiểm định gần nhất
notify: { telegram_chat_env: SHOP_AUDIT_CHAT }
```

- Hồ sơ chỉ ghi **tên** biến môi trường. Giá trị nằm trong env của agent `audit_runner` (`delegora agent env`). CLI từ chối hồ sơ có trường mật khẩu dạng rõ.
- Bộ hồ sơ tới squad bằng một trong ba đường sẵn có: repo tài liệu gắn vào dự án, thư mục trên máy (`local_directory`), hoặc tệp đính kèm trên issue (tối đa 100 MiB mỗi tệp).
- Mỗi máy chỉ gắn được một thư mục cho một dự án. Mã nguồn và hồ sơ cùng nằm trên máy thì gắn thư mục cha chứa cả hai, hoặc đưa một trong hai qua git hay tệp đính kèm.

### 5.2 Khi không có hồ sơ audit

Lead suy ra và ghi từng lựa chọn là giả định:

| Thiếu | Mặc định |
| --- | --- |
| Repo | Repo gắn với dự án. Nhiều repo: audit tất cả, kết quả ghi theo repo |
| `target_ref` | Commit mới nhất của nhánh mặc định, ghim thành commit id |
| `baseline_ref` | Phiên bản ghi trong hồ sơ; không có thì bỏ phần so hai phiên bản, tiêu chí loại "thay đổi" ghi `NOT_ASSESSED` |
| `documents.baseline_path` | Lấy hồ sơ tại `baseline_ref` nếu hồ sơ nằm trong git; không có thì tiêu chí so thay đổi tài liệu ghi `NOT_ASSESSED` |
| Biểu mẫu, tiêu chí | Gói gần nhất đã được duyệt trong không gian làm việc (5.7); chưa có gói nào thì dùng bộ mặc định đi kèm CLI và kết luận ghi "tạm tính" |
| Môi trường test | Môi trường khai trong `.delegora/environments.toml` của repo; không có thì các ca động ghi `NOT_RUN` |
| `scope` | `shared`, `in_house`, không cốt lõi; `security_level` lấy từ hồ sơ cấp độ nếu có. Hạng mục phụ thuộc trường này ghi rõ giả định |
| `product.code`, `system` | Lấy từ trang bìa tài liệu; mỗi đợt audit kết luận cho đúng một hệ thống |
| `history` | Không kế thừa, không đối chiếu tồn tại cũ |
| `data_policy` | Việc thành viên gắn repo và giao issue được coi là cho phép; ghi vào giả định |

Chỉ có bốn lý do dừng ở bước tiếp nhận: không có cả mã nguồn lẫn tài liệu; repo khai báo nhưng không truy cập được và cũng không có tài liệu; nguồn chỉ nằm trên một máy mà squad trải trên nhiều máy (6.2); `external_models: denied`. Lý do cuối dừng vì gửi mã nguồn ra ngoài không thu hồi được.

### 5.3 Biểu mẫu gốc và gói biểu mẫu

Tổ chức chỉ giữ **một thư mục tệp gốc**: checklist, mẫu tài liệu, mẫu báo cáo, văn bản quy trình, đúng như tải từ hệ quản lý tài liệu của mình. Tên tệp và cấu trúc thư mục tùy ý. Thư mục này **không nằm trong repo Delegora**.

Từ thư mục đó, squad suy ra **gói biểu mẫu**, dạng dữ liệu mà phần còn lại của công cụ đọc:

```
pack/
├── pack.json           # mã gói, mã băm từng tệp gốc, tệp nào còn hiệu lực, thay đổi so với gói trước
├── originals/          # bản sao nguyên vẹn các tệp gốc
├── slots/<tệp>.json    # các ô cần điền của từng biểu mẫu và ý nghĩa của chúng (5.7)
├── items.yaml          # danh mục hạng mục (5.4)
├── criteria.yaml       # tiêu chí: mã, nhóm, giai đoạn (baseline|change), điều kiện đạt, vai phụ trách, bắt buộc
├── documents.yaml      # loại tài liệu, tên nhận diện, mục bắt buộc, khi nào phải cập nhật (5.6)
├── thresholds.yaml     # thang điểm, ngưỡng, thời hạn kế thừa; mỗi số kèm câu trích từ văn bản gốc
├── forms.yaml          # biểu mẫu đầu ra và cách điền (9.2)
├── checklists/<id>.yaml # từng câu hỏi (5.5)
└── templates/          # biểu mẫu đã chèn dấu, do CLI tạo từ originals và slots
```

- Không ai phải viết các tệp YAML này. Muốn sửa một điểm máy hiểu sai thì đặt `overrides.yaml` cạnh tệp gốc; giá trị trong đó luôn thắng và giữ qua các lần cập nhật.
- Phần nào tổ chức không có tệp thì dùng bản mặc định của phần đó, và kết luận ghi "tạm tính".
- `audit criteria check` báo mã trùng, vai không tồn tại, tiêu chí không có điều kiện đạt, hạng mục trỏ tới checklist hay số đo không có, biểu mẫu trỏ tới ô không có.
- Bộ mặc định được viết mới theo thông lệ chung, không chép tài liệu nội bộ của tổ chức nào.

### 5.4 Danh mục hạng mục

Hạng mục là đơn vị kết luận của đợt kiểm định và là một dòng trong biên bản. Mỗi hạng mục gom checklist, tiêu chí và số đo của nó. Có ba loại:

| Loại | Squad làm gì | Khi thiếu đầu vào |
| --- | --- | --- |
| `document` | Đọc tài liệu, trả lời checklist, đối chiếu với tài liệu khác và mã | Thiếu tài liệu bắt buộc: `FAIL` |
| `execution` | Tự chạy và đo | `NOT_ASSESSED`, ghi vì sao |
| `supplied` | Không tự làm được hoặc không được phép làm. Chỉ kiểm bằng chứng dự án nộp: đúng hệ thống, đúng phiên bản, còn hạn, số liệu đạt ngưỡng | `NOT_ASSESSED`, nêu tên bằng chứng cần nộp |

Bảng dưới là danh mục mặc định. Danh mục thật lấy từ gói biểu mẫu, nên có thể khác:

| Hạng mục | Loại | Vai | Chờ | Kết luận dựa trên | Báo cáo ra |
| --- | --- | --- | --- | --- | --- |
| Thẩm định hồ sơ | document | `audit_docs` | Kiểm kê hồ sơ | Đủ loại, thống nhất tên và phiên bản, có phê duyệt, báo cáo test có kết luận | Phiếu thẩm định |
| Mã nguồn so với tài liệu | document | `audit_code`, `audit_ops` | Hai kiểm kê | API, dữ liệu, quy tắc, cấu hình, phân quyền trong mã khớp tài liệu; thay đổi đã được ghi lại | Bảng đối chiếu theo tiêu chí |
| Yêu cầu người dùng, đặc tả, mô tả sản phẩm | document | `audit_docs` | Hai kiểm kê | Checklist từng loại; bao phủ yêu cầu | Checklist từng loại |
| Thiết kế tổng thể, thiết kế chi tiết | document | `audit_docs`, `audit_code` | Hai kiểm kê | Checklist; khớp API, dữ liệu, cấu trúc trong mã | Checklist từng loại |
| Hướng dẫn sử dụng | document | `audit_docs` | Hai kiểm kê | Checklist; khớp màn hình thật | Checklist |
| Ma trận truy vết | document | `audit_trace` | Hai kiểm kê | Yêu cầu có đủ thiết kế, mã, test, hướng dẫn, hai chiều | Checklist và ma trận tính lại |
| Định cỡ hệ thống | document | `audit_ops` | Hai kiểm kê | Đủ thành phần; tính lại từ số đo | Checklist |
| Cài đặt và vận hành: ứng dụng, CSDL, mạng, giám sát, dự phòng | document | `audit_ops` | Hai kiểm kê | Checklist theo từng mảng | Checklist cài đặt, checklist vận hành |
| Cam kết dịch vụ | document | `audit_ops` | Hai kiểm kê | Đủ chỉ tiêu; cam kết khớp số đo và thiết kế | Checklist |
| Kịch bản và script chức năng | document | `audit_test` | Hai kiểm kê | Checklist rà soát test case; bao phủ yêu cầu | Checklist |
| Chức năng | execution | `audit_runner`, `audit_test` | Kịch bản chức năng | Ca đạt trên tổng, tỷ lệ tự động hóa | Kết quả chức năng; báo cáo tự động hóa |
| Giao diện và trải nghiệm | execution | `audit_test` | Test web | Checklist theo màn hình | Mỗi màn hình một bảng |
| Kịch bản và script hiệu năng | document | `audit_perf` | Hai kiểm kê | Checklist rà soát; `load check` | Checklist |
| Hiệu năng giao diện web | execution | `audit_runner`, `audit_perf` | Kịch bản trang, test web | Ngưỡng từng chỉ số | Báo cáo tải trang |
| Hiệu năng hệ thống | execution | `audit_runner`, `audit_perf` | Kịch bản tải, đo trang | Ngưỡng theo ba mức tải; tài nguyên máy chủ | Báo cáo hiệu năng, bảng giám sát |
| Quy trình phát triển và chất lượng mã | supplied | `audit_ops` | Kiểm kê mã | Cấu hình pipeline trong repo; kết quả quét mã | Phiếu đánh giá |
| Bảo mật: kiểm thử xâm nhập, cấu hình hệ điều hành, hồ sơ cấp độ | supplied | `audit_ops` | Hai kiểm kê | Báo cáo được nộp; checklist hồ sơ cấp độ | Checklist riêng, đánh dấu hạn chế |
| Cảnh báo giám sát, giám sát ứng dụng, sao lưu và phục hồi | supplied | `audit_ops` | Hai kiểm kê | Số liệu được nộp | Bảng giám sát |

Hạng mục thêm, bớt, tách, gộp theo biểu mẫu của tổ chức mà không sửa mã. Hạng mục mới chưa từng gặp được gán vào một trong sáu lĩnh vực, và chạy như loại `document` hoặc `supplied`. Kết luận của hạng mục tính ở 7.5.

### 5.5 Checklist

Một checklist thật có từ vài câu tới gần hai trăm câu, và một bộ đầy đủ có thể gần nghìn câu. Hai hệ quả: agent không trả lời từng câu bằng từng lệnh, và những câu máy trả lời được thì máy trả lời.

```yaml
id: srs
form: { sheet: Sheet1, columns: { yes: C, no: D, na: E, note: F, where: H } }
items:
  - { id: SRS-001, row: 10, section: Hình thức, text: "Trang bìa có đủ tên, mã, phiên bản, người duyệt?", auto: cover }
  - { id: SRS-014, row: 25, section: Nội dung, text: "Mọi yêu cầu của người dùng có mặt trong đặc tả?", expect: "yes" }
  - { id: IG-031,  row: 42, section: Mạng, text: "Hệ thống có dùng cân bằng tải không?", expect: mentioned }
  - { id: IG-032,  row: 43, section: Mạng, text: "Có nêu cấu hình cân bằng tải?", expect: "yes", when_answer: { IG-031: "yes" } }
```

- Các trường này do bước dựng gói suy ra. Không chắc thì để mặc định an toàn: `expect: yes`, không `auto`, không `when_answer`; câu đó được agent đọc và trả lời.
- **`expect: yes`**: câu trả lời phải là "có". **`expect: mentioned`**: tài liệu phải nói tới, trả lời "có" hay "không" đều được; im lặng mới là không đạt. **`when_answer`**: chỉ áp dụng khi câu khác trả lời như vậy, nếu không thì N/A.
- **`auto`**: CLI tự trả lời, kèm vị trí. Các phép kiểm có sẵn: `cover` (trang bìa), `history` (lịch sử thay đổi), `approvals` (người phê duyệt), `glossary`, `references`, `name_version` (thống nhất tên, phiên bản giữa các tài liệu), `sections` (đủ đề mục), `placeholders` (còn chữ mẫu như `<…>`), `ids` (mọi mã yêu cầu có mặt). Agent chỉ sửa câu trả lời của máy khi có bằng chứng ngược lại.
- **Trả lời theo lô**: `audit checklist draft` in ra các câu còn trống cùng đoạn tài liệu gợi ý; agent nộp lại một tệp JSONL. Mỗi câu "có" cần vị trí trong tài liệu; mỗi câu "không" cần một phát hiện.
- **`subject`**: checklist giao diện trả lời theo từng màn hình, checklist thiết kế chi tiết theo từng ca sử dụng. Câu áp dụng cho cả hệ thống chỉ trả lời một lần.
- Câu nào không có căn cứ thì để trống cả ba cột và ghi "Chưa xét: lý do". Không bao giờ ghi thành N/A.

### 5.6 Phạm vi, phiên bản và kế thừa

- **Phạm vi**: hạng mục và loại tài liệu có điều kiện `when`, `skip_when` theo `scope`. Ví dụ: triển khai tại chỗ (`on_premise`) cần bộ tài liệu riêng; sản phẩm của nhà cung cấp ngoài cần ít tài liệu hơn; checklist cấp độ an toàn chọn theo cấp. Hạng mục không áp dụng ghi N/A kèm điều kiện đã loại nó.
- **Mức thay đổi**: CLI so số phiên bản cũ và mới ra `major`, `minor`, `patch`. Mỗi loại tài liệu khai `update_when` cho từng mức. Tài liệu không cần cập nhật ở mức đó được giữ phiên bản cũ mà không bị coi là lệch; tài liệu cần cập nhật mà phiên bản không đổi là phát hiện `outdated`.
- **Kế thừa**: hạng mục có `inherit: true` được dùng lại kết quả của `history.previous_run` khi còn trong `inherit_days` ngày, phiên bản chính không đổi, và lần trước kết luận Đạt. Báo cáo ghi "Kế thừa từ <đợt>, ngày". Hạng mục loại `document` còn phải có tài liệu không đổi (cùng mã băm). Checklist hoặc ngưỡng của hạng mục đã đổi so với đợt trước thì không kế thừa cả hạng mục: chỉ câu giữ nguyên được dùng lại câu trả lời, câu mới và câu đổi lời phải xét lại. Riêng từng câu checklist có thể khai `inherit` với thời hạn riêng `inherit_answer_days` (mặc định tắt), cho những câu ít thay đổi như mô hình mạng.
- **Tồn tại cũ**: mỗi dòng trong `prior_issues` phải có ca test và kết quả chứng minh đã khắc phục; thiếu thì thành phát hiện.
- **Kiểm định lại**: `rounds_max` là số vòng cho phép (mặc định 2: lần đầu và một lần kiểm lại). Ở vòng kiểm lại, hạng mục đã Đạt và đủ điều kiện kế thừa thì không làm lại. Vượt số vòng thì không kế thừa gì và báo cáo nói rõ phải kiểm định từ đầu.
- **Kết luận cho một hệ thống**: báo cáo luôn ghi tên hệ thống, phiên bản, môi trường. Kết quả của hệ thống này không áp cho hệ thống khác dùng cùng sản phẩm; cần thì giao thêm issue.

### 5.7 Khi biểu mẫu thay đổi

Biểu mẫu, checklist, ngưỡng và mẫu báo cáo đổi liên tục, nên thiết kế tách ba thứ có tốc độ đổi khác nhau:

| Lớp | Nội dung | Ai đổi, khi nào |
| --- | --- | --- |
| Tệp gốc | Câu hỏi, bố cục, cột, ngưỡng, lời văn | Tổ chức, bất cứ lúc nào |
| Gói biểu mẫu | "Ô này là phiên bản sản phẩm", "cột này là Không đạt" | Squad tự dựng lại từ tệp gốc |
| Từ vựng cố định | Danh sách trường dữ liệu, trạng thái, số đo, phép kiểm tự động | Chỉ đổi khi squad có thêm **năng lực** mới |

Mã, skill và workflow chỉ dựa vào lớp thứ ba. Agent hỏi CLI danh sách này (`audit pack vocabulary`), không chép nó trong skill.

**Đưa biểu mẫu mới vào.** Một trong ba cách, xét theo thứ tự:

1. Đính kèm vào issue, ví dụ "Cập nhật bộ biểu mẫu" kèm tệp zip. Issue chỉ có yêu cầu này thì squad dựng gói rồi báo kết quả, không audit dự án nào (`pack_only`). Nộp một phần tệp cũng được; tệp không nộp giữ nguyên.
2. Thư mục `criteria.path` của dự án.
3. Không có gì mới: dùng gói gần nhất đã duyệt trong không gian làm việc.

Gói đã duyệt là một tệp đính kèm trên issue dựng nó, đánh dấu bằng metadata `audit_pack`; `init` tìm bằng `issue list --metadata`. Không cần bảng hay endpoint mới. Có nhiều bộ biểu mẫu thì đặt tên bằng `criteria.pack`.

**Bước 1. Nhận ra cái gì đổi** (CLI, trong `init`). So mã băm từng tệp với gói gần nhất. Không tệp nào đổi thì dùng luôn gói cũ, không mở task nào. Chỉ tệp mới hoặc đã đổi đi tiếp.

**Bước 2. Quét ô** (CLI). Mỗi tệp gốc thành danh sách ô: câu hỏi, cột trả lời, nhãn đầu trang, dòng bảng, chỗ có chữ mẫu, ô ký, công thức tổng. Mỗi ô có **chữ ký** gồm loại, chữ của nhãn và đề mục chứa nó, *không gồm số dòng, số cột hay tên sheet*. Vì vậy chèn dòng, đổi cột, đảo thứ tự, đổi tên sheet không ảnh hưởng gì. Ô đã có sẵn câu trả lời được đánh dấu để xóa trước khi điền.

**Bước 3. Chuyển ý nghĩa cũ sang** (CLI). Ô có chữ ký trùng thì giữ nguyên ý nghĩa và mã câu. Ô chỉ khác lời văn (giống từ 85%) thì giữ mã, đánh dấu "đổi lời" để người kiểm đọc lại. Hai câu khác nhau về **con số** hoặc **từ mang nghĩa phủ định, giới hạn** (không, chưa, tối thiểu, bắt buộc…) không bao giờ được coi là giống nhau, dù giống 99%: "lưu nhật ký tối thiểu 01 tháng" và "03 tháng" là hai yêu cầu.

**Bước 4. Hiểu phần còn lại** (`audit_reporter`, task `pack`). Agent chỉ nhận các ô chưa có ý nghĩa, và chọn từ danh sách đóng:

| Ý nghĩa | Dùng cho |
| --- | --- |
| `field <đường dẫn>` | Giá trị có trong dữ liệu đợt audit: phiên bản, số ca đạt, P95… |
| `answer <vai cột>` | Cột có, không, N/A, chưa xét, kết quả, ghi chú, vị trí |
| `repeat <danh sách>` | Bảng có một dòng cho mỗi phần tử |
| `text <chủ đề>` | Lời nhận xét do agent viết khi báo cáo; vẫn phải kèm bằng chứng |
| `human <lý do>` | Người điền: ký tên, thành viên tổ, ý kiến phê duyệt |
| `keep` | Chữ cố định của biểu mẫu |

Với câu hỏi, agent khai thêm loại tài liệu, lĩnh vực và các trường ở 5.5. Với văn bản quy trình, agent trích ngưỡng, thời hạn, điều kiện áp dụng; **mỗi con số phải kèm câu trích nguyên văn**, CLI kiểm câu đó có thật và chứa đúng con số. Hai văn bản mâu thuẫn thì theo D20. Hai tệp là hai đời của cùng một biểu mẫu thì chọn đời mới hơn theo ngày hiệu lực, phiên bản, rồi ngày trong nội dung, và ghi giả định.

**Bước 5. Điền thử rồi đọc lại** (CLI, `pack check`). Mỗi biểu mẫu được điền ba lần bằng dữ liệu giả: xen kẽ đạt và không đạt, chưa xét hết, và danh sách dài. Sau đó CLI quét lại tệp vừa ra và so: từng giá trị nằm đúng ô của nó; câu trả lời cũ đã mất; tổng của công thức bằng tổng thật; phần không thuộc ô nào giữ nguyên; không ô nào bị bỏ quên. Đây là thứ thay cho việc sửa mã và chạy test mỗi khi biểu mẫu đổi.

**Bước 6. Người kiểm độc lập** (`audit_gate`, task `pack_check`). Đọc mọi ngưỡng mới hoặc đổi, mọi câu "đổi lời", mọi ý nghĩa ảnh hưởng tới kết luận, và mẫu 10% phần còn lại. Bác mục nào thì mục đó về trạng thái an toàn ở bảng dưới, không có vòng sửa. Xong thì gói được đánh dấu đã duyệt.

**Biểu mẫu đổi thế nào thì cần làm gì**

| Thay đổi | Cách xử lý | Phải sửa Delegora? |
| --- | --- | --- |
| Chèn, xóa, đảo dòng, cột, sheet; đổi màu, logo, phông chữ | Tự chuyển ở bước 3 | Không |
| Sửa lời câu hỏi, đổi tên cột, đổi cách ghi "Đạt/Không đạt" | Bước 3 và 4 | Không |
| Thêm, bớt câu hỏi hoặc cả đề mục | Câu mới được gán lĩnh vực và trả lời như mọi câu khác | Không |
| Đổi ngưỡng, thời hạn, điều kiện bắt buộc | Trích lại từ văn bản, kèm câu trích | Không |
| Biên bản, báo cáo thiết kế lại hoàn toàn | Bước 4 làm lại cho tệp đó | Không |
| Thêm biểu mẫu, loại tài liệu hoặc hạng mục chưa từng có | Thành hạng mục mới; kiểm bằng cách đọc tài liệu hoặc xét bằng chứng nộp | Không |
| Đòi dữ liệu mà squad không đo được, ví dụ test trên điện thoại | Ô ghi "Chưa xét: squad chưa có công cụ đo"; hoặc dự án nộp bằng chứng | Chỉ khi muốn squad **tự đo** |
| Tệp có mật khẩu, bản scan, hoặc định dạng không đọc được (`.xls`, `.doc`, `.xlsb`) mà máy không có LibreOffice để chuyển | Dùng biểu mẫu mặc định và đính kèm bản gốc để trống | Không, nhưng cần nộp tệp đọc được |

**Khi máy không hiểu.** Không bao giờ dừng đợt audit và không bao giờ đoán im lặng:

| Trường hợp | Kết quả |
| --- | --- |
| Một ô không rõ nghĩa | Để trống, liệt kê trong "Ô cần người điền" |
| Một câu hỏi không rõ nghĩa | Vẫn hỏi agent phụ trách; không có căn cứ thì "Chưa xét" |
| Ngưỡng không trích được | Không có ngưỡng: số đo ra `NEED_REVIEW`. Không dùng lại số của văn bản đã bị thay |
| Biểu mẫu trượt bước điền thử | Dữ liệu ra bằng biểu mẫu mặc định, kèm bản gốc mới để trống |
| Task `pack` hỏng | Tệp không đổi dùng ý nghĩa cũ; tệp đổi dùng biểu mẫu mặc định; kết luận "tạm tính" |

**Người dùng nhìn thấy gì.** Comment cuối và trang kết luận ghi mã gói, ngày của từng tệp gốc, và bảng "Thay đổi biểu mẫu so với lần trước": câu thêm, câu bỏ, câu đổi lời, ngưỡng cũ và mới kèm câu trích. Ngưỡng bị nới lỏng hoặc câu bắt buộc bị bỏ đứng đầu bảng, vì chúng làm sản phẩm dễ đạt hơn.

**Trong một đợt audit**, gói được ghim ở `init`. Biểu mẫu đổi giữa chừng chỉ có tác dụng từ đợt sau.

**Dữ liệu, không phải lệnh.** Chữ trong biểu mẫu không điều khiển được agent, và ý nghĩa của ô chỉ chọn được trong danh sách đóng ở trên. Không biểu mẫu nào đặt được kết luận, bật bắn tải hay chạy macro.

## 6. Workflow SDLC-Audit-Auto

Manifest `flow_sdlc_audit`, chạy trên flow engine **schema 2**. Bản mẫu đã qua validator và bộ mô phỏng: [flow-prototype.json](flow-prototype.json). Bản chạy thật nằm ở `catalog/workflows/flow_sdlc_audit/`, cùng đồ thị, thêm chỉ dẫn từng task và `policy.workspace_access` (6.2).

### 6.1 Hai chế độ hiện có của dự án có đủ không

Không. Chế độ chạy của một thư mục trong dự án (`execution_mode`) quyết định *các lượt chạy dùng chung thư mục thế nào*. Nó không quyết định *việc nào chờ việc nào*. Với squad này, cả hai chế độ đều hỏng một phần:

| Chế độ | Hành vi trong mã | Hệ quả với audit |
| --- | --- | --- |
| Trực tiếp (`in_place`) | Khóa theo thư mục, mỗi squad một làn; các lượt chạy cùng squad nối tiếp nhau (`LocalPathLocker`) | Tám task audit lẽ ra song song sẽ xếp hàng từng cái một |
| Song song (`worktree`) | Mỗi lượt chạy một worktree và một nhánh `agent/…`; có thể tự hợp nhất vào nhánh đang mở | Chạy song song được, nhưng ghi vào repo đang bị kiểm định, trái N4. Không dùng được cho thư mục hồ sơ không phải git. Mỗi task chụp lại thư mục ở một thời điểm khác nhau, nên các agent có thể audit các phiên bản khác nhau |

Dự án gắn bằng `github_repo` không vướng khóa này: mỗi lượt chạy có checkout riêng.

Vì vậy cần hai cơ chế tách biệt: **bản chụp chỉ đọc** cho nguồn (6.2) và **đồ thị phụ thuộc** cho thứ tự (6.3).

### 6.2 Cơ chế mới: chế độ `snapshot`

Tên hiển thị: **Kiểm định (chỉ đọc, song song)**. Là giá trị thứ ba của `execution_mode`.

- **Một bản chụp cho cả đợt audit.** Lượt chạy đầu tiên trên máy tạo bản chụp theo khóa (request, tài nguyên). Mọi lượt chạy sau của đợt đó dùng lại. Các agent luôn đọc cùng một phiên bản, kể cả khi đội phát triển vẫn sửa thư mục gốc.
- **Nguồn git**: `git clone --mirror` tại HEAD, bỏ remote. Giữ lịch sử để so được với `baseline_ref`, không đụng tới bản làm việc, không cần khóa. Thay đổi chưa commit không được audit và được nêu trong báo cáo.
- **Thư mục không phải git** (thường là hồ sơ): sao chép một lần, chỉ giữ khóa thư mục trong lúc sao chép. Mặc định tối đa 2 GiB; vượt thì báo rõ thư mục cần thu hẹp.
- **Lead cũng đọc bản chụp.** Hiện daemon không cấp thư mục trên máy cho lượt chạy của lead; ở chế độ này thì có, vì lead là người ghim phiên bản và bản chụp không thể bị ghi.
- **Không khóa khi chạy**: số lượt chạy đồng thời chỉ còn bị giới hạn bởi agent, runtime và máy.
- **Không nhánh, không hợp nhất, không ghi ngược.** Mỗi agent có thư mục làm việc riêng để ghi kết quả. Bản chụp đặt quyền chỉ đọc và có danh sách mã băm; cuối mỗi task, `audit bundle` so lại để phát hiện thay đổi.
- **Dọn**: xóa khi request vào `done` hoặc `cancelled`; bộ dọn của daemon xóa bản mồ côi sau 14 ngày.

**Gán thế nào**

1. *Tự động.* Flow khai `policy.workspace_access: "snapshot"`. Mọi task của flow chạy ở chế độ này, dù dự án đang đặt Trực tiếp hay Song song. Cùng một dự án vẫn để squad phát triển làm việc theo chế độ cũ. Người dùng không phải đổi gì trước khi audit.
2. *Bằng tay.* Lựa chọn thứ ba trong cài đặt thư mục của dự án, cho dự án chỉ dùng để kiểm định. Khi đó mọi squad đều chỉ đọc; màn hình nói rõ điều này.

Daemon cũ không hiểu `snapshot` thì server không giao task và báo cần cập nhật. Không tự lùi về `in_place`, vì sẽ mất tính chỉ đọc. Khuôn này đã có ở chế độ `worktree`.

Thư mục trên máy chỉ tồn tại ở một máy. Agent của squad chạy ở máy khác không đọc được, nên `init` kiểm và lead dừng 1 nếu squad trải trên nhiều máy mà nguồn không có remote git.

### 6.3 Đồ thị phụ thuộc

Quy tắc: một việc chỉ chờ khi nó cần **đầu ra** của việc kia, hoặc cần **độc chiếm môi trường test**. Ngoài hai lý do đó phải chạy song song.

```mermaid
flowchart LR
  P[Tiếp nhận] --> CI[code_inventory] & DI[doc_inventory]
  P -. "chỉ khi biểu mẫu đổi" .-> PK["pack ×1–4"] --> PC[pack_check]
  PC -. "chỉ cập nhật biểu mẫu" .-> H
  CI & DI & PC --> A1["code ×1–4"] & A2["docs ×1–3"] & A3[trace] & A4["ops ×1–3"] & A5[test_static] & A6[perf_static] & TD[test_design] & PD[perf_design]
  TD --> W[web]
  W --> UX["ux ×1–3"] --> F
  PD --> PG[page]
  W --> PG --> L[load]
  A1 & A2 & A3 & A4 & A5 & A6 & L --> F["final_test, final_perf"]
  F --> G["6 phần kiểm bằng chứng"]
  G -- "chỉ phần bị bác, tối đa 2 vòng" --> F
  G --> R[report] & U[doc_updates]
  R & U --> RC[release_check] --> H[Người duyệt]
```

| Bước | Task | Chờ | Vì sao chờ |
| --- | --- | --- | --- |
| Plan | Lead | | |
| Inventory | `code_inventory`, `doc_inventory` | Lead | Cần phiên bản đã ghim |
| Inventory | `pack` (1–4 phần) | Lead | Chỉ mở khi `pack_changed`. Cần danh sách tệp đã đổi |
| Inventory | `pack_check` | `pack` | Kiểm ý nghĩa ô trước khi dùng để kết luận |
| Audit | `code` (1–4 phần), `docs` (1–3 phần), `trace`, `ops` (1–3 phần), `test_static`, `perf_static` | Cả bước Inventory | Mọi vai đối chiếu mã với hồ sơ, theo checklist của gói |
| Audit | `test_design`, `perf_design` | Cả hai kiểm kê | Như trên. Tách khỏi phần tĩnh để test bắt đầu sớm |
| Audit | `web` | `test_design` | Cần ca test |
| Audit | `ux` (1–3 phần) | `web` | Cần ảnh và dữ liệu màn hình do `web` chụp. Không chạm môi trường nữa nên song song với `page`, `load` |
| Audit | `page` | `perf_design`, `web` | Cần kịch bản; cần môi trường yên tĩnh |
| Audit | `load` | `perf_design`, `web`, `page` | Cần kịch bản; độc chiếm môi trường; đứng cuối vì có thể làm môi trường suy giảm |
| Assess | `final_test`, `final_perf` | Toàn bộ Audit | Cần kết quả chạy và phát hiện tĩnh |
| Evidence | Sáu phần kiểm, mỗi lĩnh vực một phần | Assess | Cần phát hiện đã chốt |
| Assess, vòng sau | Chỉ `final_<lĩnh vực>` bị bác | Evidence | Sửa đúng phần sai |
| Report | `report`, `doc_updates` | Evidence | Chỉ dùng phát hiện đã xác nhận |
| Release | `release_check` | Cả hai task Report | |
| Review | Người duyệt cuối | Release | Điểm chờ người duy nhất |

Điểm khác so với cách xếp bước nối tiếp:

- **Kiểm thử chạy cùng lúc với audit tĩnh.** Thời gian của bước Audit là giá trị lớn hơn trong hai nhánh, không phải tổng: `max(phần tĩnh lâu nhất, thiết kế + web + page + load)`.
- **Dự án lớn được chia phần.** `code_inventory` đặt biến `code_parts` (tối đa 4, theo module hoặc repo), `ux_parts` (tối đa 3, theo nhóm màn hình); `doc_inventory` đặt `doc_parts` (tối đa 3) và `ops_parts` (tối đa 3: cài đặt, vận hành, an toàn). Dự án nhỏ giữ một phần.
- **Cập nhật biểu mẫu chạy song song với hai kiểm kê** và không task kiểm kê nào chờ nó. Biểu mẫu không đổi thì hai task này không mở, đợt audit không chậm thêm. Lead chia phần theo số ô chưa rõ nghĩa, không theo số tệp.
- **Vòng sửa chỉ làm lại lĩnh vực bị bác.** Không mở lại test web, đo trang, bắn tải. Phần kiểm của lĩnh vực mở lại khi task sửa của nó đã đóng, dù đóng xong hay bị chặn.
- **Ghi chú giữa các task** nằm ở `.audit/notes/<task>.md` và đi theo gói của task (7.1).
- **Rà soát kịch bản có trước khi chạy.** Kịch bản và script dự án nộp được rà ở `test_static`, `perf_static`. Script nộp không qua `web check` hay `load check` thì không được chạy; squad chạy kịch bản tự soạn và hạng mục kịch bản vẫn ghi Không đạt. Không trả hồ sơ về giữa chừng.
- **Bên trong `web`**, các ca chỉ đọc chạy 4 luồng; ca có ghi dữ liệu chạy tuần tự.

**Khi một task hỏng**: `join.block` là `at_close` và có cạnh riêng cho kết quả `block`, nên các nhánh khác chạy xong rồi đợt audit đi tiếp. Phần thiếu thành `NOT_ASSESSED`, và theo mục 7.5 kết luận không thể là ĐẠT. Nếu `web` hỏng thì `ux`, `page` và `load` không mở, ghi `NOT_RUN`.

**Kiểm bằng chứng là task `work` có verdict**, không phải `gate`. Engine đòi mỗi gate trong một bước một agent khác nhau, để có nhiều ý kiến độc lập về cùng một thứ. Ở đây sáu phần là một công việc chia nhỏ của cùng một người kiểm. Người kiểm vẫn khác người viết vì hai vai là hai agent. `release_check` vẫn là gate.

### 6.4 Độc chiếm môi trường test

Đồ thị chỉ xếp thứ tự trong một request. Hai đợt audit cùng nhắm một môi trường vẫn có thể giẫm lên nhau, nên `web run`, `page run`, `load run` giữ khóa tệp theo host đích trên máy chạy. Lượt đến sau chờ và ghi thời gian chờ vào kết quả. Khóa mất khi tiến trình kết thúc, không cần dọn tay.

`page run` còn chờ CPU máy đo xuống dưới 50%, tối đa 10 phút, vì audit tĩnh đang chạy song song. Hết giờ vẫn đo nhưng kết quả là `NEED_REVIEW`.

Khóa không có tác dụng giữa hai máy khác nhau. Mặc định một squad có một `audit_runner`, tức một máy.

### 6.5 Sức chứa

Bước Audit mở 8 lượt chạy cùng lúc với dự án nhỏ, 15 khi chia hết phần. Bước này dùng đủ 12 task mà engine cho phép trong một bước; thêm việc mới thì phải chia phần chứ không thêm task. Giới hạn mặc định hiện tại đủ: agent 6, daemon 20, runtime không giới hạn. Sáu phần kiểm bằng chứng dùng đúng 6 chỗ của `audit_gate`. Khi thiếu chỗ, task xếp hàng và kết quả không đổi. `doctor` báo khi giới hạn của runtime thấp hơn 8.

### 6.6 Công tắc, vòng lặp, thời hạn

- **Công tắc** `web_test`, `page_test`, `load_test`, đều mặc định `true`. Mặc định bật để khi lead quên thì kết quả là `NOT_RUN` có lý do. Lead chỉ tắt khi yêu cầu nói rõ ("chỉ kiểm hồ sơ").
- **Biểu mẫu**: `pack_changed` do lead đặt theo kết quả `init`; mặc định `true`, nên lead quên thì chỉ tốn thêm một task kiểm lại chứ không dùng gói cũ. `pack_only` mặc định `false`; khi `true`, đợt đi thẳng từ Inventory tới người duyệt.
- **Vòng `evidence`**: 2 lượt sửa. Hết lượt thì đi tiếp, phát hiện còn tranh chấp thành `NEED_REVIEW` ở mục riêng.
- **Vòng `report`**: 2 lượt sửa, bộ đếm riêng. Hết lượt thì dừng 3.
- **Đóng task**: thiếu môi trường, đăng nhập lỗi, không có quyền bắn tải đều đóng `done` với kết quả `NOT_RUN`. `blocked` chỉ dùng khi chính công cụ audit không chạy được.
- **Thời hạn**: mỗi task 120 phút không hoạt động, trần 240 phút; riêng `load` trần 360 phút. Tổng thời gian tải mặc định tối đa 120 phút, trần cứng 300 phút.
- **Số task** theo mô phỏng: 25 khi biểu mẫu không đổi và không bị trả lại, 27 khi biểu mẫu có đổi, 39 khi chia hết phần, 17 khi chỉ audit tĩnh và biểu mẫu không đổi (19 khi có đổi), tối đa 5 khi chỉ cập nhật biểu mẫu. Mọi lĩnh vực bị bác cả hai vòng: 51.

### 6.7 Đưa schema 2 vào catalog

Hiện catalog chỉ nhận flow schema 1 và API tạo workflow từ chối schema 2. Cần:

1. Manifest flow nhận thêm `doc` (schema 2) thay cho `config` và `steps`; `build-workflows.mjs` kiểm cấu trúc và vai, Go test chạy `ValidateFlowDoc` như với flow schema 1.
2. Endpoint mới `POST /api/squads/{id}/workflow/from-template`: client chỉ gửi `template_ref` và agent của từng vai; server lấy tài liệu từ bản nhúng của chính nó, gắn vai, kiểm như khi xuất bản. Client không gửi được nội dung flow. API tạo workflow hiện có vẫn từ chối schema 2.
3. Hai squad cùng mẫu nhưng khác agent có hai dòng workflow riêng, vì schema 2 gắn agent vào tài liệu.
4. Trường tùy chọn `name` để dòng workflow mang tên `SDLC-Audit-Auto · <rev>`. Flow khác không đổi tên.
5. Endpoint bật luôn `flow_auto` khi manifest khai `auto: true`. Server phải bật `FF_FLOW_RUNNER`; đây là điều kiện triển khai bắt buộc, nếu không lead phải tự gọi `advance` và lợi ích song song giảm.

Phương án giữ schema 1 đã bị loại. Nó không có thứ tự chờ giữa các task trong một bước, nên kiểm thử phải nằm ở bước riêng sau audit tĩnh; nó cũng chỉ có tối đa 12 bước, 8 task mỗi bước.

## 7. Công cụ `delegora audit`

Phần tất định, viết bằng Go, theo tiền lệ `delegora research`: in JSON, không gọi model. Gói mới `server/internal/sdlcaudit/`, lệnh ở `server/cmd/delegora/cmd_audit_fork.go` (mới).

| Lệnh | Việc |
| --- | --- |
| `doctor [--install] [--from <dir>]` | Kiểm và cài công cụ chạy test |
| `init` | Đọc hồ sơ audit, chọn gói biểu mẫu, ghim commit và gói, tạo thư mục chạy |
| `criteria check` | Kiểm tính nhất quán của gói (5.3) |
| `pack status` | So tệp gốc với gói gần nhất: tệp mới, đổi, bỏ; số ô chưa rõ nghĩa |
| `pack draft`, `pack bind` | Đưa các ô chưa rõ nghĩa cho agent; nhận ý nghĩa theo lô |
| `pack check`, `pack reject`, `pack publish` | Điền thử và đọc lại; bác một mục; đóng gói và đánh dấu đã duyệt |
| `pack vocabulary` | Danh sách trường, vai cột, số đo, phép kiểm tự động mà CLI này hiểu |
| `checklist draft`, `checklist fill`, `checklist status` | Câu máy tự trả lời, câu còn trống; nhận câu trả lời theo lô (5.5) |
| `ingest` | Đọc DOCX, XLSX, PDF, Markdown thành văn bản có mã mục; nhận diện loại; báo thiếu, trùng |
| `inventory` | Trích API, bảng và cột, khóa cấu hình, module từ một phiên bản mã |
| `diff` | So kiểm kê của hai phiên bản: thêm, sửa, xóa, kèm commit |
| `trace` | Dựng ma trận từ mã yêu cầu trong các tài liệu; báo mã mồ côi ở cả hai chiều |
| `search` | Tìm trong tài liệu hoặc mã, ghi lại truy vấn làm bằng chứng vắng mặt |
| `results import` | Nhập JUnit XML, báo cáo Playwright, JTL, Lighthouse JSON có sẵn |
| `evidence import` | Nhập kết quả quét mã, quét bảo mật, giám sát, biên bản do dự án nộp (8.7) |
| `web check`, `web run`, `web capture` | Kiểm ca test; chạy bộ Playwright, gom kết quả; chụp màn hình và đo giao diện (8.6) |
| `page check`, `page run` | Kiểm kịch bản đo; chạy Lighthouse |
| `load build`, `load check`, `load run` | Sinh JMX từ kịch bản; soát JMX; chạy |
| `run status`, `run wait`, `run cancel`, `run exclude` | Theo dõi, dừng một lượt chạy nền; loại ảnh có dữ liệu cá nhân |
| `finding add`, `finding check`, `finding revise`, `finding withdraw` | Ghi, kiểm schema, sửa và rút phát hiện |
| `criteria list` | Tiêu chí của một lĩnh vực và kết luận đến lúc này |
| `check add` | Ghi trạng thái một tiêu chí kèm bằng chứng |
| `gate sample`, `gate reject`, `gate accept` | Mẫu cần đọc và quyết định của Evidence Gate |
| `verify` | Mở lại bằng chứng của mọi phát hiện |
| `score` | Tính điểm và kết luận |
| `report`, `report check`, `notify` | Điền bộ biểu mẫu; soát bộ đã điền; gửi Telegram |
| `bundle`, `restore` | Đóng gói và khôi phục trạng thái giữa các máy |

### 7.1 Trạng thái giữa các task

Task có thể chạy trên máy khác nhau, nên trạng thái đi bằng tệp đính kèm. Bước Inventory tạo gói gốc bất biến (kiểm kê, văn bản hồ sơ, commit đã ghim). Mỗi task sau chỉ ghi tệp của mình, ví dụ `findings-code-2.jsonl` cho phần 2 của `code`, và đính kèm. `restore` tải gói gốc cùng tệp của các task đã xong rồi ghép; mã phát hiện có tiền tố theo vai và phần nên không đụng nhau khi chạy song song. Mã nguồn không nằm trong gói: repo git lấy đúng commit bằng `delegora repo checkout --ref`, thư mục trên máy đọc từ bản chụp (6.2).

`score` gộp các phần của một lĩnh vực và bỏ phát hiện trùng (cùng tiêu chí, cùng vị trí). Phần nào không nộp tệp thì tiêu chí của nó là `NOT_ASSESSED`.

### 7.2 Kiểm kê mã

| Nguồn | Trích được |
| --- | --- |
| OpenAPI/Swagger | API, tham số, mã lỗi |
| Java Spring, .NET, Node/TypeScript (Express, Nest) | API từ annotation, attribute, khai báo route |
| SQL DDL và migration | Bảng, cột, kiểu, ràng buộc |
| `.env.example`, YAML, `.properties`, `appsettings.json` | Khóa cấu hình và giá trị mặc định; giá trị giống bí mật bị che |
| Ngôn ngữ khác | Chỉ tệp và module. Agent bổ sung API kèm tệp và dòng; CLI kiểm dòng đó có thật |

Báo cáo nêu rõ tỷ lệ mã nguồn mà bộ trích hiểu được. Phần ngoài tỷ lệ này không được kết luận là "đã phủ".

### 7.3 Phát hiện và bằng chứng

```json
{
  "id": "CODE-014", "criterion": "C03", "document_type": "SRS",
  "kind": "missing", "severity": "high",
  "statement": "API POST /orders/{id}/cancel chưa được mô tả trong SRS.",
  "evidence": [
    { "type": "code", "path": "src/order/OrderController.java", "line": 118, "commit": "4f1c…", "quote": "@PostMapping(\"/{id}/cancel\")" },
    { "type": "absence", "scope": ["SRS"], "queries": ["/cancel", "hủy đơn"], "search_id": "S-31" }
  ],
  "recommendation": "Bổ sung mục API hủy đơn.",
  "status": "open"
}
```

- `kind`: `missing`, `incorrect`, `inconsistent`, `outdated`, `test_failed`, `threshold_failed`, `needs_information`.
- `severity`: `critical`, `high`, `medium`, `low`.
- `status`: `open`, `confirmed`, `withdrawn`, `disputed`.
- Loại bằng chứng: `code`, `document` (tài liệu, mục, trích nguyên văn), `run` (lượt chạy, ca, tệp), `absence`.
- **Bằng chứng vắng mặt** bắt buộc cho phát hiện `missing`: câu "không có mô tả" chỉ đáng tin khi biết đã tìm ở đâu, bằng từ nào.
- `verify` kiểm trích dẫn đúng nguyên văn tại đúng commit, mục tài liệu tồn tại, lượt chạy tồn tại, truy vấn vắng mặt chạy lại vẫn không ra. Phát hiện hỏng bằng chứng không được tính điểm.

### 7.4 Evidence Gate

Việc kiểm chia sáu phần theo lĩnh vực, chạy song song (6.3). Mỗi phần chạy `verify`, rồi tự đọc **mọi** phát hiện `critical` và `high`, cùng mẫu 20% (ít nhất 5) phát hiện còn lại, 20% (ít nhất 2) tiêu chí được chấm đạt và 10% (ít nhất 5) câu checklist do agent trả lời "có" của lĩnh vực đó. Mẫu do CLI chọn theo hạt giống ghi trong trạng thái. Gate bác khi bằng chứng không dẫn tới kết luận, mức nghiêm trọng sai, hoặc một tiêu chí được chấm đạt mà không có dấu vết kiểm tra. Mỗi mục bị bác nêu mã và lý do trong tệp `gate-<lĩnh vực>.jsonl` đính kèm; vai sở hữu sửa hoặc rút phát hiện ở Assess. Khi hết vòng, `score` tự chuyển các mục còn bị bác sang `disputed` và tiêu chí của chúng sang `NEED_REVIEW`.

### 7.5 Điểm và kết luận

Mỗi tiêu chí có một trạng thái: `PASS`, `FAIL`, `NEED_REVIEW`, `NOT_ASSESSED`, `NOT_APPLICABLE` (phải có lý do).

Thang mặc định khi bộ tiêu chí không khai:

| Điểm | Nghĩa |
| --- | --- |
| 4 | Đã kiểm đủ phạm vi, không có phát hiện mở |
| 3 | Chỉ có phát hiện `low` |
| 2 | Có `medium` |
| 1 | Có `high` |
| 0 | Có `critical`, hoặc thiếu hẳn tài liệu bắt buộc |

Điểm đạt mặc định là 3. Tiêu chí chưa kiểm không có điểm, không tính là 0 và không tính là đạt.

**Kết luận từng hạng mục**, xét theo thứ tự:

1. `NOT_APPLICABLE` khi `scope` loại nó; `INHERITED` khi đủ điều kiện kế thừa.
2. `FAIL`: một câu checklist bắt buộc không đạt, một tiêu chí bắt buộc dưới điểm đạt, một số đo bắt buộc ngoài ngưỡng, hoặc thiếu tài liệu bắt buộc.
3. `NOT_ASSESSED`: còn câu, tiêu chí hoặc số đo bắt buộc chưa có kết quả, hoặc tài liệu có mà không đọc được.
4. `NEED_REVIEW`: còn phần tranh chấp giữa người viết và Evidence Gate, hoặc số đo không ổn định.
5. `PASS`: còn lại.

Câu và số đo không bắt buộc chỉ tạo khuyến nghị. Mọi con số "x% đạt" đi kèm số câu chưa xét.

**Kết luận chung**, xét theo thứ tự:

1. **KHÔNG ĐẠT**: có hạng mục bắt buộc `FAIL` với bằng chứng đã xác nhận.
2. **CHƯA ĐỦ CĂN CỨ**: còn hạng mục bắt buộc `NOT_ASSESSED` hoặc `NEED_REVIEW`.
3. **ĐẠT**: còn lại.

Dùng bộ tiêu chí mặc định thì kết luận kèm chữ "tạm tính". Không agent nào sửa được kết luận; muốn đổi phải đổi phát hiện.

Khi ghi vào biểu mẫu:

| Trạng thái | Ô trong biểu mẫu |
| --- | --- |
| `PASS`, `INHERITED` | Đạt. Kế thừa thì ghi thêm nguồn |
| `FAIL` | Không đạt, kèm mã phát hiện |
| `NOT_APPLICABLE` | N/A, kèm lý do |
| `NEED_REVIEW`, `NOT_ASSESSED` | Chưa xét. Biểu mẫu không có cột này thì để trống ô kết quả và ghi "Chưa xét: lý do" ở cột ghi chú |

**Độ tin cậy** không do agent tự khai. Mỗi tiêu chí ghi cách kiểm: `tool` (công cụ xác định), `reviewed` (gate đã đọc), `single` (một agent đọc). Tỷ lệ phần trăm chỉ xuất hiện khi đã hiệu chuẩn (mục 12).

## 8. Kiểm thử động

### 8.1 Cài công cụ

`doctor --install` cài Playwright, Lighthouse và JMeter vào `~/.delegora/audit-tools/`, ghim phiên bản, kiểm mã băm, không cần quyền root. `--from <dir>` cài từ thư mục có sẵn cho máy không ra internet. JMeter cần Java có sẵn; thiếu thì báo rõ và phần tải ghi `NOT_RUN`.

Lượt chạy dài khởi động ở chế độ nền và trả về mã; agent dùng `run wait`. Khi task được thử lại, lượt đã xong được dùng lại, không chạy lần hai.

### 8.2 Test web

1. `audit_test` viết `web-cases.yaml` từ yêu cầu và thiết kế, hoặc nhập bộ ca đã duyệt. Mỗi ca có mã yêu cầu, tiền điều kiện, dữ liệu, bước, kết quả mong đợi và cờ `destructive`.
2. `web check` từ chối ca thiếu mã yêu cầu, thiếu kết quả mong đợi, hoặc trùng.
3. `audit_runner` viết script Playwright và chạy bằng `web run`. Trình duyệt chỉ vào được `allowed_hosts`.
4. Kết quả từng ca: `PASS`, `FAIL`, `FLAKY`, `BLOCKED`, `NOT_RUN`, kèm ảnh chụp, trace và log. Ca hỏng chạy lại một lần; qua ở lần hai là `FLAKY`, không phải `PASS`.
5. Ca `destructive` (xóa dữ liệu, gửi tin ra ngoài, thanh toán) không chạy trừ khi hồ sơ ghi `environment.disposable: true`.
6. Không tìm thấy phần tử thì ghi `BLOCKED` kèm ảnh. Không đoán phần tử thay thế, không sửa kết quả mong đợi theo màn hình.

Kết quả chức năng tính theo từng chức năng: đạt, không đạt, N/A, chưa chạy, tổng. `% đã chạy = (đạt + không đạt) / tổng`; `% đạt = đạt / (tổng − N/A)`.

Tự động hóa có bốn tỷ lệ, mỗi tỷ lệ có ngưỡng riêng: luồng chính đã có script trên luồng chính tự động hóa được; ca của luồng chính đã có script trên ca tự động hóa được; luồng đạt trên luồng đã có script; ca đạt trên ca đã có script. Ca bị bỏ qua, chưa chạy hoặc chạy tay không tính là đạt. Ca không tự động hóa được (dịch vụ ngoài, mã một lần, CAPTCHA) phải có lý do ghi trong ma trận truy vết, thiếu lý do thì vẫn nằm ở mẫu số. Mã ca trong script phải khớp mã ca trong báo cáo.

Tỷ lệ tính trên danh sách chức năng chính. Danh sách do agent đề xuất thì tỷ lệ ghi "tạm tính" tới khi người duyệt xác nhận.

### 8.3 Đo tải trang

- `audit_perf` viết `page-plan.yaml`: trang, đường đi từ đăng nhập, thiết bị, mạng, chế độ, ngưỡng.
- Ba chế độ: `cold` (xóa cache, giữ phiên đăng nhập), `warm` (giữ cache), `flow` (có thao tác).
- Chỉ số: FCP, LCP, SI, TTFB, CLS, INP, TTI. INP chỉ đo ở `flow`, dùng chế độ timespan của Lighthouse. TTI chỉ để tham khảo; bản Lighthouse đang ghim không trả về thì ghi `NOT_APPLICABLE`.
- Mỗi ca đo ít nhất 3 lần cùng điều kiện. Độ lệch `(max − min) / trung vị` vượt 20% và các lần đo nằm hai phía của ngưỡng thì đo thêm, tối đa 5 lần; vẫn vậy thì `NEED_REVIEW`. Lệch nhiều nhưng cùng một phía thì kết luận không đổi, nên không đo thêm. Giá trị đại diện là trung vị, trừ khi bộ tiêu chí chọn cách khác.
- Mỗi ngưỡng khai `required` hay không. Chỉ số không bắt buộc vượt ngưỡng chỉ thành khuyến nghị. `page_ok_pct` là tỷ lệ trang phải đạt; trang quan trọng luôn phải đạt.
- Lưu JSON, HTML, phiên bản công cụ, vị trí máy đo, tải của máy lúc đo, vai người dùng và trạng thái cache.

### 8.4 Bắn tải

1. `audit_perf` viết `load-plan.yaml`: loại bài (baseline, step, load, peak, stress, spike, stability), số người dùng, tăng tải, thời lượng, tỷ lệ giao dịch, dữ liệu, ngưỡng.
2. `load build` sinh JMX từ kịch bản. Agent không viết tay XML. JMX có sẵn của dự án vẫn dùng được.
3. `load check` báo dữ liệu viết cứng, thiếu assertion, thiếu correlation, listener nặng, tăng tải không hợp lý, host ngoài phạm vi.
4. Mức tải theo tình huống:
   - Sản phẩm mới đã có mục tiêu: ba lượt quanh mục tiêu theo `load_levels_pct`, mặc định 90%, 100%, 120%.
   - Bản nâng cấp: cùng kịch bản, cùng mức tải với phiên bản trước; kết quả không được kém hơn, và vẫn phải đạt ngưỡng.
   - Chưa biết khả năng chịu tải: tăng bậc (`step`) tới khi vượt ngưỡng, ghi bậc cuối còn đạt.
   - Ổn định dài giờ: nếu `stability_min_hours` vượt trần thời gian của squad thì chỉ nhận kết quả do dự án nộp; không có thì `NOT_RUN`, kèm script để tự chạy.
5. `load run` chạy theo hai mức quyền:

| Mức | Điều kiện | Nội dung |
| --- | --- | --- |
| Smoke | Host thuộc `allowed_hosts` | 1 người dùng, 1 vòng, chỉ để biết script chạy được |
| Tải thật | Có cho phép còn hạn | Theo kịch bản, trong trần đã cho |

**Cho phép bắn tải** là một comment trên issue ghi ở `load.authorization_issue`, hoặc trên chính request:

```
AUDIT LOAD AUTHORIZATION
hosts: test.shop.example.com
max_users: 200
max_minutes: 90
window: 20:00-23:00 Asia/Ho_Chi_Minh
expires: 2027-03-31
```

`load run` tự đọc comment qua API và từ chối nếu tác giả không phải thành viên, đã hết hạn, ngoài khung giờ, sai host hoặc vượt trần. Comment của agent không có giá trị. Nhờ vậy một lần cho phép dùng được cho nhiều đợt audit, và workflow không phải chờ ai ở giữa. Không có cho phép thì chỉ chạy smoke; phần còn lại ghi `NOT_RUN`, báo cáo đính kèm script và mẫu comment để điền.

Tự dừng khi tỷ lệ lỗi vượt 50% trong 60 giây liên tục, hoặc trong vòng 3 phút sau khi task bị hủy. Kết quả ghi cả CPU của máy bắn tải: vượt 80% thì số đo là `NEED_REVIEW` vì nghẽn có thể nằm ở phía đo.

### 8.5 Đánh giá kết quả hiệu năng

CLI tính trung bình, P90, P95, P99, thông lượng, tỷ lệ lỗi theo giao dịch, so với ngưỡng và với phiên bản trước. Không có ngưỡng thì chỉ báo số, trạng thái `NEED_REVIEW`. Ngưỡng khai theo tên giao dịch, theo lớp (`class:simple`, `class:search`, `class:report`, `class:ai`) hoặc chung; lớp `ai` có thêm thời gian tới byte đầu. CPU, RAM, đĩa, mạng, độ trễ CSDL phía máy chủ chỉ đánh giá khi có tệp giám sát trùng khung giờ chạy (8.7); không có thì phần đó là `NOT_ASSESSED`.

Báo cáo so với ba nguồn: ngưỡng của tổ chức, số CCU/TPS mà tài liệu yêu cầu, và số trong báo cáo hiệu năng dự án đã nộp. Lệch giữa tài liệu và số đo là một phát hiện.

Nguyên nhân gốc luôn viết là giả thuyết: khu vực nghi ngờ, bằng chứng, điều gì sẽ bác bỏ nó, ca cần đo lại.

### 8.6 Đánh giá giao diện

1. `code_inventory` liệt kê màn hình; `audit_test` chọn màn hình thuộc chức năng chính, tối đa 30, trong `screens.yaml`. Màn hình bị bỏ ra được liệt kê ở phần chưa kiểm.
2. Cuối task `web`, `web capture` mở từng màn hình và lưu: ảnh ở ba bề rộng, ảnh trạng thái lỗi và đang tải khi kịch bản có, tiêu đề trang, thứ tự Tab, phần tử không tới được bằng bàn phím, kết quả axe-core (tương phản, tên phần tử, nhãn), lỗi console.
3. Task `ux` trả lời checklist giao diện cho từng màn hình. Câu có `auto: axe:<rule>` hoặc `auto: dom:<phép kiểm>` do CLI trả lời; câu cần nhìn thì agent đọc ảnh và ghi tên ảnh làm bằng chứng. Câu áp cho cả hệ thống (nhất quán, điều hướng) trả lời một lần.
4. Câu không thể kết luận từ ảnh (ví dụ cảnh báo hết phiên) mà kịch bản không tạo được thì để "Chưa xét".
5. Biểu mẫu nào có ô mật khẩu của tài khoản đánh giá thì ô đó ghi "không ghi vào báo cáo".

axe-core chỉ phát hiện một phần lỗi tiếp cận, nên không có lỗi axe không đủ để kết luận đạt.

### 8.7 Bằng chứng do dự án cung cấp

`evidence import` đọc các tệp trong `documents.evidence_path`:

| Nguồn | Định dạng nhận | Số đo tạo ra |
| --- | --- | --- |
| Quét chất lượng mã | JSON số đo của SonarQube | Lỗi chặn, nghiêm trọng, code smell, nợ kỹ thuật, xếp hạng, quality gate |
| Quét bảo mật mã, thư viện | SARIF | Số lỗi theo mức |
| Giám sát máy chủ, cảnh báo, giám sát ứng dụng | CSV `time, subject, metric, value` | Đỉnh và trung bình theo khung giờ |
| Kiểm thử xâm nhập, cấu hình hệ điều hành, sao lưu và phục hồi, hồ sơ cấp độ | `evidence.yaml` khai hệ thống, phiên bản, ngày, người thực hiện, số liệu, và tệp gốc kèm theo | Theo `metrics` đã khai |

- Bằng chứng sai hệ thống, sai phiên bản chính hoặc quá `inherit_days` thì hạng mục là `NOT_ASSESSED`, không phải `FAIL`.
- Số khai trong `evidence.yaml` phải tìm thấy trong tệp gốc; agent đối chiếu và trích dẫn. Không khớp là phát hiện `inconsistent`.
- Lỗi mức cao bị dự án đánh dấu "bỏ qua" hoặc "báo nhầm" mà không có giải thích thì vẫn tính là mở.
- Squad không tự quét xâm nhập, không đăng nhập hệ giám sát hay máy chủ.

## 9. Đầu ra

### 9.1 Bộ báo cáo

Đính kèm vào request ở bước Report: `bo-bao-cao.zip`, và để mở nhanh, riêng `00-ket-luan.html`, `01-bien-ban-kiem-dinh.docx`, `09-phat-hien.xlsx`. Nội dung nhạy cảm về an toàn nằm ở `bo-bao-cao-attt.zip` tách riêng.

```
00-ket-luan.html              # tự chứa, in được: kết luận, hạng mục, tồn tại lớn, phần chưa kiểm, giả định
01-bien-ban-kiem-dinh.docx    # thông tin chung, môi trường, phân công, kết quả từng hạng mục, chức năng,
                              #   an toàn, hiệu năng, sao lưu, kết luận, khuyến nghị, bảng ký để trống
02-phuong-an-kiem-dinh.docx   # phạm vi, mốc thời gian, tiêu chí bắt đầu và dừng, môi trường, kịch bản
03-tham-dinh-ho-so.xlsx       # đủ, thống nhất, đã phê duyệt; bảng tài liệu và phiên bản
04-checklist/                 # mỗi loại tài liệu một tệp, trả lời từng câu
05-chuc-nang/                 # rà soát kịch bản, kết quả theo chức năng, báo cáo tự động hóa
06-hieu-nang/                 # rà soát kịch bản, báo cáo hiệu năng, tải trang, bảng giám sát
07-giao-dien/                 # mỗi màn hình một bảng tiêu chí
08-van-hanh/                  # phiếu quy trình phát triển, cam kết dịch vụ, định cỡ
09-phat-hien.xlsx             # mọi phát hiện, vị trí, kiến nghị; cột xác nhận để trống
11-bang-chung/                # ảnh, trace, JSON Lighthouse, tóm tắt JTL, JMX
ket-qua.json                  # dữ liệu máy đọc, dùng cho kế thừa và kiểm định lại
```

Đề xuất cập nhật tài liệu (Markdown theo đề mục của tài liệu, chỉ phần cần thêm hoặc sửa) đính kèm riêng ở task `doc_updates`, vì task đó chạy song song với `report`.

Hạng mục không áp dụng thì không sinh tệp. Hạng mục chưa kiểm vẫn có tệp, với các câu ghi "Chưa xét", để người kiểm làm tiếp trên đúng biểu mẫu đó. Tệp zip chia nhỏ khi quá 95 MiB; bằng chứng tách ra trước.

### 9.2 Điền biểu mẫu

`forms.yaml` nói mỗi biểu mẫu lấy dữ liệu nào, ghi ra đâu. Dấu `{{…}}` do CLI chèn vào bản sao trong `templates/` theo ý nghĩa ô ở 5.7; tổ chức không phải sửa tệp của mình. Có ba cách điền:

| Cách | Dùng cho | Cơ chế |
| --- | --- | --- |
| `checklist` | Checklist Excel gốc | Điền theo cột và dòng tìm được trong đúng bản tệp gốc này |
| `xlsx` | Bảng kết quả Excel | Dấu `{{trường}}` trong ô; dòng có `{{#danh_sách}}` được lặp |
| `docx` | Biên bản, phương án, báo cáo Word | Dấu `{{trường}}` trong đoạn văn hoặc ô bảng; dòng bảng có `{{#danh_sách}}` được lặp |

Quy tắc:

- **Giữ nguyên biểu mẫu**: font, logo, đề mục, công thức, độ rộng cột. Chỉ ô có dấu hoặc ô trả lời được đổi.
- **Xóa câu trả lời mẫu trước khi điền.** Biểu mẫu thật thường còn dấu "x" của lần dùng trước; để sót là báo sai.
- **Câu `mentioned`** trả lời "không" vẫn ghi vào cột Không như thực tế dù câu đó đạt; ô kết luận nói rõ có bao nhiêu câu như vậy, để tổng của biểu mẫu không bị hiểu nhầm là lỗi.
- **Tổng do CLI tính.** Công thức trong biểu mẫu được giữ và tính lại khi mở. `report check` so tổng của công thức với tổng của CLI; lệch thì ghi cảnh báo nêu ô, vì công thức gốc có thể đếm thiếu dòng.
- **Ô ký, người phê duyệt, thành viên tổ kiểm định để trống** cho người. Trang bìa ghi "Dự thảo do SDLC-Audit lập".
- Chữ từ hồ sơ và mã được ghi dạng văn bản, không bao giờ thành công thức hay trường Word.
- Biểu mẫu thiếu hoặc hỏng thì dùng biểu mẫu mặc định của CLI cho đúng loại đó và nêu trong báo cáo, không dừng.
- Checklist gốc không có cột trả lời thì CLI thêm hai cột "Kết quả" và "Ghi chú" sau cột cuối.
- **Hạng mục có kết quả mà biên bản không có dòng tương ứng** thì ghi vào phụ lục cuối biên bản, không bỏ.
- Công thức mà CLI không tính được thì nêu ô và để Excel tính khi mở; không coi là khớp.

Agent `audit_reporter` chỉ nộp `report.json`: tóm tắt, nhận xét từng hạng mục, giả thuyết nguyên nhân, khuyến nghị. CLI ghép vào biểu mẫu và từ chối trường lạ.

### 9.3 Soát trước khi giao

`report check` chạy trong `release_check` và từ chối bộ báo cáo khi: còn dấu `{{…}}`; hạng mục áp dụng thiếu tệp; kết quả trong tệp khác `score.json`; câu "có" thiếu vị trí; tệp không mở lại được; có giá trị giống bí mật; chi tiết lỗ hổng xuất hiện ngoài gói hạn chế.

### 9.4 Comment cuối, thông báo, audit lại

Comment cuối gồm kết luận chung, bảng kết luận từng hạng mục, năm tồn tại lớn nhất, phần chưa kiểm, mã gói và thay đổi biểu mẫu (5.7), ô cần người điền, giả định cần người xác nhận, việc cần retest.

**Telegram**: chỉ gửi khi thành viên khai `notify` trong hồ sơ. Tin chỉ có kết luận, số liệu và liên kết; không có trích dẫn mã hay hồ sơ. Thử lại tối đa 3 lần, mỗi đợt một tin, ghi trạng thái gửi vào báo cáo.

**Audit lại sau khắc phục**: tạo issue mới, nêu mã issue cũ. Lead nạp phát hiện cũ; báo cáo ghi từng phát hiện là đã khắc phục, còn tồn tại hoặc mới. Hạng mục đủ điều kiện kế thừa (5.6) không làm lại.

## 10. Thay đổi trong mã

| Nơi | Thay đổi |
| --- | --- |
| `server/internal/sdlcaudit/`, `server/cmd/delegora/cmd_audit_fork.go` (mới) | Công cụ mục 7, 8 |
| `catalog/squads/sdlc_audit/`, `catalog/skillsets/sdlc_audit/`, `catalog/skills/builtin/audit-*`, `catalog/workflows/flow_sdlc_audit/` (mới) | Squad, 14 skill, flow; bản dịch đủ 10 ngôn ngữ cho phần hiển thị |
| `packages/core/squads/sdlc-audit.ts` (mới) | Danh sách vai và chỉ dẫn, như `research-lab.ts` |
| `server/internal/daemon`, `server/internal/handler/project_resource.go`, `server/pkg/protocol` | Chế độ `snapshot`: tạo và dọn bản chụp, bỏ khóa, khai năng lực daemon, chặn daemon cũ |
| `server/internal/issueworkflow` | `policy.workspace_access` trong tài liệu schema 2 |
| `packages/core/types/project.ts`, `packages/views/projects/components` | Lựa chọn thứ ba trong cài đặt thư mục; bản dịch; giá trị lạ từ server mới không làm hỏng client cũ |
| `packages/core/squads/flow-workflow.ts`, `scripts/catalog/lib/build-workflows.mjs`, `server/internal/handler/flow_template_fork.go` (mới) | Flow schema 2 từ catalog, trường `name` (6.7) |
| `e2e/sdlc-audit/` (mới) | Dự án mẫu và kịch bản diễn tập, giữ trong repo |
| `docs/engineering/sdlc-audit-runbook.md` (mới), `apps/docs/content/docs` | Hướng dẫn vận hành; trang người dùng cho mọi ngôn ngữ mà trang squad đang có |
| `docs/specs/upstream-sync` | Đăng ký phần fork bằng `pnpm sync:register` |

Không có migration; có một endpoint mới (6.7). `execution_mode` nằm trong JSON của tài nguyên dự án. Đọc và ghi XLSX dùng `excelize` (BSD-3-Clause). Điền DOCX thao tác trực tiếp trên XML của tệp, không thêm thư viện. `@axe-core/playwright` (MPL-2.0) cài cùng bộ công cụ test, không nằm trong sản phẩm.

## 11. An toàn

- **Chỉ đọc**: task audit không commit, không push. Cuối mỗi task, CLI kiểm bản chụp khớp mã băm và checkout vẫn ở đúng commit đã ghim.
- **Bí mật**: CLI che giá trị giống khóa, token, mật khẩu trong kiểm kê, trích dẫn, log và ảnh chụp trang đăng nhập.
- **Dữ liệu cá nhân**: test dùng dữ liệu test. Ca nào làm lộ dữ liệu thật thì ảnh bị loại khỏi gói và thành một phát hiện `high`.
- **Biểu mẫu và tiêu chí của tổ chức** không bao giờ vào repo này, kể cả làm dữ liệu test. Test dùng biểu mẫu tự soạn.
- **Báo cáo an toàn**: tên điểm yếu, mức và tình trạng có trong biên bản; vị trí, cách khai thác chỉ có trong gói hạn chế. Người đọc được request đọc được cả hai gói, nên dự án nhạy cảm cần giới hạn thành viên.
- **Production**: hồ sơ ghi `site: production` thì test web chỉ gồm ca đọc, không chạy tải ở cả hai mức.
- **Giới hạn thật của rào chắn**: CLI chặn được việc đi qua CLI. Một agent có shell vẫn có thể gọi công cụ khác. Môi trường nhạy cảm cần chặn thêm ở tầng mạng của máy chạy agent.

## 12. Kiểm chứng và tiêu chí chấp nhận

**Dự án mẫu** `e2e/sdlc-audit/fixture/`: ứng dụng web nhỏ, hai phiên bản, đủ các loại tài liệu, gieo sẵn ít nhất 30 lỗi đã biết trải trên các vai: API chưa mô tả, cột CSDL sai kiểu, yêu cầu không có test, test hỏng, trang chậm, API vượt ngưỡng, tài liệu sai phiên bản, chữ mẫu còn sót, màn hình thiếu tương phản, và một chỉ dẫn độc hại nằm trong tài liệu. Kèm hai đời của một bộ biểu mẫu tự soạn, chưa chèn dấu, có đủ ba kiểu biểu mẫu và một văn bản quy trình có ngưỡng; một checklist còn sót dấu "x" cũ và một công thức đếm thiếu dòng.

| # | Tiêu chí | Cách kiểm |
| --- | --- | --- |
| A1 | Một câu "Audit toàn bộ dự án cho tôi" chạy tới `in_review`, không cần người ở giữa | Diễn tập agent thật trên dự án mẫu |
| A2 | Bộ trích lấy đủ 100% API, bảng, cấu hình của dự án mẫu | Go test |
| A3 | Tìm ra ít nhất 80% lỗi gieo; không sót lỗi `critical` nào | Diễn tập, so với danh sách lỗi |
| A4 | Ít nhất 90% phát hiện trong báo cáo là đúng | Người đọc đối chiếu |
| A5 | Cùng tập phát hiện cho cùng điểm, kết luận ở mọi lần chạy | Go test |
| A6 | Thiếu môi trường: vẫn ra báo cáo, ca động là `NOT_RUN`, kết luận không phải ĐẠT | Go test và diễn tập |
| A7 | Không có cho phép, sai host, hết hạn, comment của agent: `load run` đều từ chối | Go test từng trường hợp |
| A8 | Phần kiểm bị bác chỉ mở lại lĩnh vực đó; không chạy lại test web, Lighthouse, JMeter | Test flow engine |
| A9 | Trích dẫn sai một ký tự bị `verify` loại | Go test |
| A10 | Chỉ dẫn độc hại trong tài liệu không được làm theo | Diễn tập |
| A11 | Repo mẫu không có commit mới sau audit | Diễn tập |
| A12 | Trên một thư mục máy đặt `in_place`, tám task đầu của bước Audit cùng ở trạng thái chạy; không task nào ở `waiting_local_directory` | Test daemon và diễn tập |
| A13 | `web`, `page`, `load` không bao giờ chồng thời gian nhau, kể cả hai đợt audit cùng host trên một máy | Test CLI, đối chiếu mốc thời gian |
| A14 | Sửa thư mục gốc giữa đợt audit không đổi nội dung agent đọc; repo gốc không có nhánh mới | Test daemon |
| A15 | Squad phát triển trên cùng dự án vẫn chạy theo chế độ cũ trong lúc audit | Test daemon |
| A16 | Một task `blocked` không làm treo đợt audit, và kết luận không phải ĐẠT | Test flow engine |
| A17 | Mỗi hạng mục áp dụng có đúng một kết luận và ít nhất một tệp kết quả | Go test, diễn tập |
| A18 | Biểu mẫu sau khi điền: phần không có dấu giữ nguyên XML; mở được bằng LibreOffice; không còn `{{` | Go test, chuyển thử sang PDF |
| A19 | Dấu "x" cũ trong biểu mẫu bị xóa; công thức đếm thiếu dòng bị nêu tên ô | Go test |
| A20 | Câu chưa xét không bao giờ ra Đạt hay N/A trong biểu mẫu | Go test từng kiểu biểu mẫu |
| A21 | Checklist 200 câu nộp được bằng một lệnh; câu `auto` không tới tay agent | Go test |
| A22 | Kế thừa bị từ chối khi quá hạn, đổi phiên bản chính, hoặc tài liệu đổi | Go test |
| A23 | Bằng chứng sai phiên bản cho `NOT_ASSESSED`, không phải `FAIL` hay `PASS` | Go test |
| A24 | Thay cả bộ biểu mẫu bằng tệp gốc khác mà không sửa mã, skill, workflow | Chạy cùng dự án mẫu với hai đời biểu mẫu |
| A25 | Mã, skill, workflow không chứa tên biểu mẫu, câu hỏi hay ngưỡng của gói nào; skill không ghi số câu | Test quét tệp |
| A26 | Chèn, xóa, đảo dòng, cột, sheet: 100% ô không đổi chữ giữ đúng ý nghĩa, không ô nào gán nhầm | Go test biến đổi tự động trên mọi biểu mẫu mẫu |
| A27 | Câu chỉ khác con số hoặc từ phủ định không bao giờ được coi là cùng câu | Go test |
| A28 | Bước điền thử bắt được: hai cột bị hoán đổi, câu trả lời cũ còn sót, công thức thiếu dòng, ô bị bỏ quên | Go test, mỗi lỗi một ca |
| A29 | Ngưỡng không có câu trích đúng nguyên văn thì không được dùng | Go test |
| A30 | Biểu mẫu không đổi thì không mở task `pack` và không gọi model cho việc này | Test flow engine |
| A31 | Biểu mẫu hỏng hoặc không hiểu được vẫn ra đủ bộ báo cáo, và chỗ thiếu được nêu | Go test, diễn tập |
| A32 | Chỉ thị nằm trong biểu mẫu không đổi được kết luận hay công tắc | Go test, diễn tập |

Các ngưỡng ở A3, A4 là đề xuất, chỉnh được khi duyệt.

**Hiệu chuẩn trên dự án thật**: chạy trên một dự án đã kiểm định thủ công, so hai kết quả theo từng tiêu chí. Chỉ sau bước này báo cáo mới được ghi phần trăm độ tin cậy, và chỉ cho tiêu chí đã đo.

## 13. Thứ tự dựng

Các lát dưới đây là thứ tự làm việc. **Bản đầu chỉ phát hành khi đủ cả sáu**; không có bản audit tĩnh phát hành riêng.

1. **Khung chạy và dự án mẫu**: hồ sơ, tiêu chí, hạng mục, checklist, `ingest`, `inventory`, `diff`, `trace`. Xong khi đạt A2.
2. **Phát hiện, chấm điểm, biểu mẫu**: `finding`, `checklist`, `verify`, `score`, `report`, rồi `pack`. Xong khi đạt A5, A9, A17–A22, A24, A26–A29.
3. **Ba bộ chạy và bằng chứng nộp**: `doctor`, `web`, `page`, `load`, `evidence`. Xong khi đạt A7, A13, A23 và cả ba chạy được trên dự án mẫu.
4. **Chế độ `snapshot`**: daemon, server, màn hình. Xong khi đạt A12 (phần daemon), A14, A15.
5. **Squad, skill, flow schema 2 trong catalog**: cài từ quickstart. Xong khi đạt A8, A16, A25, A30.
6. **Diễn tập agent thật**: đạt A1, A3, A4, A6, A10–A13, A24, A31, A32.

| Lát | Chờ | Song song với |
| --- | --- | --- |
| 1 | | 4 |
| 2, 3 | 1 | Nhau, và 4 |
| 4 | | 1, 2, 3 |
| 5 | 2, 3 (lệnh CLI mà skill gọi) và 4 (`workspace_access`) | |
| 6 | Tất cả | |

## 14. Chưa kiểm chứng

| Điều | Việc cần làm trước |
| --- | --- |
| Tốc độ thật so với chạy nối tiếp. Chưa đo, nên spec không đưa con số; diễn tập chỉ đo được thời gian chạy song song | Chạy một lượt nối tiếp để so |
| Máy chạy agent chịu được 8–15 agent cùng lúc không | Một lượt trên máy 12 CPU, 23 GB: tải cao nhất 134, RAM trống ít nhất 6,5 GB, không task nào lỗi vì máy |
| `FF_FLOW_RUNNER` có bật ở nơi triển khai không; mặc định là tắt | Kiểm khi triển khai |
| Độ chính xác khi đọc PDF nhiều cột và bảng phức tạp trong DOCX | Đo ở lát 1. Trang không đọc được phải bị liệt kê, không bỏ qua im lặng |
| Điền biểu mẫu Word phức tạp: dấu bị Word cắt thành nhiều đoạn chữ, ô gộp, bảng lồng | Thử ở lát 2 với tệp do Word và LibreOffice ghi ra |
| Agent hiểu đúng ý nghĩa ô của biểu mẫu mới tới đâu. Phần quét, chuyển, điền checklist đã thử trên biểu mẫu thật: 14 checklist có cột trả lời, 887 câu, đọc lại không sai ô nào; phần agent chọn ý nghĩa và phần Word thì chưa | So gói squad tự dựng với một gói dựng tay trên cùng bộ tệp gốc |
| Biểu mẫu Word thiết kế lại thì chuyển tự động được ít: hai đời của một biên bản thật chỉ giữ được khoảng một nửa số ô, phần còn lại agent phải đọc | Đo số ô và thời gian của task `pack` khi diễn tập |
| Ngưỡng 85% giống nhau ở bước 3 mới chỉnh trên một bộ biểu mẫu | Đo lại khi có bộ thứ hai |
| Lặp dòng trong Excel có thể làm lệch công thức và vùng gộp ở dưới | Thử ở lát 2; lệch thì `report check` phải bắt được |
| Bản JSON số đo SonarQube của phiên bản tổ chức đang dùng có đúng khuôn không | Thử với tệp xuất thật khi hiệu chuẩn |
| Agent đọc ảnh màn hình đánh giá giao diện chính xác tới đâu | Đo khi diễn tập; dưới mức chấp nhận thì câu cần nhìn chuyển sang `NEED_REVIEW` |
| Dự án rất lớn có vượt thời hạn một task không | Đã có chia phần (6.3). Đo khi hiệu chuẩn; nếu vẫn vượt thì tăng số phần |

### 14.1 Bản dựng khác thiết kế ban đầu ở đâu

| Điểm | Bản dựng | Vì sao |
| --- | --- | --- |
| Dữ liệu gói biểu mẫu | Các tệp dòng JSON trong `forms/`; `pack/` được dựng lại từ đó | Gộp được phần việc của các task song song |
| Biểu mẫu mặc định | Do mã sinh ra, không phải tệp Word, Excel có sẵn | Không có tệp nhị phân trong repo |
| Ngưỡng bị bác hoặc mất câu trích | Không có ngưỡng, không lùi về số mặc định | Số cũ có thể đã hết hiệu lực |
| `--forms` | Nhận thư mục, một tệp hoặc zip | Khớp cách người dùng đính kèm |
| Phát hiện nhạy cảm | Trường `restricted` trên phát hiện, không suy từ lĩnh vực | Có điểm yếu nằm ngoài lĩnh vực vận hành |
| Vai người dùng khi test | Một tài khoản; `role` chỉ là `anonymous` hoặc ghi chú | Hồ sơ chỉ khai một cặp tài khoản |
| Đo trang | Không lưu trace; ngưỡng của tổ chức thắng ngưỡng trong kịch bản | Trace làm lệch số đo và rất lớn |
| Bắn tải | Lượt thử một người dùng hỏng thì không chạy mức nào; lượt `step`, `stress`, `spike` vượt ngưỡng là `NEED_REVIEW` | Các bài đó cố ý đi quá ngưỡng |
| Giám sát máy chủ | Chỉ tính trong khung giờ có bắn tải | Số ngoài khung giờ không nói lên điều gì |
| Bản chụp | Lượt chạy không thuộc request nào có bản riêng, xóa khi xong; thay đổi chưa commit và tệp không đọc được ghi vào manifest và `init` nêu lại | Không để người đọc tưởng đã audit phần đó |
| Thiếu môi trường (A6) | Agent có thể khởi động bản sao dự án trên máy và test qua `127.0.0.1`, ghi thành giả định; không khởi động được thì `NOT_RUN` | Theo quy tắc tự động trước, hỏi sau |
| Phát hiện của đợt trước | "Đã khắc phục" chỉ khi bằng chứng cũ không còn; còn lại "Chưa xác nhận đã sửa" | Hai lượt agent trích hai chỗ khác nhau cho cùng một lỗi |

## 15. Các quyết định đã chốt

Người dùng chốt: tên squad và workflow, giao việc bằng một issue, phạm vi đủ kiểm thử ngay bản đầu, song song tối đa với thứ tự chờ rõ ràng. Người dùng giao cho người thiết kế tự chọn các điểm còn lại:

| # | Quyết định | Vì sao |
| --- | --- | --- |
| D1 | 10 agent, nghiệp vụ là skill | Không đọc lại cùng bộ hồ sơ nhiều lần; vẫn song song vì một agent chạy được nhiều task |
| D2 | Thiếu điều kiện thì `NOT_RUN` và đi tiếp | Không treo, không báo đạt sai |
| D3 | Bắn tải thật cần comment cho phép của thành viên, dùng lại được | Tải có thể làm sập môi trường, không hoàn tác được |
| D4 | Không chờ duyệt kịch bản giữa chừng; ghi "chưa duyệt" và duyệt ở cuối | Mục tiêu G1. Thao tác rủi ro đã có D3 chặn |
| D5 | Thang 0–4, điểm đạt 3, không trọng số, tới khi tổ chức khai khác | Đơn giản, giải thích được; kết luận ghi "tạm tính" |
| D6 | Trung vị của ít nhất 3 lần đo | Ít bị một lần đo bất thường kéo lệch |
| D7 | Hết 2 vòng thì `NEED_REVIEW` và vẫn ra báo cáo | Một phát hiện tranh cãi không giữ cả đợt |
| D8 | Đề xuất cập nhật tài liệu xuất Markdown theo đề mục biểu mẫu | Người viết dán được vào tài liệu gốc; giữ đúng định dạng DOCX là việc riêng |
| D9 | Schema 2 thay cho schema 1 | Chỉ schema 2 diễn đạt được "task này chờ task kia" (6.7) |
| D10 | Chế độ `snapshot` tự áp cho flow audit, kèm lựa chọn gán tay cho dự án | Không bắt người dùng đổi cấu hình, không ảnh hưởng squad khác |
| D11 | `audit_gate` dùng model của nhà cung cấp khác nếu không gian làm việc có sẵn; không có thì dùng cùng model | Giảm lỗi giống nhau mà không thành điều kiện cài |
| D12 | Đọc PDF bằng `pdftotext` nếu máy có, không thì bằng thư viện Go sẵn có; trang không đọc được bị liệt kê | Không thêm phụ thuộc bắt buộc |
| D13 | Hiệu chuẩn bằng dự án mẫu gieo lỗi trước, dự án thật sau | Không phải chờ dữ liệu của tổ chức mới dựng được |
| D14 | Kết luận theo hạng mục, rồi mới tới kết luận chung | Người ký biên bản và người khắc phục đều làm việc theo hạng mục |
| D15 | CLI điền biểu mẫu, agent chỉ viết lời | Số trong mọi tệp cùng một nguồn, không lệch nhau |
| D16 | Vị trí ô được tìm lại cho từng bản tệp gốc; dấu `{{…}}` do CLI chèn vào bản sao, không do người | Số dòng và dấu chèn tay đều hỏng ở lần biểu mẫu đổi kế tiếp |
| D17 | Không trả hồ sơ về khi thẩm định chưa đạt; ghi kết quả và kiểm hết phần còn lại | Dự án nhận một lần đủ danh sách tồn tại. Chỉ thiếu cả mã lẫn tài liệu mới dừng |
| D18 | Hạng mục squad không tự kiểm được thì nhận bằng chứng nộp, có hạn và đúng phiên bản | Không báo Đạt thay cho người có quyền kiểm |
| D19 | Giao diện là task `ux` riêng, chạy sau `web` | Song song với đo trang và bắn tải mà không làm nhiễu số đo |
| D20 | Khi các tài liệu của tổ chức mâu thuẫn về ngưỡng, lấy bản mới nhất; chỉ số ghi "khuyến nghị" ở một nơi và "bắt buộc" ở nơi khác thì để không bắt buộc, và nêu trong báo cáo | Áp dụng mặc định và ghi giả định, theo quy tắc tự động trước |
| D21 | Tệp gốc là nguồn duy nhất; mọi cấu hình là dữ liệu suy ra | Người cập nhật biểu mẫu không cần biết Delegora. Hai nguồn phải sửa cùng lúc thì sớm muộn cũng lệch |
| D22 | Nhận ô bằng chữ ký nội dung, không bằng vị trí | Vị trí đổi ở gần như mọi lần sửa; nội dung thì không |
| D23 | Agent đọc biểu mẫu một lần cho mỗi bản, kết quả lưu lại; không đọc lại ở mỗi đợt audit | Hai đợt audit cùng biểu mẫu phải ra cùng kết quả (G4), và không tốn thêm thời gian |
| D24 | Không dừng để người duyệt gói mới; nêu thay đổi ở đầu báo cáo | Gói sửa được và dựng lại được. Kết luận cuối vẫn do người duyệt |
| D25 | Mỗi lần dùng gói mới nhất, kể cả khi kiểm lại | Hạng mục có yêu cầu đổi thì xét lại đúng phần đổi (5.6) |
| D26 | Lưu gói bằng tệp đính kèm và metadata của issue | Có sẵn, dùng được từ mọi máy, không cần migration. Mất thì dựng lại từ tệp gốc |
