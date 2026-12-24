# SDLC-Audit Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Squad SDLC-Audit và workflow SDLC-Audit-Auto kiểm định hồ sơ, mã nguồn và chất lượng của một dự án từ một issue, không cần người ở giữa.

**Architecture:** `delegora audit` (Go, không gọi model) làm phần đếm, đo, kiểm bằng chứng và chấm điểm và điền bộ biểu mẫu báo cáo của tổ chức. Biểu mẫu, checklist, ngưỡng được suy ra từ tệp gốc thành một gói dữ liệu, nên tổ chức đổi biểu mẫu không kéo theo đổi mã. Mười agent đọc hiểu, trả lời checklist và ghi phát hiện qua CLI đó. Flow schema 2 xếp việc song song và nối tiếp; chế độ `snapshot` cho cả squad đọc chung một bản chụp chỉ đọc.

**Tech Stack:** Go (cobra, yaml.v3, excelize v2.11.1, ledongthuc/pdf), TypeScript (React, zod, Vitest), Node ESM, Playwright 1.66.1, Lighthouse 13.9.1, puppeteer-core 26.3.0, @axe-core/playwright 4.14.1, Apache JMeter 5.6.3.

**Spec:** [spec.md](spec.md). Đồ thị flow: [flow-prototype.json](flow-prototype.json).

Kế hoạch chia bảy tệp, 33 task. Người làm một lát đọc tệp này và tệp của lát đó.

| Lát | Tệp | Task | Chờ | Song song với |
| --- | --- | --- | --- | --- |
| 1 | [plan-lat1-doc-kiem-ke.md](plan-lat1-doc-kiem-ke.md) | 1–7 | | 4 |
| 2 | [plan-lat2-phat-hien-cham-diem.md](plan-lat2-phat-hien-cham-diem.md) | 8–12 | 1 | 3, 4 |
| 2B | [plan-lat2b-goi-bieu-mau.md](plan-lat2b-goi-bieu-mau.md) | 31–33 | 2 | 3, 4 |
| 3 | [plan-lat3-kiem-thu-dong.md](plan-lat3-kiem-thu-dong.md) | 13–19 | 1 | 2, 4 |
| 4 | [plan-lat4-snapshot.md](plan-lat4-snapshot.md) | 20–23 | | 1, 2, 3 |
| 5 | [plan-lat5-squad-flow.md](plan-lat5-squad-flow.md) | 24–28 | 2B, 3, 4 | |
| 6 | [plan-lat6-dien-tap.md](plan-lat6-dien-tap.md) | 29–30 | 5 | |

Trong lát 1: Task 2 xong thì Task 3, 4 và 5 song song; Task 6 chờ cả ba; Task 1 độc lập với 2–6 và phải xong trước Task 7. Trong lát 2: Task 8 xong thì Task 9 và 11 song song; Task 10 chờ 9; Task 12 chờ 10 và 11. Lát 2B nối tiếp 31, 32, 33; Task 31 chỉ cần Task 4 và 11 nên bắt đầu được cùng lúc với Task 12. Trong lát 3: sau Task 13, các Task 14, 16, 17, 19 song song; Task 15 chờ 14; Task 18 chờ 17. Lát 2 và 3 không sửa chung tệp: mỗi lát có tệp lệnh riêng.

## Global Constraints

