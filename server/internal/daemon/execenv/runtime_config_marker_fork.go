package execenv

import "strings"

// indexMarkerLine is strings.Index for a marker that fills a whole line, which
// is how writeRuntimeConfigFile emits both markers. A quoted marker inside the
// brief or the user's own text does not count.
func indexMarkerLine(content, marker string) int {
	for from := 0; ; {
		i := strings.Index(content[from:], marker)
		if i < 0 {
			return -1
		}
		i += from
		rest := content[i+len(marker):]
		if (i == 0 || content[i-1] == '\n') && (rest == "" || rest[0] == '\n' || rest[0] == '\r') {
			return i
		}
		from = i + len(marker)
	}
}
