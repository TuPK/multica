# Gói nghề: sổ quy định chuẩn, chữ ký người hành nghề, bằng chứng kiểm (đặc tả)

Trạng thái: đặc tả, chưa triển khai. Kế hoạch: [plan.md](plan.md).
Ngày rà soát: 2026-12-07, nhánh `main`, HEAD `b9d1b0eab6`.
Ngôn ngữ: tiếng Việt. Định danh, đường dẫn, lệnh, tên bảng và trường giữ tiếng Anh.
Quy ước: đường dẫn kèm "(mới)" là đề xuất. Đường dẫn còn lại đã được đọc lúc rà soát.

Liên quan: [Catalog](../template-registry/spec.md) (phong bì manifest, phiên bản), [Delegora bền vững](../durable-platform/spec.md) (F1 kết quả, F3 hệ quả, F6 chú ý, F12 attestation; mã `F`, `D`), [Trải nghiệm cho người không làm kỹ thuật](../non-tech-experience/spec.md) ("spec non-tech"), tài liệu Kit Việt `docs/engineering/kitviet-*.md`.

Đặc tả này thay thế `docs/specs/receipts-domain-packs/` (commit `2f06cfcab6`). Phần còn giá trị của tài liệu đó được gộp vào §8, §9, §11; phần còn lại nằm ở §14.

## 1. Mục đích

Gói nghề phục vụ công việc theo nghề, theo luật Việt Nam, có người hành nghề chịu trách nhiệm. Một squad ngành (ví dụ `kv_accounting`) chỉ cho kết quả đúng khi con số pháp lý nó dùng là con số hiện hành, và kết quả chỉ có giá trị với khách cuối khi có người có chuyên môn đứng tên.

Đặc tả gồm năm phần:

1. **Sổ quy định chuẩn** (§4): đi kèm gói, có căn cứ pháp lý và ngày hiệu lực, do người hành nghề duyệt, máy chủ phục vụ theo ngày.
2. **Dây chuyền cập nhật** (§5, §6): văn bản mới ra thì agent soạn thay đổi, người hành nghề duyệt, gói lên phiên bản, workspace tự nhận, việc đã dùng dòng cũ được đánh dấu soát lại.
3. **Chữ ký người hành nghề** (§7): việc của squad có `signoff` chỉ hoàn tất bởi thành viên có hồ sơ hành nghề phù hợp.
4. **Bằng chứng kiểm cho người dùng** (§8, §9): dòng "Đã được soát" trong giao diện đơn giản, và phiếu bàn giao cho mỗi việc.
5. **Gói đầu tiên** (§10): kê khai thuế cho hộ kinh doanh, phục vụ qua văn phòng dịch vụ kế toán hoặc đại lý thuế.

Phần dùng dữ liệu của lớp durable (§11) để sau, vì các cờ durable chưa bật ở đâu.

## 2. Hiện trạng đã kiểm

