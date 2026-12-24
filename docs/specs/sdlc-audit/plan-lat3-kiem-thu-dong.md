# Lát 3: test web, giao diện, đo trang, bắn tải, bằng chứng nộp

Đọc [plan.md](plan.md) trước. Cần lát 1. Tệp lệnh của lát này: `server/cmd/delegora/cmd_audit_runs_fork.go`, riêng Task 19 dùng `cmd_audit_evidence_fork.go`.

Trước khi viết mã gọi công cụ, tra tài liệu đúng phiên bản ghim của Playwright, Lighthouse và JMeter.

### Task 13: Công cụ, lượt chạy nền, khóa môi trường

**Files:**
- Create: `server/internal/sdlcaudit/tools.go`, `tools/package.json`, `tools/package-lock.json` (nhúng), `runner.go`, `runner_unix.go`, `runner_windows.go`, `envlock.go`, `hostload.go`, `server/cmd/delegora/cmd_audit_runs_fork.go`
- Test: `server/internal/sdlcaudit/tools_test.go`, `runner_test.go`, `envlock_test.go`

**Interfaces:**
- Consumes: `Run`, `RunResult` và các kiểu kết quả (Task 6)
- Produces:
  - `func Doctor(ctx context.Context, o DoctorOptions) DoctorReport`; `DoctorOptions{ Install bool; From string; Home string }`; `DoctorReport{ Tools []ToolStatus; Warnings []string }`
  - `func StartRun(r *Run, spec RunSpec) (id string, err error)`; `RunSpec{ Kind string; PlanSHA256 string; Host string; Command []string; Env []string; MaxDuration time.Duration }`
  - `func WaitRun(r *Run, id string, max time.Duration) (RunResult, error)`, `func RunStatus(r *Run, id string) (RunResult, error)`
  - `func LockEnvironment(ctx context.Context, home, host string) (release func(), waited time.Duration, err error)`
  - `func HostCPU(ctx context.Context, window time.Duration) (float64, error)`
  - Lệnh `audit doctor`, `audit run status|wait|cancel|exclude`; `run exclude <id> --file <f> --reason <r>` ghi `excluded.json` để ảnh có dữ liệu cá nhân không vào gói

Quy tắc: cài vào `~/.delegora/audit-tools/<phiên bản>/`. Node dùng `npm ci` với lockfile nhúng; JMeter tải từ `https://archive.apache.org/dist/jmeter/binaries/apache-jmeter-5.6.3.tgz`, kiểm sha512 rồi mới giải nén. Tiến trình giám sát chạy nền, giữ khóa môi trường, ghi `result.json`. Agent gọi `run wait --max 9m` lặp lại. Lượt đã `DONE` với cùng `PlanSHA256` được dùng lại.

Giám sát tự kết thúc công cụ khi: hết `MaxDuration`; `run cancel`; hoặc không còn ai theo dõi. `run wait` ghi nhịp mỗi 5 giây khi còn sống; mất nhịp 3 phút với `load`, 15 phút với loại khác là bị bỏ rơi, vì task bị hủy sẽ giết `run wait`. Trạng thái khi đó là `ABORTED`.

- [ ] **Step 1: Viết test** (công cụ giả là script do test tạo)

```go
func TestDoctorRefusesAWrongChecksum(t *testing.T)
func TestDoctorFromDirectoryNeedsNoNetwork(t *testing.T)
func TestDoctorNamesMissingJava(t *testing.T)
func TestDoctorWarnsWhenTheRuntimeAllowsFewerThanEight(t *testing.T) // limit read from the API; no login -> no warning
func TestRunSurvivesTheCallingProcess(t *testing.T)
func TestRunWithSamePlanIsReused(t *testing.T)
func TestAbandonedRunIsKilledAndAborted(t *testing.T)       // idle limit injected as 1s; child processes are gone too
func TestDeadSupervisorReadsAsAborted(t *testing.T)         // kill -9 supervisor, RunStatus -> ABORTED "supervisor died"
func TestEnvironmentLockSerializesTwoRuns(t *testing.T)     // A13: intervals [start,end] never overlap
func TestEnvironmentLockIsFreedWhenTheHolderDies(t *testing.T)
func TestDifferentHostsDoNotWait(t *testing.T)
```

