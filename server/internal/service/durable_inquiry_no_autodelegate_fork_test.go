package service

import (
	"context"
	"testing"

	db "github.com/multica-ai/multica/server/pkg/db/generated"
)

func TestInquiryPredictionNeverAutoDelegates(t *testing.T) {
	pred := db.DecisionPrediction{SubjectType: "inquiry", Predicted: "yes"}
	got, err := (&PredictionService{}).maybeAutoDelegate(context.Background(), pred)
	if err != nil {
		t.Fatalf("inquiry prediction: %v", err)
	}
	if got.AppliedByDelegation || got.ResolvedAt.Valid || got.Predicted != pred.Predicted {
		t.Fatalf("inquiry prediction changed: %+v", got)
	}
}
