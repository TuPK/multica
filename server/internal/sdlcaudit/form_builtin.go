package sdlcaudit

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"fmt"
	"slices"
	"strings"
)

// The forms used when the organisation has none, or when its own form cannot be filled.
// They are ordinary forms with marks, built here so that they can be reviewed as code.

type column struct {
	title string
	width int // share of the table's width; for a workbook, characters
	mark  string
}

// builtinForm returns the default form with this id, or a list of the items when there is
// no such form.
func builtinForm(f FormSpec) ([]byte, error) {
	if f.Kind == "docx" {
		w := builtinDocs[f.ID]
		if w == nil {
			w = func(w *word) {
				w.cover(f.Name)
				w.table("items", itemColumns)
			}
		}
		var d word
		w(&d)
		return d.bytes()
	}
	b := newBook()
	defer b.f.Close()
	sheets := builtinSheets[f.ID]
	if sheets == nil {
		sheets = []formSheet{{f.Name, "items", itemColumns, ""}}
	}
	for _, s := range sheets {
		b.sheet(s.name)
		b.title(s.name, "{{run.title}}")
		if s.note != "" {
			b.put(0, "sub", s.note)
			b.line++
		}
		var titles []string
		var widths []float64
		var marks []any
		for i, c := range s.columns {
			titles, widths = append(titles, c.title), append(widths, float64(c.width))
			mark := c.mark
			if i == 0 && s.list != "" {
				mark = "{{#" + s.list + "}}" + mark
			}
			marks = append(marks, mark)
		}
		b.header(titles, widths)
		b.row(marks...)
	}
	return b.bytes()
}

var itemColumns = []column{{"Hạng mục", 26, "{{.name}}"}, {"Kết quả", 12, "{{.result}}"}, {"Đạt", 7, "{{.pass}}"}, {"Không đạt", 8, "{{.fail}}"}, {"N/A", 7, "{{.na}}"}, {"Chưa xét", 8, "{{.open}}"}, {"Căn cứ", 50, "{{.note}}"}, {"Nhận xét", 40, "{{.remark}}"}}

type formSheet struct {
	name, list string
	columns    []column
	note       string
}

var caseColumns = []column{{"Mã ca", 12, "{{.id}}"}, {"Mã script", 14, "{{.auto_id}}"}, {"Chức năng", 24, "{{.function}}"}, {"Yêu cầu", 12, "{{.requirement}}"}, {"Tên ca", 40, "{{.title}}"}, {"Các bước", 50, "{{.steps}}"}, {"Kết quả mong đợi", 40, "{{.expected}}"}, {"Kết quả", 14, "{{.result}}"}, {"Lý do", 40, "{{.note}}"}}

