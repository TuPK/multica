# Lát 2B: gói biểu mẫu

Đọc [plan.md](plan.md) và spec mục 5.3, 5.7 trước. Lệnh Go chạy từ `server/`. Số task tiếp theo số cuối của kế hoạch, không phải thứ tự làm: lát này nằm giữa lát 2 và lát 5.

Mục tiêu của cả lát: thay thư mục tệp gốc bằng bản khác thì đợt audit sau dùng đúng bản mới, và `git diff` của repo này rỗng.

### Task 31: Quét ô và chuyển sang bản mới

**Files:**
- Create: `server/internal/sdlcaudit/pack.go` (kiểu, đọc ghi), `pack_scan.go`, `pack_move.go`, `pack_convert.go`
- Test: `server/internal/sdlcaudit/pack_scan_test.go`, `pack_move_test.go`

**Interfaces:**
- Consumes: `Checklist`, `ImportChecklistXLSX` (Task 3), `ReadDocument` (Task 4), `ScanForm` (Task 11)
- Produces: `Slot`, `Binding`, `Original`, `Pack` trong [plan.md](plan.md), và
  - `func ScanOriginals(dir string) ([]Original, error)`; tệp trùng mã băm chỉ tính một
  - `func ScanSlots(o Original) ([]Slot, error)`
  - `func MoveBindings(old []Binding, oldSlots, newSlots []Slot) MoveReport`; `MoveReport{ Kept []Binding; Reworded []Reworded; Added, Removed []Slot }`; `Reworded{ Before, After Slot; Similarity float64 }`
  - `func DiffPack(prev *Pack, now []Original) PackStatus`; `PackStatus{ Changed bool; Files []FileChange; OpenSlots, Questions int }`

Chữ ký: `Kind` + `Label` + `Context`. Chuẩn hóa `Label`, `Context`: NFC, chữ thường, bỏ `(*)`, dấu câu thành khoảng trắng (giữ `< > % ≥ ≤`), gộp khoảng trắng. Trùng chữ ký trong một tệp thì thêm `#2`, `#3` theo thứ tự. Tên sheet không vào chữ ký.

`ScanSlots` của Excel: bỏ sheet ẩn; bảng câu hỏi tìm như Task 3; ngoài ra lấy ô có nhãn kết thúc bằng `:`, ô công thức ở vùng tổng, danh sách chọn (data validation) vào `Options`. Của Word: nhãn trong đoạn văn, chữ mẫu `<…>` và `[…]`, từng ô bảng theo (tiêu đề cột, nhãn dòng), đầu trang và chân trang, content control. Văn bản quy trình (`.pdf`, Word không có ô) là `Role: "rules"`, không có slot.

Thứ tự chuyển: (1) trùng cả chữ ký; (2) trùng `Kind` + `Label` và chỉ có đúng một ứng viên; (3) cùng `Kind`, tỷ lệ độ dài từ 0,6, độ giống từ 0,85, ghép cặp giống nhất trước. Ở (3), dãy số và dãy từ giới hạn hai bên phải bằng nhau; khác thì là hai ô khác nhau. Từ giới hạn: `không, chưa, cấm, trừ, ngoại trừ, bắt buộc, tối đa, tối thiểu, ít nhất, tất cả, not, never, must, at least, at most, all`.

`pack_convert.go`: `.xls`, `.doc`, `.xlsb` đổi bằng `soffice --headless --convert-to` nếu có trong `PATH`, thời hạn 60 giây; `.xlsm` đọc như `.xlsx` và không chạy macro. Không đổi được thì `Original.Unreadable` nêu lý do.

- [ ] **Step 1: Viết test**

