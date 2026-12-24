package sdlcaudit

import (
	"path"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"
)

var (
	envFile        = regexp.MustCompile(`(^|/)\.env(\.\w+)*$`)
	settingsFile   = regexp.MustCompile(`(?i)(^|/)(application|bootstrap|config|settings|appsettings)([.-]\w+)*\.(ya?ml|json|properties)$`)
	propertiesFile = regexp.MustCompile(`\.properties$`)
	assignment     = regexp.MustCompile(`^\s*(?:export\s+)?([A-Za-z_][\w.-]*)\s*[=:]\s*(.*?)\s*$`)
	pipelineFile   = regexp.MustCompile(`(^|/)(\.gitlab-ci\.ya?ml|azure-pipelines\.ya?ml|Jenkinsfile(\.\w+)?)$|(^|/)\.github/workflows/[^/]+\.ya?ml$`)
	jenkinsStage   = regexp.MustCompile(`\bstage\s*\(\s*['"]([^'"]+)['"]`)
	gitlabReserved = map[string]bool{"stages": true, "variables": true, "include": true, "default": true, "image": true, "services": true, "cache": true, "before_script": true, "after_script": true, "workflow": true}
)

func isConfig(rel string) bool {
	return envFile.MatchString(rel) || settingsFile.MatchString(rel) || propertiesFile.MatchString(rel)
}

func isPipeline(rel string) bool { return pipelineFile.MatchString(rel) }

func readConfig(rel, text string) []Item {
	var out []Item
	add := func(key, value string, line int) {
		if isSecret(key, value) {
			value = "****"
		}
		out = append(out, Item{Kind: "config", Key: key, File: rel, Line: line, Detail: map[string]string{"value": value}})
	}
	if hasExt(rel, ".yaml", ".yml", ".json") {
		var doc yaml.Node
		if yaml.Unmarshal([]byte(text), &doc) != nil || len(doc.Content) == 0 {
			return nil
		}
		var walk func(prefix string, n *yaml.Node)
		walk = func(prefix string, n *yaml.Node) {
			for i := 0; i+1 < len(n.Content); i += 2 {
				key, v := prefix+n.Content[i].Value, n.Content[i+1]
				switch v.Kind {
				case yaml.MappingNode:
					walk(key+".", v)
				case yaml.ScalarNode:
					add(key, v.Value, v.Line)
				default:
					add(key, "", n.Content[i].Line)
				}
			}
		}
		if doc.Content[0].Kind == yaml.MappingNode {
			walk("", doc.Content[0])
		}
		return out
	}
	n := 0
	for line := range strings.Lines(text) {
		n++
		if t := strings.TrimSpace(line); t == "" || t[0] == '#' || t[0] == '!' {
			continue
		}
		if m := assignment.FindStringSubmatch(line); m != nil {
			add(m[1], strings.Trim(m[2], `"'`), n)
		}
	}
	return out
}

func readPipeline(rel, text string) []Item {
	var out []Item
	add := func(name string, line int, detail map[string]string) {
		out = append(out, Item{Kind: "pipeline", Key: name, File: rel, Line: line, Detail: detail})
	}
	if strings.HasPrefix(path.Base(rel), "Jenkinsfile") {
		for _, m := range jenkinsStage.FindAllStringSubmatchIndex(text, -1) {
			add(text[m[2]:m[3]], lineOf(text, m[0]), nil)
		}
		return out
	}
	var doc yaml.Node
	if yaml.Unmarshal([]byte(text), &doc) != nil || len(doc.Content) == 0 {
		return nil
	}
	root := doc.Content[0]
	if path.Base(rel) == ".gitlab-ci.yml" || path.Base(rel) == ".gitlab-ci.yaml" {
		for i := 0; i+1 < len(root.Content); i += 2 {
			key, job := root.Content[i], root.Content[i+1]
			if gitlabReserved[key.Value] || strings.HasPrefix(key.Value, ".") || job.Kind != yaml.MappingNode {
				continue
			}
			detail := map[string]string{}
			if s := child(job, "stage"); s != nil {
				detail["stage"] = s.Value
			}
			if s := child(job, "script"); s != nil {
				var lines []string
				for _, l := range s.Content {
					lines = append(lines, l.Value)
				}
				detail["script"], _ = MaskSecrets(strings.Join(append(lines, s.Value), "\n"))
			}
			add(key.Value, key.Line, detail)
		}
		return out
	}
	var walk func(n *yaml.Node)
	walk = func(n *yaml.Node) {
		if n.Kind == yaml.MappingNode {
			for _, key := range []string{"displayName", "name", "uses", "task"} {
				if v := child(n, key); v != nil && v.Kind == yaml.ScalarNode && (child(n, "run") != nil || child(n, "script") != nil || child(n, "uses") != nil || child(n, "task") != nil || child(n, "bash") != nil) {
					add(v.Value, v.Line, nil)
					return
				}
			}
		}
		for _, c := range n.Content {
			walk(c)
		}
	}
	walk(root)
	return out
}