- [ ] **Step 2: Chạy `go test ./internal/sdlcaudit -run 'Doctor|Run|Environment|Hosts|Supervisor'`.** Expected: FAIL.
- [ ] **Step 3: Viết mã.** Tiến trình giám sát là chính `delegora audit run supervise` (lệnh ẩn), tách nhóm tiến trình riêng; dùng lại `internal/daemon/processtree` nếu API của nó dùng được ngoài daemon, không thì gửi tín hiệu theo nhóm. JMeter còn nhận giới hạn thời lượng trong JMX, nên tự dừng kể cả khi giám sát bị `kill -9`. Khóa là `flock` trên `~/.delegora/audit-locks/<sha256(host:port)>.lock`.
- [ ] **Step 4: Chạy lại test.** Expected: PASS.
- [ ] **Step 5: Commit** `feat(audit): install test tools and supervise long runs`

### Task 14: Test web

**Files:**
- Create: `server/internal/sdlcaudit/webcases.go`, `webrun.go`, `tools/audit-web.config.mjs`, `tools/audit-web-fixture.mjs`
- Modify: `cmd_audit_runs_fork.go` (`audit web check|run`)
- Test: `server/internal/sdlcaudit/webcases_test.go`, `webrun_test.go`

**Interfaces:**
- Produces: `type WebCase struct { ID, AutoID, Requirement, Title, NotAutomatable string; Main bool; Preconditions, Data, Steps, Expected, Functions []string; Mutates, Destructive bool }`; `func CheckWebCases([]WebCase, Trace) []string`; `type MainFunctions struct { Approved bool; Functions []MainFunction }`; `MainFunction{ Name string; Requirements []string; NotAutomatable string }`; `func Automation(f MainFunctions, cases []WebCase, results []CaseResult) AutomationReport`; `AutomationReport{ FlowCoverage, CaseCoverage, FlowPass, CasePass Ratio; Provisional bool; Unexplained []string }`; `Ratio{ Num, Den int; Pct *float64 }` (`nil` khi mẫu số 0), có trong kết quả của `web check --functions <yaml>`; `func ParsePlaywrightJSON(raw []byte, cases []WebCase) ([]CaseResult, error)`
- Script của agent import `{ test, expect } from "audit-web"`; tiêu đề test bắt đầu bằng id ca, ví dụ `TC-03: ...`. Fixture `audit-web` cung cấp trang đã đăng nhập, chặn host lạ và ném lỗi có tiền tố `AUDIT_BLOCKED:` khi không tìm thấy phần tử hoặc mất phiên.

`web run` ghi bốn tỷ lệ thành số đo `automation.flow_coverage_pct, automation.case_coverage_pct, automation.flow_pass_pct, automation.case_pass_pct`; tỷ lệ `nil` thì không ghi.

- [ ] **Step 1: Viết test**

```go
func TestCheckWebCasesNamesEachProblem(t *testing.T)            // no requirement, unknown requirement, no expected, duplicate steps
func TestAutomationFourRatios(t *testing.T)                     // fixture with 4 flows, 10 cases: numerators and denominators written out
func TestSkippedAndManualCasesNeverCountAsPassed(t *testing.T)
func TestNotAutomatableNeedsAReason(t *testing.T)                // no reason -> stays in the denominator and in Unexplained
func TestAutomationWithoutFunctionsIsNotAPass(t *testing.T)      // Pct nil -> NOT_ASSESSED
func TestScriptIDMustMatchTheReport(t *testing.T)
func TestAutomationNotApprovedIsProvisional(t *testing.T)
func TestPassOnRetryIsFlaky(t *testing.T)
func TestCaseWithoutAScriptIsNotRun(t *testing.T)
func TestMissingElementIsBlocked(t *testing.T)
func TestLostSessionBlocksTheRemainingCases(t *testing.T)       // reason "session expired", none is FAIL
func TestDestructiveCaseNeedsADisposableEnvironment(t *testing.T)
func TestProductionRunsOnlyReadCases(t *testing.T)
func TestMissingBaseURLIsNotRun(t *testing.T)                   // exit 0, every case NOT_RUN with the reason
func TestCredentialsNeverReachTheResultFiles(t *testing.T)      // grep result, log for the password value
```

