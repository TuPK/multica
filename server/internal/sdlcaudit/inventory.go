package sdlcaudit

import (
	"cmp"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// Item is one thing the code provides: an API, a table, a column and so on.
type Item struct {
	Kind   string            `json:"kind"` // "api", "table", "column", "config", "module", "screen" or "pipeline"
	Key    string            `json:"key"`
	Source string            `json:"source,omitempty"` // set when the audit has several sources
	File   string            `json:"file"`
	Line   int               `json:"line"`
	Detail map[string]string `json:"detail,omitempty"`
}

// Inventory lists what the extractors understood of one version of a source tree.
// Coverage says how much of the code that is.
type Inventory struct {
	SHA      string      `json:"sha,omitempty"`
	Items    []Item      `json:"items"`
	Secrets  []SecretHit `json:"secrets,omitempty"`
	Coverage Coverage    `json:"coverage"`
	Skipped  []string    `json:"skipped,omitempty"`
}

type Coverage struct {
	Files      int               `json:"files"`      // code files
	Understood int               `json:"understood"` // code files an extractor can read
	ByLanguage map[string][2]int `json:"by_language"`
}

const maxSourceBytes = 2 << 20

var skippedDirs = map[string]bool{
	"node_modules": true, "vendor": true, "dist": true, "build": true, "target": true, "bin": true, "obj": true, ".git": true, ".next": true, "coverage": true, "__pycache__": true, ".venv": true,
}

var languages = map[string]string{
	".java": "java", ".kt": "kotlin", ".cs": "csharp", ".js": "javascript", ".mjs": "javascript", ".cjs": "javascript", ".jsx": "javascript", ".ts": "typescript", ".tsx": "typescript", ".vue": "vue",
	".py": "python", ".go": "go", ".php": "php", ".rb": "ruby", ".sql": "sql", ".cbl": "cobol", ".c": "c", ".cpp": "cpp", ".rs": "rust", ".scala": "scala", ".swift": "swift", ".pls": "plsql", ".pkb": "plsql",
}

// extractor reads one file. rel uses forward slashes.
type extractor struct {
	handles func(rel string) bool
	read    func(rel, text string) []Item
}

var extractors = []extractor{
	{isOpenAPI, readOpenAPI}, {isJava, readJava}, {isDotnet, readDotnet}, {isNode, readNode}, {isPipeline, readPipeline}, {isConfig, readConfig},
}

// BuildInventory reads every file under root that an extractor understands.
func BuildInventory(root string) (Inventory, error) {
	inv := Inventory{Items: []Item{}, Coverage: Coverage{ByLanguage: map[string][2]int{}}}
	type sqlFile struct{ rel, text string }
	var sql []sqlFile
	modules := map[string]bool{}
	err := filepath.WalkDir(root, func(p string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if e.IsDir() {
			if p != root && skippedDirs[e.Name()] {
				return filepath.SkipDir
			}
			return nil
		}
		if !e.Type().IsRegular() {
			return nil
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		info, err := e.Info()
		if err != nil {
			return err
		}
		lang := languages[strings.ToLower(filepath.Ext(rel))]
		if info.Size() > maxSourceBytes {
			if lang != "" {
				inv.Skipped = append(inv.Skipped, rel)
			}
			return nil
		}
		handled := []extractor{}
		for _, x := range extractors {
			if x.handles(rel) {
				handled = append(handled, x)
			}
		}
		isSQL := lang == "sql"
		if lang != "" {
			n := inv.Coverage.ByLanguage[lang]
			n[0]++
			inv.Coverage.Files++
			if len(handled) > 0 || isSQL {
				n[1]++
				inv.Coverage.Understood++
			}
			inv.Coverage.ByLanguage[lang] = n
			if dir := moduleOf(rel); !modules[dir] {
				modules[dir] = true
				inv.Items = append(inv.Items, Item{Kind: "module", Key: dir, File: rel, Line: 1})
			}
		}
		if len(handled) == 0 && !isSQL && !mayHoldSecrets(rel) {
			return nil
		}
		raw, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		text := string(raw)
		if isSQL {
			sql = append(sql, sqlFile{rel, text})
		}
		for _, x := range handled {
			inv.Items = append(inv.Items, x.read(rel, text)...)
		}
		_, found := MaskSecrets(text)
		for _, h := range found {
			h.File = rel
			inv.Secrets = append(inv.Secrets, h)
		}
		return nil
	})
	if err != nil {
		return inv, err
	}
	// Migrations change what an earlier file created, so SQL is read as one ordered script.
	schema := newSQLSchema()
	for _, f := range sql {
		schema.apply(f.rel, f.text)
	}
	inv.Items = append(inv.Items, schema.items()...)
	inv.Items = mergeItems(inv.Items)
	return inv, nil
}

// moduleOf is the directory of the code file, two levels deep at most.
func moduleOf(rel string) string {
	parts := strings.Split(rel, "/")
	if len(parts) == 1 {
		return "."
	}
	return strings.Join(parts[:min(len(parts)-1, 2)], "/")
}

// mergeItems keeps one entry per kind and key. A route in code wins over the same route
// in an OpenAPI file, because the code is what runs; the OpenAPI details are added to it.
func mergeItems(items []Item) []Item {
	at := map[string]int{}
	out := []Item{}
	for _, i := range items {
		k := i.identity()
		n, seen := at[k]
		if !seen {
			at[k] = len(out)
			out = append(out, i)
			continue
		}
		old := &out[n]
		if old.Detail["from"] == "openapi" && i.Detail["from"] != "openapi" {
			i.Detail = joinDetail(i.Detail, old.Detail)
			*old = i
		} else {
			old.Detail = joinDetail(old.Detail, i.Detail)
		}
	}
	slices.SortStableFunc(out, func(a, b Item) int {
		if a.Kind == "pipeline" && b.Kind == "pipeline" {
			return cmp.Or(cmp.Compare(a.File, b.File), cmp.Compare(a.Line, b.Line))
		}
		return cmp.Or(cmp.Compare(a.Kind, b.Kind), cmp.Compare(a.Key, b.Key))
	})
	return out
}

func joinDetail(a, b map[string]string) map[string]string {
	if len(b) == 0 {
		return a
	}
	out := map[string]string{}
	for k, v := range b {
		out[k] = v
	}
	for k, v := range a {
		out[k] = v
	}
	if a["from"] != "openapi" {
		delete(out, "from")
		if b["from"] == "openapi" || a["in_openapi"] == "yes" {
			out["in_openapi"] = "yes"
		}
	}
	return out
}

var pathParameter = regexp.MustCompile(`\{[^}/]*\}|:[A-Za-z_]\w*\??|\[[^\]/]+\]|<[^>/]+>`)

// apiKey writes a route the same way for every framework: "GET /orders/{}".
func apiKey(method, path string) string {
	path = pathParameter.ReplaceAllString(strings.TrimSpace(path), "{}")
	path = "/" + strings.Trim(path, "/")
	return strings.ToUpper(method) + " " + path
}

func joinPath(parts ...string) string {
	var out []string
	for _, p := range parts {
		if p = strings.Trim(p, "/"); p != "" {
			out = append(out, p)
		}
	}
	return "/" + strings.Join(out, "/")
}

func lineOf(text string, offset int) int { return strings.Count(text[:offset], "\n") + 1 }

func hasExt(rel string, exts ...string) bool {
	return slices.Contains(exts, strings.ToLower(filepath.Ext(rel)))
}

func (i Item) identity() string { return i.Source + "\x00" + i.Kind + "\x00" + i.Key }