var builtinSheets = map[string][]formSheet{
	"functional": {
		{"Kết quả theo chức năng", "functions", []column{{"Chức năng", 40, "{{.name}}"}, {"Yêu cầu", 24, "{{.requirements}}"}, {"Đạt", 9, "{{.pass}}"}, {"Không đạt", 11, "{{.fail}}"}, {"N/A", 9, "{{.na}}"}, {"Chưa chạy", 11, "{{.untested}}"}, {"Tổng", 9, "{{.total}}"}, {"% đã chạy", 11, "{{.tested_pct}}"}, {"% đạt", 9, "{{.passed_pct}}"}, {"Kết quả", 14, "{{.result}}"}},
			"Tổng {{totals.total}} ca: {{totals.pass}} đạt, {{totals.fail}} không đạt, {{totals.na}} N/A, {{totals.untested}} chưa chạy. Đã chạy {{totals.tested_pct}}%, đạt {{totals.passed_pct}}%."},
		{"Danh sách ca", "cases", caseColumns, ""},
		{"Tồn tại lần trước", "prior_issues", []column{{"Mã", 14, "{{.id}}"}, {"Nội dung", 60, "{{.title}}"}, {"Ca chứng minh", 24, "{{.case}}"}, {"Kết quả", 16, "{{.result}}"}, {"Ghi chú", 44, "{{.note}}"}}, ""},
	},
	"automation": {
		{"Tự động hóa", "", []column{{"Tỷ lệ", 60, "Luồng chính đã có script / luồng chính tự động hóa được\nCa của luồng chính đã có script / ca tự động hóa được\nLuồng đạt / luồng đã có script\nCa đạt / ca đã có script"},
			{"Tử số / mẫu số", 20, "{{automation.flow_coverage_num}} / {{automation.flow_coverage_den}}\n{{automation.case_coverage_num}} / {{automation.case_coverage_den}}\n{{automation.flow_pass_num}} / {{automation.flow_pass_den}}\n{{automation.case_pass_num}} / {{automation.case_pass_den}}"},
			{"%", 12, "{{automation.flow_coverage_pct}}\n{{automation.case_coverage_pct}}\n{{automation.flow_pass_pct}}\n{{automation.case_pass_pct}}"}},
			"Danh sách chức năng chính chưa được duyệt (tỷ lệ tạm tính): {{automation.provisional}}. Ca chưa có script và chưa có lý do: {{automation.unexplained}}"},
		{"Ca theo script", "cases", caseColumns, ""},
	},
	"pages": {
		{"Tải trang", "pages", []column{{"Trang", 24, "{{.id}}"}, {"Chế độ", 14, "{{.mode}}"}, {"Số lần đo", 10, "{{.samples}}"}, {"FCP (ms)", 10, "{{.fcp}}"}, {"LCP (ms)", 10, "{{.lcp}}"}, {"Ngưỡng LCP", 11, "{{.lcp_limit}}"}, {"SI (ms)", 10, "{{.si}}"}, {"TTFB (ms)", 10, "{{.ttfb}}"}, {"CLS", 9, "{{.cls}}"}, {"Ngưỡng CLS", 11, "{{.cls_limit}}"}, {"INP (ms)", 10, "{{.inp}}"}, {"Ngưỡng INP", 11, "{{.inp_limit}}"}, {"TTI (ms)", 10, "{{.tti}}"}, {"Kết quả", 14, "{{.result}}"}, {"Ghi chú", 44, "{{.note}}"}}, "Máy đo: {{environment.test_client}}"},
	},
	"monitoring": {
		{"Máy chủ", "servers", []column{{"Máy chủ", 24, "{{.host}}"}, {"CPU trung bình (%)", 14, "{{.cpu_avg}}"}, {"CPU cao nhất (%)", 14, "{{.cpu_max}}"}, {"RAM cao nhất (%)", 14, "{{.ram_max}}"}, {"Đĩa cao nhất (%)", 14, "{{.disk_max}}"}, {"Mạng cao nhất (%)", 14, "{{.network_max}}"}, {"Kết quả", 14, "{{.result}}"}, {"Ghi chú", 44, "{{.note}}"}}, ""},
		{"Số đo", "metrics", metricColumns, ""},
	},
	"evidence": {
		{"Số đo dự án nộp", "metrics", metricColumns, ""},
		{"Tệp đã nhận", "evidence", []column{{"Tệp", 40, "{{.file}}"}, {"Loại", 18, "{{.kind}}"}, {"Hệ thống", 20, "{{.system}}"}, {"Phiên bản", 14, "{{.version}}"}, {"Ngày", 14, "{{.date}}"}, {"Người thực hiện", 24, "{{.by}}"}}, ""},
		{"Tệp bị từ chối", "refused", []column{{"Tệp", 40, "{{.file}}"}, {"Lý do", 50, "{{.reason}}"}}, ""},
	},
	"code": {
		{"Đối chiếu mã nguồn", "criteria", []column{{"Mã", 10, "{{.id}}"}, {"Tiêu chí", 34, "{{.title}}"}, {"Đạt khi", 44, "{{.pass_when}}"}, {"Kết quả", 13, "{{.result}}"}, {"Điểm (0-4)", 10, "{{.score}}"}, {"Cách kiểm", 18, "{{.method}}"}, {"Lý do", 40, "{{.note}}"}, {"Phát hiện", 28, "{{.findings}}"}, {"Xác nhận của người kiểm định", 26, "{{blank confirmation}}"}}, ""},
	},
	"findings": {
		{"Phát hiện", "findings", []column{{"Mã", 20, "{{.id}}"}, {"Mức độ", 13, "{{.severity}}"}, {"Loại", 14, "{{.kind}}"}, {"Tài liệu", 12, "{{.document}}"}, {"Tiêu chí", 30, "{{.title}}"}, {"Nội dung", 56, "{{.statement}}"}, {"Vị trí", 36, "{{.where}}"}, {"Trích dẫn", 44, "{{.quote}}"}, {"Vị trí khác", 30, "{{.other_places}}"}, {"Kiến nghị", 48, "{{.recommendation}}"}, {"Tình trạng", 16, "{{.status}}"}, {"So với đợt trước", 16, "{{.change}}"}, {"Xác nhận của dự án", 24, "{{blank confirmation}}"}}, ""},
		{"Đợt trước", "fixed", []column{{"Mã", 20, "{{.id}}"}, {"Mức độ", 13, "{{.severity}}"}, {"Nội dung", 70, "{{.statement}}"}, {"Hiện trạng", 20, "{{.state}}"}}, ""},
	},
	"item": {
		{"Kết quả", "items", itemColumns, ""},
		{"Tiêu chí", "criteria", []column{{"Mã", 10, "{{.id}}"}, {"Tiêu chí", 34, "{{.title}}"}, {"Đạt khi", 44, "{{.pass_when}}"}, {"Kết quả", 13, "{{.result}}"}, {"Lý do", 40, "{{.note}}"}, {"Phát hiện", 28, "{{.findings}}"}}, ""},
		{"Số đo", "metrics", metricColumns, ""},
	},
	"weaknesses": {
		{"Lỗ hổng", "restricted.weaknesses", []column{{"Tên", 40, "{{.name}}"}, {"Mức độ", 14, "{{.severity}}"}, {"Tình trạng", 20, "{{.state}}"}, {"Chi tiết", 80, "{{.detail}}"}, {"Nguồn", 30, "{{.source}}"}}, ""},
		{"Phát hiện", "restricted.findings", []column{{"Mã", 20, "{{.id}}"}, {"Mức độ", 13, "{{.severity}}"}, {"Nội dung", 60, "{{.statement}}"}, {"Vị trí", 40, "{{.where}}"}, {"Trích dẫn", 50, "{{.quote}}"}, {"Kiến nghị", 50, "{{.recommendation}}"}}, ""},
		{"Hạng mục", "restricted.items", itemColumns, ""},
	},
}