Test thật (`-tags=audittools`): `TestWebOnTheDemoProject` cho DEF-22 và DEF-23 là `FAIL`, một yêu cầu tới host lạ bị chặn.

- [ ] **Step 2: Chạy `go test ./internal/sdlcaudit -run 'Web|Case|BaseURL|Automat|ScriptID|Flaky|Blocked|Session|Production|Credentials'`.** Expected: FAIL.
- [ ] **Step 3: Viết mã.** Ca không `Mutates` chạy 4 worker; ca `Mutates` chạy 1 worker sau đó. `retries: 1`, trace và ảnh khi hỏng. Không lưu trace của bước đăng nhập, vì trace chứa giá trị đã gõ.
- [ ] **Step 4: Chạy lại test, rồi `go test -tags=audittools ./internal/sdlcaudit -run TestWebOnTheDemoProject`.** Expected: PASS.
- [ ] **Step 5: Commit** `feat(audit): run web cases and classify their results`

### Task 15: Chụp màn hình và đo giao diện

**Files:**
- Create: `server/internal/sdlcaudit/screens.go`, `tools/audit-capture.mjs`
- Modify: `tools/package.json`, `tools/package-lock.json` (`@axe-core/playwright` 4.14.1), `cmd_audit_runs_fork.go` (`audit web capture`)
- Test: `server/internal/sdlcaudit/screens_test.go`

**Interfaces:**
- Consumes: fixture `audit-web` (Task 14), khóa môi trường (Task 13), `RegisterAuto` (Task 3) cho tiền tố `axe:`, `dom:`
- Produces: `type Screen struct { ID, Title, Path, Role string; Main bool; States []ScreenState }`; `ScreenState{ Name string; Steps []string }`; `type ScreenResult struct { ID, Status, Reason string; Shots []Shot; Title string; TabOrder, Unreachable []string; Axe []AxeHit; ConsoleErrors []string }`; `Shot{ File, State string; Width int }`; `AxeHit{ Rule, Impact, Target, Summary string }`; `func CheckScreens([]Screen, Inventory) []string`; `func ReadScreens(dir string) ([]ScreenResult, error)`
- Ghi `screens/<id>.json` và ảnh ở ba bề rộng 1440, 1024, 390 px. Phép kiểm `dom:` có sẵn: `title, tab_order, unreachable, horizontal_scroll, required_marks, error_text, new_window_links`.

- [ ] **Step 1: Viết test**

```go
func TestCheckScreensCapsAtThirtyAndListsTheRest(t *testing.T)
func TestScreenNotInTheInventoryIsNamed(t *testing.T)
func TestAxeViolationAnswersTheItemNo(t *testing.T)
func TestNoAxeViolationLeavesOtherContrastItemsOpen(t *testing.T) // only items mapped with auto: axe:<rule> are answered
func TestStateThatCannotBeReachedIsNotRun(t *testing.T)
func TestCaptureWaitsForTheEnvironmentLock(t *testing.T)
func TestLoginScreenShotHidesTypedValues(t *testing.T)
```

Test thật (`-tags=audittools`): `TestCaptureOnTheDemoProject` thấy DEF-35 (`color-contrast`) và DEF-36 (`unreachable`).