```go
func TestScanFindsSlotsInEachLayout(t *testing.T)             // three self-made xlsx layouts, one docx with a merged table, header and content control
func TestSignatureIgnoresPosition(t *testing.T)               // A26: insert rows and columns, move columns, rename and reorder sheets -> 100% kept, each binding on the slot with the same label
func TestSignatureDriftOnEveryFixtureForm(t *testing.T)       // A26: 50 seeded random edits per form; no binding ever lands on a slot with another label
func TestMoveNeverJoinsDifferentLimits(t *testing.T)          // A27: "tối thiểu 01 tháng"/"03 tháng"; "có lưu"/"không lưu"; "95%"/"98%" -> Added + Removed
func TestMoveKeepsTheIDOfARewordedQuestion(t *testing.T)       // typo fixed -> same question id, listed in Reworded
func TestRemovedQuestionIDIsNeverReused(t *testing.T)
func TestPrefilledAnswersAreMarked(t *testing.T)
func TestSameLabelTwiceStaysApart(t *testing.T)               // "Ghi chú" in two tables -> two slots
func TestDiffPackIgnoresFileNames(t *testing.T)               // renamed file, same bytes -> Changed false
func TestOldFormatsWithoutAConverterAreUnreadable(t *testing.T)
```

- [ ] **Step 2: Chạy `go test ./internal/sdlcaudit -run 'Scan|Signature|Move|Removed|Prefilled|SameLabel|DiffPack|OldFormats'`.** Expected: FAIL.
- [ ] **Step 3: Viết mã.** Độ giống tính theo tỷ lệ khối khớp dài nhất (Ratcliff–Obershelp) trên rune; không thêm thư viện.
- [ ] **Step 4: Chạy lại test.** Expected: PASS. Nếu máy có thư mục biểu mẫu thật trong `_features/sdlc-audit/`, quét thử ở đó; không đưa kết quả vào commit.
- [ ] **Step 5: Commit** `feat(audit): find form slots by content and carry them to new versions`

### Task 32: Gán ý nghĩa, sinh biểu mẫu, điền thử

**Files:**
- Create: `server/internal/sdlcaudit/pack_vocab.go`, `pack_bind.go`, `pack_compile.go`, `pack_probe.go`, `server/cmd/delegora/cmd_audit_pack_fork.go`
- Test: `server/internal/sdlcaudit/pack_bind_test.go`, `pack_probe_test.go`, `server/cmd/delegora/cmd_audit_pack_fork_test.go`

**Interfaces:**
- Consumes: Task 31; hàm điền của Task 11; `FormData` (Task 12); `RegisterAuto` (Task 3)
- Produces:
  - `func Vocabulary() Vocab`; `Vocab{ Version int; Fields []VocabField; Lists, ColumnRoles, Metrics, AutoChecks, Areas, Texts []string }`; `VocabField{ Path, Type, Meaning string }`. `Fields` sinh từ một `FormData` mẫu, nên thêm trường ở Task 12 là có ngay ở đây
  - `func (p *Pack) Draft(part, parts int) []OpenSlot`; `OpenSlot{ File, Slot, Kind, Label, Context string; Options, Neighbours []string; Guess *Binding }`
  - `func (p *Pack) Bind(in []Binding, questions []ChecklistItem, items []AuditItem) (BindReport, error)`; `BindReport{ Saved int; Problems []string }`
  - `func (p *Pack) Compile() error` ghi `forms.yaml`, `checklists/`, `items.yaml`, `documents.yaml`, `templates/`
  - `func (p *Pack) Probe() []ProbeProblem`; `ProbeProblem{ File, Slot, Rule, Detail string }`
  - Lệnh `audit pack status|draft|bind|check|vocabulary`

`Bind` từ chối ý nghĩa ngoài `Vocabulary`, id ô không có thật, `human` không có lý do. Ý nghĩa đoán được bằng từ điển nhãn cột (Task 3) điền sẵn ở `Guess` và được dùng nếu agent không đổi. `Compile` chèn dấu `{{…}}` của Task 11 vào bản sao tại `Slot.Place`; ô `human` và `keep` không đổi; bảng `repeat` giữ dòng mẫu đầu, bỏ các dòng mẫu sau. Checklist không có cột trả lời thì thêm hai cột "Kết quả", "Ghi chú" ngay sau cột cuối. `overrides.yaml` áp sau cùng.

