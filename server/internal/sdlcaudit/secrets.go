package sdlcaudit

import (
	"path"
	"regexp"
	"slices"
	"strings"
)

type SecretHit struct {
	File string `json:"file,omitempty"`
	Line int    `json:"line"`
	Name string `json:"name"`
}

var (
	secretName   = regexp.MustCompile(`(?i)(pass(word|wd)?|secret|token|api[_-]?key|private[_-]?key|access[_-]?key|credential)s?$`)
	secretAssign = regexp.MustCompile(`(?i)(["']?[\w.-]*(?:password|passwd|secret|token|api[_-]?key|private[_-]?key|access[_-]?key)["']?\s*[:=]\s*)(["']?)([^\s"',;<>]{6,})`)
	knownSecret  = regexp.MustCompile(`\b(AKIA[0-9A-Z]{16}|gh[pousr]_[A-Za-z0-9]{30,}|glpat-[\w-]{20,}|xox[baprs]-[\w-]{10,}|sk-[\w-]{20,}|eyJ[\w-]{10,}\.eyJ[\w-]{10,}\.[\w-]{10,})`)
	privateKey   = regexp.MustCompile(`(?s)-----BEGIN [A-Z ]*PRIVATE KEY-----.*?-----END [A-Z ]*PRIVATE KEY-----`)
	urlPassword  = regexp.MustCompile(`(://[^:/\s@]+:)([^@/\s]{3,})(@)`)
	notASecret   = regexp.MustCompile(`(?i)^(\$\{?|\{\{|%|process\.env|os\.environ|env\.|req\.|user\.|this\.|self\.|null|true|false|undefined|changeme|<|\*{3,}|string|input|form|body|event|new\b|await\b|get|props)`)
	looksLikeVal = regexp.MustCompile(`[0-9]|[A-Z].*[a-z]|[-_!@#$%^&*]`)
)

func isSecret(key, value string) bool {
	return secretName.MatchString(key) && realSecret(value) || knownSecret.MatchString(value) || urlPassword.MatchString(value)
}

func realSecret(value string) bool {
	return len(value) >= 6 && !notASecret.MatchString(value) && !strings.ContainsAny(value, "()[]{}")
}

// MaskSecrets hides values that look like credentials and says where they were. The hits
// never hold the value.
func MaskSecrets(text string) (masked string, found []SecretHit) {
	if strings.Contains(text, "PRIVATE KEY-----") {
		text = privateKey.ReplaceAllStringFunc(text, func(key string) string {
			at := strings.Index(text, key)
			found = append(found, SecretHit{Line: strings.Count(text[:at], "\n") + 1, Name: "private key"})
			// Keep the line count, so later hits and quotes stay on their lines.
			return "****" + strings.Repeat("\n", strings.Count(key, "\n"))
		})
	}
	var b strings.Builder
	line := 0
	for l := range strings.Lines(text) {
		line++
		if mayHoldSecret(l) {
			l = maskLine(l, func(name string) { found = append(found, SecretHit{Line: line, Name: name}) })
		}
		b.WriteString(l)
	}
	return b.String(), found
}

var secretHints = []string{"pass", "secret", "token", "key", "://", "akia", "gh", "glpat-", "xox", "sk-", "eyj"}

// mayHoldSecret is a cheap test that lets almost every line skip the exact patterns.
func mayHoldSecret(line string) bool {
	line = strings.ToLower(line)
	return slices.ContainsFunc(secretHints, func(h string) bool { return strings.Contains(line, h) })
}

func maskLine(l string, note func(name string)) string {
	l = replaceMatches(l, secretAssign, func(m []int) (string, bool) {
		value, quote := l[m[6]:m[7]], l[m[4]:m[5]]
		// In code, a bare word is a variable. A quoted or config value is the secret itself.
		if !realSecret(value) || quote == "" && (!looksLikeVal.MatchString(value) || strings.Contains(value, ".")) {
			return "", false
		}
		note(strings.Trim(strings.TrimRight(l[m[2]:m[3]], ":= \t"), `"'`))
		return l[m[2]:m[3]] + quote + "****", true
	})
	l = replaceMatches(l, knownSecret, func([]int) (string, bool) {
		note("token")
		return "****", true
	})
	return replaceMatches(l, urlPassword, func(m []int) (string, bool) {
		if notASecret.MatchString(l[m[4]:m[5]]) {
			return "", false
		}
		note("password in a URL")
		return l[m[2]:m[3]] + "****@", true
	})
}

func replaceMatches(s string, re *regexp.Regexp, one func(m []int) (string, bool)) string {
	var b strings.Builder
	last := 0
	for _, m := range re.FindAllStringSubmatchIndex(s, -1) {
		with, ok := one(m)
		if !ok {
			continue
		}
		b.WriteString(s[last:m[0]])
		b.WriteString(with)
		last = m[1]
	}
	return b.String() + s[last:]
}

func mayHoldSecrets(rel string) bool {
	return hasExt(rel, ".py", ".go", ".php", ".rb", ".yaml", ".yml", ".json", ".xml", ".sh", ".tf", ".ini", ".conf", ".toml") && !strings.HasSuffix(path.Base(rel), "lock.json") && path.Base(rel) != "pnpm-lock.yaml"
}