- [ ] **Step 2: Chạy `go test ./internal/sdlcaudit -run 'Screen|Axe|Capture|State'`.** Expected: FAIL.
- [ ] **Step 3: Viết mã.** Thứ tự Tab: nhấn Tab tối đa 200 lần, dừng khi lặp vòng; phần tử tương tác nhìn thấy mà không được focus là `unreachable`.
- [ ] **Step 4: Chạy cả hai loại test.** Expected: PASS.
- [ ] **Step 5: Commit** `feat(audit): capture screens for the interface review`

### Task 16: Đo tải trang

**Files:**
- Create: `server/internal/sdlcaudit/pageplan.go`, `pagestats.go`, `pagerun.go`, `tools/audit-page.mjs`
- Modify: `cmd_audit_runs_fork.go` (`audit page check|run`)
- Test: `server/internal/sdlcaudit/pageplan_test.go`, `pagestats_test.go`

**Interfaces:**
- Produces: `type PagePlan struct { Device, Network, Browser string; Pages []PageCase }`; `PageCase{ ID, Path, Mode, Role string; Key bool; Steps []string; Limits map[string]PageLimit }`; `func JudgePages(pages []PageResult, plan PagePlan, t Thresholds) PageSummary`; `PageSummary{ OKPct float64; KeyFailed []string; Status string }`; `Mode` = `cold, warm, flow`; `func Aggregate(samples []map[string]float64, statistic string, limits map[string]PageLimit) (value map[string]float64, spreadPct map[string]float64)`
- `audit-page.mjs` nhận kế hoạch JSON qua stdin, in một dòng JSON cho mỗi lần đo, lưu `<case>-<n>.json|html`.

- [ ] **Step 1: Viết test**

```go
func TestSpreadIsMaxMinusMinOverMedian(t *testing.T)        // 1000,1100,1210 -> 19.09..%, no extra run
func TestSpreadOver20AddsRunsUpToFive(t *testing.T)
func TestStillUnstableIsNeedReview(t *testing.T)
func TestZeroMedianDoesNotDivideByZero(t *testing.T)        // median 0: spread 0 when max <= limit, else 100. CLS 0,0,0.05 with limit 0.1 -> 0; 0,0,0.3 -> 100
func TestTTIAbsentIsNotApplicable(t *testing.T)
func TestINPOnlyFromFlowMode(t *testing.T)
func TestBusyHostWaitsThenMarksNeedReview(t *testing.T)     // CPU stub 90%: waits the injected limit, then NEED_REVIEW "host busy"
func TestWithoutLimitsIsNeedReview(t *testing.T)
func TestAdvisoryMetricNeverFailsAPage(t *testing.T)        // SI over a non-required limit -> PASS with a recommendation
func TestKeyPageFailureFailsTheSummary(t *testing.T)        // 95% of pages pass, one key page fails -> FAIL
```

Test thật (`-tags=audittools`): `TestPageOnTheDemoProject` cho LCP trang báo cáo trên 4000 ms và giữ được phiên đăng nhập ở cả ba chế độ.

- [ ] **Step 2: Chạy `go test ./internal/sdlcaudit -run 'Spread|Unstable|Median|TTI|INP|Busy|Limits|Advisory|KeyPage'`.** Expected: FAIL.
- [ ] **Step 3: Viết mã.** Đăng nhập bằng puppeteer-core rồi đưa trang vào `startFlow` của Lighthouse. `cold`: xóa cache trình duyệt, giữ cookie, `disableStorageReset: true`. `warm`: tải trang một lần không tính rồi đo. `flow`: `startTimespan`/`endTimespan` quanh `Steps`. Chờ CPU máy dưới 50%, tối đa 10 phút.
- [ ] **Step 4: Chạy cả hai loại test.** Expected: PASS. Ghi vào `e2e/sdlc-audit/README.md` việc Lighthouse 13.9.1 có trả TTI hay không.
- [ ] **Step 5: Commit** `feat(audit): measure page speed with Lighthouse`

### Task 17: Kịch bản tải, JMX, kết quả