| # | Sự thật | Bằng chứng |
| --- | --- | --- |
| H1 | Squad Kit Việt giữ "Sổ quy định - <squad>" là tài liệu knowledge kind `reference` trong từng workspace; agent tự tra nguồn rồi ghi; skill yêu cầu trích mã dòng khi dùng | `catalog/_sources/kitviet/skills/kv-delivery-core/SKILL.md:69-76`; charter `register` của `catalog/squads/kv_accounting/template.json` |
| H2 | Skill cấm ghi ngày, thuế suất, ngưỡng từ trí nhớ; không có dòng trong sổ thì ghi `[chưa tìm thấy trên nguồn chính thức]` | `kv-delivery-core/SKILL.md:73` |
| H3 | `kv_accounting` nhắm kế toán doanh nghiệp; có routine "Lịch hạn nộp thuế"; ranh giới: không nộp, không gửi, không ký | `catalog/squads/kv_accounting/template.json` |
| H4 | 25 flow `flow_*` có task `kind: gate`; flow theo nghề có 3–7 cổng (ví dụ `flow_kv_accounting`: `voucher_gate`, `tax_gate`, `numbers_gate`, `handover`); các flow Kit Việt dừng ở `in_review`, không có transition tới `done` | `catalog/workflows/*/template.json` |
| H5 | Engine không giao cổng cho agent đã làm việc trong cùng vòng (`flow_gate_same_agent`) | `server/internal/handler/flow_engine.go` |
| H6 | `GET /api/issues/{id}/flow` trả `tasks[]` với `kind`, `round`, `outcome`, `closed_at`; client đọc qua `issueFlowOptions`; tiêu đề nằm ở sub-issue (`childIssuesOptions`) | `packages/core/types/issue-flow.ts:76-107`, `packages/core/issue-workflows/queries.ts:49`, `packages/core/issues/queries.ts:606` |
| H7 | Trang chi tiết việc của giao diện đơn giản không hiển thị kết luận kiểm nào | `packages/views/simple/task-detail-page.tsx` |
| H8 | Flow kiểu 1 (mọi flow Kit Việt) bắt buộc mọi task giao cho agent | `server/internal/issueworkflow/flow.go:489` |
| H9 | Kiểm tra ghi issue dùng chung cho cập nhật đơn và hàng loạt: `checkFlowWrite` | `server/internal/handler/flow_guards.go:210`; gọi ở `issue.go:4663`, `issue_fork.go:308` |
| H10 | Knowledge chỉ chạy khi máy chủ có `KNOWLEDGE_URL` | `.env.example`; `server/cmd/server/knowledge.go` |
| H11 | "Hồ sơ đơn vị" là một tài liệu knowledge cho cả workspace | `catalog/_sources/kitviet/skills/kv-company-profile/SKILL.md:8` |
| H12 | `delegora project get` trả cả mô tả dự án; dự án riêng tư và vai trò `guest` đã có | `server/cmd/delegora/cmd_project.go:63`; migration `998_project_access_to_visibility` |
| H13 | Nâng cấp squad Kit Việt giữ phần người dùng đã sửa | `packages/core/squads/upgrade.ts` (`upgradeKitvietSquad`, `upgradeSquadFlow`) |
| H14 | Template có `version` semver; loại `job` được thêm theo mẫu (`catalog/jobs`, validator, `build-jobs.mjs`) | `docs/specs/template-registry/spec.md` §6.3.2; `scripts/catalog/lib/discover.mjs` |
| H15 | Không có thuộc tính nào cho chứng chỉ hành nghề của thành viên | rà `server/migrations` |
| H16 | Dòng `issue_status_transition` ghi actor của mỗi lần đổi trạng thái | durable spec §2.2 |
| H17 | Overlay MCP của task do gateway Delegora dựng (`h.TaskService.Composio = h.ConnectedApps`) | `server/cmd/server/router.go:1601` |
| H18 | `work_outcome.cost_micros`, `verification_cost_micros` không có chỗ nào ghi; mỗi sub-issue cổng vào `done` tạo `work_outcome` riêng | `server/pkg/db/queries/durable_outcome.sql`; `server/internal/service/durable_outcome_store_fork.go` (`enterDone`) |
| H19 | Không cờ durable nào đang bật ở môi trường nào | `docs/specs/durable-platform/rollout.md` |
| H20 | Quy định thuế hộ kinh doanh đổi nhiều lần trong năm: theo nguồn thứ cấp, năm 2026 có ít nhất Nghị quyết 198/2025/QH15, Nghị định 68/2026/NĐ-CP và Nghị định 141/2026/NĐ-CP; các nguồn khác nhau về ngưỡng doanh thu miễn thuế. Chưa đối chiếu văn bản gốc | tra cứu 2026-12-07 |
| H21 | Điều kiện hành nghề dịch vụ làm thủ tục về thuế theo luật quản lý thuế mới (hiệu lực 01/7/2026) chưa xác định được từ văn bản gốc | tra cứu 2026-12-07 |

## 3. Quyết định

