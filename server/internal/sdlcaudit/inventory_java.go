package sdlcaudit

import (
	"regexp"
	"strings"
)

func isJava(rel string) bool {
	return hasExt(rel, ".java", ".kt") && !strings.Contains(rel, "src/test/")
}

var (
	springMapping = regexp.MustCompile(`@(Get|Post|Put|Patch|Delete|Request)Mapping\b(\s*\(([^)]*)\))?`)
	springClass   = regexp.MustCompile(`\b(?:class|interface)\s+(\w+)`)
	quoted        = regexp.MustCompile(`"([^"]*)"`)
	requestMethod = regexp.MustCompile(`RequestMethod\.(\w+)`)
)

func readJava(rel, text string) []Item {
	class := springClass.FindStringIndex(text)
	prefixes := []string{""}
	var out []Item
	for _, m := range springMapping.FindAllStringSubmatchIndex(text, -1) {
		kind := text[m[2]:m[3]]
		args := ""
		if m[6] >= 0 {
			args = text[m[6]:m[7]]
		}
		paths := springPaths(args)
		if class != nil && m[0] < class[0] {
			if kind == "Request" {
				prefixes = paths
			}
			continue
		}
		methods := []string{kind}
		if kind == "Request" {
			methods = nil
			for _, v := range requestMethod.FindAllStringSubmatch(args, -1) {
				methods = append(methods, v[1])
			}
			if methods == nil {
				methods = []string{"ANY"}
			}
		}
		for _, method := range methods {
			for _, prefix := range prefixes {
				for _, p := range paths {
					out = append(out, Item{Kind: "api", Key: apiKey(method, joinPath(prefix, p)), File: rel, Line: lineOf(text, m[0])})
				}
			}
		}
	}
	return out
}

// springPaths reads value or path of a mapping and skips strings of other attributes.
func springPaths(args string) []string {
	var out []string
	for _, m := range quoted.FindAllStringSubmatchIndex(args, -1) {
		before := args[:m[0]]
		if eq := strings.LastIndexByte(before, '='); eq >= 0 {
			fields := strings.FieldsFunc(before[:eq], func(r rune) bool { return r == ',' || r == ' ' || r == '(' || r == '\n' || r == '\t' })
			if name := fields[max(len(fields)-1, 0):]; len(name) > 0 && name[0] != "value" && name[0] != "path" {
				continue
			}
		}
		out = append(out, args[m[2]:m[3]])
	}
	if out == nil {
		out = []string{""}
	}
	return out
}