**Files:**
- Create: `server/internal/sdlcaudit/loadplan.go`, `jmx_build.go`, `jmx_check.go`, `jtl.go`, `results_import.go`
- Modify: `cmd_audit_runs_fork.go` (`audit load build|check`, `audit results import`)
- Test: `server/internal/sdlcaudit/jmx_test.go`, `jtl_test.go`, `results_import_test.go`

**Interfaces:**
- Produces: `type LoadPlan struct { Tests []LoadTest; Transactions []Transaction; DataFile string }`; `LoadTest{ Kind string; Users, RampUpSec, HoldSec, LevelPct, ThinkTimeMs int }`; `Kind` = `smoke, baseline, step, load, peak, stress, spike, stability`; `func ExpandLevels(p LoadPlan, t Thresholds, s LoadSituation) []LoadTest`; `LoadSituation{ Known, Upgrade bool; TargetUsers int; PreviousUsers int }`; `Transaction{ Name, Class, Method, Path string; Weight int; Headers map[string]string; Body string; Extract []Extract; Assert Assertion }`; `Extract{ Var, JSONPath string }`; `Assertion{ Status int; Contains string }`
  - `func BuildJMX(p LoadPlan, t LoadTest, base *url.URL) ([]byte, error)`, `func CheckJMX(raw []byte, allowed []string) []JMXProblem`; `JMXProblem{ Code, Element, Message string }`
  - `func ReadJTL(r io.Reader) ([]TransactionResult, error)`
  - `func ImportResults(r *Run, path string) (RunResult, error)` nhận JUnit XML, Playwright JSON, JTL, Lighthouse JSON theo nội dung tệp
  - `func JudgeLoad(cur, prev []TransactionResult, t Thresholds) []TransactionResult`
- Mã lỗi `CheckJMX`: `hardcoded_data, hardcoded_credential, no_assertion, missing_correlation, heavy_listener, bad_ramp_up, no_think_time, not_parameterised, host_not_allowed, no_duration_limit`. Mỗi mã là khóa `auto: jmx:<mã>`, đăng ký bằng `RegisterAuto`, cho checklist rà soát script. `not_parameterised` khi số người dùng, thời lượng hoặc host không đọc từ thuộc tính dòng lệnh.

- [ ] **Step 1: Viết test**

```go
func TestBuildJMXIsDeterministic(t *testing.T)
func TestBuildJMXEscapesXML(t *testing.T)                    // body with <, & and "
func TestBuiltJMXPassesItsOwnCheck(t *testing.T)
func TestBuildJMXAlwaysSetsADurationLimit(t *testing.T)
func TestCheckJMXFindsEachProblem(t *testing.T)              // one JMX per code
func TestCheckJMXFindsHostsInVariables(t *testing.T)         // ${HOST} defined as another host -> host_not_allowed
func TestReadJTLPercentiles(t *testing.T)                    // 1..100 ms -> P90 90, P95 95, P99 99 (nearest rank)
func TestReadJTLStreamsLargeFiles(t *testing.T)              // 1e6 rows, no full read into memory
func TestReadJTLEmptyFileIsNotAPass(t *testing.T)
func TestJudgeWithoutThresholdIsNeedReview(t *testing.T)
func TestExpandLevelsTable(t *testing.T)                     // target 100 -> 90,100,120 users; upgrade -> same users as before; unknown -> step until failure
func TestUpgradeMayNotBeSlower(t *testing.T)                 // within limits but 11% slower than before (tolerance 10%) -> FAIL
func TestJudgeUsesTheClassLimit(t *testing.T)
func TestFirstByteComesFromTheLatencyColumn(t *testing.T)
func TestTimeoutsAreCountedApartFromErrors(t *testing.T)     // responseMessage/exception of a timeout
func TestImportJUnitCountsFailuresAndErrorsApart(t *testing.T)
func TestImportRecognisesEachFormatByContent(t *testing.T)    // four formats; anything else -> error naming the file
```