- Làm trực tiếp trên `main`. Mỗi task một commit conventional, tiếng Anh, kết thúc bằng dòng `Co-Authored-By` theo quy định. Không push nếu người dùng chưa bảo. Không mở PR sang upstream.
- Hai phiên cùng dùng một checkout: chỉ `git add` đúng tệp của task mình.
- Repo công khai: không tên tổ chức, tên sản phẩm nội bộ, số văn bản, người, checklist nội bộ. Dự án mẫu tên `Demo Shop`. Biểu mẫu và checklist thật của tổ chức không bao giờ vào repo, kể cả làm dữ liệu test.
- Bản đầu chỉ phát hành khi đủ cả bảy lát.
- Mã, skill, flow không nêu tên biểu mẫu, số câu hay ngưỡng của tổ chức nào; skill trỏ tới `audit pack vocabulary` và dữ liệu trong gói. Giá trị mặc định chỉ nằm ở `defaults/`.
- `internal/sdlcaudit` không gọi model và không import `internal/handler` hay `internal/service`.
- Mọi lệnh `delegora audit` in JSON ra stdout, chẩn đoán ra stderr. Exit `0` chạy xong (kể cả khi kết quả là FAIL), `1` lỗi dùng hoặc lỗi máy, `2` dành riêng cho lệnh kiểm (`criteria check`, `pack check`, `report check`, `web|page|load check`, `finding check`, `verify`) khi có lỗi phải sửa.
- Task audit chỉ đọc: không commit, không push, không ghi vào nguồn.
- Thiếu điều kiện chạy: kết quả `NOT_RUN` kèm `reason`, exit `0`.
- Phiên bản ghim: Playwright `1.66.1`, Lighthouse `13.9.1` (Node `>=22.19`), puppeteer-core `26.3.0`, `@axe-core/playwright` `4.14.1`, JMeter `5.6.3` với sha512 `5978a1a35edb5a7d428e270564ff49d2b1b257a65e17a759d259a9283fc17093e522fe46f474a043864aea6910683486340706d745fcdf3db1505fd71e689083`.
- Tệp riêng của fork có đuôi `_fork.go` hoặc `.fork.ts`; tệp upstream chỉ thêm lời gọi một dòng khi làm được.
- Không sửa schema CSDL. Test Go chạm CSDL dùng `delegora_multica_51_test` với `-p 1`, không bao giờ dùng CSDL dev.
- Chạy `pnpm catalog:build` trước `vitest`, `tsc`, `go test` khi chạy ngoài turbo hoặc make.
- Test mặc định không gọi JMeter, Lighthouse, trình duyệt hay CLI agent của máy; dùng tệp thực thi giả do test tạo. Test chạy công cụ thật đặt sau build tag `audittools`.
- Copy giao diện có đủ mọi locale trong `packages/views/locales/`; mô tả chỉ thêm khi nêu một hệ quả không hiển nhiên.
- Comment trong mã bằng tiếng Anh, chỉ nêu lý do không hiển nhiên.

## Review Focus

Những tình huống spec chưa nói rõ và dễ gặp nhất:

1. Hồ sơ tiếng Việt lẫn dấu tổ hợp và dấu dựng sẵn ("hủy" viết hai cách): `search` phải khớp cả hai, nếu không sẽ báo "thiếu" sai. Task 6 có test.
2. PDF scan không có lớp chữ: tài liệu bị ghi là không đọc được và tiêu chí liên quan `NOT_ASSESSED`, không phải "thiếu nội dung". Task 4 có test.
3. Repo có submodule hoặc Git LFS chưa tải: các đường dẫn đó được liệt kê là không đọc được. Task 21 có test.
4. Đăng nhập hết hạn giữa bộ test: các ca sau ghi `BLOCKED` với lý do phiên, không phải hàng loạt `FAIL`. Task 14 có test.
5. Biểu mẫu Excel thật còn dấu "x" của lần dùng trước, hoặc công thức đếm thiếu dòng: dấu cũ phải bị xóa, ô công thức sai phải bị nêu. Task 11 có test.
6. Word cắt một dấu `{{trường}}` thành nhiều đoạn chữ vì đổi font giữa chừng: vẫn phải điền được và giữ kiểu chữ của đoạn đầu. Task 11 có test.
7. Máy khởi động lại hoặc agent chết khi đang bắn tải: JMeter không được chạy tiếp không ai trông, và lượt đó là `ABORTED`. Task 13 có test.

8. Tổ chức nộp tệp mới nhưng quên một tệp cũ: tệp không nộp vẫn còn hiệu lực, không biến mất. Task 33 có test.
9. Hai đời của cùng một biểu mẫu nằm chung thư mục: chỉ một đời được dùng, và báo cáo nói đời nào. Task 32 có ca trong `TestProbePassesOnBothFixtureVersions`.

## Tên và kiểu dùng chung

Gói `server/internal/sdlcaudit`. Task ghi ở ngoặc là nơi định nghĩa; task khác chỉ dùng.

