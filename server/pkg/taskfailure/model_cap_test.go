package taskfailure

import "testing"

// The model gateway refuses a call with 402 and the message model_cap_reached
// once a workspace has used its monthly allowance. The agent CLI prints that
// reply verbatim, so the text reaches the daemon as a 402 provider error.
const modelCapError = `API Error: 402 {"error":{"type":"billing_error","message":"model_cap_reached"}}`

func TestModelCapReachedHasItsOwnReason(t *testing.T) {
	if string(ReasonModelCapReached) != "model_cap_reached" {
		t.Fatalf("ReasonModelCapReached = %q", ReasonModelCapReached)
	}
	if ReasonModelCapReached.IsAgentError() {
		t.Error("the cap is the platform's allowance, not an agent error")
	}
}

func TestClassifyModelCapReached(t *testing.T) {
	if got := Classify(modelCapError); got != ReasonModelCapReached {
		t.Fatalf("Classify(%q) = %q, want %q (a plain 402 is a provider quota limit)", modelCapError, got, ReasonModelCapReached)
	}
	// A plain 402 with no cap marker keeps its provider bucket.
	if got := Classify(`API Error: 402 {"error":{"message":"insufficient balance"}}`); got != ReasonAgentProviderQuotaLimit {
		t.Fatalf("a provider 402 = %q, want %q", got, ReasonAgentProviderQuotaLimit)
	}
}

// A daemon that classifies by its own rules reports the 402 as a provider
// quota limit. The server relabels it from the error text.
func TestNormalizeDaemonReasonModelCapReached(t *testing.T) {
	for _, sent := range []string{
		"", "agent_error", string(ReasonAgentProviderQuotaLimit), string(ReasonAgentUnknown),
		string(ReasonAgentProcessFailure), string(ReasonAgentProviderServerError),
	} {
		if got := NormalizeDaemonReason(sent, modelCapError); got != ReasonModelCapReached {
			t.Errorf("NormalizeDaemonReason(%q, cap error) = %q, want %q", sent, got, ReasonModelCapReached)
		}
	}
	// A platform-side reason names a cause the cap text does not outrank.
	if got := NormalizeDaemonReason(string(ReasonRuntimeOffline), modelCapError); got != ReasonRuntimeOffline {
		t.Errorf("runtime_offline became %q", got)
	}
	if got := NormalizeDaemonReason(string(ReasonAgentProviderQuotaLimit), "API Error: 402 insufficient balance"); got != ReasonAgentProviderQuotaLimit {
		t.Errorf("a provider 402 became %q", got)
	}
}
