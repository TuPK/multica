# Lát 2: phát hiện, checklist, chấm điểm, bộ biểu mẫu báo cáo

Đọc [plan.md](plan.md) trước. Cần lát 1. Tệp lệnh của lát này: `server/cmd/delegora/cmd_audit_findings_fork.go` (Task 8–10) và `cmd_audit_forms_fork.go` (Task 11, 12).

### Task 8: Phát hiện và kiểm bằng chứng

**Files:**
- Create: `server/internal/sdlcaudit/finding.go`, `verify.go`, `server/cmd/delegora/cmd_audit_findings_fork.go`
- Test: `server/internal/sdlcaudit/finding_test.go`, `verify_test.go`

**Interfaces:**
- Consumes: `Run`, `Search`, `Document`, `Inventory` (lát 1)
- Produces: `Evidence`, `Finding`, `Check` trong [plan.md](plan.md), và
  - `func (r *Run) AddFinding(part string, f Finding) (Finding, error)` cấp id `<PART>-NNN`, ví dụ `CODE-2-014`
  - `func (r *Run) ReviseFinding(area Area, f Finding) error` ghi vào `findings-final-<area>.jsonl`, `Revision` cộng 1; rút phát hiện là sửa `Status` thành `withdrawn`
  - `func (r *Run) AddCheck(part string, c Check) error`
  - `func (r *Run) Findings() ([]Finding, error)`, `func (r *Run) Checks() ([]Check, error)` gộp mọi phần, giữ `Revision` cao nhất của mỗi id, bỏ trùng theo (criterion, vị trí bằng chứng đầu)
  - `func (r *Run) Verify() (VerifyReport, error)`; `VerifyReport{ OK []string; Broken []BrokenEvidence }`; `BrokenEvidence{ FindingID string; Index int; Reason string }`
  - `func (r *Run) GateSample(area Area) (Sample, error)`; `Sample{ Findings, Checks, Answers []string }`
  - `func (r *Run) Rejected() (map[string]string, error)` trả lý do theo id hoặc mã tiêu chí
  - Lệnh `audit finding add|check|revise|withdraw`, `audit check add`, `audit verify`, `audit gate sample|reject|accept`

Giá trị hợp lệ: `Kind` = `missing, incorrect, inconsistent, outdated, test_failed, threshold_failed, needs_information`; `Severity` = `critical, high, medium, low`; `Status` = `open, confirmed, withdrawn, disputed`; `Check.Status` = `PASS, FAIL, NEED_REVIEW, NOT_ASSESSED, NOT_APPLICABLE`.

Mẫu của gate: mọi phát hiện `critical` và `high`; 20% và ít nhất 5 phát hiện còn lại; 20% và ít nhất 2 check `PASS`; 10% và ít nhất 5 câu checklist `PASS` do agent trả lời (Task 9 nối vào). Câu do máy trả lời không lấy mẫu. Chọn theo `State.Seed`, thứ tự id.

- [ ] **Step 1: Viết test**

```go
func TestAddFindingNeedsEvidence(t *testing.T)
func TestMissingFindingNeedsAbsenceEvidence(t *testing.T)        // kind missing with only code evidence -> error
func TestNotApplicableNeedsReason(t *testing.T)
func TestPassNeedsEvidence(t *testing.T)                          // Check PASS without evidence -> error
func TestVerifyBreaksOnOneChangedCharacter(t *testing.T)          // A9
func TestVerifyReadsQuoteAtThePinnedCommit(t *testing.T)          // working tree changed after pin: still OK
func TestVerifyQuoteMovedByLines(t *testing.T)                    // quote on another line of the file -> Broken, reason names the real line
func TestVerifyAbsenceRerunsTheQueries(t *testing.T)              // text now found -> Broken
func TestVerifyMasksSecretsInQuotes(t *testing.T)                 // stored quote is masked and still verifies
func TestFindingsFromParallelPartsDoNotCollide(t *testing.T)
func TestRevisedFindingReplacesTheOldOne(t *testing.T)
func TestRejectionAppliesOnlyToTheRevisionItRead(t *testing.T)
func TestVerifyRunEvidenceNeedsAnExistingCase(t *testing.T)
func TestGateSampleIsStableForOneSeed(t *testing.T)
```