| # | Quyết định |
| --- | --- |
| P1 | Sổ quy định chuẩn là nội dung catalog (loại mới `regulation`), nằm trong git, đi qua review như mọi template |
| P2 | Mỗi dòng sổ có căn cứ, ngày hiệu lực, ngày kiểm gần nhất. Không có căn cứ thì không được phát hành |
| P3 | Máy chủ phục vụ sổ trực tiếp từ catalog đã nhúng, không qua knowledge (H10). Agent tra theo ngày bằng CLI. Sổ của workspace (H1) giữ để ghi bổ sung; cùng một đại lượng thì sổ chuẩn thắng |
| P4 | Bản sổ mới có hiệu lực khi máy chủ chạy bản catalog mới. Hướng dẫn agent và flow đổi theo cơ chế nâng cấp có sẵn (H13) |
| P5 | Việc đã trích dòng bị đổi được đánh dấu để soát lại (§6). Không tự mở lại issue đã xong |
| P6 | Hồ sơ hành nghề do thành viên tự khai, owner hoặc admin xác nhận. Không xác minh với cơ quan cấp trong v1 |
| P7 | Template squad có thể khai `signoff`; việc của squad chỉ chuyển sang nhóm `done` bởi thành viên có hồ sơ đúng loại, đã xác nhận, còn hiệu lực. Chữ ký đặt ở bước chuyển trạng thái của yêu cầu vì flow kiểu 1 không giao task cho người (H8). Đây là bước chờ người có căn cứ: "final approval of a deliverable that the spec gives to a person" (AGENTS.md, Automation First) |
| P8 | Delegora là công cụ. Người cung cấp dịch vụ cho khách cuối là thành viên có hồ sơ hành nghề. Gói không nộp, không gửi, không ký thay ai |
| P9 | Dây chuyền cập nhật chạy bằng chính Delegora (squad `pack_maintenance`), đầu ra là pull request vào `catalog/` |
| P10 | Gói đầu tiên là squad mới `kv_household_tax`, không sửa `kv_accounting` |
| P11 | Không ghi giá trị pháp lý cụ thể trong đặc tả, code hay test. Giá trị chỉ nằm trong sổ chuẩn đã duyệt |
| P12 | Dòng "Đã được soát" (§8) chỉ dùng dữ liệu flow có sẵn, làm ở frontend, không cần cờ mới |
| P13 | Phiếu bàn giao (§9) là mô hình đọc từ dữ liệu có sẵn, không bảng mới, không chữ ký số trong v1, và **không phụ thuộc lớp durable**. Khi cờ durable bật thì thêm phần durable |
| P14 | Phần dùng lớp durable (§11) chỉ làm khi xong điều kiện bật cờ của kế hoạch durable (F1, F2 của plan cũ) |
| P15 | Không thêm bước chờ người ngoài P7 và việc merge vào kho mã |

## 4. Sổ quy định chuẩn

### 4.1 Vị trí và định dạng

`catalog/regulations/<id>/` (mới), phong bì manifest chung với `kind: "regulation"`, `id` theo `^[a-z][a-z0-9_]{1,47}$`, ví dụ `vn_household_tax`.

```
catalog/regulations/vn_household_tax/
  template.json      # phong bì + khối regulation
  rows.json          # các dòng
  i18n/<locale>.json # title, description
```

```json
{
  "regulation": {
    "jurisdiction": "VN",
    "domain": "household_tax",
    "as_of": "2026-12-07",
    "maintainers": [{ "role": "tax_agent", "count": 2 }],
    "sources": ["https://thuvienphapluat.vn/", "https://www.gdt.gov.vn/"]
  }
}
```

`maintainers` chỉ ghi vai trò và số người duyệt, không ghi tên (repo công khai).

Một dòng trong `rows.json`:

