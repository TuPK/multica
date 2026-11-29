# Delegora: Biên nhận công việc và Gói ngành (đặc tả)

Trạng thái: đặc tả, chưa triển khai. Kế hoạch: [plan.md](plan.md).
Ngày rà soát: 2026-11-29, nhánh `durable-platform`, HEAD `1aef23ff2b`, trong lúc một phiên khác còn đang sửa (cuối lần rà: 15 tệp chưa commit thuộc effect, intent, prediction, attention, OCF, governance log và `pkg/redact`).
Ngôn ngữ: tiếng Việt. Định danh, đường dẫn, lệnh, tên bảng và trường giữ tiếng Anh.
Quy ước: đường dẫn kèm "(mới)" là đề xuất, chưa tồn tại. Đường dẫn còn lại đã được đọc lúc rà soát.

Đặc tả này **bổ sung** cho [Delegora bền vững](../durable-platform/spec.md) (gọi là "spec cũ"; mã `F1`–`F12`, `D1`–`D32` là của spec cũ). Kế hoạch cũ: [durable-platform/plan.md](../durable-platform/plan.md).

## 0. Quan hệ với spec cũ

Toàn bộ F1–F12 và D1–D32 giữ nguyên. Đặc tả này chỉ thêm, và sửa đúng những điểm trong bảng.

| Spec cũ | Quan hệ | Chi tiết |
| --- | --- | --- |
| D1 (năm cờ, mỗi giai đoạn một cờ) | Bổ sung | Thêm cờ thứ sáu `durable_receipts` (N2). Tắt cờ này thì hành vi của spec cũ giữ nguyên, trừ hai cột dữ liệu ở N10 |
| F1 §2.3 `cost_micros`, `verification_cost_micros` | Hoàn thiện | Hai cột có trong bảng nhưng không có chỗ nào ghi. Xem §5.3 |
| F1 §2.4 "issue cha có issue con: mỗi issue có kết quả riêng" | **Sửa** cho một trường hợp | Khi `durable_receipts` bật, sub-issue là **cổng** của flow không tạo `work_outcome` riêng; kết luận của cổng thành bằng chứng của issue cha (N5, N6) |
| F1 §2.5 "mỗi required artifact của stage sinh một tiêu chí" | Giữ nguyên, **chưa cài** | Ghi nhận là nợ của chương trình cũ, không nằm trong phạm vi này (§10) |
| F1 §2.6 chốt kết luận | Giữ nguyên | Bằng chứng từ cổng đi qua đúng `DecideVerdict` có sẵn |
| F2 track record | Giữ nguyên | Sub-issue cổng không còn tạo kết quả nên không tính vào uy tín của agent cổng khi cờ mới bật |
| F3, F4 effect và intent | Dùng lại | Biên nhận đọc `effect_event`, `effect_intent` |
| F5 principal profile | Không đụng | Biên nhận **không bao giờ** chứa dữ liệu profile (D13) |
| F6 attention | Dùng lại | Biên nhận đọc `attention_ledger` |
| F7 jury, F8, F9 | Không đụng | |
| F10 reach | Không đụng | Onboarding theo gói ngành dùng danh sách ứng dụng của gói (N11), không chờ job Reach hằng đêm |
| F11 OCF | Không đụng | |
| F12 attestation | Mở rộng nhỏ | Dùng lại khoá, `Sign`, `Canonicalize`, endpoint xác minh cho biên nhận (§4.4) |
| D13, D28 | Áp dụng nguyên | Thiếu khoá thì không ký được |
| D25 (mã mới ở `*_fork.go`, `packages/core/durable/`, `packages/views/durable/`) | Áp dụng nguyên | |

## 1. Mục tiêu và định vị

Delegora giữ định vị của spec cũ: tầng **thể chế** cho công việc do người và agent cùng làm. Đặc tả này làm tầng đó rõ hơn và dùng được hơn cho **cá nhân và doanh nghiệp, đa lĩnh vực**:

1. **Một thứ để xem.** Mỗi việc xong có một **biên nhận**: ai giao, ai làm, ai kiểm bằng gì, ai duyệt, hành động nào đã ra ngoài và có lấy lại được không, tốn bao nhiêu tiền và phút người. Biên nhận là cách nhìn gộp của F1, F3, F6 và F12, không phải tính năng thay thế.
2. **Kiểm được ở mọi ngành.** Gói ngành tận dụng cổng kiểm đã có trong flow (soát chứng từ, soát thuế, soát số, soát tuyên bố, kiểm toán nguồn…) làm bằng chứng nghiệm thu, không cần người dùng tự viết tiêu chí và không tốn thêm lượt kiểm.
3. **Nói được người kiểm tin được đến đâu.** Đo tỷ lệ "đã cho qua rồi bị lật lại" từ dữ liệu thật, và ghi người kiểm khác người làm đến mức nào.
4. **Cùng dữ liệu, mức hiển thị khác nhau** cho cá nhân, đội và doanh nghiệp.