- [ ] **Step 2: Chạy `go test ./internal/sdlcaudit -run 'JMX|JTL|Judge|Import|Levels|Upgrade|FirstByte|Timeouts'`.** Expected: FAIL.
- [ ] **Step 3: Viết mã.** Phân vị theo nearest-rank. Sai số cho phép khi so với phiên bản trước là 10%. Thời gian tới byte đầu lấy từ cột `Latency` của JTL; với phản hồi dạng luồng, đây là byte đầu tiên chứ chưa chắc là từ đầu tiên, và báo cáo ghi rõ như vậy.
- [ ] **Step 4: Chạy lại test.** Expected: PASS.
- [ ] **Step 5: Commit** `feat(audit): build, check and judge load tests`

### Task 18: Cho phép và chạy tải

**Files:**
- Create: `server/internal/sdlcaudit/loadauth.go`, `loadrun.go`
- Modify: `cmd_audit_runs_fork.go` (`audit load run`)
- Test: `server/internal/sdlcaudit/loadauth_test.go`, `server/cmd/delegora/cmd_audit_load_fork_test.go`

**Interfaces:**
- Produces: `type LoadGrant struct { Hosts []string; MaxUsers, MaxMinutes int; Window string; Location *time.Location; Expires time.Time; CommentID, AuthorID string }`; `func ParseGrant(text string) (LoadGrant, error)`; `func (g LoadGrant) Allows(host string, t LoadTest, now time.Time) error`; `func FindGrant(comments []GrantComment) (LoadGrant, error)`; `GrantComment{ ID, AuthorType, AuthorID, Content string; SourceTaskID, DeletedAt *string }`

- [ ] **Step 1: Viết test (A7)**

```go
func TestGrantTable(t *testing.T) // allowed; wrong host; host suffix trick "test.shop.example.com.evil.io"; too many users; too long; expired; outside window; window over midnight 22:00-02:00
func TestGrantIgnoresAgentComments(t *testing.T)        // author_type "agent", and author_type "member" with source_task_id set
func TestGrantIgnoresDeletedComments(t *testing.T)
func TestNewestGrantWins(t *testing.T)                  // a later "AUDIT LOAD AUTHORIZATION\nrevoked" revokes
func TestGrantNeedsEveryField(t *testing.T)
func TestLoadRunWithoutGrantRunsSmokeOnly(t *testing.T) // fake jmeter: 1 user, 1 loop; result NOT_RUN "no authorization" for the rest; prints the comment template
func TestLoadRunOnProductionRunsNothing(t *testing.T)
func TestLoadRunReadsTheGrantFromTheAPI(t *testing.T)   // a local file with a grant is ignored
func TestLoadRunStopsWhenTheWindowEnds(t *testing.T)    // MaxDuration is cut to the end of the window
func TestLoadRunStopsAtHalfErrors(t *testing.T)         // >50% errors for 60 s (injected 1 s)
func TestStabilityBeyondTheCapIsNotRun(t *testing.T)    // 8 h asked, cap 300 min -> NOT_RUN with the script path and the command to run it
func TestStepStopsAtTheFirstFailingLevel(t *testing.T)  // reports the last level that passed
func TestSaturatedClientIsNeedReview(t *testing.T)      // CPU stub 85%
```

- [ ] **Step 2: Chạy `go test ./internal/sdlcaudit ./cmd/delegora -run 'Grant|LoadRun|Stability|Step|Saturated'`.** Expected: FAIL.
- [ ] **Step 3: Viết mã.** Đọc `GET /api/issues/{id}/comments` của `load.authorization_issue` và của request. So host bằng đúng `host:port`, không so hậu tố. Tổng thời gian một đợt mặc định 120 phút, trần 300 phút dù cho phép ghi cao hơn.
- [ ] **Step 4: Chạy lại test; test thật `-tags=audittools -run TestLoadOnTheDemoProject` bắn 5 người dùng trong 20 giây vào ứng dụng mẫu trên `127.0.0.1`.** Expected: PASS; DEF-25 vượt ngưỡng.
- [ ] **Step 5: Commit** `feat(audit): run load tests only under a member's grant`