| Trường | Kiểu | Quy tắc |
| --- | --- | --- |
| `id` | chuỗi | `^[A-Z]{2,6}-[0-9]{3}$`, bất biến, ví dụ `HKD-012` |
| `topic` | chuỗi | `threshold`, `rate`, `deadline`, `form`, `invoice`, `bookkeeping`, `other` |
| `key` | chuỗi, tùy chọn | Khoá của đại lượng, `^[a-z][a-z0-9_]{1,63}$`; các dòng cùng khoá là các giai đoạn của một đại lượng |
| `text` | chuỗi | Câu quy tắc, tiếng Việt, ≤ 1000 ký tự |
| `value` | object, tùy chọn | `{ "type": "money"|"percent"|"date"|"days"|"text", "amount"?, "unit"? }` |
| `basis` | mảng, ≥ 1 | `{ "doc", "article", "url" }` |
| `effective_from` | ngày | Bắt buộc |
| `effective_to` | ngày, tùy chọn | Ngày cuối còn hiệu lực |
| `checked_at` | ngày | Lần người duyệt đối chiếu gần nhất |
| `supersedes` | mảng mã dòng | Dòng cũ mà dòng này thay |
| `changed_in` | semver | Phiên bản sổ mà dòng được thêm hoặc đổi lần cuối; ≤ `version`. Biết dòng nào đổi giữa hai phiên bản mà không cần giữ bản cũ |
| `status` | `active`, `scheduled`, `expired`, `withdrawn` | |

### 4.2 Kiểm tra (`pnpm catalog:check`)

- Mỗi dòng có ít nhất một `basis` có `doc` và `url`.
- `effective_to` ≥ `effective_from`; `checked_at` ≤ ngày build.
- Mã dòng không trùng, không biến mất giữa hai phiên bản: dòng bỏ đi còn lại với `status: withdrawn`.
- Nội dung `rows.json` đổi thì `version` phải tăng (lỗi). Với `--base`: dòng khác bản gốc phải có `changed_in` bằng `version` mới.
- Hai dòng `active` cùng `topic` và `key` có khoảng hiệu lực chồng nhau: lỗi (bắt mâu thuẫn như H20).
- `checked_at` cũ hơn 180 ngày: cảnh báo.

### 4.3 Phục vụ sổ

- Template squad khai `requires: [{ "kind": "regulation", "id": "<id>" }]`.
- Build ghi `regulations.json`; Go đọc qua `catalog.RegulationsJSON()`.
- `GET /api/regulations/{id}?at=YYYY-MM-DD`: các dòng có hiệu lực ở ngày đó (mặc định hôm nay theo múi giờ workspace). `GET /api/regulations/{id}/rows/{rowId}`: một dòng kèm các dòng nó thay. Thành viên và agent của workspace đọc được (pháp luật công khai); cờ tắt thì 404.
- CLI: `delegora regulation show <id> [--at YYYY-MM-DD] [--row <mã>]`.
- Bảng `workspace_regulation (workspace_id, regulation_id, version, seen_at)`. Squad mới cài có phụ thuộc sổ: thêm dòng với phiên bản hiện tại (governance `regulation_installed`). Job hằng giờ: phiên bản nhúng mới hơn thì chạy §6 cho các dòng có `changed_in` lớn hơn phiên bản đã thấy, ghi governance `regulation_updated`, rồi cập nhật `version`.
- Skill `kv-delivery-core`: tra sổ chuẩn trước bằng CLI theo ngày cuối của kỳ đang làm, rồi mới tra sổ của squad; trích `<mã>@<phiên bản>`.

## 5. Dây chuyền cập nhật

Chạy trong workspace của người vận hành gói, squad `pack_maintenance` (mới, catalog):

| Vai | Ai | Việc |
| --- | --- | --- |
| `watcher` | agent | Routine hằng tuần: đọc nguồn trong `regulation.sources`, liệt kê văn bản mới liên quan, kèm liên kết, ngày ban hành, ngày hiệu lực |
| `analyst` | agent | Dòng nào bị ảnh hưởng, dòng mới cần thêm, cổng hay skill nào cần đổi |
| `drafter` | agent | Soạn thay đổi `rows.json`, mở pull request vào `catalog/` |
| `legal_gate` | agent | Soát pull request: căn cứ, ngày, mã dòng |
| (người ký) | người có hồ sơ hành nghề | Hoàn tất yêu cầu theo §7 sau khi đối chiếu từng dòng đổi |
| (phát hành) | người vận hành | Merge, tăng `version`, ghi chú phát hành (mã dòng thêm, đổi, rút; căn cứ; hiệu lực) |

