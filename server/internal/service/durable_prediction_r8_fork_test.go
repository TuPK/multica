package service

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/multica-ai/multica/server/pkg/dbid"
	"github.com/multica-ai/multica/server/pkg/redact"
)

func TestPredictionRedactsCommonKeySeparators(t *testing.T) {
	for _, key := range []string{"api.key", "x-api-key", "access.token", "api/key", "api:key"} {
		t.Run(key, func(t *testing.T) {
			if !redact.Sensitive(key) {
				t.Errorf("key %q was not identified as sensitive", key)
			}
			preview := Preview{Fields: []PreviewField{{Label: "config", After: key + "=abc123"}, {Label: "json", After: `{"` + key + `":"abc123","region":"safe-marker"}`}}}
			raw, err := json.Marshal(intentPredictionSubject(preview, "target", "write"))
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(raw), "abc123") {
				t.Errorf("secret leaked: %s", raw)
			}
			if !strings.Contains(string(raw), "safe-marker") {
				t.Errorf("safe field missing: %s", raw)
			}
		})
	}
}

func TestPredictionResolveOnlyDecider(t *testing.T) {
	pt := newPrincipalTest(t, true)
	pt.enable(t)
	if _, err := pt.svc.Enable(context.Background(), pt.ws, pt.other.ID, "consent", false); err != nil {
		t.Fatal(err)
	}
	subject := dbid.NewV7()
	pt.Exec(t, `INSERT INTO decision_prediction (workspace_id, member_id, subject_type, subject_id, decision_kind, predicted) VALUES ($1,$2,'proposal',$4,'proposal:budget','approve'), ($1,$3,'proposal',$4,'proposal:budget','reject')`, pt.ws, pt.owner.ID, pt.other.ID, subject)
	if err := pt.pred().Resolve(context.Background(), pt.ws, pt.owner.ID, "proposal", subject, "approve"); err != nil {
		t.Fatal(err)
	}
	if n := pt.Count(t, `SELECT count(*) FROM decision_prediction WHERE workspace_id=$1 AND subject_id=$2 AND member_id=$3 AND actual='approve' AND matched=true AND resolved_at IS NOT NULL`, pt.ws, subject, pt.owner.ID); n != 1 {
		t.Fatalf("decider resolved rows = %d", n)
	}
	if n := pt.Count(t, `SELECT count(*) FROM decision_prediction WHERE workspace_id=$1 AND subject_id=$2 AND member_id=$3 AND actual IS NULL AND matched IS NULL AND resolved_at IS NULL`, pt.ws, subject, pt.other.ID); n != 1 {
		t.Fatalf("other member pending rows = %d", n)
	}
}

func TestPredictionSettleUsesDeciderAndScopesTombstone(t *testing.T) {
	pt := newPrincipalTest(t, true)
	pt.enable(t)
	if _, err := pt.svc.Enable(context.Background(), pt.ws, pt.other.ID, "consent", false); err != nil {
		t.Fatal(err)
	}
	subject := dbid.NewV7()
	err := pt.pred().delegation().Settle(context.Background(), pt.ws, nil, "proposal", subject, pt.owner.ID, "approve", AskInput{}, func() error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	if n := pt.Count(t, `SELECT count(*) FROM decision_prediction WHERE workspace_id=$1 AND subject_id=$2 AND member_id=$3 AND actual='approve' AND resolved_at IS NOT NULL`, pt.ws, subject, pt.owner.ID); n != 1 {
		t.Fatalf("decider tombstones = %d", n)
	}
	if n := pt.Count(t, `SELECT count(*) FROM decision_prediction WHERE workspace_id=$1 AND subject_id=$2 AND member_id=$3`, pt.ws, subject, pt.other.ID); n != 0 {
		t.Fatalf("other member tombstones = %d", n)
	}
}