```go
// (Task 2)
type Area string // "code" | "docs" | "trace" | "test" | "perf" | "ops"

// đúng các khóa YAML ở spec 5.1, cộng requirement_id_pattern, environment.disposable, load.max_total_minutes
type Profile struct{ /* ... */ }
type Criterion struct {
	ID, Group, Title, Description, PassWhen string
	Stage    string   // "baseline" | "change"
	Area     Area
	DocTypes []string
	Required bool
}
type DocumentType struct {
	ID, Name string
	Match    []string // regexp trên tên tệp và tiêu đề đầu
	Required bool
	Sections []string
	LinksTo  []string
	When, SkipWhen []string          // điều kiện theo scope, ví dụ "deployment=on_premise", "security_level>=3"
	UpdateWhen     map[string]string // khóa "major"|"minor"|"patch"; thiếu khóa nghĩa là không cần cập nhật
}
type Thresholds struct {
	PassScore     int
	PageStatistic string // "median" | "mean"
	Page          map[string]PageLimit
	PageOKPct     float64
	Load          map[string]LoadLimit // khóa: tên giao dịch, "class:<lớp>" hoặc "*"; cụ thể nhất thắng
	LoadLevelsPct []int                // mặc định 90, 100, 120
	StabilityMinHours float64
	Metrics       map[string]MetricRule // ví dụ "quality.blocker", "server.cpu_pct"
	InheritDays, InheritAnswerDays, RoundsMax int // InheritAnswerDays 0: tắt
}
type PageLimit struct{ Max float64; Required bool }
type LoadLimit struct {
	AvgMs, P90Ms, P95Ms, P99Ms, MinTPS, MaxErrorPct, MaxTimeoutPct *float64
	FirstByteP90Ms, FirstByteP95Ms, FirstByteP99Ms                 *float64
}
type MetricRule struct{ Min, Max *float64; Exclusive, Required bool } // Exclusive: so sánh chặt
type Criteria struct {
	Criteria    []Criterion
	Documents   []DocumentType
	Thresholds  Thresholds
	Items       []AuditItem          // (Task 3)
	Checklists  map[string]Checklist // (Task 3)
	Forms       []FormSpec           // (Task 3)
	Provisional bool
}

// (Task 3)
type AuditItem struct {
	ID, Name, Kind string // Kind: "document" | "execution" | "supplied"
	Area           Area
	DocTypes, Criteria []string
	Checklists     []string // "ig" hoặc "ig#<section>"
	Metrics        []string // tiền tố, ví dụ "quality."
	When, SkipWhen []string
	Required, Inherit, Confidential bool
}
type Checklist struct {
	ID    string
	Form  ChecklistForm
	Items []ChecklistItem
}
type ChecklistForm struct {
	Sheet     string
	HeaderRow int
	Columns   map[string]string // yes, no, na, pending, note, where, result, bug, "result@<subject>"
	Labels    map[string]string // chữ ghi vào cột result theo trạng thái; mặc định Đạt, Không đạt, N/A, Chưa xét
}
type ChecklistItem struct {
	ID, Section, Text, Hint string
	Auto       string            // "", "cover", …, "axe:<rule>", "dom:<phép kiểm>"
	Expect     string            // "yes" (mặc định) | "mentioned"
	WhenAnswer map[string]string // id câu khác -> "yes" | "no"
	When       []string
	Inherit    bool // được dùng lại câu trả lời cũ trong InheritAnswerDays
	PerSystem  bool // trả lời một lần cho cả hệ thống dù checklist theo subject
	Optional   bool
	Row        int
}
type FormSpec struct {
	ID, Kind, File, Output string // Kind: "checklist" | "xlsx" | "docx"
	Each       string             // "run" | "subject"
	Checklists []string
	Header     map[string]string  // ô -> trường, cho Kind "checklist"
	When       []string
	Blank      []string           // trường cố ý để trống
	Confidential bool
}

// (Task 3, tệp types.go, vì lát 2 và lát 3 cùng dùng)
type Evidence struct {
	Type     string // "code" | "document" | "run" | "absence"
	Source, Path, Commit, Quote string
	Line     int
	Document, Section string
	RunID, CaseID     string
	Scope, Queries    []string
	SearchID          string
}
type Answer struct {
	Checklist, Item, Subject string // Subject: "" | màn hình | ca sử dụng | "doc" | "real"
	Value                    string // "yes" | "no" | "na" | ""
	Status, Reason, Where    string // Status do CLI suy ra: PASS | FAIL | NOT_APPLICABLE | NOT_ASSESSED | NEED_REVIEW
	By, FindingID            string // By: "tool" | "agent" | "inherited"
	Revision                 int
	Evidence                 []Evidence
}
// Nguồn câu trả lời tự động theo tiền tố khóa auto; mỗi lát tự đăng ký trong init().
type AutoSource func(r *Run, item ChecklistItem, subject string) (Answer, bool)
func RegisterAuto(prefix string, s AutoSource)

// (Task 4)
type Section struct{ ID, Heading, Text string; Level int }
type Document struct {
	Path, SHA256, Type string
	Sections           []Section
	UnreadablePages    []int
	Unreadable         string // lý do, rỗng khi đọc được
}

// (Task 5)
type Item struct {
	Kind, Key, File string // Kind: "api" | "table" | "column" | "config" | "module" | "screen" | "pipeline"
	Line            int
	Detail          map[string]string
}
type Inventory struct {
	SHA      string
	Items    []Item
	Coverage Coverage
}
type Coverage struct{ Files, Understood int; ByLanguage map[string][2]int }

// (Task 6)
type Source struct{ Name, Path, TargetSHA, BaselineSHA string }
type State struct {
	Version     int
	RunID       string
	Seed        int64
	Sources     []Source
	Provisional bool
	Assumptions []string
	Profile     Profile
	ChangeLevel string // "" | "major" | "minor" | "patch"
	Round       int
	Inherited   map[string]InheritedItem // theo id hạng mục
	PackID      string                   // gói biểu mẫu đã ghim (Task 33)
	Stop        string // "" | "no_input" | "source_unreachable" | "single_machine_source" | "external_models_denied"
}
type InheritedItem struct{ RunID, Date, Status string }
type Run struct{ Dir string; State State; Criteria Criteria }
func OpenRun(dir string) (*Run, error)

// (Task 8)
type Finding struct {
	ID, Criterion, DocumentType, Kind, Severity, Statement, Recommendation, Status string
	Revision int // tăng khi sửa; một lần bác chỉ áp cho revision nó đã đọc
	Evidence []Evidence
}
type Check struct {
	Criterion, DocumentType, Status, Reason string
	Evidence []Evidence
}

// (Task 6, tệp results.go; Task 19 ghi, Task 10 đọc)
type Metric struct {
	Name, Subject, Source string // Source: "run:<id>" | "evidence:<tệp>"
	Value                 float64
	At                    time.Time
}

// (Task 10)
type ItemResult struct {
	ID, Status, Reason string // PASS | FAIL | NEED_REVIEW | NOT_ASSESSED | NOT_APPLICABLE | INHERITED
	Pass, Fail, NA, Open int // số câu checklist
	FindingIDs           []string
	Missing              []string // bằng chứng cần nộp
}

// (Task 6, tệp results.go, vì lát 2 và lát 3 cùng dùng)
type RunResult struct {
	ID, Kind, Status, Reason string // Kind: "web"|"page"|"load"|"import"; Status: "DONE"|"NOT_RUN"|"ABORTED"
	StartedAt, EndedAt       time.Time
	WaitedSeconds            int
	ToolVersions             map[string]string
	Cases                    []CaseResult
	Pages                    []PageResult
	Transactions             []TransactionResult
	ClientCPUPct             float64
	Conditions               map[string]string // url, vai, trình duyệt, cache, mức tải
}
type CaseResult struct {
	ID, Status, Reason string // PASS | FAIL | FLAKY | BLOCKED | NOT_RUN
	Attempts           int
	Files              []string
}
type PageResult struct {
	ID, Mode, Status, Reason string // PASS | FAIL | NEED_REVIEW | NOT_RUN
	Samples                  []map[string]float64
	Value, SpreadPct         map[string]float64
}
type TransactionResult struct {
	Name, Class                                  string
	LevelPct                                     int // 90, 100, 120; 0 khi không theo mức
	TimeoutPct                                   float64
	FirstByteP90Ms, FirstByteP95Ms, FirstByteP99Ms float64
	Samples                                      int
	AvgMs, P90Ms, P95Ms, P99Ms, TPS, ErrorPct    float64
	Status, Reason                               string // như PageResult
	Previous                                     *TransactionResult
}
```