var metricColumns = []column{{"Số đo", 34, "{{.name}}"}, {"Đối tượng", 24, "{{.subject}}"}, {"Giá trị", 12, "{{.value}}"}, {"Ngưỡng", 16, "{{.limit}}"}, {"Kết quả", 14, "{{.result}}"}, {"Ghi chú", 44, "{{.note}}"}, {"Nguồn", 30, "{{.source}}"}}

var loadColumns = []column{{"Giao dịch", 20, "{{.name}}"}, {"Mức tải (%)", 8, "{{.level}}"}, {"Người dùng", 8, "{{.users}}"}, {"TPS", 8, "{{.tps}}"}, {"TB (ms)", 8, "{{.avg}}"}, {"P90 (ms)", 8, "{{.p90}}"}, {"P95 (ms)", 8, "{{.p95}}"}, {"P99 (ms)", 8, "{{.p99}}"}, {"Lỗi (%)", 7, "{{.error_pct}}"}, {"P95 bản trước", 8, "{{.previous_p95}}"}, {"Ngưỡng", 14, "{{.limit}}"}, {"Kết quả", 10, "{{.result}}"}, {"Ghi chú", 24, "{{.note}}"}}

var builtinDocs = map[string]func(*word){
	"minutes": func(w *word) {
		w.cover("BIÊN BẢN KIỂM ĐỊNH SẢN PHẨM")
		w.heading("1. Thông tin chung")
		w.pairs([][2]string{{"Sản phẩm", "{{product.name}}"}, {"Mã sản phẩm", "{{product.code}}"}, {"Hệ thống", "{{product.system}}"}, {"Phiên bản kiểm định", "{{product.version}}"}, {"Phiên bản trước", "{{product.baseline}}"}, {"Mức thay đổi", "{{run.change_level}}"}, {"Đợt kiểm định", "{{run.id}}, lần {{run.round}}"}, {"Ngày lập", "{{run.date}}"}})
		w.heading("2. Môi trường kiểm định")
		w.pairs([][2]string{{"Địa chỉ", "{{environment.url}}"}, {"Loại môi trường", "{{product.site}}"}, {"Mạng", "{{environment.network}}"}, {"Công cụ đo", "{{environment.test_client}}"}, {"Thời gian chạy", "{{run.started}} đến {{run.ended}}"}})
		w.table("environment.servers", []column{{"Máy chủ", 24, "{{.name}}"}, {"Số lượng", 10, "{{.count}}"}, {"CPU", 16, "{{.cpu}}"}, {"RAM", 16, "{{.ram}}"}, {"Phần mềm", 34, "{{.software}}"}})
		w.heading("3. Phân công")
		w.table("", []column{{"Họ và tên", 34, "{{blank members}}"}, {"Đơn vị", 33, "{{blank members}}"}, {"Vai trò", 33, "{{blank members}}"}})
		w.heading("4. Kết quả từng hạng mục")
		w.table("items", []column{{"Hạng mục", 26, "{{.name}}"}, {"Kết quả", 12, "{{.result}}"}, {"Căn cứ", 37, "{{.note}}"}, {"Nhận xét", 25, "{{.remark}}"}})
		w.text("Hạng mục không áp dụng cho đợt này:")
		w.table("excluded", []column{{"Hạng mục", 40, "{{.name}}"}, {"Lý do", 60, "{{.note}}"}})
		w.heading("5. Hồ sơ")
		w.table("documents", []column{{"Tài liệu", 28, "{{.name}}"}, {"Phiên bản", 12, "{{.version}}"}, {"Ngày", 13, "{{.date}}"}, {"Người phê duyệt", 17, "{{.approver}}"}, {"Tình trạng", 12, "{{.state_text}}"}, {"Ghi chú", 18, "{{.note}}"}})
		w.heading("6. Chức năng")
		w.text("Tổng {{totals.total}} ca: {{totals.pass}} đạt, {{totals.fail}} không đạt, {{totals.na}} N/A, {{totals.untested}} chưa chạy. Tỷ lệ đã chạy: {{totals.tested_pct}}%. Tỷ lệ đạt: {{totals.passed_pct}}%.")
		w.table("functions", []column{{"Chức năng", 40, "{{.name}}"}, {"Đạt", 10, "{{.pass}}"}, {"Không đạt", 12, "{{.fail}}"}, {"N/A", 8, "{{.na}}"}, {"Chưa chạy", 12, "{{.untested}}"}, {"Kết quả", 18, "{{.result}}"}})
		w.heading("7. An toàn thông tin")
		w.table("weaknesses", []column{{"Lỗ hổng", 50, "{{.name}}"}, {"Mức độ", 20, "{{.severity}}"}, {"Tình trạng", 30, "{{.state}}"}})
		w.heading("8. Hiệu năng")
		w.table("load", loadColumns)
		w.table("pages", []column{{"Trang", 26, "{{.id}}"}, {"Chế độ", 16, "{{.mode}}"}, {"LCP (ms)", 13, "{{.lcp}}"}, {"INP (ms)", 13, "{{.inp}}"}, {"CLS", 12, "{{.cls}}"}, {"Kết quả", 20, "{{.result}}"}})
		w.heading("9. Sao lưu và phục hồi")
		w.pairs([][2]string{{"Kết quả", "{{backup.result}}"}, {"Người thực hiện", "{{backup.by}}"}, {"Ngày", "{{backup.date}}"}, {"Bằng chứng", "{{backup.method}}"}})
		w.heading("10. Tồn tại lớn nhất")
		w.table("top_findings", []column{{"Mã", 18, "{{.id}}"}, {"Mức độ", 14, "{{.severity}}"}, {"Nội dung", 40, "{{.statement}}"}, {"Kiến nghị", 28, "{{.recommendation}}"}})
		w.heading("11. Phần chưa kiểm")
		w.table("open", []column{{"Nội dung", 40, "{{.name}}"}, {"Lý do", 60, "{{.reason}}"}})
		w.heading("12. Kết luận và khuyến nghị")
		w.strong("KẾT LUẬN: {{verdict}}")
		w.text("Kết luận tạm tính vì còn dùng tiêu chí mặc định: {{run.provisional}}.")
		w.text("{{text conclusion}}")
		w.text("Khuyến nghị:")
		w.table("recommendations", []column{{"Nội dung", 100, "{{.text}}"}})
		w.heading("13. Giả định cần xác nhận")
		w.table("assumptions", []column{{"Giả định", 100, "{{.text}}"}})
		w.signatures()
	},
	"plan": func(w *word) {
		w.cover("PHƯƠNG ÁN KIỂM ĐỊNH")
		w.heading("1. Phạm vi")
		w.pairs([][2]string{{"Sản phẩm", "{{product.name}}"}, {"Phiên bản", "{{product.version}}"}, {"Phiên bản trước", "{{product.baseline}}"}, {"Mức thay đổi", "{{run.change_level}}"}})
		w.table("items", []column{{"Hạng mục", 50, "{{.name}}"}, {"Cách kiểm", 25, "{{.kind}}"}, {"Bắt buộc", 25, "{{.required}}"}})
		w.text("Không áp dụng:")
		w.table("excluded", []column{{"Hạng mục", 50, "{{.name}}"}, {"Lý do", 50, "{{.note}}"}})
		w.heading("2. Mốc thời gian")
		w.pairs([][2]string{{"Ngày kiểm định", "{{run.date}}"}, {"Chạy kiểm thử", "{{run.started}} đến {{run.ended}}"}})
		w.heading("3. Tiêu chí bắt đầu và dừng")
		w.text("Bắt đầu khi có mã nguồn hoặc hồ sơ và phiên bản cần kiểm định đã được ghim.")
		w.text("Dừng khi mọi hạng mục áp dụng có kết luận. Phần không chạy được vẫn được ghi lại kèm lý do và làm cho kết luận không thể là ĐẠT nếu hạng mục đó bắt buộc.")
		w.heading("4. Môi trường")
		w.pairs([][2]string{{"Địa chỉ", "{{environment.url}}"}, {"Loại môi trường", "{{product.site}}"}, {"Mạng", "{{environment.network}}"}, {"Công cụ đo", "{{environment.test_client}}"}})
		w.table("environment.servers", []column{{"Máy chủ", 24, "{{.name}}"}, {"Số lượng", 10, "{{.count}}"}, {"CPU", 16, "{{.cpu}}"}, {"RAM", 16, "{{.ram}}"}, {"Phần mềm", 34, "{{.software}}"}})
		w.heading("5. Tiêu chí đánh giá")
		w.table("criteria", []column{{"Mã", 12, "{{.id}}"}, {"Tiêu chí", 38, "{{.title}}"}, {"Đạt khi", 50, "{{.pass_when}}"}})
		w.heading("6. Kịch bản kiểm thử")
		w.table("cases", []column{{"Mã ca", 16, "{{.id}}"}, {"Yêu cầu", 16, "{{.requirement}}"}, {"Tên ca", 68, "{{.title}}"}})
		w.signatures()
	},
	"performance": func(w *word) {
		w.cover("BÁO CÁO KIỂM THỬ HIỆU NĂNG")
		w.heading("1. Điều kiện đo")
		w.pairs([][2]string{{"Phiên bản", "{{product.version}}"}, {"Địa chỉ", "{{environment.url}}"}, {"Công cụ", "{{environment.test_client}}"}, {"Thời gian", "{{run.started}} đến {{run.ended}}"}, {"Kết quả hiệu năng hệ thống", "{{result item:PERF}}"}, {"Căn cứ", "{{note item:PERF}}"}})
		w.heading("2. Kết quả theo giao dịch")
		w.table("load", loadColumns)
		w.heading("3. Tải trang")
		w.table("pages", []column{{"Trang", 20, "{{.id}}"}, {"Chế độ", 14, "{{.mode}}"}, {"FCP", 9, "{{.fcp}}"}, {"LCP", 9, "{{.lcp}}"}, {"TTFB", 9, "{{.ttfb}}"}, {"CLS", 9, "{{.cls}}"}, {"INP", 9, "{{.inp}}"}, {"Kết quả", 21, "{{.result}}"}})
		w.heading("4. Tài nguyên máy chủ")
		w.table("servers", []column{{"Máy chủ", 25, "{{.host}}"}, {"CPU TB (%)", 15, "{{.cpu_avg}}"}, {"CPU max (%)", 15, "{{.cpu_max}}"}, {"RAM max (%)", 15, "{{.ram_max}}"}, {"Kết quả", 30, "{{.result}}"}})
		w.heading("5. Giả thuyết nguyên nhân")
		w.table("root_causes", []column{{"Khu vực", 16, "{{.area}}"}, {"Nguyên nhân nghi ngờ", 28, "{{.cause}}"}, {"Bằng chứng", 22, "{{.evidence}}"}, {"Điều sẽ bác bỏ", 18, "{{.refuted_by}}"}, {"Ca cần đo lại", 16, "{{.retest}}"}})
		w.heading("6. Việc cần đo lại")
		w.table("retest", []column{{"Nội dung", 100, "{{.text}}"}})
	},
}

