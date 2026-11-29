package redact

import (
	"encoding/json"
	"regexp"
	"strings"
	"unicode"
)

// This file is the one policy for durable records: free text and decoded JSON
// that are stored in a log, exported, or handed to an agent as context. Text
// above masks known token formats; these functions also mask values whose field
// name marks them as credentials, which Text cannot see.

// sensitiveWords name fields whose values are credentials. They match inside a
// normalised name, so api_key, API-KEY and apiKey name the same field.
var sensitiveWords = []string{"secret", "token", "password", "passwd", "apikey", "authorization", "cookie", "credential", "privatekey", "accesskey", "session", "bearer"}

// Sensitive reports whether a field name, or a line of text, names a credential.
func Sensitive(name string) bool {
	normalised := strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return r
		}
		return -1
	}, strings.ToLower(name))
	for _, word := range sensitiveWords {
		if strings.Contains(normalised, word) {
			return true
		}
	}
	return false
}

var pairPattern = regexp.MustCompile(`([a-zA-Z0-9_.-]+)\s*[:=]\s*`)
var bearerPattern = regexp.MustCompile(`(?i)\bbearer\s+`)

// maskedValue replaces a credential whose position in the text cannot be told apart
// from its surroundings, so nothing of it survives.
const maskedValue = "[redacted]"

// maxValueDepth bounds the walk through decoded values. Values come from providers
// and users, so nesting depth is not trusted; past the bound the rest is masked.
const maxValueDepth = 32

// FreeText masks credentials in text that has no schema. A line that names a
// credential keeps its label and loses the value after it. A line whose credential
// has no separable value is masked whole. Known token formats are masked last.
func FreeText(s string) string {
	s = strings.ReplaceAll(s, "\x00", "")
	lines := strings.Split(s, "\n")
	for i, line := range lines {
		if !Sensitive(line) {
			continue
		}
		masked := false
		for _, match := range pairPattern.FindAllStringSubmatchIndex(line, -1) {
			if Sensitive(line[match[2]:match[3]]) && !Sensitive(line[:match[0]]) {
				lines[i] = line[:match[1]] + maskedValue
				masked = true
				break
			}
		}
		if masked {
			continue
		}
		if match := bearerPattern.FindStringIndex(line); match != nil && !Sensitive(line[:match[0]]) {
			lines[i] = line[:match[0]] + maskedValue
			continue
		}
		return maskedValue
	}
	return maskTokens(strings.Join(lines, "\n"))
}

// credentialPlaceholder and bearerReplacement are the replacements of the two shared
// rules that name a credential without a token format. FreeText keeps the label
// instead, so maskTokens leaves those two rules out.
const (
	credentialPlaceholder = "[REDACTED CREDENTIAL]"
	bearerReplacement     = "Bearer [REDACTED]"
)

// maskTokens applies the shared token-format rules and none of the label-erasing ones.
func maskTokens(s string) string {
	for _, p := range patterns {
		if p.replacement == credentialPlaceholder || p.replacement == bearerReplacement {
			continue
		}
		s = p.re.ReplaceAllString(s, p.replacement)
	}
	return s
}

// String applies FreeText to a string that may hold JSON. Structured JSON is redacted
// as a value, so a sensitive key inside it is dropped rather than kept as text.
func String(s string) string {
	return stringValue(s, 0)
}

// Value redacts a decoded JSON-like value. Entries whose key names a credential are
// dropped, every string is passed through String, and composite values are copied
// rather than changed in place.
func Value(v any) any {
	return value(v, 0)
}

func value(v any, depth int) any {
	if depth >= maxValueDepth {
		return maskedValue
	}
	switch t := v.(type) {
	case map[string]any:
		clean := make(map[string]any, len(t))
		for key, item := range t {
			key = strings.ReplaceAll(key, "\x00", "")
			if !Sensitive(key) {
				clean[key] = value(item, depth+1)
			}
		}
		return clean
	case []any:
		clean := make([]any, len(t))
		for i, item := range t {
			clean[i] = value(item, depth+1)
		}
		return clean
	case string:
		return stringValue(t, depth)
	default:
		return v
	}
}

func stringValue(s string, depth int) string {
	s = strings.ReplaceAll(s, "\x00", "")
	trimmed := strings.TrimSpace(s)
	if len(trimmed) == 0 || (trimmed[0] != '{' && trimmed[0] != '[' && trimmed[0] != '"') {
		return FreeText(s)
	}
	var decoded any
	if err := json.Unmarshal([]byte(trimmed), &decoded); err != nil {
		// A preview may have cut a JSON object before its credential key.
		if trimmed[0] == '{' || trimmed[0] == '[' || strings.HasPrefix(trimmed, `"{`) || strings.HasPrefix(trimmed, `"[`) {
			return maskedValue
		}
		return FreeText(s)
	}
	raw, err := json.Marshal(value(decoded, depth+1))
	if err != nil {
		return maskedValue
	}
	return string(raw)
}