Squad khai `signoff` với loại hồ sơ của người duyệt sổ. Flow dừng ở `in_review`.

## 6. Việc bị ảnh hưởng khi sổ đổi

Khi sổ trong workspace đổi từ phiên bản A sang B, với mỗi mã dòng đổi hoặc rút:

1. Tìm comment của issue trong workspace có trích đúng mã đó (không khớp một phần: `HKD-012` không khớp `HKD-0123`), tạo trong 180 ngày gần nhất, tối đa 500 comment mỗi mã. Tệp đính kèm không được quét.
2. Issue **chưa xong**: thêm comment hệ thống nêu mã dòng, giá trị mới, ngày hiệu lực, mention người được giao. Không đổi trạng thái.
3. Issue **đã xong** mà `effective_from` của dòng mới ≤ ngày vào `done`: tạo issue soát lại gán cho squad, liên kết issue cũ. Kết quả F1 của issue cũ (nếu có) không đổi (D4).
4. Issue đã xong trước khi dòng mới có hiệu lực: không làm gì.
5. Mỗi lần chạy tối đa 50 issue soát lại mỗi workspace; phần còn lại gộp vào một issue liệt kê.

Ghi governance `regulation_impact`.

## 7. Chữ ký người hành nghề

### 7.1 Hồ sơ hành nghề

Bảng `member_credential` (mới), không khoá ngoại:

| Cột | Ghi chú |
| --- | --- |
| `id`, `workspace_id`, `user_id` | |
| `kind` | `tax_agent`, `accountant`, `teacher`, `real_estate_broker`, `lawyer`, `other` |
| `number` | ≤ 64 ký tự |
| `issuer` | ≤ 200 ký tự |
| `valid_until` | Tùy chọn |
| `confirmed_by`, `confirmed_at` | Owner hoặc admin xác nhận; chưa xác nhận thì không dùng để ký |
| `created_at`, `revoked_at` | |

Thành viên tự khai; owner hoặc admin xác nhận, thu hồi; ghi governance `credential_confirmed`, `credential_revoked` (không ghi số chứng chỉ vào tóm tắt). Số chứng chỉ và cơ quan cấp chỉ thành viên đó, owner, admin xem; người khác thấy loại và trạng thái.

### 7.2 Chữ ký khi hoàn tất

Template squad khai `squad.signoff: { "credential": "<loại>" }`. Khi cờ `profession_packs` bật, với issue giao cho squad cài từ template đó:

- Chuyển sang trạng thái thuộc nhóm `done` chỉ thành công khi người thực hiện là thành viên có hồ sơ đúng loại, đã xác nhận, chưa hết hạn, chưa thu hồi. Ngược lại 403 `signoff_required`. Cập nhật đơn và hàng loạt qua cùng kiểm tra (H9). Agent và khách (`guest`) luôn bị từ chối.
- Chuyển sang `cancelled` và trạng thái khác không cần ký.
- Ghi governance `signoff` (loại hồ sơ, id hồ sơ). Người ký là actor của dòng `issue_status_transition` vào `done` (H16).
- `catalog check` từ chối flow của squad có `signoff` mà có transition tới trạng thái `done`, để engine không bao giờ hoàn tất thay người ký.
- Ký xong, hệ thống thêm comment nhãn: "Bản nháp do AI soạn theo Sổ quy định chuẩn <id> v<version>; đã soát và hoàn tất bởi <tên>, <loại hồ sơ>." Agent không viết dòng này. Squad không phụ thuộc sổ thì bỏ phần "theo Sổ quy định chuẩn…".
- Giao diện (đầy đủ và đơn giản): lỗi `signoff_required` hiện thành câu giải thích, không hiện mã lỗi.

## 8. Dòng "Đã được soát" (giao diện đơn giản)

Trong chi tiết việc của giao diện đơn giản, dưới kết quả. Dữ liệu từ `issueFlowOptions` và `childIssuesOptions` (H6), không cần cờ mới (P12):