## 2. Hiện trạng đã kiểm (2026-11-29)

| # | Sự thật | Bằng chứng |
| --- | --- | --- |
| H1 | Lớp mở rộng MCP của task được dựng bởi **gateway** Delegora: `h.TaskService.Composio = h.ConnectedApps` | `server/cmd/server/router.go:1561`; `server/internal/connectedapps/service.go:266` |
| H2 | `composio.Service.BuildTaskOverlay` (URL phiên Composio trực tiếp) còn trong mã nhưng **không được nối** vào đâu | `server/internal/integrations/composio/dispatch.go:86`; không có chỗ gán |
| H3 | Cờ `composio_mcp_apps` mặc định tắt; tắt thì task không có overlay | `featureflags/keys.go:114`; `service/task.go:390` |
| H4 | `work_outcome.cost_micros` và `verification_cost_micros` không có câu SQL hay mã nào ghi; luôn bằng 0. Hàm tính giá một task đã có: `TaskCostMicros` | `server/pkg/db/queries/durable_outcome.sql`; `service/budget_accounting.go:102` |
| H5 | Flow theo ngành đã có cổng kiểm riêng: 25/35 workflow có task `kind: gate`. Ví dụ `flow_kv_accounting` có `voucher_gate`, `tax_gate`, `numbers_gate`, `handover` | `catalog/workflows/*/template.json` |
| H6 | Engine không cho agent vừa làm vừa soát trong cùng vòng (`flow_gate_same_agent`) | `server/internal/handler/flow_engine.go:995-1009` |
| H7 | Kết luận của cổng nằm ở `issue.outcome` của sub-issue (`approved`/`rejected`), không được đưa vào kết quả F1 | `handler/flow_engine.go:136-176`; không có tham chiếu cổng trong `service/durable_*` |
| H8 | Mọi sub-issue vào `done` đều tạo `work_outcome`, kể cả sub-issue cổng; ở chế độ `full` nó sinh thêm một task kiểm cho người kiểm | `service/durable_outcome_store_fork.go` `enterDone` (không loại `flow_task`) |
| H9 | Hạ tầng tiêu chí theo template squad đã có, nhưng **0** template khai báo `outcomeCriteria` | `service/durable_squad_criteria_fork.go`; `rg outcomeCriteria catalog` |
| H10 | Flow ngành không phát hành tài liệu knowledge (0 lần `multica knowledge` trong `flow_kv_accounting`, `flow_kv_marketing`), nên tiêu chí `artifact` không hợp với chúng | template workflow |
| H11 | `sdlc_auto`, `planning_auto`, `marketing_auto` không có task cổng | `catalog/workflows` |
| H12 | Secretary cần một runtime Hermes online, nếu không trả 409 | `handler/company_setup.go:27, 122-170` |
| H13 | Người kiểm chọn từ: cài đặt `outcome_verifier_agent_id`, agent reviewer, Secretary, pool; phải khác người làm. Workspace chỉ có một agent thì mọi tiêu chí là `unable` | `service/durable_verification_fork.go` `PickVerifier` |
| H14 | `effect_event` gắn `task_id` (không có `issue_id`); `effect_intent` có cả hai; `attention_ledger` chỉ có `subject_type`/`subject_id` | migration 1072, 1076, 1093 |
| H15 | `service.Sign` ký bất kỳ tài liệu có `issuer`; `VerifyAttestation` xác minh chữ ký, không kiểm `format`; hai route chỉ mở khi `durable_open` bật | `service/durable_attestation_fork.go`; `handler/durable_attestation_fork.go:47` |
| H16 | Không cờ durable nào đang bật ở đâu; review độc lập, Playwright durable và `make check` chưa chạy | [rollout.md](../durable-platform/rollout.md) |
| H17 | `plan.md` và `reconciliation.md` cũ ghi thiếu C6, D7 nhưng `e2e/durable/shadow.spec.ts` đã commit và `effects.spec.ts:566` có kịch bản F5/F6 (chưa chạy) | git, `e2e/durable` |

### 2.1 Đính chính kết luận đã nêu trước đặc tả này

| Đã nói | Đúng là |
| --- | --- |
| "Agent nhận thêm một máy chủ Composio trực tiếp, đi vòng qua Effect Registry" | **Sai.** Chỉ gateway được nối (H1, H2). Phần còn lại ngoài tầm cưỡng chế là MCP và khoá riêng của runtime, đã nêu ở D11 |
| "Secretary là cửa vào cho cá nhân" | Secretary cần Hermes (H12). Cửa vào cho cá nhân là màn **Hôm nay** không cần mô hình (§8.3); brief của Secretary hiện khi đã cài |
| "Gói ngành cần viết bộ tiêu chí cho từng ngành" | Phần lớn ngành đã có tiêu chí dưới dạng cổng flow (H5). Việc cần làm là đưa kết luận cổng vào biên nhận |
| "Biên nhận gộp được ngay chi phí" | Chi phí chưa được ghi (H4); phải sửa trước |