- [ ] **Step 2: Chạy `go test ./internal/sdlcaudit -run 'Finding|Verify|Gate|Pass|Applicable|Rejection'`.** Expected: FAIL.
- [ ] **Step 3: Viết mã.** Bằng chứng mã đọc từ `<dir>/src/<name>/target` hoặc `baseline`. `gate reject` ghi `{finding_id | criterion, revision, reason}` vào `gate-<area>.jsonl`; dòng sau cùng của một id thắng. Lần bác không còn hiệu lực khi phát hiện đã có revision mới hơn.
- [ ] **Step 4: Chạy lại test.** Expected: PASS.
- [ ] **Step 5: Commit** `feat(audit): record findings and verify their evidence`

### Task 9: Trả lời checklist

**Files:**
- Create: `server/internal/sdlcaudit/answers.go`, `answers_auto.go`
- Modify: `server/internal/sdlcaudit/verify.go`, `finding.go` (mẫu của gate, `gate reject` nhận id câu), `server/cmd/delegora/cmd_audit_findings_fork.go`
- Test: `server/internal/sdlcaudit/answers_test.go`, `answers_auto_test.go`

**Interfaces:**
- Consumes: `Checklist`, `AuditItem`, `Answer`, `RegisterAuto` (Task 3), `DocFacts` (Task 4), `Trace` (Task 6), `Finding`, `Evidence` (Task 8)
- Produces:
  - `func (r *Run) AutoAnswers(checklist, subject string) []Answer`
  - `func (r *Run) DraftAnswers(checklist string, subjects []string) (Draft, error)`; `Draft{ Answered []Answer; Open []OpenItem }`; `OpenItem{ Item, Subject, Section, Text, Hint, Expect string; Passages []Passage }`; `Passage{ Document, Section, Quote string }` (tối đa 3 đoạn khớp từ khóa của câu hỏi)
  - `func (r *Run) FillAnswers(part string, in []Answer) (FillReport, error)`; `FillReport{ Saved int; Problems []string }`
  - `func (r *Run) Answers() ([]Answer, error)` gộp mọi phần, giữ `Revision` cao nhất; câu của agent thắng câu của máy
  - `func JudgeAnswer(i ChecklistItem, value string, others map[string]string) (status string)`
  - Lệnh `audit checklist draft <id> [--subject …]`, `fill --file <jsonl> --part <phần>`, `status`

Bảng `JudgeAnswer`:

| Trường hợp | `yes` | `no` | `na` | trống |
| --- | --- | --- | --- | --- |
| `expect: yes` | PASS | FAIL | NOT_APPLICABLE | NOT_ASSESSED |
| `expect: mentioned` | PASS | PASS | NOT_APPLICABLE | NOT_ASSESSED |
| `when_answer` không thỏa, hoặc `when` không khớp | NOT_APPLICABLE | NOT_APPLICABLE | NOT_APPLICABLE | NOT_APPLICABLE |
| Câu mà `when_answer` trỏ tới còn trống | như dòng 1, 2 | như dòng 1, 2 | như dòng 1, 2 | NOT_ASSESSED |

Với `expect: mentioned`, tài liệu im lặng được ghi `status: "FAIL"` kèm phát hiện `missing`; đây là giá trị duy nhất agent đặt trực tiếp.

Quy tắc của `FillAnswers`: nhận cả lô, lưu dòng đúng và liệt kê dòng sai; `yes` cần `where` và một `Evidence`; `no` với `expect: yes` cần `finding_id` đã có; `na` cần `reason`; đổi câu của máy cần `Evidence` và `reason`. Hạng mục kế thừa không mở câu nào.

