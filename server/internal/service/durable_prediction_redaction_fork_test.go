package service

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/multica-ai/multica/server/pkg/dbid"
	"github.com/multica-ai/multica/server/pkg/redact"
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
			if got := redact.String(tc.input); got != tc.want {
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

func TestPredictionSubjectsRedactFreeText(t *testing.T) {
	pt := newPrincipalTest(t, true)
	pt.enable(t)
	leader := pt.Agent(t, "redaction leader", "")
	squad := pt.Squad(t, "redaction squad", leader)
	issue := pt.Issue(t, "API_TOKEN=title-secret")
	pt.Exec(t, `UPDATE issue SET description='API_TOKEN=description-secret
Dùng ghp_abc123def456ghi789jkl012mno345pqr678' WHERE workspace_id=$1 AND id=$2`, pt.ws, issue)
	proposal := realProposal(t, pt)
	pt.Exec(t, `UPDATE proposal SET issue_id=$3 WHERE workspace_id=$1 AND id=$2`, pt.ws, proposal, issue)
	outcome, inquiry, criterion := dbid.NewV7(), dbid.NewV7(), dbid.NewV7()
	pt.Cleanup(t, `DELETE FROM acceptance_criterion WHERE workspace_id=$1`, pt.ws)
	pt.Cleanup(t, `DELETE FROM work_outcome WHERE workspace_id=$1`, pt.ws)
	pt.Cleanup(t, `DELETE FROM brief_inquiry WHERE workspace_id=$1`, pt.ws)
	pt.Exec(t, `INSERT INTO work_outcome (id,workspace_id,issue_id,done_transition_id,work_class,verification_mode,sampled,verdict,settle_at) VALUES ($1,$2,$3,$4,'work','full',true,'pending',now()+interval '1 day')`, outcome, pt.ws, issue, dbid.NewV7())
	pt.Exec(t, `INSERT INTO acceptance_criterion (id,workspace_id,issue_id,text,check_kind,source,created_by_type) VALUES ($1,$2,$3,'API_TOKEN=criterion-secret','manual','member','member')`, criterion, pt.ws, issue)
	pt.Exec(t, `INSERT INTO brief_inquiry (id,workspace_id,asked_by_agent_id,squad_id,question,asked_on) VALUES ($1,$2,$3,$4,'API_TOKEN=inquiry-secret',current_date)`, inquiry, pt.ws, pt.secretary.ID, squad)
	for _, tc := range []struct {
		kind string
		id   pgtype.UUID
	}{{"proposal", proposal}, {"outcome_check", outcome}, {"inquiry", inquiry}} {
		t.Run(tc.kind, func(t *testing.T) {
			if err := pt.pred().Request(context.Background(), AskInput{WorkspaceID: pt.ws, SubjectType: tc.kind, SubjectID: tc.id}); err != nil {
				t.Fatal(err)
			}
			var raw []byte
			pt.QueryRow(t, `SELECT t.context FROM agent_task_queue t JOIN decision_prediction p ON p.predictor_task_id=t.id WHERE p.workspace_id=$1 AND p.subject_type=$2 AND p.subject_id=$3`, pt.ws, tc.kind, tc.id).Scan(&raw)
			if strings.Contains(string(raw), "-secret") || strings.Contains(string(raw), "ghp_abc123def456ghi789jkl012mno345pqr678") {
				t.Fatalf("secret in context: %s", raw)
			}
			if !strings.Contains(string(raw), "[redacted]") {
				t.Fatalf("missing redaction: %s", raw)
			}
		})
	}
}

func TestPredictionTextRedactsStandaloneTokens(t *testing.T) {
	// The shared policy masks each token format with its own placeholder, so the check is
	// that the credential is gone and the surrounding text is kept.
	for _, tc := range []struct{ input, token, keep string }{
		{"Dùng ghp_abc123def456ghi789jkl012mno345pqr678", "ghp_abc123def456ghi789jkl012mno345pqr678", "Dùng"},
		{"key sk-abcdefghijklmnopqrstuvwxyz", "sk-abcdefghijklmnopqrstuvwxyz", "key"},
		{"gho_abcdefghijklmnopqrstuvwxyz1234567890", "gho_abcdefghijklmnopqrstuvwxyz1234567890", ""},
		{"github_pat_abcdefghijklmnopqrstuvwxyz1234567890", "github_pat_abcdefghijklmnopqrstuvwxyz1234567890", ""},
		{"AWS AKIA1234567890ABCDEF", "AKIA1234567890ABCDEF", "AWS"},
		{"Slack xoxb-1234567890abcdef", "xoxb-1234567890abcdef", "Slack"},
		{"JWT eyJabcdefghijk.eyJabcdefghijk.abcdefghijk", "eyJabcdefghijk.eyJabcdefghijk.abcdefghijk", "JWT"},
	} {
		got := redact.String(tc.input)
		if strings.Contains(got, tc.token) {
			t.Errorf("sanitize %q kept the token: %q", tc.input, got)
		}
		if tc.keep != "" && !strings.Contains(got, tc.keep) {
			t.Errorf("sanitize %q lost its surrounding text %q: %q", tc.input, tc.keep, got)
		}
	}
	for _, tc := range []struct{ input, want string }{
		{"ordinary content", "ordinary content"},
		{"Bearer abc123", "[redacted]"},
	} {
		if got := redact.String(tc.input); got != tc.want {
			t.Errorf("sanitize %q = %q, want %q", tc.input, got, tc.want)
		}
	}
}