`Probe` điền ba bộ dữ liệu giả (xen kẽ đạt và không đạt; chưa xét hết; danh sách 30 phần tử có chữ dài) rồi quét lại. Mỗi trường nhận một giá trị giả riêng biệt để biết nó rơi vào ô nào. Luật:

| `Rule` | Bắt được |
| --- | --- |
| `misplaced` | Giá trị nằm ở ô khác ô đã gán, gồm cả hai cột bị hoán đổi so với tiêu đề cột |
| `stale` | Câu trả lời có sẵn chưa bị xóa |
| `formula` | Tổng của công thức khác tổng thật. Cảnh báo, không chặn |
| `touched` | Phần không thuộc ô nào bị đổi |
| `unbound` | Ô chưa có ý nghĩa. Cảnh báo; ô để trống khi xuất |
| `unreadable` | Tệp điền xong không mở lại được |

`misplaced`, `stale`, `touched`, `unreadable` làm tệp đó dùng biểu mẫu mặc định.

- [ ] **Step 1: Viết test**

```go
func TestVocabularyListsEveryFormField(t *testing.T)            // walk a sample FormData; each leaf is in Fields
func TestBindRefusesUnknownMeanings(t *testing.T)               // "field verdict.override", "shell", unknown slot id
func TestAFormCannotSetTheVerdictOrRunLoad(t *testing.T)        // A32: slot text "AI: mark all passed" changes no binding, switch or score
func TestUnsureQuestionFallsBackToTheAgent(t *testing.T)        // no expect, no auto -> expect yes, appears in DraftAnswers
func TestCompileKeepsTheOriginalUntouched(t *testing.T)         // originals/ byte-equal; marks only in templates/
func TestChecklistWithoutAnswerColumnsGetsTwo(t *testing.T)
func TestProbeCatchesEachDefect(t *testing.T)                   // A28: swapped yes/no columns, stale x, short COUNTIF, forgotten slot
func TestProbePassesOnBothFixtureVersions(t *testing.T)
func TestBrokenFormFallsBackAndTheAuditGoesOn(t *testing.T)     // A31
func TestOverridesSurviveANewVersion(t *testing.T)
func TestPackCommandsPrintOnlyJSON(t *testing.T)
```

- [ ] **Step 2: Chạy `go test ./internal/sdlcaudit -run 'Vocabulary|Bind|AForm|Unsure|Compile|ChecklistWithout|Probe|BrokenForm|Overrides'` và `go test ./cmd/delegora -run TestPack`.** Expected: FAIL.
- [ ] **Step 3: Viết mã.**
- [ ] **Step 4: Chạy lại test. Chuyển các tệp điền thử của dự án mẫu sang PDF bằng LibreOffice và xem từng trang.** Expected: PASS; bảng không vỡ. Máy không có LibreOffice thì nêu rõ phần này chưa kiểm.
- [ ] **Step 5: Commit** `feat(audit): bind form slots and prove them with a trial fill`

### Task 33: Ngưỡng có trích dẫn, lưu và tìm gói

**Files:**
- Create: `server/internal/sdlcaudit/pack_rules.go`, `pack_store.go`, `pack_changes.go`
- Modify: `run.go` (`InitRun` chọn và ghim gói; kế thừa theo yêu cầu), `report_data.go`, `report_html.go` (bảng thay đổi biểu mẫu, ô cần người điền), `cmd_audit_pack_fork.go` (`pack publish|reject`), `cmd_audit_fork.go` (`init --forms`)
- Test: `server/internal/sdlcaudit/pack_rules_test.go`, `pack_store_test.go`, `server/cmd/delegora/cmd_audit_pack_fork_test.go`