Phép kiểm `auto`: `cover, history, approvals, glossary, references, name_version, sections, placeholders, ids`. Tài liệu không đọc được thì phép kiểm trả trống, không trả `no`. Khóa `axe:`, `dom:` do Task 15, `jmx:` do Task 17 đăng ký; khóa chưa có nguồn thì câu ở lại `Open`. Câu có `inherit` còn hạn lấy lại câu trả lời cũ với `By: "inherited"`.

- [ ] **Step 1: Viết test**

```go
func TestJudgeAnswerTable(t *testing.T)                     // every cell of the table above
func TestFillTakesTwoHundredAnswersAtOnce(t *testing.T)     // A21; three bad lines are listed, 197 saved
func TestDraftOffersOnlyWhatToolsCannotAnswer(t *testing.T) // A21: no auto item in Open
func TestAutoAnswerOnAnUnreadableDocumentStaysOpen(t *testing.T)
func TestInheritedAnswerExpires(t *testing.T)               // 179 days reused, 181 days open; limit 0 -> never
func TestAutoNameVersionNamesTheDifferingDocument(t *testing.T)
func TestAgentOverridesAToolAnswerOnlyWithEvidence(t *testing.T)
func TestSystemItemsAreAskedOnce(t *testing.T)              // per_system item with three subjects -> one open item
func TestSilenceOnAMentionedItemNeedsAFinding(t *testing.T)
func TestVerifyBreaksAnAnswerWithAWrongQuote(t *testing.T)
func TestRejectedAnswerReopensOnlyItsArea(t *testing.T)
```

- [ ] **Step 2: Chạy `go test ./internal/sdlcaudit -run 'Answer|Fill|Draft|Auto|SystemItems|Silence'`.** Expected: FAIL.
- [ ] **Step 3: Viết mã.** Câu "không" do máy trả lời thì CLI tự ghi phát hiện `low` (hình thức) hoặc `medium` (`approvals`, `name_version`, `ids`), gộp theo tài liệu và phép kiểm để một lỗi không thành nhiều phát hiện.
- [ ] **Step 4: Chạy lại test.** Expected: PASS.
- [ ] **Step 5: Commit** `feat(audit): answer checklists in batches`

### Task 10: Chấm điểm

**Files:**
- Create: `server/internal/sdlcaudit/score.go`
- Modify: `server/cmd/delegora/cmd_audit_findings_fork.go` (lệnh `audit score`)
- Test: `server/internal/sdlcaudit/score_test.go`

**Interfaces:**
- Produces: `func Score(in ScoreInput) ScoreReport`;
  `ScoreInput{ Criteria Criteria; Findings []Finding; Checks []Check; Answers []Answer; Metrics []Metric; Rejected map[string]string; Broken []BrokenEvidence; MissingParts []string; State State; MissingDocs, UnreadableDocs []string }`;
  `ScoreReport{ Verdict string; Provisional bool; Items []ItemResult; Rows []ScoreRow; Metrics []MetricRow; ReasonCodes []string }`;
  `MetricRow{ Name, Subject, Status string; Value float64; Rule *MetricRule; Required bool }`;
  `ScoreRow{ Criterion, Status, Method, Reason string; Score *int; FindingIDs []string }`.
  `Verdict` = `FAIL, INCOMPLETE, PASS`; `Method` = `tool, reviewed, single`.

Quy tắc theo spec 7.5, thứ tự: phát hiện `withdrawn` bỏ qua; phát hiện bị bác hoặc hỏng bằng chứng thành `disputed`, tiêu chí của nó `NEED_REVIEW` nếu không còn phát hiện hợp lệ nào kéo xuống dưới điểm đạt; tiêu chí `change` khi không có baseline là `NOT_ASSESSED`; phần thiếu tệp làm tiêu chí của area đó `NOT_ASSESSED`; `Score` là `nil` khi chưa kiểm. `HasBaseline` suy từ `State.Sources`.

