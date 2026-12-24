package sdlcaudit

import (
	"regexp"
	"strings"
)

func isDotnet(rel string) bool { return hasExt(rel, ".cs") }

var (
	dotnetClass  = regexp.MustCompile(`\bclass\s+(\w+)`)
	dotnetRoute  = regexp.MustCompile(`\[Route\(\s*"([^"]*)"`)
	dotnetVerb   = regexp.MustCompile(`\[Http(Get|Post|Put|Patch|Delete)(?:\(\s*"([^"]*)"[^)]*\)|\(\s*\))?\s*[\],]`)
	dotnetAction = regexp.MustCompile(`(?s)\]\s*(?:\[[^\]]*\]\s*)*(?:public|private|protected|internal)[^({;]*?\b(\w+)\s*\(`)
	dotnetMap    = regexp.MustCompile(`\.Map(Get|Post|Put|Patch|Delete)\(\s*"([^"]*)"`)
)

func readDotnet(rel, text string) []Item {
	var out []Item
	add := func(method, path string, offset int) {
		out = append(out, Item{Kind: "api", Key: apiKey(method, path), File: rel, Line: lineOf(text, offset)})
	}
	for _, m := range dotnetMap.FindAllStringSubmatchIndex(text, -1) {
		add(text[m[2]:m[3]], text[m[4]:m[5]], m[0])
	}
	classes := dotnetClass.FindAllStringSubmatchIndex(text, -1)
	for i, c := range classes {
		name := text[c[2]:c[3]]
		start, end := 0, len(text)
		if i > 0 {
			start = classes[i-1][1]
		}
		if i+1 < len(classes) {
			end = classes[i+1][0]
		}
		prefix := ""
		if all := dotnetRoute.FindAllStringSubmatch(text[start:c[0]], -1); all != nil {
			prefix = all[len(all)-1][1]
		}
		controller := strings.TrimSuffix(name, "Controller")
		body := text[c[1]:end]
		for _, m := range dotnetVerb.FindAllStringSubmatchIndex(body, -1) {
			path := ""
			if m[4] >= 0 {
				path = body[m[4]:m[5]]
			}
			action := ""
			if a := dotnetAction.FindStringSubmatch(body[m[1]-1:]); a != nil {
				action = a[1]
			}
			full := joinPath(prefix, path)
			if strings.HasPrefix(path, "/") || strings.HasPrefix(path, "~/") {
				full = strings.TrimPrefix(path, "~")
			}
			full = strings.NewReplacer("[controller]", strings.ToLower(controller), "[action]", strings.ToLower(action)).Replace(full)
			add(body[m[2]:m[3]], full, c[1]+m[0])
		}
	}
	return out
}