1. Lấy task có `kind === "gate"`; mỗi (`step`, `task`, `instance`) giữ dòng `round` lớn nhất.
2. Tiêu đề: tiêu đề sub-issue; không có thì khoá `task`.
3. Trạng thái: `approved` → "Đạt"; `rejected` → "Chưa đạt, đang sửa"; `blocked` → "Thiếu thông tin"; chưa có kết luận và chưa đóng → "Đang soát"; giá trị khác → "Đã xong".
4. Hiện "Đã được soát N/M" rồi danh sách. Không có cổng, flow không quản lý, hoặc lỗi: không hiện gì, trang không vỡ.

Từ ngữ theo bảng từ của spec non-tech §6.4: không hiện mã issue, không hiện "gate", "flow", "agent".

## 9. Phiếu bàn giao

### 9.1 Nội dung

Mỗi issue có flow hoặc có chữ ký có một phiếu bàn giao, định dạng `delegora-handover/1`, dựng khi được hỏi:

```go
type Handover struct {
    Format      string            `json:"format"`       // "delegora-handover/1"
    GeneratedAt time.Time         `json:"generated_at"`
    State       string            `json:"state"`        // open | completed
    Work        HandoverWork      `json:"work"`         // issue_id, identifier, title, project_id, project_title, done_at
    Performers  []HandoverActor   `json:"performers"`   // agent làm sub-issue `work`: type, id, name, provider, model, step
    Checks      []HandoverCheck   `json:"checks"`       // cổng vòng mới nhất: step, task, title, result, checker_name, closed_at
    Rules       []HandoverRule    `json:"rules"`        // mã dòng được trích
    Signoff     *HandoverSignoff  `json:"signoff"`      // name, credential_kind, signed_at; null khi chưa ký hoặc không cần
    Durable     *HandoverDurable  `json:"durable"`      // §11; null khi cờ durable tắt hoặc chưa có kết quả
}
type HandoverRule struct {
    Regulation, Code, CitedVersion string
    Status   string // current | changed | withdrawn | unknown
    Text     string // văn bản dòng ở phiên bản hiện tại
}
```

Nguồn:
- `checks`: sub-issue cổng của yêu cầu (cùng quy tắc vòng mới nhất như §8); `result` là `pass`, `fail`, `blocked`, `pending`.
- `rules`: quét comment của yêu cầu và sub-issue tìm `<mã>@<phiên bản>` hoặc `<mã>` thuộc sổ mà squad phụ thuộc; so với sổ hiện tại: cùng nội dung → `current`; `changed_in` lớn hơn phiên bản được trích → `changed`; `withdrawn`; mã lạ → `unknown`.
- `signoff`: dòng `issue_status_transition` vào `done` gần nhất và governance `signoff`.

Không bao giờ có trong phiếu: nội dung comment, tham số lời gọi công cụ, nội dung preview của intent, dữ liệu principal profile, số chứng chỉ.

Một yêu cầu quá 300 sub-issue: chỉ tính 300 sub-issue mới nhất và ghi `truncated: true`.

### 9.2 API và giao diện

- `GET /api/issues/{id}/handover`: thành viên, agent và khách của dự án đọc được issue (qua `loadIssueForUser`). 404 khi issue không có flow và không thuộc squad có `signoff`; 404 khi cờ `profession_packs` tắt.
- Giao diện đầy đủ: khối **Phiếu bàn giao** trong chi tiết issue.
- Giao diện đơn giản: liên kết "Xem phiếu bàn giao" dưới dòng "Đã được soát", mở trang in được (bố cục một cột, không có điều hướng). Chủ hộ là khách của dự án mở được trang này.
- Không quá 10 câu SELECT mỗi lần dựng.

## 10. Gói đầu tiên: kê khai thuế hộ kinh doanh

### 10.1 Người dùng và hồ sơ đơn vị

Văn phòng dịch vụ kế toán hoặc đại lý thuế phục vụ nhiều hộ. Mỗi hộ là một **dự án riêng tư**; chủ hộ có thể là khách của dự án để nộp chứng từ và xem phiếu bàn giao.