Kết luận hạng mục theo năm bước của spec 7.5, hàm riêng `func scoreItem(i AuditItem, …) ItemResult`. Số đo: khớp tiền tố trong `Metrics` của hạng mục; có số đo mà không có ngưỡng là `NEED_REVIEW`; có ngưỡng `Required` mà không có số đo là `NOT_ASSESSED`, tên nằm trong `Missing`. Nhiều `Subject` thì lấy giá trị xấu nhất. Kết luận chung chỉ đọc `Items` bắt buộc và áp dụng.

- [ ] **Step 1: Viết test bảng**

```go
func TestScoreTable(t *testing.T) // no finding + PASS check -> 4; low -> 3; medium -> 2; high -> 1; critical -> 0; missing required document -> 0
func TestVerdictFailWinsOverIncomplete(t *testing.T)
func TestVerdictIncompleteWhenARequiredCriterionIsNotAssessed(t *testing.T) // A6
func TestVerdictPassIgnoresOptionalNotRun(t *testing.T)
func TestBrokenEvidenceNeverFailsACriterion(t *testing.T)
func TestDisputedDoesNotHideAConfirmedFinding(t *testing.T)                 // one disputed + one confirmed high -> FAIL
func TestBlockedPartMakesItsAreaNotAssessed(t *testing.T)                    // A16
func TestItemStatusTable(t *testing.T)   // one row per rule of spec 7.5, incl. unreadable document -> NOT_ASSESSED, missing document -> FAIL
func TestOptionalItemNeverChangesTheVerdict(t *testing.T)
func TestOneOpenRequiredAnswerKeepsTheItemOpen(t *testing.T)   // 49 PASS + 1 open -> NOT_ASSESSED; an open optional one -> PASS
func TestMetricRuleBounds(t *testing.T)                       // max 80: 80 passes; min 80 exclusive: 80 fails, 80.1 passes
func TestWorstSubjectDecidesAMetric(t *testing.T)             // cpu 60, 91 -> FAIL naming the second host
func TestMetricWithoutARuleIsNeedReview(t *testing.T)
func TestInheritedItemCountsAsPassed(t *testing.T)
func TestScoreIsIndependentOfInputOrder(t *testing.T)                        // A5: shuffle 100 times, same JSON bytes
func TestDefaultCriteriaMarkTheVerdictProvisional(t *testing.T)
```

- [ ] **Step 2: Chạy `go test ./internal/sdlcaudit -run 'Score|Verdict|Item|Metric|Disputed|Broken|Blocked|Provisional'`.** Expected: FAIL.
- [ ] **Step 3: Viết `Score`** là hàm thuần, không đọc đĩa.
- [ ] **Step 4: Chạy lại test.** Expected: PASS.
- [ ] **Step 5: Commit** `feat(audit): score criteria and derive the verdict`

### Task 11: Điền biểu mẫu

**Files:**
- Create: `server/internal/sdlcaudit/formdata.go`, `form_checklist.go`, `form_xlsx.go`, `form_docx.go`, `form_scan.go`
- Test: `server/internal/sdlcaudit/form_checklist_test.go`, `form_xlsx_test.go`, `form_docx_test.go`; `testdata/forms/` (tệp tự soạn, một bản Word ghi bằng LibreOffice, một bản ghi bằng Word)

**Interfaces:**
- Consumes: `FormSpec`, `Checklist`, `Answer`, `ItemResult`, `AuditItem`
- Produces:
  - `type FormData map[string]any`: cây dữ liệu; danh sách là `[]FormData`
  - `func FillChecklist(tpl []byte, lists []Checklist, answers []Answer, d FormData, header map[string]string) ([]byte, []FormWarning, error)`; `tpl == nil` thì tự dựng bảng
  - `func FillXLSX(tpl []byte, d FormData) ([]byte, []FormWarning, error)`, `func FillDOCX(tpl []byte, d FormData) ([]byte, []FormWarning, error)`; `FormWarning{ Form, Place, Message string }`
  - `func ScanForm(raw []byte) (FormScan, error)`; `FormScan{ Kind string; Marks []string; Tables []TableScan; Stale []string; Formulas map[string]string }`
  - `func CheckForms(c Criteria, dir string) []string`