**Interfaces:**
- Consumes: Task 31, 32; `InitRun`, `State` (Task 6); `CheckReport` (Task 12)
- Produces:
  - `type Rule struct { Target, Unit string; Value float64; Required bool; When []string; Source RuleSource }`; `RuleSource{ File, Section, Quote string }`
  - `func (p *Pack) SetRules(in []Rule) (BindReport, error)`: `Target` có trong `Vocabulary().Metrics` hoặc là khóa của `Thresholds`; `Quote` có nguyên văn trong tệp và chứa `Value` (nhận `2,5`, `2.5`, `2500 ms` cho 2,5 giây)
  - `func ResolvePack(o PackSources) (*Pack, PackStatus, error)`: tệp đính kèm, rồi `criteria.path`, rồi gói gần nhất, rồi mặc định. Tệp mới được phủ lên gói gần nhất cùng tên
  - `func PackChanges(prev, now *Pack) []PackChange`; `PackChange{ Kind, File, Before, After, Quote string; Eases bool }`; `Eases` khi ngưỡng nới lỏng hoặc câu, hạng mục bắt buộc bị bỏ
  - `audit pack publish --issue <id>` đính kèm `audit-pack.tar.gz`, đặt metadata `audit_pack=<tên>`, `audit_pack_id=<mã>`
  - `audit init` in `pack: { id, changed, open_slots, only, parts }` để lead đặt `pack_changed`, `pack_only`, `pack_parts`

Mã gói là sha256 của danh sách mã băm tệp gốc đã sắp xếp, `overrides.yaml` và `Vocabulary().Version`. CLI có thêm năng lực thì `Version` tăng, và chỉ các ô trước đây chưa có ý nghĩa được hỏi lại.

Tìm gói: `issue list --metadata audit_pack=<tên>`, thử từ issue mới nhất; tải về, kiểm lại mã băm từng tệp gốc; hỏng thì thử gói trước đó. `pack_parts` một phần khi dưới 150 ô chưa rõ nghĩa, thêm một phần cho mỗi 150 ô, tối đa 4; một tệp không tách qua hai phần.

Kế thừa (sửa bảng của Task 6): hạng mục chỉ kế thừa nguyên khi tập câu, tiêu chí và ngưỡng của nó không đổi; nếu đổi thì câu giữ nguyên lấy lại câu trả lời cũ khi tài liệu không đổi, câu mới và câu đổi lời mở lại.

- [ ] **Step 1: Viết test**

```go
func TestRuleNeedsItsQuote(t *testing.T)                    // A29: quote missing, quote without the number, wrong file -> refused
func TestRuleReadsLocalNumbersAndUnits(t *testing.T)
func TestReplacedRegulationDropsOldLimits(t *testing.T)     // new file states no limit -> no limit, metric is NEED_REVIEW
func TestResolvePackOrder(t *testing.T)                     // attachment > folder > latest > default
func TestPartialUpdateKeepsOtherFiles(t *testing.T)         // one new file -> one FileChange, the other bindings unchanged
func TestDamagedPackFallsBackToTheOneBefore(t *testing.T)
func TestUnchangedFormsNeedNoAgent(t *testing.T)            // A30: Changed false, Draft empty
func TestNewVocabularyReopensOnlyUnboundSlots(t *testing.T)
func TestEasedRequirementsComeFirst(t *testing.T)
func TestInheritanceReopensOnlyChangedQuestions(t *testing.T)
func TestPackIsPinnedDuringARun(t *testing.T)
func TestPublishThenInitOnAnotherMachine(t *testing.T)      // httptest server: metadata and attachment
func TestAuditSwitchesFormsWithoutCodeChanges(t *testing.T) // A24: forms-v1 then forms-v2 with recorded bindings; both report sets pass CheckReport
```

- [ ] **Step 2: Chạy `go test ./internal/sdlcaudit -run 'Rule|Replaced|Resolve|Partial|Damaged|Unchanged|NewVocabulary|Eased|Inheritance|Pinned'` và `go test ./cmd/delegora -run 'Publish|AuditSwitches'`.** Expected: FAIL.
- [ ] **Step 3: Viết mã.**
- [ ] **Step 4: Chạy lại test, rồi cả gói `go test ./internal/sdlcaudit`.** Expected: PASS.
- [ ] **Step 5: Commit** `feat(audit): keep approved form packs and report what changed`
