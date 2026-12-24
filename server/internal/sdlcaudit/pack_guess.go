package sdlcaudit

import "strings"

// labelWords maps a normalised label to the field it almost always means. What is not here
// is left to the agent.
var labelWords = map[string]string{}

func init() {
	for field, words := range map[string]string{
		"product.name":    "tên sản phẩm|sản phẩm|tên hệ thống|hệ thống|tên phần mềm|phần mềm|tên dự án|dự án|product|product name|project|project name|system|system name",
		"product.code":    "mã sản phẩm|mã dự án|product code|project code",
		"product.version": "phiên bản|phiên bản sản phẩm|phiên bản kiểm định|version|product version",
		"run.date":        "ngày|ngày lập|ngày kiểm định|ngày đánh giá|ngày thực hiện|date|audit date|review date",
		"run.round":       "lần|lần kiểm định|lần đánh giá|vòng|round",
		"run.started":     "thời gian bắt đầu|ngày bắt đầu|start|started",
		"run.ended":       "thời gian kết thúc|ngày kết thúc|end|ended",
		"environment.url": "địa chỉ|đường dẫn|url|link|địa chỉ hệ thống|link hệ thống",
		"verdict":         "kết luận|kết luận chung|conclusion|verdict",
		"product.site":    "môi trường|môi trường kiểm thử|environment",
		"text.summary":    "tóm tắt|nhận xét chung|summary",
	} {
		for w := range strings.SplitSeq(words, "|") {
			labelWords[w] = field
		}
	}
}