Hồ sơ của mỗi hộ nằm trong **mô tả dự án**, dưới `## Hồ sơ đơn vị` (H11, H12). Skill `kv-company-profile`: issue thuộc dự án có mục này thì dùng mục đó, không đọc hồ sơ của workspace.

### 10.2 Squad `kv_household_tax`

| Vai | Việc |
| --- | --- |
| `hkd_lead` | Lập kế hoạch kỳ kê khai, giao việc |
| `hkd_collector` | Liệt kê chứng từ của kỳ; báo phần thiếu |
| `hkd_reconciler` | Đối chiếu doanh thu với hoá đơn và sao kê, tính bằng script |
| `hkd_drafter` | Soạn số liệu tờ khai và bảng tính, chỉ dùng giá trị từ sổ chuẩn |
| `hkd_numbers_gate` | Tính lại mọi con số từ nguồn |
| `hkd_rules_gate` | Kiểm mọi giá trị pháp lý trích đúng mã dòng `active` ở ngày cuối kỳ |
| `hkd_handover` | Cổng bàn giao, như các squad Kit Việt khác |

Template khai `requires` sổ `vn_household_tax` và `signoff: { "credential": "<loại>" }` (loại chốt ở L1, mặc định đề xuất `tax_agent`). Flow: collect → draft → gate → handover → `in_review`. Routine "Lịch kỳ kê khai" hằng tuần, tạo dừng. Thẻ việc `hkd_period_return` "Chuẩn bị số liệu kê khai kỳ này": dự án, kỳ, tệp chứng từ.

Ranh giới: không nộp tờ khai, không gửi, không ký thay.

### 10.3 Sổ `vn_household_tax`

Ngưỡng doanh thu, tỷ lệ theo ngành nghề, kỳ và hạn kê khai, nghĩa vụ hoá đơn điện tử, sổ sách theo nhóm. Dòng và giá trị chỉ thêm qua dây chuyền §5 sau cổng L1 và L2. Phiên bản đầu được tạo với `status: "hidden"` và không có dòng.

## 11. Phần dùng lớp durable (sau khi bật được cờ durable)

Khi `durable_outcomes` (và `durable_effects` cho hệ quả) bật:

### 11.1 Cổng flow thành bằng chứng F1

- Sub-issue có task `kind = gate` không tạo `work_outcome` riêng (sửa F1 §2.4 cho riêng trường hợp này): cổng là người kiểm, kiểm lại người kiểm là đệ quy và tốn lượt chạy. Không đọc được định nghĩa flow thì giữ hành vi cũ.
- Khi yêu cầu vào `done` và có `work_outcome`: mỗi cổng vòng mới nhất (bỏ cổng bị huỷ, bỏ cổng có agent trùng người làm) thành tiêu chí `source = 'flow'`, `check_kind = agent_judgment`, `text = "Cổng flow: <tiêu đề> [<flow_task>]"`, kèm một `outcome_verification` (`approved → pass`; `rejected → fail` mức `medium`; còn lại `unable`). Tiêu chí cùng `text` thì dùng lại; đã có lần kiểm thì không ghi thêm; có ít nhất một lần kiểm thì `sampled = true`. Giới hạn 20 tiêu chí mở giữ nguyên: vượt thì dừng, log `durable_gate_evidence_limit`.

### 11.2 Chi phí

Trong `settleOne`, trước khi chốt: `cost_micros` = Σ `TaskCostMicros` các task trên issue, trừ task kiểm; `verification_cost_micros` = Σ task trong `outcome_check_task` của kết quả. Không ghi lại sau khi chốt.

### 11.3 Phần durable của phiếu bàn giao

`durable`: `verdict`, `settled_at`, `cost.run_micros`, `cost.verification_micros`, `cost.reported` (false khi không task nào có usage: hiện "chưa báo cáo", không phải 0), `attention_minutes`, `effects[]` (≤ 200: source, target, effect_class, reversibility, status, summary).

## 12. Cờ và quy tắc chung