## 3. Quyết định đã chốt

Người dùng giao toàn quyền thiết kế trong khuôn khổ "bổ trợ, không thay thế" spec cũ. Mỗi quyết định là một giả định có nhãn, đổi được sau.

| # | Quyết định | Mục |
| --- | --- | --- |
| N1 | Biên nhận là **mô hình đọc**: dựng từ bảng có sẵn khi được hỏi, không có bảng mới. Lý do: không ghi trùng, không lệch dữ liệu. Đánh đổi: biên nhận chưa chốt thay đổi theo dữ liệu, nên chỉ ký biên nhận đã chốt | 4 |
| N2 | Một cờ `durable_receipts`, phụ thuộc `durable_outcomes` và `durable_effects`, mặc định tắt | 9.1 |
| N3 | Biên nhận có trạng thái `provisional` (kết quả chưa chốt) và `final` (đã `settled`). Không có kết quả thì 404 | 4.2 |
| N4 | Ký biên nhận là hành động đưa dữ liệu ra ngoài: chỉ người, vai owner hoặc admin, chỉ khi `final` | 4.4 |
| N5 | Khi `durable_receipts` bật, sub-issue của flow có task `kind = gate` không tạo `work_outcome`. Sub-issue `work` giữ nguyên | 5.1 |
| N6 | Khi yêu cầu flow vào `done`, mỗi cổng ở vòng mới nhất thành một tiêu chí `source = 'flow'` kèm một lần kiểm (`approved → pass`, `rejected → fail` mức `medium`, còn lại `unable`); cổng bị huỷ thì bỏ qua; cổng do chính người làm của yêu cầu thì bỏ qua. Có ít nhất một lần kiểm thì kết quả là `sampled = true` | 5.2 |
| N7 | Chi phí ghi lúc chốt: `cost_micros` là giá các task trên chính issue (đúng F1 §2.3), `verification_cost_micros` là giá các task kiểm của kết quả. Biên nhận của yêu cầu flow cộng thêm sub-issue khi dựng, không ghi trùng vào DB | 5.3 |
| N8 | Độ tin cậy của người kiểm đo từ dữ liệu có sẵn: tỷ lệ kết quả người đó cho `pass` rồi bị lật (`reopened`, `reverted`, người đổi thành `fail`). Đây là **cận dưới** của tỷ lệ cho qua sai, vì lỗi không ai phát hiện thì không đếm được. Dưới 20 mẫu thì hiện "chưa đủ dữ liệu" | 6.1 |
| N9 | Bộ đánh giá tổng hợp (fixture có lỗi cài sẵn) là bài chạy tuỳ chọn, cần người dùng cho phép vì tốn tiền gọi mô hình. Không chạy trong test mặc định | 6.3 |
| N10 | `outcome_verification` thêm `verifier_provider`, `verifier_model`, điền lúc chèn. Hai cột được điền dù `durable_receipts` tắt (chỉ là dữ liệu, không đổi hành vi), vì bảng chỉ thêm, không sửa | 6.2 |
| N11 | Gói ngành **không** phải loại catalog mới: là template squad có sẵn cộng hai trường tuỳ chọn `apps` và `outcomeCriteria` (đã có) | 7 |
| N12 | Ba gói đầu có cổng sẵn: `kv_accounting`, `kv_marketing`, `research_lab`. Kỹ thuật phần mềm (`sdlc_maintenance`, `sdlc_greenfield`) thêm một `outcomeCriteria` chạy test vì flow SDLC không có cổng | 7.2 |
| N13 | `ui_profile` của workspace (`personal`, `team`, `enterprise`, rỗng) chỉ đổi **hiển thị mặc định**, không đổi quyền, không ẩn đường dẫn. Rỗng giữ giao diện hôm nay | 8 |
| N14 | Màn **Hôm nay** dựng hoàn toàn từ dữ liệu, không gọi mô hình | 8.3 |
| N15 | Không thêm bước chờ người nào (Automation First). Biên nhận, bằng chứng cổng, chi phí, đo người kiểm đều tự chạy. Việc người làm (ký biên nhận, chọn hồ sơ, tạo người kiểm) đều tuỳ chọn và không chặn việc | 9 |

## 4. R1 Biên nhận

### 4.1 Đối tượng của biên nhận

Một biên nhận thuộc về **một issue** và kết quả hiện hành (`work_outcome` không có `superseded_by`) của nó. Với yêu cầu flow (issue có trạng thái flow), phạm vi gồm cả sub-issue do engine mở (`flow_task IS NOT NULL`) cùng dự án với yêu cầu.

### 4.2 Định dạng `delegora-receipt/1`

