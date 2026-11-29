package service

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/multica-ai/multica/server/pkg/dbid"
)

func TestIntentPredictionSubjectRedactsNestedPreviewSecrets(t *testing.T) {
	preview := Preview{
		Title:        `{"authorization":"title-secret","name":"title-safe"}`,
		BodyMarkdown: `[{"cookie":"body-secret","text":"body-safe"}]`,
		Recipients:   []string{`{"session":"recipient-secret","email":"safe@example.com"}`},
		Fields: []PreviewField{
			{Label: "config", Before: `{"nested":[{"API_KEY":"before-secret","region":"before-safe"}]}`, After: `{"config":"{\"private_key\":\"after-secret\",\"region\":\"after-safe\"}"}`},
			{Label: "access_key", After: "label-secret"},
			{Label: "truncated", After: `{"region":"truncated-safe","token":"truncated-secret`},
		},
	}
	raw, err := json.Marshal(intentPredictionSubject(preview, "target", "write"))
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"title-secret", "body-secret", "recipient-secret", "before-secret", "after-secret", "label-secret", "truncated-secret"} {
		if strings.Contains(string(raw), secret) {
			t.Errorf("context contains secret %q: %s", secret, raw)
		}
	}
	for _, safe := range []string{"title-safe", "body-safe", "safe@example.com", "before-safe", "after-safe"} {
		if !strings.Contains(string(raw), safe) {
			t.Errorf("context missing non-secret %q: %s", safe, raw)
		}
	}
}

func TestIntentPredictionSubjectRedactsPlainTextSecrets(t *testing.T) {
	preview := Preview{Fields: []PreviewField{
		{Label: "config", After: "api_key=secret-value"},
		{Label: "header", After: "Authorization: Bearer abc"},
		{Label: "password line", After: "ordinary content"},
		{Label: "notes", After: "unparseable credential secret-value"},
		{Label: "region", After: "ordinary content"},
		{Label: "nested", After: `{"config":"password: nested-value","region":"nested-safe"}`},
	}}
	raw, err := json.Marshal(intentPredictionSubject(preview, "target", "write"))
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"secret-value", "Bearer abc", "nested-value"} {
		if strings.Contains(string(raw), secret) {
			t.Errorf("context contains secret %q: %s", secret, raw)
		}
	}
	for _, safe := range []string{"ordinary content", "nested-safe"} {
		if !strings.Contains(string(raw), safe) {
			t.Errorf("context missing non-secret %q: %s", safe, raw)
		}
	}
}

func TestSanitizePredictionTextPlainText(t *testing.T) {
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
			if got := sanitizePredictionText(tc.input); got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestPredictionTaskRedactsNestedIntentPreviewSecrets(t *testing.T) {
	pt := newPrincipalTest(t, true)
	pt.enable(t)
	intent := dbid.NewV7()
	preview := BuildPreview("example", "update", map[string]any{
		"config":   map[string]any{"api_key": "nested-secret-marker", "region": "region-marker"},
		"settings": "api_key=plain-secret-marker",
		"header":   "Authorization: Bearer header-secret-marker",
		"note":     "ordinary-content-marker",
	})
	rawPreview, err := json.Marshal(preview)
	if err != nil {
		t.Fatal(err)
	}
	pt.Cleanup(t, `DELETE FROM effect_intent WHERE workspace_id=$1`, pt.ws)
	pt.Exec(t, `INSERT INTO effect_intent (id,workspace_id,source,target,effect_class,reversibility,call,call_sha256,preview,expires_at) VALUES ($1,$2,'connected_app','target','write','reversible','{}','hash',$3,now()+interval '1 day')`, intent, pt.ws, rawPreview)
	if err := pt.pred().Request(context.Background(), AskInput{WorkspaceID: pt.ws, SubjectType: "effect_intent", SubjectID: intent}); err != nil {
		t.Fatal(err)
	}
	var taskContext []byte
	pt.QueryRow(t, `SELECT t.context FROM agent_task_queue t JOIN decision_prediction p ON p.predictor_task_id=t.id WHERE p.workspace_id=$1 AND p.subject_type='effect_intent' AND p.subject_id=$2`, pt.ws, intent).Scan(&taskContext)
	for _, secret := range []string{"nested-secret-marker", "plain-secret-marker", "header-secret-marker"} {
		if strings.Contains(string(taskContext), secret) {
			t.Errorf("prediction context contains secret %q: %s", secret, taskContext)
		}
	}
	for _, safe := range []string{"region-marker", "ordinary-content-marker"} {
		if !strings.Contains(string(taskContext), safe) {
			t.Errorf("prediction context missing %q: %s", safe, taskContext)
		}
	}
}
