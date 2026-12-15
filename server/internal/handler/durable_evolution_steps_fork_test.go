package handler

import (
	"testing"
	"time"
)

func stepAt(issue string, verdict string, minute int, codes ...string) evolutionStep {
	return evolutionStep{
		IssueID:     issue,
		Verdict:     verdict,
		ReasonCodes: codes,
		Tokens:      100,
		CompletedAt: time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC).Add(time.Duration(minute) * time.Minute),
	}
}

// TestSummarizeStepsNeedsFiveSettledSteps: fewer than five settled steps is insufficient, however
// well they went.
func TestSummarizeStepsNeedsFiveSettledSteps(t *testing.T) {
	got := summarizeEvolutionSteps([]evolutionStep{
		stepAt("a", "pass", 1), stepAt("b", "pass", 2), stepAt("c", "pass", 3), stepAt("d", "pass", 4),
	})
	if got.Status != "insufficient" || got.Settled != 4 {
		t.Fatalf("status %q settled %d, want insufficient with four settled", got.Status, got.Settled)
	}
}

// TestSummarizeStepsGoodAndWatch: a first-attempt pass rate of at least 0.7 with at most one loop
// per story is good; a lower rate is watch.
func TestSummarizeStepsGoodAndWatch(t *testing.T) {
	good := summarizeEvolutionSteps([]evolutionStep{
		stepAt("a", "pass", 1), stepAt("b", "pass", 2), stepAt("c", "pass", 3), stepAt("d", "pass", 4),
		stepAt("e", "fail", 5, "missing_test"), stepAt("e", "pass", 6),
	})
	if good.Status != "good" || good.FirstPassRate == nil || *good.FirstPassRate != 0.8 {
		t.Fatalf("good case = %+v, want good with first-pass 4 of 5", good)
	}

	watch := summarizeEvolutionSteps([]evolutionStep{
		stepAt("a", "fail", 1, "criteria_unmet"), stepAt("a", "pass", 2),
		stepAt("b", "fail", 3, "criteria_unmet"), stepAt("b", "pass", 4),
		stepAt("c", "pass", 5), stepAt("d", "pass", 6), stepAt("e", "pass", 7),
	})
	if watch.Status != "watch" {
		t.Fatalf("watch case status %q, want watch (first-pass 3/5)", watch.Status)
	}
}

// TestSummarizeStepsRatesAndTokens: loops are extra steps per issue; tokens per accepted story
// divide all work tokens by the issues with a pass; both stay null when there is nothing to divide.
func TestSummarizeStepsRatesAndTokens(t *testing.T) {
	got := summarizeEvolutionSteps([]evolutionStep{
		stepAt("a", "fail", 1, "missing_test"), stepAt("a", "pass", 2),
		stepAt("b", "unverified", 3),
	})
	if got.LoopsPerStory == nil || *got.LoopsPerStory != 0.5 {
		t.Fatalf("loops = %v, want 0.5 (one extra step over two issues)", got.LoopsPerStory)
	}
	if got.TokensPerAcceptedStory == nil || *got.TokensPerAcceptedStory != 300 {
		t.Fatalf("tokens per accepted = %v, want 300 (300 tokens over one accepted issue)", got.TokensPerAcceptedStory)
	}

	none := summarizeEvolutionSteps([]evolutionStep{stepAt("a", "fail", 1, "missing_test")})
	if none.TokensPerAcceptedStory != nil || none.FirstPassRate == nil || *none.FirstPassRate != 0 {
		t.Fatalf("no-pass case = %+v, want null tokens per accepted and first-pass 0", none)
	}
}

// TestSummarizeStepsTopCodesAndProjects: the codes are counted on fail and partial steps only, the
// three most common come first, and projects list the oldest first.
func TestSummarizeStepsTopCodesAndProjects(t *testing.T) {
	shop := "p-shop"
	blog := "p-blog"
	first := evolutionStep{IssueID: "a", ProjectID: &blog, ProjectTitle: "Blog", Verdict: "pass", CompletedAt: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)}
	second := evolutionStep{IssueID: "b", ProjectID: &shop, ProjectTitle: "Shop", Verdict: "partial", ReasonCodes: []string{"missing_test", "scope_creep"}, CompletedAt: time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC)}
	third := evolutionStep{IssueID: "c", ProjectID: &shop, ProjectTitle: "Shop", Verdict: "fail", ReasonCodes: []string{"missing_test", "regression", "build_break", "security"}, CompletedAt: time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC)}
	fourth := evolutionStep{IssueID: "d", ProjectID: &shop, ProjectTitle: "Shop", Verdict: "pass", ReasonCodes: []string{"regression"}, CompletedAt: time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC)}

	got := summarizeEvolutionSteps([]evolutionStep{first, second, third, fourth})
	if len(got.Projects) != 2 || got.Projects[0].Title != "Blog" || got.Projects[1].Title != "Shop" {
		t.Fatalf("projects = %+v, want Blog then Shop", got.Projects)
	}
	if got.Projects[1].Settled != 3 || got.Projects[1].Pass != 1 || got.Projects[1].Partial != 1 || got.Projects[1].Fail != 1 {
		t.Fatalf("shop line = %+v, want three settled: one each of pass, partial, fail", got.Projects[1])
	}
	if len(got.TopCodes) != 3 || got.TopCodes[0] != (AgentEvolutionCode{Code: "missing_test", Count: 2}) {
		t.Fatalf("top codes = %+v, want missing_test twice first and three entries", got.TopCodes)
	}
	if got.TopCodes[1].Code != "build_break" || got.TopCodes[2].Code != "regression" {
		t.Fatalf("top codes = %+v, want ties broken by name", got.TopCodes)
	}
}
