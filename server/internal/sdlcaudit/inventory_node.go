package sdlcaudit

import (
	"regexp"
	"strings"
)

func isNode(rel string) bool {
	return hasExt(rel, ".js", ".mjs", ".cjs", ".jsx", ".ts", ".tsx", ".vue") && !testFile.MatchString(rel)
}

var (
	testFile      = regexp.MustCompile(`(?i)(\.(test|spec)\.[cm]?[jt]sx?$|(^|/)(__tests__|tests?|e2e)/)`)
	expressRoute  = regexp.MustCompile("\\b(\\w+)\\.(get|post|put|patch|delete|all)\\(\\s*[\"'`]([^\"'`]*)[\"'`]\\s*,")
	expressMount  = regexp.MustCompile("\\b\\w+\\.use\\(\\s*[\"'`](/[^\"'`]*)[\"'`]\\s*,(?:[^)]*,)?\\s*(\\w+)\\s*\\)")
	nestClass     = regexp.MustCompile("@Controller\\(\\s*(?:[\"'`]([^\"'`]*)[\"'`])?[^)]*\\)")
	nestRoute     = regexp.MustCompile("@(Get|Post|Put|Patch|Delete)\\(\\s*(?:[\"'`]([^\"'`]*)[\"'`])?\\s*\\)")
	htmlReply     = regexp.MustCompile(`\.html\(|\.render\(|<html|text/html`)
	routeObject   = regexp.MustCompile("\\bpath:\\s*[\"'`]([^\"'`]*)[\"'`]")
	routeElement  = regexp.MustCompile("<Route\\b[^>]*\\bpath=\\{?[\"'`]([^\"'`]*)[\"'`]")
	nextAppPage   = regexp.MustCompile(`(?:^|/)app/(.*?)/?page\.[jt]sx?$`)
	nextPagesPage = regexp.MustCompile(`(?:^|/)pages/(.+)\.[jt]sx?$`)
	nextAPIRoute  = regexp.MustCompile(`(?:^|/)app/(.*?)/?route\.[jt]s$`)
	nextMethod    = regexp.MustCompile(`export\s+(?:async\s+)?(?:function|const)\s+(GET|POST|PUT|PATCH|DELETE)\b`)
	routerFile    = regexp.MustCompile(`(?i)react-router|vue-router|@angular/router|createRouter|RouterModule`)
)

func readNode(rel, text string) []Item {
	var out []Item
	add := func(kind, key string, offset int) {
		out = append(out, Item{Kind: kind, Key: key, File: rel, Line: lineOf(text, offset)})
	}
	if m := nextAppPage.FindStringSubmatch(rel); m != nil {
		add("screen", screenKey(m[1]), 0)
	} else if m := nextAPIRoute.FindStringSubmatch(rel); m != nil {
		for _, x := range nextMethod.FindAllStringSubmatchIndex(text, -1) {
			add("api", apiKey(text[x[2]:x[3]], strings.TrimPrefix(screenKey(m[1]), "/")), x[0])
		}
	} else if m := nextPagesPage.FindStringSubmatch(rel); m != nil && !strings.HasPrefix(m[1], "_") {
		if strings.HasPrefix(m[1], "api/") {
			add("api", apiKey("ANY", m[1]), 0)
		} else {
			add("screen", screenKey(strings.TrimSuffix(m[1], "index")), 0)
		}
	}

	mounts := map[string]string{}
	for _, m := range expressMount.FindAllStringSubmatch(text, -1) {
		mounts[m[2]] = m[1]
	}
	routes := expressRoute.FindAllStringSubmatchIndex(text, -1)
	for i, m := range routes {
		object, method, path := text[m[2]:m[3]], text[m[4]:m[5]], text[m[6]:m[7]]
		if !strings.HasPrefix(path, "/") || !serverObject(object, text) {
			continue
		}
		path = joinPath(mounts[object], path)
		end := len(text)
		if i+1 < len(routes) {
			end = routes[i+1][0]
		}
		if method == "get" && htmlReply.MatchString(text[m[1]:min(end, m[1]+600)]) {
			add("screen", screenKey(path), m[0])
			continue
		}
		if method == "all" {
			method = "any"
		}
		add("api", apiKey(method, path), m[0])
	}

	controllers := nestClass.FindAllStringSubmatchIndex(text, -1)
	for i, c := range controllers {
		prefix := ""
		if c[2] >= 0 {
			prefix = text[c[2]:c[3]]
		}
		end := len(text)
		if i+1 < len(controllers) {
			end = controllers[i+1][0]
		}
		for _, m := range nestRoute.FindAllStringSubmatchIndex(text[c[1]:end], -1) {
			path := ""
			if m[4] >= 0 {
				path = text[c[1]+m[4] : c[1]+m[5]]
			}
			add("api", apiKey(text[c[1]+m[2]:c[1]+m[3]], joinPath(prefix, path)), c[1]+m[0])
		}
	}

	if routerFile.MatchString(text) {
		for _, re := range []*regexp.Regexp{routeObject, routeElement} {
			for _, m := range re.FindAllStringSubmatchIndex(text, -1) {
				if p := text[m[2]:m[3]]; p != "" && !strings.Contains(p, "*") {
					add("screen", screenKey(p), m[0])
				}
			}
		}
	}
	return out
}

// serverObject tells an Express app or router from an HTTP client such as axios.
func serverObject(name, text string) bool {
	switch name {
	case "app", "router", "server", "route", "routes", "fastify", "api":
		return !regexp.MustCompile(`\b` + name + `\s*=\s*axios`).MatchString(text)
	}
	return regexp.MustCompile(`\b` + regexp.QuoteMeta(name) + `\s*=\s*(?:express\.Router|express|Router|fastify|new Hono|new Router)\b`).MatchString(text)
}

var routeGroup = regexp.MustCompile(`(^|/)\([^)]*\)`)

func screenKey(path string) string {
	path = routeGroup.ReplaceAllString(path, "")
	return "/" + strings.Trim(pathParameter.ReplaceAllString(path, "{}"), "/")
}
