package main

import (
	"bytes"
	"strings"
	"testing"
)

// An agent's proposal carries the attention rules the server checks (durable spec 7.4),
// and a filing without them leaves the keys out so the server names what is missing.
func TestProposalBodyCarriesAttentionRules(t *testing.T) {
	in := proposalInput{Reason: "missing_info", WhyNotDecide: "no price list in the source", Searched: []string{"knowledge", "issues"}}
	body := in.body("squad-1", "")
	if body["reason"] != "missing_info" || body["why_not_decide"] != "no price list in the source" {
		t.Fatalf("attention fields not sent: %v", body)
	}
	if got, ok := body["searched"].([]string); !ok || len(got) != 2 {
		t.Fatalf("searched not sent: %#v", body["searched"])
	}

	plain := proposalInput{}.body("squad-1", "")
	for _, key := range []string{"reason", "why_not_decide", "searched"} {
		if _, ok := plain[key]; ok {
			t.Fatalf("%s sent without a reason", key)
		}
	}
}

func TestPrintDecisionHintQuotesTheApprovalLine(t *testing.T) {
	var out bytes.Buffer
	printDecisionHint(&out, "d2e439a3-a39e-4e2a-a47e-15f167fc5ede", "4347f36")
	if !strings.Contains(out.String(), "duyệt d2e439a3-a39e-4e2a-a47e-15f167fc5ede 4347f36") {
		t.Fatalf("hint does not quote the approval line: %q", out.String())
	}

	out.Reset()
	printDecisionHint(&out, "d2e439a3-a39e-4e2a-a47e-15f167fc5ede", "")
	if strings.Contains(out.String(), "<ref>") || !strings.Contains(out.String(), "Inbox") || !strings.Contains(out.String(), "--ref") {
		t.Fatalf("a declaration without ref must not print a placeholder approval line: %q", out.String())
	}
}