```go
type Receipt struct {
    Format      string               `json:"format"`       // "delegora-receipt/1"
    GeneratedAt time.Time            `json:"generated_at"`
    State       string               `json:"state"`        // "provisional" | "final"
    Work        ReceiptWork          `json:"work"`
    Requester   *ReceiptActor        `json:"requester"`    // người hoặc agent tạo issue
    Performers  []ReceiptPerformer   `json:"performers"`
    Verification ReceiptVerification `json:"verification"`
    Decisions   []ReceiptDecision    `json:"decisions"`    // intent và proposal gắn issue
    Effects     []ReceiptEffect      `json:"effects"`      // tối đa 200, mới nhất trước
    Cost        ReceiptCost          `json:"cost"`
    Attention   ReceiptAttention     `json:"attention"`
    Truncated   bool                 `json:"truncated"`    // effects bị cắt
}
type ReceiptWork struct {
    IssueID string `json:"issue_id"`; Identifier string `json:"identifier"`; Title string `json:"title"`
    WorkClass string `json:"work_class"`; DoneAt time.Time `json:"done_at"`
}
type ReceiptActor struct { Type string `json:"type"`; ID string `json:"id"`; Name string `json:"name"` }
type ReceiptPerformer struct {
    ReceiptActor
    Provider string `json:"provider"`; Model string `json:"model"`
    Step string `json:"step"` // "" với issue thường; flow_step với sub-issue
}
type ReceiptVerification struct {
    Verdict string `json:"verdict"`; Severity string `json:"severity"`; FailCause string `json:"fail_cause"`
    Mode string `json:"mode"`; Sampled bool `json:"sampled"`; SettledAt *time.Time `json:"settled_at"`
    Checks []ReceiptCheck `json:"checks"`
}
type ReceiptCheck struct {
    Criterion string `json:"criterion"`; Kind string `json:"kind"`; Source string `json:"source"`
    Result string `json:"result"` // pass | partial | fail | unable | waiting
    VerifierType string `json:"verifier_type"`; VerifierName string `json:"verifier_name"`
    Independent bool `json:"independent"` // người kiểm khác mọi người làm
    Diversity string `json:"diversity"`   // other_provider | other_model | same_model | person | system | unknown
}
type ReceiptDecision struct {
    Kind string `json:"kind"` // "intent" | "proposal"
    ID string `json:"id"`; Summary string `json:"summary"`; State string `json:"state"`
    DecidedBy string `json:"decided_by"`; DecidedAt *time.Time `json:"decided_at"`
}
type ReceiptEffect struct {
    Source string `json:"source"`; Target string `json:"target"`; EffectClass string `json:"effect_class"`
    Reversibility string `json:"reversibility"`; Status string `json:"status"`
    Summary string `json:"summary"`; UndoUntil *time.Time `json:"undo_until"`
}
type ReceiptCost struct {
    RunMicros int64 `json:"run_micros"`; VerificationMicros int64 `json:"verification_micros"`
    Reported bool `json:"reported"` // false: không runtime nào báo usage, không được đọc là 0 đồng
}
type ReceiptAttention struct { EstimatedMinutes float64 `json:"estimated_minutes"`; ActualSeconds int64 `json:"actual_seconds"` }
```

Nguồn từng phần:

- **checks:** mọi tiêu chí chưa archive của issue, kèm lần kiểm mới nhất; tiêu chí chưa có lần kiểm là `waiting`. Phiên jury chưa quyết thì `waiting`.
- **effects:** `effect_event` có `task_id` thuộc các task của issue và sub-issue trong phạm vi.
- **decisions:** `effect_intent` có `issue_id` trong phạm vi; `proposal` có `issue_id` trong phạm vi.
- **attention:** `attention_ledger` có subject là `outcome_check` của các kết quả của issue, `effect_intent` hoặc `proposal` ở trên.
- **cost:** `RunMicros` = Σ `TaskCostMicros` các task của issue và sub-issue `work`, trừ task kiểm. `VerificationMicros` = Σ task kiểm của kết quả và task của sub-issue `gate`.

**Không bao giờ có trong biên nhận:** tham số lời gọi công cụ, nội dung preview của intent, nội dung principal profile hay dự đoán, bí mật, nội dung comment.

### 4.3 API

| Phương thức và đường dẫn | Ai | Việc |
| --- | --- | --- |
| `GET /api/issues/{id}/receipt` | thành viên và agent đọc được issue (qua `loadIssueForUser`, gồm quyền dự án hạn chế) | Biên nhận; 404 `receipt_not_found` khi chưa có kết quả; 404 khi cờ tắt |
| `GET /api/issues/{id}/receipt/signed` | người (không phải agent), owner hoặc admin | Biên nhận đã ký, tải về dạng JSON; 409 `receipt_not_final`; 503 `attestation_disabled` khi thiếu khoá |

CLI: `multica issue receipt <issue> [--signed] [--json]` trong `server/cmd/multica/cmd_receipt_fork.go` (mới).

Danh sách sub-issue và task không có phân trang; một issue vượt 500 task thì biên nhận chỉ tính 500 task mới nhất và đặt `truncated = true`.

### 4.4 Ký và xác minh