Cú pháp dấu, dùng chung cho Excel và Word:

| Dấu | Nghĩa |
| --- | --- |
| `{{product.version}}` | Giá trị theo đường dẫn |
| `{{result item:URD}}`, `{{result item:PERF,item:PAGE}}`, `{{result checklist:ig}}` | Kết quả xấu nhất của các đối tượng, thành chữ: Đạt, Không đạt, N/A, Chưa xét |
| `{{has doc:URD}}` | Có hoặc Không |
| `{{note item:URD}}` | Lý do và mã phát hiện |
| `{{#functions}}` ở ô đầu, `{{.name}}` ở các ô của cùng dòng | Lặp dòng cho mỗi phần tử; danh sách rỗng thì một dòng "Không có" |
| `{{text conclusion}}` | Lời do agent viết trong `report.json` |
| `{{blank signatures}}` | Cố ý để trống |

Thứ tự xấu nhất: `FAIL, NEED_REVIEW, NOT_ASSESSED, PASS, INHERITED, NOT_APPLICABLE`. Dấu không giải được là lỗi, không thành chuỗi rỗng.

Quy tắc điền checklist: xóa mọi ô ở các cột trả lời của dòng có câu hỏi; ghi `x` vào cột `yes`, `no`, `na` theo `Value`, hoặc nhãn vào cột `result`; `Chưa xét` vào cột `pending` nếu có, không thì để trống và ghi "Chưa xét: <lý do>" ở cột ghi chú; ghi chú ghép vào chữ có sẵn, không đè. Câu `mentioned` mà tài liệu im lặng: `x` ở cột `no`, ghi chú "Tài liệu không nêu". Câu `mentioned` trả lời `no` mà đạt được đếm riêng và nêu ở ô kết luận. Tổng: tính bằng `CalcCellValue` rồi so với số câu của CLI; lệch thì `FormWarning` nêu ô.

- [ ] **Step 1: Viết test**

```go
func TestStaleAnswersAreCleared(t *testing.T)                 // A19: template "x" in C11, answer "no" -> C11 empty, D11 "x"
func TestOpenAnswerIsNeverPassOrNA(t *testing.T)              // A20: for each column layout
func TestPassingNoAnswersAreExplained(t *testing.T)           // 2 mentioned items answered no -> conclusion cell says 2, no warning
func TestFormulaThatMissesARowIsNamed(t *testing.T)           // A19: COUNTIF(C$11:C46) while row 10 has an answer -> warning names the cell
func TestFillKeepsStylesFormulasAndPictures(t *testing.T)     // A18: untouched parts of the zip are byte-equal; picture still there
func TestSubjectColumnsAreFilledApart(t *testing.T)           // "result@doc", "result@real"
func TestNoteIsAppendedNotReplaced(t *testing.T)
func TestXLSXRepeatedRowKeepsMergedCellsBelow(t *testing.T)   // 3 items: rows below move by 2, merged ranges and formulas with them
func TestDOCXMarkSplitAcrossRuns(t *testing.T)                // "{{prod" + "uct.name}}" in two runs -> filled with the first run's style
func TestDOCXRepeatedRowInsideTable(t *testing.T)
func TestDOCXMarksInHeaderFooterAndNestedTable(t *testing.T)
func TestDOCXUntouchedPartsAreByteEqual(t *testing.T)         // A18
func TestUnknownMarkIsAnError(t *testing.T)                   // names the mark and its place
func TestProjectTextIsNeverAFormulaOrMarkup(t *testing.T)     // "=HYPERLINK(..)", "<w:br/>", "{{x}}" from a document appear as text
func TestResultMarkTakesTheWorst(t *testing.T)
func TestChecklistWithoutATemplateIsBuilt(t *testing.T)
func TestCheckFormsNamesEachProblem(t *testing.T)
```