```go
// (Task 31)
type Original struct {
	File, SHA256, Role string // Role: "form" | "checklist" | "document_template" | "rules" | "other"
	SupersededBy       string // tệp đời mới hơn của cùng biểu mẫu
	Unreadable         string
}
type Slot struct {
	ID, Kind, Label, Context string // Kind: "question"|"column"|"label"|"cell"|"placeholder"|"formula"|"signature"; ID là băm của chữ ký
	Place     string            // vị trí trong đúng bản tệp này, chỉ dùng khi điền
	Prefilled bool
	Options   []string
}
type Binding struct {
	Slot, Use, Target string // Use: "field"|"answer"|"repeat"|"text"|"human"|"keep"; Target theo Vocabulary
	By, State         string // By: "tool"|"agent"|"moved"|"override"; State: "ok"|"reworded"|"rejected"
}
type Pack struct {
	ID, Name, Dir, Previous string
	Originals []Original
	Slots     map[string][]Slot    // theo SHA256
	Bindings  map[string][]Binding // theo SHA256
}
```

Tên trường JSON là snake_case của tên Go.

Thư mục chạy (`--dir`, mặc định `.audit`): `state.json`, `docs/*.json`, `inventory-target.json`, `inventory-baseline.json`, `diff.json`, `trace.json`, `searches.jsonl`, `findings-<phần>.jsonl`, `checks-<phần>.jsonl`, `answers-<phần>.jsonl`, `metrics.jsonl`, `screens/`, `gate-<area>.jsonl`, `plans/`, `runs/<id>/result.json`, `pack/`, `score.json`. `<phần>` là area, cộng `-N` khi chia phần, ví dụ `code-2`; task `final_<area>` ghi vào phần `final-<area>`.
