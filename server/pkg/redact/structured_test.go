package redact

import (
	"encoding/json"
	"strings"
	"testing"
)

func jsonString(v any) string {
	raw, _ := json.Marshal(v)
	return string(raw)
}

func TestFreeTextKeepsLabelsAndMasksValues(t *testing.T) {
	for _, tc := range []struct{ input, want string }{
		{"api_key=secret-value", "api_key=[redacted]"},
		{"password: secret value", "password: [redacted]"},
		{"Authorization: Bearer abc", "Authorization: [redacted]"},
		{"Bearer abc", "[redacted]"},
		{"header Bearer abc", "header [redacted]"},
		{"region=west api_key=secret-value", "region=west api_key=[redacted]"},
		{"region=west\napi_key=secret-value", "region=west\napi_key=[redacted]"},
		{"unparseable credential secret-value", "[redacted]"},
		{"ordinary content", "ordinary content"},
	} {
		t.Run(tc.input, func(t *testing.T) {
			if got := FreeText(tc.input); got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestFreeTextMasksTokenFormatWithoutAKeyword(t *testing.T) {
	token := "ghp_abc123def456ghi789jkl012mno345pqr678"
	got := FreeText("Dùng " + token + " để đăng nhập")
	if strings.Contains(got, token) {
		t.Fatalf("token survived: %q", got)
	}
}

func TestFreeTextDropsNULBytes(t *testing.T) {
	if got := FreeText("a\x00b"); strings.Contains(got, "\x00") {
		t.Fatalf("NUL survived: %q", got)
	}
}

func TestValueDropsSensitiveKeysAndRedactsNestedStrings(t *testing.T) {
	in := map[string]any{
		"access_token": "abc-secret",
		"name":         "ordinary",
		"nested": []any{
			map[string]any{"API-KEY": "k-secret", "region": "west"},
			"password: p-secret",
		},
	}
	raw := jsonString(Value(in))
	for _, secret := range []string{"abc-secret", "k-secret", "p-secret"} {
		if strings.Contains(raw, secret) {
			t.Errorf("value kept %q: %s", secret, raw)
		}
	}
	for _, safe := range []string{"ordinary", "west"} {
		if !strings.Contains(raw, safe) {
			t.Errorf("value lost %q: %s", safe, raw)
		}
	}
}

func TestValueRedactsJSONEncodedInsideString(t *testing.T) {
	got := String(`{"config":"{\"private_key\":\"after-secret\",\"region\":\"after-safe\"}"}`)
	if strings.Contains(got, "after-secret") || !strings.Contains(got, "after-safe") {
		t.Fatalf("unexpected: %s", got)
	}
}

func TestValueStopsAtDepthLimit(t *testing.T) {
	var deep any = "leaf"
	for i := 0; i < maxValueDepth+5; i++ {
		deep = []any{deep}
	}
	out := Value(deep)
	if strings.Contains(jsonString(out), "leaf") {
		t.Fatalf("leaf below the depth limit was kept: %s", jsonString(out))
	}
}