- [ ] **Step 2: Chạy `go test ./internal/sdlcaudit -run 'Form|XLSX|DOCX|Stale|OpenAnswer|Mark|Subject|Note|Passing|ProjectText|Checklist'`.** Expected: FAIL.
- [ ] **Step 3: Viết mã.** DOCX: mở bằng `archive/zip`, chỉ ghi lại `word/document.xml`, `header*.xml`, `footer*.xml`; phần khác chép nguyên byte. Trong mỗi đoạn `w:p`, ghép chữ của các `w:t` để tìm dấu, đặt giá trị vào `w:t` đầu, xóa phần dấu ở các đoạn sau; xuống dòng thành `w:br`. Dòng lặp chép nguyên phần tử `w:tr`. XLSX: `excelize`; dòng lặp dùng `DuplicateRow`, rồi kiểm lại vùng gộp và công thức vì tài liệu của thư viện cảnh báo hàm này có thể làm lệch tham chiếu. `CopySheet` không giữ ảnh, nên biểu mẫu `each: subject` tạo một tệp cho mỗi màn hình.
- [ ] **Step 4: Chạy lại test. Mở các tệp ra bằng `soffice --headless --convert-to pdf` và xem ảnh trang.** Expected: PASS; không trang nào vỡ bảng. Máy không có LibreOffice thì nêu rõ phần này chưa kiểm.
- [ ] **Step 5: Commit** `feat(audit): fill the organisation's Word and Excel forms`

### Task 12: Bộ báo cáo

**Files:**
- Create: `server/internal/sdlcaudit/report.go`, `report_data.go`, `report_html.go`, `report_check.go`, `report_template.html`, `notify.go`, `defaults/templates/{minutes,plan,performance}.docx`, `defaults/templates/{functional,automation,pages,monitoring,findings}.xlsx`
- Create: `server/cmd/delegora/cmd_audit_forms_fork.go` (lệnh `audit report`, `audit report check`, `audit notify`)
- Test: `server/internal/sdlcaudit/report_test.go`, `notify_test.go`

**Interfaces:**
- Consumes: `ScoreReport` (Task 10), hàm điền của Task 11, `RunResult` (kiểu của Task 6; lát 3 ghi `runs/<id>/result.json`, test ở đây tự tạo tệp này)
- Produces:
  - `func (r *Run) FormData(score ScoreReport, text ReportText) (FormData, error)`: nguồn duy nhất cho mọi biểu mẫu
  - `func (r *Run) WriteReport(outDir string, text ReportText) (ReportFiles, error)`; `ReportFiles{ Files []string; Archives []string; Restricted []string; Warnings []FormWarning }`
  - `type ReportText struct { Summary, Conclusion string; Items map[string]string; Recommendations []string; RootCauses []Hypothesis; Retest []string; Updates []DocUpdate }` đọc từ `--text report.json`; khóa lạ là lỗi
  - `func CheckReport(dir string, score ScoreReport) []string` cho `audit report check`
  - `func Notify(ctx context.Context, c NotifyConfig, m Message) NotifyResult`

Cây `FormData` (tên trường là hợp đồng với `forms.yaml`, liệt kê đủ trong `docs/engineering/sdlc-audit-runbook.md` ở Task 28):

| Nhánh | Trường |
| --- | --- |
| `product`, `run` | `name, code, version, baseline, system, site`; `id, date, round, change_level, started, ended, provisional, assumptions[]` |
| `environment` | `url, servers[]{name, count, cpu, ram, software}, network, test_client` |
| `documents[]` | `type, name, version, date, approver, state, must_update` |
| `items[]` | `id, name, result, note, pass, fail, na, open` |
| `functions[]`, `totals` | `name, pass, fail, na, untested, total`; `pass, fail, na, untested, total, tested_pct, passed_pct` |
| `automation` | bốn tỷ lệ kèm tử số, mẫu số; `flows[]`, `cases[]{id, auto_id, function, main, result, reason}` |
| `pages[]`, `load[]` | giá trị từng chỉ số, ngưỡng, kết quả; giao dịch theo mức tải, CCU, TPS, P90, P95, P99, lỗi |
| `servers[]` | `host, cpu_avg, cpu_max, ram_max, disk_max, network_max, result` |
| `weaknesses[]` | `name, severity, state`; chi tiết chỉ có ở `restricted.weaknesses[]` |
| `backup` | `by, date, method, result` lấy từ bằng chứng nộp |
| `findings[]`, `prior_issues[]` | như `Finding`; `id, title, case, result` |
| `verdict`, `recommendations[]` | |