- Ký dùng khoá, host và `KeyID` của dịch vụ attestation (`MULTICA_ATTESTATION_KEY`, D28): thêm `issuer {host, key_id}`, gọi `service.Sign`.
- Xác minh dùng lại `POST /api/attestations/verify` và `/.well-known/multica-attestation-keys.json`. Hai route mở khi `durable_open` **hoặc** `durable_receipts` bật.
- Phản hồi xác minh thêm trường `format` (giá trị `format` của tài liệu đã xác minh), để bên nhận không nhầm biên nhận với attestation uy tín. Thêm trường là tương thích ngược.

### 4.5 Giao diện

- Chi tiết issue: khối **Biên nhận** ngay dưới khối Nghiệm thu, chỉ khi cờ bật và có kết quả. Dòng đầu: kết luận, người kiểm độc lập hay không, tổng chi phí (hoặc "chưa báo cáo"), phút người. Mở ra thấy kiểm, quyết định, hệ quả.
- Nút "Tải biên nhận đã ký" chỉ hiện với owner/admin và khi `final`.
- Chip biên nhận ở danh sách issue: ngoài phạm vi v1 (cần truy vấn theo lô).

### 4.6 Nghiệm thu R1

1. Issue thường xong: biên nhận `provisional`; sau khi chốt thành `final`.
2. Yêu cầu flow kế toán: `performers` gồm agent của các sub-issue; `checks` gồm các cổng; chi phí gồm sub-issue.
3. Người không có quyền vào dự án hạn chế nhận 404 như `GET /api/issues/{id}`.
4. Biên nhận đã ký xác minh được qua endpoint có sẵn; sửa một byte thì `valid = false`.
5. Không có chuỗi tham số lời gọi hay nội dung profile trong JSON (test quét chuỗi đã cài).
6. Cờ tắt: route trả 404, khối không hiện.

## 5. R2 Bằng chứng từ cổng flow và chi phí

### 5.1 Cổng không tạo kết quả riêng

Khi xử lý chuyển trạng thái vào `done` (`OutcomeService.enterDone`) và `durable_receipts` bật: issue có `flow_task` mà task đó trong định nghĩa flow đang ghim của issue cha có `kind = gate` thì không tạo `work_outcome`. Không đọc được định nghĩa (workflow đã xoá) thì giữ hành vi cũ.

Lý do: cổng là người kiểm. Kiểm lại người kiểm là đệ quy mà spec cũ đã cấm cho `verification` (§1.4), và tốn thêm lượt chạy.

### 5.2 Cổng thành lần kiểm của yêu cầu

Khi yêu cầu flow vào `done` và `work_outcome` được tạo:

1. Đọc sub-issue của yêu cầu; giữ các task cổng; mỗi cặp (`flow_step`, `flow_task`) lấy vòng lớn nhất.
2. Bỏ cổng bị huỷ và cổng có agent trùng `work_outcome.agent_id`.
3. Mỗi cổng còn lại: tiêu chí `check_kind = agent_judgment`, `source = flow`, `text = "Cổng flow: <tiêu đề task> [<flow_task>]"` (tối đa 500 ký tự), `check_spec = {"rubric": "Verdict of flow gate <flow_step>/<flow_task>", "flow_gate": "<flow_step>/<flow_task>"}`. Tiêu chí đã có (so theo `text`) thì dùng lại.
4. Ghi một `outcome_verification`: `verifier_type = agent`, `verifier_id` = agent của sub-issue cổng, `result` theo N6, `note = "Flow gate verdict"`. Đã có lần kiểm cho tiêu chí đó trong kết quả này thì không ghi thêm (chạy lại an toàn).
5. Ghi ít nhất một lần kiểm thì đặt `sampled = true` cho kết quả.

Giới hạn 20 tiêu chí mở mỗi issue giữ nguyên: vượt thì bỏ các cổng còn lại và ghi log `durable_gate_evidence_limit`.

`Schedule` hiện có coi tiêu chí đã có lần kiểm là đã xử lý, nên không tạo thêm task kiểm cho các cổng.

### 5.3 Chi phí

Trong giao dịch chốt (`settleOne`), trước `SettleWorkOutcome`, khi `durable_receipts` bật:

- `cost_micros` = Σ `TaskCostMicros` của các task trên issue, trừ task có trong `outcome_check_task` của bất kỳ kết quả nào.
- `verification_cost_micros` = Σ `TaskCostMicros` của task trong `outcome_check_task` của kết quả này.

Không đổi kết quả đã chốt (D4).

### 5.4 Nghiệm thu R2

1. Flow có ba cổng đều `approved`, cờ bật: kết quả yêu cầu có ba tiêu chí `flow` đã `pass`, không có task `verification` nào cho chúng, chốt `pass`.
2. Một cổng `rejected` ở vòng 1 rồi `approved` ở vòng 2: chỉ vòng 2 tính.
3. Sub-issue cổng vào `done`: không có `work_outcome`. Sub-issue `work`: có.
4. Cờ tắt: sub-issue cổng vẫn tạo kết quả như hôm nay; không có tiêu chí `flow`.
5. Chốt một kết quả có hai task chạy: `cost_micros` bằng tổng `TaskCostMicros`.