// word writes a plain Word document. Its text may hold marks.
type word struct{ body bytes.Buffer }

func (w *word) paragraph(style, text string) {
	w.body.WriteString("<w:p>")
	if style != "" {
		fmt.Fprintf(&w.body, `<w:pPr><w:pStyle w:val="%s"/></w:pPr>`, style)
	}
	w.body.WriteString(`<w:r><w:t xml:space="preserve">`)
	_ = xml.EscapeText(&w.body, []byte(text))
	w.body.WriteString("</w:t></w:r></w:p>")
}

func (w *word) heading(text string) { w.paragraph("Heading1", text) }
func (w *word) text(text string)    { w.paragraph("", text) }
func (w *word) strong(text string)  { w.paragraph("Strong", text) }

func (w *word) cover(title string) {
	w.paragraph("Title", title)
	w.paragraph("Subtitle", "{{run.title}}")
	w.paragraph("Subtitle", "Dự thảo do SDLC-Audit lập. Người kiểm định rà soát và ký trước khi dùng.")
}

const tableWidth = 9638 // twentieths of a point between the margins of A4

var tableBorders = func() string {
	out := ""
	for _, side := range []string{"top", "left", "bottom", "right", "insideH", "insideV"} {
		out += `<w:` + side + ` w:val="single" w:sz="4" w:space="0" w:color="8A94A0"/>`
	}
	return out
}()