Tệp ra theo spec 9.1. Mỗi hạng mục áp dụng có ít nhất một tệp: có `FormSpec` dùng checklist của nó thì theo biểu mẫu đó, không thì bảng dựng sẵn. Hạng mục `CODE` ra `04-checklist/doi-chieu-ma-nguon.xlsx` gồm từng tiêu chí với điểm, cách kiểm, kiến nghị, cột xác nhận trống. Tách zip khi quá 95 MiB, bằng chứng tách trước.

- [ ] **Step 1: Viết test**

```go
func TestReportShowsNotRunPartsWithReason(t *testing.T)
func TestReportEscapesProjectText(t *testing.T)            // "<script>" from a document appears escaped
func TestReportIsSelfContained(t *testing.T)               // no http(s) src/href except the request link
func TestReportTextCannotChangeTheVerdict(t *testing.T)    // Summary says PASS, score says FAIL -> header is FAIL
func TestEveryApplicableItemHasAFile(t *testing.T)          // A17; excluded item has none; open item still has one
func TestAllFilesShowTheSameNumbers(t *testing.T)          // totals read back from minutes.docx, functional.xlsx, html and ket-qua.json are equal
func TestMinutesLeaveSignaturesEmpty(t *testing.T)
func TestRestrictedDetailStaysOutOfTheMainArchive(t *testing.T) // exploit text from evidence only in bo-bao-cao-attt.zip
func TestReportCheckFindsEachDefect(t *testing.T)          // left-over mark, missing file, changed result, answer without place, secret, unreadable file
func TestTwoCriteriaPacksOneCode(t *testing.T)             // A24: defaults and a pack directory written by the test on the same run
func TestBrokenTemplateFallsBackAndIsReported(t *testing.T)
func TestPriorIssueWithoutACaseIsAFinding(t *testing.T)
func TestUnknownReportTextKeyIsRefused(t *testing.T)
func TestEvidenceZipLeavesOutExcludedFiles(t *testing.T)   // paths listed in runs/<id>/excluded.json
func TestUpdatesNeedAKnownSection(t *testing.T)             // a DocUpdate for a section the document type does not have -> error
func TestEvidenceZipSplitsAt95MiB(t *testing.T)            // limit injected as a variable
func TestNotifySendsNoQuotesAndRetriesThreeTimes(t *testing.T)
func TestNotifyWithoutConfigIsSkipped(t *testing.T)
func TestReauditMarksFindingsFixedOpenOrNew(t *testing.T)  // --previous <dir>
```

- [ ] **Step 2: Chạy `go test ./internal/sdlcaudit -run 'Report|Item|Files|Minutes|Restricted|Criteria|Template|Prior|Evidence|Updates|Notify|Reaudit'`.** Expected: FAIL.
- [ ] **Step 3: Viết mã.** HTML bằng `html/template`. Chữ báo cáo tiếng Việt mặc định, tiếng Anh với `--language en`. `notify` đọc token bot từ biến `AUDIT_TELEGRAM_TOKEN`, chat từ biến mà hồ sơ nêu tên. Phát hiện cũ và mới khớp nhau theo (criterion, document_type, vị trí bằng chứng đầu không tính số dòng).
- [ ] **Step 4: Chạy lại test. Mở `00-ket-luan.html` của dự án mẫu trong Chrome, chuyển các tệp Word và Excel sang PDF và xem từng trang.** Expected: PASS; bảng không tràn ở 1280 px và khi in A4.
- [ ] **Step 5: Commit** `feat(audit): write the report set from the organisation's forms`