## 6. R3 Độ tin cậy của người kiểm

### 6.1 Chỉ số quan sát

Cho mỗi agent kiểm, trong 90 ngày theo `settled_at`, tính cả kết quả đã bị thay (`superseded_by`):

- `checked`: số kết quả có ít nhất một lần kiểm `pass` của agent đó (`verifier_type` là `agent` hoặc `jury`) và không có lần `fail`/`partial` nào của agent đó.
- `overturned`: trong số đó, kết quả có `fail_cause` là `reopened`, `reverted` hoặc `member`.
- `rate = overturned / checked`; khoảng Wilson 95% dùng `WilsonLower` đã có (cận trên = 1 − cận dưới của phần bù).

API `GET /api/outcomes/verifier-quality?window_days=90` trả `[{agent_id, name, checked, overturned, rate, lower, upper, enough}]`; `enough = checked >= 20`; thành viên đọc. Hiện ở Governance → Outcomes, kèm câu "đây là mức tối thiểu: lỗi chưa ai phát hiện thì không được đếm".

### 6.2 Người kiểm khác người làm đến mức nào

Migration `1143` (số giữ chỗ, đánh lại trước khi đẩy): `ALTER TABLE outcome_verification ADD COLUMN IF NOT EXISTS verifier_provider TEXT NOT NULL DEFAULT '', ADD COLUMN IF NOT EXISTS verifier_model TEXT NOT NULL DEFAULT ''`. `InsertOutcomeVerification` điền từ `agent` và `agent_runtime` của `verifier_id`.

`diversity` so người kiểm với **mọi** người làm trong biên nhận (yêu cầu flow có nhiều người làm, và `work_outcome` giao cho squad không có model riêng): người kiểm là thành viên → `person`; `system` hoặc `metric` → `system`; không có người làm là agent, hoặc thiếu provider hay model ở một bên → `unknown`; trùng cả provider lẫn model với một người làm → `same_model`; trùng provider với một người làm → `other_model`; còn lại → `other_provider`. `independent = true` khi người kiểm không nằm trong danh sách người làm.

### 6.3 Bộ đánh giá tổng hợp

