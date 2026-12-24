package sdlcaudit

import (
	"path"
	"regexp"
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
	note := func(name, before string) {
		found = append(found, SecretHit{Line: strings.Count(before, "\n") + 1, Name: name})
	}
	replace := func(s string, re *regexp.Regexp, one func(m []int, src string) (string, bool)) string {
		var b strings.Builder
		last := 0
		for _, m := range re.FindAllStringSubmatchIndex(s, -1) {
			with, ok := one(m, s)
			if !ok {
				continue
			}
			b.WriteString(s[last:m[0]])
			b.WriteString(with)
			last = m[1]
		}
		b.WriteString(s[last:])
		return b.String()
	}
	masked = replace(text, privateKey, func(m []int, s string) (string, bool) {
		note("private key", s[:m[0]])
		// Keep the line count, so later hits and quotes stay on their lines.
		return "****" + strings.Repeat("\n", strings.Count(s[m[0]:m[1]], "\n")), true
	})
	masked = replace(masked, secretAssign, func(m []int, s string) (string, bool) {
		value := s[m[6]:m[7]]
		// In code, a bare word is a variable. A quoted or config value is the secret itself.
		if !realSecret(value) || (s[m[4]:m[5]] == "" && !looksLikeVal.MatchString(value)) || strings.Contains(value, ".") && s[m[4]:m[5]] == "" {
			return "", false
		}
		note(strings.Trim(strings.TrimRight(s[m[2]:m[3]], ":= \t"), `"'`), s[:m[0]])
		return s[m[2]:m[3]] + s[m[4]:m[5]] + "****", true
	})
	masked = replace(masked, knownSecret, func(m []int, s string) (string, bool) {
		note("token", s[:m[0]])
		return "****", true
	})
	masked = replace(masked, urlPassword, func(m []int, s string) (string, bool) {
		if notASecret.MatchString(s[m[4]:m[5]]) {
			return "", false
		}
		note("password in a URL", s[:m[0]])
		return s[m[2]:m[3]] + "****@", true
	})
	return masked, found
}

func mayHoldSecrets(rel string) bool {
	return hasExt(rel, ".py", ".go", ".php", ".rb", ".yaml", ".yml", ".json", ".xml", ".sh", ".tf", ".ini", ".conf", ".toml") && !strings.HasSuffix(path.Base(rel), "lock.json") && path.Base(rel) != "pnpm-lock.yaml"
}