### Task 19: Bằng chứng do dự án cung cấp

**Files:**
- Create: `server/internal/sdlcaudit/evidence_import.go`, `evidence_sonar.go`, `evidence_sarif.go`, `evidence_series.go`, `server/cmd/delegora/cmd_audit_evidence_fork.go` (`audit evidence import|status`)
- Test: `server/internal/sdlcaudit/evidence_import_test.go`, `testdata/evidence/`

**Interfaces:**
- Consumes: `Run`, `Metric`, `Thresholds.InheritDays`, `State`
- Produces:
  - `func (r *Run) ImportEvidence(dir string) (EvidenceReport, error)`; `EvidenceReport{ Accepted []EvidenceFile; Refused []RefusedEvidence; Mismatches []Mismatch; Metrics int }`; `Mismatch{ File, Metric, Declared, Reason string }`; `RefusedEvidence{ File, Reason string }`; lý do: `other_system, other_major_version, too_old, unreadable, unknown_format`
  - `type EvidenceFile struct { File, SHA256, Kind, System, Version, Date, By string; Items []string }`
  - `func ReadSeries(r io.Reader) ([]Metric, error)`; `func Summarise(m []Metric, from, to time.Time) []Metric` cho đỉnh và trung bình trong khung giờ

`evidence.yaml`:

```yaml
version: 1
files:
  - { file: pentest-v1.5.pdf, kind: pentest, system: shop-main, version: 1.5.0, date: 2026-11-20, by: Security team,
      metrics: { pentest.open: 0 }, quotes: { pentest.open: "Tổng số lỗ hổng còn mở: 0" } }
  - { file: sonar.json, kind: code_quality, version: 1.5.0, date: 2026-12-01 }
  - { file: servers.csv, kind: series }
```

Ánh xạ JSON SonarQube (`component.measures[]`): `blocker_violations, critical_violations, code_smells, security_rating, sqale_index, alert_status` thành `quality.blocker, quality.critical, quality.code_smells, quality.security_rating, quality.debt_days` (phút chia 480), `quality.gate_passed` (`OK` là 1). SARIF: `security-severity` ≥ 9 là `security_scan.critical`, ≥ 7 là `high`; không có thì theo `level`; kết quả bị `suppressions` mà không có `justification` vẫn tính.

- [ ] **Step 1: Viết test**

```go
func TestEvidenceRefusalTable(t *testing.T)               // each reason; no metric is written
func TestEvidenceDefaultsToTheRunSystemAndIsAnAssumption(t *testing.T) // system missing in evidence.yaml
func TestDeclaredMetricMustBeQuotedFromTheFile(t *testing.T)  // quote not in the PDF text -> Mismatches, metric dropped
func TestSonarMeasuresAreMapped(t *testing.T)             // 480 min -> 1 day; rating "2.0" -> 2; alert_status ERROR -> 0
func TestSarifCountsUnjustifiedSuppressions(t *testing.T)
func TestSeriesPeakInsideTheRunWindow(t *testing.T)       // a peak outside the window is ignored; no overlap -> no metric
func TestSeriesRowWithABadValueIsReported(t *testing.T)
func TestTwoFilesForOneMetricTakeTheNewest(t *testing.T)
func TestEvidenceOfTheDemoProject(t *testing.T)           // DEF-37 visible as quality.blocker 1; DEF-38 refused as other_major_version
```

- [ ] **Step 2: Chạy `go test ./internal/sdlcaudit -run 'Evidence|Declared|Sonar|Sarif|Series|TwoFiles'`.** Expected: FAIL.
- [ ] **Step 3: Tra tài liệu API số đo SonarQube và lược đồ SARIF 2.1.0, rồi viết mã.**
- [ ] **Step 4: Chạy lại test.** Expected: PASS.
- [ ] **Step 5: Commit** `feat(audit): accept evidence supplied by the project`