- Fixture JSON ở `server/internal/service/testdata/verifier_eval/`: `{id, criterion, rubric, deliverable, expected: "pass"|"fail"|"partial", defect: "none"|"obvious"|"subtle"|"missing"}`; tối thiểu 20 ca, đủ bốn loại lỗi.
- Hàm chấm thuần `ScoreVerifierEval`: số ca, tỷ lệ đúng, precision của `pass`, recall của lỗi, tỷ lệ `unable`.
- Bài chạy thật sau `agentintegration` và `MULTICA_RUN_REAL_AGENT_SMOKE=1` (quy tắc [AGENTS.md](../../../AGENTS.md#testing)), chỉ khi người dùng cho phép (N9).

### 6.4 Nghiệm thu R3

1. Agent cho `pass` 25 kết quả, 2 bị mở lại: `checked = 25`, `overturned = 2`, `enough = true`.
2. 5 kết quả: `enough = false`, giao diện không hiện tỷ lệ.
3. Lần kiểm mới có `verifier_model` đúng với agent lúc kiểm; đổi model sau đó không đổi dòng cũ.
4. `ScoreVerifierEval` đúng trên bộ kết quả giả đã biết.

## 7. R4 Gói ngành

### 7.1 Trường `apps`

Template squad nhận thêm `squad.apps`: mảng 1–20 slug ứng dụng kết nối, `^[a-z0-9_]{1,64}$`, không trùng. `scripts/catalog/lib/validate.mjs` kiểm; `build.mjs` ghi `squad-apps.json`; Go đọc qua `catalog.SquadAppsJSON()`.

### 7.2 Gói đầu tiên

| Gói | `apps` (giả định có nhãn) | Kiểm | Thay đổi catalog |
| --- | --- | --- | --- |
| `kv_accounting` | `gmail`, `googlesheets`, `googledrive` | 4 cổng sẵn có | thêm `apps` |
| `kv_marketing` | `googledocs`, `googlesheets`, `linkedin` | 4 cổng sẵn có | thêm `apps` |
| `research_lab` | `googledrive` | cổng `auditor` | thêm `apps` |
| `sdlc_maintenance`, `sdlc_greenfield` | `github` | một `outcomeCriteria` vai `qa`: `agent_judgment`, rubric "Chạy bộ test của dự án và nêu lệnh đã chạy cùng exit code. Chỉ pass khi mọi lệnh thoát với mã 0." | thêm `apps`, `outcomeCriteria` |

Slug không có trong danh mục ứng dụng của máy chủ thì readiness báo `unavailable`, không phải lỗi.

### 7.3 Readiness

`GET /api/squads/{id}/readiness` (thành viên đọc được squad):

```json
{"template_key":"kv_accounting",
 "apps":[{"slug":"gmail","status":"connected|not_connected|unavailable"}],
 "runtime_online":true,
 "checker":{"available":true,"agent_id":"..."},
 "has_gates":true}
```

`has_gates` đọc từ workflow đang dùng của squad (`active_workflow_id`): có ít nhất một task `kind = gate`. Template squad ngành không chứa flow; flow được gắn khi cài (`template_ref = flow_<squad id>@<rev>`). `checker` dùng `PickVerifier` với người làm là leader squad. Hiện ở trang squad (chỉ khi squad có `template_key` và cờ bật), mỗi mục thiếu có đường tới màn sẵn có: kết nối ứng dụng, runtime, tạo agent.

### 7.4 Nghiệm thu R4

1. `pnpm catalog:check` đỏ khi `apps` sai dạng hoặc trùng.
2. Readiness của squad `kv_accounting` mới cài trên workspace chưa kết nối gì: ba app `not_connected` (hoặc `unavailable`), `has_gates = true`.
3. Issue giao cho squad `sdlc_maintenance` có tiêu chí test; squad không template không nhận gì.

## 8. R5 Mức hiển thị và người dùng cá nhân

### 8.1 `ui_profile`

`workspace.settings.ui_profile` ∈ `""`, `personal`, `team`, `enterprise`.

`GET|PUT /api/workspaces/{id}/ui-profile`; PUT chỉ owner/admin, thân `{"ui_profile":"personal","outcome_verifier_agent_id":"<uuid>|null"}`; trường vắng thì không đổi; ghi bằng `jsonb_set`, không ghi đè khoá khác của `settings`. `outcome_verifier_agent_id` phải là agent của workspace.

`UpdateWorkspace` hiện thay cả `settings` bằng bản client gửi lên. Một client cũ lưu cài đặt khác sẽ làm mất `ui_profile` và `outcome_verifier_agent_id`. Vì vậy khi `durable_receipts` bật, hai khoá này được giữ lại từ bản đã lưu nếu yêu cầu không gửi chúng (hook một dòng vào `UpdateWorkspace`). Muốn xoá thì dùng endpoint `ui-profile` với giá trị rỗng hoặc `null`.

### 8.2 Hiển thị

| | Thanh điều hướng | Tab Governance của durable (`effects`, `outcomes`, `principal`, `reach`) |
| --- | --- | --- |
| `""` hoặc `enterprise` | như hôm nay | tất cả theo cờ |
| `team` | như hôm nay | ẩn `reach` |
| `personal` | ẩn mặc định `company`, `workflow`, `hub`, `autopilots`; thêm liên kết **Hôm nay** | ẩn `reach`; giữ `principal` vì đó là giá trị chính cho người quyết định một mình |

Các tab không thuộc durable (budgets, nhật ký…) và dossier ghế ở trang agent không đổi.

Đường dẫn bị ẩn vẫn mở được qua ⌘K và URL. Thứ tự rail người dùng đã lưu được giữ; ẩn áp sau khi sắp thứ tự.

Chọn hồ sơ: mục trong Settings → Workspace, và một thẻ tuỳ chọn khi tạo workspace trong onboarding (bỏ qua được, mặc định rỗng).

### 8.3 Màn Hôm nay

`GET /api/today` (thành viên):

```json
{"decisions":{"proposals_pending":0,"intents_pending":0,"manual_checks_waiting":0},
 "receipts":[{"issue_id":"","identifier":"","title":"","verdict":"","state":"provisional|final","done_at":""}],
 "attention_week":{"used_minutes":0,"budget_minutes":60},
 "checker_missing":false,
 "latest_brief_id":null}
```

- `receipts`: kết quả hiện hành tạo trong 24 giờ qua, tối đa 20, chỉ issue người gọi đọc được.
- `checker_missing`: không có agent kiểm đủ điều kiện (`PickVerifier` với người làm rỗng trả false hoặc workspace chỉ có một agent). Màn hiện nút "Tạo người kiểm": mở form tạo agent có sẵn với tên gợi ý "Checker", rồi PUT `outcome_verifier_agent_id`.
- Không gọi mô hình. Brief của Secretary chỉ là liên kết khi đã có.

Route `/{slug}/today` cho web và desktop.

### 8.4 Nghiệm thu R5

1. Đổi `ui_profile` không xoá khoá `settings` khác (ví dụ `settle_days`).
2. `personal`: rail không có `company`; mở `/{slug}/company` vẫn được.
3. `""`: giao diện không đổi so với hôm nay.
4. Workspace một agent: `checker_missing = true`.
5. Người không có quyền dự án không thấy issue đó trong `receipts`.

## 9. Yêu cầu chung

### 9.1 Cờ

`durable_receipts` khai báo trong `featureflags/keys_fork.go`, thêm vào `durableFrontendFlags` và `DurableDependencies()` (`{durable_outcomes, durable_effects}`), `DURABLE_FLAGS.receipts` trong core. Mọi route, job hook và khối giao diện mới đọc cờ; tắt thì không đổi hành vi (trừ N10).

### 9.2 Quy tắc mã và dữ liệu

Theo [AGENTS.md](../../../AGENTS.md) và D25: Go mới trong `*_fork.go`; TypeScript mới trong `packages/core/durable/`, `packages/views/durable/`; file upstream chỉ nhận hook một dòng và ghi vào `pnpm sync:contract`; không khoá ngoại; phản hồi UI qua zod + `parseWithFallback` có test sai dạng; chuỗi mới đủ 9 locale; chữ hiển thị là **Delegora**; không viết tài liệu công khai khi cờ tắt; đọc workspace-scoped lọc `workspace_id`; issue tải qua `loadIssueForUser`.

### 9.3 Hiệu năng

`GET receipt` không quá 12 câu SELECT; `GET /api/today` không quá 6. Đo bằng test đếm câu, theo mẫu `TestGateReadBudget`.

### 9.4 Chỉ số thành công (theo dõi, không tối ưu)

- Tỷ lệ việc xong có biên nhận `final`.
- Tỷ lệ tiêu chí đến từ cổng hoặc template.
- Tỷ lệ `unverified` (hiển thị trung thực, không ép về 0).
- Cận dưới tỷ lệ cho qua sai của từng người kiểm.
- Thời gian từ tạo workspace tới biên nhận đầu tiên.

## 10. Ngoài phạm vi

| Việc | Lý do |
| --- | --- |
| SCIM, kiểm nội dung kiểu AI guardrail, audit JSON có truy vấn | Cần cho doanh nghiệp lớn; mỗi việc cần đặc tả riêng |
| Tiêu chí `artifact` tự sinh từ stage của initiative (F1 §2.5) | Nợ của chương trình cũ |
| Trigger chuyển trạng thái ghi khi cờ tắt (rollout Q1) | Cần người viết spec cũ quyết |
| Chip biên nhận ở danh sách issue | Cần truy vấn theo lô; làm sau khi đo |
| Xoá `composio.Service.BuildTaskOverlay` không dùng | File upstream; giữ để merge không xung đột. Đã có test chặn nối lại (plan P0) |
| Attestation cho agent chưa đăng Hub | Biên nhận đã ký đủ làm bằng chứng mang đi; đổi định dạng 13.2 là việc riêng |
| Thanh toán, chợ, mobile, CSKH đa kênh, trình dựng workflow kéo thả | Như spec cũ §16 và định hướng đã chốt |

## 11. Cổng cần người quyết (không chặn việc xây)

| Cổng | Cần gì | Chặn việc gì |
| --- | --- | --- |
| G1 Giấy phép | `LICENSE` Part I 1(a): cung cấp dịch vụ cho bên ngoài cần giấy phép thương mại của Index Labs; 1(b): đổi tên, logo hiển thị cần văn bản miễn trừ. Repo chưa ghi nhận văn bản nào. Không phải tư vấn pháp lý | Mở dịch vụ cho khách cá nhân/doanh nghiệp bên ngoài |
| G2 Khoá ký | Đặt `MULTICA_ATTESTATION_KEY` và quy trình xoay khoá | Biên nhận đã ký |
| G3 Bật cờ | Xong checklist F1 của plan cũ (review, e2e, `make check`) và người dùng đồng ý (F2 plan cũ) | Dùng thật mọi tính năng durable, gồm đặc tả này |
| G4 Chạy bộ đánh giá thật | Đồng ý chi tiền gọi mô hình | Con số recall của người kiểm trước khi có dữ liệu thật |

## 12. Chưa kiểm chứng

- Chưa chạy test, build hay e2e nào trong lần rà soát này.
- Slug ứng dụng ở §7.2 chưa đối chiếu với danh mục ứng dụng của một máy chủ đang chạy.
- Chưa đo dữ liệu thật: tỷ lệ sub-issue cổng, số mẫu người kiểm.
- Runtime có MCP hoặc khoá riêng vẫn làm được hành động ngoài nền tảng; chỉ khai báo được (D11).
- Tệp chưa commit của phiên khác thuộc effect, intent, prediction, attention, OCF, governance log, `pkg/redact`; trước khi làm R1 phải đọc lại bản đã commit, và các số dòng trích dẫn trong những tệp đó có thể đã đổi.

## 13. Nghiệm thu tổng

Trên workspace thử (DB test, cờ `durable_outcomes`, `durable_effects`, `durable_receipts` bật): cài `kv_accounting`; giao một yêu cầu; chạy flow bằng runtime giả đến khi các cổng `approved` và yêu cầu `done`; biên nhận có bốn cổng, người kiểm độc lập, chi phí, trạng thái `provisional`; đẩy đồng hồ tới `settle_at`; biên nhận `final` kết luận `pass`; tải bản ký và xác minh; mở lại issue; kết quả `fail/reopened` và chỉ số người kiểm của agent cổng tăng `overturned`.