func (w *word) open(widths []int) []int {
	total := 0
	for _, x := range widths {
		total += x
	}
	out := make([]int, len(widths))
	w.body.WriteString(`<w:tbl><w:tblPr>`)
	fmt.Fprintf(&w.body, `<w:tblW w:w="%d" w:type="dxa"/><w:tblBorders>%s</w:tblBorders><w:tblLayout w:type="fixed"/></w:tblPr><w:tblGrid>`, tableWidth, tableBorders)
	for i, x := range widths {
		out[i] = x * tableWidth / total
		fmt.Fprintf(&w.body, `<w:gridCol w:w="%d"/>`, out[i])
	}
	w.body.WriteString("</w:tblGrid>")
	return out
}

func (w *word) row(widths []int, cells []string, head bool, headFirst bool) {
	w.body.WriteString("<w:tr><w:trPr><w:cantSplit/>")
	if head {
		w.body.WriteString("<w:tblHeader/>")
	}
	w.body.WriteString("</w:trPr>")
	for i, c := range cells {
		fmt.Fprintf(&w.body, `<w:tc><w:tcPr><w:tcW w:w="%d" w:type="dxa"/>`, widths[i])
		style := "Cell"
		if head || headFirst && i == 0 {
			w.body.WriteString(`<w:shd w:val="clear" w:color="auto" w:fill="E4E8ED"/>`)
			style = "HeadCell"
		}
		w.body.WriteString("</w:tcPr>")
		w.paragraph(style, c)
		w.body.WriteString("</w:tc>")
	}
	w.body.WriteString("</w:tr>")
}