- Cờ `profession_packs` (mới), mặc định tắt: gate §4.3, §6, §7, §9 và việc hiện `kv_household_tax`, `hkd_period_return` trong bộ cài. Nội dung catalog vẫn build khi cờ tắt.
- §8 không có cờ riêng; nó nằm trong giao diện đơn giản (cờ `simple_mode`).
- §11 nằm sau các cờ durable có sẵn.
- Theo [AGENTS.md](../../../AGENTS.md): mã fork ở `*_fork.go`, `*.fork.ts`; hook một dòng vào file upstream, đăng ký `pnpm sync:register`; không khoá ngoại; chỉ mục `CONCURRENTLY`; zod + `parseWithFallback`; chuỗi đủ các locale; không viết tài liệu công khai khi cờ tắt; "Public Repository Writing".

## 13. Cổng cần người quyết

| Cổng | Cần gì | Chặn |
| --- | --- | --- |
| L1 Pháp lý | Luật sư đọc văn bản gốc và xác nhận ranh giới giữa công cụ soạn thảo và dịch vụ làm thủ tục về thuế, ai được phục vụ hộ kinh doanh, loại hồ sơ cho chữ ký. Đặc tả này không phải tư vấn pháp lý | Phát hành `kv_household_tax` |
| L2 Người duyệt sổ | Đủ số người duyệt theo `regulation.maintainers` | Phát hành bất kỳ phiên bản sổ nào |
| L3 Điều khoản | Điều khoản sử dụng: người ký chịu trách nhiệm nghề nghiệp, nền tảng cung cấp công cụ và bằng chứng | Mở gói cho khách bên ngoài |
| L4 Giấy phép phần mềm | Điều kiện của tệp `LICENSE` với dịch vụ cho bên thứ ba | Vận hành dịch vụ cho khách bên ngoài |
| L5 Bật durable | Xong F1, F2 của plan durable và người dùng đồng ý | §11 |

## 14. Hoãn và ngoài phạm vi

| Việc | Điều kiện để làm lại |
| --- | --- |
| Phiếu bàn giao có chữ ký số | Khách cần bằng chứng mang ra ngoài và xác minh độc lập |
| Chỉ số tỷ lệ cho qua sai của người kiểm, bộ đánh giá người kiểm, ghi model người kiểm | Có dữ liệu ≥ 20 kết quả đã chốt mỗi agent trong 90 ngày |
| Tiêu chí test cho đội SDLC | Khi đội kỹ thuật trở lại thành nhóm khách ưu tiên |
| `ui_profile`, màn Hôm nay, `apps` và readiness của gói ngành | Đã có giao diện đơn giản và thẻ việc thay thế |
| Thanh toán cho người ký theo việc | Có người ký thật |
| Nộp tờ khai, ký số, gửi cơ quan thuế; xác minh chứng chỉ với cơ quan cấp; đọc tự động từ phần mềm bán hàng | Ngoài v1 |
| Gói ngoài Việt Nam | Sau khi gói đầu có khách trả tiền |

## 15. Chỉ số

- Số ngày từ khi văn bản có hiệu lực tới khi sổ có dòng tương ứng.
- Tỷ lệ giá trị pháp lý trong đầu ra có trích mã dòng `current`.
- Số lần `hkd_rules_gate` từ chối vì dòng hết hiệu lực.
- Số issue soát lại sau mỗi lần cập nhật sổ, và số đã đóng.
- Tỷ lệ việc hoàn tất có chữ ký; số lần phiếu bàn giao được mở bởi khách của dự án.
- Đề xuất thêm vào phép đo 6.1 của spec non-tech: người thí điểm có đọc và tin dòng "Đã được soát" không.

## 16. Chưa kiểm chứng

- Chưa chạy test, build hay e2e nào.
- Tìm mã dòng trong comment (§6, §9) có giới hạn; chưa đo trên workspace lớn.
- Tiêu đề sub-issue cổng có trùng tiêu đề task trong định nghĩa flow hay không.
- Các điểm pháp lý ở H20, H21 chỉ có nguồn thứ cấp.