func (w *word) close() {
	w.body.WriteString("</w:tbl>")
	w.paragraph("Gap", "")
}

func (w *word) table(list string, columns []column) {
	var widths []int
	var titles, marks []string
	for i, c := range columns {
		widths, titles = append(widths, c.width), append(titles, c.title)
		if i == 0 && list != "" {
			c.mark = "{{#" + list + "}}" + c.mark
		}
		marks = append(marks, c.mark)
	}
	at := w.open(widths)
	w.row(at, titles, true, false)
	w.row(at, marks, false, false)
	w.close()
}

func (w *word) pairs(list [][2]string) {
	at := w.open([]int{30, 70})
	for _, p := range list {
		w.row(at, p[:], false, true)
	}
	w.close()
}

func (w *word) signatures() {
	w.heading("Ký xác nhận")
	at := w.open([]int{1, 1, 1})
	w.row(at, []string{"Người kiểm định", "Đại diện dự án", "Người phê duyệt"}, true, false)
	w.row(at, slices.Repeat([]string{"{{blank signatures}}"}, 3), false, false)
	w.close()
}

func (w *word) bytes() ([]byte, error) {
	const head = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` + "\n"
	const rel = "http://schemas.openxmlformats.org/officeDocument/2006/relationships"
	style := func(id, name, based, paragraph, run string) string {
		if based != "" {
			based = `<w:basedOn w:val="` + based + `"/>`
		}
		return `<w:style w:type="paragraph" w:styleId="` + id + `"><w:name w:val="` + name + `"/>` + based + `<w:pPr>` + paragraph + `</w:pPr><w:rPr>` + run + `</w:rPr></w:style>`
	}
	size := func(half int) string { return fmt.Sprintf(`<w:sz w:val="%d"/><w:szCs w:val="%d"/>`, half, half) }
	parts := [][2]string{
		{"[Content_Types].xml", `<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/><Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/><Override PartName="/word/styles.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.styles+xml"/><Override PartName="/word/footer1.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.footer+xml"/></Types>`},
		{"_rels/.rels", `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="` + rel + `/officeDocument" Target="word/document.xml"/></Relationships>`},
		{"word/_rels/document.xml.rels", `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="` + rel + `/styles" Target="styles.xml"/><Relationship Id="rId2" Type="` + rel + `/footer" Target="footer1.xml"/></Relationships>`},
		{"word/styles.xml", `<w:styles xmlns:w="` + wordNS + `"><w:docDefaults><w:rPrDefault><w:rPr><w:rFonts w:ascii="Times New Roman" w:hAnsi="Times New Roman" w:cs="Times New Roman" w:eastAsia="Times New Roman"/>` + size(26) + `<w:lang w:val="vi-VN"/></w:rPr></w:rPrDefault><w:pPrDefault><w:pPr><w:spacing w:after="120"/></w:pPr></w:pPrDefault></w:docDefaults>` +
			`<w:style w:type="paragraph" w:default="1" w:styleId="Normal"><w:name w:val="Normal"/></w:style>` +
			style("Title", "Title", "Normal", `<w:spacing w:before="240" w:after="120"/><w:jc w:val="center"/>`, `<w:b/>`+size(34)) +
			style("Subtitle", "Subtitle", "Normal", `<w:jc w:val="center"/>`, `<w:color w:val="52606D"/>`+size(24)) +
			style("Heading1", "heading 1", "Normal", `<w:keepNext/><w:spacing w:before="280" w:after="120"/><w:outlineLvl w:val="0"/>`, `<w:b/>`+size(28)) +
			style("Strong", "Strong line", "Normal", ``, `<w:b/>`+size(28)) +
			style("Cell", "Cell", "Normal", `<w:spacing w:before="40" w:after="40"/>`, size(21)) +
			style("HeadCell", "Head cell", "Cell", ``, `<w:b/>`) +
			style("Gap", "Gap", "Normal", `<w:spacing w:after="0"/>`, size(12)) +
			`</w:styles>`},
		{"word/footer1.xml", `<w:ftr xmlns:w="` + wordNS + `"><w:p><w:pPr><w:pStyle w:val="Subtitle"/></w:pPr><w:r><w:t xml:space="preserve">Trang </w:t></w:r><w:r><w:fldChar w:fldCharType="begin"/></w:r><w:r><w:instrText xml:space="preserve"> PAGE </w:instrText></w:r><w:r><w:fldChar w:fldCharType="end"/></w:r></w:p></w:ftr>`},
		{"word/document.xml", `<w:document xmlns:w="` + wordNS + `" xmlns:r="` + rel + `"><w:body>` + w.body.String() + `<w:sectPr><w:footerReference w:type="default" r:id="rId2"/><w:pgSz w:w="11906" w:h="16838"/><w:pgMar w:top="1134" w:right="1134" w:bottom="1134" w:left="1134" w:header="567" w:footer="567" w:gutter="0"/></w:sectPr></w:body></w:document>`},
	}
	var out bytes.Buffer
	z := zip.NewWriter(&out)
	for _, p := range parts {
		f, err := z.Create(p[0])
		if err != nil {
			return nil, err
		}
		if _, err := f.Write([]byte(head + strings.TrimPrefix(p[1], head))); err != nil {
			return nil, err
		}
	}
	if err := z.Close(); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}
